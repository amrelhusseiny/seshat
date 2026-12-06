package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	"github.com/pkg/errors"
	"github.com/spf13/cobra"

	"github.com/usememos/memos/internal/contentcodec"
	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/version"
	"github.com/usememos/memos/store"
	"github.com/usememos/memos/store/db"
)

var (
	dbCmd = &cobra.Command{
		Use:   "db",
		Short: "Maintain the instance database",
	}
	dbCompactCmd = &cobra.Command{
		Use:   "compact",
		Short: "Compress stored memo content and reclaim free SQLite pages",
		Long: "Compact rewrites memo content that is still stored as plain text into the compressed " +
			"storage envelope, then checkpoints the write-ahead log and vacuums the database. The API, " +
			"search, exports and imports always see plain Markdown, so compacting a running instance is " +
			"safe. Run it while the server is stopped or idle: VACUUM needs exclusive access.\n\n" +
			"With --decompress every envelope is expanded back to plain text, which is what a database " +
			"moved to an older binary or inspected by an upstream Memos build needs.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDBCompact(cmd)
		},
	}
)

func init() {
	flags := dbCmd.PersistentFlags()
	flags.String("data", "", "data directory of the instance")
	flags.String("driver", "sqlite", "database driver of the instance (only sqlite is supported)")
	flags.String("dsn", "", "database source name of the instance")

	dbCompactCmd.Flags().Bool("decompress", false, "expand compressed memo content back to plain text")
	dbCompactCmd.Flags().Bool("vacuum", true, "checkpoint and vacuum the SQLite file after rewriting content")

	dbCmd.AddCommand(dbCompactCmd)
	rootCmd.AddCommand(dbCmd)
}

type compactStats struct {
	scanned    int
	rewritten  int
	skipped    int
	beforeSize int64
	afterSize  int64
}

func runDBCompact(cmd *cobra.Command) error {
	decompress, _ := cmd.Flags().GetBool("decompress")
	vacuum, _ := cmd.Flags().GetBool("vacuum")

	instanceProfile := &profile.Profile{
		Data:    flagOrSetting(cmd, "data"),
		Driver:  flagOrSetting(cmd, "driver"),
		DSN:     flagOrSetting(cmd, "dsn"),
		Version: version.GetCurrentVersion(),
		Commit:  version.Commit,
	}
	if err := instanceProfile.Validate(); err != nil {
		return errors.Wrap(err, "failed to validate profile")
	}
	if instanceProfile.Driver != "sqlite" {
		return errors.Errorf("db compact supports the sqlite driver only, got %q", instanceProfile.Driver)
	}
	before, err := databaseFileSize(instanceProfile.DSN)
	if err != nil {
		return err
	}

	dbDriver, err := db.NewDBDriver(instanceProfile)
	if err != nil {
		return errors.Wrap(err, "failed to create database driver")
	}
	defer dbDriver.Close()
	storeInstance := store.New(dbDriver, instanceProfile)
	if err := storeInstance.CheckSchemaCurrent(cmd.Context()); err != nil {
		return err
	}

	stats := compactStats{beforeSize: before}
	if err := rewriteMemoContent(cmd.Context(), dbDriver.GetDB(), decompress, &stats); err != nil {
		return err
	}
	if vacuum {
		if err := compactDatabase(cmd.Context(), dbDriver.GetDB()); err != nil {
			return err
		}
	}
	stats.afterSize, err = databaseFileSize(instanceProfile.DSN)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "memo content: %d scanned, %d rewritten, %d already optimal\n", stats.scanned, stats.rewritten, stats.skipped)
	fmt.Fprintf(cmd.OutOrStdout(), "database: %s -> %s\n", formatBytes(stats.beforeSize), formatBytes(stats.afterSize))
	return nil
}

// rewriteMemoContent walks every memo and replaces its content only when the
// stored value differs from the wanted form. The update is compare-and-swap on
// the old value, so a concurrent edit is never overwritten.
func rewriteMemoContent(ctx context.Context, database *sql.DB, decompress bool, stats *compactStats) error {
	rows, err := database.QueryContext(ctx, "SELECT `id`, `content`, typeof(`content`) FROM `memo` ORDER BY `id`")
	if err != nil {
		return errors.Wrap(err, "failed to list memo content")
	}
	defer func() { _ = rows.Close() }()
	type pending struct {
		id      int64
		old     any
		updated any
	}
	batch := make([]pending, 0, 200)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		tx, err := database.BeginTx(ctx, nil)
		if err != nil {
			return errors.Wrap(err, "failed to start content rewrite transaction")
		}
		defer func() { _ = tx.Rollback() }()
		for _, item := range batch {
			if _, err := tx.ExecContext(ctx, "UPDATE `memo` SET `content` = ? WHERE `id` = ? AND `content` = ?", item.updated, item.id, item.old); err != nil {
				return errors.Wrapf(err, "failed to rewrite content of memo %d", item.id)
			}
		}
		if err := tx.Commit(); err != nil {
			return errors.Wrap(err, "failed to commit content rewrite")
		}
		batch = batch[:0]
		return nil
	}

	for rows.Next() {
		var id int64
		var stored []byte
		var kind string
		if err := rows.Scan(&id, &stored, &kind); err != nil {
			return errors.Wrap(err, "failed to scan memo content")
		}
		stats.scanned++
		// Bind the old value with its stored type so the compare-and-swap
		// matches a legacy TEXT row and a BLOB envelope alike.
		var old any
		if kind == "blob" {
			old = stored
		} else {
			old = string(stored)
		}
		var wanted any
		if decompress {
			raw, err := contentcodec.Decode(stored)
			if err != nil {
				return errors.Wrapf(err, "memo %d holds an unreadable compressed value", id)
			}
			if kind == "text" && string(raw) == string(stored) {
				stats.skipped++
				continue
			}
			wanted = string(raw)
		} else {
			if contentcodec.IsCompressed(stored) {
				stats.skipped++
				continue
			}
			encoded := contentcodec.Encode(stored)
			if !contentcodec.IsCompressed(encoded) {
				stats.skipped++
				continue
			}
			wanted = encoded
		}
		batch = append(batch, pending{id: id, old: old, updated: wanted})
		stats.rewritten++
		if len(batch) == cap(batch) {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return errors.Wrap(err, "failed to read memo content")
	}
	return flush()
}

// compactDatabase checkpoints the write-ahead log, asks SQLite to refresh its
// query planner statistics, and rebuilds the file without free pages.
func compactDatabase(ctx context.Context, database *sql.DB) error {
	if _, err := database.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return errors.Wrap(err, "failed to checkpoint the write-ahead log")
	}
	if _, err := database.ExecContext(ctx, "PRAGMA optimize"); err != nil {
		return errors.Wrap(err, "failed to optimize the database")
	}
	if _, err := database.ExecContext(ctx, "VACUUM"); err != nil {
		return errors.Wrap(err, "failed to vacuum the database")
	}
	// VACUUM writes through the WAL too; checkpoint again so the file on disk
	// is complete and the reported after-size is the real footprint.
	if _, err := database.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return errors.Wrap(err, "failed to checkpoint after vacuum")
	}
	return nil
}

func databaseFileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, errors.Wrapf(err, "failed to stat %s", path)
	}
	size := info.Size()
	// A checkpointed database has no meaningful -wal, but include one that is
	// present so the before figure is honest.
	if wal, err := os.Stat(path + "-wal"); err == nil {
		size += wal.Size()
	}
	return size, nil
}

func formatBytes(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f %ciB", float64(size)/float64(div), "KMGTPE"[exp]), ".0")
}
