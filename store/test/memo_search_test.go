package test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/store"
)

// TestMemoSearchMatchesContent covers the indexed content search path: substrings
// in the middle of a word, case folding, punctuation that is special to FTS
// query syntax, and updates and deletes keeping the index in step.
func TestMemoSearchMatchesContent(t *testing.T) {
	t.Parallel()
	tc := NewMemoFilterTestContext(t)
	defer tc.Close()

	tc.CreateMemo(NewMemoBuilder("search-middle", tc.User.ID).Content("The quick brown fox"))
	tc.CreateMemo(NewMemoBuilder("search-case", tc.User.ID).Content("Meeting notes for CAFÉ owners"))
	tc.CreateMemo(NewMemoBuilder("search-hyphen", tc.User.ID).Content("zebra-unique-marker"))
	tc.CreateMemo(NewMemoBuilder("search-punctuation", tc.User.ID).Content("rate is 100% and a*b"))
	tc.CreateMemo(NewMemoBuilder("search-quote", tc.User.ID).Content(`he said "hello there"`))
	tc.CreateMemo(NewMemoBuilder("search-short", tc.User.ID).Content("ab"))

	for _, tt := range []struct {
		name   string
		filter string
		want   []string
	}{
		{"substring inside a word", `content.contains("uick bro")`, []string{"search-middle"}},
		{"case folded", `content.contains("café")`, []string{"search-case"}},
		{"hyphenated phrase", `content.contains("unique-marker")`, []string{"search-hyphen"}},
		{"percent is literal", `content.contains("100%")`, []string{"search-punctuation"}},
		{"asterisk is literal", `content.contains("a*b")`, []string{"search-punctuation"}},
		{"double quote is literal", `content.contains("hello there")`, []string{"search-quote"}},
		{"two characters still scan", `content.contains("ab")`, []string{"search-short"}},
		{"no match", `content.contains("absent-marker")`, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			memos := tc.ListWithFilter(tt.filter)
			require.ElementsMatch(t, tt.want, uids(memos))
		})
	}

	updated := tc.ListWithFilter(`content.contains("quick")`)
	require.Len(t, updated, 1)
	require.NoError(t, tc.Store.UpdateMemo(tc.Ctx, &store.UpdateMemo{
		ID:      updated[0].ID,
		Content: new("A slower brown fox"),
	}))
	require.Empty(t, tc.ListWithFilter(`content.contains("quick")`))
	require.Len(t, tc.ListWithFilter(`content.contains("slower")`), 1)

	deleted := tc.ListWithFilter(`content.contains("zebra-unique-marker")`)
	require.Len(t, deleted, 1)
	require.NoError(t, tc.Store.DeleteMemo(tc.Ctx, &store.DeleteMemo{ID: deleted[0].ID}))
	require.Empty(t, tc.ListWithFilter(`content.contains("zebra-unique-marker")`))
}

// TestMemoSearchBackfill rebuilds the index when its marker is missing, which
// is what an upgrade from a database without the index looks like.
func TestMemoSearchBackfill(t *testing.T) {
	t.Parallel()
	if getDriverFromEnv() != "sqlite" {
		t.Skip("the search index is SQLite-only")
	}
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	t.Cleanup(func() { require.NoError(t, ts.Close()) })
	user, err := createTestingHostUser(ctx, ts)
	require.NoError(t, err)
	memo, err := ts.CreateMemo(ctx, &store.Memo{
		UID:        "search-backfill",
		CreatorID:  user.ID,
		Content:    "backfill marker",
		Visibility: store.Private,
	})
	require.NoError(t, err)

	list := func() []*store.Memo {
		memos, err := ts.ListMemos(ctx, &store.FindMemo{Filters: []string{`content.contains("backfill marker")`}})
		require.NoError(t, err)
		return memos
	}
	require.Len(t, list(), 1)

	// Simulate an instance that predates the index: no rows and no marker.
	db := ts.GetDriver().GetDB()
	_, err = db.ExecContext(ctx, `DELETE FROM memo_fts`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `DELETE FROM memo_search_meta`)
	require.NoError(t, err)
	require.Empty(t, list())

	require.NoError(t, ts.Migrate(ctx))
	require.Len(t, list(), 1)
	require.Equal(t, memo.UID, list()[0].UID)
}

// TestMemoKeysetPagination walks pages by sort key and checks the tie-breaker
// keeps rows unique when timestamps repeat.
func TestMemoKeysetPagination(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	t.Cleanup(func() { require.NoError(t, ts.Close()) })
	user, err := createTestingHostUser(ctx, ts)
	require.NoError(t, err)

	// Insert in a fixed order so the ids used to break timestamp ties are
	// deterministic.
	for _, row := range []struct {
		uid string
		ts  int64
	}{
		{"keyset-a", 100},
		{"keyset-b", 100},
		{"keyset-c", 100},
		{"keyset-d", 90},
		{"keyset-e", 80},
	} {
		_, err := ts.CreateMemo(ctx, &store.Memo{
			UID:        row.uid,
			CreatorID:  user.ID,
			Content:    row.uid,
			Visibility: store.Private,
			CreatedTs:  row.ts,
			UpdatedTs:  row.ts,
		})
		require.NoError(t, err)
	}

	page := func(cursor *store.Memo, orderByUpdated, ascending bool) []*store.Memo {
		find := &store.FindMemo{
			OrderByUpdatedTs: orderByUpdated,
			OrderByTimeAsc:   ascending,
			Limit:            new(2),
		}
		if cursor != nil {
			if orderByUpdated {
				find.CursorUpdatedTs = &cursor.UpdatedTs
			} else {
				find.CursorCreatedTs = &cursor.CreatedTs
			}
			find.CursorID = &cursor.ID
		}
		memos, err := ts.ListMemos(ctx, find)
		require.NoError(t, err)
		return memos
	}

	// Descending creation time with ids breaking the tie: c, b, a, d, e by id DESC.
	wantDesc := []string{"keyset-c", "keyset-b", "keyset-a", "keyset-d", "keyset-e"}
	var gotDesc []string
	var cursor *store.Memo
	for {
		pageMemos := page(cursor, false, false)
		if len(pageMemos) == 0 {
			break
		}
		for _, memo := range pageMemos {
			gotDesc = append(gotDesc, memo.UID)
		}
		cursor = pageMemos[len(pageMemos)-1]
		require.LessOrEqual(t, len(gotDesc), len(wantDesc))
	}
	require.Equal(t, wantDesc, gotDesc)

	// Ascending creation time starts at the oldest; equal times still sort by
	// id DESC within the group.
	wantAsc := []string{"keyset-e", "keyset-d", "keyset-c", "keyset-b", "keyset-a"}
	var gotAsc []string
	cursor = nil
	for {
		pageMemos := page(cursor, false, true)
		if len(pageMemos) == 0 {
			break
		}
		for _, memo := range pageMemos {
			gotAsc = append(gotAsc, memo.UID)
		}
		cursor = pageMemos[len(pageMemos)-1]
	}
	require.Equal(t, wantAsc, gotAsc)

	// The updated time ordering has the same shape.
	firstPage := page(nil, true, false)
	require.Len(t, firstPage, 2)
	secondPage := page(firstPage[len(firstPage)-1], true, false)
	require.Len(t, secondPage, 2)
	seen := map[int32]bool{}
	for _, memo := range append(firstPage, secondPage...) {
		require.False(t, seen[memo.ID], "a row appeared on two pages")
		seen[memo.ID] = true
	}
}
