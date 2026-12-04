package test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/internal/contentcodec"
	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/store"
	memodb "github.com/usememos/memos/store/db"
)

// openCompressedTestingStore opens a fresh SQLite store with the given content
// compression setting, independently of the ambient DRIVER setting.
func openCompressedTestingStore(ctx context.Context, t *testing.T, p *profile.Profile, compress bool) *store.Store {
	t.Helper()
	p.MemoContentCompression = compress
	driver, err := memodb.NewDBDriver(p)
	require.NoError(t, err)
	ts := store.New(driver, p)
	require.NoError(t, ts.Migrate(ctx))
	t.Cleanup(func() { _ = ts.Close() })
	return ts
}

func TestMemoContentCompressionRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := getTestingProfileForDriver(t, "sqlite")
	ts := openCompressedTestingStore(ctx, t, p, true)
	user, err := createTestingHostUser(ctx, ts)
	require.NoError(t, err)

	content := "# A long memo\n\n" + strings.Repeat("Compression stores this line once and repeats it cheaply. ", 200) + "\nneedle-in-compressed-text"
	memo, err := ts.CreateMemo(ctx, &store.Memo{
		UID:        "compressed-memo",
		CreatorID:  user.ID,
		Content:    content,
		Visibility: store.Private,
	})
	require.NoError(t, err)

	// The row on disk must be the envelope, not the Markdown.
	var stored []byte
	require.NoError(t, ts.GetDriver().GetDB().QueryRowContext(ctx, "SELECT `content` FROM `memo` WHERE `id` = ?", memo.ID).Scan(&stored))
	require.True(t, contentcodec.IsCompressed(stored), "large memo should be stored compressed")
	require.Less(t, len(stored), len(content))

	// Every read path must return the Markdown.
	got, err := ts.GetMemo(ctx, &store.FindMemo{ID: &memo.ID})
	require.NoError(t, err)
	require.Equal(t, content, got.Content)

	list, err := ts.ListMemos(ctx, &store.FindMemo{CreatorID: &user.ID})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, content, list[0].Content)

	// SQL filters run through memos_content_text, so search still sees text.
	matched, err := ts.ListMemos(ctx, &store.FindMemo{Filters: []string{`content.contains("needle-in-compressed-text")`}})
	require.NoError(t, err)
	require.Len(t, matched, 1)

	// An update writes the new value through the same envelope.
	updated := strings.Repeat("updated body ", 100)
	require.NoError(t, ts.UpdateMemo(ctx, &store.UpdateMemo{ID: memo.ID, Content: &updated}))
	got, err = ts.GetMemo(ctx, &store.FindMemo{ID: &memo.ID})
	require.NoError(t, err)
	require.Equal(t, updated, got.Content)

	// The guarded payload refresh compares decoded text, so it still matches
	// a compressed row.
	require.NoError(t, ts.RefreshMemoDerivedPayload(ctx, &store.RefreshMemoDerivedPayload{
		ID:      memo.ID,
		Content: updated,
		Tags:    []string{"compressed"},
	}))
	got, err = ts.GetMemo(ctx, &store.FindMemo{ID: &memo.ID})
	require.NoError(t, err)
	require.Equal(t, []string{"compressed"}, got.Payload.Tags)
}

func TestMemoContentCompressionKeepsLegacyPlaintext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := getTestingProfileForDriver(t, "sqlite")
	ts := openCompressedTestingStore(ctx, t, p, true)
	user, err := createTestingHostUser(ctx, ts)
	require.NoError(t, err)

	// Simulate a row written before compression existed.
	plain := strings.Repeat("legacy plain row ", 100)
	memo, err := ts.CreateMemo(ctx, &store.Memo{
		UID:        "legacy-memo",
		CreatorID:  user.ID,
		Content:    plain,
		Visibility: store.Private,
	})
	require.NoError(t, err)
	_, err = ts.GetDriver().GetDB().ExecContext(ctx, "UPDATE `memo` SET `content` = ? WHERE `id` = ?", plain, memo.ID)
	require.NoError(t, err)

	got, err := ts.GetMemo(ctx, &store.FindMemo{ID: &memo.ID})
	require.NoError(t, err)
	require.Equal(t, plain, got.Content)
}

func TestMemoContentReadsWithoutCompressionSetting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := getTestingProfileForDriver(t, "sqlite")
	ts := openCompressedTestingStore(ctx, t, p, true)
	user, err := createTestingHostUser(ctx, ts)
	require.NoError(t, err)

	content := strings.Repeat("read me after the setting is off ", 100)
	memo, err := ts.CreateMemo(ctx, &store.Memo{
		UID:        "setting-off-memo",
		CreatorID:  user.ID,
		Content:    content,
		Visibility: store.Private,
	})
	require.NoError(t, err)

	var stored []byte
	require.NoError(t, ts.GetDriver().GetDB().QueryRowContext(ctx, "SELECT `content` FROM `memo` WHERE `id` = ?", memo.ID).Scan(&stored))
	require.True(t, contentcodec.IsCompressed(stored))

	// Reopen the same file with compression disabled. Reads must still work,
	// which is what makes turning the flag off non-destructive.
	ts2 := openCompressedTestingStore(ctx, t, p, false)
	got, err := ts2.GetMemo(ctx, &store.FindMemo{ID: &memo.ID})
	require.NoError(t, err)
	require.Equal(t, content, got.Content)
}
