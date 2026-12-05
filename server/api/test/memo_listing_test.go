package test

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	apipb "github.com/usememos/memos/proto/gen/api"
)

func TestListMemosSnippetHeader(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()

	user, err := ts.CreateHostUser(ctx, "snippet-header")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)
	_, err = ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{
		Content:    "# Heading\n\nBody text",
		Visibility: apipb.Visibility_PRIVATE,
	}})
	require.NoError(t, err)

	withSnippets, err := ts.Service.ListMemos(userCtx, &apipb.ListMemosRequest{})
	require.NoError(t, err)
	require.Len(t, withSnippets.Memos, 1)
	require.NotEmpty(t, withSnippets.Memos[0].Snippet)
	require.NotEmpty(t, withSnippets.Memos[0].Content)

	withoutSnippetsCtx := metadata.NewIncomingContext(userCtx, metadata.Pairs("x-memos-include-snippets", "false"))
	withoutSnippets, err := ts.Service.ListMemos(withoutSnippetsCtx, &apipb.ListMemosRequest{})
	require.NoError(t, err)
	require.Len(t, withoutSnippets.Memos, 1)
	require.Empty(t, withoutSnippets.Memos[0].Snippet)
	require.NotEmpty(t, withoutSnippets.Memos[0].Content, "the full content still travels")
}

func TestListMemosKeysetPagination(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()

	user, err := ts.CreateHostUser(ctx, "keyset-pages")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)
	for _, uid := range []string{"page-a", "page-b", "page-c", "page-d", "page-e"} {
		memo, err := ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{
			Content:    uid,
			Visibility: apipb.Visibility_PRIVATE,
		}})
		require.NoError(t, err)
		require.NotEmpty(t, memo.Name)
	}

	first, err := ts.Service.ListMemos(userCtx, &apipb.ListMemosRequest{PageSize: 2})
	require.NoError(t, err)
	require.Len(t, first.Memos, 2)
	require.NotEmpty(t, first.NextPageToken)

	seen := map[string]bool{}
	for _, memo := range first.Memos {
		seen[memo.Name] = true
	}
	token := first.NextPageToken
	for token != "" {
		page, err := ts.Service.ListMemos(userCtx, &apipb.ListMemosRequest{PageToken: token})
		require.NoError(t, err)
		require.NotEmpty(t, page.Memos)
		for _, memo := range page.Memos {
			require.False(t, seen[memo.Name], "a memo appeared on two pages")
			seen[memo.Name] = true
		}
		token = page.NextPageToken
	}
	require.Len(t, seen, 5)

	// A token issued by an older server is still understood.
	legacyBytes, err := proto.Marshal(&apipb.PageToken{Limit: 2, Offset: 2})
	require.NoError(t, err)
	legacy, err := ts.Service.ListMemos(userCtx, &apipb.ListMemosRequest{
		PageToken: base64.StdEncoding.EncodeToString(legacyBytes),
	})
	require.NoError(t, err)
	require.Len(t, legacy.Memos, 2)
	for _, memo := range legacy.Memos {
		require.True(t, seen[memo.Name])
	}
}

func TestListMemosPinnedOrderingKeepsOffsetTokens(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()

	user, err := ts.CreateHostUser(ctx, "pinned-pages")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)
	for range 3 {
		_, err := ts.Service.CreateMemo(userCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{
			Content:    "pinned page memo",
			Visibility: apipb.Visibility_PRIVATE,
		}})
		require.NoError(t, err)
	}

	first, err := ts.Service.ListMemos(userCtx, &apipb.ListMemosRequest{PageSize: 1, OrderBy: "pinned"})
	require.NoError(t, err)
	require.NotEmpty(t, first.NextPageToken)

	// A keyset token would continue a time ordering; pinned pages keep using
	// offsets, so asking for a pinned ordering with a keyset token is rejected
	// rather than silently skipping rows.
	keyset, err := ts.Service.ListMemos(userCtx, &apipb.ListMemosRequest{PageSize: 1})
	require.NoError(t, err)
	require.NotEmpty(t, keyset.NextPageToken)
	_, err = ts.Service.ListMemos(userCtx, &apipb.ListMemosRequest{OrderBy: "pinned", PageToken: keyset.NextPageToken})
	require.Error(t, err)
}
