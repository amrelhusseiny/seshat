package dreaming

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/chunk"
	"github.com/usememos/memos/core/memory/provider"
	"github.com/usememos/memos/core/memory/sanitize"
)

type fixture struct {
	db      *memory.Database
	gateway *provider.Gateway
}

func newFixture(t *testing.T, handler http.HandlerFunc) *fixture {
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
	t.Setenv("MEMORY_DREAM_TEST_KEY", "key")
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	config, err := db.GetProviderConfig(ctx, memory.ProviderKindDream)
	if err != nil || config == nil {
		t.Fatalf("config = %+v, err = %v", config, err)
	}
	config.Provider = provider.OpenAICompatibleProviderName
	config.BaseURL = server.URL
	config.Model = "dream-model"
	config.CredentialEnv = "MEMORY_DREAM_TEST_KEY"
	config.MaxRetries = 0
	config.Enabled = true
	if _, err := db.UpdateProviderConfig(ctx, *config, memory.AuditEntry{
		ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI,
	}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	gateway, err := db.BuildGateway(ctx, memory.ProviderKindDream)
	if err != nil || gateway == nil {
		t.Fatalf("gateway = %v, err = %v", gateway, err)
	}
	return &fixture{db: db, gateway: gateway}
}

func (f *fixture) seed(t *testing.T, uid, title, content string) *memory.MemoryDetail {
	t.Helper()
	ctx := context.Background()
	result, err := f.db.Project(ctx, memory.Projection{
		Kind:             memory.SourceKindMemo,
		SourceUID:        uid,
		SpaceUID:         memory.DefaultSpaceUID,
		CreatorID:        1,
		ObservedVersion:  "1",
		OriginalHash:     "original-" + uid,
		SanitizedHash:    "sanitized-" + uid,
		SanitizerVersion: sanitize.Version,
		Chunks:           chunk.Split(content, chunk.Options{}),
	})
	if err != nil {
		t.Fatalf("project %s: %v", uid, err)
	}
	detail, err := f.db.CreateMemory(ctx, memory.CreateMemoryInput{
		SpaceUID:   memory.DefaultSpaceUID,
		CreatorID:  1,
		Kind:       memory.MemoryKindFact,
		Title:      title,
		Content:    content,
		Confidence: 1,
		Origin:     memory.MemoryOriginManual,
		Actor:      memory.AuditEntry{ActorKind: memory.ActorUser, ActorID: "users/1", Interface: memory.InterfaceAPI},
		Evidence:   []memory.EvidenceRef{{SourceKind: memory.SourceKindMemo, SourceUID: result.Source.SourceUID}},
	})
	if err != nil {
		t.Fatalf("create memory: %v", err)
	}
	return detail
}

func (f *fixture) queueDream(t *testing.T) *memory.Dream {
	t.Helper()
	dream, err := f.db.CreateDream(context.Background(), memory.RunDreamInput{
		SpaceUID:  memory.DefaultSpaceUID,
		CreatorID: 1,
		Actor:     memory.AuditEntry{ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI},
	})
	if err != nil {
		t.Fatalf("create dream: %v", err)
	}
	return dream
}

func (f *fixture) claim(t *testing.T) *memory.Job {
	t.Helper()
	job, err := f.db.ClaimNextJob(context.Background(), []memory.JobKind{memory.JobKindDream}, time.Now())
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if job == nil {
		t.Fatal("no dream job was queued")
	}
	return job
}

func completion(content string, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("content-type", "application/json")
		encoded, _ := json.Marshal(content)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":` + string(encoded) + `}}],` +
			`"usage":{"prompt_tokens":10,"completion_tokens":20}}`))
	}
}

func TestWorkerStoresDreamProposals(t *testing.T) {
	f := newFixture(t, completion(
		`{"proposals":[{"kind":"observation","title":"Routine","content":"Tea is a morning habit.","confidence":0.6,"evidence":["e1"],"rationale":"one note"}]}`,
		http.StatusOK))
	memoryDetail := f.seed(t, "memo-1", "Morning drink", "Prefers tea in the morning.")
	dream := f.queueDream(t)
	job := f.claim(t)
	if err := New(f.db, f.gateway).ProcessJob(context.Background(), job); err != nil {
		t.Fatalf("process: %v", err)
	}
	stored, err := f.db.GetDreamRow(context.Background(), dream.UID)
	if err != nil || stored.State != memory.DreamStateCompleted {
		t.Fatalf("dream = %+v, err = %v", stored, err)
	}
	if stored.ProposalCount != 1 || stored.BatchCount != 1 || stored.MemoryCount != 1 {
		t.Fatalf("dream counts = %+v", stored)
	}
	proposals, err := f.db.ListDreamProposals(context.Background(), memory.FindDreamProposals{DreamUID: dream.UID})
	if err != nil || len(proposals) != 1 {
		t.Fatalf("proposals = %+v, err = %v", proposals, err)
	}
	if proposals[0].Kind != memory.DreamProposalObservation || len(proposals[0].Evidence) != 1 {
		t.Fatalf("proposal = %+v", proposals[0])
	}
	source, err := f.db.GetSource(context.Background(), memory.SourceKindMemo, "memo-1")
	if err != nil || source == nil || source.ExternalExposure != "SANITIZED" {
		t.Fatalf("source = %+v, err = %v", source, err)
	}
	_ = memoryDetail
}

func TestWorkerFailsOnAnAnswerThatCitesNothing(t *testing.T) {
	f := newFixture(t, completion(
		`{"proposals":[{"kind":"add","title":"Invented","content":"Cites nothing.","evidence":["e9"]}]}`,
		http.StatusOK))
	f.seed(t, "memo-1", "Morning", "Prefers tea.")
	dream := f.queueDream(t)
	job := f.claim(t)
	if err := New(f.db, f.gateway).ProcessJob(context.Background(), job); err != nil {
		t.Fatalf("process: %v", err)
	}
	stored, err := f.db.GetDreamRow(context.Background(), dream.UID)
	if err != nil || stored.State != memory.DreamStateFailed {
		t.Fatalf("dream = %+v, err = %v", stored, err)
	}
	if stored.ErrorCode != string(provider.CodeInvalidResponse) {
		t.Fatalf("error code = %q", stored.ErrorCode)
	}
	proposals, err := f.db.ListDreamProposals(context.Background(), memory.FindDreamProposals{})
	if err != nil || len(proposals) != 0 {
		t.Fatalf("a rejected answer stored proposals: %+v", proposals)
	}
	completed, err := f.db.GetJob(context.Background(), job.ID)
	if err != nil || completed.State != memory.JobStateFailed {
		t.Fatalf("job = %+v, err = %v", completed, err)
	}
}

func TestWorkerCompletesWithoutCandidates(t *testing.T) {
	f := newFixture(t, completion(`{"proposals":[]}`, http.StatusOK))
	dream := f.queueDream(t)
	job := f.claim(t)
	if err := New(f.db, f.gateway).ProcessJob(context.Background(), job); err != nil {
		t.Fatalf("process: %v", err)
	}
	stored, err := f.db.GetDreamRow(context.Background(), dream.UID)
	if err != nil || stored.State != memory.DreamStateCompleted || stored.MemoryCount != 0 {
		t.Fatalf("dream = %+v, err = %v", stored, err)
	}
}

func TestWorkerRequeuesOnATransientProviderFailure(t *testing.T) {
	var calls atomic.Int32
	f := newFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	f.seed(t, "memo-1", "Morning", "Prefers tea.")
	dream := f.queueDream(t)
	job := f.claim(t)
	if err := New(f.db, f.gateway).ProcessJob(context.Background(), job); err != nil {
		t.Fatalf("process: %v", err)
	}
	stored, err := f.db.GetDreamRow(context.Background(), dream.UID)
	if err != nil || stored.State != memory.DreamStateQueued {
		t.Fatalf("dream = %+v, err = %v", stored, err)
	}
	queued, err := f.db.GetJob(context.Background(), job.ID)
	if err != nil || queued.State != memory.JobStateRetryWait {
		t.Fatalf("job = %+v, err = %v", queued, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("provider calls = %d, want 1", calls.Load())
	}
}

func TestWorkerRespectsTheBatchBudget(t *testing.T) {
	f := newFixture(t, completion(
		`{"proposals":[{"kind":"observation","title":"R","content":"A routine.","confidence":0.5,"evidence":["e1"]}]}`,
		http.StatusOK))
	f.seed(t, "memo-1", "Morning", "Prefers tea in the morning.")
	f.seed(t, "memo-2", "Office", "The office is in Berlin.")
	config, err := f.db.GetDreamConfig(context.Background())
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	config.Enabled = true
	config.MaxMemories = 10
	config.MaxBatches = 1
	if _, err := f.db.UpdateDreamConfig(context.Background(), *config, memory.AuditEntry{
		ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI,
	}); err != nil {
		t.Fatalf("update config: %v", err)
	}
	providerConfig, err := f.db.GetProviderConfig(context.Background(), memory.ProviderKindDream)
	if err != nil {
		t.Fatalf("provider config: %v", err)
	}
	providerConfig.BatchSize = 1
	if _, err := f.db.UpdateProviderConfig(context.Background(), *providerConfig, memory.AuditEntry{
		ActorKind: memory.ActorUser, Interface: memory.InterfaceAPI,
	}); err != nil {
		t.Fatalf("update provider: %v", err)
	}
	gateway, err := f.db.BuildGateway(context.Background(), memory.ProviderKindDream)
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	dream := f.queueDream(t)
	job := f.claim(t)
	if err := New(f.db, gateway).ProcessJob(context.Background(), job); err != nil {
		t.Fatalf("process: %v", err)
	}
	stored, err := f.db.GetDreamRow(context.Background(), dream.UID)
	if err != nil || stored.BatchCount != 1 || stored.ProposalCount != 1 {
		t.Fatalf("dream = %+v, err = %v", stored, err)
	}
	if stored.MemoryCount != 2 {
		t.Fatalf("selected memories = %d, want 2", stored.MemoryCount)
	}
}
