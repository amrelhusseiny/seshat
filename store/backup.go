package store

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/internal/backup"
)

// backupBeforeMigration writes a consistent snapshot of the SQLite database
// before a schema change. It is the rollback path for a release that migrates
// successfully but then cannot serve, because the previous binary refuses a
// newer schema by design.
//
// PostgreSQL and MySQL are not snapshotted here: their dump tools are external
// and the data may not fit on the application volume. The caller gets a warning
// instead, and the deployment docs require a dump before an upgrade.
func (s *Store) backupBeforeMigration(ctx context.Context, from, to string) error {
	if !s.profile.BackupBeforeMigrate {
		return nil
	}
	if s.profile.Driver != "sqlite" {
		slog.Warn("automatic pre-migration backup is SQLite only; dump the database before upgrading",
			slog.String("driver", s.profile.Driver),
			slog.String("from", from),
			slog.String("to", to),
		)
		return nil
	}

	dir := s.profile.BackupDir
	if dir == "" {
		dir = backup.DefaultDir(s.profile.Data)
	}
	now := time.Now().UTC()
	name := fmt.Sprintf("pre-migration-memos-%s-to-%s-%s", backup.SafeName(from), backup.SafeName(to), backup.Timestamp(now))
	planDir := filepath.Join(dir, name)
	if err := os.MkdirAll(planDir, 0o700); err != nil {
		return errors.Wrap(err, "create pre-migration backup directory")
	}

	databaseFile := filepath.Base(s.profile.DSN)
	if databaseFile == "" || databaseFile == "." {
		databaseFile = "memos_prod.db"
	}
	dest := filepath.Join(planDir, databaseFile)
	if err := backup.Snapshot(ctx, s.driver.GetDB(), dest); err != nil {
		return errors.Wrap(err, "write pre-migration backup")
	}
	entry, err := backup.Describe(dest)
	if err != nil {
		return err
	}
	if err := backup.WriteManifest(planDir, backup.Manifest{
		CreatedAt: now,
		App:       s.profile.Version,
		Driver:    s.profile.Driver,
		Schema:    to,
		Files:     []backup.File{entry},
	}); err != nil {
		return err
	}
	if err := backup.Prune(dir, "pre-migration-memos-", s.profile.BackupRetention); err != nil {
		slog.Warn("could not prune old pre-migration backups", slog.String("directory", dir), slog.String("error", err.Error()))
	}
	slog.Info("pre-migration backup written",
		slog.String("path", planDir),
		slog.String("from", from),
		slog.String("to", to),
	)
	return nil
}
