package api

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

const (
	// DefaultPageSize is the default page size for requests.
	DefaultPageSize = 50
	// MaxPageSize is the maximum page size for requests.
	MaxPageSize = 1000
)

func convertStateFromStore(rowStatus store.RowStatus) apipb.State {
	switch rowStatus {
	case store.Normal:
		return apipb.State_NORMAL
	case store.Archived:
		return apipb.State_ARCHIVED
	default:
		return apipb.State_STATE_UNSPECIFIED
	}
}

func convertStateToStore(state apipb.State) store.RowStatus {
	switch state {
	case apipb.State_ARCHIVED:
		return store.Archived
	default:
		return store.Normal
	}
}

func getPageToken(limit int, offset int) (string, error) {
	return marshalPageToken(&apipb.PageToken{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
}

// memoKeysetTokenPrefix marks a page token that continues from a sort key
// rather than an offset. Standard base64 has no dot, so a prefixed token can
// never be mistaken for a protobuf-encoded offset token.
const memoKeysetTokenPrefix = "memo1."

// getMemoKeysetPageToken builds an opaque token that continues after the given
// sort key. It carries the page size too, because the next request sends only
// the token.
func getMemoKeysetPageToken(limit int, cursor string) string {
	payload := fmt.Sprintf("%d:%s", limit, cursor)
	return memoKeysetTokenPrefix + base64.RawURLEncoding.EncodeToString([]byte(payload))
}

// parseMemoKeysetPageToken decodes a token built by getMemoKeysetPageToken.
// The boolean reports whether the token has the keyset format at all, which
// lets ListMemos keep accepting older offset tokens.
func parseMemoKeysetPageToken(token string) (int, string, bool, error) {
	if !strings.HasPrefix(token, memoKeysetTokenPrefix) {
		return 0, "", false, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, memoKeysetTokenPrefix))
	if err != nil {
		return 0, "", true, errors.Wrap(err, "malformed cursor")
	}
	limitPart, cursor, ok := strings.Cut(string(raw), ":")
	if !ok {
		return 0, "", true, errors.New("malformed cursor")
	}
	limit, err := strconv.Atoi(limitPart)
	if err != nil || limit <= 0 {
		return 0, "", true, errors.New("malformed cursor limit")
	}
	return limit, cursor, true, nil
}

// includeSnippetsHeader lets a client ask the server to leave Memo.snippet
// empty, saving a Markdown parse per memo in list responses that render the
// full content. An absent header keeps snippets, so older clients are
// unaffected.
const includeSnippetsHeader = "x-memos-include-snippets"

// shouldIncludeSnippets reports whether the caller wants snippets computed.
func shouldIncludeSnippets(ctx context.Context) bool {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return true
	}
	for _, value := range md.Get(includeSnippetsHeader) {
		if strings.EqualFold(value, "false") {
			return false
		}
	}
	return true
}

func normalizePageSize(pageSize int32) int {
	limit := int(pageSize)
	if limit <= 0 {
		return DefaultPageSize
	}
	if limit > MaxPageSize {
		return MaxPageSize
	}
	return limit
}

func marshalPageToken(pageToken *apipb.PageToken) (string, error) {
	b, err := proto.Marshal(pageToken)
	if err != nil {
		return "", errors.Wrapf(err, "failed to marshal page token")
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func unmarshalPageToken(s string, pageToken *apipb.PageToken) error {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return errors.Wrapf(err, "failed to decode page token")
	}
	if err := proto.Unmarshal(b, pageToken); err != nil {
		return errors.Wrapf(err, "failed to unmarshal page token")
	}
	return nil
}
