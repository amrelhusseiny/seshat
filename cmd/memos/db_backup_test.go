package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/internal/backup"
	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/version"
	"github.com/usememos/memos/store"
	"github.com/usememos/memos/store/db"
)

func TestDBBackupAndRestore(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	backupDir := t.TempDir()

	instanceProfile := &profile.Profile{Data: data, Driver: "sqlite", Version: version.GetCurrentVersion()}
	require.NoError(t, instanceProfile.Validate())
	dbDriver, err := db.NewDBDriver(instanceProfile)
	require.NoError(t, err)
	ts := store.New(dbDriver, instanceProfile)
	require.NoError(t, ts.Migrate(ctx))
	user, err := ts.CreateUser(ctx, &store.User{Username: "backup-owner", Role: store.RoleAdmin, PasswordHash: "hash"})
	require.NoError(t, err)
	memo, err := ts.CreateMemo(ctx, &store.Memo{UID: "backup-sentinel", CreatorID: user.ID, Content: "before backup", Visibility: store.Private})
	require.NoError(t, err)

	require.NoError(t, os.MkdirAll(filepath.Join(data, "assets"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(data, "assets", "sentinel.txt"), []byte("attachment sentinel"), 0o600))
	memoryDB, err := memory.Open(filepath.Join(data, "memory.db"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(data, "memory.db.key"), make([]byte, 32), 0o600))
	require.NoError(t, memoryDB.Close())

	original := map[string]string{"data": viper.GetString("data"), "driver": viper.GetString("driver"), "dsn": viper.GetString("dsn")}
	t.Cleanup(func() {
		viper.Set("data", original["data"])
		viper.Set("driver", original["driver"])
		viper.Set("dsn", original["dsn"])
	})
	viper.Set("data", data)
	viper.Set("driver", "sqlite")
	viper.Set("dsn", "")

	require.NoError(t, dbBackupCmd.Flags().Set("out", backupDir))
	t.Cleanup(func() { _ = dbBackupCmd.Flags().Set("out", "") })
	dbBackupCmd.SetContext(ctx)
	t.Cleanup(func() { dbBackupCmd.SetContext(context.Background()) })
	require.NoError(t, runDBBackup(dbBackupCmd))

	manifest, err := backup.ReadManifest(backupDir)
	require.NoError(t, err)
	require.Equal(t, "sqlite", manifest.Driver)
	require.NotEmpty(t, manifest.Schema)
	require.FileExists(t, filepath.Join(backupDir, "memos_prod.db"))
	require.FileExists(t, filepath.Join(backupDir, "memory.db"))
	require.FileExists(t, filepath.Join(backupDir, "memory.db.key"))
	require.FileExists(t, filepath.Join(backupDir, "assets", "sentinel.txt"))
	info, err := os.Stat(filepath.Join(backupDir, "memos_prod.db"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm(), "a snapshot holds the whole database and must be owner-only")

	content := "after backup"
	require.NoError(t, ts.UpdateMemo(ctx, &store.UpdateMemo{ID: memo.ID, Content: &content}))
	require.NoError(t, os.WriteFile(filepath.Join(data, "assets", "sentinel.txt"), []byte("changed"), 0o600))
	require.NoError(t, ts.Close())

	require.NoError(t, dbRestoreCmd.Flags().Set("from", backupDir))
	t.Cleanup(func() { _ = dbRestoreCmd.Flags().Set("from", "") })
	dbRestoreCmd.SetContext(ctx)
	t.Cleanup(func() { dbRestoreCmd.SetContext(context.Background()) })
	require.NoError(t, runDBRestore(dbRestoreCmd))

	restoredDriver, err := db.NewDBDriver(instanceProfile)
	require.NoError(t, err)
	restored := store.New(restoredDriver, instanceProfile)
	t.Cleanup(func() { _ = restored.Close() })
	restoredMemo, err := restored.GetMemo(ctx, &store.FindMemo{UID: &memo.UID})
	require.NoError(t, err)
	require.Equal(t, "before backup", restoredMemo.Content)
	asset, err := os.ReadFile(filepath.Join(data, "assets", "sentinel.txt"))
	require.NoError(t, err)
	require.Equal(t, "attachment sentinel", string(asset))
	require.FileExists(t, filepath.Join(data, "memory.db"))
	require.FileExists(t, filepath.Join(data, "memory.db.key"))
}
