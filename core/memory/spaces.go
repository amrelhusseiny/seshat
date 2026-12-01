package memory

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
)

const (
	// DefaultSpaceUID is the space every source falls into until the user or a
	// caller places it elsewhere.
	DefaultSpaceUID  = "personal"
	DefaultSpaceName = "personal"
)

// EnsureDefaultSpace creates the personal space when it is absent and returns
// it. Opening a fresh memory database always leaves one usable space behind.
func (d *Database) EnsureDefaultSpace(ctx context.Context) (*Space, error) {
	return d.EnsureSpace(ctx, DefaultSpaceUID, DefaultSpaceName, "Everything that has no more specific home.")
}

// EnsureSpace returns the space with uid, creating it when absent. Creating a
// missing space instead of failing keeps reconciliation resilient when a memo
// references a space the memory system has not seen yet.
func (d *Database) EnsureSpace(ctx context.Context, uid, name, description string) (*Space, error) {
	if uid == "" {
		uid = DefaultSpaceUID
	}
	if name == "" {
		name = uid
	}
	now := d.now().Unix()
	_, err := d.db.ExecContext(ctx, `
INSERT INTO memory_space (uid, name, description, archived, created_ts, updated_ts)
VALUES (?, ?, ?, 0, ?, ?)
ON CONFLICT (uid) DO NOTHING`, uid, name, description, now, now)
	if err != nil {
		return nil, errors.Wrapf(err, "ensure memory space %s", uid)
	}
	return d.GetSpace(ctx, uid)
}

// CreateSpace adds a space with an explicit uid.
func (d *Database) CreateSpace(ctx context.Context, uid, name, description string) (*Space, error) {
	if uid == "" || name == "" {
		return nil, errors.New("space uid and name are required")
	}
	now := d.now().Unix()
	if _, err := d.db.ExecContext(ctx, `
INSERT INTO memory_space (uid, name, description, archived, created_ts, updated_ts)
VALUES (?, ?, ?, 0, ?, ?)`, uid, name, description, now, now); err != nil {
		return nil, errors.Wrapf(err, "create memory space %s", uid)
	}
	return d.GetSpace(ctx, uid)
}

// GetSpace returns one space by uid, or nil when it does not exist.
func (d *Database) GetSpace(ctx context.Context, uid string) (*Space, error) {
	row := d.db.QueryRowContext(ctx, `
SELECT id, uid, name, description, archived, created_ts, updated_ts
FROM memory_space WHERE uid = ?`, uid)
	space, err := scanSpace(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get memory space %s", uid)
	}
	return space, nil
}

// ListSpaces returns every space, archived ones last.
func (d *Database) ListSpaces(ctx context.Context, includeArchived bool) ([]*Space, error) {
	query := `SELECT id, uid, name, description, archived, created_ts, updated_ts FROM memory_space`
	if !includeArchived {
		query += ` WHERE archived = 0`
	}
	query += ` ORDER BY archived, name`
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, errors.Wrap(err, "list memory spaces")
	}
	defer rows.Close()
	spaces := make([]*Space, 0, 4)
	for rows.Next() {
		space, err := scanSpace(rows)
		if err != nil {
			return nil, errors.Wrap(err, "scan memory space")
		}
		spaces = append(spaces, space)
	}
	return spaces, rows.Err()
}

// UpdateSpace applies a name, description and archived flag. UID is immutable:
// it is what sources and memories reference.
func (d *Database) UpdateSpace(ctx context.Context, space *Space) error {
	if space == nil || space.UID == "" {
		return errors.New("space uid is required")
	}
	result, err := d.db.ExecContext(ctx, `
UPDATE memory_space SET name = ?, description = ?, archived = ?, updated_ts = ?
WHERE uid = ?`, space.Name, space.Description, boolToInt(space.Archived), d.now().Unix(), space.UID)
	if err != nil {
		return errors.Wrapf(err, "update memory space %s", space.UID)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "update memory space rows")
	}
	if affected == 0 {
		return errors.Errorf("memory space %s does not exist", space.UID)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSpace(row rowScanner) (*Space, error) {
	space := &Space{}
	var archived int
	if err := row.Scan(&space.ID, &space.UID, &space.Name, &space.Description, &archived, &space.CreatedTs, &space.UpdatedTs); err != nil {
		return nil, err
	}
	space.Archived = archived != 0
	return space, nil
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
