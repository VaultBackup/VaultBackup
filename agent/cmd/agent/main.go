package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vaultbackup/agent/internal/backup"
	"github.com/vaultbackup/agent/internal/config"
	"github.com/vaultbackup/agent/internal/crypto"
	"github.com/vaultbackup/agent/internal/db"
	"github.com/vaultbackup/agent/internal/errcode"
	"github.com/vaultbackup/agent/internal/history"
	"github.com/vaultbackup/agent/internal/license"
	"github.com/vaultbackup/agent/internal/logging"
	"github.com/vaultbackup/agent/internal/notify"
	"github.com/vaultbackup/agent/internal/retention"
	"github.com/vaultbackup/agent/internal/schedule"
	"github.com/vaultbackup/agent/internal/secure"
	"github.com/vaultbackup/agent/internal/sysinfo"
	"github.com/vaultbackup/agent/internal/update"
	"github.com/vaultbackup/agent/internal/upload"
	"github.com/vaultbackup/agent/internal/webui"
)

var version = "1.3.0"

func main() {
	if isWindowsService() {
		runWindowsService()
		return
	}
	if err := runInteractive(); err != nil {
		log.Fatalf("%v", err)
	}
}

func runInteractive() error {
	configPath := flag.String("config", "config.yaml", "Config path")
	webuiAddr := flag.String("webui", "127.0.0.1:8787", "Web UI listen address")
	webuiPass := flag.String("webui-password", os.Getenv("WEBUI_PASSWORD"), "Optional UI password")
	webuiTLSCert := flag.String("webui-tls-cert", firstEnv("WEBUI_TLS_CERT", "VAULTBACKUP_WEBUI_TLS_CERT"), "PEM certificate for HTTPS Web UI")
	webuiTLSKey := flag.String("webui-tls-key", firstEnv("WEBUI_TLS_KEY", "VAULTBACKUP_WEBUI_TLS_KEY"), "PEM private key for HTTPS Web UI")
	noWebUI := flag.Bool("no-webui", false, "Disable Web UI")
	once := flag.Bool("once", false, "Run one backup then exit")
	backupType := flag.String("type", "", "Override backup type for this run")
	restore := flag.String("restore", "", "Restore backup from local path or destination key")
	restoreOut := flag.String("restore-out", "", "Output path for restored file")
	selfUpdate := flag.Bool("self-update", false, "Download and install the latest agent binary, then exit")
	flag.Parse()

	if *selfUpdate {
		cfg := config.LoadSoft(*configPath)
		server := cfg.License.ServerURL
		if server == "" {
			server = "https://backup.enadoctemp.workers.dev"
		}
		log.Printf("self-update: checking %s (current %s)", server, version)
		latest, err := update.Apply(server, version)
		if err != nil {
			return fmt.Errorf("self-update: %w", err)
		}
		log.Printf("self-update: installed %s — restart the agent/service to run the new binary", latest)
		return nil
	}

	if *restore != "" {
		runRestore(*configPath, *restore, *restoreOut)
		return nil
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	_ = os.MkdirAll(cfg.WorkDir, 0o700)
	history.Init(cfg.WorkDir)
	setupLogging(cfg)

	log.Printf("VaultBackup Agent %s starting (name=%s)", version, cfg.Name)

	var runMu sync.Mutex
	runBackup := func(typeOverride string) error {
		if !runMu.TryLock() {
			return fmt.Errorf("backup already running")
		}
		defer runMu.Unlock()
		ov := typeOverride
		if ov == "" {
			ov = *backupType
		}
		return doBackup(config.Get(), ov)
	}

	if *once {
		if err := runBackup(""); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		return nil
	}

	go licenseLoop()
	go statusLoop()
	go scheduleLoop(runBackup)

	if *noWebUI || *webuiAddr == "" {
		log.Printf("Web UI disabled")
		select {}
	}

	srv := webui.New(*webuiAddr, *webuiPass).WithTLS(*webuiTLSCert, *webuiTLSKey)
	srv.Version = version
	srv.OnRun = func() error { return runBackup("") }
	log.Printf("Web UI listening on %s://%s", srv.Scheme(), *webuiAddr)
	if strings.TrimSpace(*webuiPass) == "" {
		log.Printf("Web UI password not set — OK for loopback only; use -webui-password or WEBUI_PASSWORD if binding on LAN")
	} else {
		log.Printf("Web UI basic auth enabled")
	}
	if srv.TLSEnabled() {
		log.Printf("Web UI TLS enabled cert=%s", *webuiTLSCert)
	}
	if err := srv.Start(); err != nil {
		return fmt.Errorf("webui: %w", err)
	}
	return nil
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func doBackup(cfg config.Config, typeOverride string) error {
	if !cfg.TermsAccepted || cfg.TermsVersion != webui.TermsVersion {
		msg := "backup blocked: terms must be accepted (open Web UI and accept the EULA)"
		if cfg.TermsAccepted && cfg.TermsVersion != "" && cfg.TermsVersion != webui.TermsVersion {
			msg = "backup blocked: EULA updated — re-accept terms in the Web UI (version " + webui.TermsVersion + ")"
		}
		log.Print(msg)
		notify.Failure(cfg, "Terms required", msg)
		code := errcode.TermsRequired
		_ = license.PushEvent(cfg, map[string]any{
			"event": "backup_finished", "ok": false, "code": code,
			"error": msg, "name": cfg.Name,
		})
		return fmt.Errorf("%s", msg)
	}

	ok, reason := license.Allowed()
	if !ok {
		if st, err := license.Check(cfg); err == nil && st.Allowed {
			ok, reason = true, ""
		} else if err != nil {
			reason = err.Error()
		} else if st.Reason != "" {
			reason = st.Reason
		}
	}
	if !ok {
		msg := "backup blocked: " + reason
		log.Print(msg)
		notify.Failure(cfg, "License blocked", reason)
		code := errcode.LicenseBlocked
		_ = license.PushCritical(cfg, msg)
		_ = license.PushEvent(cfg, map[string]any{
			"event": "backup_finished", "ok": false, "code": code,
			"error": msg, "name": cfg.Name,
		})
		return fmt.Errorf("%s", msg)
	}

	bt := cfg.Database.BackupType
	if typeOverride != "" {
		bt = typeOverride
	}
	const minWorkFree = 512 << 20
	if err := sysinfo.EnsureWorkSpace(cfg.WorkDir, minWorkFree); err != nil {
		log.Printf("backup blocked: %v", err)
		notify.Failure(cfg, "Disk space", err.Error())
		code := errcode.DiskFull
		_ = license.PushCritical(cfg, err.Error())
		_ = license.PushEvent(cfg, map[string]any{
			"event": "backup_finished", "ok": false, "code": code,
			"error": err.Error(), "type": bt, "name": cfg.Name,
		})
		return err
	}
	start := time.Now()
	_ = history.Append(history.Entry{Started: start, Status: "running", Type: bt})
	_ = license.PushEvent(cfg, map[string]any{
		"event": "backup_started", "type": bt, "name": cfg.Name,
		"db": cfg.Database.Type, "dest": cfg.Destination.Mode,
	})

	log.Printf("backup starting type=%s db=%s vss=%v native=%v", bt, cfg.Database.Type, cfg.Database.UseVSS, cfg.Database.PreferNativeTools)
	res, err := db.DumpWithOptions(cfg.WorkDir, cfg.Database.Type, cfg.Database.URI, db.Options{
		BackupType: bt, UseVSS: cfg.Database.UseVSS, PreferNativeTools: cfg.Database.PreferNativeTools,
	})
	if err != nil {
		code := errcode.Classify(err)
		red := secure.RedactText(err.Error())
		_ = history.Complete(start inc, history.Entry{
