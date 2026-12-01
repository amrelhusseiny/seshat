package test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func TestMemoStatsAggregatesWithoutLoadingMemos(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	defer ts.Close()

	user, err := createTestingHostUser(ctx, ts)
	require.NoError(t, err)

	creates := []*store.Memo{
		{
			UID:        "stats-one",
			CreatorID:  user.ID,
			Content:    "first",
			Visibility: store.Public,
			Payload: &storepb.MemoPayload{
				Tags:     []string{"alpha", "beta", "alpha"},
				Property: &storepb.MemoPayload_Property{HasLink: true},
			},
		},
		{
			UID:        "stats-two",
			CreatorID:  user.ID,
			Content:    "second",
			Visibility: store.Public,
			Payload: &storepb.MemoPayload{
				Tags:     []string{"beta"},
				Property: &storepb.MemoPayload_Property{HasCode: true, HasTaskList: true},
			},
		},
		{
			UID:        "stats-three",
			CreatorID:  user.ID,
			Content:    "third",
			Visibility: store.Public,
			Payload: &storepb.MemoPayload{
				Tags:     []string{"gamma"},
				Property: &storepb.MemoPayload_Property{HasIncompleteTasks: true},
			},
		},
		{
			UID:        "stats-private",
			CreatorID:  user.ID,
			Content:    "private",
			Visibility: store.Private,
			Payload:    &storepb.MemoPayload{Tags: []string{"hidden"}},
		},
	}
	for _, create := range creates {
		created, err := ts.CreateMemo(ctx, create)
		require.NoError(t, err)
		create.ID = created.ID
	}
	pinned := true
	require.NoError(t, ts.UpdateMemo(ctx, &store.UpdateMemo{ID: creates[0].ID, Pinned: &pinned}))

	normal := store.Normal
	accumulator, err := ts.ListMemoStats(ctx, &store.FindMemo{
		RowStatus: &normal,
		Access:    &store.MemoAccessScope{AllowPublic: true},
	})
	require.NoError(t, err)
	statsList := accumulator.List()
	require.Len(t, statsList, 1)

	stats := statsList[0]
	require.Equal(t, user.ID, stats.CreatorID)
	require.Equal(t, int32(3), stats.MemoCount)
	require.Equal(t, int32(1), stats.TagCounts["alpha"], "a repeated tag counts once per memo")
	require.Equal(t, int32(2), stats.TagCounts["beta"])
	require.Equal(t, int32(1), stats.TagCounts["gamma"])
	require.NotContains(t, stats.TagCounts, "hidden")
	require.Equal(t, int32(1), stats.LinkCount)
	require.Equal(t, int32(1), stats.CodeCount)
	require.Equal(t, int32(1), stats.TodoCount)
	require.Equal(t, int32(1), stats.UndoCount)
	require.Equal(t, []string{"stats-one"}, stats.PinnedUIDs)
	require.Len(t, stats.CreatedTs, 3)
	require.Len(t, stats.UpdatedTs, 3)

	// A filter that names the creator runs through the joined user row.
	filteredAccumulator, err := ts.ListMemoStats(ctx, &store.FindMemo{
		RowStatus: &normal,
		Access:    &store.MemoAccessScope{AllowPublic: true},
		Filters:   []string{`creator == "users/` + user.Username + `"`},
	})
	require.NoError(t, err)
	filtered := filteredAccumulator.List()
	require.Len(t, filtered, 1)
	require.Equal(t, int32(3), filtered[0].MemoCount)

	// The owner reading their own memos sees the private one too.
	ownerAccumulator, err := ts.ListMemoStats(ctx, &store.FindMemo{
		RowStatus: &normal,
		Access:    &store.MemoAccessScope{AllowPublic: true, UserID: &user.ID},
	})
	require.NoError(t, err)
	ownerStats := ownerAccumulator.List()
	require.Len(t, ownerStats, 1)
	require.Equal(t, int32(4), ownerStats[0].MemoCount)
	require.Equal(t, int32(1), ownerStats[0].TagCounts["hidden"])
}
