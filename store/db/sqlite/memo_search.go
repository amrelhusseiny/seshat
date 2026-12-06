package sqlite

import (
	"context"
	"database/sql"
	stderrors "errors"
	"log/slog"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

// memoSearchIndexVersion is bumped when the shape of the indexed text or the
// tokenizer changes. A stored database with another value rebuilds memo_fts on
// the next startup, which also repairs an index left behind by a restore.
const memoSearchIndexVersion = 1

// memoSearchTable is the FTS5 table that mirrors memo content. The migration
// and the filter rendering share this name.
const memoSearchTable = "memo_fts"

// ReindexMemoSearch fills memo_fts when it is empty or was built by another
// revision. The triggers keep it current from then on; this is the one-time
// pass over rows that predate the index.
func (d *DB) ReindexMemoSearch(ctx context.Context) error {
	var version int
	err := d.db.QueryRowContext(ctx, `SELECT version FROM memo_search_meta WHERE id = 1`).Scan(&version)
	if err == nil && version == memoSearchIndexVersion {
		return nil
	}
	if err != nil && !stderrors.Is(err, sql.ErrNoRows) {
		return errors.Wrap(err, "failed to read the memo search index version")
	}

	started := time.Now()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin the memo search rebuild")
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM memo_fts`); err != nil {
		return errors.Wrap(err, "failed to clear the memo search index")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT OR REPLACE INTO memo_fts(rowid, content)
		SELECT id, memos_unicode_lower(memos_content_text(content)) FROM memo`); err != nil {
		return errors.Wrap(err, "failed to fill the memo search index")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO memo_search_meta(id, version) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET version = excluded.version`, memoSearchIndexVersion); err != nil {
		return errors.Wrap(err, "failed to record the memo search index version")
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit the memo search rebuild")
	}

	rowCount := 0
	if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM memo_fts`).Scan(&rowCount); err == nil {
		slog.Info("memo search index built",
			slog.Int("rows", rowCount),
			slog.Duration("elapsed", time.Since(started).Round(time.Millisecond)),
		)
	}
	return nil
}

var _ store.MemoSearchIndexer = (*DB)(nil)
