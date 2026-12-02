package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/bundle"
)

// ExportBundleOptions narrows a bundle to one person's memory.
type ExportBundleOptions struct {
	// CreatorID scopes the bundle to the evidence and derived data one person
	// owns. Memory is personal; an instance-wide export is not a product.
	CreatorID       int32
	CreatorUsername string
	// IncludeVectors adds chunks, vectors and the embedding cache. A bundle
	// without them restores derived memories and lets the workers rebuild
	// retrieval; a bundle with them restores a ready-to-search index.
	IncludeVectors bool
	// IncludeSettings adds provider configuration and the dream schedule. It is
	// for an instance administrator; a personal archive must not publish
	// instance-wide AI settings.
	IncludeSettings bool
	// GeneratorName and GeneratorVersion describe the writer.
	GeneratorName    string
	GeneratorVersion string
	Now              time.Time
}

// ExportBundle reads one person's portable memory snapshot. It returns a
// logical bundle keyed by uids, never a copy of database pages.
func (d *Database) ExportBundle(ctx context.Context, opts ExportBundleOptions) (*bundle.Bundle, error) {
	if opts.CreatorID == 0 {
		return nil, errors.New("creator is required")
	}
	now := opts.Now
	if now.IsZero() {
		now = d.now()
	}
	creator := strconv.Itoa(int(opts.CreatorID))
	b := &bundle.Bundle{}

	spaces, spaceIDs, err := d.exportSpaces(ctx)
	if err != nil {
		return nil, err
	}
	spaceByID := map[int64]string{}
	for _, space := range spaces {
		spaceByID[spaceIDs[space.UID]] = space.UID
	}

	sources, sourceIDs, err := d.exportSources(ctx, opts.CreatorID)
	if err != nil {
		return nil, err
	}
	b.Sources = sources
	sourceByID := map[int64]*bundle.Source{}
	for i := range b.Sources {
		sourceByID[sourceIDs[sourceKey(b.Sources[i].SourceRef)]] = &b.Sources[i]
	}
	usedSpaces := map[string]bool{}
	for _, source := range b.Sources {
		usedSpaces[source.SpaceUID] = true
	}

	versions, versionByID, err := d.exportSourceVersions(ctx, sourceByID)
	if err != nil {
		return nil, err
	}
	b.SourceVersions = versions

	memories, memoryIDs, err := d.exportMemories(ctx, opts.CreatorID, spaceByID)
	if err != nil {
		return nil, err
	}
	b.Memories = memories
	memoryByID := map[int64]string{}
	memoryUIDs := map[string]bool{}
	for i := range b.Memories {
		id := memoryIDs[b.Memories[i].UID]
		memoryByID[id] = b.Memories[i].UID
		memoryUIDs[b.Memories[i].UID] = true
		usedSpaces[b.Memories[i].SpaceUID] = true
	}

	if b.MemoryVersions, err = d.exportMemoryVersions(ctx, memoryByID); err != nil {
		return nil, err
	}
	if b.Provenance, err = d.exportProvenance(ctx, memoryByID, sourceByID, versionByID); err != nil {
		return nil, err
	}

	dreams, dreamIDs, err := d.exportDreams(ctx, opts.CreatorID, spaceByID)
	if err != nil {
		return nil, err
	}
	b.Dreams = dreams
	dreamByID := map[int64]string{}
	dreamUIDs := map[string]bool{}
	for i := range b.Dreams {
		id := dreamIDs[b.Dreams[i].UID]
		dreamByID[id] = b.Dreams[i].UID
		dreamUIDs[b.Dreams[i].UID] = true
		usedSpaces[b.Dreams[i].SpaceUID] = true
	}

	proposals, proposalIDs, err := d.exportProposals(ctx, dreamByID, memoryByID, sourceByID, versionByID, spaceByID)
	if err != nil {
		return nil, err
	}
	b.Proposals = proposals
	proposalByID := map[int64]string{}
	proposalUIDs := map[string]bool{}
	for i := range b.Proposals {
		id := proposalIDs[b.Proposals[i].UID]
		proposalByID[id] = b.Proposals[i].UID
		proposalUIDs[b.Proposals[i].UID] = true
		usedSpaces[b.Proposals[i].SpaceUID] = true
	}

	if b.Conflicts, err = d.exportConflicts(ctx, opts.CreatorID, spaceByID, memoryByID, proposalByID); err != nil {
		return nil, err
	}
	for _, conflict := range b.Conflicts {
		usedSpaces[conflict.SpaceUID] = true
	}

	observations, observationIDs, err := d.exportObservations(ctx, opts.CreatorID, spaceByID, dreamByID)
	if err != nil {
		return nil, err
	}
	b.Observations = observations
	observationByID := map[int64]string{}
	observationUIDs := map[string]bool{}
	for i := range b.Observations {
		id := observationIDs[b.Observations[i].UID]
		observationByID[id] = b.Observations[i].UID
		observationUIDs[b.Observations[i].UID] = true
		usedSpaces[b.Observations[i].SpaceUID] = true
	}

	models, modelIDs, err := d.exportMentalModels(ctx, opts.CreatorID, spaceByID, dreamByID)
	if err != nil {
		return nil, err
	}
	b.MentalModels = models
	mentalModelByID := map[int64]string{}
	mentalModelUIDs := map[string]bool{}
	for i := range b.MentalModels {
		id := modelIDs[b.MentalModels[i].UID]
		mentalModelByID[id] = b.MentalModels[i].UID
		mentalModelUIDs[b.MentalModels[i].UID] = true
		usedSpaces[b.MentalModels[i].SpaceUID] = true
	}

	if b.CognitionVersions, err = d.exportCognitionVersions(ctx, observationByID, mentalModelByID); err != nil {
		return nil, err
	}
	if b.AuditEvents, err = d.exportAuditEvents(ctx, creator, memoryUIDs, dreamUIDs, proposalUIDs, observationUIDs, mentalModelUIDs); err != nil {
		return nil, err
	}
	if opts.IncludeSettings {
		if b.Providers, err = d.exportProviderConfigs(ctx); err != nil {
			return nil, err
		}
		if b.DreamConfig, err = d.exportDreamConfig(ctx); err != nil {
			return nil, err
		}
	}

	// Only spaces the person's data actually touches. The default space is
	// included when it exists, because a restore needs somewhere to land.
	b.Spaces = make([]bundle.Space, 0, len(spaces))
	for _, space := range spaces {
		if usedSpaces[space.UID] || space.UID == DefaultSpaceUID {
			b.Spaces = append(b.Spaces, space)
		}
	}

	if opts.IncludeVectors {
		if b.Chunks, err = d.exportChunks(ctx, sourceByID, versionByID); err != nil {
			return nil, err
		}
		if b.Embeddings, err = d.exportEmbeddings(ctx, sourceByID, versionByID); err != nil {
			return nil, err
		}
	}

	b.Manifest = bundle.NewManifest(opts.GeneratorName, opts.GeneratorVersion, bundle.Scope{
		Kind:     "USER",
		User:     creator,
		Username: opts.CreatorUsername,
	}, bundle.Sections{
		Canonical:          false,
		DerivedImportant:   true,
		DerivedRebuildable: opts.IncludeVectors,
		Settings:           opts.IncludeSettings,
	}, bundle.Counts{
		Spaces:            len(b.Spaces),
		Sources:           len(b.Sources),
		SourceVersions:    len(b.SourceVersions),
		Memories:          len(b.Memories),
		MemoryVersions:    len(b.MemoryVersions),
		Provenance:        len(b.Provenance),
		Dreams:            len(b.Dreams),
		Proposals:         len(b.Proposals),
		Conflicts:         len(b.Conflicts),
		Observations:      len(b.Observations),
		MentalModels:      len(b.MentalModels),
		CognitionVersions: len(b.CognitionVersions),
		AuditEvents:       len(b.AuditEvents),
		Chunks:            len(b.Chunks),
		Embeddings:        len(b.Embeddings),
	}, now)
	return b, nil
}

func sourceKey(ref bundle.SourceRef) string {
	return ref.Kind + "\x00" + ref.SourceUID
}

func (d *Database) exportSpaces(ctx context.Context) ([]bundle.Space, map[string]int64, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT id, uid, name, description, archived, created_ts, updated_ts
FROM memory_space ORDER BY id`)
	if err != nil {
		return nil, nil, errors.Wrap(err, "list spaces for export")
	}
	defer rows.Close()
	spaces := []bundle.Space{}
	ids := map[string]int64{}
	for rows.Next() {
		var id int64
		var space bundle.Space
		var archived int
		if err := rows.Scan(&id, &space.UID, &space.Name, &space.Description, &archived, &space.CreatedTS, &space.UpdatedTS); err != nil {
			return nil, nil, errors.Wrap(err, "scan space for export")
		}
		space.Archived = archived == 1
		spaces = append(spaces, space)
		ids[space.UID] = id
	}
	return spaces, ids, rows.Err()
}

func (d *Database) exportSources(ctx context.Context, creatorID int32) ([]bundle.Source, map[string]int64, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT s.id, s.kind, s.source_uid, sp.uid, s.creator_id, s.observed_version,
  s.original_hash, s.sanitized_hash, s.sanitizer_version, s.detections,
  s.include_in_memory, s.allow_dreaming, s.status, s.external_exposure,
  s.created_ts, s.updated_ts, s.last_indexed_ts
FROM source s JOIN memory_space sp ON sp.id = s.space_id
WHERE s.creator_id = ?
ORDER BY s.id`, creatorID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "list sources for export")
	}
	defer rows.Close()
	sources := []bundle.Source{}
	ids := map[string]int64{}
	for rows.Next() {
		var id int64
		var source bundle.Source
		var detections string
		var include, allow int
		if err := rows.Scan(&id, &source.Kind, &source.SourceUID, &source.SpaceUID, &creatorID,
			&source.ObservedVersion, &source.OriginalHash, &source.SanitizedHash,
			&source.SanitizerVersion, &detections, &include, &allow, &source.Status,
			&source.ExternalExposure, &source.CreatedTS, &source.UpdatedTS, &source.LastIndexedTS); err != nil {
			return nil, nil, errors.Wrap(err, "scan source for export")
		}
		source.Creator = strconv.Itoa(int(creatorID))
		source.IncludeInMemory = include == 1
		source.AllowDreaming = allow == 1
		source.Detections = json.RawMessage(detections)
		sources = append(sources, source)
		ids[sourceKey(source.SourceRef)] = id
	}
	return sources, ids, rows.Err()
}

func (d *Database) exportSourceVersions(ctx context.Context, sourceByID map[int64]*bundle.Source) ([]bundle.SourceVersion, map[int64]string, error) {
	if len(sourceByID) == 0 {
		return []bundle.SourceVersion{}, map[int64]string{}, nil
	}
	placeholders, args := idPlaceholders(sourceByID)
	rows, err := d.db.QueryContext(ctx, `
SELECT id, source_id, version, original_hash, sanitized_hash, sanitizer_version,
  detections, processing_state, created_ts
FROM source_version WHERE source_id IN (`+placeholders+`) ORDER BY id`, args...)
	if err != nil {
		return nil, nil, errors.Wrap(err, "list source versions for export")
	}
	defer rows.Close()
	versions := []bundle.SourceVersion{}
	byID := map[int64]string{}
	for rows.Next() {
		var id, sourceID int64
		var version bundle.SourceVersion
		var detections string
		if err := rows.Scan(&id, &sourceID, &version.Version, &version.OriginalHash,
			&version.SanitizedHash, &version.SanitizerVersion, &detections,
			&version.ProcessingState, &version.CreatedTS); err != nil {
			return nil, nil, errors.Wrap(err, "scan source version for export")
		}
		source := sourceByID[sourceID]
		if source == nil {
			continue
		}
		version.Source = source.SourceRef
		version.Detections = json.RawMessage(detections)
		versions = append(versions, version)
		byID[id] = sourceKey(source.SourceRef) + "\x00" + version.Version
	}
	return versions, byID, rows.Err()
}

func (d *Database) exportMemories(ctx context.Context, creatorID int32, spaceByID map[int64]string) ([]bundle.Memory, map[string]int64, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT id, uid, space_id, kind, title, content, status, review_state, confidence,
  origin, evidence_state, version, created_ts, updated_ts, last_confirmed_ts, last_dream_ts
FROM memory WHERE creator_id = ? ORDER BY id`, creatorID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "list memories for export")
	}
	defer rows.Close()
	memories := []bundle.Memory{}
	ids := map[string]int64{}
	for rows.Next() {
		var id, spaceID int64
		var memory bundle.Memory
		if err := rows.Scan(&id, &memory.UID, &spaceID, &memory.Kind, &memory.Title,
			&memory.Content, &memory.Status, &memory.ReviewState, &memory.Confidence,
			&memory.Origin, &memory.EvidenceState, &memory.Version, &memory.CreatedTS,
			&memory.UpdatedTS, &memory.LastConfirmedTS, &memory.LastDreamTS); err != nil {
			return nil, nil, errors.Wrap(err, "scan memory for export")
		}
		memory.Creator = strconv.Itoa(int(creatorID))
		memory.SpaceUID = spaceByID[spaceID]
		if memory.SpaceUID == "" {
			memory.SpaceUID = DefaultSpaceUID
		}
		memories = append(memories, memory)
		ids[memory.UID] = id
	}
	return memories, ids, rows.Err()
}

func (d *Database) exportMemoryVersions(ctx context.Context, memoryByID map[int64]string) ([]bundle.MemoryVersion, error) {
	if len(memoryByID) == 0 {
		return []bundle.MemoryVersion{}, nil
	}
	placeholders, args := idPlaceholders(memoryByID)
	rows, err := d.db.QueryContext(ctx, `
SELECT memory_id, version, title, content, status, confidence, change_kind,
  actor_kind, actor_id, model, note, created_ts
FROM memory_version WHERE memory_id IN (`+placeholders+`) ORDER BY memory_id, version`, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list memory versions for export")
	}
	defer rows.Close()
	versions := []bundle.MemoryVersion{}
	for rows.Next() {
		var memoryID int64
		var version bundle.MemoryVersion
		if err := rows.Scan(&memoryID, &version.Version, &version.Title, &version.Content,
			&version.Status, &version.Confidence, &version.ChangeKind, &version.ActorKind,
			&version.ActorID, &version.Model, &version.Note, &version.CreatedTS); err != nil {
			return nil, errors.Wrap(err, "scan memory version for export")
		}
		version.MemoryUID = memoryByID[memoryID]
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

func (d *Database) exportProvenance(ctx context.Context, memoryByID map[int64]string, sourceByID map[int64]*bundle.Source, versionByID map[int64]string) ([]bundle.Evidence, error) {
	if len(memoryByID) == 0 {
		return []bundle.Evidence{}, nil
	}
	placeholders, args := idPlaceholders(memoryByID)
	rows, err := d.db.QueryContext(ctx, `
SELECT memory_id, memory_version, source_id, source_version_id, chunk_id, relation, created_ts
FROM memory_provenance WHERE memory_id IN (`+placeholders+`) ORDER BY id`, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list provenance for export")
	}
	defer rows.Close()
	evidence := []bundle.Evidence{}
	for rows.Next() {
		var memoryID, sourceID, sourceVersionID int64
		var chunkID sql.NullInt64
		var item bundle.Evidence
		if err := rows.Scan(&memoryID, &item.MemoryVersion, &sourceID, &sourceVersionID,
			&chunkID, &item.Relation, &item.CreatedTS); err != nil {
			return nil, errors.Wrap(err, "scan provenance for export")
		}
		source := sourceByID[sourceID]
		if source == nil {
			continue
		}
		item.MemoryUID = memoryByID[memoryID]
		item.Source = source.SourceRef
		item.SourceVersion = versionLabel(versionByID[sourceVersionID])
		if chunkID.Valid {
			ordinal, err := d.chunkOrdinal(ctx, chunkID.Int64)
			if err != nil {
				return nil, err
			}
			item.ChunkOrdinal = &ordinal
		}
		evidence = append(evidence, item)
	}
	return evidence, rows.Err()
}

// versionLabel strips the "kind\x00sourceUID\x00" prefix a source-version key
// carries, leaving the version string.
func versionLabel(key string) string {
	parts := strings.Split(key, "\x00")
	if len(parts) != 3 {
		return ""
	}
	return parts[2]
}

func (d *Database) chunkOrdinal(ctx context.Context, chunkID int64) (int, error) {
	var ordinal int
	err := d.db.QueryRowContext(ctx, `SELECT ordinal FROM chunk WHERE id = ?`, chunkID).Scan(&ordinal)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, errors.Wrap(err, "read chunk ordinal")
	}
	return ordinal, nil
}

func (d *Database) exportDreams(ctx context.Context, creatorID int32, spaceByID map[int64]string) ([]bundle.Dream, map[string]int64, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT id, uid, space_id, initiated_by, state, model, scope, memory_count,
  batch_count, proposal_count, input_units, output_units, error_code, error_message,
  created_ts, started_ts, finished_ts
FROM dream WHERE creator_id = ? ORDER BY id`, creatorID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "list dreams for export")
	}
	defer rows.Close()
	dreams := []bundle.Dream{}
	ids := map[string]int64{}
	for rows.Next() {
		var id, spaceID int64
		var dream bundle.Dream
		var scope string
		if err := rows.Scan(&id, &dream.UID, &spaceID, &dream.InitiatedBy, &dream.State,
			&dream.Model, &scope, &dream.MemoryCount, &dream.BatchCount,
			&dream.ProposalCount, &dream.InputUnits, &dream.OutputUnits, &dream.ErrorCode,
			&dream.ErrorMessage, &dream.CreatedTS, &dream.StartedTS, &dream.FinishedTS); err != nil {
			return nil, nil, errors.Wrap(err, "scan dream for export")
		}
		dream.Creator = strconv.Itoa(int(creatorID))
		dream.SpaceUID = spaceByID[spaceID]
		dream.Scope = json.RawMessage(scope)
		dreams = append(dreams, dream)
		ids[dream.UID] = id
	}
	return dreams, ids, rows.Err()
}

func (d *Database) exportProposals(ctx context.Context, dreamByID, memoryByID map[int64]string, sourceByID map[int64]*bundle.Source, versionByID, spaceByID map[int64]string) ([]bundle.Proposal, map[string]int64, error) {
	if len(dreamByID) == 0 {
		return []bundle.Proposal{}, map[string]int64{}, nil
	}
	placeholders, args := idPlaceholders(dreamByID)
	rows, err := d.db.QueryContext(ctx, `
SELECT id, uid, dream_id, space_id, creator_id, kind, target_memory_id,
  target_memory_version, title, content, memory_kind, confidence, rationale,
  payload, state, result_uid, review_actor_kind, review_actor_id, review_note,
  reviewed_ts, error_code, error_message, created_ts, updated_ts
FROM dream_proposal WHERE dream_id IN (`+placeholders+`) ORDER BY id`, args...)
	if err != nil {
		return nil, nil, errors.Wrap(err, "list proposals for export")
	}
	defer rows.Close()
	proposals := []bundle.Proposal{}
	ids := map[string]int64{}
	for rows.Next() {
		var id, dreamID, spaceID int64
		var targetMemoryID sql.NullInt64
		var proposal bundle.Proposal
		var payload string
		if err := rows.Scan(&id, &proposal.UID, &dreamID, &spaceID, &proposal.Creator,
			&proposal.Kind, &targetMemoryID, &proposal.TargetMemoryVersion,
			&proposal.Title, &proposal.Content, &proposal.MemoryKind, &proposal.Confidence,
			&proposal.Rationale, &payload, &proposal.State, &proposal.ResultUID,
			&proposal.ReviewActorKind, &proposal.ReviewActorID, &proposal.ReviewNote,
			&proposal.ReviewedTS, &proposal.ErrorCode, &proposal.ErrorMessage,
			&proposal.CreatedTS, &proposal.UpdatedTS); err != nil {
			return nil, nil, errors.Wrap(err, "scan proposal for export")
		}
		if proposal.Creator == "" {
			proposal.Creator = ""
		}
		proposal.DreamUID = dreamByID[dreamID]
		proposal.SpaceUID = spaceByID[spaceID]
		if targetMemoryID.Valid {
			proposal.TargetMemoryUID = memoryByID[targetMemoryID.Int64]
		}
		proposal.Payload = json.RawMessage(payload)
		proposals = append(proposals, proposal)
		ids[proposal.UID] = id
	}
	if len(ids) == 0 {
		return proposals, ids, nil
	}
	proposalIDToUID := make(map[int64]string, len(ids))
	for uid, id := range ids {
		proposalIDToUID[id] = uid
	}
	evidenceByProposal, err := d.exportProposalEvidence(ctx, proposalIDToUID, sourceByID, versionByID)
	if err != nil {
		return nil, nil, err
	}
	for i := range proposals {
		proposals[i].Evidence = evidenceByProposal[proposals[i].UID]
	}
	return proposals, ids, rows.Err()
}

// proposalEvidence is carried on the proposal itself rather than as a flat
// list, because a proposal's citations are meaningless without it.
func (d *Database) exportProposalEvidence(ctx context.Context, proposalByID map[int64]string, sourceByID map[int64]*bundle.Source, versionByID map[int64]string) (map[string][]bundle.Evidence, error) {
	placeholders, args := idPlaceholders(proposalByID)
	rows, err := d.db.QueryContext(ctx, `
SELECT proposal_id, source_id, source_version_id, chunk_id, relation
FROM dream_proposal_evidence WHERE proposal_id IN (`+placeholders+`) ORDER BY id`, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list proposal evidence for export")
	}
	defer rows.Close()
	byProposal := map[string][]bundle.Evidence{}
	for rows.Next() {
		var proposalID, sourceID, sourceVersionID int64
		var chunkID sql.NullInt64
		var item bundle.Evidence
		if err := rows.Scan(&proposalID, &sourceID, &sourceVersionID, &chunkID, &item.Relation); err != nil {
			return nil, errors.Wrap(err, "scan proposal evidence for export")
		}
		source := sourceByID[sourceID]
		if source == nil {
			continue
		}
		for id, uid := range proposalByID {
			if id == proposalID {
				item.ProposalUID = uid
				break
			}
		}
		item.Source = source.SourceRef
		item.SourceVersion = versionLabel(versionByID[sourceVersionID])
		if chunkID.Valid {
			ordinal, err := d.chunkOrdinal(ctx, chunkID.Int64)
			if err != nil {
				return nil, err
			}
			item.ChunkOrdinal = &ordinal
		}
		byProposal[item.ProposalUID] = append(byProposal[item.ProposalUID], item)
	}
	return byProposal, rows.Err()
}

func (d *Database) exportConflicts(ctx context.Context, creatorID int32, spaceByID, memoryByID, proposalByID map[int64]string) ([]bundle.Conflict, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT uid, space_id, memory_a_id, memory_b_id, description, state, resolution,
  proposal_id, created_ts, updated_ts
FROM memory_conflict WHERE creator_id = ? ORDER BY id`, creatorID)
	if err != nil {
		return nil, errors.Wrap(err, "list conflicts for export")
	}
	defer rows.Close()
	conflicts := []bundle.Conflict{}
	for rows.Next() {
		var spaceID, memoryAID, memoryBID int64
		var proposalID sql.NullInt64
		var conflict bundle.Conflict
		if err := rows.Scan(&conflict.UID, &spaceID, &memoryAID, &memoryBID,
			&conflict.Description, &conflict.State, &conflict.Resolution,
			&proposalID, &conflict.CreatedTS, &conflict.UpdatedTS); err != nil {
			return nil, errors.Wrap(err, "scan conflict for export")
		}
		conflict.Creator = strconv.Itoa(int(creatorID))
		conflict.SpaceUID = spaceByID[spaceID]
		conflict.MemoryAUID = memoryByID[memoryAID]
		conflict.MemoryBUID = memoryByID[memoryBID]
		if proposalID.Valid {
			conflict.ProposalUID = proposalByID[proposalID.Int64]
		}
		conflicts = append(conflicts, conflict)
	}
	return conflicts, rows.Err()
}

func (d *Database) exportObservations(ctx context.Context, creatorID int32, spaceByID, dreamByID map[int64]string) ([]bundle.Observation, map[string]int64, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT id, uid, space_id, title, content, confidence, status, review_state,
  evidence_state, version, dream_id, created_ts, updated_ts, last_confirmed_ts
FROM observation WHERE creator_id = ? ORDER BY id`, creatorID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "list observations for export")
	}
	defer rows.Close()
	observations := []bundle.Observation{}
	ids := map[string]int64{}
	for rows.Next() {
		var id, spaceID int64
		var dreamID sql.NullInt64
		var observation bundle.Observation
		if err := rows.Scan(&id, &observation.UID, &spaceID, &observation.Title,
			&observation.Content, &observation.Confidence, &observation.Status,
			&observation.ReviewState, &observation.EvidenceState, &observation.Version,
			&dreamID, &observation.CreatedTS, &observation.UpdatedTS,
			&observation.LastConfirmedTS); err != nil {
			return nil, nil, errors.Wrap(err, "scan observation for export")
		}
		observation.Creator = strconv.Itoa(int(creatorID))
		observation.SpaceUID = spaceByID[spaceID]
		if dreamID.Valid {
			observation.DreamUID = dreamByID[dreamID.Int64]
		}
		observations = append(observations, observation)
		ids[observation.UID] = id
	}
	if len(ids) == 0 {
		return observations, ids, rows.Err()
	}
	evidence, err := d.exportCognitionEvidence(ctx, "observation", ids)
	if err != nil {
		return nil, nil, err
	}
	for i := range observations {
		observations[i].Evidence = evidence[observations[i].UID]
	}
	return observations, ids, rows.Err()
}

func (d *Database) exportMentalModels(ctx context.Context, creatorID int32, spaceByID, dreamByID map[int64]string) ([]bundle.MentalModel, map[string]int64, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT id, uid, space_id, title, content, model_kind, confidence, status,
  review_state, evidence_state, version, dream_id, created_ts, updated_ts,
  last_confirmed_ts
FROM mental_model WHERE creator_id = ? ORDER BY id`, creatorID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "list mental models for export")
	}
	defer rows.Close()
	models := []bundle.MentalModel{}
	ids := map[string]int64{}
	for rows.Next() {
		var id, spaceID int64
		var dreamID sql.NullInt64
		var model bundle.MentalModel
		if err := rows.Scan(&id, &model.UID, &spaceID, &model.Title, &model.Content,
			&model.ModelKind, &model.Confidence, &model.Status, &model.ReviewState,
			&model.EvidenceState, &model.Version, &dreamID, &model.CreatedTS,
			&model.UpdatedTS, &model.LastConfirmedTS); err != nil {
			return nil, nil, errors.Wrap(err, "scan mental model for export")
		}
		model.Creator = strconv.Itoa(int(creatorID))
		model.SpaceUID = spaceByID[spaceID]
		if dreamID.Valid {
			model.DreamUID = dreamByID[dreamID.Int64]
		}
		models = append(models, model)
		ids[model.UID] = id
	}
	if len(ids) == 0 {
		return models, ids, rows.Err()
	}
	evidence, err := d.exportCognitionEvidence(ctx, "mental_model", ids)
	if err != nil {
		return nil, nil, err
	}
	for i := range models {
		models[i].Evidence = evidence[models[i].UID]
	}
	return models, ids, rows.Err()
}

func (d *Database) exportCognitionEvidence(ctx context.Context, layer string, objectByID map[string]int64) (map[string][]bundle.Evidence, error) {
	table := "observation_evidence"
	column := "observation_id"
	uidSet := map[int64]string{}
	for uid, id := range objectByID {
		uidSet[id] = uid
	}
	placeholders, args := idPlaceholders(uidSet)
	rows, err := d.db.QueryContext(ctx, `
SELECT `+column+`, source_id, source_version_id, chunk_id, relation
FROM `+table+` WHERE `+column+` IN (`+placeholders+`) ORDER BY id`, args...)
	if err != nil {
		return nil, errors.Wrapf(err, "list %s evidence for export", layer)
	}
	defer rows.Close()
	evidence := map[string][]bundle.Evidence{}
	for rows.Next() {
		var objectID, sourceID, sourceVersionID int64
		var chunkID sql.NullInt64
		var item bundle.Evidence
		if err := rows.Scan(&objectID, &sourceID, &sourceVersionID, &chunkID, &item.Relation); err != nil {
			return nil, errors.Wrapf(err, "scan %s evidence for export", layer)
		}
		var source bundle.Source
		if err := d.db.QueryRowContext(ctx, `
SELECT kind, source_uid FROM source WHERE id = ?`, sourceID).Scan(&source.Kind, &source.SourceUID); err != nil {
			return nil, errors.Wrapf(err, "read evidence source for %s export", layer)
		}
		var version string
		if err := d.db.QueryRowContext(ctx, `SELECT version FROM source_version WHERE id = ?`, sourceVersionID).Scan(&version); err != nil {
			return nil, errors.Wrapf(err, "read evidence version for %s export", layer)
		}
		item.Source = source.SourceRef
		item.SourceVersion = version
		if layer == "observation" {
			item.ObservationUID = uidSet[objectID]
		} else {
			item.MentalModelUID = uidSet[objectID]
		}
		if chunkID.Valid {
			ordinal, err := d.chunkOrdinal(ctx, chunkID.Int64)
			if err != nil {
				return nil, err
			}
			item.ChunkOrdinal = &ordinal
		}
		key := item.ObservationUID
		if layer == "mental_model" {
			key = item.MentalModelUID
		}
		evidence[key] = append(evidence[key], item)
	}
	return evidence, rows.Err()
}

func (d *Database) exportCognitionVersions(ctx context.Context, observationByID, modelByID map[int64]string) ([]bundle.CognitionVersion, error) {
	if len(observationByID) == 0 && len(modelByID) == 0 {
		return []bundle.CognitionVersion{}, nil
	}
	rows, err := d.db.QueryContext(ctx, `
SELECT layer, object_id, version, title, content, status, change_kind, actor_kind,
  actor_id, model, note, created_ts
FROM cognition_version ORDER BY layer, object_id, version`)
	if err != nil {
		return nil, errors.Wrap(err, "list cognition versions for export")
	}
	defer rows.Close()
	versions := []bundle.CognitionVersion{}
	for rows.Next() {
		var objectID int64
		var version bundle.CognitionVersion
		if err := rows.Scan(&version.Layer, &objectID, &version.Version, &version.Title,
			&version.Content, &version.Status, &version.ChangeKind, &version.ActorKind,
			&version.ActorID, &version.Model, &version.Note, &version.CreatedTS); err != nil {
			return nil, errors.Wrap(err, "scan cognition version for export")
		}
		if version.Layer == "observation" {
			version.ObjectUID = observationByID[objectID]
		} else {
			version.ObjectUID = modelByID[objectID]
		}
		if version.ObjectUID == "" {
			continue
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

func (d *Database) exportAuditEvents(ctx context.Context, creator string, memoryUIDs, dreamUIDs, proposalUIDs, observationUIDs, modelUIDs map[string]bool) ([]bundle.AuditEvent, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT ts, actor_kind, actor_id, interface, action, target_kind, target_id,
  before_hash, after_hash, detail, correlation_id
FROM audit_event ORDER BY id`)
	if err != nil {
		return nil, errors.Wrap(err, "list audit events for export")
	}
	defer rows.Close()
	events := []bundle.AuditEvent{}
	for rows.Next() {
		var event bundle.AuditEvent
		var detail string
		if err := rows.Scan(&event.TS, &event.ActorKind, &event.ActorID, &event.Interface,
			&event.Action, &event.TargetKind, &event.TargetID, &event.BeforeHash,
			&event.AfterHash, &detail, &event.CorrelationID); err != nil {
			return nil, errors.Wrap(err, "scan audit event for export")
		}
		if event.ActorID != creator && !auditTargetIsOwned(event, memoryUIDs, dreamUIDs, proposalUIDs, observationUIDs, modelUIDs) {
			continue
		}
		event.Detail = json.RawMessage(detail)
		events = append(events, event)
	}
	return events, rows.Err()
}

func auditTargetIsOwned(event bundle.AuditEvent, memoryUIDs, dreamUIDs, proposalUIDs, observationUIDs, modelUIDs map[string]bool) bool {
	switch event.TargetKind {
	case "memory":
		return memoryUIDs[event.TargetID]
	case "dream":
		return dreamUIDs[event.TargetID]
	case "proposal":
		return proposalUIDs[event.TargetID]
	case "observation":
		return observationUIDs[event.TargetID]
	case "mental_model":
		return modelUIDs[event.TargetID]
	default:
		return false
	}
}

func (d *Database) exportProviderConfigs(ctx context.Context) ([]bundle.ProviderConfig, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT kind, provider, base_url, model, dimensions, max_concurrency,
  requests_per_minute, batch_size, timeout_seconds, max_retries, worker_count, enabled
FROM provider_config ORDER BY kind`)
	if err != nil {
		return nil, errors.Wrap(err, "list provider configs for export")
	}
	defer rows.Close()
	configs := []bundle.ProviderConfig{}
	for rows.Next() {
		var config bundle.ProviderConfig
		var enabled int
		if err := rows.Scan(&config.Kind, &config.Provider, &config.BaseURL, &config.Model,
			&config.Dimensions, &config.MaxConcurrency, &config.RequestsPerMinute,
			&config.BatchSize, &config.TimeoutSeconds, &config.MaxRetries,
			&config.WorkerCount, &enabled); err != nil {
			return nil, errors.Wrap(err, "scan provider config for export")
		}
		config.Enabled = enabled == 1
		configs = append(configs, config)
	}
	return configs, rows.Err()
}

func (d *Database) exportDreamConfig(ctx context.Context) (*bundle.DreamConfig, error) {
	var config bundle.DreamConfig
	var enabled int
	var spaces string
	err := d.db.QueryRowContext(ctx, `
SELECT enabled, hour, max_memories, max_batches, min_interval_hours, spaces, last_run_ts
FROM dream_config WHERE id = 1`).Scan(&enabled, &config.Hour, &config.MaxMemories,
		&config.MaxBatches, &config.MinIntervalHours, &spaces, &config.LastRunTS)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrap(err, "read dream config for export")
	}
	config.Enabled = enabled == 1
	if err := json.Unmarshal([]byte(spaces), &config.Spaces); err != nil {
		config.Spaces = nil
	}
	return &config, nil
}

func (d *Database) exportChunks(ctx context.Context, sourceByID map[int64]*bundle.Source, versionByID map[int64]string) ([]bundle.Chunk, error) {
	if len(sourceByID) == 0 {
		return []bundle.Chunk{}, nil
	}
	placeholders, args := idPlaceholders(sourceByID)
	rows, err := d.db.QueryContext(ctx, `
SELECT source_id, source_version_id, ordinal, text, text_hash, start_offset, end_offset, created_ts
FROM chunk WHERE source_id IN (`+placeholders+`) ORDER BY source_id, source_version_id, ordinal`, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list chunks for export")
	}
	defer rows.Close()
	chunks := []bundle.Chunk{}
	for rows.Next() {
		var sourceID, versionID int64
		var chunk bundle.Chunk
		if err := rows.Scan(&sourceID, &versionID, &chunk.Ordinal, &chunk.Text,
			&chunk.TextHash, &chunk.StartOffset, &chunk.EndOffset, &chunk.CreatedTS); err != nil {
			return nil, errors.Wrap(err, "scan chunk for export")
		}
		source := sourceByID[sourceID]
		if source == nil {
			continue
		}
		chunk.Source = source.SourceRef
		chunk.SourceVersion = versionLabel(versionByID[versionID])
		chunks = append(chunks, chunk)
	}
	return chunks, rows.Err()
}

func (d *Database) exportEmbeddings(ctx context.Context, sourceByID map[int64]*bundle.Source, versionByID map[int64]string) ([]bundle.Embedding, error) {
	if len(sourceByID) == 0 {
		return []bundle.Embedding{}, nil
	}
	rows, err := d.db.QueryContext(ctx, `
SELECT e.source_id, c.source_version_id, c.ordinal, e.generation, e.provider,
  e.model, e.dimensions, e.vector, e.created_ts
FROM embedding e JOIN chunk c ON c.id = e.chunk_id
ORDER BY e.id`)
	if err != nil {
		return nil, errors.Wrap(err, "list embeddings for export")
	}
	defer rows.Close()
	embeddings := []bundle.Embedding{}
	for rows.Next() {
		var sourceID, versionID int64
		var item bundle.Embedding
		if err := rows.Scan(&sourceID, &versionID, &item.ChunkOrdinal, &item.Generation,
			&item.Provider, &item.Model, &item.Dimensions, &item.Vector, &item.CreatedTS); err != nil {
			return nil, errors.Wrap(err, "scan embedding for export")
		}
		source := sourceByID[sourceID]
		if source == nil {
			continue
		}
		item.Source = source.SourceRef
		item.SourceVersion = versionLabel(versionByID[versionID])
		embeddings = append(embeddings, item)
	}
	return embeddings, rows.Err()
}

// idPlaceholders turns a map's ids into an IN clause and its arguments.
func idPlaceholders[K ~int64, V any](byID map[K]V) (string, []any) {
	ids := make([]int64, 0, len(byID))
	for id := range byID {
		ids = append(ids, int64(id))
	}
	slicesSort(ids)
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return placeholders, args
}

// slicesSort is a tiny insertion sort kept local to avoid pulling sort into
// every call site's imports; id lists are small at personal scale.
func slicesSort(values []int64) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
