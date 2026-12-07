package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/spf13/cobra"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/internal/backup"
	"github.com/usememos/memos/internal/processlock"
	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/version"
	"github.com/usememos/memos/store"
	"github.com/usememos/memos/store/db"
)

var (
	dbBackupCmd = &cobra.Command{
		Use:   "backup",
		Short: "Write a consistent backup of the SQLite data",
		Long: "Backup writes a consistent snapshot of memos_prod.db and memory.db, copies the " +
			"memory credential key, and includes locally stored attachments unless --skip-assets " +
			"is set. The snapshot is safe while the server runs; stop it for a fully atomic copy " +
			"of the database and attachment files together.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDBBackup(cmd)
		},
	}
	dbRestoreCmd = &cobra.Command{
		Use:   "restore",
		Short: "Restore SQLite data from a backup directory",
		Long: "Restore verifies a backup manifest, then replaces the current database, memory " +
			"database, credential key and local attachments. Stop the server first. Existing " +
			"files are moved to backups/pre-restore-<timestamp> instead of being deleted.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDBRestore(cmd)
		},
	}
)

func init() {
	dbBackupCmd.Flags().String("out", "", "backup directory (default <data>/backups/manual-<timestamp>)")
	dbBackupCmd.Flags().Bool("skip-assets", false, "do not copy locally stored attachments")
	dbRestoreCmd.Flags().String("from", "", "backup directory to restore")
	if err := dbRestoreCmd.MarkFlagRequired("from"); err != nil {
		panic(err)
	}
	dbCmd.AddCommand(dbBackupCmd, dbRestoreCmd)
}

func dbProfile(cmd *cobra.Command) (*profile.Profile, error) {
	instanceProfile := &profile.Profile{
		Data:    flagOrSetting(cmd, "data"),
		Driver:  flagOrSetting(cmd, "driver"),
		DSN:     flagOrSetting(cmd, "dsn"),
		Version: version.GetCurrentVersion(),
		Commit:  version.Commit,
	}
	if err := instanceProfile.Validate(); err != nil {
		return nil, errors.Wrap(err, "failed to validate profile")
	}
	if instanceProfile.Driver != "sqlite" {
		return nil, errors.Errorf("db backup and restore support the sqlite driver only, got %q; use pg_dump or mysqldump for an external database", instanceProfile.Driver)
	}
	return instanceProfile, nil
}

func runDBBackup(cmd *cobra.Command) error {
	instanceProfile, err := dbProfile(cmd)
	if err != nil {
		return err
	}
	out, _ := cmd.Flags().GetString("out")
	skipAssets, _ := cmd.Flags().GetBool("skip-assets")
	now := time.Now().UTC()
	if out == "" {
		base := flagOrSetting(cmd, "backup-dir")
		if base == "" {
			base = backup.DefaultDir(instanceProfile.Data)
		}
		out = filepath.Join(base, "manual-"+backup.Timestamp(now))
	}
	if _, err := os.Stat(filepath.Join(out, backup.ManifestName)); err == nil {
		return errors.Errorf("backup directory %s already contains a manifest; choose a new directory", out)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "inspect backup directory")
	}
	if err := os.MkdirAll(out, 0o700); err != nil {
		return errors.Wrap(err, "create backup directory")
	}
	if err := os.Chmod(out, 0o700); err != nil {
		return errors.Wrap(err, "restrict backup directory")
	}

	if _, err := os.Stat(instanceProfile.DSN); err != nil {
		return errors.Wrapf(err, "main database %s is not readable", instanceProfile.DSN)
	}
	dbDriver, err := db.NewDBDriver(instanceProfile)
	if err != nil {
		return errors.Wrap(err, "failed to create database driver")
	}
	defer dbDriver.Close()
	storeInstance := store.New(dbDriver, instanceProfile)
	basic, err := storeInstance.GetInstanceBasicSetting(cmd.Context())
	if err != nil {
		return errors.Wrap(err, "read database schema version")
	}

	files := []backup.File{}
	mainDest := filepath.Join(out, filepath.Base(instanceProfile.DSN))
	if err := backup.Snapshot(cmd.Context(), dbDriver.GetDB(), mainDest); err != nil {
		return err
	}
	entry, err := backup.Describe(mainDest)
	if err != nil {
		return err
	}
	files = append(files, entry)

	memoryPath := filepath.Join(instanceProfile.Data, "memory.db")
	if _, err := os.Stat(memoryPath); err == nil {
		memoryDest := filepath.Join(out, "memory.db")
		if err := memory.BackupTo(cmd.Context(), memoryPath, memoryDest); err != nil {
			return err
		}
		entry, err := backup.Describe(memoryDest)
		if err != nil {
			return err
		}
		files = append(files, entry)
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "inspect memory database")
	}

	keyPath := memoryPath + ".key"
	if _, err := os.Stat(keyPath); err == nil {
		entry, err := backup.Copy(keyPath, filepath.Join(out, filepath.Base(keyPath)))
		if err != nil {
			return err
		}
		files = append(files, entry)
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "inspect memory credential key")
	}

	if !skipAssets {
		assetsPath := filepath.Join(instanceProfile.Data, "assets")
		assetFiles, err := backup.CopyTree(assetsPath, filepath.Join(out, "assets"))
		if err != nil {
			return err
		}
		files = append(files, assetFiles...)
	}

	if err := backup.WriteManifest(out, backup.Manifest{
		CreatedAt: now,
		App:       instanceProfile.Version,
		Driver:    instanceProfile.Driver,
		Schema:    basic.SchemaVersion,
		Files:     files,
	}); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "backup written to %s\n", out)
	return nil
}

func runDBRestore(cmd *cobra.Command) error {
	instanceProfile, err := dbProfile(cmd)
	if err != nil {
		return err
	}
	from, _ := cmd.Flags().GetString("from")
	if from == "" {
		return errors.New("--from is required")
	}
	manifest, err := backup.ReadManifest(from)
	if err != nil {
		return err
	}
	if err := verifyManifest(from, manifest); err != nil {
		return err
	}
	held, err := processlock.Held(filepath.Join(instanceProfile.Data, ".memos.lock"))
	if err != nil {
		return errors.Wrap(err, "check whether the server is running")
	}
	if held {
		return errors.New("the server is running; stop it before restoring")
	}

	mainSource, err := findMainDatabase(from, manifest, filepath.Base(instanceProfile.DSN))
	if err != nil {
		return err
	}
	if _, err := os.Stat(instanceProfile.DSN); err == nil {
		if err := ensureDatabaseStopped(cmd.Context(), instanceProfile.DSN); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "inspect current database")
	}
	memoryPath := filepath.Join(instanceProfile.Data, "memory.db")
	if _, err := os.Stat(memoryPath); err == nil {
		if err := ensureDatabaseStopped(cmd.Context(), memoryPath); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.Wrap(err, "inspect current memory database")
	}

	preRestore := filepath.Join(backup.DefaultDir(instanceProfile.Data), "pre-restore-"+backup.Timestamp(time.Now()))
	if err := os.MkdirAll(preRestore, 0o700); err != nil {
		return errors.Wrap(err, "create pre-restore directory")
	}
	paths := []string{instanceProfile.DSN, instanceProfile.DSN + "-wal", instanceProfile.DSN + "-shm", instanceProfile.DSN + "-journal"}
	paths = append(paths, memoryPath, memoryPath+"-wal", memoryPath+"-shm", memoryPath+"-journal", memoryPath+".key", filepath.Join(instanceProfile.Data, "assets"))
	for _, path := range paths {
		if err := moveAside(path, preRestore); err != nil {
			return err
		}
	}

	if _, err := backup.Copy(mainSource, instanceProfile.DSN); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(from, "memory.db")); err == nil {
		if _, err := backup.Copy(filepath.Join(from, "memory.db"), memoryPath); err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Join(from, "memory.db.key")); err == nil {
		if _, err := backup.Copy(filepath.Join(from, "memory.db.key"), memoryPath+".key"); err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Join(from, "assets")); err == nil {
		if _, err := backup.CopyTree(filepath.Join(from, "assets"), filepath.Join(instanceProfile.Data, "assets")); err != nil {
			return err
		}
	}
	fmt.Fprintf(cmd.OutOrStdout(), "restored %s into %s\n", from, instanceProfile.Data)
	fmt.Fprintf(cmd.OutOrStdout(), "previous files were moved to %s\n", preRestore)
	return nil
}

func verifyManifest(dir string, manifest *backup.Manifest) error {
	root := filepath.Clean(dir)
	for _, entry := range manifest.Files {
		path := filepath.Clean(filepath.Join(root, filepath.FromSlash(entry.Name)))
		if path != root && !strings.HasPrefix(path, root+string(filepath.Separator)) {
			return errors.Errorf("backup manifest names a file outside the backup directory: %s", entry.Name)
		}
		info, err := os.Stat(path)
		if err != nil {
			return errors.Wrapf(err, "backup file %s is missing", entry.Name)
		}
		if entry.Size > 0 && info.Size() != entry.Size {
			return errors.Errorf("backup file %s has size %d, manifest says %d", entry.Name, info.Size(), entry.Size)
		}
		if entry.SHA256 == "" {
			continue
		}
		actual, err := backup.Describe(path)
		if err != nil {
			return err
		}
		if actual.SHA256 != entry.SHA256 {
			return errors.Errorf("backup file %s checksum does not match the manifest", entry.Name)
		}
	}
	return nil
}

func findMainDatabase(dir string, manifest *backup.Manifest, wanted string) (string, error) {
	if wanted != "" {
		if _, err := os.Stat(filepath.Join(dir, wanted)); err == nil {
			return filepath.Join(dir, wanted), nil
		}
	}
	for _, entry := range manifest.Files {
		name := filepath.ToSlash(entry.Name)
		if filepath.Base(name) == "memory.db" || filepath.Base(name) == "memory.db.key" || filepath.Dir(name) != "." {
			continue
		}
		if filepath.Ext(name) == ".db" {
			return filepath.Join(dir, filepath.FromSlash(name)), nil
		}
	}
	return "", errors.New("the backup does not contain a main database file")
}

func ensureDatabaseStopped(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(0)")
	if err != nil {
		return errors.Wrap(err, "open database for lock check")
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return errors.Wrap(err, "connect for lock check")
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return errors.New("the database is in use; stop the server before restoring")
	}
	_, _ = conn.ExecContext(ctx, "ROLLBACK")
	return nil
}

func moveAside(path, dir string) error {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return errors.Wrapf(err, "inspect %s", path)
	}
	target := filepath.Join(dir, filepath.Base(path))
	if err := os.Rename(path, target); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return errors.Wrap(err, "create pre-restore directory")
	}
	if _, err := backup.Copy(path, target); err != nil {
		return err
	}
	return os.RemoveAll(path)
}
