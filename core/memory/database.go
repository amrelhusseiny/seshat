package memory

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/provider"
	"github.com/usememos/memos/internal/backup"

	// The memory database is SQLite, always, whatever driver the Memos
	// database uses. modernc.org/sqlite is pure Go, so the binary stays
	// static and the memory subsystem needs no C toolchain or extension.
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

var migrationVersionPattern = regexp.MustCompile(`^[0-9]{2,}$`)

// Database is the memory.db handle. It is safe for concurrent use; the
// underlying *sql.DB serialises writes through SQLite.
type Database struct {
	db *sql.DB

	// path is the on-disk memory database, used to place snapshots.
	path string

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

// OpenOptions controls startup behavior for the memory database.
type OpenOptions struct {
	// BackupBeforeMigrate snapshots memory.db and its credential key before a
	// pending schema migration runs.
	BackupBeforeMigrate bool
	// BackupDir is where the snapshot directory is created. The default is a
	// backups directory beside the database.
	BackupDir string
	// BackupRetention is the number of automatic snapshots to keep.
	BackupRetention int
	// AppVersion is recorded in the snapshot manifest.
	AppVersion string
}

// Open opens or creates the memory database at dsn and applies pending schema
// migrations. The DSN is a file path; SQLite pragmas are appended here so a
// caller cannot accidentally disable WAL or the busy timeout.
func Open(dsn string) (*Database, error) {
	return OpenWithOptions(dsn, OpenOptions{})
}

// OpenWithOptions opens the memory database with explicit upgrade behavior.
func OpenWithOptions(dsn string, opts OpenOptions) (*Database, error) {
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
		path:     dsn,
		now:      time.Now,
		gateways: map[ProviderKind]cachedGateway{},
		keyPath:  secretKeyPath(dsn),
	}
	if err := database.migrate(context.Background(), opts); err != nil {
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

// SchemaVersion returns the latest applied migration version. Versions are
// decimal sequences, so they are compared numerically rather than by text.
func (d *Database) SchemaVersion(ctx context.Context) (string, error) {
	rows, err := d.db.QueryContext(ctx, "SELECT version FROM schema_migration")
	if err != nil {
		return "", errors.Wrap(err, "read memory schema version")
	}
	defer rows.Close()
	latest := ""
	latestNumber := -1
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return "", errors.Wrap(err, "scan memory schema version")
		}
		number, err := migrationVersionNumber(version)
		if err != nil {
			return "", err
		}
		if number > latestNumber {
			latest, latestNumber = version, number
		}
	}
	if err := rows.Err(); err != nil {
		return "", errors.Wrap(err, "read memory schema version")
	}
	return latest, nil
}

type migration struct {
	version string
	name    string
	sql     string
}

// migrate applies every embedded migration that has not run yet. All pending
// migrations share one transaction, so a failure leaves the schema exactly
// where it was instead of half-upgraded.
func (d *Database) migrate(ctx context.Context, opts OpenOptions) error {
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
	if len(migrations) == 0 {
		return nil
	}
	latest := migrations[len(migrations)-1]
	known := make(map[string]bool, len(migrations))
	for _, m := range migrations {
		known[m.version] = true
	}
	for version := range applied {
		number, err := migrationVersionNumber(version)
		if err != nil {
			return err
		}
		if !known[version] {
			if number > mustMigrationVersionNumber(latest.version) {
				return errors.Errorf(
					"memory database schema %s is newer than this binary supports (%s); restore the pre-upgrade backup or run the newer release",
					version, latest.version,
				)
			}
			return errors.Errorf("memory database records migration %s, which this binary does not ship", version)
		}
	}
	pending := make([]migration, 0, len(migrations))
	for _, m := range migrations {
		if !applied[m.version] {
			pending = append(pending, m)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if opts.BackupBeforeMigrate && len(applied) > 0 {
		from := ""
		for version := range applied {
			if from == "" || mustMigrationVersionNumber(version) > mustMigrationVersionNumber(from) {
				from = version
			}
		}
		if err := d.backupBeforeMigration(ctx, from, latest.version, opts); err != nil {
			return errors.Wrap(err, "back up memory database before migration")
		}
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin memory migration")
	}
	defer func() { _ = tx.Rollback() }()
	for _, m := range pending {
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			return errors.Wrapf(err, "apply memory migration %s (%s)", m.version, m.name)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migration (version, name, applied_ts) VALUES (?, ?, ?)", m.version, m.name, d.now().Unix()); err != nil {
			return errors.Wrapf(err, "record memory migration %s", m.version)
		}
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "commit memory migrations")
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

func (d *Database) backupBeforeMigration(ctx context.Context, from, to string, opts OpenOptions) error {
	dir := opts.BackupDir
	if dir == "" {
		dir = backup.DefaultDir(filepath.Dir(d.path))
	}
	now := time.Now().UTC()
	from = backup.SafeName(from)
	if from == "" {
		from = "new"
	}
	name := fmt.Sprintf("pre-migration-memory-%s-to-%s-%s", from, backup.SafeName(to), backup.Timestamp(now))
	planDir := filepath.Join(dir, name)
	if err := os.MkdirAll(planDir, 0o700); err != nil {
		return errors.Wrap(err, "create pre-migration backup directory")
	}
	dest := filepath.Join(planDir, "memory.db")
	if err := backup.Snapshot(ctx, d.db, dest); err != nil {
		return err
	}
	files := make([]backup.File, 0, 2)
	entry, err := backup.Describe(dest)
	if err != nil {
		return err
	}
	files = append(files, entry)
	if d.keyPath != "" {
		if _, err := os.Stat(d.keyPath); err == nil {
			keyEntry, err := backup.Copy(d.keyPath, filepath.Join(planDir, filepath.Base(d.keyPath)))
			if err != nil {
				return err
			}
			files = append(files, keyEntry)
		} else if !errors.Is(err, os.ErrNotExist) {
			return errors.Wrap(err, "inspect memory credential key")
		}
	}
	if err := backup.WriteManifest(planDir, backup.Manifest{
		CreatedAt: now,
		App:       opts.AppVersion,
		Schema:    to,
		Files:     files,
	}); err != nil {
		return err
	}
	if err := backup.Prune(dir, "pre-migration-memory-", opts.BackupRetention); err != nil {
		slog.Warn("could not prune old memory pre-migration backups", slog.String("directory", dir), slog.String("error", err.Error()))
	}
	slog.Info("memory pre-migration backup written",
		slog.String("path", planDir),
		slog.String("from", from),
		slog.String("to", to),
	)
	return nil
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, errors.Wrap(err, "read embedded memory migrations")
	}
	migrations := make([]migration, 0, len(entries))
	seen := map[int]string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, name, ok := strings.Cut(strings.TrimSuffix(entry.Name(), ".sql"), "__")
		if !ok || version == "" || name == "" || !migrationVersionPattern.MatchString(version) {
			return nil, errors.Errorf("memory migration %q is not named NN__description.sql with a decimal sequence", entry.Name())
		}
		number, err := migrationVersionNumber(version)
		if err != nil {
			return nil, err
		}
		if previous, exists := seen[number]; exists {
			return nil, errors.Errorf("memory migrations %s and %s both resolve to sequence %d", previous, entry.Name(), number)
		}
		seen[number] = entry.Name()
		body, err := migrationFS.ReadFile(path.Join("migrations", entry.Name()))
		if err != nil {
			return nil, errors.Wrapf(err, "read memory migration %s", entry.Name())
		}
		migrations = append(migrations, migration{version: version, name: name, sql: string(body)})
	}
	sort.Slice(migrations, func(i, j int) bool {
		return mustMigrationVersionNumber(migrations[i].version) < mustMigrationVersionNumber(migrations[j].version)
	})
	return migrations, nil
}

func migrationVersionNumber(version string) (int, error) {
	if !migrationVersionPattern.MatchString(version) {
		return 0, errors.Errorf("invalid memory schema version %q", version)
	}
	number, err := strconv.Atoi(version)
	if err != nil {
		return 0, errors.Wrapf(err, "invalid memory schema version %q", version)
	}
	return number, nil
}

func mustMigrationVersionNumber(version string) int {
	number, err := migrationVersionNumber(version)
	if err != nil {
		panic(err)
	}
	return number
}

// Backup writes a consistent snapshot of the memory database to dest using
// SQLite's VACUUM INTO, which includes committed WAL pages without stopping
// readers or writers. The file is a standalone database, not a copy of the
// live files.
func (d *Database) Backup(ctx context.Context, dest string) error {
	if strings.TrimSpace(dest) == "" {
		return errors.New("backup destination is required")
	}
	return backup.Snapshot(ctx, d.db, dest)
}

// BackupTo snapshots a memory database without opening it for normal service.
// It does not run migrations, so it is safe to use while preparing a manual
// backup or restoring an instance that is stopped.
func BackupTo(ctx context.Context, dsn, dest string) error {
	if strings.TrimSpace(dsn) == "" {
		return errors.New("memory database path is required")
	}
	if _, err := os.Stat(dsn); err != nil {
		return errors.Wrapf(err, "inspect memory database %s", dsn)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return errors.Wrapf(err, "open memory database at %s", dsn)
	}
	defer db.Close()
	return backup.Snapshot(ctx, db, dest)
}

// SchemaVersionAt reads the latest migration of a stopped memory database
// without opening it for normal service. A missing database has no version.
func SchemaVersionAt(ctx context.Context, dsn string) (string, error) {
	if _, err := os.Stat(dsn); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", errors.Wrapf(err, "inspect memory database %s", dsn)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return "", errors.Wrapf(err, "open memory database at %s", dsn)
	}
	defer db.Close()
	database := &Database{db: db}
	return database.SchemaVersion(ctx)
}
