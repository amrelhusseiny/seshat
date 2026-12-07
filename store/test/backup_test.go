package test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/store"
	storedb "github.com/usememos/memos/store/db"
)

func TestSQLitePreMigrationBackup(t *testing.T) {
	if getDriverFromEnv() != "sqlite" {
		t.Skip("automatic pre-migration backups are SQLite only")
	}
	ctx := context.Background()
	dir := t.TempDir()
	instanceProfile := &profile.Profile{
		Data:                dir,
		DSN:                 filepath.Join(dir, "memos_prod.db"),
		Driver:              "sqlite",
		Version:             "test",
		BackupBeforeMigrate: true,
		BackupDir:           filepath.Join(dir, "backups"),
		BackupRetention:     2,
	}
	dbDriver, err := storedb.NewDBDriver(instanceProfile)
	require.NoError(t, err)
	ts := store.New(dbDriver, instanceProfile)
	t.Cleanup(func() { _ = ts.Close() })
	require.NoError(t, ts.Migrate(ctx))

	user, err := createTestingHostUser(ctx, ts)
	require.NoError(t, err)
	_, err = ts.CreateMemo(ctx, &store.Memo{
		UID: "pre-migration-sentinel", CreatorID: user.ID, Content: "preserve me", Visibility: store.Private,
	})
	require.NoError(t, err)

	// Replaying the calendar migrations over the same schema exercises the
	// same backup path as a real upgrade without fabricating an old database.
	setSchemaVersion(ctx, t, ts, "0.31.8")
	require.NoError(t, ts.Migrate(ctx))

	entries, err := os.ReadDir(filepath.Join(dir, "backups"))
	require.NoError(t, err)
	var snapshotDir string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "pre-migration-memos-0.31.8-to-") {
			snapshotDir = filepath.Join(dir, "backups", entry.Name())
		}
	}
	require.NotEmpty(t, snapshotDir, "expected a pre-migration snapshot in %v", entries)
	require.FileExists(t, filepath.Join(snapshotDir, "manifest.json"))
	require.FileExists(t, filepath.Join(snapshotDir, "memos_prod.db"))

	snapshot, err := sql.Open("sqlite", filepath.Join(snapshotDir, "memos_prod.db"))
	require.NoError(t, err)
	defer snapshot.Close()
	var content string
	require.NoError(t, snapshot.QueryRow("SELECT content FROM memo WHERE uid = 'pre-migration-sentinel'").Scan(&content))
	require.Equal(t, "preserve me", content)
}
