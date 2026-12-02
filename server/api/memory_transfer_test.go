package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

// projectTestMemo projects one memo-like source for the given creator.
func projectTestMemo(t *testing.T, service *APIService, uid string, creatorID int32, text string) {
	t.Helper()
	ctx := context.Background()
	source := &memory.Projection{
		Kind:             memory.SourceKindMemo,
		SourceUID:        uid,
		SpaceUID:         memory.DefaultSpaceUID,
		CreatorID:        creatorID,
		ObservedVersion:  "100",
		OriginalHash:     "original-" + uid,
		SanitizedHash:    "sanitized-" + uid,
		SanitizerVersion: 1,
		Chunks:           nil,
	}
	// The projection needs chunk text; the helper mirrors what reconciliation
	// would build from a memo.
	source.Chunks = chunk.Split(text, chunk.Options{})
	if _, err := service.Memory.Project(ctx, *source); err != nil {
		t.Fatalf("project source: %v", err)
	}
}

func TestMemoryExportImportRoundTrip(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	owner := createSpaceTestUser(ctx, t, service, "memory-owner", store.RoleUser)
	ownerID := owner.ID
	projectTestMemo(t, service, "memo-export-1", ownerID, "The office is in Berlin.")

	detail, err := service.Memory.CreateMemory(ctx, memory.CreateMemoryInput{
		SpaceUID:  memory.DefaultSpaceUID,
		CreatorID: ownerID,
		Kind:      memory.MemoryKindFact,
		Title:     "Office",
		Content:   "The office is in Berlin.",
		Origin:    memory.MemoryOriginManual,
		Actor:     memory.AuditEntry{ActorKind: memory.ActorUser, ActorID: "1", Interface: memory.InterfaceAPI},
		Evidence: []memory.EvidenceRef{{
			SourceKind: memory.SourceKindMemo,
			SourceUID:  "memo-export-1",
		}},
	})
	require.NoError(t, err)

	exported, err := service.ExportMemory(userCtx(ctx, ownerID), &apipb.ExportMemoryRequest{})
	require.NoError(t, err)
	require.NotEmpty(t, exported.Data)
	require.Equal(t, int32(1), exported.Summary.Memories)
	require.Equal(t, int32(1), exported.Summary.Provenance)
	require.False(t, exported.Summary.HasVectors)

	importer := createTaskTestUser(ctx, t, service, "memory-importer")
	imported, err := service.ImportMemory(userCtx(ctx, importer.ID), &apipb.ImportMemoryRequest{
		Data: exported.Data,
		Mode: apipb.MemoryRestoreMode_MEMORY_RESTORE_MODE_IMPORTANT,
	})
	require.NoError(t, err)
	require.True(t, imported.Imported)
	require.Equal(t, int32(1), imported.Report.Memories)

	list, err := service.ListMemories(userCtx(ctx, importer.ID), &apipb.ListMemoriesRequest{})
	require.NoError(t, err)
	require.Len(t, list.Memories, 1)
	// The importer receives a copy under a derived uid, so restoring cannot
	// overwrite a record that belongs to the exporting account.
	require.NotEqual(t, detail.Memory.UID, list.Memories[0].Uid)
	require.Equal(t, detail.Memory.Content, list.Memories[0].Content)

	// The owner still has exactly one memory: an import never deletes.
	ownerList, err := service.ListMemories(userCtx(ctx, ownerID), &apipb.ListMemoriesRequest{})
	require.NoError(t, err)
	require.Len(t, ownerList.Memories, 1)
}

func TestMemoryImportValidateOnlyWritesNothing(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	owner := createSpaceTestUser(ctx, t, service, "memory-owner", store.RoleUser)
	projectTestMemo(t, service, "memo-validate-1", owner.ID, "A fact to export.")

	exported, err := service.ExportMemory(userCtx(ctx, owner.ID), &apipb.ExportMemoryRequest{})
	require.NoError(t, err)

	importer := createTaskTestUser(ctx, t, service, "memory-importer")
	planned, err := service.ImportMemory(userCtx(ctx, importer.ID), &apipb.ImportMemoryRequest{
		Data:         exported.Data,
		ValidateOnly: true,
	})
	require.NoError(t, err)
	require.False(t, planned.Imported)
	require.Nil(t, planned.Report)

	list, err := service.ListMemories(userCtx(ctx, importer.ID), &apipb.ListMemoriesRequest{})
	require.NoError(t, err)
	require.Empty(t, list.Memories)
}

func TestMemoryImportRejectsMalformedBundle(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	user := createTaskTestUser(ctx, t, service, "memory-importer")

	_, err := service.ImportMemory(userCtx(ctx, user.ID), &apipb.ImportMemoryRequest{Data: []byte("{}")})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestMemoryTimelineRequiresAuthentication(t *testing.T) {
	service := newMemoryTestService(t)
	_, err := service.ListMemoryTimeline(context.Background(), &apipb.ListMemoryTimelineRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestMemoryTransferRequiresScopes(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "transfer-member")

	unscoped := tokenUserCtx(ctx, member, []string{auth.MemoryScopeWrite}, nil)
	_, err := service.ExportMemory(unscoped, &apipb.ExportMemoryRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = service.ListMemoryTimeline(unscoped, &apipb.ListMemoryTimelineRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestMemoryTransferRefusesSpaceLimitedTokens(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "transfer-member")

	limited := tokenUserCtx(ctx, member, []string{auth.MemoryScopeRead, auth.MemoryScopeWrite}, []string{"finance"})
	_, err := service.ExportMemory(limited, &apipb.ExportMemoryRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	// A bundle from the owner's own session is still refused when the token may
	// only see one space: an import must not widen the token's reach.
	exported, err := service.ExportMemory(userCtx(ctx, member.ID), &apipb.ExportMemoryRequest{})
	require.NoError(t, err)
	_, err = service.ImportMemory(limited, &apipb.ImportMemoryRequest{
		Data: exported.Data,
		Mode: apipb.MemoryRestoreMode_MEMORY_RESTORE_MODE_IMPORTANT,
	})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
}
