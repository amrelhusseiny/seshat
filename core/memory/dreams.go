package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/sanitize"
)

// DreamState is the durable lifecycle of a consolidation run.
type DreamState string

const (
	DreamStateQueued              DreamState = "QUEUED"
	DreamStateRunning             DreamState = "RUNNING"
	DreamStateCompleted           DreamState = "COMPLETED"
	DreamStateCompletedWithErrors DreamState = "COMPLETED_WITH_ERRORS"
	DreamStateFailed              DreamState = "FAILED"
	DreamStateCancelled           DreamState = "CANCELLED"
	DreamStateSuperseded          DreamState = "SUPERSEDED"
)

// IsTerminal reports whether the dream will not run again without user action.
func (s DreamState) IsTerminal() bool {
	switch s {
	case DreamStateCompleted, DreamStateCompletedWithErrors, DreamStateFailed,
		DreamStateCancelled, DreamStateSuperseded:
		return true
	default:
		return false
	}
}

// DreamInitiation says why a dream ran.
type DreamInitiation string

const (
	DreamInitiatedManually  DreamInitiation = "manual"
	DreamInitiatedScheduled DreamInitiation = "scheduled"
	DreamInitiatedScoped    DreamInitiation = "scoped"
)

// DreamProposalKind is the operation a dream suggests.
type DreamProposalKind string

const (
	DreamProposalAdd         DreamProposalKind = "add"
	DreamProposalUpdate      DreamProposalKind = "update"
	DreamProposalObsolete    DreamProposalKind = "obsolete"
	DreamProposalMerge       DreamProposalKind = "merge"
	DreamProposalConflict    DreamProposalKind = "conflict"
	DreamProposalObservation DreamProposalKind = "observation"
	DreamProposalMentalModel DreamProposalKind = "mental_model"
)

// IsMemoryOperation reports whether approving the proposal changes a memory.
func (k DreamProposalKind) IsMemoryOperation() bool {
	switch k {
	case DreamProposalAdd, DreamProposalUpdate, DreamProposalObsolete,
		DreamProposalMerge, DreamProposalConflict:
		return true
	default:
		return false
	}
}

// Valid reports whether the kind is recognized.
func (k DreamProposalKind) Valid() bool {
	switch k {
	case DreamProposalAdd, DreamProposalUpdate, DreamProposalObsolete,
		DreamProposalMerge, DreamProposalConflict, DreamProposalObservation,
		DreamProposalMentalModel:
		return true
	default:
		return false
	}
}

// DreamProposalState is the human decision and application state.
type DreamProposalState string

const (
	DreamProposalProposed DreamProposalState = "proposed"
	DreamProposalApplied  DreamProposalState = "applied"
	DreamProposalRejected DreamProposalState = "rejected"
	// DreamProposalStale lost its evidence. It stays visible but cannot be
	// approved until evidence returns.
	DreamProposalStale  DreamProposalState = "stale"
	DreamProposalFailed DreamProposalState = "failed"
)

// Dream is one consolidation run over a bounded set of memories.
type Dream struct {
	ID              int64
	UID             string
	SpaceUID        string
	CreatorID       int32
	InitiatedBy     DreamInitiation
	State           DreamState
	Model           string
	ScopeMemoryUIDs []string
	MemoryCount     int
	BatchCount      int
	ProposalCount   int
	InputUnits      int
	OutputUnits     int
	ErrorCode       string
	ErrorMessage    string
	JobID           *int64
	CreatedTs       int64
	StartedTs       int64
	FinishedTs      int64
}

// DreamProposalEvidence is one verified citation on a proposal.
type DreamProposalEvidence struct {
	SourceKind    SourceKind
	SourceUID     string
	SourceVersion string
	ChunkID       *int64
	Relation      string
	// Usable reports whether the source is still active and included.
	Usable bool
}

// DreamProposal is one suggested operation, with the evidence behind it.
type DreamProposal struct {
	ID                  int64
	UID                 string
	DreamID             int64
	DreamUID            string
	SpaceUID            string
	CreatorID           int32
	Kind                DreamProposalKind
	TargetMemoryID      int64
	TargetMemoryUID     string
	TargetMemoryVersion int64
	Title               string
	Content             string
	MemoryKind          MemoryKind
	Confidence          float64
	Rationale           string
	// MergeUIDs are the memories a merge would absorb.
	MergeUIDs []string
	// ConflictUID is the memory the target contradicts.
	ConflictUID string
	// ModelKind classifies a mental model.
	ModelKind       string
	Evidence        []*DreamProposalEvidence
	State           DreamProposalState
	ResultUID       string
	ReviewActorKind string
	ReviewActorID   string
	ReviewNote      string
	ReviewedTs      int64
	ErrorCode       string
	ErrorMessage    string
	CreatedTs       int64
	UpdatedTs       int64
}

// DreamDetail is a dream with its proposals.
type DreamDetail struct {
	Dream     *Dream
	Proposals []*DreamProposal
}

// FindDreams selects consolidation runs.
type FindDreams struct {
	SpaceUID  string
	CreatorID *int32
	State     DreamState
	Limit     int
	Offset    int
}

// FindDreamProposals selects proposals.
type FindDreamProposals struct {
	DreamUID  string
	SpaceUID  string
	CreatorID *int32
	State     DreamProposalState
	Kind      DreamProposalKind
	Limit     int
	Offset    int
}

// RunDreamInput asks for a consolidation run. The scope is always one space and
// one person, and optionally an explicit list of memories.
type RunDreamInput struct {
	SpaceUID    string
	CreatorID   int32
	MemoryUIDs  []string
	InitiatedBy DreamInitiation
	Actor       AuditEntry
}

// DreamConfig is the schedule and budget of scheduled dreaming.
type DreamConfig struct {
	Enabled          bool
	Hour             int
	MaxMemories      int
	MaxBatches       int
	MinIntervalHours int
	SpaceUIDs        []string
	LastRunTs        int64
	UpdatedTs        int64
}

const dreamSelect = `
SELECT d.id, d.uid, sp.uid, d.creator_id, d.initiated_by, d.state, d.model, d.scope,
  d.memory_count, d.batch_count, d.proposal_count, d.input_units, d.output_units,
  d.error_code, d.error_message, d.job_id, d.created_ts, d.started_ts, d.finished_ts
FROM dream d JOIN memory_space sp ON sp.id = d.space_id`

// CreateDream records a queued dream and a durable job to run it. It never
// calls a provider: the worker does that, so the API answers immediately.
func (d *Database) CreateDream(ctx context.Context, input RunDreamInput) (*Dream, error) {
	initiatedBy := input.InitiatedBy
	if initiatedBy == "" {
		initiatedBy = DreamInitiatedManually
	}
	switch initiatedBy {
	case DreamInitiatedManually, DreamInitiatedScheduled, DreamInitiatedScoped:
	default:
		return nil, errors.Errorf("unknown dream initiation %q", initiatedBy)
	}
	if len(input.MemoryUIDs) > 200 {
		return nil, errors.New("a dream can name at most 200 memories")
	}
	if input.CreatorID <= 0 {
		return nil, errors.New("a dream needs a creator")
	}
	spaceUID := input.SpaceUID
	if spaceUID == "" {
		spaceUID = DefaultSpaceUID
	}
	scope, err := json.Marshal(dreamScope{MemoryUIDs: input.MemoryUIDs})
	if err != nil {
		return nil, errors.Wrap(err, "encode dream scope")
	}
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin dream creation")
	}
	defer func() { _ = tx.Rollback() }()
	space, err := ensureSpaceTx(ctx, tx, now, spaceUID)
	if err != nil {
		return nil, err
	}
	uid := uuid.NewString()
	result, err := tx.ExecContext(ctx, `
INSERT INTO dream (uid, space_id, creator_id, initiated_by, state, scope, created_ts)
VALUES (?, ?, ?, ?, 'QUEUED', ?, ?)`,
		uid, space.ID, input.CreatorID, initiatedBy, string(scope), now)
	if err != nil {
		return nil, errors.Wrap(err, "insert dream")
	}
	dreamID, err := result.LastInsertId()
	if err != nil {
		return nil, errors.Wrap(err, "read dream id")
	}
	job, err := d.enqueueJobTx(ctx, tx, now, EnqueueJob{
		Kind:    JobKindDream,
		Payload: `{"dream_uid":"` + uid + `"}`,
	})
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE dream SET job_id = ? WHERE id = ?`, job.ID, dreamID); err != nil {
		return nil, errors.Wrap(err, "link dream job")
	}
	audit := input.Actor
	audit.Action = "dream.queued"
	audit.TargetKind = "dream"
	audit.TargetID = uid
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["space"] = spaceUID
	audit.Detail["initiated_by"] = string(initiatedBy)
	audit.Detail["scope_memories"] = len(input.MemoryUIDs)
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit dream creation")
	}
	return d.GetDreamRow(ctx, uid)
}

type dreamScope struct {
	MemoryUIDs []string `json:"memory_uids"`
}

// GetDreamRow returns the dream record without its proposals.
func (d *Database) GetDreamRow(ctx context.Context, uid string) (*Dream, error) {
	row := d.db.QueryRowContext(ctx, dreamSelect+` WHERE d.uid = ?`, uid)
	dream, err := scanDream(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get dream %s", uid)
	}
	return dream, nil
}

// GetDream returns a dream with every proposal it produced.
func (d *Database) GetDream(ctx context.Context, uid string) (*DreamDetail, error) {
	dream, err := d.GetDreamRow(ctx, uid)
	if err != nil || dream == nil {
		return nil, err
	}
	proposals, err := d.ListDreamProposals(ctx, FindDreamProposals{DreamUID: uid})
	if err != nil {
		return nil, err
	}
	return &DreamDetail{Dream: dream, Proposals: proposals}, nil
}

// ListDreams returns dreams newest first.
func (d *Database) ListDreams(ctx context.Context, find FindDreams) ([]*Dream, error) {
	clauses := make([]string, 0, 3)
	args := make([]any, 0, 4)
	if find.SpaceUID != "" {
		clauses = append(clauses, "sp.uid = ?")
		args = append(args, find.SpaceUID)
	}
	if find.CreatorID != nil {
		clauses = append(clauses, "d.creator_id = ?")
		args = append(args, *find.CreatorID)
	}
	if find.State != "" {
		clauses = append(clauses, "d.state = ?")
		args = append(args, find.State)
	}
	query := dreamSelect
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY d.id DESC"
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
		return nil, errors.Wrap(err, "list dreams")
	}
	defer rows.Close()
	dreams := make([]*Dream, 0, 8)
	for rows.Next() {
		dream, err := scanDream(rows)
		if err != nil {
			return nil, err
		}
		dreams = append(dreams, dream)
	}
	return dreams, rows.Err()
}

// ListDreamProposals returns proposals in the order a person should read them:
// memory changes first, then cognition.
func (d *Database) ListDreamProposals(ctx context.Context, find FindDreamProposals) ([]*DreamProposal, error) {
	clauses := make([]string, 0, 6)
	args := make([]any, 0, 8)
	if find.DreamUID != "" {
		clauses = append(clauses, "d.uid = ?")
		args = append(args, find.DreamUID)
	}
	if find.SpaceUID != "" {
		clauses = append(clauses, "sp.uid = ?")
		args = append(args, find.SpaceUID)
	}
	if find.CreatorID != nil {
		clauses = append(clauses, "p.creator_id = ?")
		args = append(args, *find.CreatorID)
	}
	if find.State != "" {
		clauses = append(clauses, "p.state = ?")
		args = append(args, find.State)
	}
	if find.Kind != "" {
		clauses = append(clauses, "p.kind = ?")
		args = append(args, find.Kind)
	}
	query := proposalSelect
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += ` ORDER BY CASE p.kind
    WHEN 'add' THEN 1 WHEN 'update' THEN 2 WHEN 'merge' THEN 3
    WHEN 'obsolete' THEN 4 WHEN 'conflict' THEN 5
    WHEN 'observation' THEN 6 ELSE 7 END, p.id`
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
		return nil, errors.Wrap(err, "list dream proposals")
	}
	defer rows.Close()
	proposals := make([]*DreamProposal, 0, 8)
	for rows.Next() {
		proposal, err := scanProposal(rows)
		if err != nil {
			return nil, err
		}
		proposals = append(proposals, proposal)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, proposal := range proposals {
		evidence, err := d.listProposalEvidence(ctx, proposal.ID)
		if err != nil {
			return nil, err
		}
		proposal.Evidence = evidence
	}
	return proposals, nil
}

const proposalSelect = `
SELECT p.id, p.uid, d.id, d.uid, sp.uid, p.creator_id, p.kind, p.target_memory_id,
  p.target_memory_version, COALESCE(tm.uid, ''), p.title, p.content, p.memory_kind, p.confidence, p.rationale,
  p.payload, p.state, p.result_uid, p.review_actor_kind, p.review_actor_id, p.review_note,
  p.reviewed_ts, p.error_code, p.error_message, p.created_ts, p.updated_ts
FROM dream_proposal p
JOIN dream d ON d.id = p.dream_id
JOIN memory_space sp ON sp.id = p.space_id
LEFT JOIN memory tm ON tm.id = p.target_memory_id`

// GetDreamProposal returns one proposal with its evidence.
func (d *Database) GetDreamProposal(ctx context.Context, uid string) (*DreamProposal, error) {
	row := d.db.QueryRowContext(ctx, proposalSelect+` WHERE p.uid = ?`, uid)
	proposal, err := scanProposal(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get dream proposal %s", uid)
	}
	evidence, err := d.listProposalEvidence(ctx, proposal.ID)
	if err != nil {
		return nil, err
	}
	proposal.Evidence = evidence
	return proposal, nil
}

// MarkDreamRunning starts a run and records the model that produced it. A dream
// left RUNNING by a previous process is restarted: its unreviewed proposals are
// discarded and the restart is audited, so a crash cannot duplicate a proposal.
func (d *Database) MarkDreamRunning(ctx context.Context, uid, model string, entry AuditEntry) (*Dream, error) {
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin dream start")
	}
	defer func() { _ = tx.Rollback() }()
	dream, err := getDreamTx(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	if dream == nil {
		return nil, errors.Errorf("dream %s does not exist", uid)
	}
	if dream.State.IsTerminal() {
		return nil, errors.Errorf("dream %s already finished as %s", uid, dream.State)
	}
	if dream.State == DreamStateRunning {
		if _, err := tx.ExecContext(ctx, `DELETE FROM dream_proposal WHERE dream_id = ? AND state = 'proposed'`,
			dream.ID); err != nil {
			return nil, errors.Wrap(err, "discard interrupted dream proposals")
		}
		audit := entry
		audit.Action = "dream.restarted"
		audit.TargetKind = "dream"
		audit.TargetID = uid
		if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
			return nil, err
		}
	} else {
		audit := entry
		audit.Action = "dream.started"
		audit.TargetKind = "dream"
		audit.TargetID = uid
		audit.Detail = map[string]any{"model": model}
		if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE dream SET state = 'RUNNING', model = ?, started_ts = ?, proposal_count = 0,
  memory_count = 0, batch_count = 0, input_units = 0, output_units = 0,
  error_code = '', error_message = ''
WHERE id = ?`, model, now, dream.ID); err != nil {
		return nil, errors.Wrapf(err, "start dream %s", uid)
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit dream start")
	}
	return d.GetDreamRow(ctx, uid)
}

// FinishDream records the outcome of a run. The counts are the truth of what
// happened, including a partial success.
func (d *Database) FinishDream(ctx context.Context, uid string, state DreamState, counts DreamCounts, errCode, errMsg string, entry AuditEntry) (*Dream, error) {
	if !state.IsTerminal() {
		return nil, errors.Errorf("dream %s cannot finish as %s", uid, state)
	}
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin dream finish")
	}
	defer func() { _ = tx.Rollback() }()
	dream, err := getDreamTx(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	if dream == nil {
		return nil, errors.Errorf("dream %s does not exist", uid)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE dream SET state = ?, memory_count = ?, batch_count = ?, proposal_count = ?,
  input_units = input_units + ?, output_units = output_units + ?, error_code = ?,
  error_message = ?, finished_ts = ?
WHERE id = ?`, state, counts.Memories, counts.Batches, counts.Proposals,
		counts.InputUnits, counts.OutputUnits, errCode, errMsg, now, dream.ID); err != nil {
		return nil, errors.Wrapf(err, "finish dream %s", uid)
	}
	audit := entry
	audit.Action = "dream.finished"
	audit.TargetKind = "dream"
	audit.TargetID = uid
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["state"] = string(state)
	audit.Detail["memories"] = counts.Memories
	audit.Detail["proposals"] = counts.Proposals
	audit.Detail["error_code"] = errCode
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit dream finish")
	}
	return d.GetDreamRow(ctx, uid)
}

// DreamCounts is what a run actually produced.
type DreamCounts struct {
	Memories    int
	Batches     int
	Proposals   int
	InputUnits  int
	OutputUnits int
}

// MarkMemoriesDreamed rotates the selection: these memories move to the back of
// the queue, so a later dream visits what has not been considered recently.
func (d *Database) MarkMemoriesDreamed(ctx context.Context, ids []int64, ts int64) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	args = append(args, ts)
	for _, id := range ids {
		args = append(args, id)
	}
	if _, err := d.db.ExecContext(ctx, `UPDATE memory SET last_dream_ts = ? WHERE id IN (`+placeholders+`)`,
		args...); err != nil {
		return errors.Wrap(err, "mark memories dreamed")
	}
	return nil
}

// DreamCandidate is one memory selected for consolidation, with the usable
// evidence excerpts the prompt may cite.
type DreamCandidate struct {
	Memory   *Memory
	Evidence []*DreamEvidence
}

// DreamEvidence is a verified citation available to a dream prompt.
type DreamEvidence struct {
	SourceKind    SourceKind
	SourceUID     string
	SourceVersion string
	ChunkID       *int64
	Relation      string
	// Text is the sanitized excerpt, empty when the chunk is gone.
	Text string
}

// DreamScope bounds what a run may read. It is never wider than one space and
// one person.
type DreamScope struct {
	SpaceUID   string
	CreatorID  int32
	MemoryUIDs []string
	Limit      int
}

// SelectDreamCandidates chooses memories deterministically: least recently
// dreamed first, then most recently updated, then by id. The selection needs no
// provider and is reproducible for a fixed database state.
func (d *Database) SelectDreamCandidates(ctx context.Context, scope DreamScope) ([]*DreamCandidate, error) {
	if scope.CreatorID <= 0 {
		return nil, errors.New("a dream needs a creator")
	}
	spaceUID := scope.SpaceUID
	if spaceUID == "" {
		spaceUID = DefaultSpaceUID
	}
	limit := scope.Limit
	if limit <= 0 {
		limit = 40
	}
	if limit > 200 {
		limit = 200
	}
	clauses := []string{
		"sp.uid = ?", "m.creator_id = ?", "m.status = 'active'", "m.review_state = 'approved'",
	}
	args := []any{spaceUID, scope.CreatorID}
	if len(scope.MemoryUIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(scope.MemoryUIDs)), ",")
		clauses = append(clauses, "m.uid IN ("+placeholders+")")
		for _, uid := range scope.MemoryUIDs {
			args = append(args, uid)
		}
	}
	args = append(args, limit)
	rows, err := d.db.QueryContext(ctx, memorySelect+`
WHERE `+strings.Join(clauses, " AND ")+`
ORDER BY m.last_dream_ts ASC, m.updated_ts DESC, m.id DESC
LIMIT ?`, args...)
	if err != nil {
		return nil, errors.Wrap(err, "select dream candidates")
	}
	defer rows.Close()
	candidates := make([]*DreamCandidate, 0, limit)
	for rows.Next() {
		memory, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, &DreamCandidate{Memory: memory})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return candidates, nil
	}
	evidence, err := d.dreamEvidenceFor(ctx, candidates)
	if err != nil {
		return nil, err
	}
	for _, candidate := range candidates {
		candidate.Evidence = evidence[candidate.Memory.ID]
	}
	return candidates, nil
}

// dreamEvidenceFor loads the usable evidence of each candidate's current
// version. A memory may cite several sources; the prompt sees a bounded number
// of excerpts so one long note cannot crowd out the rest of the batch.
func (d *Database) dreamEvidenceFor(ctx context.Context, candidates []*DreamCandidate) (map[int64][]*DreamEvidence, error) {
	ids := make([]any, 0, len(candidates))
	placeholders := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		ids = append(ids, candidate.Memory.ID)
		placeholders = append(placeholders, "?")
	}
	rows, err := d.db.QueryContext(ctx, `
SELECT p.memory_id, s.kind, s.source_uid, sv.version, p.chunk_id, p.relation, COALESCE(c.text, '')
FROM memory_provenance p
JOIN memory m ON m.id = p.memory_id AND m.version = p.memory_version
JOIN source s ON s.id = p.source_id
JOIN source_version sv ON sv.id = p.source_version_id
LEFT JOIN chunk c ON c.id = p.chunk_id
WHERE p.memory_id IN (`+strings.Join(placeholders, ",")+`)
  AND s.status = 'active' AND s.include_in_memory = 1
ORDER BY p.memory_id, p.id`, ids...)
	if err != nil {
		return nil, errors.Wrap(err, "load dream evidence")
	}
	defer rows.Close()
	evidence := map[int64][]*DreamEvidence{}
	for rows.Next() {
		var memoryID int64
		var kind, sourceUID, version, relation, text string
		var chunkID sql.NullInt64
		if err := rows.Scan(&memoryID, &kind, &sourceUID, &version, &chunkID, &relation, &text); err != nil {
			return nil, errors.Wrap(err, "scan dream evidence")
		}
		if len(evidence[memoryID]) >= 4 {
			continue
		}
		entry := &DreamEvidence{
			SourceKind:    SourceKind(kind),
			SourceUID:     sourceUID,
			SourceVersion: version,
			Relation:      relation,
			Text:          text,
		}
		if chunkID.Valid {
			id := chunkID.Int64
			entry.ChunkID = &id
		}
		evidence[memoryID] = append(evidence[memoryID], entry)
	}
	return evidence, rows.Err()
}

func (d *Database) listProposalEvidence(ctx context.Context, proposalID int64) ([]*DreamProposalEvidence, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT s.kind, s.source_uid, sv.version, e.chunk_id, e.relation,
  (s.status = 'active' AND s.include_in_memory = 1)
FROM dream_proposal_evidence e
JOIN source s ON s.id = e.source_id
JOIN source_version sv ON sv.id = e.source_version_id
WHERE e.proposal_id = ? ORDER BY e.id`, proposalID)
	if err != nil {
		return nil, errors.Wrapf(err, "list evidence of proposal %d", proposalID)
	}
	defer rows.Close()
	evidence := make([]*DreamProposalEvidence, 0, 4)
	for rows.Next() {
		var kind, sourceUID, version, relation string
		var chunkID sql.NullInt64
		var usable int
		if err := rows.Scan(&kind, &sourceUID, &version, &chunkID, &relation, &usable); err != nil {
			return nil, errors.Wrap(err, "scan proposal evidence")
		}
		entry := &DreamProposalEvidence{
			SourceKind:    SourceKind(kind),
			SourceUID:     sourceUID,
			SourceVersion: version,
			Relation:      relation,
			Usable:        usable == 1,
		}
		if chunkID.Valid {
			id := chunkID.Int64
			entry.ChunkID = &id
		}
		evidence = append(evidence, entry)
	}
	return evidence, rows.Err()
}

func scanDream(row rowScanner) (*Dream, error) {
	dream := &Dream{}
	var spaceUID, initiatedBy, state, scope string
	var jobID sql.NullInt64
	if err := row.Scan(&dream.ID, &dream.UID, &spaceUID, &dream.CreatorID, &initiatedBy,
		&state, &dream.Model, &scope, &dream.MemoryCount, &dream.BatchCount,
		&dream.ProposalCount, &dream.InputUnits, &dream.OutputUnits, &dream.ErrorCode,
		&dream.ErrorMessage, &jobID, &dream.CreatedTs, &dream.StartedTs, &dream.FinishedTs); err != nil {
		return nil, err
	}
	dream.SpaceUID = spaceUID
	dream.InitiatedBy = DreamInitiation(initiatedBy)
	dream.State = DreamState(state)
	if jobID.Valid {
		id := jobID.Int64
		dream.JobID = &id
	}
	var decoded dreamScope
	if scope != "" {
		_ = json.Unmarshal([]byte(scope), &decoded)
	}
	dream.ScopeMemoryUIDs = decoded.MemoryUIDs
	return dream, nil
}

func scanProposal(row rowScanner) (*DreamProposal, error) {
	proposal := &DreamProposal{}
	var kind, memoryKind, state, payload string
	var targetID sql.NullInt64
	var targetVersion int64
	if err := row.Scan(&proposal.ID, &proposal.UID, &proposal.DreamID, &proposal.DreamUID, &proposal.SpaceUID,
		&proposal.CreatorID, &kind, &targetID, &targetVersion, &proposal.TargetMemoryUID, &proposal.Title,
		&proposal.Content, &memoryKind, &proposal.Confidence, &proposal.Rationale,
		&payload, &state, &proposal.ResultUID, &proposal.ReviewActorKind,
		&proposal.ReviewActorID, &proposal.ReviewNote, &proposal.ReviewedTs,
		&proposal.ErrorCode, &proposal.ErrorMessage, &proposal.CreatedTs, &proposal.UpdatedTs); err != nil {
		return nil, err
	}
	proposal.Kind = DreamProposalKind(kind)
	proposal.MemoryKind = MemoryKind(memoryKind)
	proposal.State = DreamProposalState(state)
	proposal.TargetMemoryVersion = targetVersion
	proposal.TargetMemoryID = targetID.Int64
	switch proposal.Kind {
	case DreamProposalMerge:
		var decoded struct {
			MergeUIDs []string `json:"merge_uids"`
		}
		_ = json.Unmarshal([]byte(payload), &decoded)
		proposal.MergeUIDs = decoded.MergeUIDs
	case DreamProposalConflict:
		var decoded struct {
			ConflictUID string `json:"conflict_uid"`
		}
		_ = json.Unmarshal([]byte(payload), &decoded)
		proposal.ConflictUID = decoded.ConflictUID
	case DreamProposalMentalModel:
		var decoded struct {
			ModelKind string `json:"model_kind"`
		}
		_ = json.Unmarshal([]byte(payload), &decoded)
		proposal.ModelKind = decoded.ModelKind
	}
	return proposal, nil
}

func getDreamTx(ctx context.Context, tx *sql.Tx, uid string) (*Dream, error) {
	row := tx.QueryRowContext(ctx, dreamSelect+` WHERE d.uid = ?`, uid)
	dream, err := scanDream(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get dream %s", uid)
	}
	return dream, nil
}

// GetDreamConfig returns the schedule and budget settings.
func (d *Database) GetDreamConfig(ctx context.Context) (*DreamConfig, error) {
	config := &DreamConfig{}
	var enabled int
	var spaces string
	if err := d.db.QueryRowContext(ctx, `
SELECT enabled, hour, max_memories, max_batches, min_interval_hours, spaces, last_run_ts, updated_ts
FROM dream_config WHERE id = 1`).Scan(&enabled, &config.Hour, &config.MaxMemories,
		&config.MaxBatches, &config.MinIntervalHours, &spaces, &config.LastRunTs,
		&config.UpdatedTs); err != nil {
		return nil, errors.Wrap(err, "read dream config")
	}
	config.Enabled = enabled != 0
	if spaces != "" {
		_ = json.Unmarshal([]byte(spaces), &config.SpaceUIDs)
	}
	return config, nil
}

// UpdateDreamConfig saves the schedule and budget settings.
func (d *Database) UpdateDreamConfig(ctx context.Context, config DreamConfig, entry AuditEntry) (*DreamConfig, error) {
	if config.Hour < 0 || config.Hour > 23 {
		return nil, errors.New("dream hour must be between 0 and 23")
	}
	if config.MaxMemories < 1 || config.MaxMemories > 200 {
		return nil, errors.New("max_memories must be between 1 and 200")
	}
	if config.MaxBatches < 1 || config.MaxBatches > 20 {
		return nil, errors.New("max_batches must be between 1 and 20")
	}
	if config.MinIntervalHours < 1 || config.MinIntervalHours > 720 {
		return nil, errors.New("min_interval_hours must be between 1 and 720")
	}
	spaces, err := json.Marshal(config.SpaceUIDs)
	if err != nil {
		return nil, errors.Wrap(err, "encode dream spaces")
	}
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin dream config update")
	}
	defer func() { _ = tx.Rollback() }()
	before, err := d.GetDreamConfig(ctx)
	if err != nil {
		return nil, err
	}
	enabled := 0
	if config.Enabled {
		enabled = 1
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE dream_config SET enabled = ?, hour = ?, max_memories = ?, max_batches = ?,
  min_interval_hours = ?, spaces = ?, updated_ts = ? WHERE id = 1`,
		enabled, config.Hour, config.MaxMemories, config.MaxBatches, config.MinIntervalHours,
		string(spaces), now); err != nil {
		return nil, errors.Wrap(err, "update dream config")
	}
	audit := entry
	audit.Action = "dream.config_updated"
	audit.TargetKind = "dream_config"
	audit.TargetID = "1"
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["enabled"] = config.Enabled
	audit.Detail["hour"] = config.Hour
	audit.Detail["max_memories"] = config.MaxMemories
	audit.Detail["max_batches"] = config.MaxBatches
	audit.Detail["previous_enabled"] = before.Enabled
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit dream config update")
	}
	return d.GetDreamConfig(ctx)
}

// MaybeScheduleDreams queues tonight's dreams when the schedule says so. It is
// safe to call often: the minimum interval and the last run keep it idempotent.
// One dream is queued per space and creator, so no two people's memories are
// ever consolidated together.
func (d *Database) MaybeScheduleDreams(ctx context.Context, now int64) (int, error) {
	config, err := d.GetDreamConfig(ctx)
	if err != nil {
		return 0, err
	}
	if !config.Enabled {
		return 0, nil
	}
	// Scheduling while the dream provider is off would only fill the queue with
	// jobs nothing can run.
	var providerEnabled int
	if err := d.db.QueryRowContext(ctx,
		`SELECT enabled FROM provider_config WHERE kind = ?`, ProviderKindDream).Scan(&providerEnabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, errors.Wrap(err, "read dream provider state")
	}
	if providerEnabled == 0 {
		return 0, nil
	}
	if config.LastRunTs > 0 && now-config.LastRunTs < int64(config.MinIntervalHours)*3600 {
		return 0, nil
	}
	if d.localHour(now) < config.Hour {
		return 0, nil
	}
	rows, err := d.db.QueryContext(ctx, `
SELECT sp.uid, m.creator_id
FROM memory m JOIN memory_space sp ON sp.id = m.space_id
WHERE m.status = 'active' AND m.review_state = 'approved' AND m.creator_id > 0
GROUP BY sp.uid, m.creator_id
ORDER BY sp.uid, m.creator_id`)
	if err != nil {
		return 0, errors.Wrap(err, "enumerate dream scopes")
	}
	defer rows.Close()
	type scopeKey struct {
		space   string
		creator int32
	}
	scopes := make([]scopeKey, 0, 8)
	for rows.Next() {
		var key scopeKey
		if err := rows.Scan(&key.space, &key.creator); err != nil {
			return 0, errors.Wrap(err, "scan dream scope")
		}
		if len(config.SpaceUIDs) > 0 && !slices.Contains(config.SpaceUIDs, key.space) {
			continue
		}
		scopes = append(scopes, key)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	queued := 0
	for _, scope := range scopes {
		_, err := d.CreateDream(ctx, RunDreamInput{
			SpaceUID:    scope.space,
			CreatorID:   scope.creator,
			InitiatedBy: DreamInitiatedScheduled,
			Actor: AuditEntry{
				ActorKind: ActorSystem,
				Interface: InterfaceSystem,
			},
		})
		if err != nil {
			return queued, err
		}
		queued++
	}
	if _, err := d.db.ExecContext(ctx, `UPDATE dream_config SET last_run_ts = ? WHERE id = 1`, now); err != nil {
		return queued, errors.Wrap(err, "record dream schedule run")
	}
	return queued, nil
}

// localHour is the server's local hour, which is what a person means by
// "run at night".
func (d *Database) localHour(now int64) int {
	return time.Unix(now, 0).In(d.now().Location()).Hour()
}

// CreateDreamProposalInput is one operation a dream suggests. The caller is the
// dream worker; a proposal is never applied here.
type CreateDreamProposalInput struct {
	DreamUID            string
	Kind                DreamProposalKind
	TargetMemoryUID     string
	TargetMemoryVersion int64
	Title               string
	Content             string
	MemoryKind          MemoryKind
	Confidence          float64
	Rationale           string
	MergeUIDs           []string
	ConflictUID         string
	ModelKind           string
	Evidence            []EvidenceRef
}

// CreateDreamProposal stores a verified proposal and its evidence. Evidence is
// resolved to the exact source version; a reference to a source in another
// space or to a missing version is rejected.
func (d *Database) CreateDreamProposal(ctx context.Context, input CreateDreamProposalInput) (*DreamProposal, error) {
	if !input.Kind.Valid() {
		return nil, errors.Errorf("unknown dream proposal kind %q", input.Kind)
	}
	title := strings.TrimSpace(input.Title)
	content := strings.TrimSpace(input.Content)
	if input.Kind != DreamProposalObsolete && input.Kind != DreamProposalConflict {
		if title == "" || content == "" {
			return nil, errors.New("a dream proposal needs a title and content")
		}
	}
	if len(title) > 300 || len(content) > 8000 {
		return nil, errors.New("dream proposal title or content is too long")
	}
	if title != "" || content != "" {
		clean := sanitize.New().Sanitize(title + "\n" + content)
		title, content = splitSanitizedTitle(clean.Text)
	}
	kind := input.MemoryKind
	if !kind.Valid() {
		kind = MemoryKindNote
	}
	if kind == MemoryKindNote && input.MemoryKind == "" {
		kind = MemoryKindFact
	}
	switch input.Kind {
	case DreamProposalUpdate, DreamProposalObsolete, DreamProposalMerge, DreamProposalConflict:
		if strings.TrimSpace(input.TargetMemoryUID) == "" {
			return nil, errors.New("this proposal kind needs a target memory")
		}
	}
	switch input.Kind {
	case DreamProposalMerge:
		if len(input.MergeUIDs) == 0 {
			return nil, errors.New("a merge needs at least one memory to absorb")
		}
	case DreamProposalConflict:
		if strings.TrimSpace(input.ConflictUID) == "" {
			return nil, errors.New("a conflict needs the memory it contradicts")
		}
	}
	payload := "{}"
	switch input.Kind {
	case DreamProposalMerge:
		encoded, err := json.Marshal(map[string]any{"merge_uids": input.MergeUIDs})
		if err != nil {
			return nil, errors.Wrap(err, "encode merge payload")
		}
		payload = string(encoded)
	case DreamProposalConflict:
		encoded, err := json.Marshal(map[string]any{"conflict_uid": input.ConflictUID})
		if err != nil {
			return nil, errors.Wrap(err, "encode conflict payload")
		}
		payload = string(encoded)
	case DreamProposalMentalModel:
		modelKind := input.ModelKind
		switch modelKind {
		case "pattern", "hypothesis", "reflection", "summary":
		default:
			modelKind = "reflection"
		}
		encoded, err := json.Marshal(map[string]any{"model_kind": modelKind})
		if err != nil {
			return nil, errors.Wrap(err, "encode mental model payload")
		}
		payload = string(encoded)
	}

	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin dream proposal")
	}
	defer func() { _ = tx.Rollback() }()
	dream, err := getDreamTx(ctx, tx, input.DreamUID)
	if err != nil {
		return nil, err
	}
	if dream == nil {
		return nil, errors.Errorf("dream %s does not exist", input.DreamUID)
	}
	spaceID, err := spaceIDForDreamTx(ctx, tx, dream.ID)
	if err != nil {
		return nil, err
	}
	var targetID any
	targetVersion := int64(0)
	if input.TargetMemoryUID != "" {
		target, err := getMemoryTx(ctx, tx, input.TargetMemoryUID)
		if err != nil {
			return nil, err
		}
		if target == nil {
			return nil, errors.Errorf("target memory %s does not exist", input.TargetMemoryUID)
		}
		if target.SpaceUID != dream.SpaceUID || target.CreatorID != dream.CreatorID {
			return nil, errors.New("a proposal cannot reach a memory outside its dream scope")
		}
		targetID = target.ID
		targetVersion = target.Version
		if input.TargetMemoryVersion > 0 && input.TargetMemoryVersion != target.Version {
			return nil, errors.Errorf("target memory %s changed while the dream ran", input.TargetMemoryUID)
		}
	}
	uid := uuid.NewString()
	result, err := tx.ExecContext(ctx, `
INSERT INTO dream_proposal (uid, dream_id, space_id, creator_id, kind, target_memory_id,
  target_memory_version, title, content, memory_kind, confidence, rationale, payload,
  state, created_ts, updated_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'proposed', ?, ?)`,
		uid, dream.ID, spaceID, dream.CreatorID, input.Kind, targetID, targetVersion,
		title, content, kind, clampConfidence(input.Confidence), sanitizeText(input.Rationale),
		payload, now, now)
	if err != nil {
		return nil, errors.Wrap(err, "insert dream proposal")
	}
	proposalID, err := result.LastInsertId()
	if err != nil {
		return nil, errors.Wrap(err, "read dream proposal id")
	}
	for _, ref := range input.Evidence {
		relation := ref.Relation
		if relation == "" {
			relation = "supports"
		}
		if relation != "supports" && relation != "contradicts" {
			return nil, errors.Errorf("unknown evidence relation %q", relation)
		}
		var sourceID, sourceSpaceID int64
		if err := tx.QueryRowContext(ctx, `
SELECT id, space_id FROM source WHERE kind = ? AND source_uid = ?`,
			ref.SourceKind, ref.SourceUID).Scan(&sourceID, &sourceSpaceID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, errors.Errorf("evidence %s/%s does not exist", ref.SourceKind, ref.SourceUID)
			}
			return nil, errors.Wrap(err, "resolve proposal evidence")
		}
		if sourceSpaceID != spaceID {
			return nil, errors.New("evidence belongs to another memory space")
		}
		var sourceVersionID int64
		sourceVersion := ref.SourceVersion
		if sourceVersion == "" {
			if err := tx.QueryRowContext(ctx, `
SELECT id, version FROM source_version WHERE source_id = ? ORDER BY id DESC LIMIT 1`,
				sourceID).Scan(&sourceVersionID, &sourceVersion); err != nil {
				return nil, errors.Wrap(err, "resolve proposal evidence version")
			}
		} else if err := tx.QueryRowContext(ctx, `
SELECT id FROM source_version WHERE source_id = ? AND version = ?`,
			sourceID, sourceVersion).Scan(&sourceVersionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, errors.Errorf("evidence %s/%s has no version %s", ref.SourceKind, ref.SourceUID, sourceVersion)
			}
			return nil, errors.Wrap(err, "resolve proposal evidence version")
		}
		var chunkID any
		if ref.ChunkID != nil {
			var chunkSourceID, chunkVersionID int64
			if err := tx.QueryRowContext(ctx, `SELECT source_id, source_version_id FROM chunk WHERE id = ?`,
				*ref.ChunkID).Scan(&chunkSourceID, &chunkVersionID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil, errors.Errorf("evidence chunk %d does not exist", *ref.ChunkID)
				}
				return nil, errors.Wrap(err, "resolve proposal evidence chunk")
			}
			if chunkSourceID != sourceID || chunkVersionID != sourceVersionID {
				return nil, errors.New("evidence chunk does not belong to the cited source version")
			}
			chunkID = *ref.ChunkID
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO dream_proposal_evidence (proposal_id, source_id, source_version_id, chunk_id, relation)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (proposal_id, source_version_id, relation) DO NOTHING`,
			proposalID, sourceID, sourceVersionID, chunkID, relation); err != nil {
			return nil, errors.Wrap(err, "insert proposal evidence")
		}
	}
	audit := AuditEntry{ActorKind: ActorModel, Interface: InterfaceSystem}
	audit.Action = "dream_proposal.created"
	audit.TargetKind = "dream_proposal"
	audit.TargetID = uid
	audit.Detail = map[string]any{
		"kind":     string(input.Kind),
		"dream":    input.DreamUID,
		"evidence": len(input.Evidence),
	}
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit dream proposal")
	}
	return d.GetDreamProposal(ctx, uid)
}

func spaceIDForDreamTx(ctx context.Context, tx *sql.Tx, dreamID int64) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT space_id FROM dream WHERE id = ?`, dreamID).Scan(&id); err != nil {
		return 0, errors.Wrap(err, "read dream space")
	}
	return id, nil
}

// RequeueDream returns a dream to the queue for another attempt after a
// transient provider failure. It is not a terminal state, and proposals already
// stored are kept until the restart clears the unreviewed ones.
func (d *Database) RequeueDream(ctx context.Context, uid, errCode, errMsg string) error {
	if _, err := d.db.ExecContext(ctx, `
UPDATE dream SET state = 'QUEUED', error_code = ?, error_message = ?
WHERE uid = ? AND state IN ('QUEUED', 'RUNNING')`, errCode, errMsg, uid); err != nil {
		return errors.Wrapf(err, "requeue dream %s", uid)
	}
	return nil
}
