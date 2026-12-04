package db

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// WAL segment names are 24 hex characters (timeline+log+seg).
var walSegName = regexp.MustCompile(`^[0-9A-F]{24}$`)

type pgWALState struct {
	LastName string    `json:"last_name"`
	Updated  time.Time `json:"updated"`
}

// dumpPostgresLog packs new PostgreSQL WAL segments from an archive directory
// into a tar.gz for continuous recovery (PITR foundation).
//
// Configuration (first match wins):
//  1. Options / env PG_WAL_ARCHIVE
//  2. URI query archive_dir=/path
//  3. workDir/pg_wal_archive (if it exists)
//
// Only files with 24-hex WAL names newer than the last shipped name are included.
// Requires a prior full backup base for meaningful PITR restore (documented in manifest notes).
func dumpPostgresLog(workDir, name, uri string, opts Options) (Result, error) {
	archive := strings.TrimSpace(os.Getenv("PG_WAL_ARCHIVE"))
	if archive == "" {
		archive = archiveDirFromURI(uri)
	}
	if archive == "" {
		cand := filepath.Join(workDir, "pg_wal_archive")
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			archive = cand
		}
	}
	if archive == "" {
		return Result{}, fmt.Errorf("postgres log/WAL: set PG_WAL_ARCHIVE or URI ?archive_dir=/path/to/archive (directory of archived WAL segments)")
	}
	st, err := os.Stat(archive)
	if err != nil || !st.IsDir() {
		return Result{}, fmt.Errorf("postgres log/WAL: archive dir %q: %v", archive, err)
	}

	statePath := filepath.Join(workDir, "pg-wal-state.json")
	prev := loadPGWALState(statePath)

	entries, err := os.ReadDir(archive)
	if err != nil {
		return Result{}, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if !walSegName.MatchString(strings.ToUpper(n)) {
			continue
		}
		up := strings.ToUpper(n)
		if prev.LastName != "" && up <= strings.ToUpper(prev.LastName) {
			continue
		}
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.ToUpper(names[i]) < strings.ToUpper(names[j])
	})
	if len(names) == 0 {
		return Result{}, fmt.Errorf("postgres log/WAL: no new segments in %s (last shipped %q)", archive, prev.LastName)
	}

	stage := filepath.Join(workDir, name+"-wal")
	_ = os.RemoveAll(stage)
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(stage)

	var startT, endT time.Time
	for _, n := range names {
		src := filepath.Join(archive, n)
		dst := filepath.Join(stage, n)
		if err := copyFilePath(src, dst); err != nil {
			return Result{}, fmt.Errorf("postgres log/WAL copy %s: %w", n, err)
		}
		if info, e := os.Stat(src); e == nil {
			mt := info.ModTime().UTC()
			if startT.IsZero() || mt.Before(startT) {
				startT = mt
			}
			if endT.IsZero() || mt.After(endT) {
				endT = mt
			}
		}
	}

	out := outPath(workDir, name, ".wal.tar.gz")
	if err := tarGzDir(stage, out); err != nil {
		return Result{}, err
	}

	last := strings.ToUpper(names[len(names)-1])
	_ = savePGWALState(statePath, pgWALState{LastName: last, Updated: time.Now().UTC()})

	info, _ := os.Stat(out)
	res := Result{
		Path:      out,
		Type:      "log",
		SizeBytes: 0,
		Notes:     fmt.Sprintf("PostgreSQL WAL segments %d files; last=%s; archive=%s", len(names), last, archive),
		LogPos:    last,
	}
	if info != nil {
		res.SizeBytes = info.Size()
	}
	if !startT.IsZero() {
		s := startT
		res.RangeStart = &s
	}
	if !endT.IsZero() {
		e := endT
		res.RangeEnd = &e
	}
	return res, nil
}

func archiveDirFromURI(uri string) string {
	u, err := url.Parse(strings.TrimSpace(uri))
	if err != nil {
		if i := strings.Index(uri, "?"); i >= 0 {
			q, _ := url.ParseQuery(uri[i+1:])
			return strings.TrimSpace(q.Get("archive_dir"))
		}
		return ""
	}
	return strings.TrimSpace(u.Query().Get("archive_dir"))
}

func loadPGWALState(path string) pgWALState {
	var s pgWALState
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	_ = json.Unmarshal(b, &s)
	return s
}

func savePGWALState(path string, s pgWALState) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
