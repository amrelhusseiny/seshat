package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	apipb "github.com/usememos/memos/proto/gen/api"
)

func TestNormalizePageSize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		pageSize int32
		want     int
	}{
		{
			name:     "default for zero",
			pageSize: 0,
			want:     DefaultPageSize,
		},
		{
			name:     "default for negative",
			pageSize: -1,
			want:     DefaultPageSize,
		},
		{
			name:     "preserves valid size",
			pageSize: 42,
			want:     42,
		},
		{
			name:     "clamps oversized size",
			pageSize: int32(MaxPageSize + 1),
			want:     MaxPageSize,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, normalizePageSize(tt.pageSize))
		})
	}
}

func TestMemoKeysetPageTokenRoundTrip(t *testing.T) {
	t.Parallel()

	token := getMemoKeysetPageToken(50, "created:1700000000:42")
	require.Contains(t, token, memoKeysetTokenPrefix)

	limit, cursor, isKeyset, err := parseMemoKeysetPageToken(token)
	require.NoError(t, err)
	require.True(t, isKeyset)
	require.Equal(t, 50, limit)
	require.Equal(t, "created:1700000000:42", cursor)
}

func TestMemoKeysetPageTokenRejectsMalformed(t *testing.T) {
	t.Parallel()

	for _, token := range []string{
		memoKeysetTokenPrefix + "not base64!",
		memoKeysetTokenPrefix,
		memoKeysetTokenPrefix + "Zm9v",         // no colon
		memoKeysetTokenPrefix + "MDpjcmVhdGVk", // zero limit
		memoKeysetTokenPrefix + "eDpjcmVhdGVk", // non-numeric limit
	} {
		_, _, isKeyset, err := parseMemoKeysetPageToken(token)
		require.True(t, isKeyset, token)
		require.Error(t, err, token)
	}
}

// TestOffsetPageTokenStillAccepted keeps old tokens working: a client that
// paginated against an earlier server sends a base64 protobuf token.
func TestOffsetPageTokenStillAccepted(t *testing.T) {
	t.Parallel()

	token, err := getPageToken(50, 100)
	require.NoError(t, err)

	_, _, isKeyset, err := parseMemoKeysetPageToken(token)
	require.NoError(t, err)
	require.False(t, isKeyset)

	var pageToken apipb.PageToken
	require.NoError(t, unmarshalPageToken(token, &pageToken))
	require.Equal(t, int32(50), pageToken.Limit)
	require.Equal(t, int32(100), pageToken.Offset)
}

func TestGatewayForwardsIncludeSnippetsHeader(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"X-Memos-Include-Snippets", "x-memos-include-snippets"} {
		metadataKey, ok := gatewayIncomingHeaderMatcher(key)
		require.True(t, ok, key)
		require.Equal(t, includeSnippetsHeader, metadataKey)
	}
}

func TestShouldIncludeSnippets(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		headers []string
		want    bool
	}{
		{"no metadata", nil, true},
		{"header absent", []string{"user-agent", "test"}, true},
		{"explicit true", []string{includeSnippetsHeader, "true"}, true},
		{"explicit false", []string{includeSnippetsHeader, "false"}, false},
		{"case insensitive", []string{includeSnippetsHeader, "FALSE"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			if tt.headers != nil {
				ctx = metadata.NewIncomingContext(ctx, metadata.Pairs(tt.headers...))
			}
			require.Equal(t, tt.want, shouldIncludeSnippets(ctx))
		})
	}
}
