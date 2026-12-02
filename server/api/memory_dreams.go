package api

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memory"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

// RunDream queues a consolidation run for the caller. It never waits for a
// provider and never applies a change.
func (s *APIService) RunDream(ctx context.Context, req *apipb.RunDreamRequest) (*apipb.Dream, error) {
	if err := s.requireMemoryScope(ctx, auth.DreamScopeExecute); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	requestedSpace := strings.TrimSpace(req.Space)
	if requestedSpace == "" {
		requestedSpace = memory.DefaultSpaceUID
	}
	spaceUID, err := s.resolveTokenSpace(ctx, requestedSpace)
	if err != nil {
		return nil, err
	}
	space, err := db.GetSpace(ctx, spaceUID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read memory space: %v", err)
	}
	if space == nil {
		return nil, status.Error(codes.NotFound, "memory space not found")
	}
	initiatedBy := memory.DreamInitiatedManually
	if len(req.MemoryUids) > 0 {
		initiatedBy = memory.DreamInitiatedScoped
	}
	run := memory.RunDreamInput{
		SpaceUID:    spaceUID,
		CreatorID:   user.ID,
		MemoryUIDs:  req.MemoryUids,
		InitiatedBy: initiatedBy,
		Actor: memory.AuditEntry{
			ActorKind: memory.ActorUser,
			ActorID:   userIDString(user),
			Interface: s.memoryInterface(ctx),
		},
	}
	var dream *memory.Dream
	queuedExternally := false
	if s.MemoryEngine != nil {
		queued, reflectErr := s.MemoryEngine.Reflect(ctx, memory.ReflectRequest{
			SpaceUID:    run.SpaceUID,
			CreatorID:   run.CreatorID,
			MemoryUIDs:  run.MemoryUIDs,
			InitiatedBy: run.InitiatedBy,
			Actor:       run.Actor,
		})
		if reflectErr != nil {
			// A broken external engine must not stop the local run; the local
			// worker can still consolidate what memory.db already holds.
			slog.Warn("memory engine reflect failed; queueing locally", slog.String("engine", s.MemoryEngine.Name()), slog.String("error", reflectErr.Error()))
		} else {
			queuedExternally = true
			var readErr error
			dream, readErr = db.GetDreamRow(ctx, queued.DreamUID)
			if readErr != nil {
				return nil, status.Errorf(codes.Internal, "failed to read queued dream: %v", readErr)
			}
		}
	}
	if !queuedExternally {
		var err error
		dream, err = db.CreateDream(ctx, run)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "failed to queue dream: %v", err)
		}
	}
	return convertDreamFromStore(dream), nil
}

// ListDreams lists runs the caller may see.
func (s *APIService) ListDreams(ctx context.Context, req *apipb.ListDreamsRequest) (*apipb.ListDreamsResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.DreamScopeRead); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	limit := normalizePageSize(req.PageSize)
	offset := 0
	if req.PageToken != "" {
		pageToken := &apipb.PageToken{}
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
		offset = int(pageToken.Offset)
	}
	dreamSpace, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	find := memory.FindDreams{
		SpaceUID: dreamSpace,
		State:    convertDreamStateToStore(req.State),
		Limit:    limit,
		Offset:   offset,
	}
	if !s.canSeeAllMemory(user) {
		creatorID := user.ID
		find.CreatorID = &creatorID
	}
	dreams, err := db.ListDreams(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list dreams: %v", err)
	}
	response := &apipb.ListDreamsResponse{Dreams: make([]*apipb.Dream, 0, len(dreams))}
	for _, dream := range dreams {
		response.Dreams = append(response.Dreams, convertDreamFromStore(dream))
	}
	if len(dreams) == limit {
		token, err := getPageToken(limit, offset+len(dreams))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = token
	}
	return response, nil
}

// GetDream returns one run with its proposals.
func (s *APIService) GetDream(ctx context.Context, req *apipb.GetDreamRequest) (*apipb.DreamDetail, error) {
	if err := s.requireMemoryScope(ctx, auth.DreamScopeRead); err != nil {
		return nil, err
	}
	detail, _, err := s.authorizedDream(ctx, req.Uid)
	if err != nil {
		return nil, err
	}
	return convertDreamDetailFromStore(detail), nil
}

// ListDreamProposals lists proposals, newest first.
func (s *APIService) ListDreamProposals(ctx context.Context, req *apipb.ListDreamProposalsRequest) (*apipb.ListDreamProposalsResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.DreamScopeRead); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	limit := normalizePageSize(req.PageSize)
	offset := 0
	if req.PageToken != "" {
		pageToken := &apipb.PageToken{}
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
		offset = int(pageToken.Offset)
	}
	proposalSpace, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	find := memory.FindDreamProposals{
		DreamUID: req.Dream,
		SpaceUID: proposalSpace,
		State:    convertDreamProposalStateToStore(req.State),
		Limit:    limit,
		Offset:   offset,
	}
	if !s.canSeeAllMemory(user) {
		creatorID := user.ID
		find.CreatorID = &creatorID
	}
	proposals, err := db.ListDreamProposals(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list dream proposals: %v", err)
	}
	response := &apipb.ListDreamProposalsResponse{
		DreamProposals: make([]*apipb.DreamProposal, 0, len(proposals)),
	}
	for _, proposal := range proposals {
		response.DreamProposals = append(response.DreamProposals, convertDreamProposalFromStore(proposal))
	}
	if len(proposals) == limit {
		token, err := getPageToken(limit, offset+len(proposals))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = token
	}
	return response, nil
}

// ReviewDreamProposal applies or rejects one suggestion.
func (s *APIService) ReviewDreamProposal(ctx context.Context, req *apipb.ReviewDreamProposalRequest) (*apipb.DreamProposal, error) {
	if err := s.requireMemoryScope(ctx, auth.DreamScopeApprove); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Uid) == "" {
		return nil, status.Error(codes.InvalidArgument, "dream proposal uid is required")
	}
	proposal, err := db.GetDreamProposal(ctx, req.Uid)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read dream proposal: %v", err)
	}
	if proposal == nil {
		return nil, status.Error(codes.NotFound, "dream proposal not found")
	}
	if !s.canSeeAllMemory(user) && proposal.CreatorID != user.ID {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if err := s.requireTokenSpace(ctx, proposal.SpaceUID); err != nil {
		return nil, err
	}
	reviewed, err := db.ReviewDreamProposal(ctx, req.Uid, req.Approve, memory.AuditEntry{
		ActorKind: memory.ActorUser,
		ActorID:   userIDString(user),
		Interface: s.memoryInterface(ctx),
	}, req.Note)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "failed to review dream proposal: %v", err)
	}
	return convertDreamProposalFromStore(reviewed), nil
}

// ListMemoryConflicts lists recorded contradictions.
func (s *APIService) ListMemoryConflicts(ctx context.Context, req *apipb.ListMemoryConflictsRequest) (*apipb.ListMemoryConflictsResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead, auth.MemoryScopeReflect); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	limit := normalizePageSize(req.PageSize)
	offset := 0
	if req.PageToken != "" {
		pageToken := &apipb.PageToken{}
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
		offset = int(pageToken.Offset)
	}
	conflictSpace, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	find := memory.FindConflicts{
		SpaceUID: conflictSpace,
		State:    req.State,
		Limit:    limit,
		Offset:   offset,
	}
	if !s.canSeeAllMemory(user) {
		creatorID := user.ID
		find.CreatorID = &creatorID
	}
	conflicts, err := db.ListConflicts(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list memory conflicts: %v", err)
	}
	response := &apipb.ListMemoryConflictsResponse{
		MemoryConflicts: make([]*apipb.MemoryConflict, 0, len(conflicts)),
	}
	for _, conflict := range conflicts {
		response.MemoryConflicts = append(response.MemoryConflicts, convertMemoryConflictFromStore(conflict))
	}
	if len(conflicts) == limit {
		token, err := getPageToken(limit, offset+len(conflicts))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = token
	}
	return response, nil
}

// ResolveMemoryConflict records how a contradiction ended.
func (s *APIService) ResolveMemoryConflict(ctx context.Context, req *apipb.ResolveMemoryConflictRequest) (*apipb.MemoryConflict, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeReflect, auth.DreamScopeApprove); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	conflicts, err := db.ListConflicts(ctx, memory.FindConflicts{State: "open", Limit: 1000})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read memory conflicts: %v", err)
	}
	var existing *memory.MemoryConflict
	for _, conflict := range conflicts {
		if conflict.UID == req.Uid {
			existing = conflict
			break
		}
	}
	if existing == nil {
		return nil, status.Error(codes.NotFound, "memory conflict not found")
	}
	if !s.canSeeAllMemory(user) && existing.CreatorID != user.ID {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if err := s.requireTokenSpace(ctx, existing.SpaceUID); err != nil {
		return nil, err
	}
	resolved, err := db.ResolveConflict(ctx, req.Uid, req.Resolution, req.Dismiss, memory.AuditEntry{
		ActorKind: memory.ActorUser,
		ActorID:   userIDString(user),
		Interface: s.memoryInterface(ctx),
	})
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "failed to resolve memory conflict: %v", err)
	}
	return convertMemoryConflictFromStore(resolved), nil
}

// ListMemoryObservations lists patterns the caller may see.
func (s *APIService) ListMemoryObservations(ctx context.Context, req *apipb.ListMemoryObservationsRequest) (*apipb.ListMemoryObservationsResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead, auth.MemoryScopeReflect); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	limit := normalizePageSize(req.PageSize)
	offset := 0
	if req.PageToken != "" {
		pageToken := &apipb.PageToken{}
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
		offset = int(pageToken.Offset)
	}
	observationSpace, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	find := memory.FindCognition{
		SpaceUID: observationSpace,
		Status:   memory.CognitionStatus(req.Status),
		Limit:    limit,
		Offset:   offset,
	}
	if !s.canSeeAllMemory(user) {
		creatorID := user.ID
		find.CreatorID = &creatorID
	}
	observations, err := db.ListObservations(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list observations: %v", err)
	}
	response := &apipb.ListMemoryObservationsResponse{
		Observations: make([]*apipb.MemoryObservation, 0, len(observations)),
	}
	for _, observation := range observations {
		response.Observations = append(response.Observations, convertObservationFromStore(observation))
	}
	if len(observations) == limit {
		token, err := getPageToken(limit, offset+len(observations))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = token
	}
	return response, nil
}

// ListMemoryMentalModels lists hypotheses, reflections and summaries.
func (s *APIService) ListMemoryMentalModels(ctx context.Context, req *apipb.ListMemoryMentalModelsRequest) (*apipb.ListMemoryMentalModelsResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead, auth.MemoryScopeReflect); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	limit := normalizePageSize(req.PageSize)
	offset := 0
	if req.PageToken != "" {
		pageToken := &apipb.PageToken{}
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
		offset = int(pageToken.Offset)
	}
	modelSpace, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	find := memory.FindCognition{
		SpaceUID: modelSpace,
		Status:   memory.CognitionStatus(req.Status),
		Limit:    limit,
		Offset:   offset,
	}
	if !s.canSeeAllMemory(user) {
		creatorID := user.ID
		find.CreatorID = &creatorID
	}
	models, err := db.ListMentalModels(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list mental models: %v", err)
	}
	response := &apipb.ListMemoryMentalModelsResponse{
		MentalModels: make([]*apipb.MemoryMentalModel, 0, len(models)),
	}
	for _, model := range models {
		response.MentalModels = append(response.MentalModels, convertMentalModelFromStore(model))
	}
	if len(models) == limit {
		token, err := getPageToken(limit, offset+len(models))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = token
	}
	return response, nil
}

// GetDreamConfig returns the nightly schedule.
func (s *APIService) GetDreamConfig(ctx context.Context, _ *apipb.GetDreamConfigRequest) (*apipb.DreamConfig, error) {
	if err := s.requireMemoryScope(ctx, auth.DreamScopeRead); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	if _, err := s.requireAuthenticatedUser(ctx); err != nil {
		return nil, err
	}
	config, err := db.GetDreamConfig(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read dream config: %v", err)
	}
	return convertDreamConfigFromStore(config), nil
}

// UpdateDreamConfig saves the nightly schedule. Scheduling stays a decision a
// person makes; turning it on never runs a dream immediately.
func (s *APIService) UpdateDreamConfig(ctx context.Context, req *apipb.UpdateDreamConfigRequest) (*apipb.DreamConfig, error) {
	if err := s.requireMemoryScope(ctx, auth.DreamScopeExecute); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if !s.canSeeAllMemory(user) {
		return nil, status.Error(codes.PermissionDenied, "only an administrator can change the dream schedule")
	}
	if req.DreamConfig == nil {
		return nil, status.Error(codes.InvalidArgument, "dream_config is required")
	}
	existing, err := db.GetDreamConfig(ctx)
	if err != nil || existing == nil {
		return nil, status.Errorf(codes.Internal, "failed to read dream config: %v", err)
	}
	updated := *existing
	fields := updateMaskFields(req.GetUpdateMask())
	if len(fields) == 0 {
		fields = []string{"enabled", "hour", "max_memories", "max_batches", "min_interval_hours", "spaces"}
	}
	for _, field := range fields {
		switch field {
		case "enabled":
			updated.Enabled = req.DreamConfig.Enabled
		case "hour":
			updated.Hour = int(req.DreamConfig.Hour)
		case "max_memories":
			updated.MaxMemories = int(req.DreamConfig.MaxMemories)
		case "max_batches":
			updated.MaxBatches = int(req.DreamConfig.MaxBatches)
		case "min_interval_hours":
			updated.MinIntervalHours = int(req.DreamConfig.MinIntervalHours)
		case "spaces":
			updated.SpaceUIDs = req.DreamConfig.Spaces
		default:
			return nil, status.Errorf(codes.InvalidArgument, "unsupported update mask field %q", field)
		}
	}
	saved, err := db.UpdateDreamConfig(ctx, updated, memory.AuditEntry{
		ActorKind: memory.ActorUser,
		ActorID:   userIDString(user),
		Interface: s.memoryInterface(ctx),
	})
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "failed to update dream config: %v", err)
	}
	return convertDreamConfigFromStore(saved), nil
}

func (s *APIService) authorizedDream(ctx context.Context, uid string) (*memory.DreamDetail, *store.User, error) {
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(uid) == "" {
		return nil, nil, status.Error(codes.InvalidArgument, "dream uid is required")
	}
	detail, err := db.GetDream(ctx, uid)
	if err != nil {
		return nil, nil, status.Errorf(codes.Internal, "failed to read dream: %v", err)
	}
	if detail == nil {
		return nil, nil, status.Error(codes.NotFound, "dream not found")
	}
	if !s.canSeeAllMemory(user) && detail.Dream.CreatorID != user.ID {
		return nil, nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if err := s.requireTokenSpace(ctx, detail.Dream.SpaceUID); err != nil {
		return nil, nil, err
	}
	return detail, user, nil
}

func convertDreamFromStore(dream *memory.Dream) *apipb.Dream {
	message := &apipb.Dream{
		Uid:           dream.UID,
		Space:         dream.SpaceUID,
		InitiatedBy:   convertDreamInitiationFromStore(dream.InitiatedBy),
		State:         convertDreamStateFromStore(dream.State),
		Model:         dream.Model,
		MemoryCount:   int32(dream.MemoryCount),
		BatchCount:    int32(dream.BatchCount),
		ProposalCount: int32(dream.ProposalCount),
		ErrorCode:     dream.ErrorCode,
		ErrorMessage:  dream.ErrorMessage,
		CreateTime:    timestamppb.New(time.Unix(dream.CreatedTs, 0)),
	}
	if dream.StartedTs > 0 {
		message.StartTime = timestamppb.New(time.Unix(dream.StartedTs, 0))
	}
	if dream.FinishedTs > 0 {
		message.FinishTime = timestamppb.New(time.Unix(dream.FinishedTs, 0))
	}
	return message
}

func convertDreamDetailFromStore(detail *memory.DreamDetail) *apipb.DreamDetail {
	message := &apipb.DreamDetail{
		Dream:     convertDreamFromStore(detail.Dream),
		Proposals: make([]*apipb.DreamProposal, 0, len(detail.Proposals)),
	}
	for _, proposal := range detail.Proposals {
		message.Proposals = append(message.Proposals, convertDreamProposalFromStore(proposal))
	}
	return message
}

func convertDreamProposalFromStore(proposal *memory.DreamProposal) *apipb.DreamProposal {
	message := &apipb.DreamProposal{
		Uid:                 proposal.UID,
		Dream:               proposal.DreamUID,
		Space:               proposal.SpaceUID,
		Kind:                convertDreamProposalKindFromStore(proposal.Kind),
		TargetMemory:        proposal.TargetMemoryUID,
		TargetMemoryVersion: proposal.TargetMemoryVersion,
		Title:               proposal.Title,
		Content:             proposal.Content,
		MemoryKind:          convertMemoryKindFromStore(proposal.MemoryKind),
		ModelKind:           proposal.ModelKind,
		Confidence:          proposal.Confidence,
		Rationale:           proposal.Rationale,
		MergeMemories:       proposal.MergeUIDs,
		ConflictMemory:      proposal.ConflictUID,
		Evidence:            make([]*apipb.MemoryEvidence, 0, len(proposal.Evidence)),
		State:               convertDreamProposalStateFromStore(proposal.State),
		ResultUid:           proposal.ResultUID,
		ReviewNote:          proposal.ReviewNote,
		ErrorCode:           proposal.ErrorCode,
		ErrorMessage:        proposal.ErrorMessage,
		CreateTime:          timestamppb.New(time.Unix(proposal.CreatedTs, 0)),
	}
	if proposal.ReviewedTs > 0 {
		message.ReviewTime = timestamppb.New(time.Unix(proposal.ReviewedTs, 0))
	}
	for _, evidence := range proposal.Evidence {
		item := &apipb.MemoryEvidence{
			Relation:      evidence.Relation,
			SourceKind:    convertMemorySourceKindFromStore(evidence.SourceKind),
			SourceUid:     evidence.SourceUID,
			SourceVersion: evidence.SourceVersion,
			Usable:        evidence.Usable,
		}
		if evidence.ChunkID != nil {
			item.ChunkId = *evidence.ChunkID
		}
		message.Evidence = append(message.Evidence, item)
	}
	return message
}

func convertMemoryConflictFromStore(conflict *memory.MemoryConflict) *apipb.MemoryConflict {
	return &apipb.MemoryConflict{
		Uid:         conflict.UID,
		Space:       conflict.SpaceUID,
		MemoryA:     conflict.MemoryAUID,
		MemoryB:     conflict.MemoryBUID,
		Description: conflict.Description,
		State:       conflict.State,
		Resolution:  conflict.Resolution,
		CreateTime:  timestamppb.New(time.Unix(conflict.CreatedTs, 0)),
		UpdateTime:  timestamppb.New(time.Unix(conflict.UpdatedTs, 0)),
	}
}

func convertObservationFromStore(observation *memory.Observation) *apipb.MemoryObservation {
	message := &apipb.MemoryObservation{
		Uid:           observation.UID,
		Space:         observation.SpaceUID,
		Title:         observation.Title,
		Content:       observation.Content,
		Confidence:    observation.Confidence,
		Status:        string(observation.Status),
		ReviewState:   string(observation.ReviewState),
		EvidenceState: string(observation.EvidenceState),
		Version:       observation.Version,
		Dream:         observation.DreamUID,
		Evidence:      convertCognitionEvidenceFromStore(observation.Evidence),
		CreateTime:    timestamppb.New(time.Unix(observation.CreatedTs, 0)),
		UpdateTime:    timestamppb.New(time.Unix(observation.UpdatedTs, 0)),
	}
	return message
}

func convertMentalModelFromStore(model *memory.MentalModel) *apipb.MemoryMentalModel {
	return &apipb.MemoryMentalModel{
		Uid:           model.UID,
		Space:         model.SpaceUID,
		Title:         model.Title,
		Content:       model.Content,
		ModelKind:     model.ModelKind,
		Confidence:    model.Confidence,
		Status:        string(model.Status),
		ReviewState:   string(model.ReviewState),
		EvidenceState: string(model.EvidenceState),
		Version:       model.Version,
		Dream:         model.DreamUID,
		Evidence:      convertCognitionEvidenceFromStore(model.Evidence),
		CreateTime:    timestamppb.New(time.Unix(model.CreatedTs, 0)),
		UpdateTime:    timestamppb.New(time.Unix(model.UpdatedTs, 0)),
	}
}

func convertCognitionEvidenceFromStore(evidence []*memory.CognitionEvidence) []*apipb.MemoryEvidence {
	result := make([]*apipb.MemoryEvidence, 0, len(evidence))
	for _, entry := range evidence {
		item := &apipb.MemoryEvidence{
			Relation:      entry.Relation,
			SourceKind:    convertMemorySourceKindFromStore(entry.SourceKind),
			SourceUid:     entry.SourceUID,
			SourceVersion: entry.SourceVersion,
			Usable:        entry.Usable,
		}
		if entry.ChunkID != nil {
			item.ChunkId = *entry.ChunkID
		}
		result = append(result, item)
	}
	return result
}

func convertDreamConfigFromStore(config *memory.DreamConfig) *apipb.DreamConfig {
	message := &apipb.DreamConfig{
		Enabled:          config.Enabled,
		Hour:             int32(config.Hour),
		MaxMemories:      int32(config.MaxMemories),
		MaxBatches:       int32(config.MaxBatches),
		MinIntervalHours: int32(config.MinIntervalHours),
		Spaces:           config.SpaceUIDs,
	}
	if config.LastRunTs > 0 {
		message.LastRunTime = timestamppb.New(time.Unix(config.LastRunTs, 0))
	}
	return message
}

func convertDreamStateToStore(state apipb.DreamState) memory.DreamState {
	switch state {
	case apipb.DreamState_DREAM_STATE_QUEUED:
		return memory.DreamStateQueued
	case apipb.DreamState_DREAM_STATE_RUNNING:
		return memory.DreamStateRunning
	case apipb.DreamState_DREAM_STATE_COMPLETED:
		return memory.DreamStateCompleted
	case apipb.DreamState_DREAM_STATE_COMPLETED_WITH_ERRORS:
		return memory.DreamStateCompletedWithErrors
	case apipb.DreamState_DREAM_STATE_FAILED:
		return memory.DreamStateFailed
	case apipb.DreamState_DREAM_STATE_CANCELLED:
		return memory.DreamStateCancelled
	case apipb.DreamState_DREAM_STATE_SUPERSEDED:
		return memory.DreamStateSuperseded
	default:
		return ""
	}
}

func convertDreamStateFromStore(state memory.DreamState) apipb.DreamState {
	switch state {
	case memory.DreamStateQueued:
		return apipb.DreamState_DREAM_STATE_QUEUED
	case memory.DreamStateRunning:
		return apipb.DreamState_DREAM_STATE_RUNNING
	case memory.DreamStateCompleted:
		return apipb.DreamState_DREAM_STATE_COMPLETED
	case memory.DreamStateCompletedWithErrors:
		return apipb.DreamState_DREAM_STATE_COMPLETED_WITH_ERRORS
	case memory.DreamStateFailed:
		return apipb.DreamState_DREAM_STATE_FAILED
	case memory.DreamStateCancelled:
		return apipb.DreamState_DREAM_STATE_CANCELLED
	case memory.DreamStateSuperseded:
		return apipb.DreamState_DREAM_STATE_SUPERSEDED
	default:
		return apipb.DreamState_DREAM_STATE_UNSPECIFIED
	}
}

func convertDreamInitiationFromStore(initiation memory.DreamInitiation) apipb.DreamInitiation {
	switch initiation {
	case memory.DreamInitiatedManually:
		return apipb.DreamInitiation_DREAM_INITIATION_MANUAL
	case memory.DreamInitiatedScheduled:
		return apipb.DreamInitiation_DREAM_INITIATION_SCHEDULED
	case memory.DreamInitiatedScoped:
		return apipb.DreamInitiation_DREAM_INITIATION_SCOPED
	default:
		return apipb.DreamInitiation_DREAM_INITIATION_UNSPECIFIED
	}
}

func convertDreamProposalKindFromStore(kind memory.DreamProposalKind) apipb.DreamProposalKind {
	switch kind {
	case memory.DreamProposalAdd:
		return apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_ADD
	case memory.DreamProposalUpdate:
		return apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_UPDATE
	case memory.DreamProposalObsolete:
		return apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_OBSOLETE
	case memory.DreamProposalMerge:
		return apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_MERGE
	case memory.DreamProposalConflict:
		return apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_CONFLICT
	case memory.DreamProposalObservation:
		return apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_OBSERVATION
	case memory.DreamProposalMentalModel:
		return apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_MENTAL_MODEL
	default:
		return apipb.DreamProposalKind_DREAM_PROPOSAL_KIND_UNSPECIFIED
	}
}

func convertDreamProposalStateToStore(state apipb.DreamProposalState) memory.DreamProposalState {
	switch state {
	case apipb.DreamProposalState_DREAM_PROPOSAL_STATE_PROPOSED:
		return memory.DreamProposalProposed
	case apipb.DreamProposalState_DREAM_PROPOSAL_STATE_STALE:
		return memory.DreamProposalStale
	case apipb.DreamProposalState_DREAM_PROPOSAL_STATE_APPLIED:
		return memory.DreamProposalApplied
	case apipb.DreamProposalState_DREAM_PROPOSAL_STATE_REJECTED:
		return memory.DreamProposalRejected
	case apipb.DreamProposalState_DREAM_PROPOSAL_STATE_FAILED:
		return memory.DreamProposalFailed
	default:
		return ""
	}
}

func convertDreamProposalStateFromStore(state memory.DreamProposalState) apipb.DreamProposalState {
	switch state {
	case memory.DreamProposalProposed:
		return apipb.DreamProposalState_DREAM_PROPOSAL_STATE_PROPOSED
	case memory.DreamProposalStale:
		return apipb.DreamProposalState_DREAM_PROPOSAL_STATE_STALE
	case memory.DreamProposalApplied:
		return apipb.DreamProposalState_DREAM_PROPOSAL_STATE_APPLIED
	case memory.DreamProposalRejected:
		return apipb.DreamProposalState_DREAM_PROPOSAL_STATE_REJECTED
	case memory.DreamProposalFailed:
		return apipb.DreamProposalState_DREAM_PROPOSAL_STATE_FAILED
	default:
		return apipb.DreamProposalState_DREAM_PROPOSAL_STATE_UNSPECIFIED
	}
}
