package memory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"
	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/sanitize"
)

// MemoryKind classifies a derived memory.
type MemoryKind string

const (
	MemoryKindFact         MemoryKind = "fact"
	MemoryKindPreference   MemoryKind = "preference"
	MemoryKindEvent        MemoryKind = "event"
	MemoryKindRelationship MemoryKind = "relationship"
	MemoryKindProfile      MemoryKind = "profile"
	MemoryKindNote         MemoryKind = "note"
)

// Valid reports whether the kind is recognized.
func (k MemoryKind) Valid() bool {
	switch k {
	case MemoryKindFact, MemoryKindPreference, MemoryKindEvent,
		MemoryKindRelationship, MemoryKindProfile, MemoryKindNote:
		return true
	default:
		return false
	}
}

// MemoryStatus is the lifecycle of a derived memory.
type MemoryStatus string

const (
	// MemoryStatusProposed awaits a human decision. Extracted and dreamed
	// memories start here; nothing an LLM writes becomes active by itself.
	MemoryStatusProposed MemoryStatus = "proposed"
	// MemoryStatusActive is in use by retrieval.
	MemoryStatusActive MemoryStatus = "active"
	// MemoryStatusStale lost all usable evidence. The content stays so the
	// user can see what was believed and why it stopped being supported.
	MemoryStatusStale MemoryStatus = "stale"
	// MemoryStatusObsolete was replaced by a newer memory.
	MemoryStatusObsolete MemoryStatus = "obsolete"
	// MemoryStatusRemoved was forgotten by the user. History stays.
	MemoryStatusRemoved MemoryStatus = "removed"
	// MemoryStatusRejected was proposed and declined.
	MemoryStatusRejected MemoryStatus = "rejected"
)

// MemoryReviewState is the human decision about a memory.
type MemoryReviewState string

const (
	MemoryReviewUnreviewed MemoryReviewState = "unreviewed"
	MemoryReviewApproved   MemoryReviewState = "approved"
	MemoryReviewRejected   MemoryReviewState = "rejected"
)

// MemoryOrigin says who authored a memory.
type MemoryOrigin string

const (
	MemoryOriginManual     MemoryOrigin = "manual"
	MemoryOriginExtraction MemoryOrigin = "extraction"
	MemoryOriginDream      MemoryOrigin = "dream"
	MemoryOriginImport     MemoryOrigin = "import"
)

// MemoryEvidenceState says whether the cited evidence is still usable.
type MemoryEvidenceState string

const (
	MemoryEvidenceSupported   MemoryEvidenceState = "supported"
	MemoryEvidencePartial     MemoryEvidenceState = "partial"
	MemoryEvidenceUnsupported MemoryEvidenceState = "unsupported"
)

// Memory is one derived statement. It is never authoritative; every version
// cites the evidence it came from.
type Memory struct {
	ID              int64
	UID             string
	SpaceUID        string
	CreatorID       int32
	Kind            MemoryKind
	Title           string
	Content         string
	Status          MemoryStatus
	ReviewState     MemoryReviewState
	Confidence      float64
	Origin          MemoryOrigin
	EvidenceState   MemoryEvidenceState
	Version         int64
	CreatedTs       int64
	UpdatedTs       int64
	LastConfirmedTs int64
}

// MemoryVersion is one historical snapshot of a memory.
type MemoryVersion struct {
	Version    int64
	Title      string
	Content    string
	Status     string
	Confidence float64
	ChangeKind string
	ActorKind  string
	ActorID    string
	Model      string
	Note       string
	CreatedTs  int64
}

// MemoryEvidence is one citation of a memory version.
type MemoryEvidence struct {
	Relation      string
	SourceKind    SourceKind
	SourceUID     string
	SourceVersion string
	ChunkID       *int64
	// Usable reports whether the source is still active and included.
	Usable bool
}

// MemoryDetail is a memory with its history and evidence.
type MemoryDetail struct {
	Memory   *Memory
	Versions []*MemoryVersion
	Evidence []*MemoryEvidence
}

// EvidenceRef names evidence the caller wants to cite. A version that is empty
// means the source's current version.
type EvidenceRef struct {
	SourceKind    SourceKind
	SourceUID     string
	SourceVersion string
	ChunkID       *int64
	Relation      string
}

// CreateMemoryInput creates a derived memory.
type CreateMemoryInput struct {
	SpaceUID   string
	CreatorID  int32
	Kind       MemoryKind
	Title      string
	Content    string
	Confidence float64
	Origin     MemoryOrigin
	Actor      AuditEntry
	Model      string
	Evidence   []EvidenceRef
}

// UpdateMemoryInput changes a memory. The change is a new version, never an
// overwrite.
type UpdateMemoryInput struct {
	Title           *string
	Content         *string
	Kind            *MemoryKind
	Confidence      *float64
	ChangeKind      string
	Note            string
	Actor           AuditEntry
	Model           string
	Evidence        []EvidenceRef
	ReplaceEvidence bool
}

// FindMemories selects derived memories.
type FindMemories struct {
	SpaceUID    string
	CreatorID   *int32
	Statuses    []MemoryStatus
	ReviewState MemoryReviewState
	Kind        MemoryKind
	Origin      MemoryOrigin
	Query       string
	Limit       int
	Offset      int
}

const memorySelect = `
SELECT m.id, m.uid, sp.uid, m.creator_id, m.kind, m.title, m.content, m.status, m.review_state,
  m.confidence, m.origin, m.evidence_state, m.version, m.created_ts, m.updated_ts,
  m.last_confirmed_ts
FROM memory m JOIN memory_space sp ON sp.id = m.space_id`

// CreateMemory stores a derived memory with version 1 and its evidence.
func (d *Database) CreateMemory(ctx context.Context, input CreateMemoryInput) (*MemoryDetail, error) {
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin memory creation")
	}
	defer func() { _ = tx.Rollback() }()
	uid, err := d.createMemoryTx(ctx, tx, now, input)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit memory creation")
	}
	return d.GetMemory(ctx, uid)
}

// createMemoryTx inserts one memory, its first version, its evidence and its
// audit event inside an existing transaction. Reviewing a dream proposal uses
// the same code, so an approved memory is created exactly like a manual one.
func (d *Database) createMemoryTx(ctx context.Context, tx *sql.Tx, now int64, input CreateMemoryInput) (string, error) {
	if input.Origin == "" {
		input.Origin = MemoryOriginManual
	}
	switch input.Origin {
	case MemoryOriginManual, MemoryOriginExtraction, MemoryOriginDream, MemoryOriginImport:
	default:
		return "", errors.Errorf("unknown memory origin %q", input.Origin)
	}
	if !input.Kind.Valid() {
		return "", errors.Errorf("unknown memory kind %q", input.Kind)
	}
	title := strings.TrimSpace(input.Title)
	content := strings.TrimSpace(input.Content)
	if title == "" || content == "" {
		return "", errors.New("a memory needs a title and content")
	}
	if len(title) > 300 || len(content) > 8000 {
		return "", errors.New("memory title or content is too long")
	}
	// Sanitize the material again: extraction and dream output is derived from
	// sanitized text, but a model can repeat a value that detection removed.
	clean := sanitize.New().Sanitize(title + "\n" + content)
	title, content = splitSanitizedTitle(clean.Text)

	spaceUID := input.SpaceUID
	if spaceUID == "" {
		spaceUID = DefaultSpaceUID
	}
	space, err := ensureSpaceTx(ctx, tx, now, spaceUID)
	if err != nil {
		return "", err
	}
	status, review, lastConfirmed := MemoryStatusProposed, MemoryReviewUnreviewed, int64(0)
	switch input.Origin {
	case MemoryOriginManual, MemoryOriginImport:
		// A person wrote it, so no model approval is pending.
		status, review, lastConfirmed = MemoryStatusActive, MemoryReviewApproved, now
	}
	uid := uuid.NewString()
	result, err := tx.ExecContext(ctx, `
INSERT INTO memory (uid, space_id, creator_id, kind, title, content, status, review_state, confidence,
  origin, evidence_state, version, created_ts, updated_ts, last_confirmed_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'supported', 1, ?, ?, ?)`,
		uid, space.ID, input.CreatorID, input.Kind, title, content, status, review, clampConfidence(input.Confidence),
		input.Origin, now, now, lastConfirmed)
	if err != nil {
		return "", errors.Wrap(err, "insert memory")
	}
	memoryID, err := result.LastInsertId()
	if err != nil {
		return "", errors.Wrap(err, "read memory id")
	}
	if err := insertMemoryVersionTx(ctx, tx, now, memoryID, 1, title, content, string(status),
		clampConfidence(input.Confidence), "create", input.Actor, input.Model, ""); err != nil {
		return "", err
	}
	if err := linkEvidenceTx(ctx, tx, now, memoryID, 1, space.ID, input.Evidence); err != nil {
		return "", err
	}
	audit := input.Actor
	audit.Action = "memory.created"
	audit.TargetKind = "memory"
	audit.TargetID = uid
	audit.AfterHash = memoryContentHash(title, content)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["kind"] = string(input.Kind)
	audit.Detail["origin"] = string(input.Origin)
	audit.Detail["space"] = spaceUID
	audit.Detail["evidence"] = len(input.Evidence)
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return "", err
	}
	return uid, nil
}

// GetMemory returns one memory with its versions and evidence.
func (d *Database) GetMemory(ctx context.Context, uid string) (*MemoryDetail, error) {
	memory, err := d.getMemoryByUID(ctx, uid)
	if err != nil || memory == nil {
		return nil, err
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin memory read")
	}
	defer func() { _ = tx.Rollback() }()
	memoryID, err := memoryIDTx(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	versions, err := listMemoryVersionsTx(ctx, tx, memoryID)
	if err != nil {
		return nil, err
	}
	evidence, err := listMemoryEvidenceTx(ctx, tx, memoryID, memory.Version)
	if err != nil {
		return nil, err
	}
	_ = tx.Commit()
	return &MemoryDetail{Memory: memory, Versions: versions, Evidence: evidence}, nil
}

// ListMemories returns memories newest first.
func (d *Database) ListMemories(ctx context.Context, find FindMemories) ([]*Memory, error) {
	clauses := make([]string, 0, 6)
	args := make([]any, 0, 8)
	if find.SpaceUID != "" {
		clauses = append(clauses, "sp.uid = ?")
		args = append(args, find.SpaceUID)
	}
	if len(find.Statuses) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(find.Statuses)), ",")
		clauses = append(clauses, "m.status IN ("+placeholders+")")
		for _, status := range find.Statuses {
			args = append(args, status)
		}
	}
	if find.CreatorID != nil {
		clauses = append(clauses, "m.creator_id = ?")
		args = append(args, *find.CreatorID)
	}
	if find.ReviewState != "" {
		clauses = append(clauses, "m.review_state = ?")
		args = append(args, find.ReviewState)
	}
	if find.Kind != "" {
		clauses = append(clauses, "m.kind = ?")
		args = append(args, find.Kind)
	}
	if find.Origin != "" {
		clauses = append(clauses, "m.origin = ?")
		args = append(args, find.Origin)
	}
	if query := strings.TrimSpace(find.Query); query != "" {
		clauses = append(clauses, "(instr(lower(m.title), lower(?)) > 0 OR instr(lower(m.content), lower(?)) > 0)")
		args = append(args, query, query)
	}
	query := memorySelect
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY m.updated_ts DESC, m.id DESC"
	if find.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, find.Limit)
		if find.Offset > 0 {
			query += " OFFSET ?"
			args = append(args, find.Offset)
		}
	}
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list memories")
	}
	defer rows.Close()
	memories := make([]*Memory, 0, 16)
	for rows.Next() {
		memory, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		memories = append(memories, memory)
	}
	return memories, rows.Err()
}

// CountMemoriesForReview returns how many memories await a decision.
func (d *Database) CountMemoriesForReview(ctx context.Context) (int64, error) {
	var count int64
	if err := d.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM memory WHERE review_state = 'unreviewed' AND status = 'proposed'`).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "count memories for review")
	}
	return count, nil
}

// MemoryExistsForSourceVersion reports whether a memory with the same text
// already cites this source version. It makes a retried extraction idempotent
// instead of duplicating proposals.
func (d *Database) MemoryExistsForSourceVersion(ctx context.Context, sourceVersionID int64, title, content string) (bool, error) {
	var count int64
	err := d.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM memory_provenance p JOIN memory m ON m.id = p.memory_id
WHERE p.source_version_id = ? AND m.title = ? AND m.content = ? AND m.status <> 'removed'`,
		sourceVersionID, title, content).Scan(&count)
	if err != nil {
		return false, errors.Wrap(err, "check for an extracted memory")
	}
	return count > 0, nil
}

// MarkSourceExposed records that sanitized text of this source has been sent to
// a provider. It never becomes true for a source whose text was never used.
func (d *Database) MarkSourceExposed(ctx context.Context, sourceID int64) error {
	if _, err := d.db.ExecContext(ctx, `
UPDATE source SET external_exposure = 'SANITIZED' WHERE id = ? AND external_exposure = 'NONE'`, sourceID); err != nil {
		return errors.Wrapf(err, "mark source %d exposed", sourceID)
	}
	return nil
}

// CountSourceMemories counts the current memories citing a source.
func (d *Database) CountSourceMemories(ctx context.Context, sourceID int64) (int64, error) {
	var count int64
	err := d.db.QueryRowContext(ctx, `
SELECT COUNT(DISTINCT p.memory_id)
FROM memory_provenance p JOIN memory m ON m.id = p.memory_id
WHERE p.source_id = ? AND p.memory_version = m.version AND m.status NOT IN ('removed', 'rejected')`,
		sourceID).Scan(&count)
	if err != nil {
		return 0, errors.Wrapf(err, "count memories of source %d", sourceID)
	}
	return count, nil
}

// UpdateMemory writes a new version. The previous version stays in the
// changelog, and provenance is copied unless the caller replaces it.
func (d *Database) UpdateMemory(ctx context.Context, uid string, input UpdateMemoryInput) (*MemoryDetail, error) {
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin memory update")
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := d.updateMemoryTx(ctx, tx, now, uid, input); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit memory update")
	}
	return d.GetMemory(ctx, uid)
}

// updateMemoryTx writes one version inside an existing transaction.
func (d *Database) updateMemoryTx(ctx context.Context, tx *sql.Tx, now int64, uid string, input UpdateMemoryInput) (string, error) {
	memory, err := getMemoryTx(ctx, tx, uid)
	if err != nil {
		return "", err
	}
	if memory == nil {
		return "", errors.Errorf("memory %s does not exist", uid)
	}
	if memory.Status == MemoryStatusRemoved {
		return "", errors.New("a removed memory cannot be edited")
	}
	title, content, kind, confidence := memory.Title, memory.Content, memory.Kind, memory.Confidence
	if input.Title != nil {
		title = strings.TrimSpace(*input.Title)
	}
	if input.Content != nil {
		content = strings.TrimSpace(*input.Content)
	}
	if input.Kind != nil {
		if !input.Kind.Valid() {
			return "", errors.Errorf("unknown memory kind %q", *input.Kind)
		}
		kind = *input.Kind
	}
	if input.Confidence != nil {
		confidence = clampConfidence(*input.Confidence)
	}
	if title == "" || content == "" {
		return "", errors.New("a memory needs a title and content")
	}
	if len(title) > 300 || len(content) > 8000 {
		return "", errors.New("memory title or content is too long")
	}
	clean := sanitize.New().Sanitize(title + "\n" + content)
	title, content = splitSanitizedTitle(clean.Text)

	changeKind := input.ChangeKind
	if changeKind == "" {
		changeKind = "update"
	}
	switch changeKind {
	case "update", "correct", "merge":
	default:
		return "", errors.Errorf("unsupported memory change kind %q", changeKind)
	}
	version := memory.Version + 1
	if _, err := tx.ExecContext(ctx, `
UPDATE memory SET title = ?, content = ?, kind = ?, confidence = ?, version = ?,
  updated_ts = ?, last_confirmed_ts = ?
WHERE id = ?`, title, content, kind, confidence, version, now, now, memory.ID); err != nil {
		return "", errors.Wrapf(err, "update memory %s", uid)
	}
	if err := insertMemoryVersionTx(ctx, tx, now, memory.ID, version, title, content,
		string(memory.Status), confidence, changeKind, input.Actor, input.Model, input.Note); err != nil {
		return "", err
	}
	if input.ReplaceEvidence {
		if _, err := tx.ExecContext(ctx, `DELETE FROM memory_provenance WHERE memory_id = ? AND memory_version = ?`,
			memory.ID, version); err != nil {
			return "", errors.Wrap(err, "replace memory evidence")
		}
		spaceID, err := spaceIDForMemoryTx(ctx, tx, memory.ID)
		if err != nil {
			return "", err
		}
		if err := linkEvidenceTx(ctx, tx, now, memory.ID, version, spaceID, input.Evidence); err != nil {
			return "", err
		}
	} else if err := copyEvidenceTx(ctx, tx, now, memory.ID, memory.Version, version); err != nil {
		return "", err
	}
	audit := input.Actor
	audit.Action = "memory.updated"
	audit.TargetKind = "memory"
	audit.TargetID = uid
	audit.BeforeHash = memoryContentHash(memory.Title, memory.Content)
	audit.AfterHash = memoryContentHash(title, content)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["change_kind"] = changeKind
	audit.Detail["version"] = version
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return "", err
	}
	return uid, nil
}

// ReviewMemory records a human decision about a proposed memory. It never
// deletes anything: a rejection keeps the proposal and its evidence visible.
func (d *Database) ReviewMemory(ctx context.Context, uid string, approve bool, entry AuditEntry, note string) (*MemoryDetail, error) {
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin memory review")
	}
	defer func() { _ = tx.Rollback() }()
	memory, err := getMemoryTx(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	if memory == nil {
		return nil, errors.Errorf("memory %s does not exist", uid)
	}
	if memory.Status != MemoryStatusProposed && memory.ReviewState != MemoryReviewUnreviewed {
		return nil, errors.New("only an unreviewed proposal can be reviewed")
	}
	status, review := MemoryStatusActive, MemoryReviewApproved
	if !approve {
		status, review = MemoryStatusRejected, MemoryReviewRejected
	}
	lastConfirmed := memory.LastConfirmedTs
	if approve {
		lastConfirmed = now
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE memory SET status = ?, review_state = ?, updated_ts = ?, last_confirmed_ts = ? WHERE id = ?`,
		status, review, now, lastConfirmed, memory.ID); err != nil {
		return nil, errors.Wrapf(err, "review memory %s", uid)
	}
	audit := entry
	action := "memory.rejected"
	if approve {
		action = "memory.approved"
	}
	audit.Action = action
	audit.TargetKind = "memory"
	audit.TargetID = uid
	audit.BeforeHash = string(memory.Status)
	audit.AfterHash = string(status)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["note"] = note
	audit.Detail["version"] = memory.Version
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit memory review")
	}
	return d.GetMemory(ctx, uid)
}

// DeleteMemory forgets a memory. The row and its versions stay for the audit
// trail; retrieval stops returning it immediately.
func (d *Database) DeleteMemory(ctx context.Context, uid string, entry AuditEntry, reason string) (*MemoryDetail, error) {
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin memory deletion")
	}
	defer func() { _ = tx.Rollback() }()
	memory, err := getMemoryTx(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	if memory == nil {
		return nil, errors.Errorf("memory %s does not exist", uid)
	}
	if memory.Status == MemoryStatusRemoved {
		_ = tx.Rollback()
		return d.GetMemory(ctx, uid)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE memory SET status = 'removed', updated_ts = ? WHERE id = ?`,
		now, memory.ID); err != nil {
		return nil, errors.Wrapf(err, "delete memory %s", uid)
	}
	audit := entry
	audit.Action = "memory.removed"
	audit.TargetKind = "memory"
	audit.TargetID = uid
	audit.BeforeHash = string(memory.Status)
	audit.AfterHash = string(MemoryStatusRemoved)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["reason"] = reason
	audit.Detail["version"] = memory.Version
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit memory deletion")
	}
	return d.GetMemory(ctx, uid)
}

// reconcileMemoriesForSourceTx reevaluates every memory citing a source whose
// evidence just disappeared. A memory with no usable evidence becomes stale; it
// is not deleted, because the user should see what was believed and why it
// stopped being supported.
func reconcileMemoriesForSourceTx(ctx context.Context, tx *sql.Tx, sourceID, now int64, entry AuditEntry) error {
	rows, err := tx.QueryContext(ctx, `
SELECT DISTINCT p.memory_id FROM memory_provenance p JOIN memory m ON m.id = p.memory_id
WHERE p.source_id = ? AND p.memory_version = m.version`, sourceID)
	if err != nil {
		return errors.Wrap(err, "select memories for evidence check")
	}
	memoryIDs := make([]int64, 0, 8)
	for rows.Next() {
		var memoryID int64
		if err := rows.Scan(&memoryID); err != nil {
			_ = rows.Close()
			return errors.Wrap(err, "scan memory for evidence check")
		}
		memoryIDs = append(memoryIDs, memoryID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return errors.Wrap(err, "read memories for evidence check")
	}
	_ = rows.Close()
	for _, memoryID := range memoryIDs {
		if err := reevaluateMemoryEvidenceTx(ctx, tx, memoryID, now, entry); err != nil {
			return err
		}
	}
	// Observations, mental models and unreviewed proposals cite the same
	// sources. Losing evidence must reach them in the same transaction.
	return reconcileCognitionForSourceTx(ctx, tx, sourceID, now, entry)
}

func reevaluateMemoryEvidenceTx(ctx context.Context, tx *sql.Tx, memoryID, now int64, entry AuditEntry) error {
	var status string
	var version int64
	var previous string
	if err := tx.QueryRowContext(ctx,
		`SELECT status, version, evidence_state FROM memory WHERE id = ?`, memoryID).
		Scan(&status, &version, &previous); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return errors.Wrapf(err, "read memory %d for evidence check", memoryID)
	}
	var total, usable int64
	if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*), COALESCE(SUM(CASE WHEN s.status = 'active' AND s.include_in_memory = 1 THEN 1 ELSE 0 END), 0)
FROM memory_provenance p JOIN source s ON s.id = p.source_id
WHERE p.memory_id = ? AND p.memory_version = ?`, memoryID, version).Scan(&total, &usable); err != nil {
		return errors.Wrapf(err, "count evidence of memory %d", memoryID)
	}
	state := MemoryEvidenceSupported
	switch {
	case total == 0 || usable == 0:
		state = MemoryEvidenceUnsupported
	case usable < total:
		state = MemoryEvidencePartial
	}
	nextStatus := status
	switch {
	case state == MemoryEvidenceUnsupported && status == string(MemoryStatusActive):
		nextStatus = string(MemoryStatusStale)
	case state != MemoryEvidenceUnsupported && status == string(MemoryStatusStale):
		// Evidence came back. Restore only what a person had approved.
		var review string
		if err := tx.QueryRowContext(ctx, `SELECT review_state FROM memory WHERE id = ?`, memoryID).Scan(&review); err != nil {
			return errors.Wrapf(err, "read memory review state %d", memoryID)
		}
		if review == string(MemoryReviewApproved) {
			nextStatus = string(MemoryStatusActive)
		}
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE memory SET evidence_state = ?, status = ?, updated_ts = ? WHERE id = ?`,
		state, nextStatus, now, memoryID); err != nil {
		return errors.Wrapf(err, "update memory evidence state %d", memoryID)
	}
	if string(state) == previous && nextStatus == status {
		return nil
	}
	var uid string
	if err := tx.QueryRowContext(ctx, `SELECT uid FROM memory WHERE id = ?`, memoryID).Scan(&uid); err != nil {
		return errors.Wrapf(err, "read memory uid %d", memoryID)
	}
	audit := entry
	audit.Action = "memory.evidence_changed"
	audit.TargetKind = "memory"
	audit.TargetID = uid
	audit.BeforeHash = previous + "/" + status
	audit.AfterHash = string(state) + "/" + nextStatus
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["evidence_total"] = total
	audit.Detail["evidence_usable"] = usable
	if nextStatus != status {
		audit.Detail["previous_status"] = status
		audit.Detail["status"] = nextStatus
	}
	if _, err := (&Database{}).appendAuditRow(ctx, tx, now, audit); err != nil {
		return err
	}
	return nil
}

func (d *Database) getMemoryByUID(ctx context.Context, uid string) (*Memory, error) {
	row := d.db.QueryRowContext(ctx, memorySelect+` WHERE m.uid = ?`, uid)
	memory, err := scanMemory(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get memory %s", uid)
	}
	return memory, nil
}

func getMemoryTx(ctx context.Context, tx *sql.Tx, uid string) (*Memory, error) {
	row := tx.QueryRowContext(ctx, memorySelect+` WHERE m.uid = ?`, uid)
	memory, err := scanMemory(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get memory %s", uid)
	}
	return memory, nil
}

func scanMemory(row rowScanner) (*Memory, error) {
	memory := &Memory{}
	var kind, status, review, origin, evidence string
	if err := row.Scan(&memory.ID, &memory.UID, &memory.SpaceUID, &memory.CreatorID, &kind, &memory.Title,
		&memory.Content, &status, &review, &memory.Confidence, &origin, &evidence,
		&memory.Version, &memory.CreatedTs, &memory.UpdatedTs, &memory.LastConfirmedTs); err != nil {
		return nil, err
	}
	memory.Kind = MemoryKind(kind)
	memory.Status = MemoryStatus(status)
	memory.ReviewState = MemoryReviewState(review)
	memory.Origin = MemoryOrigin(origin)
	memory.EvidenceState = MemoryEvidenceState(evidence)
	return memory, nil
}

func memoryIDTx(ctx context.Context, tx *sql.Tx, uid string) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM memory WHERE uid = ?`, uid).Scan(&id); err != nil {
		return 0, errors.Wrapf(err, "read memory id %s", uid)
	}
	return id, nil
}

func spaceIDForMemoryTx(ctx context.Context, tx *sql.Tx, memoryID int64) (int64, error) {
	var spaceID int64
	if err := tx.QueryRowContext(ctx, `SELECT space_id FROM memory WHERE id = ?`, memoryID).Scan(&spaceID); err != nil {
		return 0, errors.Wrapf(err, "read memory space %d", memoryID)
	}
	return spaceID, nil
}

func insertMemoryVersionTx(ctx context.Context, tx *sql.Tx, now, memoryID, version int64,
	title, content, status string, confidence float64, changeKind string, actor AuditEntry, model, note string) error {
	actorKind := actor.ActorKind
	switch actorKind {
	case ActorUser, ActorDream, ActorImport, ActorModel:
	default:
		if model != "" {
			actorKind = ActorModel
		} else {
			actorKind = ActorSystem
		}
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO memory_version (memory_id, version, title, content, status, confidence,
  change_kind, actor_kind, actor_id, model, note, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		memoryID, version, title, content, status, confidence, changeKind,
		actorKind, actor.ActorID, model, note, now); err != nil {
		return errors.Wrapf(err, "insert version %d of memory %d", version, memoryID)
	}
	return nil
}

func listMemoryVersionsTx(ctx context.Context, tx *sql.Tx, memoryID int64) ([]*MemoryVersion, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT version, title, content, status, confidence, change_kind, actor_kind, actor_id,
  model, note, created_ts
FROM memory_version WHERE memory_id = ? ORDER BY version`, memoryID)
	if err != nil {
		return nil, errors.Wrapf(err, "list versions of memory %d", memoryID)
	}
	defer rows.Close()
	versions := make([]*MemoryVersion, 0, 4)
	for rows.Next() {
		version := &MemoryVersion{}
		if err := rows.Scan(&version.Version, &version.Title, &version.Content, &version.Status,
			&version.Confidence, &version.ChangeKind, &version.ActorKind, &version.ActorID,
			&version.Model, &version.Note, &version.CreatedTs); err != nil {
			return nil, errors.Wrap(err, "scan memory version")
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

func listMemoryEvidenceTx(ctx context.Context, tx *sql.Tx, memoryID, version int64) ([]*MemoryEvidence, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT p.relation, s.kind, s.source_uid, sv.version, p.chunk_id,
  (s.status = 'active' AND s.include_in_memory = 1)
FROM memory_provenance p
JOIN source s ON s.id = p.source_id
JOIN source_version sv ON sv.id = p.source_version_id
WHERE p.memory_id = ? AND p.memory_version = ?
ORDER BY p.id`, memoryID, version)
	if err != nil {
		return nil, errors.Wrapf(err, "list evidence of memory %d", memoryID)
	}
	defer rows.Close()
	evidence := make([]*MemoryEvidence, 0, 4)
	for rows.Next() {
		entry := &MemoryEvidence{}
		var kind, sourceUID string
		var chunkID sql.NullInt64
		var usable int
		if err := rows.Scan(&entry.Relation, &kind, &sourceUID, &entry.SourceVersion, &chunkID, &usable); err != nil {
			return nil, errors.Wrap(err, "scan memory evidence")
		}
		entry.SourceKind = SourceKind(kind)
		entry.SourceUID = sourceUID
		if chunkID.Valid {
			id := chunkID.Int64
			entry.ChunkID = &id
		}
		entry.Usable = usable == 1
		evidence = append(evidence, entry)
	}
	return evidence, rows.Err()
}

// linkEvidenceTx resolves references and inserts provenance rows. Evidence must
// live in the same space as the memory: a derived memory may never widen the
// scope of what it cites.
func linkEvidenceTx(ctx context.Context, tx *sql.Tx, now, memoryID, version, spaceID int64, refs []EvidenceRef) error {
	for _, ref := range refs {
		if !ref.SourceKind.Valid() || ref.SourceUID == "" {
			return errors.New("evidence needs a source kind and uid")
		}
		relation := ref.Relation
		if relation == "" {
			relation = "supports"
		}
		if relation != "supports" && relation != "contradicts" {
			return errors.Errorf("unknown evidence relation %q", relation)
		}
		var sourceID, sourceSpaceID int64
		if err := tx.QueryRowContext(ctx, `
SELECT id, space_id FROM source WHERE kind = ? AND source_uid = ?`,
			ref.SourceKind, ref.SourceUID).Scan(&sourceID, &sourceSpaceID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errors.Errorf("evidence %s/%s does not exist", ref.SourceKind, ref.SourceUID)
			}
			return errors.Wrap(err, "resolve evidence source")
		}
		if sourceSpaceID != spaceID {
			return errors.New("evidence belongs to another memory space")
		}
		sourceVersion := ref.SourceVersion
		var sourceVersionID int64
		if sourceVersion == "" {
			// Cite the newest observed version of the source. The version key
			// is not the raw updated timestamp, so it must be read here.
			err := tx.QueryRowContext(ctx, `
SELECT id, version FROM source_version WHERE source_id = ? ORDER BY id DESC LIMIT 1`,
				sourceID).Scan(&sourceVersionID, &sourceVersion)
			if errors.Is(err, sql.ErrNoRows) {
				return errors.Errorf("evidence %s/%s has no version yet", ref.SourceKind, ref.SourceUID)
			}
			if err != nil {
				return errors.Wrap(err, "resolve current evidence version")
			}
		} else if err := tx.QueryRowContext(ctx, `
SELECT id FROM source_version WHERE source_id = ? AND version = ?`,
			sourceID, sourceVersion).Scan(&sourceVersionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errors.Errorf("evidence %s/%s has no version %s", ref.SourceKind, ref.SourceUID, sourceVersion)
			}
			return errors.Wrap(err, "resolve evidence version")
		}
		var chunkID any
		if ref.ChunkID != nil {
			var chunkSourceID, chunkVersionID int64
			if err := tx.QueryRowContext(ctx, `SELECT source_id, source_version_id FROM chunk WHERE id = ?`,
				*ref.ChunkID).Scan(&chunkSourceID, &chunkVersionID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return errors.Errorf("evidence chunk %d does not exist", *ref.ChunkID)
				}
				return errors.Wrap(err, "resolve evidence chunk")
			}
			if chunkSourceID != sourceID || chunkVersionID != sourceVersionID {
				return errors.New("evidence chunk does not belong to the cited source version")
			}
			chunkID = *ref.ChunkID
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO memory_provenance (memory_id, memory_version, source_id, source_version_id,
  chunk_id, relation, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (memory_id, memory_version, source_version_id, relation) DO NOTHING`,
			memoryID, version, sourceID, sourceVersionID, chunkID, relation, now); err != nil {
			return errors.Wrap(err, "insert memory evidence")
		}
	}
	return nil
}

func copyEvidenceTx(ctx context.Context, tx *sql.Tx, now, memoryID, fromVersion, toVersion int64) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO memory_provenance (memory_id, memory_version, source_id, source_version_id,
  chunk_id, relation, created_ts)
SELECT memory_id, ?, source_id, source_version_id, chunk_id, relation, ?
FROM memory_provenance WHERE memory_id = ? AND memory_version = ?`,
		toVersion, now, memoryID, fromVersion)
	if err != nil {
		return errors.Wrap(err, "copy memory evidence")
	}
	return nil
}

func clampConfidence(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

// splitSanitizedTitle splits text sanitized as title + newline + content.
func splitSanitizedTitle(text string) (string, string) {
	title, content, found := strings.Cut(text, "\n")
	if !found {
		return strings.TrimSpace(title), strings.TrimSpace(title)
	}
	return strings.TrimSpace(title), strings.TrimSpace(content)
}

func memoryContentHash(title, content string) string {
	sum := sha256.Sum256([]byte(title + "\n" + content))
	return hex.EncodeToString(sum[:])
}
