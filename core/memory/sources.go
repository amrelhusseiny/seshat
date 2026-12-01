package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/lithammer/shortuuid/v4"
	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/chunk"
	"github.com/usememos/memos/core/memory/sanitize"
)

// Projection is one fully prepared observation of an authoritative object.
// The caller has already sanitized the text and split it into chunks; this
// layer persists it without ever seeing the original text.
type Projection struct {
	Kind             SourceKind
	SourceUID        string
	SpaceUID         string
	CreatorID        int32
	ObservedVersion  string
	OriginalHash     string
	SanitizedHash    string
	SanitizerVersion int
	Detections       []sanitize.Detection
	Chunks           []chunk.Chunk
	// Force re-indexes even when the hashes are unchanged, after the user
	// returns an excluded source to memory.
	Force bool
	// CreateJobs enqueues embedding work for the new version. It is false in
	// tests and in the startup backfill before the queue worker exists.
	CreateJobs bool
}

// ProjectionResult reports what Project did.
type ProjectionResult struct {
	Source  *Source
	Version *SourceVersion
	Changed bool
	Job     *Job
}

// Project persists a projection and, when the content is new and AI use is
// allowed, replaces the source's chunks and queues embedding work. The write
// is one transaction: a reader never sees a source with a new version and old
// chunks.
func (d *Database) Project(ctx context.Context, p Projection) (*ProjectionResult, error) {
	if !p.Kind.Valid() {
		return nil, errors.Errorf("invalid source kind %q", p.Kind)
	}
	if strings.TrimSpace(p.SourceUID) == "" {
		return nil, errors.New("source uid is required")
	}
	observedVersion := p.ObservedVersion
	if observedVersion == "" {
		observedVersion = p.SanitizedHash
	}
	versionKey := versionKeyFor(observedVersion, p.SanitizedHash)

	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin source projection")
	}
	defer func() { _ = tx.Rollback() }()

	space, err := ensureSpaceTx(ctx, tx, d.now().Unix(), p.SpaceUID)
	if err != nil {
		return nil, err
	}
	existing, err := getSourceTx(ctx, tx, p.Kind, p.SourceUID)
	if err != nil {
		return nil, err
	}

	now := d.now().Unix()
	changed := p.Force
	var sourceID int64
	var created bool
	status := SourceStatusActive
	include := true
	beforeHash := ""
	if existing == nil {
		created = true
		changed = true
		result, err := tx.ExecContext(ctx, `
INSERT INTO source (kind, source_uid, space_id, creator_id, observed_version, original_hash,
  sanitized_hash, sanitizer_version, detections, include_in_memory, allow_dreaming, status,
  created_ts, updated_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, 'active', ?, ?)`,
			p.Kind, p.SourceUID, space.ID, p.CreatorID, observedVersion, p.OriginalHash,
			p.SanitizedHash, p.SanitizerVersion, encodeDetections(p.Detections), now, now)
		if err != nil {
			return nil, errors.Wrapf(err, "insert source %s/%s", p.Kind, p.SourceUID)
		}
		sourceID, err = result.LastInsertId()
		if err != nil {
			return nil, errors.Wrap(err, "insert source id")
		}
	} else {
		sourceID = existing.ID
		status = existing.Status
		include = existing.IncludeInMemory

		beforeHash = existing.SanitizedHash
		if existing.Status == SourceStatusDeleted {
			// The authoritative object is back (a restore or a re-import).
			status = SourceStatusActive
			include = true
			changed = true
		}
		changed = changed ||
			existing.ObservedVersion != observedVersion ||
			existing.SanitizedHash != p.SanitizedHash ||
			existing.SanitizerVer != p.SanitizerVersion ||
			// An include/restore clears last_indexed_ts so the next pass
			// rebuilds the AI text that exclusion or deletion purged.
			(existing.IncludeInMemory && existing.Status == SourceStatusActive && existing.LastIndexedTs == 0)
		if changed {
			if _, err := tx.ExecContext(ctx, `
UPDATE source SET space_id = ?, creator_id = ?, observed_version = ?, original_hash = ?,
  sanitized_hash = ?, sanitizer_version = ?, detections = ?, status = ?, include_in_memory = ?, updated_ts = ?
WHERE id = ?`,
				space.ID, p.CreatorID, observedVersion, p.OriginalHash, p.SanitizedHash,
				p.SanitizerVersion, encodeDetections(p.Detections), status, boolToInt(include), now, sourceID); err != nil {
				return nil, errors.Wrapf(err, "update source %s/%s", p.Kind, p.SourceUID)
			}
		}
	}

	indexable := status == SourceStatusActive && include
	var version *SourceVersion
	var job *Job
	if changed {
		// Old chunks are derived data for an older representation; they are
		// dropped whether or not the new representation is indexable.
		if _, err := tx.ExecContext(ctx, `DELETE FROM chunk WHERE source_id = ?`, sourceID); err != nil {
			return nil, errors.Wrapf(err, "clear chunks for source %d", sourceID)
		}
		if err := pruneEmbeddingCacheTx(ctx, tx); err != nil {
			return nil, err
		}
		if indexable {
			version, err = upsertVersionTx(ctx, tx, now, sourceID, versionKey, p)
			if err != nil {
				return nil, err
			}
			if err := insertChunksTx(ctx, tx, now, sourceID, version.ID, p.Chunks); err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE source SET last_indexed_ts = ? WHERE id = ?`, now, sourceID); err != nil {
				return nil, errors.Wrap(err, "mark source indexed")
			}
			if p.CreateJobs {
				job, err = d.enqueueJobTx(ctx, tx, d.now().Unix(), EnqueueJob{
					Kind:          JobKindEmbed,
					SourceID:      &sourceID,
					SourceVersion: versionKey,
				})
				if err != nil {
					return nil, err
				}
				// Extraction is queued even when no provider is configured:
				// the queue is durable and an install that turns AI on later
				// should not have to reprocess history.
				if _, err := d.enqueueJobTx(ctx, tx, d.now().Unix(), EnqueueJob{
					Kind:          JobKindExtract,
					SourceID:      &sourceID,
					SourceVersion: versionKey,
				}); err != nil {
					return nil, err
				}
			}
		} else if err := supersedeJobsTx(ctx, tx, sourceID, now); err != nil {
			return nil, err
		}
	}

	source, err := getSourceTx(ctx, tx, p.Kind, p.SourceUID)
	if err != nil {
		return nil, err
	}
	if changed {
		action := "source.updated"
		if created {
			action = "source.created"
		}
		detail := map[string]any{
			"kind":              string(p.Kind),
			"source_uid":        p.SourceUID,
			"space":             source.SpaceUID,
			"indexable":         indexable,
			"sanitizer_version": p.SanitizerVersion,
		}
		if version != nil {
			detail["version"] = version.Version
			detail["chunks"] = len(p.Chunks)
		}
		for _, detection := range p.Detections {
			detail["detected_"+detection.Kind] = detection.Count
		}
		if _, err := d.appendAuditTx(ctx, tx, now, AuditEntry{
			ActorKind:  ActorSystem,
			Interface:  InterfaceWorker,
			Action:     action,
			TargetKind: "source",
			TargetID:   string(p.Kind) + "/" + p.SourceUID,
			BeforeHash: beforeHash,
			AfterHash:  p.SanitizedHash,
			Detail:     detail,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit source projection")
	}
	return &ProjectionResult{Source: source, Version: version, Changed: changed, Job: job}, nil
}

func versionKeyFor(observedVersion, sanitizedHash string) string {
	suffix := sanitizedHash
	if len(suffix) > 12 {
		suffix = suffix[:12]
	}
	if observedVersion == "" {
		return suffix
	}
	return observedVersion + ":" + suffix
}

func ensureSpaceTx(ctx context.Context, tx *sql.Tx, now int64, uid string) (*Space, error) {
	if uid == "" {
		uid = DefaultSpaceUID
	}
	name := uid
	if uid == DefaultSpaceUID {
		name = DefaultSpaceName
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO memory_space (uid, name, description, archived, created_ts, updated_ts)
VALUES (?, ?, '', 0, ?, ?)
ON CONFLICT (uid) DO NOTHING`, uid, name, now, now); err != nil {
		return nil, errors.Wrapf(err, "ensure memory space %s", uid)
	}
	row := tx.QueryRowContext(ctx, `
SELECT id, uid, name, description, archived, created_ts, updated_ts FROM memory_space WHERE uid = ?`, uid)
	space, err := scanSpace(row)
	if err != nil {
		return nil, errors.Wrapf(err, "read memory space %s", uid)
	}
	return space, nil
}

func upsertVersionTx(ctx context.Context, tx *sql.Tx, now int64, sourceID int64, versionKey string, p Projection) (*SourceVersion, error) {
	detections := encodeDetections(p.Detections)
	if _, err := tx.ExecContext(ctx, `
INSERT INTO source_version (source_id, version, original_hash, sanitized_hash, sanitizer_version,
  detections, processing_state, created_ts)
VALUES (?, ?, ?, ?, ?, ?, 'PENDING', ?)
ON CONFLICT (source_id, version) DO UPDATE SET
  original_hash = excluded.original_hash,
  sanitized_hash = excluded.sanitized_hash,
  sanitizer_version = excluded.sanitizer_version,
  detections = excluded.detections,
  processing_state = 'PENDING'`,
		sourceID, versionKey, p.OriginalHash, p.SanitizedHash, p.SanitizerVersion, detections, now); err != nil {
		return nil, errors.Wrapf(err, "upsert source version %s", versionKey)
	}
	row := tx.QueryRowContext(ctx, `
SELECT id, source_id, version, original_hash, sanitized_hash, sanitizer_version, detections,
  processing_state, created_ts
FROM source_version WHERE source_id = ? AND version = ?`, sourceID, versionKey)
	return scanVersion(row)
}

func insertChunksTx(ctx context.Context, tx *sql.Tx, now int64, sourceID, versionID int64, chunks []chunk.Chunk) error {
	for index, piece := range chunks {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO chunk (source_id, source_version_id, ordinal, text, text_hash, start_offset, end_offset, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			sourceID, versionID, index, piece.Text, piece.Hash, piece.Start, piece.End, now); err != nil {
			return errors.Wrapf(err, "insert chunk %d of source %d", index, sourceID)
		}
	}
	return nil
}

// GetSource returns one projection, or nil when it does not exist.
func (d *Database) GetSource(ctx context.Context, kind SourceKind, sourceUID string) (*Source, error) {
	row := d.db.QueryRowContext(ctx, sourceSelect+` WHERE s.kind = ? AND s.source_uid = ?`, kind, sourceUID)
	source, err := scanSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get source %s/%s", kind, sourceUID)
	}
	return source, nil
}

// ListSources returns projections matching find, newest first.
func (d *Database) ListSources(ctx context.Context, find FindSources) ([]*Source, error) {
	query := sourceSelect
	clauses := make([]string, 0, 5)
	args := make([]any, 0, 6)
	if find.Kind != nil {
		clauses = append(clauses, "s.kind = ?")
		args = append(args, *find.Kind)
	}
	if find.Status != nil {
		clauses = append(clauses, "s.status = ?")
		args = append(args, *find.Status)
	}
	if find.SpaceUID != nil {
		clauses = append(clauses, "sp.uid = ?")
		args = append(args, *find.SpaceUID)
	}
	if find.CreatorID != nil {
		clauses = append(clauses, "s.creator_id = ?")
		args = append(args, *find.CreatorID)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY s.updated_ts DESC, s.id DESC"
	if find.Limit != nil {
		query += " LIMIT ?"
		args = append(args, *find.Limit)
	}
	if find.Offset != nil {
		query += " OFFSET ?"
		args = append(args, *find.Offset)
	}
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list sources")
	}
	defer rows.Close()
	sources := make([]*Source, 0, 16)
	for rows.Next() {
		source, err := scanSource(rows)
		if err != nil {
			return nil, errors.Wrap(err, "scan source")
		}
		sources = append(sources, source)
	}
	return sources, rows.Err()
}

const sourceSelect = `
SELECT s.id, s.kind, s.source_uid, sp.uid, s.creator_id, s.observed_version,
  s.original_hash, s.sanitized_hash, s.sanitizer_version, s.detections,
  s.include_in_memory, s.allow_dreaming, s.status, s.created_ts, s.updated_ts, s.last_indexed_ts,
  s.external_exposure
FROM source s JOIN memory_space sp ON sp.id = s.space_id`

func scanSource(row rowScanner) (*Source, error) {
	source := &Source{}
	var kind, status, detections, exposure string
	var include, allowDreaming int
	if err := row.Scan(&source.ID, &kind, &source.SourceUID, &source.SpaceUID, &source.CreatorID,
		&source.ObservedVersion, &source.OriginalHash, &source.SanitizedHash, &source.SanitizerVer,
		&detections, &include, &allowDreaming, &status, &source.CreatedTs, &source.UpdatedTs,
		&source.LastIndexedTs, &exposure); err != nil {
		return nil, err
	}
	source.Kind = SourceKind(kind)
	source.Status = SourceStatus(status)
	source.IncludeInMemory = include != 0
	source.AllowDreaming = allowDreaming != 0
	source.Detections = decodeDetections(detections)
	source.ExternalExposure = exposure
	return source, nil
}

func scanVersion(row rowScanner) (*SourceVersion, error) {
	version := &SourceVersion{}
	var detections string
	if err := row.Scan(&version.ID, &version.SourceID, &version.Version, &version.OriginalHash,
		&version.SanitizedHash, &version.SanitizerVer, &detections, &version.ProcessingState,
		&version.CreatedTs); err != nil {
		return nil, err
	}
	version.Detections = decodeDetections(detections)
	return version, nil
}

func encodeDetections(detections []sanitize.Detection) string {
	if detections == nil {
		detections = []sanitize.Detection{}
	}
	data, err := json.Marshal(detections)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeDetections(data string) []sanitize.Detection {
	detections := []sanitize.Detection{}
	if data == "" {
		return detections
	}
	if err := json.Unmarshal([]byte(data), &detections); err != nil {
		return []sanitize.Detection{}
	}
	return detections
}

// SourceControls are the user-owned knobs on a source. A nil field is left
// unchanged.
type SourceControls struct {
	IncludeInMemory *bool
	AllowDreaming   *bool
	SpaceUID        *string
}

// UpdateSourceControls applies user controls. Removing a source from memory
// purges its chunks immediately; adding it back leaves a source that the next
// reconciliation re-indexes. entry supplies the actor and interface; the
// action and target are filled in here.
func (d *Database) UpdateSourceControls(ctx context.Context, kind SourceKind, sourceUID string, controls SourceControls, entry AuditEntry) (*Source, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin source controls")
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := getSourceTx(ctx, tx, kind, sourceUID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.Errorf("source %s/%s does not exist", kind, sourceUID)
	}
	now := d.now().Unix()
	include := existing.IncludeInMemory
	allowDreaming := existing.AllowDreaming
	status := existing.Status
	beforeHash := existing.SanitizedHash
	spaceID, err := spaceIDTx(ctx, tx, existing.SpaceUID, now)
	if err != nil {
		return nil, err
	}
	if controls.IncludeInMemory != nil {
		include = *controls.IncludeInMemory
		if include {
			if status == SourceStatusExcluded {
				status = SourceStatusActive
			}
		} else {
			status = SourceStatusExcluded
		}
	}
	if controls.AllowDreaming != nil {
		allowDreaming = *controls.AllowDreaming
	}
	if controls.SpaceUID != nil && *controls.SpaceUID != "" {
		spaceID, err = spaceIDTx(ctx, tx, *controls.SpaceUID, now)
		if err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE source SET include_in_memory = ?, allow_dreaming = ?, status = ?, space_id = ?, updated_ts = ?
WHERE id = ?`, boolToInt(include), boolToInt(allowDreaming), status, spaceID, now, existing.ID); err != nil {
		return nil, errors.Wrapf(err, "update source controls %s/%s", kind, sourceUID)
	}
	if include && !existing.IncludeInMemory {
		// The AI text was purged when the source was removed; mark it for a
		// rebuild so the next projection pass restores the chunks.
		if _, err := tx.ExecContext(ctx, `UPDATE source SET last_indexed_ts = 0 WHERE id = ?`, existing.ID); err != nil {
			return nil, errors.Wrap(err, "mark source for reindex")
		}
	}
	if !include || status != SourceStatusActive {
		if _, err := tx.ExecContext(ctx, `DELETE FROM chunk WHERE source_id = ?`, existing.ID); err != nil {
			return nil, errors.Wrap(err, "purge chunks for excluded source")
		}
		if err := pruneEmbeddingCacheTx(ctx, tx); err != nil {
			return nil, err
		}
		if err := supersedeJobsTx(ctx, tx, existing.ID, now); err != nil {
			return nil, err
		}
	}
	// Re-check the memories that cite this source either way: removing evidence
	// can make a memory stale, and returning evidence can restore it.
	if err := reconcileMemoriesForSourceTx(ctx, tx, existing.ID, now, entry); err != nil {
		return nil, err
	}
	source, err := getSourceTx(ctx, tx, kind, sourceUID)
	if err != nil {
		return nil, err
	}
	action := "source.controls_updated"
	switch {
	case !include && existing.IncludeInMemory:
		action = "source.excluded"
	case include && !existing.IncludeInMemory:
		action = "source.included"
	case controls.AllowDreaming != nil && allowDreaming != existing.AllowDreaming:
		if allowDreaming {
			action = "source.dreaming_allowed"
		} else {
			action = "source.dreaming_disallowed"
		}
	}
	audit := entry
	audit.Action = action
	audit.TargetKind = "source"
	audit.TargetID = string(kind) + "/" + sourceUID
	audit.BeforeHash = beforeHash
	audit.AfterHash = source.SanitizedHash
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["kind"] = string(kind)
	audit.Detail["include_in_memory"] = include
	audit.Detail["allow_dreaming"] = allowDreaming
	audit.Detail["space"] = source.SpaceUID
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit source controls")
	}
	return source, nil
}

// MarkSourceDeleted records that the authoritative object is gone, purges its
// AI text, and leaves the projection as a tombstone. A source that was never
// projected is not an error: deletion must not fail because there was nothing
// to delete. entry is optional; when the caller has more context (a GUI
// removal, say) it is recorded instead of the default system entry.
func (d *Database) MarkSourceDeleted(ctx context.Context, kind SourceKind, sourceUID string, entry *AuditEntry) (*Source, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin source deletion")
	}
	defer func() { _ = tx.Rollback() }()
	existing, err := getSourceTx(ctx, tx, kind, sourceUID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, nil
	}
	now := d.now().Unix()
	if _, err := tx.ExecContext(ctx, `
UPDATE source SET status = 'deleted', include_in_memory = 0, updated_ts = ? WHERE id = ?`, now, existing.ID); err != nil {
		return nil, errors.Wrapf(err, "mark source deleted %s/%s", kind, sourceUID)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM chunk WHERE source_id = ?`, existing.ID); err != nil {
		return nil, errors.Wrap(err, "purge chunks for deleted source")
	}
	if err := pruneEmbeddingCacheTx(ctx, tx); err != nil {
		return nil, err
	}
	if err := supersedeJobsTx(ctx, tx, existing.ID, now); err != nil {
		return nil, err
	}
	audit := AuditEntry{}
	if entry != nil {
		audit = *entry
	}
	if err := reconcileMemoriesForSourceTx(ctx, tx, existing.ID, now, audit); err != nil {
		return nil, err
	}
	if audit.Action == "" {
		audit.Action = "source.deleted"
	}
	audit.TargetKind = "source"
	audit.TargetID = string(kind) + "/" + sourceUID
	audit.BeforeHash = existing.SanitizedHash
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["kind"] = string(kind)
	audit.Detail["source_uid"] = sourceUID
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	source, err := getSourceTx(ctx, tx, kind, sourceUID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit source deletion")
	}
	return source, nil
}

func getSourceTx(ctx context.Context, tx *sql.Tx, kind SourceKind, sourceUID string) (*Source, error) {
	row := tx.QueryRowContext(ctx, sourceSelect+` WHERE s.kind = ? AND s.source_uid = ?`, kind, sourceUID)
	source, err := scanSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get source %s/%s", kind, sourceUID)
	}
	return source, nil
}

func spaceIDTx(ctx context.Context, tx *sql.Tx, uid string, now int64) (int64, error) {
	space, err := ensureSpaceTx(ctx, tx, now, uid)
	if err != nil {
		return 0, err
	}
	return space.ID, nil
}

// CountSourceChunks returns how many AI text pieces a source currently has.
func (d *Database) CountSourceChunks(ctx context.Context, sourceID int64) (int64, error) {
	var count int64
	if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM chunk WHERE source_id = ?`, sourceID).Scan(&count); err != nil {
		return 0, errors.Wrapf(err, "count chunks of source %d", sourceID)
	}
	return count, nil
}

// ListSourceChunks returns a source's chunks in order. It is used by the
// inspection view and by tests; processing reads chunks the same way.
func (d *Database) ListSourceChunks(ctx context.Context, sourceID int64) ([]*Chunk, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT c.id, c.source_id, c.source_version_id, c.ordinal, c.text, c.text_hash, c.start_offset, c.end_offset
FROM chunk c WHERE c.source_id = ? ORDER BY c.ordinal`, sourceID)
	if err != nil {
		return nil, errors.Wrapf(err, "list chunks of source %d", sourceID)
	}
	defer rows.Close()
	chunks := make([]*Chunk, 0, 8)
	for rows.Next() {
		piece := &Chunk{}
		if err := rows.Scan(&piece.ID, &piece.SourceID, &piece.VersionID, &piece.Ordinal, &piece.Text,
			&piece.Hash, &piece.Start, &piece.End); err != nil {
			return nil, errors.Wrap(err, "scan chunk")
		}
		chunks = append(chunks, piece)
	}
	return chunks, rows.Err()
}

// Overview is the state the Memory overview screen shows.
type Overview struct {
	Sources       int64
	Memos         int64
	Tasks         int64
	Events        int64
	Excluded      int64
	Deleted       int64
	Chunks        int64
	Spaces        int64
	PendingJobs   int64
	FailedJobs    int64
	Embeddings    int64
	CachedVectors int64
	Memories      int64
	Proposed      int64
}

// GetOverview counts the memory system's current contents.
func (d *Database) GetOverview(ctx context.Context) (*Overview, error) {
	overview := &Overview{}
	row := d.db.QueryRowContext(ctx, `
SELECT
  (SELECT COUNT(*) FROM source),
  (SELECT COUNT(*) FROM source WHERE kind = 'memo'),
  (SELECT COUNT(*) FROM source WHERE kind = 'task'),
  (SELECT COUNT(*) FROM source WHERE kind = 'calendar'),
  (SELECT COUNT(*) FROM source WHERE status = 'excluded'),
  (SELECT COUNT(*) FROM source WHERE status = 'deleted'),
  (SELECT COUNT(*) FROM chunk),
  (SELECT COUNT(*) FROM memory_space),
  (SELECT COUNT(*) FROM job WHERE state IN ('QUEUED', 'RUNNING', 'RETRY_WAIT')),
  (SELECT COUNT(*) FROM job WHERE state = 'FAILED'),
  (SELECT COUNT(*) FROM embedding),
  (SELECT COUNT(*) FROM embedding_cache),
  (SELECT COUNT(*) FROM memory WHERE status <> 'removed'),
  (SELECT COUNT(*) FROM memory WHERE review_state = 'unreviewed' AND status = 'proposed')`)
	if err := row.Scan(&overview.Sources, &overview.Memos, &overview.Tasks, &overview.Events,
		&overview.Excluded, &overview.Deleted, &overview.Chunks, &overview.Spaces,
		&overview.PendingJobs, &overview.FailedJobs, &overview.Embeddings,
		&overview.CachedVectors, &overview.Memories, &overview.Proposed); err != nil {
		return nil, errors.Wrap(err, "read memory overview")
	}
	return overview, nil
}

func newJobUID() string {
	return shortuuid.New()
}

func versionNumber(value int64) string {
	return strconv.FormatInt(value, 10)
}

// CountSourceVersions returns how many observed versions a source has.
func (d *Database) CountSourceVersions(ctx context.Context, sourceID int64) (int64, error) {
	var count int64
	if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM source_version WHERE source_id = ?`, sourceID).Scan(&count); err != nil {
		return 0, errors.Wrapf(err, "count versions of source %d", sourceID)
	}
	return count, nil
}

// CountPendingJobs returns how many queued or running jobs target a source.
func (d *Database) CountPendingJobs(ctx context.Context, sourceID int64) (int64, error) {
	var count int64
	if err := d.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM job WHERE source_id = ? AND state IN ('QUEUED', 'RUNNING', 'RETRY_WAIT')`, sourceID).Scan(&count); err != nil {
		return 0, errors.Wrapf(err, "count pending jobs of source %d", sourceID)
	}
	return count, nil
}

// GetSourceByID returns one projection by numeric id, or nil when absent.
func (d *Database) GetSourceByID(ctx context.Context, id int64) (*Source, error) {
	row := d.db.QueryRowContext(ctx, sourceSelect+` WHERE s.id = ?`, id)
	source, err := scanSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get source %d", id)
	}
	return source, nil
}
