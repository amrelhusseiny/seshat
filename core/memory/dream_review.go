package memory

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/sanitize"
)

// CognitionStatus is the lifecycle of an observation or a mental model.
type CognitionStatus string

const (
	CognitionProposed CognitionStatus = "proposed"
	CognitionActive   CognitionStatus = "active"
	CognitionStale    CognitionStatus = "stale"
	CognitionRetired  CognitionStatus = "retired"
	CognitionRejected CognitionStatus = "rejected"
)

// CognitionLayer names the two cognition objects.
type CognitionLayer string

const (
	CognitionLayerObservation CognitionLayer = "observation"
	CognitionLayerMentalModel CognitionLayer = "mental_model"
)

// CognitionEvidence is one citation of an observation or mental model.
type CognitionEvidence struct {
	SourceKind    SourceKind
	SourceUID     string
	SourceVersion string
	ChunkID       *int64
	Relation      string
	Usable        bool
}

// Observation is a pattern noticed across evidence. It is weaker than a memory
// and is never presented as a fact.
type Observation struct {
	ID              int64
	UID             string
	SpaceUID        string
	CreatorID       int32
	Title           string
	Content         string
	Confidence      float64
	Status          CognitionStatus
	ReviewState     MemoryReviewState
	EvidenceState   MemoryEvidenceState
	Version         int64
	DreamUID        string
	CreatedTs       int64
	UpdatedTs       int64
	LastConfirmedTs int64
	Evidence        []*CognitionEvidence
}

// MentalModel is a hypothesis, reflection or summary built from evidence. It is
// explicitly a model, not an assertion about the world.
type MentalModel struct {
	ID              int64
	UID             string
	SpaceUID        string
	CreatorID       int32
	Title           string
	Content         string
	ModelKind       string
	Confidence      float64
	Status          CognitionStatus
	ReviewState     MemoryReviewState
	EvidenceState   MemoryEvidenceState
	Version         int64
	DreamUID        string
	CreatedTs       int64
	UpdatedTs       int64
	LastConfirmedTs int64
	Evidence        []*CognitionEvidence
}

// MemoryConflict is an acknowledged contradiction between two memories.
type MemoryConflict struct {
	ID          int64
	UID         string
	SpaceUID    string
	CreatorID   int32
	MemoryAUID  string
	MemoryBUID  string
	Description string
	State       string
	Resolution  string
	CreatedTs   int64
	UpdatedTs   int64
}

// FindCognition selects observations or mental models.
type FindCognition struct {
	SpaceUID  string
	CreatorID *int32
	Status    CognitionStatus
	Limit     int
	Offset    int
}

// FindConflicts selects conflicts.
type FindConflicts struct {
	SpaceUID  string
	CreatorID *int32
	State     string
	Limit     int
	Offset    int
}

// ReviewDreamProposal applies a human decision. Approving is the only way a
// dream changes anything: the proposal is re-verified against the current
// evidence and the current memory version first.
func (d *Database) ReviewDreamProposal(ctx context.Context, uid string, approve bool, entry AuditEntry, note string) (*DreamProposal, error) {
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin dream proposal review")
	}
	defer func() { _ = tx.Rollback() }()
	proposal, err := getProposalTx(ctx, tx, uid)
	if err != nil {
		return nil, err
	}
	if proposal == nil {
		return nil, errors.Errorf("dream proposal %s does not exist", uid)
	}
	switch proposal.State {
	case DreamProposalApplied, DreamProposalRejected:
		// Reviewing twice is not an error and never repeats the change.
		if err := tx.Rollback(); err != nil {
			return nil, errors.Wrap(err, "rollback repeated review")
		}
		return d.GetDreamProposal(ctx, uid)
	case DreamProposalFailed:
		return nil, errors.Errorf("dream proposal %s already failed: %s", uid, proposal.ErrorMessage)
	}
	if !approve {
		if err := markProposalReviewedTx(ctx, tx, now, proposal.ID, DreamProposalRejected, "", entry, note, "", ""); err != nil {
			return nil, err
		}
		if err := d.appendProposalAuditTx(ctx, tx, now, proposal, "dream_proposal.rejected", entry, note); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "commit proposal rejection")
		}
		return d.GetDreamProposal(ctx, uid)
	}

	refs, usable, err := proposalEvidenceRefsTx(ctx, tx, proposal.ID)
	if err != nil {
		return nil, err
	}
	if proposal.Kind == DreamProposalConflict && len(refs) == 0 {
		// A conflict still needs its sides, which are memories, not sources;
		// the description alone is enough to record it.
		usable = 1
	}
	if usable == 0 {
		if err := markProposalReviewedTx(ctx, tx, now, proposal.ID, DreamProposalStale, "", entry, note,
			"EVIDENCE_REMOVED", "the evidence this proposal cited is no longer usable"); err != nil {
			return nil, err
		}
		if err := d.appendProposalAuditTx(ctx, tx, now, proposal, "dream_proposal.stale", entry, "evidence removed"); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "commit stale proposal")
		}
		return nil, errors.New("the evidence this proposal cited is no longer usable")
	}

	var target *Memory
	if proposal.TargetMemoryID > 0 {
		target, err = getMemoryByIDTx(ctx, tx, proposal.TargetMemoryID)
		if err != nil {
			return nil, err
		}
		if target == nil {
			return nil, d.failProposal(ctx, tx, now, proposal, entry,
				"TARGET_MISSING", "the memory this proposal refers to no longer exists")
		}
		if target.Version != proposal.TargetMemoryVersion {
			return nil, d.failProposal(ctx, tx, now, proposal, entry,
				"TARGET_CHANGED", "the memory changed since the dream saw it")
		}
	}

	spaceID, err := spaceIDForProposalTx(ctx, tx, proposal)
	if err != nil {
		return nil, err
	}
	resultUID := ""
	switch proposal.Kind {
	case DreamProposalAdd:
		resultUID, err = d.applyAddProposalTx(ctx, tx, now, spaceID, proposal, refs, entry)
	case DreamProposalUpdate:
		resultUID, err = d.applyUpdateProposalTx(ctx, tx, now, target, proposal, refs, entry)
	case DreamProposalMerge:
		resultUID, err = d.applyMergeProposalTx(ctx, tx, now, spaceID, target, proposal, refs, entry)
	case DreamProposalObsolete:
		resultUID = target.UID
		err = d.markMemoryObsoleteTx(ctx, tx, now, target, "a dream proposed it obsolete", entry)
	case DreamProposalConflict:
		resultUID, err = d.applyConflictProposalTx(ctx, tx, now, spaceID, target, proposal, entry)
	case DreamProposalObservation:
		resultUID, err = d.applyObservationProposalTx(ctx, tx, now, spaceID, proposal, refs, entry)
	case DreamProposalMentalModel:
		resultUID, err = d.applyMentalModelProposalTx(ctx, tx, now, spaceID, proposal, refs, entry)
	default:
		err = errors.Errorf("unsupported dream proposal kind %q", proposal.Kind)
	}
	if err != nil {
		return nil, err
	}
	if err := markProposalReviewedTx(ctx, tx, now, proposal.ID, DreamProposalApplied, resultUID, entry, note, "", ""); err != nil {
		return nil, err
	}
	if err := d.appendProposalAuditTx(ctx, tx, now, proposal, "dream_proposal.applied", entry, note); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit proposal application")
	}
	return d.GetDreamProposal(ctx, uid)
}

// failProposal records why a proposal could not be applied and keeps it visible.
func (d *Database) failProposal(ctx context.Context, tx *sql.Tx, now int64, proposal *DreamProposal,
	entry AuditEntry, code, message string) error {
	if err := markProposalReviewedTx(ctx, tx, now, proposal.ID, DreamProposalFailed, "", entry, "", code, message); err != nil {
		return err
	}
	if err := d.appendProposalAuditTx(ctx, tx, now, proposal, "dream_proposal.failed", entry, message); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "commit failed proposal")
	}
	return errors.New(message)
}

func (d *Database) applyAddProposalTx(ctx context.Context, tx *sql.Tx, now, spaceID int64,
	proposal *DreamProposal, refs []EvidenceRef, entry AuditEntry) (string, error) {
	spaceUID, err := spaceUIDForIDTx(ctx, tx, spaceID)
	if err != nil {
		return "", err
	}
	uid, err := d.createMemoryTx(ctx, tx, now, CreateMemoryInput{
		SpaceUID:   spaceUID,
		CreatorID:  proposal.CreatorID,
		Kind:       proposal.MemoryKind,
		Title:      proposal.Title,
		Content:    proposal.Content,
		Confidence: proposal.Confidence,
		Origin:     MemoryOriginDream,
		Actor:      entry,
		Evidence:   refs,
	})
	if err != nil {
		return "", err
	}
	// The person approved the proposal; the memory does not need a second
	// review. The transition is audited, not versioned.
	if err := approveMemoryTx(ctx, tx, now, uid, entry, "approved from a dream proposal"); err != nil {
		return "", err
	}
	return uid, nil
}

func (d *Database) applyUpdateProposalTx(ctx context.Context, tx *sql.Tx, now int64, target *Memory,
	proposal *DreamProposal, refs []EvidenceRef, entry AuditEntry) (string, error) {
	merged, err := unionEvidenceTx(ctx, tx, []*Memory{target}, refs)
	if err != nil {
		return "", err
	}
	title, content := proposal.Title, proposal.Content
	kind := proposal.MemoryKind
	confidence := proposal.Confidence
	if _, err := d.updateMemoryTx(ctx, tx, now, target.UID, UpdateMemoryInput{
		Title:           &title,
		Content:         &content,
		Kind:            &kind,
		Confidence:      &confidence,
		ChangeKind:      "update",
		Note:            proposal.Rationale,
		Actor:           entry,
		Evidence:        merged,
		ReplaceEvidence: true,
	}); err != nil {
		return "", err
	}
	return target.UID, nil
}

func (d *Database) applyMergeProposalTx(ctx context.Context, tx *sql.Tx, now, spaceID int64, target *Memory,
	proposal *DreamProposal, refs []EvidenceRef, entry AuditEntry) (string, error) {
	absorbed := make([]*Memory, 0, len(proposal.MergeUIDs))
	for _, mergeUID := range proposal.MergeUIDs {
		if mergeUID == target.UID {
			continue
		}
		mergedMemory, err := getMemoryTx(ctx, tx, mergeUID)
		if err != nil {
			return "", err
		}
		if mergedMemory == nil {
			return "", d.failProposal(ctx, tx, now, proposal, entry,
				"TARGET_MISSING", "a memory this merge refers to no longer exists")
		}
		if mergedMemory.CreatorID != proposal.CreatorID {
			return "", d.failProposal(ctx, tx, now, proposal, entry,
				"TARGET_NOT_AUTHORIZED", "a memory this merge refers to belongs to another person")
		}
		absorbed = append(absorbed, mergedMemory)
	}
	merged, err := unionEvidenceTx(ctx, tx, append([]*Memory{target}, absorbed...), refs)
	if err != nil {
		return "", err
	}
	title, content := proposal.Title, proposal.Content
	kind := proposal.MemoryKind
	confidence := proposal.Confidence
	if _, err := d.updateMemoryTx(ctx, tx, now, target.UID, UpdateMemoryInput{
		Title:           &title,
		Content:         &content,
		Kind:            &kind,
		Confidence:      &confidence,
		ChangeKind:      "merge",
		Note:            proposal.Rationale,
		Actor:           entry,
		Evidence:        merged,
		ReplaceEvidence: true,
	}); err != nil {
		return "", err
	}
	for _, absorbedMemory := range absorbed {
		if err := d.markMemoryObsoleteTx(ctx, tx, now, absorbedMemory,
			"merged into "+target.UID, entry); err != nil {
			return "", err
		}
	}
	return target.UID, nil
}

func (d *Database) applyConflictProposalTx(ctx context.Context, tx *sql.Tx, now, spaceID int64,
	target *Memory, proposal *DreamProposal, entry AuditEntry) (string, error) {
	if proposal.ConflictUID == "" {
		return "", d.failProposal(ctx, tx, now, proposal, entry,
			"INVALID_REQUEST", "a conflict needs the memory it contradicts")
	}
	other, err := getMemoryTx(ctx, tx, proposal.ConflictUID)
	if err != nil {
		return "", err
	}
	if other == nil {
		return "", d.failProposal(ctx, tx, now, proposal, entry,
			"TARGET_MISSING", "the conflicting memory no longer exists")
	}
	if other.CreatorID != proposal.CreatorID {
		return "", d.failProposal(ctx, tx, now, proposal, entry,
			"TARGET_NOT_AUTHORIZED", "the conflicting memory belongs to another person")
	}
	if target.ID == other.ID {
		return "", d.failProposal(ctx, tx, now, proposal, entry,
			"INVALID_REQUEST", "a memory cannot conflict with itself")
	}
	var existingUID string
	err = tx.QueryRowContext(ctx, `
SELECT uid FROM memory_conflict WHERE memory_a_id = ? AND memory_b_id = ? AND state = 'open'`,
		minInt64(target.ID, other.ID), maxInt64(target.ID, other.ID)).Scan(&existingUID)
	if err == nil {
		return existingUID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", errors.Wrap(err, "check for an existing conflict")
	}
	description := strings.TrimSpace(proposal.Rationale)
	if description == "" {
		description = strings.TrimSpace(proposal.Content)
	}
	clean := sanitizeText(description)
	uid := uuid.NewString()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO memory_conflict (uid, space_id, creator_id, memory_a_id, memory_b_id, description,
  state, proposal_id, created_ts, updated_ts)
VALUES (?, ?, ?, ?, ?, ?, 'open', ?, ?, ?)`,
		uid, spaceID, proposal.CreatorID, minInt64(target.ID, other.ID), maxInt64(target.ID, other.ID),
		clean, proposal.ID, now, now); err != nil {
		return "", errors.Wrap(err, "insert memory conflict")
	}
	audit := entry
	audit.Action = "memory.conflict_recorded"
	audit.TargetKind = "memory_conflict"
	audit.TargetID = uid
	audit.Detail = map[string]any{"memory_a": minInt64(target.ID, other.ID), "memory_b": maxInt64(target.ID, other.ID)}
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return "", err
	}
	return uid, nil
}

func (d *Database) applyObservationProposalTx(ctx context.Context, tx *sql.Tx, now, spaceID int64,
	proposal *DreamProposal, refs []EvidenceRef, entry AuditEntry) (string, error) {
	uid, err := insertCognitionTx(ctx, tx, now, cognitionInsert{
		Layer:      CognitionLayerObservation,
		SpaceID:    spaceID,
		CreatorID:  proposal.CreatorID,
		Title:      proposal.Title,
		Content:    proposal.Content,
		Confidence: proposal.Confidence,
		Status:     string(CognitionActive),
		Review:     string(MemoryReviewApproved),
		DreamID:    proposal.DreamID,
		Evidence:   refs,
		Actor:      entry,
		Note:       proposal.Rationale,
	})
	if err != nil {
		return "", err
	}
	return uid, nil
}

func (d *Database) applyMentalModelProposalTx(ctx context.Context, tx *sql.Tx, now, spaceID int64,
	proposal *DreamProposal, refs []EvidenceRef, entry AuditEntry) (string, error) {
	modelKind := proposal.ModelKind
	switch modelKind {
	case "pattern", "hypothesis", "reflection", "summary":
	default:
		modelKind = "reflection"
	}
	return insertCognitionTx(ctx, tx, now, cognitionInsert{
		Layer:      CognitionLayerMentalModel,
		SpaceID:    spaceID,
		CreatorID:  proposal.CreatorID,
		Title:      proposal.Title,
		Content:    proposal.Content,
		ModelKind:  modelKind,
		Confidence: proposal.Confidence,
		Status:     string(CognitionActive),
		Review:     string(MemoryReviewApproved),
		DreamID:    proposal.DreamID,
		Evidence:   refs,
		Actor:      entry,
		Note:       proposal.Rationale,
	})
}

// markMemoryObsoleteTx retires a memory. The row and its history stay; the
// status transition is an audit event, not a version.
func (d *Database) markMemoryObsoleteTx(ctx context.Context, tx *sql.Tx, now int64, target *Memory, reason string, entry AuditEntry) error {
	if target.Status == MemoryStatusObsolete || target.Status == MemoryStatusRemoved {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE memory SET status = 'obsolete', updated_ts = ? WHERE id = ?`,
		now, target.ID); err != nil {
		return errors.Wrapf(err, "obsolete memory %s", target.UID)
	}
	audit := entry
	audit.Action = "memory.obsoleted"
	audit.TargetKind = "memory"
	audit.TargetID = target.UID
	audit.BeforeHash = string(target.Status)
	audit.AfterHash = string(MemoryStatusObsolete)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["reason"] = reason
	audit.Detail["version"] = target.Version
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return err
	}
	return nil
}

func approveMemoryTx(ctx context.Context, tx *sql.Tx, now int64, uid string, entry AuditEntry, note string) error {
	row := tx.QueryRowContext(ctx, `SELECT id, status FROM memory WHERE uid = ?`, uid)
	var memoryID int64
	var status string
	if err := row.Scan(&memoryID, &status); err != nil {
		return errors.Wrapf(err, "read memory %s for approval", uid)
	}
	if status != string(MemoryStatusProposed) {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE memory SET status = 'active', review_state = 'approved', updated_ts = ?, last_confirmed_ts = ?
WHERE id = ?`, now, now, memoryID); err != nil {
		return errors.Wrapf(err, "approve memory %s", uid)
	}
	audit := entry
	audit.Action = "memory.approved"
	audit.TargetKind = "memory"
	audit.TargetID = uid
	audit.BeforeHash = status
	audit.AfterHash = string(MemoryStatusActive)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["note"] = note
	if _, err := (&Database{}).appendAuditRow(ctx, tx, now, audit); err != nil {
		return err
	}
	return nil
}

// unionEvidenceTx combines a memory's current evidence with extra references and
// removes exact duplicates. A merge or an update must never lose the citations
// the old version already had.
func unionEvidenceTx(ctx context.Context, tx *sql.Tx, memories []*Memory, extra []EvidenceRef) ([]EvidenceRef, error) {
	seen := map[string]bool{}
	refs := make([]EvidenceRef, 0, len(extra)+4)
	add := func(ref EvidenceRef) {
		relation := ref.Relation
		if relation == "" {
			relation = "supports"
		}
		key := string(ref.SourceKind) + "/" + ref.SourceUID + "/" + ref.SourceVersion + "/" + relation
		if seen[key] {
			return
		}
		seen[key] = true
		ref.Relation = relation
		refs = append(refs, ref)
	}
	for _, entry := range extra {
		add(entry)
	}
	for _, target := range memories {
		if target == nil {
			continue
		}
		rows, err := tx.QueryContext(ctx, `
SELECT s.kind, s.source_uid, sv.version, p.chunk_id, p.relation
FROM memory_provenance p
JOIN source s ON s.id = p.source_id
JOIN source_version sv ON sv.id = p.source_version_id
WHERE p.memory_id = ? AND p.memory_version = ?`, target.ID, target.Version)
		if err != nil {
			return nil, errors.Wrapf(err, "read evidence of memory %s", target.UID)
		}
		for rows.Next() {
			var kind, sourceUID, version, relation string
			var chunkID sql.NullInt64
			if err := rows.Scan(&kind, &sourceUID, &version, &chunkID, &relation); err != nil {
				_ = rows.Close()
				return nil, errors.Wrap(err, "scan union evidence")
			}
			ref := EvidenceRef{SourceKind: SourceKind(kind), SourceUID: sourceUID, SourceVersion: version, Relation: relation}
			if chunkID.Valid {
				id := chunkID.Int64
				ref.ChunkID = &id
			}
			add(ref)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, errors.Wrap(err, "read union evidence")
		}
		_ = rows.Close()
	}
	return refs, nil
}

func proposalEvidenceRefsTx(ctx context.Context, tx *sql.Tx, proposalID int64) ([]EvidenceRef, int, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT s.kind, s.source_uid, sv.version, e.chunk_id, e.relation,
  (s.status = 'active' AND s.include_in_memory = 1)
FROM dream_proposal_evidence e
JOIN source s ON s.id = e.source_id
JOIN source_version sv ON sv.id = e.source_version_id
WHERE e.proposal_id = ? ORDER BY e.id`, proposalID)
	if err != nil {
		return nil, 0, errors.Wrapf(err, "read evidence of proposal %d", proposalID)
	}
	defer rows.Close()
	refs := make([]EvidenceRef, 0, 4)
	usable := 0
	for rows.Next() {
		var kind, sourceUID, version, relation string
		var chunkID sql.NullInt64
		var sourceUsable int
		if err := rows.Scan(&kind, &sourceUID, &version, &chunkID, &relation, &sourceUsable); err != nil {
			return nil, 0, errors.Wrap(err, "scan proposal evidence")
		}
		ref := EvidenceRef{SourceKind: SourceKind(kind), SourceUID: sourceUID, SourceVersion: version, Relation: relation}
		if chunkID.Valid {
			id := chunkID.Int64
			ref.ChunkID = &id
		}
		if sourceUsable == 1 {
			usable++
			refs = append(refs, ref)
		}
	}
	return refs, usable, rows.Err()
}

func getProposalTx(ctx context.Context, tx *sql.Tx, uid string) (*DreamProposal, error) {
	row := tx.QueryRowContext(ctx, proposalSelect+` WHERE p.uid = ?`, uid)
	proposal, err := scanProposal(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get dream proposal %s", uid)
	}
	return proposal, nil
}

func getMemoryByIDTx(ctx context.Context, tx *sql.Tx, id int64) (*Memory, error) {
	row := tx.QueryRowContext(ctx, memorySelect+` WHERE m.id = ?`, id)
	memory, err := scanMemory(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get memory %d", id)
	}
	return memory, nil
}

func spaceIDForProposalTx(ctx context.Context, tx *sql.Tx, proposal *DreamProposal) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT space_id FROM dream_proposal WHERE id = ?`, proposal.ID).Scan(&id); err != nil {
		return 0, errors.Wrap(err, "read proposal space")
	}
	return id, nil
}

func spaceUIDForIDTx(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var uid string
	if err := tx.QueryRowContext(ctx, `SELECT uid FROM memory_space WHERE id = ?`, id).Scan(&uid); err != nil {
		return "", errors.Wrap(err, "read space uid")
	}
	return uid, nil
}

func markProposalReviewedTx(ctx context.Context, tx *sql.Tx, now int64, proposalID int64,
	state DreamProposalState, resultUID string, entry AuditEntry, note, errCode, errMsg string) error {
	actorID := entry.ActorID
	actorKind := entry.ActorKind
	if actorKind == "" {
		actorKind = ActorSystem
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE dream_proposal SET state = ?, result_uid = ?, review_actor_kind = ?, review_actor_id = ?,
  review_note = ?, reviewed_ts = ?, error_code = ?, error_message = ?, updated_ts = ?
WHERE id = ?`, state, resultUID, actorKind, actorID, note, now, errCode, errMsg, now, proposalID); err != nil {
		return errors.Wrap(err, "mark proposal reviewed")
	}
	return nil
}

func (d *Database) appendProposalAuditTx(ctx context.Context, tx *sql.Tx, now int64, proposal *DreamProposal,
	action string, entry AuditEntry, note string) error {
	audit := entry
	audit.Action = action
	audit.TargetKind = "dream_proposal"
	audit.TargetID = proposal.UID
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["kind"] = string(proposal.Kind)
	audit.Detail["dream"] = proposal.DreamUID
	audit.Detail["note"] = note
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return err
	}
	return nil
}

type cognitionInsert struct {
	Layer      CognitionLayer
	SpaceID    int64
	CreatorID  int32
	Title      string
	Content    string
	ModelKind  string
	Confidence float64
	Status     string
	Review     string
	DreamID    int64
	Evidence   []EvidenceRef
	Actor      AuditEntry
	Note       string
}

func insertCognitionTx(ctx context.Context, tx *sql.Tx, now int64, input cognitionInsert) (string, error) {
	uid := uuid.NewString()
	var id int64
	var err error
	switch input.Layer {
	case CognitionLayerObservation:
		result, execErr := tx.ExecContext(ctx, `
INSERT INTO observation (uid, space_id, creator_id, title, content, confidence, status,
  review_state, evidence_state, version, dream_id, created_ts, updated_ts, last_confirmed_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'supported', 1, ?, ?, ?, ?)`,
			uid, input.SpaceID, input.CreatorID, input.Title, input.Content,
			clampConfidence(input.Confidence), input.Status, input.Review,
			nullableID(input.DreamID), now, now, now)
		if execErr != nil {
			return "", errors.Wrap(execErr, "insert observation")
		}
		id, err = result.LastInsertId()
	case CognitionLayerMentalModel:
		modelKind := input.ModelKind
		if modelKind == "" {
			modelKind = "reflection"
		}
		result, execErr := tx.ExecContext(ctx, `
INSERT INTO mental_model (uid, space_id, creator_id, title, content, model_kind, confidence,
  status, review_state, evidence_state, version, dream_id, created_ts, updated_ts, last_confirmed_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'supported', 1, ?, ?, ?, ?)`,
			uid, input.SpaceID, input.CreatorID, input.Title, input.Content, modelKind,
			clampConfidence(input.Confidence), input.Status, input.Review,
			nullableID(input.DreamID), now, now, now)
		if execErr != nil {
			return "", errors.Wrap(execErr, "insert mental model")
		}
		id, err = result.LastInsertId()
	default:
		return "", errors.Errorf("unknown cognition layer %q", input.Layer)
	}
	if err != nil {
		return "", errors.Wrap(err, "read cognition id")
	}
	if err := linkCognitionEvidenceTx(ctx, tx, input.Layer, id, input.SpaceID, input.Evidence); err != nil {
		return "", err
	}
	if err := insertCognitionVersionTx(ctx, tx, now, input.Layer, id, 1, input.Title, input.Content,
		input.Status, "create", input.Actor, "", input.Note); err != nil {
		return "", err
	}
	audit := input.Actor
	audit.Action = string(input.Layer) + ".created"
	audit.TargetKind = string(input.Layer)
	audit.TargetID = uid
	audit.AfterHash = memoryContentHash(input.Title, input.Content)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["confidence"] = input.Confidence
	audit.Detail["evidence"] = len(input.Evidence)
	if _, err := (&Database{}).appendAuditRow(ctx, tx, now, audit); err != nil {
		return "", err
	}
	return uid, nil
}

func linkCognitionEvidenceTx(ctx context.Context, tx *sql.Tx, layer CognitionLayer, objectID, spaceID int64, refs []EvidenceRef) error {
	table, column, err := cognitionEvidenceTable(layer)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		relation := ref.Relation
		if relation == "" {
			relation = "supports"
		}
		if relation != "supports" && relation != "contradicts" {
			return errors.Errorf("unknown evidence relation %q", relation)
		}
		var sourceID, sourceSpaceID int64
		if err := tx.QueryRowContext(ctx, `SELECT id, space_id FROM source WHERE kind = ? AND source_uid = ?`,
			ref.SourceKind, ref.SourceUID).Scan(&sourceID, &sourceSpaceID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errors.Errorf("evidence %s/%s does not exist", ref.SourceKind, ref.SourceUID)
			}
			return errors.Wrap(err, "resolve cognition evidence")
		}
		if sourceSpaceID != spaceID {
			return errors.New("evidence belongs to another memory space")
		}
		var sourceVersionID int64
		if ref.SourceVersion == "" {
			if err := tx.QueryRowContext(ctx, `
SELECT id FROM source_version WHERE source_id = ? ORDER BY id DESC LIMIT 1`, sourceID).Scan(&sourceVersionID); err != nil {
				return errors.Wrap(err, "resolve current cognition evidence version")
			}
		} else if err := tx.QueryRowContext(ctx, `
SELECT id FROM source_version WHERE source_id = ? AND version = ?`,
			sourceID, ref.SourceVersion).Scan(&sourceVersionID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errors.Errorf("evidence %s/%s has no version %s", ref.SourceKind, ref.SourceUID, ref.SourceVersion)
			}
			return errors.Wrap(err, "resolve cognition evidence version")
		}
		var chunkID any
		if ref.ChunkID != nil {
			chunkID = *ref.ChunkID
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
INSERT INTO %s (%s, source_id, source_version_id, chunk_id, relation)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (%s, source_version_id, relation) DO NOTHING`, table, column, column),
			objectID, sourceID, sourceVersionID, chunkID, relation); err != nil {
			return errors.Wrap(err, "insert cognition evidence")
		}
	}
	return nil
}

func insertCognitionVersionTx(ctx context.Context, tx *sql.Tx, now int64, layer CognitionLayer,
	objectID, version int64, title, content, status, changeKind string, actor AuditEntry, model, note string) error {
	actorKind := actor.ActorKind
	if actorKind == "" {
		actorKind = ActorSystem
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO cognition_version (layer, object_id, version, title, content, status, change_kind,
  actor_kind, actor_id, model, note, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		layer, objectID, version, title, content, status, changeKind, actorKind,
		actor.ActorID, model, note, now); err != nil {
		return errors.Wrap(err, "insert cognition version")
	}
	return nil
}

func cognitionEvidenceTable(layer CognitionLayer) (string, string, error) {
	switch layer {
	case CognitionLayerObservation:
		return "observation_evidence", "observation_id", nil
	case CognitionLayerMentalModel:
		return "mental_model_evidence", "mental_model_id", nil
	default:
		return "", "", errors.Errorf("unknown cognition layer %q", layer)
	}
}

// ListObservations returns observations newest first.
func (d *Database) ListObservations(ctx context.Context, find FindCognition) ([]*Observation, error) {
	query, args := cognitionQuery(`
SELECT o.id, o.uid, sp.uid, o.creator_id, o.title, o.content, o.confidence, o.status,
  o.review_state, o.evidence_state, o.version, COALESCE(d.uid, ''), o.created_ts,
  o.updated_ts, o.last_confirmed_ts
FROM observation o
JOIN memory_space sp ON sp.id = o.space_id
LEFT JOIN dream d ON d.id = o.dream_id`, find, "o", "sp")
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list observations")
	}
	defer rows.Close()
	observations := make([]*Observation, 0, 8)
	for rows.Next() {
		observation := &Observation{}
		var status, review, evidence string
		if err := rows.Scan(&observation.ID, &observation.UID, &observation.SpaceUID,
			&observation.CreatorID, &observation.Title, &observation.Content,
			&observation.Confidence, &status, &review, &evidence, &observation.Version,
			&observation.DreamUID, &observation.CreatedTs, &observation.UpdatedTs,
			&observation.LastConfirmedTs); err != nil {
			return nil, errors.Wrap(err, "scan observation")
		}
		observation.Status = CognitionStatus(status)
		observation.ReviewState = MemoryReviewState(review)
		observation.EvidenceState = MemoryEvidenceState(evidence)
		observations = append(observations, observation)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, observation := range observations {
		evidence, err := d.cognitionEvidence(ctx, CognitionLayerObservation, observation.ID)
		if err != nil {
			return nil, err
		}
		observation.Evidence = evidence
	}
	return observations, nil
}

// ListMentalModels returns mental models newest first.
func (d *Database) ListMentalModels(ctx context.Context, find FindCognition) ([]*MentalModel, error) {
	query, args := cognitionQuery(`
SELECT m.id, m.uid, sp.uid, m.creator_id, m.title, m.content, m.model_kind, m.confidence,
  m.status, m.review_state, m.evidence_state, m.version, COALESCE(d.uid, ''), m.created_ts,
  m.updated_ts, m.last_confirmed_ts
FROM mental_model m
JOIN memory_space sp ON sp.id = m.space_id
LEFT JOIN dream d ON d.id = m.dream_id`, find, "m", "sp")
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list mental models")
	}
	defer rows.Close()
	models := make([]*MentalModel, 0, 8)
	for rows.Next() {
		model := &MentalModel{}
		var status, review, evidence string
		if err := rows.Scan(&model.ID, &model.UID, &model.SpaceUID, &model.CreatorID,
			&model.Title, &model.Content, &model.ModelKind, &model.Confidence, &status,
			&review, &evidence, &model.Version, &model.DreamUID, &model.CreatedTs,
			&model.UpdatedTs, &model.LastConfirmedTs); err != nil {
			return nil, errors.Wrap(err, "scan mental model")
		}
		model.Status = CognitionStatus(status)
		model.ReviewState = MemoryReviewState(review)
		model.EvidenceState = MemoryEvidenceState(evidence)
		models = append(models, model)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, model := range models {
		evidence, err := d.cognitionEvidence(ctx, CognitionLayerMentalModel, model.ID)
		if err != nil {
			return nil, err
		}
		model.Evidence = evidence
	}
	return models, nil
}

func cognitionQuery(base string, find FindCognition, alias, spaceAlias string) (string, []any) {
	clauses := make([]string, 0, 4)
	args := make([]any, 0, 5)
	if find.SpaceUID != "" {
		clauses = append(clauses, spaceAlias+".uid = ?")
		args = append(args, find.SpaceUID)
	}
	if find.CreatorID != nil {
		clauses = append(clauses, alias+".creator_id = ?")
		args = append(args, *find.CreatorID)
	}
	if find.Status != "" {
		clauses = append(clauses, alias+".status = ?")
		args = append(args, find.Status)
	}
	query := base
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY " + alias + ".id DESC"
	if find.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, find.Limit)
		if find.Offset > 0 {
			query += " OFFSET ?"
			args = append(args, find.Offset)
		}
	}
	return query, args
}

func (d *Database) cognitionEvidence(ctx context.Context, layer CognitionLayer, objectID int64) ([]*CognitionEvidence, error) {
	table, column, err := cognitionEvidenceTable(layer)
	if err != nil {
		return nil, err
	}
	rows, err := d.db.QueryContext(ctx, fmt.Sprintf(`
SELECT s.kind, s.source_uid, sv.version, e.chunk_id, e.relation,
  (s.status = 'active' AND s.include_in_memory = 1)
FROM %s e
JOIN source s ON s.id = e.source_id
JOIN source_version sv ON sv.id = e.source_version_id
WHERE e.%s = ? ORDER BY e.id`, table, column), objectID)
	if err != nil {
		return nil, errors.Wrapf(err, "list %s evidence", layer)
	}
	defer rows.Close()
	evidence := make([]*CognitionEvidence, 0, 4)
	for rows.Next() {
		var kind, sourceUID, version, relation string
		var chunkID sql.NullInt64
		var usable int
		if err := rows.Scan(&kind, &sourceUID, &version, &chunkID, &relation, &usable); err != nil {
			return nil, errors.Wrap(err, "scan cognition evidence")
		}
		entry := &CognitionEvidence{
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

// ListConflicts returns acknowledged contradictions.
func (d *Database) ListConflicts(ctx context.Context, find FindConflicts) ([]*MemoryConflict, error) {
	clauses := make([]string, 0, 4)
	args := make([]any, 0, 5)
	if find.SpaceUID != "" {
		clauses = append(clauses, "sp.uid = ?")
		args = append(args, find.SpaceUID)
	}
	if find.CreatorID != nil {
		clauses = append(clauses, "c.creator_id = ?")
		args = append(args, *find.CreatorID)
	}
	if find.State != "" {
		clauses = append(clauses, "c.state = ?")
		args = append(args, find.State)
	}
	query := `
SELECT c.id, c.uid, sp.uid, c.creator_id, a.uid, b.uid, c.description, c.state,
  c.resolution, c.created_ts, c.updated_ts
FROM memory_conflict c
JOIN memory_space sp ON sp.id = c.space_id
JOIN memory a ON a.id = c.memory_a_id
JOIN memory b ON b.id = c.memory_b_id`
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY c.id DESC"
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
		return nil, errors.Wrap(err, "list memory conflicts")
	}
	defer rows.Close()
	conflicts := make([]*MemoryConflict, 0, 8)
	for rows.Next() {
		conflict := &MemoryConflict{}
		if err := rows.Scan(&conflict.ID, &conflict.UID, &conflict.SpaceUID,
			&conflict.CreatorID, &conflict.MemoryAUID, &conflict.MemoryBUID,
			&conflict.Description, &conflict.State, &conflict.Resolution,
			&conflict.CreatedTs, &conflict.UpdatedTs); err != nil {
			return nil, errors.Wrap(err, "scan memory conflict")
		}
		conflicts = append(conflicts, conflict)
	}
	return conflicts, rows.Err()
}

// ResolveConflict settles or dismisses a recorded contradiction. Resolving does
// not delete either memory; the person states how the conflict ended.
func (d *Database) ResolveConflict(ctx context.Context, uid, resolution string, dismiss bool, entry AuditEntry) (*MemoryConflict, error) {
	now := d.now().Unix()
	state := "resolved"
	if dismiss {
		state = "dismissed"
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin conflict resolution")
	}
	defer func() { _ = tx.Rollback() }()
	var conflictID int64
	var previous string
	if err := tx.QueryRowContext(ctx, `SELECT id, state FROM memory_conflict WHERE uid = ?`, uid).
		Scan(&conflictID, &previous); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.Errorf("conflict %s does not exist", uid)
		}
		return nil, errors.Wrap(err, "read conflict")
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE memory_conflict SET state = ?, resolution = ?, updated_ts = ? WHERE id = ?`,
		state, sanitizeText(resolution), now, conflictID); err != nil {
		return nil, errors.Wrap(err, "resolve conflict")
	}
	audit := entry
	audit.Action = "memory.conflict_" + state
	audit.TargetKind = "memory_conflict"
	audit.TargetID = uid
	audit.BeforeHash = previous
	audit.AfterHash = state
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit conflict resolution")
	}
	conflicts, err := d.ListConflicts(ctx, FindConflicts{State: state, Limit: 1000})
	if err != nil {
		return nil, err
	}
	for _, conflict := range conflicts {
		if conflict.UID == uid {
			return conflict, nil
		}
	}
	return nil, errors.Errorf("conflict %s disappeared", uid)
}

// reconcileCognitionForSourceTx reevaluates observations, mental models and
// dream proposals that cite a source whose evidence just changed. It runs in the
// same transaction as the exclusion or deletion.
func reconcileCognitionForSourceTx(ctx context.Context, tx *sql.Tx, sourceID, now int64, entry AuditEntry) error {
	for _, layer := range []CognitionLayer{CognitionLayerObservation, CognitionLayerMentalModel} {
		table, column, err := cognitionEvidenceTable(layer)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
SELECT DISTINCT o.id FROM %s o JOIN %s e ON e.%s = o.id WHERE e.source_id = ?`,
			cognitionTable(layer), table, column), sourceID)
		if err != nil {
			return errors.Wrapf(err, "select %s for evidence check", layer)
		}
		ids := make([]int64, 0, 4)
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return errors.Wrap(err, "scan cognition evidence check")
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()
		for _, id := range ids {
			if err := reevaluateCognitionTx(ctx, tx, layer, id, now, entry); err != nil {
				return err
			}
		}
	}
	rows, err := tx.QueryContext(ctx, `
SELECT DISTINCT p.id FROM dream_proposal p
JOIN dream_proposal_evidence e ON e.proposal_id = p.id
WHERE e.source_id = ? AND p.state IN ('proposed', 'stale')`, sourceID)
	if err != nil {
		return errors.Wrap(err, "select proposals for evidence check")
	}
	ids := make([]int64, 0, 4)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return errors.Wrap(err, "scan proposal evidence check")
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for _, id := range ids {
		if err := reevaluateProposalEvidenceTx(ctx, tx, id, now, entry); err != nil {
			return err
		}
	}
	return nil
}

func cognitionTable(layer CognitionLayer) string {
	switch layer {
	case CognitionLayerObservation:
		return "observation"
	default:
		return "mental_model"
	}
}

func reevaluateCognitionTx(ctx context.Context, tx *sql.Tx, layer CognitionLayer, objectID, now int64, entry AuditEntry) error {
	table, evidenceTable, column, err := cognitionTables(layer)
	if err != nil {
		return err
	}
	var status, review, previous string
	var version int64
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`
SELECT status, review_state, evidence_state, version FROM %s WHERE id = ?`, table), objectID).
		Scan(&status, &review, &previous, &version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return errors.Wrapf(err, "read %s %d", layer, objectID)
	}
	var total, usable int64
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`
SELECT COUNT(*), COALESCE(SUM(CASE WHEN s.status = 'active' AND s.include_in_memory = 1 THEN 1 ELSE 0 END), 0)
FROM %s e JOIN source s ON s.id = e.source_id WHERE e.%s = ?`, evidenceTable, column), objectID).
		Scan(&total, &usable); err != nil {
		return errors.Wrapf(err, "count evidence of %s %d", layer, objectID)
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
	case state == MemoryEvidenceUnsupported && status == string(CognitionActive):
		nextStatus = string(CognitionStale)
	case state != MemoryEvidenceUnsupported && status == string(CognitionStale) && review == string(MemoryReviewApproved):
		nextStatus = string(CognitionActive)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
UPDATE %s SET evidence_state = ?, status = ?, updated_ts = ? WHERE id = ?`, table),
		state, nextStatus, now, objectID); err != nil {
		return errors.Wrapf(err, "update %s evidence %d", layer, objectID)
	}
	if string(state) == previous && nextStatus == status {
		return nil
	}
	var uid string
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT uid FROM %s WHERE id = ?`, table), objectID).Scan(&uid); err != nil {
		return errors.Wrap(err, "read cognition uid")
	}
	audit := entry
	audit.Action = string(layer) + ".evidence_changed"
	audit.TargetKind = string(layer)
	audit.TargetID = uid
	audit.BeforeHash = previous + "/" + status
	audit.AfterHash = string(state) + "/" + nextStatus
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["evidence_total"] = total
	audit.Detail["evidence_usable"] = usable
	if _, err := (&Database{}).appendAuditRow(ctx, tx, now, audit); err != nil {
		return err
	}
	return nil
}

func cognitionTables(layer CognitionLayer) (string, string, string, error) {
	switch layer {
	case CognitionLayerObservation:
		return "observation", "observation_evidence", "observation_id", nil
	case CognitionLayerMentalModel:
		return "mental_model", "mental_model_evidence", "mental_model_id", nil
	default:
		return "", "", "", errors.Errorf("unknown cognition layer %q", layer)
	}
}

func reevaluateProposalEvidenceTx(ctx context.Context, tx *sql.Tx, proposalID, now int64, entry AuditEntry) error {
	var state, uid string
	if err := tx.QueryRowContext(ctx, `SELECT state, uid FROM dream_proposal WHERE id = ?`, proposalID).
		Scan(&state, &uid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return errors.Wrapf(err, "read proposal %d", proposalID)
	}
	var total, usable int64
	if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*), COALESCE(SUM(CASE WHEN s.status = 'active' AND s.include_in_memory = 1 THEN 1 ELSE 0 END), 0)
FROM dream_proposal_evidence e JOIN source s ON s.id = e.source_id WHERE e.proposal_id = ?`, proposalID).
		Scan(&total, &usable); err != nil {
		return errors.Wrapf(err, "count evidence of proposal %d", proposalID)
	}
	next := state
	switch {
	case state == "proposed" && usable == 0:
		next = "stale"
	case state == "stale" && usable > 0:
		next = "proposed"
	}
	if next == state {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE dream_proposal SET state = ?, updated_ts = ? WHERE id = ?`,
		next, now, proposalID); err != nil {
		return errors.Wrapf(err, "update proposal evidence %d", proposalID)
	}
	audit := entry
	audit.Action = "dream_proposal.evidence_changed"
	audit.TargetKind = "dream_proposal"
	audit.TargetID = uid
	audit.BeforeHash = state
	audit.AfterHash = next
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["evidence_total"] = total
	audit.Detail["evidence_usable"] = usable
	if _, err := (&Database{}).appendAuditRow(ctx, tx, now, audit); err != nil {
		return err
	}
	return nil
}

func nullableID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

func sanitizeText(text string) string {
	return strings.TrimSpace(sanitize.New().Sanitize(text).Text)
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
