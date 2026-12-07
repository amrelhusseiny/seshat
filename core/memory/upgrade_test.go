package memory

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openRawMemoryDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatalf("open raw memory database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func applyMemoryMigrationsTo(t *testing.T, path, target string) {
	t.Helper()
	db := openRawMemoryDB(t, path)
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS schema_migration (
  version TEXT NOT NULL PRIMARY KEY,
  name TEXT NOT NULL,
  applied_ts BIGINT NOT NULL
)`); err != nil {
		t.Fatalf("create schema_migration: %v", err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	targetNumber := mustMigrationVersionNumber(target)
	for _, m := range migrations {
		if mustMigrationVersionNumber(m.version) > targetNumber {
			break
		}
		if _, err := db.Exec(m.sql); err != nil {
			t.Fatalf("apply migration %s: %v", m.version, err)
		}
		if _, err := db.Exec("INSERT INTO schema_migration (version, name, applied_ts) VALUES (?, ?, ?)", m.version, m.name, 1); err != nil {
			t.Fatalf("record migration %s: %v", m.version, err)
		}
	}
}

func TestOpenWithOptionsBacksUpBeforeMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	applyMemoryMigrationsTo(t, path, "02")
	raw := openRawMemoryDB(t, path)
	if _, err := raw.Exec("INSERT INTO memory_space (uid, name, created_ts, updated_ts) VALUES ('kept', 'Kept', 1, 1)"); err != nil {
		t.Fatalf("seed space: %v", err)
	}
	if err := os.WriteFile(path+".key", make([]byte, secretKeyBytes), 0o600); err != nil {
		t.Fatalf("write credential key: %v", err)
	}

	backupDir := t.TempDir()
	db, err := OpenWithOptions(path, OpenOptions{
		BackupBeforeMigrate: true,
		BackupDir:           backupDir,
		BackupRetention:     3,
		AppVersion:          "test",
	})
	if err != nil {
		t.Fatalf("open with backup: %v", err)
	}
	defer db.Close()
	version, err := db.SchemaVersion(context.Background())
	if err != nil {
		t.Fatalf("schema version: %v", err)
	}
	if version != "05" {
		t.Fatalf("schema version = %q, want 05", version)
	}
	var count int
	if err := db.DB().QueryRow("SELECT COUNT(*) FROM memory_space WHERE uid = 'kept'").Scan(&count); err != nil {
		t.Fatalf("read preserved space: %v", err)
	}
	if count != 1 {
		t.Fatalf("preserved space count = %d, want 1", count)
	}

	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatalf("read backup directory: %v", err)
	}
	var snapshot string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "pre-migration-memory-02-to-05-") {
			snapshot = filepath.Join(backupDir, entry.Name())
		}
	}
	if snapshot == "" {
		t.Fatalf("no pre-migration snapshot in %v", entries)
	}
	for _, name := range []string{"memory.db", "memory.db.key", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(snapshot, name)); err != nil {
			t.Fatalf("snapshot is missing %s: %v", name, err)
		}
	}
	snapshotDB := openRawMemoryDB(t, filepath.Join(snapshot, "memory.db"))
	if err := snapshotDB.QueryRow("SELECT COUNT(*) FROM memory_space WHERE uid = 'kept'").Scan(&count); err != nil {
		t.Fatalf("read snapshot space: %v", err)
	}
	if count != 1 {
		t.Fatalf("snapshot space count = %d, want 1", count)
	}
}

func TestOpenRejectsNewerMemorySchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	applyMemoryMigrationsTo(t, path, "05")
	raw := openRawMemoryDB(t, path)
	if _, err := raw.Exec("INSERT INTO schema_migration (version, name, applied_ts) VALUES ('99', 'future', 1)"); err != nil {
		t.Fatalf("insert future migration: %v", err)
	}
	_, err := Open(path)
	if err == nil || !strings.Contains(err.Error(), "newer than this binary supports") {
		t.Fatalf("open error = %v, want a newer-schema error", err)
	}
}

func TestMemoryMigrationRollsBackEveryPendingStep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	applyMemoryMigrationsTo(t, path, "00")
	raw := openRawMemoryDB(t, path)
	if _, err := raw.Exec(`CREATE TRIGGER fail_five BEFORE INSERT ON schema_migration
WHEN NEW.version = '05'
BEGIN
  SELECT RAISE(ABORT, 'forced migration failure');
END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}

	_, err := Open(path)
	if err == nil || !strings.Contains(err.Error(), "record memory migration 05") {
		t.Fatalf("open error = %v, want the forced failure", err)
	}
	version, err := (&Database{db: raw}).SchemaVersion(context.Background())
	if err != nil {
		t.Fatalf("schema version after rollback: %v", err)
	}
	if version != "00" {
		t.Fatalf("schema version after rollback = %q, want 00", version)
	}
	var exists int
	if err := raw.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'provider_secret'").Scan(&exists); err != nil {
		t.Fatalf("inspect rolled back table: %v", err)
	}
	if exists != 0 {
		t.Fatalf("provider_secret survived a rolled back migration")
	}
}

func TestSchemaVersionComparesNumerically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	db := openRawMemoryDB(t, path)
	if _, err := db.Exec(`
CREATE TABLE schema_migration (
  version TEXT NOT NULL PRIMARY KEY,
  name TEXT NOT NULL,
  applied_ts BIGINT NOT NULL
)`); err != nil {
		t.Fatalf("create schema_migration: %v", err)
	}
	for _, version := range []string{"05", "99", "100"} {
		if _, err := db.Exec("INSERT INTO schema_migration (version, name, applied_ts) VALUES (?, 'test', 1)", version); err != nil {
			t.Fatalf("insert version %s: %v", version, err)
		}
	}
	version, err := (&Database{db: db}).SchemaVersion(context.Background())
	if err != nil {
		t.Fatalf("schema version: %v", err)
	}
	if version != "100" {
		t.Fatalf("schema version = %q, want 100", version)
	}
}
