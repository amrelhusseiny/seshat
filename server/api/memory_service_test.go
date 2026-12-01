package api

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/core/memory"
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

func TestMemoryProviderTestReportsDisabled(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	admin := createSpaceTestUser(ctx, t, service, "memory-disabled-admin", store.RoleAdmin)
	_, err := service.TestMemoryProvider(userCtx(ctx, admin.ID), &apipb.TestMemoryProviderRequest{Kind: "embedding"})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
}
