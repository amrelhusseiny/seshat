package hindsight

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
)

func newTestGateway(t *testing.T, baseURL string) *provider.Gateway {
	t.Helper()
	gateway, err := provider.NewGateway(provider.Settings{
		Kind:           "engine",
		Provider:       provider.HindsightProviderName,
		BaseURL:        baseURL,
		Model:          "hindsight",
		APIKey:         "secret",
		MaxConcurrency: 1,
		BatchSize:      1,
		Timeout:        5 * time.Second,
		MaxRetries:     1,
		Generation:     1,
	}, nil, nil)
	require.NoError(t, err)
	return gateway
}

func TestAdapterRetainsRecallsAndReflects(t *testing.T) {
	var operations []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer secret", r.Header.Get("authorization"))
		operations = append(operations, r.URL.Path)
		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		switch r.URL.Path {
		case "/retain":
			require.Equal(t, "personal", payload["space"])
			require.Equal(t, "Office", payload["title"])
			evidence := payload["evidence"].([]any)
			require.Len(t, evidence, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{"uid": "mem-1", "version": 3})
		case "/recall":
			require.Equal(t, "Berlin", payload["query"])
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": []map[string]any{{
					"source_kind": "memo", "source_uid": "memo-1", "space": "personal",
					"creator_id": 7, "snippet": "The office is in Berlin.", "score": 0.8,
					"matched_by": []string{"fts"}, "updated_ts": 100,
				}},
				"total": 1, "embedding_used": true,
			})
		case "/reflect":
			require.Equal(t, "personal", payload["space"])
			_ = json.NewEncoder(w).Encode(map[string]any{"dream_uid": "dream-1"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	adapter, err := New(newTestGateway(t, server.URL))
	require.NoError(t, err)
	require.Equal(t, "hindsight", adapter.Name())
	ctx := context.Background()

	retained, err := adapter.Retain(ctx, memory.RetainRequest{
		SpaceUID:  memory.DefaultSpaceUID,
		CreatorID: 7,
		Kind:      memory.MemoryKindFact,
		Title:     "Office",
		Content:   "The office is in Berlin.",
		Origin:    memory.MemoryOriginManual,
		Evidence:  []memory.EvidenceRef{{SourceKind: memory.SourceKindMemo, SourceUID: "memo-1"}},
	})
	require.NoError(t, err)
	require.Equal(t, "mem-1", retained.UID)
	require.Equal(t, int64(3), retained.Version)

	recalled, err := adapter.Recall(ctx, memory.RecallRequest{Query: "Berlin", Limit: 10})
	require.NoError(t, err)
	require.Len(t, recalled.Hits, 1)
	require.Equal(t, memory.SourceKindMemo, recalled.Hits[0].SourceKind)
	require.Equal(t, int32(7), recalled.Hits[0].CreatorID)
	require.True(t, recalled.EmbeddingUsed)

	reflected, err := adapter.Reflect(ctx, memory.ReflectRequest{SpaceUID: memory.DefaultSpaceUID, CreatorID: 7})
	require.NoError(t, err)
	require.Equal(t, "dream-1", reflected.DreamUID)

	require.Equal(t, []string{"/retain", "/recall", "/reflect"}, operations)
}

func TestAdapterRefusesIncompleteAnswers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{})
	}))
	defer server.Close()
	adapter, err := New(newTestGateway(t, server.URL))
	require.NoError(t, err)
	ctx := context.Background()

	_, err = adapter.Retain(ctx, memory.RetainRequest{Title: "A", Content: "B"})
	require.ErrorContains(t, err, "no uid")
	_, err = adapter.Reflect(ctx, memory.ReflectRequest{SpaceUID: "personal"})
	require.ErrorContains(t, err, "no dream uid")
	_, err = adapter.Retain(ctx, memory.RetainRequest{})
	require.Error(t, err)
	_, err = adapter.Recall(ctx, memory.RecallRequest{Query: ""})
	require.Error(t, err)
}

func TestAdapterClassifiesProviderFailures(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"type":"authentication_error","code":"invalid_api_key"}}`))
	}))
	defer server.Close()
	adapter, err := New(newTestGateway(t, server.URL))
	require.NoError(t, err)

	_, err = adapter.Recall(context.Background(), memory.RecallRequest{Query: "Berlin"})
	require.Error(t, err)
	// Authentication failures are not retried: the gateway classifies them as
	// terminal, so one request reached the server.
	require.Equal(t, 1, requests)
}

func TestNewRequiresGateway(t *testing.T) {
	_, err := New(nil)
	require.Error(t, err)
}

func TestFromEnvironmentIsOffByDefault(t *testing.T) {
	t.Setenv(EngineEnv, "")
	adapter, err := FromEnvironment()
	require.NoError(t, err)
	require.Nil(t, adapter)
}

func TestFromEnvironmentRequiresConfiguration(t *testing.T) {
	t.Setenv(EngineEnv, EngineName)
	t.Setenv(BaseURLEnv, "")
	_, err := FromEnvironment()
	require.Error(t, err)

	t.Setenv(BaseURLEnv, "http://127.0.0.1:9")
	t.Setenv(CredentialEnvEnv, "HINDSIGHT_TEST_KEY")
	t.Setenv("HINDSIGHT_TEST_KEY", "")
	_, err = FromEnvironment()
	require.Error(t, err)

	t.Setenv("HINDSIGHT_TEST_KEY", "secret")
	adapter, err := FromEnvironment()
	require.NoError(t, err)
	require.NotNil(t, adapter)
	require.Equal(t, "hindsight", adapter.Name())
}
