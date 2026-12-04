package db

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDumpPostgresLogPicksNewSegments(t *testing.T) {
	work := t.TempDir()
	arch := filepath.Join(work, "archive")
	if err := os.MkdirAll(arch, 0o755); err != nil {
		t.Fatal(err)
	}
	a := "000000010000000000000001"
	b := "000000010000000000000002"
	if err := os.WriteFile(filepath.Join(arch, a), []byte("wal1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(arch, b), []byte("wal2"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Setenv("PG_WAL_ARCHIVE", arch)
	t.Cleanup(func() { os.Unsetenv("PG_WAL_ARCHIVE") })

	res, err := dumpPostgresLog(work, "test-wal", "postgres://u:p@127.0.0.1:5432/db", Options{BackupType: "log"})
	if err != nil {
		t.Fatalf("first ship: %v", err)
	}
	if res.LogPos != b {
		t.Fatalf("logpos want %s got %s", b, res.LogPos)
	}
	if _, err := os.Stat(res.Path); err != nil {
		t.Fatal(err)
	}
	_, err = dumpPostgresLog(work, "test-wal2", "postgres://u:p@127.0.0.1:5432/db", Options{BackupType: "log"})
	if err == nil {
		t.Fatal("expected no new segments error")
	}
}
