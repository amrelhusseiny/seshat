package api

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
	"github.com/usememos/memos/core/memory/engine"
	"github.com/usememos/memos/core/memory/provider"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

func newMemoryTestService(t *testing.T) *APIService {
	t.Helper()
	service := newIntegrationService(t)
	db, err := memory.Open(filepath.Join(t.TempDir(), "memory.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.EnsureDefaultSpace(context.Background())
	require.NoError(t, err)
	require.NoError(t, db.EnsureProviderDefaults(context.Background()))
	service.Memory = db
	coreEngine, err := engine.New(db)
	require.NoError(t, err)
	service.MemoryEngine = coreEngine
	return service
}

func TestMemoryServiceRequiresAuthentication(t *testing.T) {
	service := newMemoryTestService(t)
	_, err := service.GetMemoryOverview(context.Background(), &apipb.GetMemoryOverviewRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.ListMemoryProviderConfigs(context.Background(), &apipb.ListMemoryProviderConfigsRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.GetMemoryOverview(userCtx(context.Background(), 1), &apipb.GetMemoryOverviewRequest{})
	require.NotEqual(t, codes.Unauthenticated, status.Code(err))
}

func TestMemoryProviderSettingsRequireAdminAndNeverReturnCredentials(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	admin := createSpaceTestUser(ctx, t, service, "memory-admin", store.RoleAdmin)
	member := createTaskTestUser(ctx, t, service, "memory-member")

	list, err := service.ListMemoryProviderConfigs(userCtx(ctx, admin.ID), &apipb.ListMemoryProviderConfigsRequest{})
	require.NoError(t, err)
	require.Len(t, list.ProviderConfigs, 3)
	for _, config := range list.ProviderConfigs {
		require.False(t, config.Enabled)
		require.NotEmpty(t, config.CredentialEnv)
	}

	_, err = service.UpdateMemoryProviderConfig(userCtx(ctx, member.ID), &apipb.UpdateMemoryProviderConfigRequest{
		ProviderConfig: &apipb.MemoryProviderConfig{Kind: "embedding", Enabled: true},
	})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	// A member cannot read the instance's provider endpoints or credential
	// variable names through the API either.
	_, err = service.ListMemoryProviderConfigs(userCtx(ctx, member.ID), &apipb.ListMemoryProviderConfigsRequest{})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = service.GetMemoryProviderConfig(userCtx(ctx, member.ID), &apipb.GetMemoryProviderConfigRequest{Kind: "embedding"})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	updated, err := service.UpdateMemoryProviderConfig(userCtx(ctx, admin.ID), &apipb.UpdateMemoryProviderConfigRequest{
		ProviderConfig: &apipb.MemoryProviderConfig{
			Kind:           "embedding",
			CredentialEnv:  "MEMORY_EMBEDDING_API_KEY",
			Provider:       provider.FakeProviderName,
			Model:          "fake-embed",
			Dimensions:     8,
			MaxConcurrency: 1,
			BatchSize:      4,
			TimeoutSeconds: 30,
			MaxRetries:     2,
			WorkerCount:    1,
			Enabled:        true,
		},
	})
	require.NoError(t, err)
	require.True(t, updated.Enabled)
	require.Equal(t, int64(2), updated.Generation)
	require.Equal(t, "MEMORY_EMBEDDING_API_KEY", updated.CredentialEnv)
	require.False(t, updated.CredentialSet)

	tested, err := service.TestMemoryProvider(userCtx(ctx, admin.ID), &apipb.TestMemoryProviderRequest{Kind: "embedding"})
	require.NoError(t, err)
	require.True(t, tested.Ok)
	require.Equal(t, int32(8), tested.Dimensions)

	overview, err := service.GetMemoryOverview(userCtx(ctx, admin.ID), &apipb.GetMemoryOverviewRequest{})
	require.NoError(t, err)
	require.Equal(t, int32(0), overview.EmbeddingCount)
	require.Equal(t, int32(1), overview.SpaceCount)
}

func TestMemoryProviderRejectsInvalidSettingsWithoutChangingCredential(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	admin := createSpaceTestUser(ctx, t, service, "memory-credential-admin", store.RoleAdmin)
	base := &apipb.MemoryProviderConfig{
		Kind:           "embedding",
		Provider:       provider.OpenAICompatibleProviderName,
		BaseUrl:        "https://example.invalid/v1",
		Model:          "embed-small",
		CredentialEnv:  "MEMORY_EMBEDDING_API_KEY",
		MaxConcurrency: 1,
		BatchSize:      4,
		TimeoutSeconds: 30,
		MaxRetries:     2,
		WorkerCount:    1,
		Enabled:        true,
		ApiKey:         "sk-first-key",
	}
	_, err := service.UpdateMemoryProviderConfig(userCtx(ctx, admin.ID), &apipb.UpdateMemoryProviderConfigRequest{
		ProviderConfig: base,
	})
	require.NoError(t, err)

	// A form the server rejects must not replace the key that is already in
	// use, or the next worker call would authenticate with the wrong one.
	broken := proto.Clone(base).(*apipb.MemoryProviderConfig)
	broken.BaseUrl = "ftp://example.invalid/v1"
	broken.ApiKey = "sk-second-key"
	_, err = service.UpdateMemoryProviderConfig(userCtx(ctx, admin.ID), &apipb.UpdateMemoryProviderConfigRequest{
		ProviderConfig: broken,
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	settings, err := service.Memory.ProviderSettings(ctx, memory.ProviderKindEmbedding)
	require.NoError(t, err)
	require.Equal(t, "sk-first-key", settings.APIKey)

	// The read path reports that a key exists and where it came from, never
	// the key itself.
	read, err := service.GetMemoryProviderConfig(userCtx(ctx, admin.ID), &apipb.GetMemoryProviderConfigRequest{Kind: "embedding"})
	require.NoError(t, err)
	require.Empty(t, read.ApiKey)
	require.Equal(t, memory.CredentialSourceStored, read.CredentialSource)
	require.True(t, read.CredentialSet)
}

func TestMemoryProviderTestReportsDisabled(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	admin := createSpaceTestUser(ctx, t, service, "memory-disabled-admin", store.RoleAdmin)
	_, err := service.TestMemoryProvider(userCtx(ctx, admin.ID), &apipb.TestMemoryProviderRequest{Kind: "embedding"})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
}

func TestSearchMemoryScopesHitstoTheCaller(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	admin := createSpaceTestUser(ctx, t, service, "search-admin", store.RoleAdmin)
	member := createTaskTestUser(ctx, t, service, "search-member")
	other := createTaskTestUser(ctx, t, service, "search-other")

	project := func(uid string, creatorID int32, text string) {
		_, err := service.Memory.Project(ctx, memory.Projection{
			Kind:             memory.SourceKindMemo,
			SourceUID:        uid,
			SpaceUID:         memory.DefaultSpaceUID,
			CreatorID:        creatorID,
			ObservedVersion:  "100",
			OriginalHash:     "original-" + uid,
			SanitizedHash:    "sanitized-" + uid,
			SanitizerVersion: 1,
			Chunks:           chunk.Split(text, chunk.Options{}),
		})
		require.NoError(t, err)
	}
	project("memo-member", member.ID, "Lighthouse maintenance notes for the member.")
	project("memo-other", other.ID, "Lighthouse maintenance notes for another user.")

	memberResult, err := service.SearchMemory(userCtx(ctx, member.ID), &apipb.SearchMemoryRequest{Query: "lighthouse"})
	require.NoError(t, err)
	require.Len(t, memberResult.Hits, 1)
	require.Equal(t, "memo-member", memberResult.Hits[0].SourceUid)
	require.False(t, memberResult.EmbeddingUsed)

	adminResult, err := service.SearchMemory(userCtx(ctx, admin.ID), &apipb.SearchMemoryRequest{Query: "lighthouse"})
	require.NoError(t, err)
	require.Len(t, adminResult.Hits, 2)

	_, err = service.SearchMemory(userCtx(ctx, member.ID), &apipb.SearchMemoryRequest{})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	_, err = service.SearchMemory(userCtx(ctx, member.ID), &apipb.SearchMemoryRequest{Query: "lighthouse", Space: "missing"})
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestSearchMemoryHonoursPageSize(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "search-pages")
	for index := range 3 {
		_, err := service.Memory.Project(ctx, memory.Projection{
			Kind:             memory.SourceKindMemo,
			SourceUID:        "memo-page-" + itoa(int32(index)),
			SpaceUID:         memory.DefaultSpaceUID,
			CreatorID:        member.ID,
			ObservedVersion:  "100",
			OriginalHash:     "original",
			SanitizedHash:    "sanitized",
			SanitizerVersion: 1,
			Chunks:           chunk.Split("Beacon logs are rotated weekly.", chunk.Options{}),
		})
		require.NoError(t, err)
	}
	page, err := service.SearchMemory(userCtx(ctx, member.ID), &apipb.SearchMemoryRequest{Query: "beacon", PageSize: 2})
	require.NoError(t, err)
	require.Len(t, page.Hits, 2)
	require.Equal(t, int32(3), page.TotalSize)
	require.NotEmpty(t, page.NextPageToken)

	next, err := service.SearchMemory(userCtx(ctx, member.ID), &apipb.SearchMemoryRequest{Query: "beacon", PageSize: 2, PageToken: page.NextPageToken})
	require.NoError(t, err)
	require.Len(t, next.Hits, 1)
	require.Empty(t, next.NextPageToken)
}

func TestMemoryCRUDAndReview(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "memory-crud-member")
	other := createTaskTestUser(ctx, t, service, "memory-crud-other")

	created, err := service.CreateMemory(userCtx(ctx, member.ID), &apipb.CreateMemoryRequest{
		Memory: &apipb.Memory{
			Kind:    apipb.MemoryKind_MEMORY_KIND_PREFERENCE,
			Title:   "Morning drink",
			Content: "Prefers tea.",
			Space:   memory.DefaultSpaceUID,
		},
	})
	require.NoError(t, err)
	require.Equal(t, apipb.MemoryStatus_MEMORY_STATUS_ACTIVE, created.Memory.Status)
	require.Len(t, created.Versions, 1)

	_, err = service.GetMemory(userCtx(ctx, other.ID), &apipb.GetMemoryRequest{Uid: created.Memory.Uid})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	list, err := service.ListMemories(userCtx(ctx, member.ID), &apipb.ListMemoriesRequest{})
	require.NoError(t, err)
	require.Len(t, list.Memories, 1)

	updated, err := service.UpdateMemory(userCtx(ctx, member.ID), &apipb.UpdateMemoryRequest{
		Memory:     &apipb.Memory{Uid: created.Memory.Uid, Content: "Prefers coffee now."},
		UpdateMask: "content",
		ChangeKind: "correct",
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), updated.Memory.Version)
	require.Len(t, updated.Versions, 2)

	removed, err := service.DeleteMemory(userCtx(ctx, member.ID), &apipb.DeleteMemoryRequest{
		Uid: created.Memory.Uid, Reason: "wrong",
	})
	require.NoError(t, err)
	require.Equal(t, apipb.MemoryStatus_MEMORY_STATUS_REMOVED, removed.Memory.Status)

	overview, err := service.GetMemoryOverview(userCtx(ctx, member.ID), &apipb.GetMemoryOverviewRequest{})
	require.NoError(t, err)
	require.Equal(t, int32(0), overview.MemoryCount)
}

func TestReviewMemoryActivatesAProposal(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	member := createTaskTestUser(ctx, t, service, "memory-review-member")

	proposal, err := service.Memory.CreateMemory(ctx, memory.CreateMemoryInput{
		SpaceUID:  memory.DefaultSpaceUID,
		CreatorID: member.ID,
		Kind:      memory.MemoryKindFact,
		Title:     "Office",
		Content:   "The office is in Berlin.",
		Origin:    memory.MemoryOriginExtraction,
		Actor:     memory.AuditEntry{ActorKind: memory.ActorAgent, Interface: memory.InterfaceSystem},
	})
	require.NoError(t, err)
	require.Equal(t, memory.MemoryStatusProposed, proposal.Memory.Status)

	pending, err := service.ListMemories(userCtx(ctx, member.ID), &apipb.ListMemoriesRequest{
		ReviewState: apipb.MemoryReviewState_MEMORY_REVIEW_STATE_UNREVIEWED,
	})
	require.NoError(t, err)
	require.Len(t, pending.Memories, 1)

	approved, err := service.ReviewMemory(userCtx(ctx, member.ID), &apipb.ReviewMemoryRequest{
		Uid: proposal.Memory.UID, Approve: true, Note: "correct",
	})
	require.NoError(t, err)
	require.Equal(t, apipb.MemoryStatus_MEMORY_STATUS_ACTIVE, approved.Memory.Status)

	overview, err := service.GetMemoryOverview(userCtx(ctx, member.ID), &apipb.GetMemoryOverviewRequest{})
	require.NoError(t, err)
	require.Equal(t, int32(1), overview.MemoryCount)
	require.Equal(t, int32(0), overview.ProposedMemoryCount)
}
