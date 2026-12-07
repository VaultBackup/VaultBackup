package webui

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vaultbackup/agent/internal/backup"
	"github.com/vaultbackup/agent/internal/config"
	"github.com/vaultbackup/agent/internal/crypto"
	"github.com/vaultbackup/agent/internal/db"
	"github.com/vaultbackup/agent/internal/health"
	"github.com/vaultbackup/agent/internal/upload"
)

func (s *Server) handleTools(w http.ResponseWriter, r *http.Request) {
	cfg := config.Get()
	dbProbe := health.ProbeDB(cfg)
	writeJSON(w, map[string]any{"tools": dbProbe.Tools, "detail": dbProbe.Detail})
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
	body.Type = strings.TrimSpace(body.Type)
	body.URI = strings.TrimSpace(body.URI)
	if body.Type == "" || body.URI == "" {
		writeErr(w, 400, "type and uri required")
		return
	}
	res := health.ProbeURI(body.Type, body.URI)
	writeJSON(w, map[string]any{"ok": res.OK, "status": res.Status, "latencyMs": res.LatencyMs, "detail": res.Detail})
}

func (s *Server) handleTerms(w http.ResponseWriter, r *http.Request) {
	cfg := config.Get()
	accepted := cfg.TermsAccepted && cfg.TermsVersion == TermsVersion
	writeJSON(w, map[string]any{"version": TermsVersion, "text": TermsText, "accepted": accepted, "accepted_version": cfg.TermsVersion, "needs_acceptance": !accepted})
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"ok": true, "os": runtime.GOOS, "arch": runtime.GOARCH, "version": s.Version,
		"engines": db.Capabilities(), "storage": upload.Modes(), "data_plane": "direct", "terms": TermsVersion,
		"catalog": map[string]any{
			"version":  backup.FormatVersion,
			"kinds":    []string{backup.KindFull, backup.KindSchema, backup.KindIncr, backup.KindLog},
			"reserved": []string{backup.KindDiff},
			"sidecar":  ".manifest.json", "chain_file": "chain.json",
			"incremental": "files only (mtime/size)",
			"log_shipping": "postgres/mysql/mssql/mongodb archive dirs",
			"pitr": "operator-driven (restore full + apply logs)",
		},
		"restore": map[string]any{"cli": true, "webui": true, "decrypt": true, "log_notes": true},
	})
}

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	cfg := config.Get()
	objs, err := upload.List(cfg, "")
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
			"last_log_key": chain.LastLogKey, "last_log_pos": chain.LastLogPos,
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
	saved := config.Get().Destination
	if d.S3SecretKey == "" || containsMask(d.S3SecretKey) {
		d.S3SecretKey = saved.S3SecretKey
	}
	if d.AzureKey == "" || containsMask(d.AzureKey) {
		d.AzureKey = saved.AzureKey
	}
	if d.WebDAVPassword == "" || containsMask(d.WebDAVPassword) {
		d.WebDAVPassword = saved.WebDAVPassword
	}
	if d.SFTPPassword == "" || containsMask(d.SFTPPassword) {
		d.SFTPPassword = saved.SFTPPassword
	}
	if d.S3AccessKey == "" {
		d.S3AccessKey = saved.S3AccessKey
	}
	res := upload.ProbeDestination(d)
	writeJSON(w, map[string]any{"ok": res.OK, "status": res.Status, "latencyMs": res.LatencyMs, "detail": res.Detail, "mode": res.Mode})
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	if len(faviconBytes) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/x-icon")
	_, _ = w.Write(faviconBytes)
}

func (s *Server) handleIconPNG(w http.ResponseWriter, r *http.Request) {
	if len(iconPNGBytes) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(iconPNGBytes)
}
