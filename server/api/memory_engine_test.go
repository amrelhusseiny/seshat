package api

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/core/memory"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// failingEngine stands in for an external engine that is down.
type failingEngine struct{}

func (failingEngine) Name() string { return "failing" }

func (failingEngine) Retain(context.Context, memory.RetainRequest) (memory.RetainResult, error) {
	return memory.RetainResult{}, errors.New("engine unavailable")
}

func (failingEngine) Recall(context.Context, memory.RecallRequest) (memory.RecallResult, error) {
	return memory.RecallResult{}, errors.New("engine unavailable")
}

func (failingEngine) Reflect(context.Context, memory.ReflectRequest) (memory.ReflectResult, error) {
	return memory.ReflectResult{}, errors.New("engine unavailable")
}

func TestMemorySearchFallsBackToTheLocalIndex(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	owner := createSpaceTestUser(ctx, t, service, "fallback-owner", store.RoleUser)
	projectTestMemo(t, service, "memo-fallback", owner.ID, "The backup contact is AX-9911.")

	service.MemoryEngine = failingEngine{}
	response, err := service.SearchMemory(userCtx(ctx, owner.ID), &apipb.SearchMemoryRequest{Query: "AX-9911"})
	require.NoError(t, err)
	require.NotEmpty(t, response.Hits)
	require.Equal(t, "memo-fallback", response.Hits[0].SourceUid)
	require.False(t, response.EmbeddingUsed)
}

func TestMemoryDreamFallsBackToTheLocalQueue(t *testing.T) {
	service := newMemoryTestService(t)
	ctx := context.Background()
	owner := createSpaceTestUser(ctx, t, service, "fallback-owner", store.RoleUser)

	service.MemoryEngine = failingEngine{}
	dream, err := service.RunDream(userCtx(ctx, owner.ID), &apipb.RunDreamRequest{Space: memory.DefaultSpaceUID})
	require.NoError(t, err)
	require.NotEmpty(t, dream.Uid)
}
