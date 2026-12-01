package retrieval_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
	"github.com/usememos/memos/core/memory/embedding"
	"github.com/usememos/memos/core/memory/provider"
	"github.com/usememos/memos/core/memory/retrieval"
	"github.com/usememos/memos/core/memory/sanitize"
)

type fixture struct {
	db      *memory.Database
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
	return &fixture{db: db}
}

// enableFakeEmbedding turns on the deterministic in-process provider.
func (f *fixture) enableFakeEmbedding(t *testing.T) *provider.Gateway {
	t.Helper()
	return f.configureEmbedding(t, provider.FakeProviderName, "", "fake-embed")
}

// configureEmbedding points the embedding role at a provider. An empty base
// URL means the fake provider.
func (f *fixture) configureEmbedding(t *testing.T, name, baseURL, model string) *provider.Gateway {
	t.Helper()
	ctx := context.Background()
	config, err := f.db.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	if err != nil || config == nil {
		t.Fatalf("get provider config = %+v, err = %v", config, err)
	}
	config.Provider = name
	config.BaseURL = baseURL
	config.Model = model
	config.Dimensions = 3
	config.BatchSize = 8
	config.CredentialEnv = "MEMORY_TEST_KEY"
	config.MaxRetries = 0
	config.Enabled = true
	if _, err := f.db.UpdateProviderConfig(ctx, *config, memory.AuditEntry{
		ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI,
	}); err != nil {
		t.Fatalf("configure embedding: %v", err)
	}
	gateway, err := f.db.BuildGateway(ctx, memory.ProviderKindEmbedding)
	if err != nil || gateway == nil {
		t.Fatalf("build gateway = %v, err = %v", gateway, err)
	}
	return gateway
}

func (f *fixture) project(t *testing.T, uid, space string, creatorID int32, text, version string) *memory.ProjectionResult {
	t.Helper()
	result, err := f.db.Project(context.Background(), memory.Projection{
		Kind:             memory.SourceKindMemo,
		SourceUID:        uid,
		SpaceUID:         space,
		CreatorID:        creatorID,
		ObservedVersion:  version,
		OriginalHash:     "original-" + version,
		SanitizedHash:    "sanitized-" + version,
		SanitizerVersion: sanitize.Version,
		Chunks:           chunk.Split(text, chunk.Options{}),
		CreateJobs:       true,
	})
	if err != nil {
		t.Fatalf("project %s: %v", uid, err)
	}
	return result
}

// drainJobs runs every queued embed job through the worker.
func (f *fixture) drainJobs(t *testing.T, gateway *provider.Gateway) {
	t.Helper()
	worker := embedding.New(f.db, gateway)
	for {
		job, err := f.db.ClaimNextJob(context.Background(), []memory.JobKind{memory.JobKindEmbed}, time.Now())
		if err != nil {
			t.Fatalf("claim: %v", err)
		}
		if job == nil {
			return
		}
		if err := worker.ProcessJob(context.Background(), job); err != nil {
			t.Fatalf("process job: %v", err)
		}
	}
}

func TestSearchPrefersAnExactIdentifierOverSemanticNeighbours(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.project(t, "memo-1", memory.DefaultSpaceUID, 1,
		"Firewall rule allows traffic to 10.0.0.7 on port 443.", "100")
	f.project(t, "memo-2", memory.DefaultSpaceUID, 1,
		"Network security policy: rules allow traffic to a production server on a standard port.", "100")

	searcher := retrieval.New(f.db, nil)
	result, err := searcher.Search(context.Background(), retrieval.Request{Query: "10.0.0.7"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(result.Hits) == 0 {
		t.Fatal("no hits")
	}
	top := result.Hits[0]
	if top.SourceUID != "memo-1" {
		t.Fatalf("top hit = %s, want memo-1", top.SourceUID)
	}
	if !contains(top.MatchedBy, "exact") {
		t.Fatalf("matched by = %v, want exact", top.MatchedBy)
	}
	if strings.Contains(top.Snippet, "sanitized-") {
		t.Fatal("snippet leaked the hash instead of text")
	}
}

func TestSearchFindsByFullTextAndReportsNoEmbedding(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.project(t, "memo-1", memory.DefaultSpaceUID, 1, "The dentist appointment is on Tuesday.", "100")
	f.project(t, "memo-2", memory.DefaultSpaceUID, 1, "Buy groceries and coffee.", "100")

	result, err := retrieval.New(f.db, nil).Search(context.Background(), retrieval.Request{Query: "dentist"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(result.Hits) != 1 || result.Hits[0].SourceUID != "memo-1" {
		t.Fatalf("hits = %+v", result.Hits)
	}
	if !contains(result.Hits[0].MatchedBy, "fts") {
		t.Fatalf("matched by = %v, want fts", result.Hits[0].MatchedBy)
	}
	if result.EmbeddingUsed {
		t.Fatal("a searcher without a gateway reported embedding use")
	}
}

// TestSearchFindsAVectorOnlyMatch proves the semantic signal works and is not
// a lexical requirement: the query and the chunk share no token.
func TestSearchFindsAVectorOnlyMatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode: %v", err)
		}
		data := make([]map[string]any, 0, len(body.Input))
		for index, text := range body.Input {
			vector := []float32{0.1, 0.9, 0.1}
			lower := strings.ToLower(text)
			if strings.Contains(lower, "car") || strings.Contains(lower, "automobile") {
				vector = []float32{0.9, 0.1, 0.1}
			}
			data = append(data, map[string]any{"embedding": vector, "index": index})
		}
		payload, _ := json.Marshal(map[string]any{"data": data, "usage": map[string]int{"prompt_tokens": len(body.Input)}})
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	t.Setenv("MEMORY_TEST_KEY", "key")

	f := newFixture(t)
	f.project(t, "memo-1", memory.DefaultSpaceUID, 1, "The vehicle is red and parked outside.", "100")
	f.project(t, "memo-2", memory.DefaultSpaceUID, 1, "Quarterly budget review meeting notes.", "100")
	gateway := f.configureEmbedding(t, provider.OpenAICompatibleProviderName, server.URL, "test-embed")
	f.drainJobs(t, gateway)

	result, err := retrieval.New(f.db, gateway).Search(context.Background(), retrieval.Request{Query: "automobile"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !result.EmbeddingUsed {
		t.Fatal("embedding ranking was not used")
	}
	if len(result.Hits) == 0 || result.Hits[0].SourceUID != "memo-1" {
		t.Fatalf("hits = %+v, want memo-1 first", result.Hits)
	}
	if !contains(result.Hits[0].MatchedBy, "vector") {
		t.Fatalf("matched by = %v, want vector", result.Hits[0].MatchedBy)
	}
}

func TestSearchFiltersBySpaceCreatorAndKind(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if _, err := f.db.CreateSpace(context.Background(), "finance", "Finance", ""); err != nil {
		t.Fatalf("create space: %v", err)
	}
	f.project(t, "memo-1", memory.DefaultSpaceUID, 1, "Shared note about the budget.", "100")
	f.project(t, "memo-2", "finance", 1, "Private note about the budget.", "100")
	f.project(t, "memo-3", memory.DefaultSpaceUID, 2, "Another note about the budget.", "100")

	searcher := retrieval.New(f.db, nil)
	bySpace, err := searcher.Search(context.Background(), retrieval.Request{Query: "budget", SpaceUID: "finance"})
	if err != nil {
		t.Fatalf("space search: %v", err)
	}
	if len(bySpace.Hits) != 1 || bySpace.Hits[0].SourceUID != "memo-2" {
		t.Fatalf("space hits = %+v", bySpace.Hits)
	}
	creatorID := int32(2)
	byCreator, err := searcher.Search(context.Background(), retrieval.Request{Query: "budget", CreatorID: &creatorID})
	if err != nil {
		t.Fatalf("creator search: %v", err)
	}
	if len(byCreator.Hits) != 1 || byCreator.Hits[0].SourceUID != "memo-3" {
		t.Fatalf("creator hits = %+v", byCreator.Hits)
	}
	byKind, err := searcher.Search(context.Background(), retrieval.Request{
		Query: "budget", Kinds: []memory.SourceKind{memory.SourceKindTask},
	})
	if err != nil {
		t.Fatalf("kind search: %v", err)
	}
	if len(byKind.Hits) != 0 {
		t.Fatalf("kind hits = %+v, want none", byKind.Hits)
	}
}

func TestSearchExcludesRemovedSourcesAndDeletedChunks(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	result := f.project(t, "memo-1", memory.DefaultSpaceUID, 1, "Secret project codename Bluebird.", "100")
	include := false
	if _, err := f.db.UpdateSourceControls(context.Background(), memory.SourceKindMemo, "memo-1",
		memory.SourceControls{IncludeInMemory: &include}, memory.AuditEntry{
			ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI,
		}); err != nil {
		t.Fatalf("exclude: %v", err)
	}
	if _, err := f.db.DB().ExecContext(context.Background(), `DELETE FROM chunk WHERE source_id = ?`, result.Source.ID); err != nil {
		t.Fatalf("delete chunks: %v", err)
	}
	searcher := retrieval.New(f.db, nil)
	for _, query := range []string{"Bluebird", "project codename"} {
		hits, err := searcher.Search(context.Background(), retrieval.Request{Query: query})
		if err != nil {
			t.Fatalf("search %q: %v", query, err)
		}
		if len(hits.Hits) != 0 {
			t.Fatalf("excluded source still matched %q: %+v", query, hits.Hits)
		}
	}
}

func TestSearchPaginatesAndReportsTotal(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for index := range 5 {
		uid := "memo-" + string(rune('a'+index))
		f.project(t, uid, memory.DefaultSpaceUID, 1, "Shared keyword: lighthouse.", "100")
	}
	searcher := retrieval.New(f.db, nil)
	first, err := searcher.Search(context.Background(), retrieval.Request{Query: "lighthouse", Limit: 2})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(first.Hits) != 2 || first.Total != 5 {
		t.Fatalf("first page hits = %d, total = %d", len(first.Hits), first.Total)
	}
	second, err := searcher.Search(context.Background(), retrieval.Request{Query: "lighthouse", Limit: 2, Offset: 4})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(second.Hits) != 1 {
		t.Fatalf("second page hits = %d, want 1", len(second.Hits))
	}
}

// TestSearchSurvivesAProviderFailure keeps the promise that search never
// depends on AI availability. The vector ranking is skipped and the reason is
// reported.
func TestSearchSurvivesAProviderFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	t.Setenv("MEMORY_TEST_KEY", "key")

	f := newFixture(t)
	f.project(t, "memo-1", memory.DefaultSpaceUID, 1, "Keep the lighthouse lamp clean.", "100")
	gateway := f.configureEmbedding(t, provider.OpenAICompatibleProviderName, server.URL, "test-embed")
	result, err := retrieval.New(f.db, gateway).Search(context.Background(), retrieval.Request{Query: "lighthouse"})
	if err != nil {
		t.Fatalf("search failed because the provider failed: %v", err)
	}
	if len(result.Hits) != 1 {
		t.Fatalf("hits = %+v, want the full-text hit", result.Hits)
	}
	if result.EmbeddingUsed {
		t.Fatal("embedding reported used after a provider failure")
	}
	if result.EmbeddingErrorCode != string(provider.CodeAuthenticationFailed) {
		t.Fatalf("embedding error = %q", result.EmbeddingErrorCode)
	}
}

func contains(values []string, value string) bool {
	for _, existing := range values {
		if existing == value {
			return true
		}
	}
	return false
}
