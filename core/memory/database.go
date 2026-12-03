package memory

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/provider"

	// The memory database is SQLite, always, whatever driver the Memos
	// database uses. modernc.org/sqlite is pure Go, so the binary stays
	// static and the memory subsystem needs no C toolchain or extension.
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Database is the memory.db handle. It is safe for concurrent use; the
// underlying *sql.DB serialises writes through SQLite.
type Database struct {
	db *sql.DB

	// now is replaceable in tests so timestamps are deterministic.
	now func() time.Time

	// gatewayMu guards the per-role gateway cache. One gateway per role and
	// configuration means every caller - workers, search - shares the same
	// concurrency budget and rate limiter. Building a second gateway for the
	// same provider would silently double the allowed concurrency.
	gatewayMu sync.Mutex
	gateways  map[ProviderKind]cachedGateway

	// keyPath is the credential key file beside the database. The box is
	// opened on first use so an instance that never stores a key still works
	// on a read-only volume.
	keyPath    string
	secretOnce sync.Once
	secretBox  *secretBox
	secretErr  error
}

type cachedGateway struct {
	signature string
	gateway   *provider.Gateway
}

// Open opens or creates the memory database at dsn and applies pending schema
// migrations. The DSN is a file path; SQLite pragmas are appended here so a
// caller cannot accidentally disable WAL or the busy timeout.
func Open(dsn string) (*Database, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("memory database path is required")
	}
	params := "?_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=mmap_size(0)"
	db, err := sql.Open("sqlite", dsn+params)
	if err != nil {
		return nil, errors.Wrapf(err, "open memory database at %s", dsn)
	}
	database := &Database{
		db:       db,
		now:      time.Now,
		gateways: map[ProviderKind]cachedGateway{},
		keyPath:  secretKeyPath(dsn),
	}
	if err := database.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	// The database holds every projection, chunk and vector. The data
	// directory is group-restricted, and the file itself is owner-only.
	if database.keyPath != "" {
		_ = os.Chmod(dsn, 0o600)
	}
	return database, nil
}

// Close closes the database.
func (d *Database) Close() error {
	return d.db.Close()
}

// DB exposes the handle for tests and for future modules in this package.
func (d *Database) DB() *sql.DB {
	return d.db
}

// SchemaVersion returns the latest applied migration version.
func (d *Database) SchemaVersion(ctx context.Context) (string, error) {
	var version string
	err := d.db.QueryRowContext(ctx, "SELECT version FROM schema_migration ORDER BY version DESC LIMIT 1").Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errors.Wrap(err, "read memory schema version")
	}
	return version, nil
}

type migration struct {
	version string
	name    string
	sql     string
}

// migrate applies every embedded migration that has not run yet. Each file is
// applied in its own transaction, and the version row is written in the same
// transaction, so a failed migration leaves the database exactly where it was.
func (d *Database) migrate(ctx context.Context) error {
	if _, err := d.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migration (
  version TEXT NOT NULL PRIMARY KEY,
  name TEXT NOT NULL,
  applied_ts BIGINT NOT NULL
)`); err != nil {
		return errors.Wrap(err, "create memory schema_migration")
	}
	applied, err := d.appliedMigrations(ctx)
	if err != nil {
		return err
	}
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		if err := d.applyMigration(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

func (d *Database) appliedMigrations(ctx context.Context) (map[string]bool, error) {
	rows, err := d.db.QueryContext(ctx, "SELECT version FROM schema_migration")
	if err != nil {
		return nil, errors.Wrap(err, "list applied memory migrations")
	}
	defer rows.Close()
	applied := map[string]bool{}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, errors.Wrap(err, "scan applied memory migration")
		}
		applied[version] = true
	}
	return applied, rows.Err()
}

func (d *Database) applyMigration(ctx context.Context, m migration) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrapf(err, "begin memory migration %s", m.version)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		return errors.Wrapf(err, "apply memory migration %s (%s)", m.version, m.name)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migration (version, name, applied_ts) VALUES (?, ?, ?)", m.version, m.name, d.now().Unix()); err != nil {
		return errors.Wrapf(err, "record memory migration %s", m.version)
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrapf(err, "commit memory migration %s", m.version)
	}
	return nil
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, errors.Wrap(err, "read embedded memory migrations")
	}
	migrations := make([]migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, name, ok := strings.Cut(strings.TrimSuffix(entry.Name(), ".sql"), "__")
		if !ok || version == "" || name == "" {
			return nil, errors.Errorf("memory migration %q is not named NN__description.sql", entry.Name())
		}
		body, err := migrationFS.ReadFile(path.Join("migrations", entry.Name()))
		if err != nil {
			return nil, errors.Wrapf(err, "read memory migration %s", entry.Name())
		}
		migrations = append(migrations, migration{version: version, name: name, sql: string(body)})
	}
	sort.Slice(migrations, func(i, j int) bool {
		left, _ := strconv.Atoi(migrations[i].version)
		right, _ := strconv.Atoi(migrations[j].version)
		return left < right
	})
	return migrations, nil
}

// Backup writes a consistent snapshot of the memory database to dest using
// SQLite's VACUUM INTO, which includes committed WAL pages without stopping
// readers or writers. The file is a standalone database, not a copy of the
// live files.
func (d *Database) Backup(ctx context.Context, dest string) error {
	if strings.TrimSpace(dest) == "" {
		return errors.New("backup destination is required")
	}
	// VACUUM INTO accepts a string literal only, not a bound parameter.
	quoted := strings.ReplaceAll(dest, "'", "''")
	if _, err := d.db.ExecContext(ctx, fmt.Sprintf("VACUUM INTO '%s'", quoted)); err != nil {
		return errors.Wrapf(err, "backup memory database to %s", dest)
	}
	return nil
}
