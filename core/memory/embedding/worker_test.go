package embedding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
	"github.com/usememos/memos/core/memory/provider"
	"github.com/usememos/memos/core/memory/sanitize"
)

type fixture struct {
	db      *memory.Database
	worker  *Worker
	gateway *provider.Gateway
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	db, err := memory.Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open memory database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.EnsureDefaultSpace(ctx); err != nil {
		t.Fatalf("ensure default space: %v", err)
	}
	if err := db.EnsureProviderDefaults(ctx); err != nil {
		t.Fatalf("ensure provider defaults: %v", err)
	}
	config, err := db.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	if err != nil || config == nil {
		t.Fatalf("get provider config = %+v, err = %v", config, err)
	}
	config.Provider = provider.FakeProviderName
	config.Model = "fake-embed"
	config.Dimensions = 8
	config.BatchSize = 4
	config.Enabled = true
	if _, err := db.UpdateProviderConfig(ctx, *config, memory.AuditEntry{
		ActorKind: memory.ActorUser,
		Interface: memory.InterfaceAPI,
	}); err != nil {
		t.Fatalf("enable embedding: %v", err)
	}
	gateway, err := db.BuildGateway(ctx, memory.ProviderKindEmbedding)
	if err != nil || gateway == nil {
		t.Fatalf("build gateway = %v, err = %v", gateway, err)
	}
	return &fixture{db: db, worker: New(db, gateway), gateway: gateway}
}

func (f *fixture) project(t *testing.T, uid, text, version string) *memory.ProjectionResult {
	t.Helper()
	result, err := f.db.Project(context.Background(), memory.Projection{
		Kind:             memory.SourceKindMemo,
		SourceUID:        uid,
		SpaceUID:         memory.DefaultSpaceUID,
		CreatorID:        1,
		ObservedVersion:  version,
		OriginalHash:     "original-" + version,
		SanitizedHash:    "sanitized-" + version,
		SanitizerVersion: sanitize.Version,
		Chunks:           chunk.Split(text, chunk.Options{MaxRunes: 24}),
		CreateJobs:       true,
	})
	if err != nil {
		t.Fatalf("project %s: %v", uid, err)
	}
	return result
}

func (f *fixture) claim(t *testing.T) *memory.Job {
	t.Helper()
	job, err := f.db.ClaimNextJob(context.Background(), []memory.JobKind{memory.JobKindEmbed}, time.Now())
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if job == nil {
		t.Fatal("no embedding job was queued")
	}
	return job
}

func TestWorkerEmbedsChunksAndCommitsGeneration(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	result := f.project(t, "memo-1", "first paragraph\n\nsecond paragraph", "100")
	job := f.claim(t)
	if err := f.worker.ProcessJob(context.Background(), job); err != nil {
		t.Fatalf("process: %v", err)
	}
	stored, err := f.db.GetJob(context.Background(), job.ID)
	if err != nil || stored.State != memory.JobStateDone {
		t.Fatalf("job = %+v, err = %v", stored, err)
	}
	embeddings, err := f.db.CountSourceEmbeddings(context.Background(), result.Source.ID)
	if err != nil {
		t.Fatalf("count embeddings: %v", err)
	}
	if embeddings != 2 {
		t.Fatalf("embeddings = %d, want 2", embeddings)
	}
	current, err := f.db.HasCurrentEmbeddings(context.Background(), result.Source.ID, f.gateway.Settings().Generation)
	if err != nil || !current {
		t.Fatalf("current embeddings = %v, err = %v", current, err)
	}
	overview, err := f.db.GetOverview(context.Background())
	if err != nil || overview.Embeddings != 2 || overview.CachedVectors != 2 {
		t.Fatalf("overview = %+v, err = %v", overview, err)
	}
}

func TestWorkerReusesCacheAcrossSources(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	first := f.project(t, "memo-1", "identical text", "100")
	second := f.project(t, "memo-2", "identical text", "100")
	for range 2 {
		job := f.claim(t)
		if err := f.worker.ProcessJob(ctx, job); err != nil {
			t.Fatalf("process: %v", err)
		}
	}
	summary, err := f.db.GetUsageSummary(ctx, timeAtZero())
	if err != nil {
		t.Fatalf("usage summary: %v", err)
	}
	if summary.Requests != 1 {
		t.Fatalf("provider requests = %d, want one shared embedding", summary.Requests)
	}
	if summary.InputUnits == 0 {
		t.Fatal("provider usage did not record input units")
	}
	generation := f.gateway.Settings().Generation
	for _, result := range []*memory.ProjectionResult{first, second} {
		embeddings, err := f.db.CountSourceEmbeddings(ctx, result.Source.ID)
		if err != nil {
			t.Fatalf("count embeddings for %s: %v", result.Source.SourceUID, err)
		}
		if embeddings != 1 {
			t.Fatalf("%s embeddings = %d, want 1 even on a cache hit", result.Source.SourceUID, embeddings)
		}
		current, err := f.db.HasCurrentEmbeddings(ctx, result.Source.ID, generation)
		if err != nil || !current {
			t.Fatalf("%s current embeddings = %v, err = %v", result.Source.SourceUID, current, err)
		}
	}
	overview, err := f.db.GetOverview(ctx)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.Embeddings != 2 || overview.CachedVectors != 1 {
		t.Fatalf("overview embeddings/cached = %d/%d, want 2/1", overview.Embeddings, overview.CachedVectors)
	}
}

// TestWorkerAttachesCachedVectorToNewChunks covers a source that mixes one
// paragraph already in the cache with one new paragraph. Every chunk must end
// up with an embedding row, while only the new paragraph spends a request.
func TestWorkerAttachesCachedVectorToNewChunks(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	f.project(t, "memo-1", "alpha alpha alpha alpha", "100")
	if err := f.worker.ProcessJob(ctx, f.claim(t)); err != nil {
		t.Fatalf("process first: %v", err)
	}
	mixed := f.project(t, "memo-2", "alpha alpha alpha alpha\n\nbeta beta beta", "100")
	if err := f.worker.ProcessJob(ctx, f.claim(t)); err != nil {
		t.Fatalf("process mixed: %v", err)
	}
	embeddings, err := f.db.CountSourceEmbeddings(ctx, mixed.Source.ID)
	if err != nil {
		t.Fatalf("count embeddings: %v", err)
	}
	chunks, err := f.db.CountSourceChunks(ctx, mixed.Source.ID)
	if err != nil {
		t.Fatalf("count chunks: %v", err)
	}
	if embeddings != chunks {
		t.Fatalf("embeddings = %d, chunks = %d; a cache hit must still attach a vector", embeddings, chunks)
	}
	current, err := f.db.HasCurrentEmbeddings(ctx, mixed.Source.ID, f.gateway.Settings().Generation)
	if err != nil || !current {
		t.Fatalf("current embeddings = %v, err = %v", current, err)
	}
	summary, err := f.db.GetUsageSummary(ctx, timeAtZero())
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if summary.Requests != 2 {
		t.Fatalf("provider requests = %d, want one per distinct paragraph", summary.Requests)
	}
}

// TestWorkerSuppressesObsoleteJobWithoutProviderCall reproduces the v17/v18
// race: the job is claimed for v17, the source becomes v18, and the worker must
// close the job without a request.
func TestWorkerSuppressesObsoleteJobWithoutProviderCall(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.project(t, "memo-1", "version one", "100")
	stale := f.claim(t)
	f.project(t, "memo-1", "version two", "200")
	if err := f.worker.ProcessJob(context.Background(), stale); err != nil {
		t.Fatalf("process stale: %v", err)
	}
	stored, err := f.db.GetJob(context.Background(), stale.ID)
	if err != nil || stored.State != memory.JobStateSuperseded {
		t.Fatalf("stale job = %+v, err = %v", stored, err)
	}
	summary, err := f.db.GetUsageSummary(context.Background(), timeAtZero())
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if summary.Requests != 0 {
		t.Fatalf("stale job spent %d provider requests", summary.Requests)
	}
	current := f.claim(t)
	if err := f.worker.ProcessJob(context.Background(), current); err != nil {
		t.Fatalf("process current: %v", err)
	}
	summary, err = f.db.GetUsageSummary(context.Background(), timeAtZero())
	if err != nil || summary.Requests != 1 {
		t.Fatalf("usage after current job = %+v, err = %v", summary, err)
	}
}

func TestWorkerFailsAndClassifiesProviderErrors(t *testing.T) {
	f := newFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	t.Setenv("MEMORY_TEST_KEY", "key")
	ctx := context.Background()
	config, err := f.db.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	config.Provider = provider.OpenAICompatibleProviderName
	config.BaseURL = server.URL
	config.Model = "test-embed"
	config.Dimensions = 3
	config.CredentialEnv = "MEMORY_TEST_KEY"
	config.MaxRetries = 0
	config.Enabled = true
	if _, err := f.db.UpdateProviderConfig(ctx, *config, memory.AuditEntry{
		ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI,
	}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	gateway, err := f.db.BuildGateway(ctx, memory.ProviderKindEmbedding)
	if err != nil || gateway == nil {
		t.Fatalf("gateway = %v, err = %v", gateway, err)
	}
	worker := New(f.db, gateway)
	f.project(t, "memo-1", "hello", "100")
	job := f.claim(t)
	if err := worker.ProcessJob(ctx, job); err != nil {
		t.Fatalf("process: %v", err)
	}
	stored, err := f.db.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if stored.State != memory.JobStateRetryWait {
		t.Fatalf("job state = %s, want RETRY_WAIT", stored.State)
	}
	if stored.ErrorCode != string(provider.CodeProviderUnavailable) {
		t.Fatalf("error code = %q", stored.ErrorCode)
	}
	// Simulate exhausted attempts.
	stored.Attempts = maxAttempts
	if err := worker.ProcessJob(ctx, stored); err != nil {
		t.Fatalf("process exhausted: %v", err)
	}
	stored, err = f.db.GetJob(ctx, job.ID)
	if err != nil || stored.State != memory.JobStateFailed {
		t.Fatalf("exhausted job = %+v, err = %v", stored, err)
	}
	if stored.ErrorCode != string(provider.CodeProviderUnavailable) {
		t.Fatalf("exhausted error code = %q", stored.ErrorCode)
	}
}

func TestExcludingSourceRemovesVectorsAndCache(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	result := f.project(t, "memo-1", "private text", "100")
	job := f.claim(t)
	if err := f.worker.ProcessJob(context.Background(), job); err != nil {
		t.Fatalf("process: %v", err)
	}
	include := false
	if _, err := f.db.UpdateSourceControls(context.Background(), memory.SourceKindMemo, "memo-1",
		memory.SourceControls{IncludeInMemory: &include}, memory.AuditEntry{
			ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI,
		}); err != nil {
		t.Fatalf("exclude: %v", err)
	}
	if count, err := f.db.CountSourceEmbeddings(context.Background(), result.Source.ID); err != nil || count != 0 {
		t.Fatalf("embeddings after exclusion = %d, err = %v", count, err)
	}
	if count, err := f.db.CountEmbeddingCache(context.Background()); err != nil || count != 0 {
		t.Fatalf("cache after exclusion = %d, err = %v", count, err)
	}
}

func TestOpenAITransportParsesEmbeddings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body.Model != "test-embed" || len(body.Input) != 1 {
			t.Errorf("request body = %+v", body)
		}
		vector, _ := json.Marshal(map[string]any{
			"data":  []map[string]any{{"embedding": []float32{0.1, 0.2, 0.3}, "index": 0}},
			"usage": map[string]int{"prompt_tokens": 7},
		})
		_, _ = w.Write(vector)
	}))
	defer server.Close()
	f := newFixture(t)
	ctx := context.Background()
	t.Setenv("MEMORY_TEST_KEY", "key")
	config, err := f.db.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	config.Provider = provider.OpenAICompatibleProviderName
	config.BaseURL = server.URL
	config.Model = "test-embed"
	config.Dimensions = 3
	config.CredentialEnv = "MEMORY_TEST_KEY"
	config.Enabled = true
	if _, err := f.db.UpdateProviderConfig(ctx, *config, memory.AuditEntry{ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	gateway, err := f.db.BuildGateway(ctx, memory.ProviderKindEmbedding)
	if err != nil || gateway == nil {
		t.Fatalf("gateway = %v, err = %v", gateway, err)
	}
	f.project(t, "memo-1", "hello", "100")
	job, err := f.db.ClaimNextJob(ctx, []memory.JobKind{memory.JobKindEmbed}, time.Now())
	if err != nil || job == nil {
		t.Fatalf("claim = %+v, err = %v", job, err)
	}
	worker := New(f.db, gateway)
	if err := worker.ProcessJob(ctx, job); err != nil {
		t.Fatalf("process: %v", err)
	}
	stored, err := f.db.GetJob(ctx, job.ID)
	if err != nil || stored.State != memory.JobStateDone {
		t.Fatalf("job = %+v, err = %v", stored, err)
	}
}

func timeAtZero() time.Time {
	return time.Unix(0, 0)
}
