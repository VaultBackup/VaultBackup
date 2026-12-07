package db

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Generic high-water state for archive-directory log shipping (MySQL/MSSQL/Mongo).
type archiveShipState struct {
	LastName string    `json:"last_name"`
	Updated  time.Time `json:"updated"`
}

func loadArchiveShipState(path string) archiveShipState {
	var s archiveShipState
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	_ = json.Unmarshal(b, &s)
	return s
}

func saveArchiveShipState(path string, s archiveShipState) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func resolveArchiveDir(workDir, envKey, uri, fallbackSubdir string) (string, error) {
	archive := strings.TrimSpace(os.Getenv(envKey))
	if archive == "" {
		archive = archiveDirFromURI(uri)
	}
	if archive == "" {
		cand := filepath.Join(workDir, fallbackSubdir)
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			archive = cand
		}
	}
	if archive == "" {
		return "", fmt.Errorf("set %s or URI ?archive_dir=/path/to/archive", envKey)
	}
	st, err := os.Stat(archive)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("archive dir %q: %v", archive, err)
	}
	return archive, nil
}

// shipArchiveFiles packs new files from archive matching nameOK into outExt tar.gz.
func shipArchiveFiles(workDir, name, archive, stateFile, label, outExt string, nameOK func(string) bool) (Result, error) {
	statePath := filepath.Join(workDir, stateFile)
	prev := loadArchiveShipState(statePath)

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
		if !nameOK(n) {
			continue
		}
		if prev.LastName != "" && strings.ToLower(n) <= strings.ToLower(prev.LastName) {
			continue
		}
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.ToLower(names[i]) < strings.ToLower(names[j])
	})
	if len(names) == 0 {
		return Result{}, fmt.Errorf("%s: no new files in %s (last shipped %q)", label, archive, prev.LastName)
	}

	stage := filepath.Join(workDir, name+"-logship")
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
			return Result{}, fmt.Errorf("copy %s: %w", n, err)
		}
		if info, err := os.Stat(src); err == nil {
			mt := info.ModTime()
			if startT.IsZero() || mt.Before(startT) {
				startT = mt
			}
			if endT.IsZero() || mt.After(endT) {
				endT = mt
			}
		}
	}

	out := outPath(workDir, name, outExt)
	if err := tarGzDir(stage, out); err != nil {
		return Result{}, err
	}

	last := names[len(names)-1]
	_ = saveArchiveShipState(statePath, archiveShipState{LastName: last, Updated: time.Now().UTC()})

	info, _ := os.Stat(out)
	res := Result{
		Path:   out,
		Type:   "log",
		Notes:  fmt.Sprintf("%s: %d files; last=%s; archive=%s", label, len(names), last, archive),
		LogPos: last,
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

// MySQL / MariaDB binary log names: mysql-bin.000123, mariadb-bin.000001, binlog.000042
var mysqlBinlogName = regexp.MustCompile(`(?i)^(?:mysql-bin|mariadb-bin|binlog)\.[0-9]+$`)

// dumpMySQLLog ships new binlog files from an archive directory.
// Config: MY_BINLOG_ARCHIVE or URI ?archive_dir= (directory of flushed binlogs).
func dumpMySQLLog(workDir, name, uri string, opts Options) (Result, error) {
	archive, err := resolveArchiveDir(workDir, "MY_BINLOG_ARCHIVE", uri, "mysql_binlog_archive")
	if err != nil {
		return Result{}, fmt.Errorf("mysql binlog: %w", err)
	}
	return shipArchiveFiles(workDir, name, archive, "mysql-binlog-state.json",
		"MySQL/MariaDB binlog", ".binlog.tar.gz",
		func(n string) bool { return mysqlBinlogName.MatchString(n) })
}

// SQL Server transaction log backup files: *.trn, *.bak with LOG in name, or *.log
var mssqlLogName = regexp.MustCompile(`(?i).+\.(trn|log)$`)

// dumpMSSQLLog ships new transaction-log backup files from an archive directory.
// Config: MSSQL_LOG_ARCHIVE or URI ?archive_dir= (directory of BACKUP LOG artifacts).
func dumpMSSQLLog(workDir, name, uri string, opts Options) (Result, error) {
	archive, err := resolveArchiveDir(workDir, "MSSQL_LOG_ARCHIVE", uri, "mssql_log_archive")
	if err != nil {
		return Result{}, fmt.Errorf("mssql log: %w", err)
	}
	return shipArchiveFiles(workDir, name, archive, "mssql-log-state.json",
		"SQL Server log backup", ".trn.tar.gz",
		func(n string) bool {
			if mssqlLogName.MatchString(n) {
				return true
			}
			lower := strings.ToLower(n)
			return strings.HasSuffix(lower, ".bak") && (strings.Contains(lower, "_log") || strings.Contains(lower, "-log") || strings.Contains(lower, "logbackup"))
		})
}

// MongoDB oplog dump artifacts: oplog.bson, oplog.rs/*.bson, *.oplog.bson
var mongoOplogName = regexp.MustCompile(`(?i)(^oplog\.bson$)|(^oplog\..+\.bson$)|(.+\.oplog\.bson$)`)

// dumpMongoLog ships new oplog dump files from an archive directory.
// Config: MONGO_OPLOG_ARCHIVE or URI ?archive_dir= (directory of mongodump --oplog artifacts).
func dumpMongoLog(workDir, name, uri string, opts Options) (Result, error) {
	archive, err := resolveArchiveDir(workDir, "MONGO_OPLOG_ARCHIVE", uri, "mongo_oplog_archive")
	if err != nil {
		return Result{}, fmt.Errorf("mongo oplog: %w", err)
	}
	return shipArchiveFiles(workDir, name, archive, "mongo-oplog-state.json",
		"MongoDB oplog", ".oplog.tar.gz",
		func(n string) bool {
			if mongoOplogName.MatchString(n) {
				return true
			}
			lower := strings.ToLower(n)
			return strings.HasPrefix(lower, "oplog") && (strings.HasSuffix(lower, ".bson") || strings.HasSuffix(lower, ".gz"))
		})
}
