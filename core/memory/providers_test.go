package memory

import (
	"context"
	"testing"

	"github.com/usememos/memos/core/memory/provider"
)

func newProviderTestDatabase(t *testing.T) *Database {
	t.Helper()
	db := newTestDatabase(t)
	if err := db.EnsureProviderDefaults(context.Background()); err != nil {
		t.Fatalf("ensure provider defaults: %v", err)
	}
	return db
}

func TestProviderDefaultsAreDisabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newProviderTestDatabase(t)
	configs, err := db.ListProviderConfigs(ctx)
	if err != nil {
		t.Fatalf("list configs: %v", err)
	}
	if len(configs) != 3 {
		t.Fatalf("configs = %d, want 3", len(configs))
	}
	for _, config := range configs {
		if config.Enabled {
			t.Fatalf("provider %s is enabled by default", config.Kind)
		}
		if config.MaxConcurrency != 1 || config.WorkerCount != 1 {
			t.Fatalf("provider %s defaults = %+v", config.Kind, config)
		}
		if config.CredentialEnv == "" {
			t.Fatalf("provider %s has no credential env name", config.Kind)
		}
	}
	gateway, err := db.BuildGateway(ctx, ProviderKindEmbedding)
	if err != nil {
		t.Fatalf("build gateway: %v", err)
	}
	if gateway != nil {
		t.Fatal("disabled provider built a gateway")
	}
}

func TestUpdateProviderConfigEnablesAndResolvesCredential(t *testing.T) {
	ctx := context.Background()
	db := newProviderTestDatabase(t)
	t.Setenv("MEMORY_TEST_EMBEDDING_KEY", "secret-from-env")
	config := loadProviderConfig(t, db, ProviderKindEmbedding)
	config.Provider = provider.OpenAICompatibleProviderName
	config.BaseURL = "https://example.invalid/v1"
	config.Model = "embed-small"
	config.Dimensions = 3
	config.CredentialEnv = "MEMORY_TEST_EMBEDDING_KEY"
	config.Enabled = true
	updated, err := db.UpdateProviderConfig(ctx, *config, AuditEntry{
		ActorKind: ActorUser,
		ActorID:   "users/1",
		Interface: InterfaceAPI,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !updated.Enabled || updated.Generation != 2 {
		t.Fatalf("updated = %+v, want enabled in generation 2", updated)
	}
	gateway, err := db.BuildGateway(ctx, ProviderKindEmbedding)
	if err != nil || gateway == nil {
		t.Fatalf("build gateway = %v, err = %v", gateway, err)
	}
	if gateway.Settings().APIKey != "secret-from-env" {
		t.Fatal("gateway did not resolve the credential from the environment")
	}
	events, err := db.ListAudit(ctx, FindAudit{TargetKind: stringPtr("provider")})
	if err != nil || len(events) != 1 {
		t.Fatalf("provider audit = %+v, err = %v", events, err)
	}
	if events[0].Detail == "" || events[0].Detail == "{}" {
		t.Fatal("provider audit has no detail")
	}
}

func TestChangingVectorSpaceClearsVectorsAndQueuesBackfill(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newProviderTestDatabase(t)
	if _, err := db.Project(ctx, testProjection("memo-1", "hello")); err != nil {
		t.Fatalf("project: %v", err)
	}
	config := enableFakeEmbedding(t, db)
	if err := db.PutEmbedding(ctx, Embedding{
		ChunkID: 1, SourceID: 1, Generation: config.Generation,
		Provider: config.Provider, Model: config.Model, Dimensions: 4,
		Vector: []float32{1, 0, 0, 0},
	}, EmbeddingKey{TextHash: "hash", Generation: config.Generation, Provider: config.Provider, Model: config.Model, Dimensions: 4}); err != nil {
		t.Fatalf("put embedding: %v", err)
	}
	if count, err := db.CountEmbeddings(ctx); err != nil || count != 1 {
		t.Fatalf("embeddings = %d, err = %v", count, err)
	}
	config.Model = "fake-embed-v2"
	updated, err := db.UpdateProviderConfig(ctx, *config, AuditEntry{ActorKind: ActorUser, Interface: InterfaceAPI})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Generation != config.Generation+1 {
		t.Fatalf("generation = %d, want %d", updated.Generation, config.Generation+1)
	}
	if count, err := db.CountEmbeddings(ctx); err != nil || count != 0 {
		t.Fatalf("old generation embeddings = %d, err = %v", count, err)
	}
	if count, err := db.CountEmbeddingCache(ctx); err != nil || count != 0 {
		t.Fatalf("old generation cache = %d, err = %v", count, err)
	}
	kind := JobKindEmbed
	jobs, err := db.ListJobs(ctx, FindJobs{Kind: &kind})
	if err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	queued := 0
	for _, job := range jobs {
		if job.State == JobStateQueued {
			queued++
		}
	}
	if queued != 1 {
		t.Fatalf("queued embed jobs = %d, want 1 (jobs: %+v)", queued, jobs)
	}
}

func TestPruneEmbeddingCacheRemovesUnreferencedEntries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newProviderTestDatabase(t)
	result, err := db.Project(ctx, testProjection("memo-1", "hello"))
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	chunks, err := db.ListSourceChunks(ctx, result.Source.ID)
	if err != nil || len(chunks) != 1 {
		t.Fatalf("chunks = %+v, err = %v", chunks, err)
	}
	key := EmbeddingKey{TextHash: chunks[0].Hash, Generation: 1, Provider: "fake", Model: "fake", Dimensions: 2}
	if err := db.PutEmbedding(ctx, Embedding{
		ChunkID: chunks[0].ID, SourceID: result.Source.ID, Generation: 1,
		Provider: "fake", Model: "fake", Dimensions: 2, Vector: []float32{1, 0},
	}, key); err != nil {
		t.Fatalf("put embedding: %v", err)
	}
	if count, err := db.CountEmbeddingCache(ctx); err != nil || count != 1 {
		t.Fatalf("cache = %d, err = %v", count, err)
	}
	if _, err := db.DB().ExecContext(ctx, `DELETE FROM chunk WHERE source_id = ?`, result.Source.ID); err != nil {
		t.Fatalf("delete chunks: %v", err)
	}
	removed, err := db.PruneEmbeddingCache(ctx)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if count, err := db.CountEmbeddingCache(ctx); err != nil || count != 0 {
		t.Fatalf("cache after prune = %d, err = %v", count, err)
	}
}

func TestProviderConfigRejectsInvalidSettings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := newProviderTestDatabase(t)
	config := loadProviderConfig(t, db, ProviderKindEmbedding)
	config.Enabled = true
	if _, err := db.UpdateProviderConfig(ctx, *config, AuditEntry{ActorKind: ActorUser, Interface: InterfaceAPI}); err == nil {
		t.Fatal("enabled provider without a model was accepted")
	}
	config = loadProviderConfig(t, db, ProviderKindEmbedding)
	config.MaxConcurrency = 0
	if _, err := db.UpdateProviderConfig(ctx, *config, AuditEntry{ActorKind: ActorUser, Interface: InterfaceAPI}); err == nil {
		t.Fatal("max concurrency 0 was accepted")
	}
}

func loadProviderConfig(t *testing.T, db *Database, kind ProviderKind) *ProviderConfig {
	t.Helper()
	config, err := db.GetProviderConfig(context.Background(), kind)
	if err != nil || config == nil {
		t.Fatalf("get provider config %s = %+v, err = %v", kind, config, err)
	}
	return config
}

func enableFakeEmbedding(t *testing.T, db *Database) *ProviderConfig {
	t.Helper()
	config := loadProviderConfig(t, db, ProviderKindEmbedding)
	config.Provider = provider.FakeProviderName
	config.Model = "fake-embed"
	config.Dimensions = 4
	config.BatchSize = 2
	config.Enabled = true
	updated, err := db.UpdateProviderConfig(context.Background(), *config, AuditEntry{
		ActorKind: ActorUser,
		Interface: InterfaceAPI,
	})
	if err != nil {
		t.Fatalf("enable fake embedding: %v", err)
	}
	return updated
}
