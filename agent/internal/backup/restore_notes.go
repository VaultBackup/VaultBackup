package backup

import (
	"log"
	"os"
	"os/exec"
	"strings"
)

// MaybeExtractLogArchive expands shipped log archives and writes RESTORE-NOTES.txt.
// Safe no-op for non-log payloads. Does not automate engine recovery.
func MaybeExtractLogArchive(payload string) {
	lower := strings.ToLower(payload)
	isLog := strings.Contains(lower, ".wal.tar.gz") ||
		strings.Contains(lower, ".binlog.tar.gz") ||
		strings.Contains(lower, ".trn.tar.gz") ||
		strings.Contains(lower, ".oplog.tar.gz") ||
		(strings.HasSuffix(lower, ".tar.gz") && (strings.Contains(lower, "-log") || strings.Contains(lower, "-wal")))
	if !isLog {
		return
	}
	outDir := payload + ".extracted"
	_ = os.RemoveAll(outDir)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		log.Printf("log archive: mkdir %s: %v", outDir, err)
		return
	}
	cmd := exec.Command("tar", "-xzf", payload, "-C", outDir)
	if b, err := cmd.CombinedOutput(); err != nil {
		log.Printf("log archive: extract note: %v (%s)", err, strings.TrimSpace(string(b)))
	} else {
		log.Printf("log archive extracted → %s", outDir)
	}
	notes := "VaultBackup — operator restore notes (log / continuous archive)\n\n" +
		"This object is NOT a full database dump. It is a high-water shipping pack of engine-native logs.\n\n" +
		"Typical order:\n" +
		"  1. Restore a prior FULL (or base) backup for this database.\n" +
		"  2. Extract this archive (already attempted next to the payload if tar is available).\n" +
		"  3. Apply logs with engine tools and a recovery target:\n\n" +
		"Postgres: place WAL for restore_command/pg_wal; set recovery_target_time or LSN; start in recovery.\n" +
		"MySQL: mysqlbinlog … | mysql  (or --start-datetime/--stop-datetime).\n" +
		"SQL Server: RESTORE DATABASE … WITH NORECOVERY; RESTORE LOG … WITH STOPAT='…'.\n" +
		"MongoDB: mongorestore full dump, then oplog replay.\n\n" +
		"See CAPABILITIES.md — restore-to-time is operator-driven on the agent.\n"
	notePath := payload + ".RESTORE-NOTES.txt"
	if err := os.WriteFile(notePath, []byte(notes), 0o644); err != nil {
		log.Printf("log archive: notes: %v", err)
		return
	}
	log.Printf("wrote %s", notePath)
}
