package webui

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vaultbackup/agent/internal/backup"
	"github.com/vaultbackup/agent/internal/config"
	"github.com/vaultbackup/agent/internal/crypto"
	"github.com/vaultbackup/agent/internal/db"
	"github.com/vaultbackup/agent/internal/history"
	"github.com/vaultbackup/agent/internal/license"
	"github.com/vaultbackup/agent/internal/sysinfo"
	"github.com/vaultbackup/agent/internal/upload"
)

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	cfg := config.Get()
	ok, reason := license.Allowed()
	host := sysinfo.Snapshot()
	writeJSON(w, map[string]any{
		"name": cfg.Name, "version": s.Version, "licenseOk": ok, "licenseReason": reason,
		"termsAccepted": cfg.TermsAccepted, "termsVersion": cfg.TermsVersion,
		"complete": cfg.Name != "" && cfg.Database.URI != "",
		"database": map[string]any{"ok": cfg.Database.URI != "", "type": cfg.Database.Type},
		"host":     host,
	})
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"engines": db.Capabilities(),
		"backup_types": map[string]any{
			"full": true, "schema": true,
			"incremental": "files only",
			"log":         "postgres/mysql/mssql/mongodb archive shipping",
			"rman":        "oracle",
		},
		"restore": map[string]any{"cli": true, "webui": true, "decrypt": true},
	})
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	items := history.Recent(50)
	writeJSON(w, map[string]any{"history": items, "items": items})
}

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	cfg := config.Get()
	objs, err := upload.List(cfg)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	var out []map[string]any
	for _, o := range objs {
		key := o.Key
		if strings.HasSuffix(strings.ToLower(key), ".manifest.json") {
			continue
		}
		out = append(out, map[string]any{
			"key": key, "size": o.Size, "modTime": o.ModTime,
			"manifest_key": backup.RemoteManifestKey(key),
		})
	}
	chain, _ := backup.LoadChain(cfg.WorkDir)
	writeJSON(w, map[string]any{
		"objects": out, "backups": out, "count": len(out), "mode": cfg.Destination.Mode,
		"chain": map[string]any{
			"chain_id": chain.ChainID, "engine": chain.Engine,
			"last_full_key": chain.LastFullKey, "last_full_at": chain.LastFullAt,
			"sequence": chain.Sequence,
		},
	})
}

func (s *Server) handleBackupGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method not allowed")
		return
	}
	var body struct {
		Key     string `json:"key"`
		Decrypt bool   `json:"decrypt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Key) == "" {
		writeErr(w, 400, "key required")
		return
	}
	cfg := config.Get()
	_ = os.MkdirAll(cfg.WorkDir, 0o755)
	base := strings.ReplaceAll(body.Key, "/", "_")
	tmp := filepath.Join(cfg.WorkDir, "restore-"+base)
	if err := upload.Get(cfg, body.Key, tmp); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	outPath := tmp
	decrypted := false
	notes := ""
	manTmp := tmp + ".manifest.json"
	if err := upload.Get(cfg, backup.RemoteManifestKey(body.Key), manTmp); err == nil {
		if m, err := backup.ReadLocal(manTmp); err == nil {
			notes = m.Notes
		}
		_ = os.Remove(manTmp)
	}
	wantDecrypt := body.Decrypt || strings.HasSuffix(strings.ToLower(body.Key), ".vbenc") || cfg.Security.Encrypt
	if wantDecrypt {
		key, err := crypto.LoadKeyProtected(cfg.Security.KeyFile)
		if err == nil {
			plain := strings.TrimSuffix(tmp, ".vbenc")
			if plain == tmp {
				plain = tmp + ".decrypted"
			}
			if err := crypto.DecryptFile(tmp, plain, key); err == nil {
				_ = os.Remove(tmp)
				outPath = plain
				decrypted = true
			}
		}
	}
	// Operator-assisted log archive extract + RESTORE-NOTES.txt (no-op for normal dumps)
	backup.MaybeExtractLogArchive(outPath)
	notesFile := outPath + ".RESTORE-NOTES.txt"
	if _, err := os.Stat(notesFile); err != nil {
		notesFile = ""
	}
	extracted := outPath + ".extracted"
	if st, err := os.Stat(extracted); err != nil || !st.IsDir() {
		extracted = ""
	}
	writeJSON(w, map[string]any{
		"ok": true, "path": outPath, "local_path": outPath, "decrypted": decrypted,
		"notes": notes, "notes_file": notesFile, "extracted_dir": extracted,
	})
}

func (s *Server) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeErr(w, 405, "method not allowed")
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Key) == "" {
		writeErr(w, 400, "key required")
		return
	}
	cfg := config.Get()
	if err := upload.Delete(cfg, body.Key); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// Best-effort delete sidecar manifest
	_ = upload.Delete(cfg, backup.RemoteManifestKey(body.Key))
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) handleTestDest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method not allowed")
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	d := config.Destination{}
	str := func(k string) string {
		if v, ok := body[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	d.Mode = str("mode")
	if d.Mode == "" {
		d.Mode = "local"
	}
	d.LocalDir = str("local_dir")
	d.S3Endpoint = str("s3_endpoint")
	d.S3Region = str("s3_region")
	d.S3Bucket = str("s3_bucket")
	d.S3Prefix = str("s3_prefix")
	d.S3AccessKey = str("s3_access_key")
	d.S3SecretKey = str("s3_secret_key")
	d.AzureAccount = str("azure_account")
	d.AzureContainer = str("azure_container")
	d.AzureKey = str("azure_key")
	d.AzurePrefix = str("azure_prefix")
	d.AzureEndpoint = str("azure_endpoint")
	d.WebDAVURL = str("webdav_url")
	d.WebDAVUser = str("webdav_user")
	d.WebDAVPassword = str("webdav_password")
	d.SFTPHost = str("sftp_host")
	d.SFTPUser = str("sftp_user")
	d.SFTPPassword = str("sftp_password")
	d.SFTPKeyFile = str("sftp_key_file")
	d.SFTPPath = str("sftp_path")
	if v, ok := body["sftp_insecure"].(bool); ok {
		d.SFTPInsecure = v
	}
	cfg := config.Get()
	cfg.Destination = d
	if err := upload.Probe(cfg); err != nil {
		writeJSON(w, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "detail": "OK"})
}

func (s *Server) handleTestDB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method not allowed")
		return
	}
	var body struct {
		Type string `json:"type"`
		URI  string `json:"uri"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if strings.TrimSpace(body.URI) == "" {
		writeJSON(w, map[string]any{"ok": false, "detail": "URI required"})
		return
	}
	// Soft probe: type recognized
	t := db.NormalizeType(body.Type)
	if t == "" {
		t = "postgres"
	}
	if !db.Supports(t) && t != "command" {
		writeJSON(w, map[string]any{"ok": false, "detail": "unsupported type " + body.Type})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "detail": "OK (" + t + ")"})
}

func (s *Server) handleTestLicense(w http.ResponseWriter, r *http.Request) {
	cfg := config.Get()
	st, err := license.Check(cfg)
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "allowed": false, "reason": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": st.Allowed, "allowed": st.Allowed, "reason": st.Reason})
}

func (s *Server) handleRunOnce(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method not allowed")
		return
	}
	if s.OnRun == nil {
		writeErr(w, 503, "run not configured")
		return
	}
	go func() {
		_ = s.OnRun()
	}()
	writeJSON(w, map[string]any{"ok": true, "started": true, "at": time.Now().UTC()})
}
