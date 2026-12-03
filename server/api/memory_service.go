package api

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
	"github.com/usememos/memos/core/memory/retrieval"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

// memoryDatabase returns the memory database, or Unavailable when the
// subsystem was not opened. A deployment without memory.db still serves every
// ordinary Memos endpoint.
func (s *APIService) memoryDatabase() (*memory.Database, error) {
	if s.Memory == nil {
		return nil, status.Error(codes.Unavailable, "memory subsystem is not enabled")
	}
	return s.Memory, nil
}

func (s *APIService) canSeeAllMemory(user *store.User) bool {
	return user != nil && user.Role == store.RoleAdmin
}

func (s *APIService) GetMemoryOverview(ctx context.Context, _ *apipb.GetMemoryOverviewRequest) (*apipb.MemoryOverview, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	if _, err := s.requireAuthenticatedUser(ctx); err != nil {
		return nil, err
	}
	overview, err := db.GetOverview(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read memory overview: %v", err)
	}
	return &apipb.MemoryOverview{
		SourceCount:         int32(overview.Sources),
		MemoCount:           int32(overview.Memos),
		TaskCount:           int32(overview.Tasks),
		CalendarCount:       int32(overview.Events),
		ExcludedCount:       int32(overview.Excluded),
		DeletedCount:        int32(overview.Deleted),
		ChunkCount:          int32(overview.Chunks),
		SpaceCount:          int32(overview.Spaces),
		PendingJobCount:     int32(overview.PendingJobs),
		FailedJobCount:      int32(overview.FailedJobs),
		EmbeddingCount:      int32(overview.Embeddings),
		EmbeddingCacheCount: int32(overview.CachedVectors),
		MemoryCount:         int32(overview.Memories),
		ProposedMemoryCount: int32(overview.Proposed),
	}, nil
}

func (s *APIService) ListMemorySpaces(ctx context.Context, req *apipb.ListMemorySpacesRequest) (*apipb.ListMemorySpacesResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	if _, err := s.requireAuthenticatedUser(ctx); err != nil {
		return nil, err
	}
	spaces, err := db.ListSpaces(ctx, req.IncludeArchived)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list memory spaces: %v", err)
	}
	allowed, limited := s.tokenMemorySpaces(ctx)
	response := &apipb.ListMemorySpacesResponse{MemorySpaces: make([]*apipb.MemorySpace, 0, len(spaces))}
	for _, space := range spaces {
		if limited && len(allowed) > 0 && !slices.Contains(allowed, space.UID) {
			continue
		}
		response.MemorySpaces = append(response.MemorySpaces, convertMemorySpaceFromStore(space))
	}
	return response, nil
}

func (s *APIService) CreateMemorySpace(ctx context.Context, req *apipb.CreateMemorySpaceRequest) (*apipb.MemorySpace, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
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
	if err := s.requireNoTokenSpaceLimit(ctx, "create a memory space"); err != nil {
		return nil, err
	}
	if req.MemorySpace == nil {
		return nil, status.Error(codes.InvalidArgument, "memory_space is required")
	}
	uid := strings.TrimSpace(req.MemorySpace.Uid)
	title := strings.TrimSpace(req.MemorySpace.Title)
	if uid == "" || title == "" {
		return nil, status.Error(codes.InvalidArgument, "memory space uid and title are required")
	}
	if len(uid) > 64 || len(title) > 128 {
		return nil, status.Error(codes.InvalidArgument, "memory space uid or title is too long")
	}
	space, err := db.CreateSpace(ctx, uid, title, req.MemorySpace.Description)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "failed to create memory space: %v", err)
	}
	if err := s.auditMemory(ctx, memory.AuditEntry{
		ActorKind:  memory.ActorUser,
		ActorID:    userIDString(user),
		Interface:  s.memoryInterface(ctx),
		Action:     "space.created",
		TargetKind: "space",
		TargetID:   space.UID,
		AfterHash:  space.UID,
		Detail:     map[string]any{"uid": space.UID, "title": space.Name},
	}); err != nil {
		return nil, err
	}
	return convertMemorySpaceFromStore(space), nil
}

func (s *APIService) UpdateMemorySpace(ctx context.Context, req *apipb.UpdateMemorySpaceRequest) (*apipb.MemorySpace, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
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
	if req.MemorySpace == nil || req.MemorySpace.Uid == "" {
		return nil, status.Error(codes.InvalidArgument, "memory_space.uid is required")
	}
	if err := s.requireTokenSpace(ctx, req.MemorySpace.Uid); err != nil {
		return nil, err
	}
	space, err := db.GetSpace(ctx, req.MemorySpace.Uid)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get memory space: %v", err)
	}
	if space == nil {
		return nil, status.Error(codes.NotFound, "memory space not found")
	}
	before := space.Name
	fields := updateMaskFields(req.UpdateMask)
	if len(fields) == 0 {
		fields = []string{"title", "description", "archived"}
	}
	for _, field := range fields {
		switch field {
		case "title":
			if title := strings.TrimSpace(req.MemorySpace.Title); title != "" {
				space.Name = title
			}
		case "description":
			space.Description = req.MemorySpace.Description
		case "archived":
			space.Archived = req.MemorySpace.Archived
		default:
			return nil, status.Errorf(codes.InvalidArgument, "unsupported update mask field %q", field)
		}
	}
	if err := db.UpdateSpace(ctx, space); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to update memory space: %v", err)
	}
	if err := s.auditMemory(ctx, memory.AuditEntry{
		ActorKind:  memory.ActorUser,
		ActorID:    userIDString(user),
		Interface:  s.memoryInterface(ctx),
		Action:     "space.updated",
		TargetKind: "space",
		TargetID:   space.UID,
		BeforeHash: before,
		AfterHash:  space.Name,
		Detail:     map[string]any{"uid": space.UID, "fields": fields},
	}); err != nil {
		return nil, err
	}
	return convertMemorySpaceFromStore(space), nil
}

func (s *APIService) ListMemorySources(ctx context.Context, req *apipb.ListMemorySourcesRequest) (*apipb.ListMemorySourcesResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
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
	pageToken := &apipb.PageToken{}
	if req.PageToken != "" {
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
	}
	offset := int(pageToken.Offset)
	find := memory.FindSources{Limit: &limit, Offset: &offset}
	if req.Kind != apipb.MemorySourceKind_MEMORY_SOURCE_KIND_UNSPECIFIED {
		kind := convertMemorySourceKindToStore(req.Kind)
		find.Kind = &kind
	}
	if req.Status != apipb.MemorySourceStatus_MEMORY_SOURCE_STATUS_UNSPECIFIED {
		sourceStatus := convertMemorySourceStatusToStore(req.Status)
		find.Status = &sourceStatus
	}
	spaceUID, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	if spaceUID != "" {
		find.SpaceUID = &spaceUID
	}
	if !s.canSeeAllMemory(user) {
		find.CreatorID = &user.ID
	}
	sources, err := db.ListSources(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list memory sources: %v", err)
	}
	response := &apipb.ListMemorySourcesResponse{MemorySources: make([]*apipb.MemorySource, 0, len(sources))}
	for _, source := range sources {
		response.MemorySources = append(response.MemorySources, convertMemorySourceFromStore(source))
	}
	if len(sources) == limit {
		next, err := getPageToken(limit, offset+len(sources))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = next
	}
	return response, nil
}

func (s *APIService) GetMemorySource(ctx context.Context, req *apipb.GetMemorySourceRequest) (*apipb.MemorySourceInspection, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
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
	kind := convertMemorySourceKindToStore(req.Kind)
	if kind == "" || req.Uid == "" {
		return nil, status.Error(codes.InvalidArgument, "kind and uid are required")
	}
	source, err := db.GetSource(ctx, kind, req.Uid)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get memory source: %v", err)
	}
	if source == nil {
		return nil, status.Error(codes.NotFound, "memory source not found")
	}
	if !s.canSeeAllMemory(user) && source.CreatorID != user.ID {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if err := s.requireTokenSpace(ctx, source.SpaceUID); err != nil {
		return nil, err
	}
	chunks, err := db.CountSourceChunks(ctx, source.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count source chunks: %v", err)
	}
	versions, err := db.CountSourceVersions(ctx, source.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count source versions: %v", err)
	}
	jobs, err := db.CountPendingJobs(ctx, source.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count pending jobs: %v", err)
	}
	embeddings, err := db.CountSourceEmbeddings(ctx, source.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count source embeddings: %v", err)
	}
	memories, err := db.CountSourceMemories(ctx, source.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count source memories: %v", err)
	}
	detected := 0
	for _, detection := range source.Detections {
		detected += detection.Count
	}
	stored := "NONE"
	if chunks > 0 {
		stored = "SANITIZED"
	}
	exposure := source.ExternalExposure
	if exposure == "" {
		exposure = "NONE"
	}
	return &apipb.MemorySourceInspection{
		Source:             convertMemorySourceFromStore(source),
		ChunkCount:         int32(chunks),
		VersionCount:       int32(versions),
		DetectedFields:     int32(detected),
		StoredAiText:       stored,
		ExternalAiExposure: exposure,
		DerivedMemories:    int32(memories),
		PendingJobs:        int32(jobs),
		EmbeddingCount:     int32(embeddings),
	}, nil
}

func (s *APIService) UpdateMemorySourceControls(ctx context.Context, req *apipb.UpdateMemorySourceControlsRequest) (*apipb.MemorySource, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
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
	kind := convertMemorySourceKindToStore(req.Kind)
	if kind == "" || req.Uid == "" {
		return nil, status.Error(codes.InvalidArgument, "kind and uid are required")
	}
	existing, err := db.GetSource(ctx, kind, req.Uid)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read memory source: %v", err)
	}
	if existing == nil {
		return nil, status.Error(codes.NotFound, "memory source not found")
	}
	if err := s.requireTokenSpace(ctx, existing.SpaceUID); err != nil {
		return nil, err
	}
	var targetSpace *string
	if req.Space != nil {
		resolved, resolveErr := s.resolveTokenSpace(ctx, *req.Space)
		if resolveErr != nil {
			return nil, resolveErr
		}
		targetSpace = &resolved
	}
	controls := memory.SourceControls{
		IncludeInMemory: req.IncludeInMemory,
		AllowDreaming:   req.AllowDreaming,
		SpaceUID:        targetSpace,
	}
	source, err := db.UpdateSourceControls(ctx, kind, req.Uid, controls, memory.AuditEntry{
		ActorKind: memory.ActorUser,
		ActorID:   userIDString(user),
		Interface: s.memoryInterface(ctx),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to update source controls: %v", err)
	}
	return convertMemorySourceFromStore(source), nil
}

func (s *APIService) ListMemoryJobs(ctx context.Context, req *apipb.ListMemoryJobsRequest) (*apipb.ListMemoryJobsResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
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
	pageToken := &apipb.PageToken{}
	if req.PageToken != "" {
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
	}
	offset := int(pageToken.Offset)
	find := memory.FindJobs{Limit: &limit, Offset: &offset}
	if req.Kind != apipb.MemoryJobKind_MEMORY_JOB_KIND_UNSPECIFIED {
		kind := convertMemoryJobKindToStore(req.Kind)
		find.Kind = &kind
	}
	if req.State != apipb.MemoryJobState_MEMORY_JOB_STATE_UNSPECIFIED {
		state := convertMemoryJobStateToStore(req.State)
		find.State = &state
	}
	jobs, err := db.ListJobs(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list memory jobs: %v", err)
	}
	response := &apipb.ListMemoryJobsResponse{MemoryJobs: make([]*apipb.MemoryJob, 0, len(jobs))}
	for _, job := range jobs {
		if !s.canSeeAllMemory(user) && !s.ownsJobSource(ctx, db, job, user.ID) {
			continue
		}
		if !s.jobInTokenSpace(ctx, db, job) {
			continue
		}
		response.MemoryJobs = append(response.MemoryJobs, convertMemoryJobFromStore(ctx, db, job))
	}
	if len(jobs) == limit {
		next, err := getPageToken(limit, offset+len(jobs))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = next
	}
	return response, nil
}

func (s *APIService) RetryMemoryJob(ctx context.Context, req *apipb.RetryMemoryJobRequest) (*apipb.MemoryJob, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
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
	if req.Uid == "" {
		return nil, status.Error(codes.InvalidArgument, "uid is required")
	}
	existing, err := db.GetJobByUID(ctx, req.Uid)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get memory job: %v", err)
	}
	if existing == nil {
		return nil, status.Error(codes.NotFound, "memory job not found")
	}
	if !s.canSeeAllMemory(user) && !s.ownsJobSource(ctx, db, existing, user.ID) {
		return nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	job, err := db.RetryJob(ctx, existing.ID)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "failed to retry memory job: %v", err)
	}
	if err := s.auditMemory(ctx, memory.AuditEntry{
		ActorKind:  memory.ActorUser,
		ActorID:    userIDString(user),
		Interface:  s.memoryInterface(ctx),
		Action:     "job.retried",
		TargetKind: "job",
		TargetID:   job.UID,
		Detail:     map[string]any{"kind": string(job.Kind)},
	}); err != nil {
		return nil, err
	}
	return convertMemoryJobFromStore(ctx, db, job), nil
}

func (s *APIService) ListMemoryAuditEvents(ctx context.Context, req *apipb.ListMemoryAuditEventsRequest) (*apipb.ListMemoryAuditEventsResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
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
	pageToken := &apipb.PageToken{}
	if req.PageToken != "" {
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
	}
	offset := int(pageToken.Offset)
	find := memory.FindAudit{Limit: &limit, Offset: &offset}
	if req.TargetKind != "" {
		find.TargetKind = &req.TargetKind
	}
	if req.TargetId != "" {
		find.TargetID = &req.TargetId
	}
	if req.Action != "" {
		find.Action = &req.Action
	}
	events, err := db.ListAudit(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list memory audit events: %v", err)
	}
	response := &apipb.ListMemoryAuditEventsResponse{AuditEvents: make([]*apipb.MemoryAuditEvent, 0, len(events))}
	for _, event := range events {
		if !s.canSeeAllMemory(user) && !s.ownsAuditEvent(ctx, db, event, user.ID) {
			continue
		}
		response.AuditEvents = append(response.AuditEvents, convertMemoryAuditEventFromStore(event))
	}
	if len(events) == limit {
		next, err := getPageToken(limit, offset+len(events))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = next
	}
	return response, nil
}

func (s *APIService) ReconcileMemorySources(ctx context.Context, _ *apipb.ReconcileMemorySourcesRequest) (*apipb.ReconcileMemorySourcesResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
		return nil, err
	}
	if _, err := s.memoryDatabase(); err != nil {
		return nil, err
	}
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if !s.canSeeAllMemory(user) {
		return nil, status.Error(codes.PermissionDenied, "only an administrator can run a full reconcile")
	}
	if s.MemoryReconciler == nil {
		return nil, status.Error(codes.Unavailable, "memory reconciler is not enabled")
	}
	result, err := s.MemoryReconciler.ReconcileAll(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to reconcile memory sources: %v", err)
	}
	if err := s.auditMemory(ctx, memory.AuditEntry{
		ActorKind:  memory.ActorUser,
		ActorID:    userIDString(user),
		Interface:  s.memoryInterface(ctx),
		Action:     "sources.reconciled",
		TargetKind: "memory",
		TargetID:   "all",
		Detail: map[string]any{
			"projected": result.Projected,
			"changed":   result.Changed,
			"deleted":   result.Deleted,
			"failed":    result.Failed,
			"repaired":  result.Repaired,
		},
	}); err != nil {
		return nil, err
	}
	return &apipb.ReconcileMemorySourcesResponse{
		ProjectedCount: int32(result.Projected),
		ChangedCount:   int32(result.Changed),
		DeletedCount:   int32(result.Deleted),
		FailedCount:    int32(result.Failed),
	}, nil
}

// auditMemory appends an audit entry for a transport-level action. Failures are
// returned because an audited action must not silently lose its record.
func (s *APIService) auditMemory(ctx context.Context, entry memory.AuditEntry) error {
	if s.Memory == nil {
		return nil
	}
	if _, err := s.Memory.AppendAudit(ctx, entry); err != nil {
		return status.Errorf(codes.Internal, "failed to record memory audit event: %v", err)
	}
	return nil
}

// jobInTokenSpace hides processing rows whose source lives in a space the
// token was not granted. A space-limited token must not learn about work in
// other spaces even when the same person owns it.
func (s *APIService) jobInTokenSpace(ctx context.Context, db *memory.Database, job *memory.Job) bool {
	allowed, isToken := s.tokenMemorySpaces(ctx)
	if !isToken || len(allowed) == 0 {
		return true
	}
	if job.SourceID == nil {
		return false
	}
	source, err := db.GetSourceByID(ctx, *job.SourceID)
	if err != nil || source == nil {
		return false
	}
	return slices.Contains(allowed, source.SpaceUID)
}

func (s *APIService) ownsJobSource(ctx context.Context, db *memory.Database, job *memory.Job, userID int32) bool {
	if job.SourceID == nil {
		return false
	}
	source, err := db.GetSourceByID(ctx, *job.SourceID)
	if err != nil || source == nil {
		return false
	}
	return source.CreatorID == userID
}

func (s *APIService) ownsAuditEvent(ctx context.Context, db *memory.Database, event *memory.AuditEvent, userID int32) bool {
	if event.ActorID == userIDString(&store.User{ID: userID}) {
		return true
	}
	if event.TargetKind != "source" {
		return false
	}
	kind, uid, ok := strings.Cut(event.TargetID, "/")
	if !ok {
		return false
	}
	source, err := db.GetSource(ctx, memory.SourceKind(kind), uid)
	return err == nil && source != nil && source.CreatorID == userID
}

func userIDString(user *store.User) string {
	if user == nil {
		return ""
	}
	return formatUserID(user.ID)
}

func formatUserID(id int32) string {
	return "users/" + itoa(int32(id))
}

func itoa(value int32) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 10)
	negative := value < 0
	if negative {
		value = -value
	}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	if negative {
		return "-" + string(digits)
	}
	return string(digits)
}

func updateMaskFields(mask string) []string {
	if mask == "" {
		return nil
	}
	fields := make([]string, 0, 3)
	for _, field := range strings.Split(mask, ",") {
		if trimmed := strings.TrimSpace(field); trimmed != "" {
			fields = append(fields, trimmed)
		}
	}
	return fields
}

// maskIncludes reports whether a field is part of an update. An empty mask
// means the caller sends the full configuration.
func maskIncludes(fields []string, field string) bool {
	if len(fields) == 0 {
		return true
	}
	for _, candidate := range fields {
		if candidate == field {
			return true
		}
	}
	return false
}

// projectMemoryBestEffort schedules a projection after a write. It runs off the
// request path with a bounded timeout, never returns an error, and drops work
// rather than delaying the user. The periodic reconciler is the safety net.
func (s *APIService) projectMemoryBestEffort(kind memory.SourceKind, uid string) {
	if s.MemoryReconciler == nil || uid == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.memoryProjectionSem.Acquire(ctx, 1); err != nil {
			return
		}
		defer s.memoryProjectionSem.Release(1)
		var err error
		switch kind {
		case memory.SourceKindMemo:
			err = s.MemoryReconciler.Memo(ctx, uid)
		case memory.SourceKindTask:
			err = s.MemoryReconciler.Task(ctx, uid)
		case memory.SourceKindCalendar:
			err = s.MemoryReconciler.CalendarEvent(ctx, uid)
		}
		if err != nil {
			slog.Warn("failed to project source into memory", slog.String("kind", string(kind)), slog.String("uid", uid), slog.String("error", err.Error()))
		}
	}()
}

func convertMemorySpaceFromStore(space *memory.Space) *apipb.MemorySpace {
	return &apipb.MemorySpace{
		Uid:         space.UID,
		Title:       space.Name,
		Description: space.Description,
		Archived:    space.Archived,
		CreateTime:  timestamppb.New(time.Unix(space.CreatedTs, 0)),
		UpdateTime:  timestamppb.New(time.Unix(space.UpdatedTs, 0)),
	}
}

func convertMemorySourceKindToStore(kind apipb.MemorySourceKind) memory.SourceKind {
	switch kind {
	case apipb.MemorySourceKind_MEMORY_SOURCE_KIND_MEMO:
		return memory.SourceKindMemo
	case apipb.MemorySourceKind_MEMORY_SOURCE_KIND_TASK:
		return memory.SourceKindTask
	case apipb.MemorySourceKind_MEMORY_SOURCE_KIND_CALENDAR:
		return memory.SourceKindCalendar
	case apipb.MemorySourceKind_MEMORY_SOURCE_KIND_EXTERNAL:
		return memory.SourceKindExternal
	default:
		return ""
	}
}

func convertMemorySourceKindFromStore(kind memory.SourceKind) apipb.MemorySourceKind {
	switch kind {
	case memory.SourceKindMemo:
		return apipb.MemorySourceKind_MEMORY_SOURCE_KIND_MEMO
	case memory.SourceKindTask:
		return apipb.MemorySourceKind_MEMORY_SOURCE_KIND_TASK
	case memory.SourceKindCalendar:
		return apipb.MemorySourceKind_MEMORY_SOURCE_KIND_CALENDAR
	case memory.SourceKindExternal:
		return apipb.MemorySourceKind_MEMORY_SOURCE_KIND_EXTERNAL
	default:
		return apipb.MemorySourceKind_MEMORY_SOURCE_KIND_UNSPECIFIED
	}
}

func convertMemorySourceStatusToStore(status apipb.MemorySourceStatus) memory.SourceStatus {
	switch status {
	case apipb.MemorySourceStatus_MEMORY_SOURCE_STATUS_ACTIVE:
		return memory.SourceStatusActive
	case apipb.MemorySourceStatus_MEMORY_SOURCE_STATUS_EXCLUDED:
		return memory.SourceStatusExcluded
	case apipb.MemorySourceStatus_MEMORY_SOURCE_STATUS_DELETED:
		return memory.SourceStatusDeleted
	default:
		return ""
	}
}

func convertMemorySourceStatusFromStore(status memory.SourceStatus) apipb.MemorySourceStatus {
	switch status {
	case memory.SourceStatusActive:
		return apipb.MemorySourceStatus_MEMORY_SOURCE_STATUS_ACTIVE
	case memory.SourceStatusExcluded:
		return apipb.MemorySourceStatus_MEMORY_SOURCE_STATUS_EXCLUDED
	case memory.SourceStatusDeleted:
		return apipb.MemorySourceStatus_MEMORY_SOURCE_STATUS_DELETED
	default:
		return apipb.MemorySourceStatus_MEMORY_SOURCE_STATUS_UNSPECIFIED
	}
}

func convertMemorySourceFromStore(source *memory.Source) *apipb.MemorySource {
	detections := make([]*apipb.MemoryDetection, 0, len(source.Detections))
	for _, detection := range source.Detections {
		detections = append(detections, &apipb.MemoryDetection{Kind: detection.Kind, Count: int32(detection.Count)})
	}
	message := &apipb.MemorySource{
		Kind:            convertMemorySourceKindFromStore(source.Kind),
		Uid:             source.SourceUID,
		Space:           source.SpaceUID,
		Creator:         formatUserID(source.CreatorID),
		ObservedVersion: source.ObservedVersion,
		OriginalHash:    source.OriginalHash,
		SanitizedHash:   source.SanitizedHash,
		Detections:      detections,
		IncludeInMemory: source.IncludeInMemory,
		AllowDreaming:   source.AllowDreaming,
		Status:          convertMemorySourceStatusFromStore(source.Status),
		CreateTime:      timestamppb.New(time.Unix(source.CreatedTs, 0)),
		UpdateTime:      timestamppb.New(time.Unix(source.UpdatedTs, 0)),
	}
	if source.LastIndexedTs > 0 {
		message.LastIndexedTime = timestamppb.New(time.Unix(source.LastIndexedTs, 0))
	}
	return message
}

func convertMemoryJobKindToStore(kind apipb.MemoryJobKind) memory.JobKind {
	switch kind {
	case apipb.MemoryJobKind_MEMORY_JOB_KIND_EMBED:
		return memory.JobKindEmbed
	case apipb.MemoryJobKind_MEMORY_JOB_KIND_EXTRACT:
		return memory.JobKindExtract
	case apipb.MemoryJobKind_MEMORY_JOB_KIND_DREAM:
		return memory.JobKindDream
	case apipb.MemoryJobKind_MEMORY_JOB_KIND_REINDEX:
		return memory.JobKindReindex
	default:
		return ""
	}
}

func convertMemoryJobKindFromStore(kind memory.JobKind) apipb.MemoryJobKind {
	switch kind {
	case memory.JobKindEmbed:
		return apipb.MemoryJobKind_MEMORY_JOB_KIND_EMBED
	case memory.JobKindExtract:
		return apipb.MemoryJobKind_MEMORY_JOB_KIND_EXTRACT
	case memory.JobKindDream:
		return apipb.MemoryJobKind_MEMORY_JOB_KIND_DREAM
	case memory.JobKindReindex:
		return apipb.MemoryJobKind_MEMORY_JOB_KIND_REINDEX
	default:
		return apipb.MemoryJobKind_MEMORY_JOB_KIND_UNSPECIFIED
	}
}

func convertMemoryJobStateToStore(state apipb.MemoryJobState) memory.JobState {
	switch state {
	case apipb.MemoryJobState_MEMORY_JOB_STATE_QUEUED:
		return memory.JobStateQueued
	case apipb.MemoryJobState_MEMORY_JOB_STATE_RUNNING:
		return memory.JobStateRunning
	case apipb.MemoryJobState_MEMORY_JOB_STATE_RETRY_WAIT:
		return memory.JobStateRetryWait
	case apipb.MemoryJobState_MEMORY_JOB_STATE_DONE:
		return memory.JobStateDone
	case apipb.MemoryJobState_MEMORY_JOB_STATE_FAILED:
		return memory.JobStateFailed
	case apipb.MemoryJobState_MEMORY_JOB_STATE_SUPERSEDED:
		return memory.JobStateSuperseded
	case apipb.MemoryJobState_MEMORY_JOB_STATE_CANCELLED:
		return memory.JobStateCancelled
	default:
		return ""
	}
}

func convertMemoryJobStateFromStore(state memory.JobState) apipb.MemoryJobState {
	switch state {
	case memory.JobStateQueued:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_QUEUED
	case memory.JobStateRunning:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_RUNNING
	case memory.JobStateRetryWait:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_RETRY_WAIT
	case memory.JobStateDone:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_DONE
	case memory.JobStateFailed:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_FAILED
	case memory.JobStateSuperseded:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_SUPERSEDED
	case memory.JobStateCancelled:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_CANCELLED
	case memory.JobStateCompletedWithErrors:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_COMPLETED_WITH_ERRORS
	default:
		return apipb.MemoryJobState_MEMORY_JOB_STATE_UNSPECIFIED
	}
}

func convertMemoryJobFromStore(ctx context.Context, db *memory.Database, job *memory.Job) *apipb.MemoryJob {
	message := &apipb.MemoryJob{
		Uid:           job.UID,
		Kind:          convertMemoryJobKindFromStore(job.Kind),
		SourceVersion: job.SourceVersion,
		State:         convertMemoryJobStateFromStore(job.State),
		Attempts:      int32(job.Attempts),
		ErrorCode:     job.ErrorCode,
		ErrorMessage:  job.ErrorMessage,
		CreateTime:    timestamppb.New(time.Unix(job.CreatedTs, 0)),
		UpdateTime:    timestamppb.New(time.Unix(job.UpdatedTs, 0)),
	}
	if job.NextRunTs > 0 {
		message.NextRunTime = timestamppb.New(time.Unix(job.NextRunTs, 0))
	}
	if job.SourceID != nil {
		if source, err := db.GetSourceByID(ctx, *job.SourceID); err == nil && source != nil {
			message.SourceKind = convertMemorySourceKindFromStore(source.Kind)
			message.SourceUid = source.SourceUID
		}
	}
	return message
}

func convertMemoryAuditEventFromStore(event *memory.AuditEvent) *apipb.MemoryAuditEvent {
	return &apipb.MemoryAuditEvent{
		Id:            event.ID,
		EventTime:     timestamppb.New(time.Unix(event.Ts, 0)),
		ActorKind:     event.ActorKind,
		ActorId:       event.ActorID,
		Interface:     event.Interface,
		Action:        event.Action,
		TargetKind:    event.TargetKind,
		TargetId:      event.TargetID,
		BeforeHash:    event.BeforeHash,
		AfterHash:     event.AfterHash,
		Detail:        event.Detail,
		CorrelationId: event.CorrelationID,
	}
}

// ListMemoryProviderConfigs lists the independently configurable AI roles.
func (s *APIService) ListMemoryProviderConfigs(ctx context.Context, _ *apipb.ListMemoryProviderConfigsRequest) (*apipb.ListMemoryProviderConfigsResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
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
	// Provider settings describe instance-wide infrastructure: an endpoint a
	// regular member has no reason to know, and a credential variable name.
	if !s.canSeeAllMemory(user) {
		return nil, status.Error(codes.PermissionDenied, "only an administrator can read provider settings")
	}
	configs, err := db.ListProviderConfigs(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list provider configs: %v", err)
	}
	statuses, err := db.ListProviderStatuses(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list provider statuses: %v", err)
	}
	byKind := make(map[memory.ProviderKind]*memory.ProviderStatus, len(statuses))
	for _, providerStatus := range statuses {
		byKind[providerStatus.Kind] = providerStatus
	}
	response := &apipb.ListMemoryProviderConfigsResponse{
		ProviderConfigs: make([]*apipb.MemoryProviderConfig, 0, len(configs)),
	}
	for _, config := range configs {
		response.ProviderConfigs = append(response.ProviderConfigs, convertMemoryProviderConfigFromStore(ctx, db, config, byKind[config.Kind]))
	}
	return response, nil
}

// GetMemoryProviderConfig returns one provider role.
func (s *APIService) GetMemoryProviderConfig(ctx context.Context, req *apipb.GetMemoryProviderConfigRequest) (*apipb.MemoryProviderConfig, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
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
		return nil, status.Error(codes.PermissionDenied, "only an administrator can read provider settings")
	}
	kind, err := parseProviderKind(req.Kind)
	if err != nil {
		return nil, err
	}
	config, err := db.GetProviderConfig(ctx, kind)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get provider config: %v", err)
	}
	if config == nil {
		return nil, status.Error(codes.NotFound, "provider config not found")
	}
	statuses, err := db.ListProviderStatuses(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read provider status: %v", err)
	}
	var status *memory.ProviderStatus
	for _, candidate := range statuses {
		if candidate.Kind == kind {
			status = candidate
		}
	}
	return convertMemoryProviderConfigFromStore(ctx, db, config, status), nil
}

// UpdateMemoryProviderConfig saves one role's non-secret settings.
func (s *APIService) UpdateMemoryProviderConfig(ctx context.Context, req *apipb.UpdateMemoryProviderConfigRequest) (*apipb.MemoryProviderConfig, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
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
		return nil, status.Error(codes.PermissionDenied, "only an administrator can change provider settings")
	}
	if req.ProviderConfig == nil {
		return nil, status.Error(codes.InvalidArgument, "provider_config is required")
	}
	kind, err := parseProviderKind(req.ProviderConfig.Kind)
	if err != nil {
		return nil, err
	}
	existing, err := db.GetProviderConfig(ctx, kind)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read provider config: %v", err)
	}
	if existing == nil {
		return nil, status.Error(codes.NotFound, "provider config not found")
	}
	updated := *existing
	fields := updateMaskFields(req.UpdateMask)
	audit := memory.AuditEntry{
		ActorKind: memory.ActorUser,
		ActorID:   userIDString(user),
		Interface: s.memoryInterface(ctx),
	}
	applyProviderConfigFields(&updated, req.ProviderConfig, fields)
	// Reject an invalid form before touching the credential: otherwise a
	// failed save would still replace the key the running provider uses.
	if err := memory.ValidateProviderConfig(updated); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "failed to update provider config: %v", err)
	}
	// Save the credential before enabling or reconfiguring the role: workers
	// start as soon as the configuration commits and must find it in place.
	if maskIncludes(fields, "api_key") && strings.TrimSpace(req.ProviderConfig.ApiKey) != "" {
		if err := db.SetProviderSecret(ctx, kind, req.ProviderConfig.ApiKey, audit); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "failed to save the credential: %v", err)
		}
	} else if maskIncludes(fields, "clear_api_key") && req.ProviderConfig.ClearApiKey {
		if err := db.ClearProviderSecret(ctx, kind, audit); err != nil {
			return nil, status.Errorf(codes.Internal, "failed to remove the credential: %v", err)
		}
	}
	if _, err := db.UpdateProviderConfig(ctx, updated, audit); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "failed to update provider config: %v", err)
	}
	saved, err := db.GetProviderConfig(ctx, kind)
	if err != nil || saved == nil {
		return nil, status.Errorf(codes.Internal, "failed to read back provider config: %v", err)
	}
	statuses, err := db.ListProviderStatuses(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read provider status: %v", err)
	}
	var status *memory.ProviderStatus
	for _, candidate := range statuses {
		if candidate.Kind == kind {
			status = candidate
		}
	}
	return convertMemoryProviderConfigFromStore(ctx, db, saved, status), nil
}

// TestMemoryProvider proves a configuration with one small request.
func (s *APIService) TestMemoryProvider(ctx context.Context, req *apipb.TestMemoryProviderRequest) (*apipb.MemoryProviderTestResult, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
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
		return nil, status.Error(codes.PermissionDenied, "only an administrator can test provider settings")
	}
	kind, err := parseProviderKind(req.Kind)
	if err != nil {
		return nil, err
	}
	gateway, err := db.BuildGateway(ctx, kind)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "provider is not usable: %v", err)
	}
	if gateway == nil {
		return nil, status.Error(codes.FailedPrecondition, "provider is disabled or not configured")
	}
	started := time.Now()
	result := &apipb.MemoryProviderTestResult{}
	if kind == memory.ProviderKindEmbedding {
		embedded, err := gateway.Embed(ctx, []string{"memory provider connectivity check"})
		result.LatencyMs = time.Since(started).Milliseconds()
		if err != nil {
			return s.providerTestFailure(ctx, db, user, kind, err, result)
		}
		result.Ok = true
		if len(embedded.Vectors) == 1 {
			result.Dimensions = int32(len(embedded.Vectors[0]))
		}
		result.InputUnits = int32(embedded.InputUnits)
	} else {
		completion, err := gateway.Complete(ctx, provider.CompletionRequest{
			Prompt:          "Reply with the single word ok.",
			MaxOutputTokens: 8,
		})
		result.LatencyMs = time.Since(started).Milliseconds()
		if err != nil {
			return s.providerTestFailure(ctx, db, user, kind, err, result)
		}
		if strings.TrimSpace(completion.Text) == "" {
			return s.providerTestFailure(ctx, db, user, kind,
				&provider.Error{Code: provider.CodeInvalidResponse, Message: "provider returned an empty answer"}, result)
		}
		result.Ok = true
		result.InputUnits = int32(completion.InputUnits)
	}
	if err := s.auditMemory(ctx, memory.AuditEntry{
		ActorKind:  memory.ActorUser,
		ActorID:    userIDString(user),
		Interface:  s.memoryInterface(ctx),
		Action:     "provider.tested",
		TargetKind: "provider",
		TargetID:   string(kind),
		Detail:     map[string]any{"ok": true, "latency_ms": result.LatencyMs},
	}); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *APIService) providerTestFailure(ctx context.Context, db *memory.Database, user *store.User, kind memory.ProviderKind, err error, result *apipb.MemoryProviderTestResult) (*apipb.MemoryProviderTestResult, error) {
	classified := provider.AsError(err)
	if classified == nil {
		classified = &provider.Error{Code: provider.CodeUnknown, Message: "provider test failed"}
	}
	result.Ok = false
	result.ErrorCode = string(classified.Code)
	result.ErrorMessage = classified.SafeMessage()
	_ = s.auditMemory(ctx, memory.AuditEntry{
		ActorKind:  memory.ActorUser,
		ActorID:    userIDString(user),
		Interface:  s.memoryInterface(ctx),
		Action:     "provider.tested",
		TargetKind: "provider",
		TargetID:   string(kind),
		Detail:     map[string]any{"ok": false, "error_code": string(classified.Code)},
	})
	return result, nil
}

func parseProviderKind(value string) (memory.ProviderKind, error) {
	kind := memory.ProviderKind(strings.TrimSpace(value))
	if !kind.IsValid() {
		return "", status.Errorf(codes.InvalidArgument, "unknown provider kind %q", value)
	}
	return kind, nil
}

// applyProviderConfigFields copies editable fields. With an empty mask every
// editable field is replaced, which is what a full settings form sends.
func applyProviderConfigFields(target *memory.ProviderConfig, source *apipb.MemoryProviderConfig, fields []string) {
	if len(fields) == 0 {
		fields = []string{"provider", "base_url", "model", "dimensions", "credential_env",
			"max_concurrency", "requests_per_minute", "batch_size", "timeout_seconds",
			"max_retries", "worker_count", "enabled"}
	}
	for _, field := range fields {
		switch field {
		case "provider":
			target.Provider = strings.TrimSpace(source.Provider)
		case "base_url":
			target.BaseURL = strings.TrimSpace(source.BaseUrl)
		case "model":
			target.Model = strings.TrimSpace(source.Model)
		case "dimensions":
			target.Dimensions = int(source.Dimensions)
		case "credential_env":
			target.CredentialEnv = strings.TrimSpace(source.CredentialEnv)
		case "max_concurrency":
			target.MaxConcurrency = int(source.MaxConcurrency)
		case "requests_per_minute":
			target.RequestsPerMinute = int(source.RequestsPerMinute)
		case "batch_size":
			target.BatchSize = int(source.BatchSize)
		case "timeout_seconds":
			target.TimeoutSeconds = int(source.TimeoutSeconds)
		case "max_retries":
			target.MaxRetries = int(source.MaxRetries)
		case "worker_count":
			target.WorkerCount = int(source.WorkerCount)
		case "enabled":
			target.Enabled = source.Enabled
		}
	}
}

func convertMemoryProviderConfigFromStore(ctx context.Context, db *memory.Database, config *memory.ProviderConfig, status *memory.ProviderStatus) *apipb.MemoryProviderConfig {
	credentialSource, err := db.CredentialSource(ctx, config.Kind)
	if err != nil {
		// The role is still readable; the interface will simply not claim a
		// credential it could not check.
		credentialSource = memory.CredentialSourceNone
	}
	return &apipb.MemoryProviderConfig{
		Kind:              string(config.Kind),
		Provider:          config.Provider,
		BaseUrl:           config.BaseURL,
		Model:             config.Model,
		Dimensions:        int32(config.Dimensions),
		CredentialEnv:     config.CredentialEnv,
		CredentialSet:     credentialSource != memory.CredentialSourceNone,
		MaxConcurrency:    int32(config.MaxConcurrency),
		RequestsPerMinute: int32(config.RequestsPerMinute),
		BatchSize:         int32(config.BatchSize),
		TimeoutSeconds:    int32(config.TimeoutSeconds),
		MaxRetries:        int32(config.MaxRetries),
		WorkerCount:       int32(config.WorkerCount),
		Enabled:           config.Enabled,
		Generation:        config.Generation,
		Status:            convertMemoryProviderStatusFromStore(status),
		CredentialSource:  credentialSource,
	}
}

func convertMemoryProviderStatusFromStore(status *memory.ProviderStatus) *apipb.MemoryProviderStatus {
	if status == nil {
		return nil
	}
	message := &apipb.MemoryProviderStatus{
		Healthy:             status.Healthy,
		ConsecutiveFailures: int32(status.ConsecutiveFailures),
		LastErrorCode:       status.LastErrorCode,
		LastErrorMessage:    status.LastErrorMessage,
	}
	if status.LastSuccessTs > 0 {
		message.LastSuccessTime = timestamppb.New(time.Unix(status.LastSuccessTs, 0))
	}
	if status.LastErrorTs > 0 {
		message.LastErrorTime = timestamppb.New(time.Unix(status.LastErrorTs, 0))
	}
	return message
}

// SearchMemory runs a hybrid search over sanitized chunks. A user only sees
// their own sources; an administrator may search everything. The vector
// ranking is optional: without an embedding provider the exact and full-text
// rankings still answer.
func (s *APIService) SearchMemory(ctx context.Context, req *apipb.SearchMemoryRequest) (*apipb.SearchMemoryResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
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
	query := strings.TrimSpace(req.Query)
	if query == "" {
		return nil, status.Error(codes.InvalidArgument, "query is required")
	}
	if len(query) > 2048 {
		return nil, status.Error(codes.InvalidArgument, "query is too long")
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
	request := retrieval.Request{
		Query:  query,
		Limit:  limit,
		Offset: offset,
	}
	for _, kind := range req.Kinds {
		if kind == apipb.MemorySourceKind_MEMORY_SOURCE_KIND_UNSPECIFIED {
			continue
		}
		request.Kinds = append(request.Kinds, convertMemorySourceKindToStore(kind))
	}
	requestedSpace, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	if requestedSpace != "" {
		space, err := db.GetSpace(ctx, requestedSpace)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to read memory space: %v", err)
		}
		if space == nil {
			return nil, status.Error(codes.NotFound, "memory space not found")
		}
		request.SpaceUID = requestedSpace
	}
	if !s.canSeeAllMemory(user) {
		creatorID := user.ID
		request.CreatorID = &creatorID
	}
	var result memory.RecallResult
	engineFailed := false
	if s.MemoryEngine != nil {
		result, err = s.MemoryEngine.Recall(ctx, memory.RecallRequest{
			Query:     request.Query,
			SpaceUID:  request.SpaceUID,
			Kinds:     request.Kinds,
			CreatorID: request.CreatorID,
			Limit:     request.Limit,
			Offset:    request.Offset,
		})
		if err != nil {
			// An external engine is an accelerator, never the only copy. A failed
			// call degrades to the local index and reports no embedding signal.
			slog.Warn("memory engine recall failed; using the local index", slog.String("engine", s.MemoryEngine.Name()), slog.String("error", err.Error()))
			engineFailed = true
			result = memory.RecallResult{}
		}
	}
	if s.MemoryEngine == nil || engineFailed {
		gateway, gatewayErr := db.BuildGateway(ctx, memory.ProviderKindEmbedding)
		if gatewayErr != nil {
			// A broken provider must not break search; only the vector signal is
			// lost, and the reason is reported.
			slog.Warn("memory search could not build the embedding gateway", slog.String("error", gatewayErr.Error()))
			gateway = nil
		}
		local, searchErr := retrieval.New(db, gateway).Search(ctx, request)
		if searchErr != nil {
			return nil, status.Errorf(codes.Internal, "failed to search memory: %v", searchErr)
		}
		result = memory.RecallResult{
			Total:              local.Total,
			EmbeddingUsed:      local.EmbeddingUsed,
			EmbeddingErrorCode: local.EmbeddingErrorCode,
		}
		for _, hit := range local.Hits {
			result.Hits = append(result.Hits, memory.RecallHit{
				SourceKind: hit.SourceKind,
				SourceUID:  hit.SourceUID,
				SpaceUID:   hit.SpaceUID,
				CreatorID:  hit.CreatorID,
				Snippet:    hit.Snippet,
				Score:      hit.Score,
				MatchedBy:  hit.MatchedBy,
				UpdatedTs:  hit.UpdatedTs,
			})
		}
	}
	hits := make([]*apipb.MemorySearchHit, 0, len(result.Hits))
	for _, hit := range result.Hits {
		hits = append(hits, memorySearchHit(hit))
	}
	response := &apipb.SearchMemoryResponse{
		Hits:               hits,
		TotalSize:          int32(result.Total),
		EmbeddingUsed:      result.EmbeddingUsed,
		EmbeddingErrorCode: result.EmbeddingErrorCode,
	}
	hitCount := len(hits)
	if offset+hitCount < result.Total {
		token, err := getPageToken(limit, offset+hitCount)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = token
	}
	return response, nil
}

// memorySearchHit converts one engine hit to the API shape.
func memorySearchHit(hit memory.RecallHit) *apipb.MemorySearchHit {
	message := &apipb.MemorySearchHit{
		SourceKind: convertMemorySourceKindFromStore(hit.SourceKind),
		SourceUid:  hit.SourceUID,
		Space:      hit.SpaceUID,
		Creator:    formatUserID(hit.CreatorID),
		Snippet:    hit.Snippet,
		Score:      hit.Score,
		MatchedBy:  hit.MatchedBy,
	}
	if hit.UpdatedTs > 0 {
		message.UpdatedTime = timestamppb.New(time.Unix(hit.UpdatedTs, 0))
	}
	return message
}

// ListMemories lists derived memories. A user sees their own; an administrator
// may see everything.
func (s *APIService) ListMemories(ctx context.Context, req *apipb.ListMemoriesRequest) (*apipb.ListMemoriesResponse, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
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
	requestedSpace, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	if requestedSpace != "" {
		space, err := db.GetSpace(ctx, requestedSpace)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to read memory space: %v", err)
		}
		if space == nil {
			return nil, status.Error(codes.NotFound, "memory space not found")
		}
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
	memorySpace, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	find := memory.FindMemories{
		SpaceUID: memorySpace,
		Origin:   convertMemoryOriginToStore(req.Origin),
		Query:    req.Query,
		Limit:    limit,
		Offset:   offset,
	}
	if req.Kind != apipb.MemoryKind_MEMORY_KIND_UNSPECIFIED {
		find.Kind = convertMemoryKindToStore(req.Kind)
	}
	if req.ReviewState != apipb.MemoryReviewState_MEMORY_REVIEW_STATE_UNSPECIFIED {
		find.ReviewState = convertMemoryReviewStateToStore(req.ReviewState)
	}
	for _, memoryStatus := range req.Statuses {
		if memoryStatus == apipb.MemoryStatus_MEMORY_STATUS_UNSPECIFIED {
			continue
		}
		find.Statuses = append(find.Statuses, convertMemoryStatusToStore(memoryStatus))
	}
	if len(find.Statuses) == 0 {
		find.Statuses = []memory.MemoryStatus{
			memory.MemoryStatusProposed, memory.MemoryStatusActive, memory.MemoryStatusStale,
			memory.MemoryStatusObsolete, memory.MemoryStatusRejected,
		}
	}
	if !s.canSeeAllMemory(user) {
		creatorID := user.ID
		find.CreatorID = &creatorID
	}
	memories, err := db.ListMemories(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list memories: %v", err)
	}
	response := &apipb.ListMemoriesResponse{Memories: make([]*apipb.Memory, 0, len(memories))}
	for _, entry := range memories {
		response.Memories = append(response.Memories, convertMemoryFromStore(entry))
	}
	if len(memories) == limit {
		token, err := getPageToken(limit, offset+len(memories))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = token
	}
	return response, nil
}

// GetMemory returns one memory with its versions and evidence.
func (s *APIService) GetMemory(ctx context.Context, req *apipb.GetMemoryRequest) (*apipb.MemoryDetail, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeRead); err != nil {
		return nil, err
	}
	user, detail, err := s.authorizedMemory(ctx, req.Uid)
	if err != nil {
		return nil, err
	}
	_ = user
	return convertMemoryDetailFromStore(detail), nil
}

// CreateMemory stores a memory a person wrote. It is active immediately.
func (s *APIService) CreateMemory(ctx context.Context, req *apipb.CreateMemoryRequest) (*apipb.MemoryDetail, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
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
	if req.Memory == nil {
		return nil, status.Error(codes.InvalidArgument, "memory is required")
	}
	origin := memory.MemoryOriginManual
	if req.Memory.Origin != apipb.MemoryOrigin_MEMORY_ORIGIN_UNSPECIFIED {
		origin = convertMemoryOriginToStore(req.Memory.Origin)
	}
	memorySpace, err := s.resolveTokenSpace(ctx, req.Memory.Space)
	if err != nil {
		return nil, err
	}
	detail, err := db.CreateMemory(ctx, memory.CreateMemoryInput{
		SpaceUID:   memorySpace,
		CreatorID:  user.ID,
		Kind:       convertMemoryKindToStore(req.Memory.Kind),
		Title:      req.Memory.Title,
		Content:    req.Memory.Content,
		Confidence: req.Memory.Confidence,
		Origin:     origin,
		Actor: memory.AuditEntry{
			ActorKind: memory.ActorUser,
			ActorID:   userIDString(user),
			Interface: s.memoryInterface(ctx),
		},
		Evidence: convertMemoryEvidenceRefsToStore(req.Evidence),
	})
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "failed to create memory: %v", err)
	}
	return convertMemoryDetailFromStore(detail), nil
}

// UpdateMemory writes a new version, never an overwrite.
func (s *APIService) UpdateMemory(ctx context.Context, req *apipb.UpdateMemoryRequest) (*apipb.MemoryDetail, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, existing, err := s.authorizedMemoryWithDatabase(ctx, db, req.GetMemory().GetUid())
	if err != nil {
		return nil, err
	}
	if req.Memory == nil {
		return nil, status.Error(codes.InvalidArgument, "memory is required")
	}
	fields := updateMaskFields(req.UpdateMask)
	if len(fields) == 0 {
		fields = []string{"title", "content", "kind", "confidence"}
	}
	if existing.Memory.Status == memory.MemoryStatusRemoved {
		return nil, status.Error(codes.FailedPrecondition, "a removed memory cannot be edited")
	}
	input := memory.UpdateMemoryInput{
		ChangeKind: req.ChangeKind,
		Note:       req.Note,
		Actor: memory.AuditEntry{
			ActorKind: memory.ActorUser,
			ActorID:   userIDString(user),
			Interface: s.memoryInterface(ctx),
		},
		Evidence: convertMemoryEvidenceRefsToStore(req.Evidence),
	}
	for _, field := range fields {
		switch field {
		case "title":
			value := req.Memory.Title
			input.Title = &value
		case "content":
			value := req.Memory.Content
			input.Content = &value
		case "kind":
			if req.Memory.Kind != apipb.MemoryKind_MEMORY_KIND_UNSPECIFIED {
				value := convertMemoryKindToStore(req.Memory.Kind)
				input.Kind = &value
			}
		case "confidence":
			value := req.Memory.Confidence
			input.Confidence = &value
		case "evidence":
			input.ReplaceEvidence = true
		default:
			return nil, status.Errorf(codes.InvalidArgument, "unsupported update mask field %q", field)
		}
	}
	if len(req.Evidence) > 0 && !input.ReplaceEvidence {
		input.ReplaceEvidence = true
	}
	detail, err := db.UpdateMemory(ctx, req.Memory.Uid, input)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "failed to update memory: %v", err)
	}
	return convertMemoryDetailFromStore(detail), nil
}

// DeleteMemory forgets a memory while keeping its audit trail.
func (s *APIService) DeleteMemory(ctx context.Context, req *apipb.DeleteMemoryRequest) (*apipb.MemoryDetail, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, detail, err := s.authorizedMemoryWithDatabase(ctx, db, req.Uid)
	if err != nil {
		return nil, err
	}
	_ = detail
	updated, err := db.DeleteMemory(ctx, req.Uid, memory.AuditEntry{
		ActorKind: memory.ActorUser,
		ActorID:   userIDString(user),
		Interface: s.memoryInterface(ctx),
	}, req.Reason)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to delete memory: %v", err)
	}
	return convertMemoryDetailFromStore(updated), nil
}

// ReviewMemory approves or rejects a proposal.
func (s *APIService) ReviewMemory(ctx context.Context, req *apipb.ReviewMemoryRequest) (*apipb.MemoryDetail, error) {
	if err := s.requireMemoryScope(ctx, auth.MemoryScopeWrite); err != nil {
		return nil, err
	}
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, err
	}
	user, _, err := s.authorizedMemoryWithDatabase(ctx, db, req.Uid)
	if err != nil {
		return nil, err
	}
	updated, err := db.ReviewMemory(ctx, req.Uid, req.Approve, memory.AuditEntry{
		ActorKind: memory.ActorUser,
		ActorID:   userIDString(user),
		Interface: s.memoryInterface(ctx),
	}, req.Note)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "failed to review memory: %v", err)
	}
	return convertMemoryDetailFromStore(updated), nil
}

// authorizedMemory loads a memory and checks that the caller may see it.
func (s *APIService) authorizedMemory(ctx context.Context, uid string) (*store.User, *memory.MemoryDetail, error) {
	db, err := s.memoryDatabase()
	if err != nil {
		return nil, nil, err
	}
	return s.authorizedMemoryWithDatabase(ctx, db, uid)
}

func (s *APIService) authorizedMemoryWithDatabase(ctx context.Context, db *memory.Database, uid string) (*store.User, *memory.MemoryDetail, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(uid) == "" {
		return nil, nil, status.Error(codes.InvalidArgument, "memory uid is required")
	}
	detail, err := db.GetMemory(ctx, uid)
	if err != nil {
		return nil, nil, status.Errorf(codes.Internal, "failed to read memory: %v", err)
	}
	if detail == nil {
		return nil, nil, status.Error(codes.NotFound, "memory not found")
	}
	if !s.canSeeAllMemory(user) && detail.Memory.CreatorID != user.ID {
		return nil, nil, status.Error(codes.PermissionDenied, "permission denied")
	}
	if err := s.requireTokenSpace(ctx, detail.Memory.SpaceUID); err != nil {
		return nil, nil, err
	}
	return user, detail, nil
}

func convertMemoryFromStore(entry *memory.Memory) *apipb.Memory {
	message := &apipb.Memory{
		Uid:           entry.UID,
		Space:         entry.SpaceUID,
		Kind:          convertMemoryKindFromStore(entry.Kind),
		Title:         entry.Title,
		Content:       entry.Content,
		Status:        convertMemoryStatusFromStore(entry.Status),
		ReviewState:   convertMemoryReviewStateFromStore(entry.ReviewState),
		Confidence:    entry.Confidence,
		Origin:        convertMemoryOriginFromStore(entry.Origin),
		EvidenceState: convertMemoryEvidenceStateFromStore(entry.EvidenceState),
		Version:       entry.Version,
		CreateTime:    timestamppb.New(time.Unix(entry.CreatedTs, 0)),
		UpdateTime:    timestamppb.New(time.Unix(entry.UpdatedTs, 0)),
	}
	if entry.LastConfirmedTs > 0 {
		message.LastConfirmedTime = timestamppb.New(time.Unix(entry.LastConfirmedTs, 0))
	}
	return message
}

func convertMemoryDetailFromStore(detail *memory.MemoryDetail) *apipb.MemoryDetail {
	message := &apipb.MemoryDetail{
		Memory:   convertMemoryFromStore(detail.Memory),
		Versions: make([]*apipb.MemoryVersion, 0, len(detail.Versions)),
		Evidence: make([]*apipb.MemoryEvidence, 0, len(detail.Evidence)),
	}
	for _, version := range detail.Versions {
		message.Versions = append(message.Versions, &apipb.MemoryVersion{
			Version:    version.Version,
			Title:      version.Title,
			Content:    version.Content,
			Status:     version.Status,
			Confidence: version.Confidence,
			ChangeKind: version.ChangeKind,
			ActorKind:  version.ActorKind,
			Actor:      version.ActorID,
			Model:      version.Model,
			Note:       version.Note,
			CreateTime: timestamppb.New(time.Unix(version.CreatedTs, 0)),
		})
	}
	for _, evidence := range detail.Evidence {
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

func convertMemoryEvidenceRefsToStore(refs []*apipb.MemoryEvidenceRef) []memory.EvidenceRef {
	result := make([]memory.EvidenceRef, 0, len(refs))
	for _, ref := range refs {
		if ref == nil {
			continue
		}
		evidence := memory.EvidenceRef{
			SourceKind:    convertMemorySourceKindToStore(ref.SourceKind),
			SourceUID:     ref.SourceUid,
			SourceVersion: ref.SourceVersion,
			Relation:      ref.Relation,
		}
		if ref.ChunkId > 0 {
			chunkID := ref.ChunkId
			evidence.ChunkID = &chunkID
		}
		result = append(result, evidence)
	}
	return result
}

func convertMemoryKindToStore(kind apipb.MemoryKind) memory.MemoryKind {
	switch kind {
	case apipb.MemoryKind_MEMORY_KIND_FACT:
		return memory.MemoryKindFact
	case apipb.MemoryKind_MEMORY_KIND_PREFERENCE:
		return memory.MemoryKindPreference
	case apipb.MemoryKind_MEMORY_KIND_EVENT:
		return memory.MemoryKindEvent
	case apipb.MemoryKind_MEMORY_KIND_RELATIONSHIP:
		return memory.MemoryKindRelationship
	case apipb.MemoryKind_MEMORY_KIND_PROFILE:
		return memory.MemoryKindProfile
	case apipb.MemoryKind_MEMORY_KIND_NOTE:
		return memory.MemoryKindNote
	default:
		return memory.MemoryKindNote
	}
}

func convertMemoryKindFromStore(kind memory.MemoryKind) apipb.MemoryKind {
	switch kind {
	case memory.MemoryKindFact:
		return apipb.MemoryKind_MEMORY_KIND_FACT
	case memory.MemoryKindPreference:
		return apipb.MemoryKind_MEMORY_KIND_PREFERENCE
	case memory.MemoryKindEvent:
		return apipb.MemoryKind_MEMORY_KIND_EVENT
	case memory.MemoryKindRelationship:
		return apipb.MemoryKind_MEMORY_KIND_RELATIONSHIP
	case memory.MemoryKindProfile:
		return apipb.MemoryKind_MEMORY_KIND_PROFILE
	case memory.MemoryKindNote:
		return apipb.MemoryKind_MEMORY_KIND_NOTE
	default:
		return apipb.MemoryKind_MEMORY_KIND_UNSPECIFIED
	}
}

func convertMemoryStatusToStore(status apipb.MemoryStatus) memory.MemoryStatus {
	switch status {
	case apipb.MemoryStatus_MEMORY_STATUS_PROPOSED:
		return memory.MemoryStatusProposed
	case apipb.MemoryStatus_MEMORY_STATUS_ACTIVE:
		return memory.MemoryStatusActive
	case apipb.MemoryStatus_MEMORY_STATUS_STALE:
		return memory.MemoryStatusStale
	case apipb.MemoryStatus_MEMORY_STATUS_OBSOLETE:
		return memory.MemoryStatusObsolete
	case apipb.MemoryStatus_MEMORY_STATUS_REMOVED:
		return memory.MemoryStatusRemoved
	case apipb.MemoryStatus_MEMORY_STATUS_REJECTED:
		return memory.MemoryStatusRejected
	default:
		return ""
	}
}

func convertMemoryStatusFromStore(status memory.MemoryStatus) apipb.MemoryStatus {
	switch status {
	case memory.MemoryStatusProposed:
		return apipb.MemoryStatus_MEMORY_STATUS_PROPOSED
	case memory.MemoryStatusActive:
		return apipb.MemoryStatus_MEMORY_STATUS_ACTIVE
	case memory.MemoryStatusStale:
		return apipb.MemoryStatus_MEMORY_STATUS_STALE
	case memory.MemoryStatusObsolete:
		return apipb.MemoryStatus_MEMORY_STATUS_OBSOLETE
	case memory.MemoryStatusRemoved:
		return apipb.MemoryStatus_MEMORY_STATUS_REMOVED
	case memory.MemoryStatusRejected:
		return apipb.MemoryStatus_MEMORY_STATUS_REJECTED
	default:
		return apipb.MemoryStatus_MEMORY_STATUS_UNSPECIFIED
	}
}

func convertMemoryReviewStateToStore(state apipb.MemoryReviewState) memory.MemoryReviewState {
	switch state {
	case apipb.MemoryReviewState_MEMORY_REVIEW_STATE_UNREVIEWED:
		return memory.MemoryReviewUnreviewed
	case apipb.MemoryReviewState_MEMORY_REVIEW_STATE_APPROVED:
		return memory.MemoryReviewApproved
	case apipb.MemoryReviewState_MEMORY_REVIEW_STATE_REJECTED:
		return memory.MemoryReviewRejected
	default:
		return ""
	}
}

func convertMemoryReviewStateFromStore(state memory.MemoryReviewState) apipb.MemoryReviewState {
	switch state {
	case memory.MemoryReviewUnreviewed:
		return apipb.MemoryReviewState_MEMORY_REVIEW_STATE_UNREVIEWED
	case memory.MemoryReviewApproved:
		return apipb.MemoryReviewState_MEMORY_REVIEW_STATE_APPROVED
	case memory.MemoryReviewRejected:
		return apipb.MemoryReviewState_MEMORY_REVIEW_STATE_REJECTED
	default:
		return apipb.MemoryReviewState_MEMORY_REVIEW_STATE_UNSPECIFIED
	}
}

func convertMemoryOriginToStore(origin apipb.MemoryOrigin) memory.MemoryOrigin {
	switch origin {
	case apipb.MemoryOrigin_MEMORY_ORIGIN_MANUAL:
		return memory.MemoryOriginManual
	case apipb.MemoryOrigin_MEMORY_ORIGIN_EXTRACTION:
		return memory.MemoryOriginExtraction
	case apipb.MemoryOrigin_MEMORY_ORIGIN_DREAM:
		return memory.MemoryOriginDream
	case apipb.MemoryOrigin_MEMORY_ORIGIN_IMPORT:
		return memory.MemoryOriginImport
	default:
		return ""
	}
}

func convertMemoryOriginFromStore(origin memory.MemoryOrigin) apipb.MemoryOrigin {
	switch origin {
	case memory.MemoryOriginManual:
		return apipb.MemoryOrigin_MEMORY_ORIGIN_MANUAL
	case memory.MemoryOriginExtraction:
		return apipb.MemoryOrigin_MEMORY_ORIGIN_EXTRACTION
	case memory.MemoryOriginDream:
		return apipb.MemoryOrigin_MEMORY_ORIGIN_DREAM
	case memory.MemoryOriginImport:
		return apipb.MemoryOrigin_MEMORY_ORIGIN_IMPORT
	default:
		return apipb.MemoryOrigin_MEMORY_ORIGIN_UNSPECIFIED
	}
}

func convertMemoryEvidenceStateFromStore(state memory.MemoryEvidenceState) apipb.MemoryEvidenceState {
	switch state {
	case memory.MemoryEvidenceSupported:
		return apipb.MemoryEvidenceState_MEMORY_EVIDENCE_STATE_SUPPORTED
	case memory.MemoryEvidencePartial:
		return apipb.MemoryEvidenceState_MEMORY_EVIDENCE_STATE_PARTIAL
	case memory.MemoryEvidenceUnsupported:
		return apipb.MemoryEvidenceState_MEMORY_EVIDENCE_STATE_UNSUPPORTED
	default:
		return apipb.MemoryEvidenceState_MEMORY_EVIDENCE_STATE_UNSPECIFIED
	}
}
