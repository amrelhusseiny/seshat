package memory

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
)

// TimelineEntry is one dated record in the memory timeline. The timeline is a
// reading of existing records, not a second history: every entry points at a
// memory, an observation, a mental model, a dream or a source.
type TimelineEntry struct {
	// Kind is memory, observation, mental_model, dream or source.
	Kind     string
	UID      string
	Title    string
	SpaceUID string
	Status   string
	Detail   string
	TS       int64
}

// FindTimeline narrows the timeline. CreatorID scopes it to one person's
// records when set.
type FindTimeline struct {
	CreatorID *int32
	SpaceUID  string
	Limit     int
	Offset    int
}

// ListTimeline merges the dated records of every layer newest first. Each
// layer is queried with a bound so an instance with many sources does not scan
// its whole history to answer the first page.
func (d *Database) ListTimeline(ctx context.Context, find FindTimeline) ([]TimelineEntry, error) {
	limit := find.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	// Fetch enough of each layer to cover the requested page and its offset.
	perLayer := find.Offset + limit
	entries := []TimelineEntry{}

	memoryRows, err := d.db.QueryContext(ctx, `
SELECT m.uid, m.title, m.status, sp.uid, m.updated_ts
FROM memory m JOIN memory_space sp ON sp.id = m.space_id
WHERE (? = 0 OR m.creator_id = ?) AND (? = '' OR sp.uid = ?)
ORDER BY m.updated_ts DESC, m.id DESC LIMIT ?`,
		creatorArg(find.CreatorID), creatorArg(find.CreatorID), find.SpaceUID, find.SpaceUID, perLayer)
	if err != nil {
		return nil, errors.Wrap(err, "list memory timeline")
	}
	if err := scanTimeline(memoryRows, "memory", &entries); err != nil {
		return nil, err
	}

	observationRows, err := d.db.QueryContext(ctx, `
SELECT o.uid, o.title, o.status, sp.uid, o.updated_ts
FROM observation o JOIN memory_space sp ON sp.id = o.space_id
WHERE (? = 0 OR o.creator_id = ?) AND (? = '' OR sp.uid = ?)
ORDER BY o.updated_ts DESC, o.id DESC LIMIT ?`,
		creatorArg(find.CreatorID), creatorArg(find.CreatorID), find.SpaceUID, find.SpaceUID, perLayer)
	if err != nil {
		return nil, errors.Wrap(err, "list observation timeline")
	}
	if err := scanTimeline(observationRows, "observation", &entries); err != nil {
		return nil, err
	}

	modelRows, err := d.db.QueryContext(ctx, `
SELECT mm.uid, mm.title, mm.status, sp.uid, mm.updated_ts
FROM mental_model mm JOIN memory_space sp ON sp.id = mm.space_id
WHERE (? = 0 OR mm.creator_id = ?) AND (? = '' OR sp.uid = ?)
ORDER BY mm.updated_ts DESC, mm.id DESC LIMIT ?`,
		creatorArg(find.CreatorID), creatorArg(find.CreatorID), find.SpaceUID, find.SpaceUID, perLayer)
	if err != nil {
		return nil, errors.Wrap(err, "list mental model timeline")
	}
	if err := scanTimeline(modelRows, "mental_model", &entries); err != nil {
		return nil, err
	}

	dreamRows, err := d.db.QueryContext(ctx, `
SELECT d.uid, d.state, sp.uid, d.created_ts
FROM dream d JOIN memory_space sp ON sp.id = d.space_id
WHERE (? = 0 OR d.creator_id = ?) AND (? = '' OR sp.uid = ?)
ORDER BY d.created_ts DESC, d.id DESC LIMIT ?`,
		creatorArg(find.CreatorID), creatorArg(find.CreatorID), find.SpaceUID, find.SpaceUID, perLayer)
	if err != nil {
		return nil, errors.Wrap(err, "list dream timeline")
	}
	defer dreamRows.Close()
	for dreamRows.Next() {
		var entry TimelineEntry
		if err := dreamRows.Scan(&entry.UID, &entry.Status, &entry.SpaceUID, &entry.TS); err != nil {
			return nil, errors.Wrap(err, "scan dream timeline")
		}
		entry.Kind = "dream"
		entry.Title = "Consolidation"
		entry.Detail = entry.Status
		entries = append(entries, entry)
	}
	if err := dreamRows.Err(); err != nil {
		return nil, err
	}

	sourceRows, err := d.db.QueryContext(ctx, `
SELECT s.source_uid, s.kind, s.status, sp.uid, s.updated_ts
FROM source s JOIN memory_space sp ON sp.id = s.space_id
WHERE (? = 0 OR s.creator_id = ?) AND (? = '' OR sp.uid = ?)
ORDER BY s.updated_ts DESC, s.id DESC LIMIT ?`,
		creatorArg(find.CreatorID), creatorArg(find.CreatorID), find.SpaceUID, find.SpaceUID, perLayer)
	if err != nil {
		return nil, errors.Wrap(err, "list source timeline")
	}
	defer sourceRows.Close()
	for sourceRows.Next() {
		var entry TimelineEntry
		var kind string
		if err := sourceRows.Scan(&entry.UID, &kind, &entry.Status, &entry.SpaceUID, &entry.TS); err != nil {
			return nil, errors.Wrap(err, "scan source timeline")
		}
		entry.Kind = "source"
		entry.Title = kind + " " + entry.UID
		entry.Detail = kind
		entries = append(entries, entry)
	}
	if err := sourceRows.Err(); err != nil {
		return nil, err
	}

	sortTimeline(entries)
	if find.Offset >= len(entries) {
		return []TimelineEntry{}, nil
	}
	entries = entries[find.Offset:]
	if len(entries) > limit {
		entries = entries[:limit]
	}
	return entries, nil
}

func creatorArg(creatorID *int32) int32 {
	if creatorID == nil {
		return 0
	}
	return *creatorID
}

func scanTimeline(rows *sql.Rows, kind string, entries *[]TimelineEntry) error {
	defer rows.Close()
	for rows.Next() {
		var entry TimelineEntry
		if err := rows.Scan(&entry.UID, &entry.Title, &entry.Status, &entry.SpaceUID, &entry.TS); err != nil {
			return errors.Wrapf(err, "scan %s timeline", kind)
		}
		entry.Kind = kind
		entry.Detail = entry.Status
		*entries = append(*entries, entry)
	}
	return rows.Err()
}

// sortTimeline orders newest first and breaks ties by kind then uid so the
// order is stable across pages.
func sortTimeline(entries []TimelineEntry) {
	for i := 1; i < len(entries); i++ {
		for j := i; j > 0; j-- {
			left, right := entries[j-1], entries[j]
			if left.TS > right.TS ||
				(left.TS == right.TS && (left.Kind < right.Kind ||
					(left.Kind == right.Kind && left.UID < right.UID))) {
				break
			}
			entries[j-1], entries[j] = entries[j], entries[j-1]
		}
	}
}

// TimelineSince is used by callers that render a day header; it is kept here
// so the timestamp shape of a timeline entry has one owner.
func TimelineSince(entries []TimelineEntry, since time.Time) []TimelineEntry {
	cutoff := since.Unix()
	filtered := entries[:0]
	for _, entry := range entries {
		if entry.TS >= cutoff {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}
