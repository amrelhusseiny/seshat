package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/bundle"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
)

const (
	// memoryImportProcedure is the unary bundle import. It carries no file
	// bytes, but the bundle is base64-encoded in JSON, so it needs more room
	// than the general request cap.
	memoryImportProcedure = "/memos.api.MemoryService/ImportMemory"

	// maxMemoryImportBytes bounds one decoded memory import. Vectors travel
	// through the archive import instead, where streaming already exists.
	maxMemoryImportBytes = 32 << 20

	// maxMemoryImportRequestBytes bounds the encoded request that carries a
	// bundle. JSON renders bytes as base64, which is four thirds of the
	// bundle, plus the small request envelope. Without that headroom the
	// transport cap would reject a bundle the handler accepts.
	maxMemoryImportRequestBytes = maxMemoryImportBytes*4/3 + 64<<10
)

// ListMemoryTimeline returns dated records from every layer newest first.
func (s *APIService) ListMemoryTimeline(ctx context.Context, req *apipb.ListMemoryTimelineRequest) (*apipb.ListMemoryTimelineResponse, error) {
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
	space, err := s.resolveTokenSpace(ctx, req.Space)
	if err != nil {
		return nil, err
	}
	limit := normalizePageSize(req.PageSize)
	offset := 0
	if req.PageToken != "" {
		token := &apipb.PageToken{}
		if err := unmarshalPageToken(req.PageToken, token); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
		offset = int(token.Offset)
	}
	find := memory.FindTimeline{SpaceUID: space, Limit: limit, Offset: offset}
	if !s.canSeeAllMemory(user) {
		creatorID := user.ID
		find.CreatorID = &creatorID
	}
	entries, err := db.ListTimeline(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to read memory timeline: %v", err)
	}
	response := &apipb.ListMemoryTimelineResponse{Entries: make([]*apipb.MemoryTimelineEntry, 0, len(entries))}
	for _, entry := range entries {
		response.Entries = append(response.Entries, &apipb.MemoryTimelineEntry{
			Kind:   entry.Kind,
			Uid:    entry.UID,
			Title:  entry.Title,
			Space:  entry.SpaceUID,
			Status: entry.Status,
			Detail: entry.Detail,
			Time:   timestamppb.New(time.Unix(entry.TS, 0)),
		})
	}
	if len(entries) == limit {
		token, err := getPageToken(limit, offset+len(entries))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = token
	}
	return response, nil
}

// ExportMemory returns the caller's portable memory bundle. The bundle is a
// logical snapshot keyed by uid; vectors are opt-in because they belong to one
// embedding generation.
func (s *APIService) ExportMemory(ctx context.Context, req *apipb.ExportMemoryRequest) (*apipb.ExportMemoryResponse, error) {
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
	// A bundle carries every space this person owns. A token that is limited
	// to some spaces must not receive the rest through an export.
	if err := s.requireNoTokenSpaceLimit(ctx, "export every memory space"); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	exported, err := db.ExportBundle(ctx, memory.ExportBundleOptions{
		CreatorID:        user.ID,
		CreatorUsername:  user.Username,
		IncludeVectors:   req.IncludeVectors,
		GeneratorName:    "memos",
		GeneratorVersion: s.Profile.Version,
		Now:              now,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to export memory: %v", err)
	}
	encoded, err := json.Marshal(exported)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to encode memory bundle: %v", err)
	}
	if _, err := db.AppendAudit(ctx, memory.AuditEntry{
		ActorKind:  memory.ActorUser,
		ActorID:    userIDString(user),
		Interface:  s.memoryInterface(ctx),
		Action:     "memory.exported",
		TargetKind: "user",
		TargetID:   userIDString(user),
		Detail: map[string]any{
			"memories":     len(exported.Memories),
			"dreams":       len(exported.Dreams),
			"observations": len(exported.Observations),
			"mentalModels": len(exported.MentalModels),
			"hasVectors":   req.IncludeVectors,
		},
	}); err != nil {
		// The export already succeeded; a failed audit write is reported but
		// must not turn a readable backup into a lost one.
		slog.Warn("failed to record memory export audit", "error", err, "user", user.ID)
	}
	return &apipb.ExportMemoryResponse{
		Data:     encoded,
		Filename: memoryBundleFilename(user.Username, now),
		Summary:  bundleSummary(exported),
	}, nil
}

// ImportMemory restores a memory bundle into the caller's account. It never
// enables a provider and never writes canonical Memos data.
func (s *APIService) ImportMemory(ctx context.Context, req *apipb.ImportMemoryRequest) (*apipb.ImportMemoryResponse, error) {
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
	if err := s.requireNoTokenSpaceLimit(ctx, "restore every memory space"); err != nil {
		return nil, err
	}
	if len(req.Data) == 0 {
		return nil, status.Error(codes.InvalidArgument, "data is required")
	}
	if len(req.Data) > maxMemoryImportBytes {
		return nil, status.Errorf(codes.ResourceExhausted, "memory bundle exceeds %d bytes", maxMemoryImportBytes)
	}
	parsed := &bundle.Bundle{}
	if err := json.Unmarshal(req.Data, parsed); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid memory bundle: %v", err)
	}
	if err := bundle.Validate(parsed); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid memory bundle: %v", err)
	}
	full := req.Mode == apipb.MemoryRestoreMode_MEMORY_RESTORE_MODE_FULL
	if full && !parsed.Manifest.Sections.DerivedRebuildable {
		full = false
	}
	if req.ValidateOnly {
		return &apipb.ImportMemoryResponse{
			Summary:  bundleSummary(parsed),
			Imported: false,
		}, nil
	}
	report, err := db.ImportBundle(ctx, parsed, memory.ImportBundleOptions{
		CreatorID:      user.ID,
		IncludeVectors: full,
		AllowSettings:  false,
		Actor: memory.AuditEntry{
			ActorKind:  memory.ActorUser,
			ActorID:    userIDString(user),
			Interface:  s.memoryInterface(ctx),
			Action:     "memory.imported",
			TargetKind: "user",
			TargetID:   userIDString(user),
			Detail:     map[string]any{"mode": req.Mode.String()},
		},
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to import memory: %v", err)
	}
	return &apipb.ImportMemoryResponse{
		Summary:  bundleSummary(parsed),
		Report:   importReport(report),
		Imported: true,
		Warnings: report.Warnings,
	}, nil
}

func memoryBundleFilename(username string, at time.Time) string {
	name := strings.TrimSpace(username)
	if name == "" {
		name = "memory"
	}
	return "memory-" + name + "-" + at.Format("20060102-150405") + ".json"
}

func bundleSummary(b *bundle.Bundle) *apipb.MemoryBundleSummary {
	if b == nil {
		return &apipb.MemoryBundleSummary{}
	}
	counts := b.Manifest.Counts
	return &apipb.MemoryBundleSummary{
		Spaces:            int32(counts.Spaces),
		Sources:           int32(counts.Sources),
		SourceVersions:    int32(counts.SourceVersions),
		Memories:          int32(counts.Memories),
		MemoryVersions:    int32(counts.MemoryVersions),
		Provenance:        int32(counts.Provenance),
		Dreams:            int32(counts.Dreams),
		Proposals:         int32(counts.Proposals),
		Conflicts:         int32(counts.Conflicts),
		Observations:      int32(counts.Observations),
		MentalModels:      int32(counts.MentalModels),
		CognitionVersions: int32(counts.CognitionVersions),
		AuditEvents:       int32(counts.AuditEvents),
		Chunks:            int32(counts.Chunks),
		Embeddings:        int32(counts.Embeddings),
		HasVectors:        b.Manifest.Sections.DerivedRebuildable,
		HasSettings:       b.Manifest.Sections.Settings,
	}
}

func importReport(report *memory.ImportBundleReport) *apipb.ImportMemoryReport {
	if report == nil {
		return nil
	}
	return &apipb.ImportMemoryReport{
		Spaces:            int32(report.Spaces),
		Sources:           int32(report.Sources),
		SourceVersions:    int32(report.SourceVersions),
		Memories:          int32(report.Memories),
		MemoryVersions:    int32(report.MemoryVersions),
		Provenance:        int32(report.Provenance),
		Dreams:            int32(report.Dreams),
		Proposals:         int32(report.Proposals),
		Conflicts:         int32(report.Conflicts),
		Observations:      int32(report.Observations),
		MentalModels:      int32(report.MentalModels),
		CognitionVersions: int32(report.CognitionVersions),
		AuditEvents:       int32(report.AuditEvents),
		Chunks:            int32(report.Chunks),
		Embeddings:        int32(report.Embeddings),
		VectorsSkipped:    report.VectorsSkipped,
	}
}
