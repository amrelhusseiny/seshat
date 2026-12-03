package engine

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
)

func newEngineTest(t *testing.T) (*memory.Database, *Core) {
	t.Helper()
	db, err := memory.Open(filepath.Join(t.TempDir(), "memory.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.EnsureDefaultSpace(context.Background())
	require.NoError(t, err)
	require.NoError(t, db.EnsureProviderDefaults(context.Background()))
	core, err := New(db)
	require.NoError(t, err)
	return db, core
}

func project(t *testing.T, db *memory.Database, uid, text string, creatorID int32) {
	t.Helper()
	_, err := db.Project(context.Background(), memory.Projection{
		Kind:             memory.SourceKindMemo,
		SourceUID:        uid,
		SpaceUID:         memory.DefaultSpaceUID,
		CreatorID:        creatorID,
		ObservedVersion:  "1",
		OriginalHash:     "original-" + uid,
		SanitizedHash:    "sanitized-" + uid,
		SanitizerVersion: 1,
		Chunks:           chunk.Split(text, chunk.Options{}),
	})
	require.NoError(t, err)
}

func TestCoreRetainsRecallsAndReflects(t *testing.T) {
	db, core := newEngineTest(t)
	ctx := context.Background()
	project(t, db, "memo-core", "The office is in Berlin and the lease ends in June.", 7)
	require.Equal(t, "core", core.Name())

	retained, err := core.Retain(ctx, memory.RetainRequest{
		SpaceUID:   memory.DefaultSpaceUID,
		CreatorID:  7,
		Kind:       memory.MemoryKindFact,
		Title:      "Office",
		Content:    "The office is in Berlin.",
		Confidence: 0.9,
		Origin:     memory.MemoryOriginManual,
		Evidence:   []memory.EvidenceRef{{SourceKind: memory.SourceKindMemo, SourceUID: "memo-core"}},
		Actor:      memory.AuditEntry{ActorKind: memory.ActorUser, ActorID: "7", Interface: memory.InterfaceAPI},
	})
	require.NoError(t, err)
	require.NotEmpty(t, retained.UID)
	require.Equal(t, int64(1), retained.Version)

	detail, err := db.GetMemory(ctx, retained.UID)
	require.NoError(t, err)
	require.Len(t, detail.Evidence, 1)
	require.Len(t, detail.Versions, 1)

	recalled, err := core.Recall(ctx, memory.RecallRequest{Query: "Berlin"})
	require.NoError(t, err)
	require.NotEmpty(t, recalled.Hits)
	require.Equal(t, "memo-core", recalled.Hits[0].SourceUID)

	reflect, err := core.Reflect(ctx, memory.ReflectRequest{
		SpaceUID:    memory.DefaultSpaceUID,
		CreatorID:   7,
		InitiatedBy: memory.DreamInitiatedScoped,
		Actor:       memory.AuditEntry{ActorKind: memory.ActorUser, ActorID: "7", Interface: memory.InterfaceAPI},
	})
	require.NoError(t, err)
	require.NotEmpty(t, reflect.DreamUID)
	dream, err := db.GetDreamRow(ctx, reflect.DreamUID)
	require.NoError(t, err)
	require.Equal(t, memory.DreamStateQueued, dream.State)
}

func TestCoreRecallSurvivesABrokenEmbeddingProvider(t *testing.T) {
	db, core := newEngineTest(t)
	ctx := context.Background()
	project(t, db, "memo-broken-provider", "A contract number is AX-4471.", 3)

	// The provider points at a closed port and its credential is absent. Building
	// the gateway fails, which must cost the vector ranking and nothing else.
	config, err := db.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	require.NoError(t, err)
	require.NotNil(t, config)
	config.Enabled = true
	config.Provider = "openai_compatible"
	config.BaseURL = "http://127.0.0.1:1"
	config.Model = "test"
	config.CredentialEnv = "MEMORY_TEST_MISSING_KEY"
	_, err = db.UpdateProviderConfig(ctx, *config, memory.AuditEntry{ActorKind: memory.ActorSystem, ActorID: "test", Interface: memory.InterfaceSystem})
	require.NoError(t, err)

	recalled, err := core.Recall(ctx, memory.RecallRequest{Query: "AX-4471"})
	require.NoError(t, err)
	require.NotEmpty(t, recalled.Hits)
	require.False(t, recalled.EmbeddingUsed)
}

func TestCoreRetainRequiresContent(t *testing.T) {
	_, core := newEngineTest(t)
	_, err := core.Retain(context.Background(), memory.RetainRequest{Title: "No body"})
	require.Error(t, err)
	_, err = core.Recall(context.Background(), memory.RecallRequest{Query: "  "})
	require.Error(t, err)
}

func TestCoreSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	db, err := memory.Open(path)
	require.NoError(t, err)
	_, err = db.EnsureDefaultSpace(context.Background())
	require.NoError(t, err)
	core, err := New(db)
	require.NoError(t, err)
	project(t, db, "memo-reopen", "A durable fact.", 1)
	_, err = core.Retain(context.Background(), memory.RetainRequest{
		SpaceUID:  memory.DefaultSpaceUID,
		CreatorID: 1,
		Kind:      memory.MemoryKindNote,
		Title:     "Durable",
		Content:   "A durable fact.",
		Origin:    memory.MemoryOriginManual,
		Actor:     memory.AuditEntry{ActorKind: memory.ActorUser, ActorID: "1", Interface: memory.InterfaceAPI},
	})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	reopened, err := memory.Open(path)
	require.NoError(t, err)
	defer reopened.Close()
	version, err := reopened.SchemaVersion(context.Background())
	require.NoError(t, err)
	require.Equal(t, "05", version)
	memories, err := reopened.ListMemories(context.Background(), memory.FindMemories{SpaceUID: memory.DefaultSpaceUID})
	require.NoError(t, err)
	require.Len(t, memories, 1)
}

func TestNewRequiresDatabase(t *testing.T) {
	_, err := New(nil)
	require.Error(t, err)
}

// BenchmarkCoreRecall measures a hybrid query over a personal-sized corpus.
// Vectors are absent, so this is the floor an installation without a provider
// gets; it must stay comfortably interactive.
func BenchmarkCoreRecall(b *testing.B) {
	db, err := memory.Open(filepath.Join(b.TempDir(), "memory.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	if _, err := db.EnsureDefaultSpace(ctx); err != nil {
		b.Fatal(err)
	}
	core, err := New(db)
	if err != nil {
		b.Fatal(err)
	}
	for index := range 500 {
		uid := "memo-bench-" + string(rune('a'+index%26)) + "-" + string(rune('a'+index/26))
		text := "Project note number " + uid + " mentions the Berlin office and its lease."
		if _, err := db.Project(ctx, memory.Projection{
			Kind:             memory.SourceKindMemo,
			SourceUID:        uid,
			SpaceUID:         memory.DefaultSpaceUID,
			CreatorID:        1,
			ObservedVersion:  "1",
			OriginalHash:     "original-" + uid,
			SanitizedHash:    "sanitized-" + uid,
			SanitizerVersion: 1,
			Chunks:           chunk.Split(text, chunk.Options{}),
		}); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for range b.N {
		if _, err := core.Recall(ctx, memory.RecallRequest{Query: "Berlin office", Limit: 20}); err != nil {
			b.Fatal(err)
		}
	}
}
