package memory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/bundle"
)

// ImportBundleOptions says who receives a restored bundle and what may be
// written. Vectors are opt-in because the destination provider may differ.
type ImportBundleOptions struct {
	// CreatorID owns every record that was owned by the exporting person. A
	// bundle is personal, so the importer maps all non-zero creators onto the
	// account restoring it.
	CreatorID int32
	// IncludeVectors restores chunks and vectors when the bundle carries them
	// and the vector space still matches. Otherwise retrieval is rebuilt.
	IncludeVectors bool
	// AllowSettings restores provider configuration and the dream schedule.
	// Only an instance administrator may set it; a personal restore must not
	// change instance-wide AI settings.
	AllowSettings bool
	// Actor is the audit identity of the import itself.
	Actor AuditEntry
}

// ImportBundleReport counts what one restore changed and why anything was
// skipped. It is returned to the caller and shown in the import result.
type ImportBundleReport struct {
	Spaces            int `json:"spaces"`
	Sources           int `json:"sources"`
	SourceVersions    int `json:"sourceVersions"`
	Memories          int `json:"memories"`
	MemoryVersions    int `json:"memoryVersions"`
	Provenance        int `json:"provenance"`
	Dreams            int `json:"dreams"`
	Proposals         int `json:"proposals"`
	Conflicts         int `json:"conflicts"`
	Observations      int `json:"observations"`
	MentalModels      int `json:"mentalModels"`
	CognitionVersions int `json:"cognitionVersions"`
	AuditEvents       int `json:"auditEvents"`
	Chunks            int `json:"chunks"`
	Embeddings        int `json:"embeddings"`
	// VectorsSkipped explains why a full restore did not restore vectors. An
	// empty value means no vector work was requested or everything matched.
	VectorsSkipped string   `json:"vectorsSkipped,omitempty"`
	Warnings       []string `json:"warnings,omitempty"`
}

// ImportBundle restores one portable memory snapshot into this database. It
// merges by uid and source reference, so restoring into a populated instance
// does not duplicate objects and never depends on numeric ids from the writer.
// The whole derived-important section commits atomically.
func (d *Database) ImportBundle(ctx context.Context, b *bundle.Bundle, opts ImportBundleOptions) (*ImportBundleReport, error) {
	if err := bundle.Validate(b); err != nil {
		return nil, err
	}
	if opts.CreatorID == 0 {
		return nil, errors.New("importer is required")
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin memory import")
	}
	defer func() { _ = tx.Rollback() }()
	now := d.now().Unix()
	report := &ImportBundleReport{}

	creator := func(exported string) int64 {
		if exported == "" || exported == "0" {
			return 0
		}
		return int64(opts.CreatorID)
	}

	spaceIDs := map[string]int64{}
	spaceRows, err := tx.QueryContext(ctx, `SELECT id, uid, name FROM memory_space`)
	if err != nil {
		return nil, errors.Wrap(err, "read spaces for import")
	}
	names := map[string]int64{}
	for spaceRows.Next() {
		var id int64
		var uid, name string
		if err := spaceRows.Scan(&id, &uid, &name); err != nil {
			_ = spaceRows.Close()
			return nil, errors.Wrap(err, "scan space for import")
		}
		spaceIDs[uid] = id
		names[name] = id
	}
	if err := spaceRows.Err(); err != nil {
		_ = spaceRows.Close()
		return nil, err
	}
	_ = spaceRows.Close()

	for _, space := range b.Spaces {
		if space.UID == "" {
			continue
		}
		if _, ok := spaceIDs[space.UID]; ok {
			continue
		}
		name := space.Name
		if name == "" {
			name = space.UID
		}
		if _, taken := names[name]; taken {
			name = name + " (" + space.UID + ")"
		}
		res, err := tx.ExecContext(ctx, `
INSERT INTO memory_space (uid, name, description, archived, created_ts, updated_ts)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(uid) DO NOTHING`,
			space.UID, name, space.Description, boolInt(space.Archived), nonZero(space.CreatedTS, now), nonZero(space.UpdatedTS, now))
		if err != nil {
			report.Warnings = append(report.Warnings, "space "+space.UID+": "+err.Error())
			continue
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			report.Spaces++
		}
		var id int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM memory_space WHERE uid = ?`, space.UID).Scan(&id); err != nil {
			return nil, errors.Wrapf(err, "resolve imported space %s", space.UID)
		}
		spaceIDs[space.UID] = id
		names[name] = id
	}
	spaceID := func(uid string) int64 {
		if id, ok := spaceIDs[uid]; ok {
			return id
		}
		return spaceIDs[DefaultSpaceUID]
	}

	sourceIDs := map[string]int64{}
	for i := range b.Sources {
		source := &b.Sources[i]
		key := sourceKey(source.SourceRef)
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM source WHERE kind = ? AND source_uid = ?`,
			source.Kind, source.SourceUID).Scan(&id)
		detections := jsonText(source.Detections, "[]")
		switch {
		case errors.Is(err, sql.ErrNoRows):
			res, err := tx.ExecContext(ctx, `
INSERT INTO source (kind, source_uid, space_id, creator_id, observed_version,
  original_hash, sanitized_hash, sanitizer_version, detections, include_in_memory,
  allow_dreaming, status, external_exposure, created_ts, updated_ts, last_indexed_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				source.Kind, source.SourceUID, spaceID(source.SpaceUID), creator(source.Creator),
				source.ObservedVersion, source.OriginalHash, source.SanitizedHash,
				source.SanitizerVersion, detections, boolInt(source.IncludeInMemory),
				boolInt(source.AllowDreaming), defaultString(source.Status, "active"),
				defaultString(source.ExternalExposure, "NONE"),
				nonZero(source.CreatedTS, now), nonZero(source.UpdatedTS, now), source.LastIndexedTS)
			if err != nil {
				return nil, errors.Wrapf(err, "insert source %s", key)
			}
			if id, err = res.LastInsertId(); err != nil {
				return nil, errors.Wrap(err, "read inserted source id")
			}
			report.Sources++
		case err != nil:
			return nil, errors.Wrap(err, "find source for import")
		default:
			// Keep the newer projection. A restore must not roll a live source
			// back to an older observed version.
			if _, err := tx.ExecContext(ctx, `
UPDATE source SET space_id = ?, observed_version = ?, original_hash = ?,
  sanitized_hash = ?, sanitizer_version = ?, detections = ?, include_in_memory = ?,
  allow_dreaming = ?, status = ?, external_exposure = ?, updated_ts = ?, last_indexed_ts = ?
WHERE id = ? AND ? >= updated_ts`,
				spaceID(source.SpaceUID), source.ObservedVersion, source.OriginalHash,
				source.SanitizedHash, source.SanitizerVersion, detections,
				boolInt(source.IncludeInMemory), boolInt(source.AllowDreaming),
				defaultString(source.Status, "active"), defaultString(source.ExternalExposure, "NONE"),
				nonZero(source.UpdatedTS, now), source.LastIndexedTS, id, source.UpdatedTS); err != nil {
				return nil, errors.Wrapf(err, "update source %s", key)
			}
			report.Sources++
		}
		sourceIDs[key] = id
	}

	versionIDs := map[string]int64{}
	for _, version := range b.SourceVersions {
		sourceID, ok := sourceIDs[sourceKey(version.Source)]
		if !ok {
			report.Warnings = append(report.Warnings, "source version without source "+sourceKey(version.Source))
			continue
		}
		detections := jsonText(version.Detections, "[]")
		if _, err := tx.ExecContext(ctx, `
INSERT INTO source_version (source_id, version, original_hash, sanitized_hash,
  sanitizer_version, detections, processing_state, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(source_id, version) DO NOTHING`,
			sourceID, version.Version, version.OriginalHash, version.SanitizedHash,
			version.SanitizerVersion, detections, defaultString(version.ProcessingState, "PENDING"),
			nonZero(version.CreatedTS, now)); err != nil {
			return nil, errors.Wrapf(err, "insert source version %s", version.Version)
		}
		var id int64
		if err := tx.QueryRowContext(ctx,
			`SELECT id FROM source_version WHERE source_id = ? AND version = ?`,
			sourceID, version.Version).Scan(&id); err != nil {
			return nil, errors.Wrapf(err, "resolve source version %s", version.Version)
		}
		versionIDs[versionKey(version.Source, version.Version)] = id
		report.SourceVersions++
	}

	chunkIDs := map[string]int64{}
	if opts.IncludeVectors && b.Manifest.Sections.DerivedRebuildable {
		for _, chunk := range b.Chunks {
			versionID, ok := versionIDs[versionKey(chunk.Source, chunk.SourceVersion)]
			if !ok {
				continue
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO chunk (source_id, source_version_id, ordinal, text, text_hash,
  start_offset, end_offset, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(source_version_id, ordinal) DO NOTHING`,
				sourceIDs[sourceKey(chunk.Source)], versionID, chunk.Ordinal, chunk.Text,
				chunk.TextHash, chunk.StartOffset, chunk.EndOffset,
				nonZero(chunk.CreatedTS, now)); err != nil {
				return nil, errors.Wrapf(err, "insert chunk %d", chunk.Ordinal)
			}
			var id int64
			if err := tx.QueryRowContext(ctx,
				`SELECT id FROM chunk WHERE source_version_id = ? AND ordinal = ?`,
				versionID, chunk.Ordinal).Scan(&id); err != nil {
				return nil, errors.Wrapf(err, "resolve chunk %d", chunk.Ordinal)
			}
			chunkIDs[chunkKey(chunk.Source, chunk.SourceVersion, chunk.Ordinal)] = id
			report.Chunks++
		}
	}

	memoryIDs := map[string]int64{}
	insertedMemory := map[string]bool{}
	for _, memory := range b.Memories {
		// A uid identifies one derived record. Restoring a bundle into the same
		// account updates that record; restoring it into another account must
		// not overwrite a record that account cannot see. In that case the
		// importer receives a stable copy whose uid is derived from the
		// importer and the original, so repeating the import stays idempotent.
		uid := memory.UID
		var id int64
		var existingCreator int64
		err := tx.QueryRowContext(ctx, `SELECT id, creator_id FROM memory WHERE uid = ?`, uid).Scan(&id, &existingCreator)
		if err == nil && existingCreator != int64(opts.CreatorID) {
			uid = importedMemoryUID(opts.CreatorID, memory.UID)
			err = tx.QueryRowContext(ctx, `SELECT id, creator_id FROM memory WHERE uid = ?`, uid).Scan(&id, &existingCreator)
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			res, err := tx.ExecContext(ctx, `
INSERT INTO memory (uid, space_id, creator_id, kind, title, content, status,
  review_state, confidence, origin, evidence_state, version, created_ts, updated_ts,
  last_confirmed_ts, last_dream_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				uid, spaceID(memory.SpaceUID), creator(memory.Creator),
				defaultString(memory.Kind, "note"), memory.Title, memory.Content,
				defaultString(memory.Status, "proposed"), defaultString(memory.ReviewState, "unreviewed"),
				memory.Confidence, defaultString(memory.Origin, "import"),
				defaultString(memory.EvidenceState, "supported"), maxInt(memory.Version, 1),
				nonZero(memory.CreatedTS, now), nonZero(memory.UpdatedTS, now),
				memory.LastConfirmedTS, memory.LastDreamTS)
			if err != nil {
				return nil, errors.Wrapf(err, "insert memory %s", memory.UID)
			}
			if id, err = res.LastInsertId(); err != nil {
				return nil, errors.Wrap(err, "read inserted memory id")
			}
			insertedMemory[uid] = true
			report.Memories++
		case err != nil:
			return nil, errors.Wrap(err, "find memory for import")
		default:
			if _, err := tx.ExecContext(ctx, `
UPDATE memory SET space_id = ?, kind = ?, title = ?, content = ?, status = ?,
  review_state = ?, confidence = ?, origin = ?, evidence_state = ?, version = ?,
  updated_ts = ?, last_confirmed_ts = ?, last_dream_ts = ?
WHERE id = ? AND ? >= updated_ts`,
				spaceID(memory.SpaceUID), defaultString(memory.Kind, "note"), memory.Title,
				memory.Content, defaultString(memory.Status, "proposed"),
				defaultString(memory.ReviewState, "unreviewed"), memory.Confidence,
				defaultString(memory.Origin, "import"), defaultString(memory.EvidenceState, "supported"),
				maxInt(memory.Version, 1), nonZero(memory.UpdatedTS, now),
				memory.LastConfirmedTS, memory.LastDreamTS, id, memory.UpdatedTS); err != nil {
				return nil, errors.Wrapf(err, "update memory %s", uid)
			}
			report.Memories++
		}
		memoryIDs[memory.UID] = id
		memoryIDs[uid] = id
	}

	for _, version := range b.MemoryVersions {
		memoryID, ok := memoryIDs[version.MemoryUID]
		if !ok {
			continue
		}
		res, err := tx.ExecContext(ctx, `
INSERT INTO memory_version (memory_id, version, title, content, status, confidence,
  change_kind, actor_kind, actor_id, model, note, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(memory_id, version) DO NOTHING`,
			memoryID, maxInt(version.Version, 1), version.Title, version.Content,
			defaultString(version.Status, "proposed"), version.Confidence,
			defaultString(version.ChangeKind, "create"), defaultString(version.ActorKind, "import"),
			version.ActorID, version.Model, version.Note, nonZero(version.CreatedTS, now))
		if err != nil {
			return nil, errors.Wrapf(err, "insert memory version %s/%d", version.MemoryUID, version.Version)
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			report.MemoryVersions++
		}
	}

	for _, item := range b.Provenance {
		memoryID, ok := memoryIDs[item.MemoryUID]
		if !ok {
			continue
		}
		if !insertEvidence(ctx, tx, "memory_provenance", "memory_id", memoryID,
			"memory_version", item.MemoryVersion, item, sourceIDs, versionIDs, chunkIDs, now) {
			continue
		}
		report.Provenance++
	}

	dreamIDs := map[string]int64{}
	for _, dream := range b.Dreams {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM dream WHERE uid = ?`, dream.UID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			res, err := tx.ExecContext(ctx, `
INSERT INTO dream (uid, space_id, creator_id, initiated_by, state, model, scope,
  memory_count, batch_count, proposal_count, input_units, output_units, error_code,
  error_message, created_ts, started_ts, finished_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				dream.UID, spaceID(dream.SpaceUID), creator(dream.Creator),
				defaultString(dream.InitiatedBy, "manual"), defaultString(dream.State, "COMPLETED"),
				dream.Model, jsonText(dream.Scope, "{}"), dream.MemoryCount, dream.BatchCount,
				dream.ProposalCount, dream.InputUnits, dream.OutputUnits, dream.ErrorCode,
				dream.ErrorMessage, nonZero(dream.CreatedTS, now), dream.StartedTS, dream.FinishedTS)
			if err != nil {
				return nil, errors.Wrapf(err, "insert dream %s", dream.UID)
			}
			if id, err = res.LastInsertId(); err != nil {
				return nil, errors.Wrap(err, "read inserted dream id")
			}
			report.Dreams++
		} else if err != nil {
			return nil, errors.Wrap(err, "find dream for import")
		} else {
			if _, err := tx.ExecContext(ctx, `
UPDATE dream SET state = ?, model = ?, proposal_count = ?, input_units = ?,
  output_units = ?, error_code = ?, error_message = ?, finished_ts = ?
WHERE id = ? AND ? >= created_ts`,
				defaultString(dream.State, "COMPLETED"), dream.Model, dream.ProposalCount,
				dream.InputUnits, dream.OutputUnits, dream.ErrorCode, dream.ErrorMessage,
				dream.FinishedTS, id, dream.CreatedTS); err != nil {
				return nil, errors.Wrapf(err, "update dream %s", dream.UID)
			}
			report.Dreams++
		}
		dreamIDs[dream.UID] = id
	}

	proposalIDs := map[string]int64{}
	for _, proposal := range b.Proposals {
		dreamID, ok := dreamIDs[proposal.DreamUID]
		if !ok {
			continue
		}
		var targetID sql.NullInt64
		if proposal.TargetMemoryUID != "" {
			if id, ok := memoryIDs[proposal.TargetMemoryUID]; ok {
				targetID = sql.NullInt64{Int64: id, Valid: true}
			}
		}
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM dream_proposal WHERE uid = ?`, proposal.UID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			res, err := tx.ExecContext(ctx, `
INSERT INTO dream_proposal (uid, dream_id, space_id, creator_id, kind, target_memory_id,
  target_memory_version, title, content, memory_kind, confidence, rationale, payload,
  state, result_uid, review_actor_kind, review_actor_id, review_note, reviewed_ts,
  error_code, error_message, created_ts, updated_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				proposal.UID, dreamID, spaceID(proposal.SpaceUID), creator(proposal.Creator),
				defaultString(proposal.Kind, "add"), targetID, proposal.TargetMemoryVersion,
				proposal.Title, proposal.Content, defaultString(proposal.MemoryKind, "note"),
				proposal.Confidence, proposal.Rationale, jsonText(proposal.Payload, "{}"),
				defaultString(proposal.State, "proposed"), proposal.ResultUID,
				proposal.ReviewActorKind, proposal.ReviewActorID, proposal.ReviewNote,
				proposal.ReviewedTS, proposal.ErrorCode, proposal.ErrorMessage,
				nonZero(proposal.CreatedTS, now), nonZero(proposal.UpdatedTS, now))
			if err != nil {
				return nil, errors.Wrapf(err, "insert proposal %s", proposal.UID)
			}
			if id, err = res.LastInsertId(); err != nil {
				return nil, errors.Wrap(err, "read inserted proposal id")
			}
			report.Proposals++
		} else if err != nil {
			return nil, errors.Wrap(err, "find proposal for import")
		} else {
			if _, err := tx.ExecContext(ctx, `
UPDATE dream_proposal SET state = ?, result_uid = ?, review_actor_kind = ?,
  review_actor_id = ?, review_note = ?, reviewed_ts = ?, error_code = ?,
  error_message = ?, updated_ts = ?
WHERE id = ? AND ? >= updated_ts`,
				defaultString(proposal.State, "proposed"), proposal.ResultUID,
				proposal.ReviewActorKind, proposal.ReviewActorID, proposal.ReviewNote,
				proposal.ReviewedTS, proposal.ErrorCode, proposal.ErrorMessage,
				nonZero(proposal.UpdatedTS, now), id, proposal.UpdatedTS); err != nil {
				return nil, errors.Wrapf(err, "update proposal %s", proposal.UID)
			}
			report.Proposals++
		}
		proposalIDs[proposal.UID] = id
		for _, item := range proposal.Evidence {
			item.ProposalUID = proposal.UID
			if insertProposalEvidence(ctx, tx, id, item, sourceIDs, versionIDs, chunkIDs) {
				report.Provenance++
			}
		}
	}

	observationIDs := map[string]int64{}
	for _, observation := range b.Observations {
		id, inserted, err := upsertCognition(ctx, tx, "observation", cognitionRow{
			UID: observation.UID, SpaceID: spaceID(observation.SpaceUID),
			CreatorID: creator(observation.Creator), Title: observation.Title,
			Content: observation.Content, Confidence: observation.Confidence,
			Status: observation.Status, ReviewState: observation.ReviewState,
			EvidenceState: observation.EvidenceState, Version: observation.Version,
			DreamID:   dreamIDFor(dreamIDs, observation.DreamUID),
			CreatedTS: observation.CreatedTS, UpdatedTS: observation.UpdatedTS,
			LastConfirmedTS: observation.LastConfirmedTS,
		}, now)
		if err != nil {
			return nil, err
		}
		if inserted {
			report.Observations++
		}
		observationIDs[observation.UID] = id
		for _, item := range observation.Evidence {
			if insertObservationEvidence(ctx, tx, id, item, sourceIDs, versionIDs, chunkIDs) {
				report.Provenance++
			}
		}
	}

	modelIDs := map[string]int64{}
	for _, model := range b.MentalModels {
		id, inserted, err := upsertCognition(ctx, tx, "mental_model", cognitionRow{
			UID: model.UID, SpaceID: spaceID(model.SpaceUID), CreatorID: creator(model.Creator),
			Title: model.Title, Content: model.Content, ModelKind: model.ModelKind,
			Confidence: model.Confidence, Status: model.Status, ReviewState: model.ReviewState,
			EvidenceState: model.EvidenceState, Version: model.Version,
			DreamID: dreamIDFor(dreamIDs, model.DreamUID), CreatedTS: model.CreatedTS,
			UpdatedTS: model.UpdatedTS, LastConfirmedTS: model.LastConfirmedTS,
		}, now)
		if err != nil {
			return nil, err
		}
		if inserted {
			report.MentalModels++
		}
		modelIDs[model.UID] = id
		for _, item := range model.Evidence {
			if insertMentalModelEvidence(ctx, tx, id, item, sourceIDs, versionIDs, chunkIDs) {
				report.Provenance++
			}
		}
	}

	for _, conflict := range b.Conflicts {
		memoryA, okA := memoryIDs[conflict.MemoryAUID]
		memoryB, okB := memoryIDs[conflict.MemoryBUID]
		if !okA || !okB {
			continue
		}
		var proposalID sql.NullInt64
		if id, ok := proposalIDs[conflict.ProposalUID]; ok {
			proposalID = sql.NullInt64{Int64: id, Valid: true}
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO memory_conflict (uid, space_id, creator_id, memory_a_id, memory_b_id,
  description, state, resolution, proposal_id, created_ts, updated_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(uid) DO UPDATE SET state = excluded.state, resolution = excluded.resolution,
  updated_ts = excluded.updated_ts WHERE excluded.updated_ts >= memory_conflict.updated_ts`,
			conflict.UID, spaceID(conflict.SpaceUID), creator(conflict.Creator),
			memoryA, memoryB, conflict.Description, defaultString(conflict.State, "open"),
			conflict.Resolution, proposalID, nonZero(conflict.CreatedTS, now),
			nonZero(conflict.UpdatedTS, now)); err != nil {
			return nil, errors.Wrapf(err, "insert conflict %s", conflict.UID)
		}
		report.Conflicts++
	}

	for _, version := range b.CognitionVersions {
		var objectID int64
		var ok bool
		if version.Layer == "observation" {
			objectID, ok = observationIDs[version.ObjectUID]
		} else {
			objectID, ok = modelIDs[version.ObjectUID]
		}
		if !ok {
			continue
		}
		res, err := tx.ExecContext(ctx, `
INSERT INTO cognition_version (layer, object_id, version, title, content, status,
  change_kind, actor_kind, actor_id, model, note, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(layer, object_id, version) DO NOTHING`,
			version.Layer, objectID, maxInt(version.Version, 1), version.Title,
			version.Content, defaultString(version.Status, "active"),
			defaultString(version.ChangeKind, "create"), defaultString(version.ActorKind, "import"),
			version.ActorID, version.Model, version.Note, nonZero(version.CreatedTS, now))
		if err != nil {
			return nil, errors.Wrapf(err, "insert cognition version %s", version.ObjectUID)
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			report.CognitionVersions++
		}
	}

	for _, event := range b.AuditEvents {
		// A bundle is untrusted input, so its audit rows may claim to be any
		// actor. Attribute restored history to the importer instead of letting
		// a file forge entries in another person's name.
		actorKind := ActorImport
		actorID := strconv.Itoa(int(opts.CreatorID))
		res, err := tx.ExecContext(ctx, `
INSERT INTO audit_event (ts, actor_kind, actor_id, interface, action, target_kind,
  target_id, before_hash, after_hash, detail, correlation_id)
SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
WHERE NOT EXISTS (
  SELECT 1 FROM audit_event WHERE ts = ? AND action = ? AND target_kind = ?
    AND target_id = ? AND actor_id = ?)`,
			event.TS, actorKind, actorID,
			InterfaceImport, event.Action, event.TargetKind,
			event.TargetID, event.BeforeHash, event.AfterHash, jsonText(event.Detail, "{}"),
			event.CorrelationID, event.TS, event.Action, event.TargetKind, event.TargetID, actorID)
		if err != nil {
			return nil, errors.Wrapf(err, "insert audit event %s", event.Action)
		}
		if affected, _ := res.RowsAffected(); affected > 0 {
			report.AuditEvents++
		}
	}

	if opts.AllowSettings {
		if err := importProviderConfigs(ctx, tx, b.Providers, now); err != nil {
			return nil, err
		}
	}
	if opts.AllowSettings && b.DreamConfig != nil {
		spaces, _ := json.Marshal(b.DreamConfig.Spaces)
		if _, err := tx.ExecContext(ctx, `
UPDATE dream_config SET enabled = ?, hour = ?, max_memories = ?, max_batches = ?,
  min_interval_hours = ?, spaces = ?, last_run_ts = ?, updated_ts = ? WHERE id = 1`,
			boolInt(b.DreamConfig.Enabled), clampHour(b.DreamConfig.Hour),
			maxInt(b.DreamConfig.MaxMemories, 1), maxInt(b.DreamConfig.MaxBatches, 1),
			maxInt(b.DreamConfig.MinIntervalHours, 1), string(spaces),
			b.DreamConfig.LastRunTS, now); err != nil {
			return nil, errors.Wrap(err, "import dream config")
		}
	}

	if opts.IncludeVectors && b.Manifest.Sections.DerivedRebuildable && len(b.Embeddings) > 0 {
		var generation int
		var provider, model string
		var dimensions int
		err := tx.QueryRowContext(ctx, `
SELECT generation, provider, model, dimensions FROM provider_config WHERE kind = 'embedding'`).
			Scan(&generation, &provider, &model, &dimensions)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, errors.Wrap(err, "read embedding space for import")
		}
		for _, embedding := range b.Embeddings {
			if embedding.Generation != generation || embedding.Provider != provider ||
				embedding.Model != model || embedding.Dimensions != dimensions {
				report.VectorsSkipped = "the bundle was written for a different embedding generation; vectors will be rebuilt"
				break
			}
			chunkID, ok := chunkIDs[chunkKey(embedding.Source, embedding.SourceVersion, embedding.ChunkOrdinal)]
			if !ok {
				continue
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO embedding (chunk_id, source_id, generation, provider, model, dimensions,
  vector, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(chunk_id) DO NOTHING`,
				chunkID, sourceIDs[sourceKey(embedding.Source)], embedding.Generation,
				embedding.Provider, embedding.Model, embedding.Dimensions, embedding.Vector,
				nonZero(embedding.CreatedTS, now)); err != nil {
				return nil, errors.Wrap(err, "insert embedding")
			}
			report.Embeddings++
		}
	}

	actor := opts.Actor
	if actor.Action == "" {
		actor = AuditEntry{
			ActorKind: ActorUser,
			ActorID:   strconv.Itoa(int(opts.CreatorID)),
			Interface: InterfaceImport,
			Action:    "bundle.imported",
		}
	}
	detail, _ := json.Marshal(report)
	actor.TargetKind = "bundle"
	actor.TargetID = b.Manifest.ExportTime
	actor.Detail = map[string]any{"counts": json.RawMessage(detail)}
	if _, err := d.appendAuditTx(ctx, tx, now, actor); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit memory import")
	}
	return report, nil
}

type cognitionRow struct {
	UID             string
	SpaceID         int64
	CreatorID       int64
	Title           string
	Content         string
	ModelKind       string
	Confidence      float64
	Status          string
	ReviewState     string
	EvidenceState   string
	Version         int
	DreamID         sql.NullInt64
	CreatedTS       int64
	UpdatedTS       int64
	LastConfirmedTS int64
}

func upsertCognition(ctx context.Context, tx *sql.Tx, layer string, row cognitionRow, now int64) (int64, bool, error) {
	table := layer
	if layer == "mental_model" {
		table = "mental_model"
	}
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM `+table+` WHERE uid = ?`, row.UID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		var res sql.Result
		if layer == "observation" {
			res, err = tx.ExecContext(ctx, `
INSERT INTO observation (uid, space_id, creator_id, title, content, confidence, status,
  review_state, evidence_state, version, dream_id, created_ts, updated_ts, last_confirmed_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				row.UID, row.SpaceID, row.CreatorID, row.Title, row.Content, row.Confidence,
				defaultString(row.Status, "proposed"), defaultString(row.ReviewState, "unreviewed"),
				defaultString(row.EvidenceState, "supported"), maxInt(row.Version, 1), row.DreamID,
				nonZero(row.CreatedTS, now), nonZero(row.UpdatedTS, now), row.LastConfirmedTS)
		} else {
			res, err = tx.ExecContext(ctx, `
INSERT INTO mental_model (uid, space_id, creator_id, title, content, model_kind,
  confidence, status, review_state, evidence_state, version, dream_id, created_ts,
  updated_ts, last_confirmed_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				row.UID, row.SpaceID, row.CreatorID, row.Title, row.Content,
				defaultString(row.ModelKind, "reflection"), row.Confidence,
				defaultString(row.Status, "proposed"), defaultString(row.ReviewState, "unreviewed"),
				defaultString(row.EvidenceState, "supported"), maxInt(row.Version, 1), row.DreamID,
				nonZero(row.CreatedTS, now), nonZero(row.UpdatedTS, now), row.LastConfirmedTS)
		}
		if err != nil {
			return 0, false, errors.Wrapf(err, "insert %s", layer)
		}
		if id, err = res.LastInsertId(); err != nil {
			return 0, false, errors.Wrap(err, "read inserted cognition id")
		}
		return id, true, nil
	}
	if err != nil {
		return 0, false, errors.Wrapf(err, "find %s", layer)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE `+table+` SET title = ?, content = ?, confidence = ?, status = ?,
  review_state = ?, evidence_state = ?, version = ?, updated_ts = ?,
  last_confirmed_ts = ?
WHERE id = ? AND ? >= updated_ts`,
		row.Title, row.Content, row.Confidence, defaultString(row.Status, "proposed"),
		defaultString(row.ReviewState, "unreviewed"), defaultString(row.EvidenceState, "supported"),
		maxInt(row.Version, 1), nonZero(row.UpdatedTS, now), row.LastConfirmedTS,
		id, row.UpdatedTS); err != nil {
		return 0, false, errors.Wrapf(err, "update %s", layer)
	}
	return id, false, nil
}

func insertEvidence(ctx context.Context, tx *sql.Tx, table, ownerColumn string, ownerID int64,
	versionColumn string, version int, item bundle.Evidence, sourceIDs, versionIDs, chunkIDs map[string]int64,
	now int64) bool {
	sourceID, ok := sourceIDs[sourceKey(item.Source)]
	if !ok {
		return false
	}
	versionID, ok := versionIDs[versionKey(item.Source, item.SourceVersion)]
	if !ok {
		return false
	}
	var chunkID sql.NullInt64
	if item.ChunkOrdinal != nil {
		if id, ok := chunkIDs[chunkKey(item.Source, item.SourceVersion, *item.ChunkOrdinal)]; ok {
			chunkID = sql.NullInt64{Int64: id, Valid: true}
		}
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO `+table+` (`+ownerColumn+`, `+versionColumn+`, source_id, source_version_id,
  chunk_id, relation, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING`,
		ownerID, maxInt(version, 1), sourceID, versionID, chunkID,
		defaultString(item.Relation, "supports"), nonZero(item.CreatedTS, now))
	return err == nil
}

func insertProposalEvidence(ctx context.Context, tx *sql.Tx, proposalID int64, item bundle.Evidence,
	sourceIDs, versionIDs, chunkIDs map[string]int64) bool {
	sourceID, ok := sourceIDs[sourceKey(item.Source)]
	if !ok {
		return false
	}
	versionID, ok := versionIDs[versionKey(item.Source, item.SourceVersion)]
	if !ok {
		return false
	}
	var chunkID sql.NullInt64
	if item.ChunkOrdinal != nil {
		if id, ok := chunkIDs[chunkKey(item.Source, item.SourceVersion, *item.ChunkOrdinal)]; ok {
			chunkID = sql.NullInt64{Int64: id, Valid: true}
		}
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO dream_proposal_evidence (proposal_id, source_id, source_version_id,
  chunk_id, relation)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING`,
		proposalID, sourceID, versionID, chunkID, defaultString(item.Relation, "supports"))
	return err == nil
}

func insertObservationEvidence(ctx context.Context, tx *sql.Tx, observationID int64, item bundle.Evidence,
	sourceIDs, versionIDs, chunkIDs map[string]int64) bool {
	sourceID, ok := sourceIDs[sourceKey(item.Source)]
	if !ok {
		return false
	}
	versionID, ok := versionIDs[versionKey(item.Source, item.SourceVersion)]
	if !ok {
		return false
	}
	var chunkID sql.NullInt64
	if item.ChunkOrdinal != nil {
		if id, ok := chunkIDs[chunkKey(item.Source, item.SourceVersion, *item.ChunkOrdinal)]; ok {
			chunkID = sql.NullInt64{Int64: id, Valid: true}
		}
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO observation_evidence (observation_id, source_id, source_version_id,
  chunk_id, relation)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING`,
		observationID, sourceID, versionID, chunkID, defaultString(item.Relation, "supports"))
	return err == nil
}

func insertMentalModelEvidence(ctx context.Context, tx *sql.Tx, modelID int64, item bundle.Evidence,
	sourceIDs, versionIDs, chunkIDs map[string]int64) bool {
	sourceID, ok := sourceIDs[sourceKey(item.Source)]
	if !ok {
		return false
	}
	versionID, ok := versionIDs[versionKey(item.Source, item.SourceVersion)]
	if !ok {
		return false
	}
	var chunkID sql.NullInt64
	if item.ChunkOrdinal != nil {
		if id, ok := chunkIDs[chunkKey(item.Source, item.SourceVersion, *item.ChunkOrdinal)]; ok {
			chunkID = sql.NullInt64{Int64: id, Valid: true}
		}
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO mental_model_evidence (mental_model_id, source_id, source_version_id,
  chunk_id, relation)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING`,
		modelID, sourceID, versionID, chunkID, defaultString(item.Relation, "supports"))
	return err == nil
}

func importProviderConfigs(ctx context.Context, tx *sql.Tx, configs []bundle.ProviderConfig, now int64) error {
	for _, config := range configs {
		var existingProvider, existingModel, existingCredential string
		var existingDimensions, existingGeneration int
		var existingEnabled int
		err := tx.QueryRowContext(ctx, `
SELECT provider, model, dimensions, generation, credential_env, enabled
FROM provider_config WHERE kind = ?`, config.Kind).Scan(&existingProvider, &existingModel,
			&existingDimensions, &existingGeneration, &existingCredential, &existingEnabled)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO provider_config (kind, provider, base_url, model, dimensions, credential_env,
  max_concurrency, requests_per_minute, batch_size, timeout_seconds, max_retries,
  worker_count, enabled, generation, updated_ts)
VALUES (?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, 0, 1, ?)`,
				config.Kind, config.Provider, config.BaseURL, config.Model, config.Dimensions,
				maxInt(config.MaxConcurrency, 1), maxInt(config.RequestsPerMinute, 0),
				maxInt(config.BatchSize, 1), maxInt(config.TimeoutSeconds, 1),
				maxInt(config.MaxRetries, 0), maxInt(config.WorkerCount, 1), now); err != nil {
				return errors.Wrapf(err, "import provider config %s", config.Kind)
			}
			continue
		}
		if err != nil {
			return errors.Wrapf(err, "read provider config %s", config.Kind)
		}
		// Never overwrite a credential reference, and never enable a provider
		// as a side effect of a restore. Settings that are not secrets merge.
		generation := existingGeneration
		if existingProvider != config.Provider || existingModel != config.Model || existingDimensions != config.Dimensions {
			generation++
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE provider_config SET provider = ?, base_url = ?, model = ?, dimensions = ?,
  max_concurrency = ?, requests_per_minute = ?, batch_size = ?, timeout_seconds = ?,
  max_retries = ?, worker_count = ?, enabled = ?, generation = ?, updated_ts = ?
WHERE kind = ?`,
			config.Provider, config.BaseURL, config.Model, config.Dimensions,
			maxInt(config.MaxConcurrency, 1), maxInt(config.RequestsPerMinute, 0),
			maxInt(config.BatchSize, 1), maxInt(config.TimeoutSeconds, 1),
			maxInt(config.MaxRetries, 0), maxInt(config.WorkerCount, 1),
			existingEnabled, generation, now, config.Kind); err != nil {
			return errors.Wrapf(err, "update provider config %s", config.Kind)
		}
		if existingEnabled == 0 && existingCredential == "" && config.Enabled {
			// Keep the imported intent visible without enabling the provider:
			// the credential still has to be named on this instance.
			continue
		}
	}
	return nil
}

// importedMemoryUID derives a stable uid for a memory copied into an account
// that already has a different record with the same uid.
func importedMemoryUID(creatorID int32, uid string) string {
	sum := sha256.Sum256([]byte(strconv.Itoa(int(creatorID)) + "\x00" + uid))
	return "imp-" + hex.EncodeToString(sum[:8]) + "-" + uid
}

func dreamIDFor(ids map[string]int64, uid string) sql.NullInt64 {
	if uid == "" {
		return sql.NullInt64{}
	}
	id, ok := ids[uid]
	if !ok {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: id, Valid: true}
}

func versionKey(ref bundle.SourceRef, version string) string {
	return sourceKey(ref) + "\x00" + version
}

func chunkKey(ref bundle.SourceRef, version string, ordinal int) string {
	return versionKey(ref, version) + "\x00" + strconv.Itoa(ordinal)
}

func jsonText(raw json.RawMessage, fallback string) string {
	if len(raw) == 0 || string(raw) == "null" {
		return fallback
	}
	return string(raw)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func nonZero(value, fallback int64) int64 {
	if value == 0 {
		return fallback
	}
	return value
}

func maxInt(value, minimum int) int {
	if value < minimum {
		return minimum
	}
	return value
}

func clampHour(hour int) int {
	if hour < 0 {
		return 0
	}
	if hour > 23 {
		return 23
	}
	return hour
}
