package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func embeddingResponse(vectors ...[]float32) []byte {
	data := make([]map[string]any, 0, len(vectors))
	for index, vector := range vectors {
		data = append(data, map[string]any{"embedding": vector, "index": index})
	}
	payload, _ := json.Marshal(map[string]any{
		"data":  data,
		"usage": map[string]int{"prompt_tokens": len(vectors)},
	})
	return payload
}

func openAIsettings(baseURL string) Settings {
	return Settings{
		Kind:           "embedding",
		Provider:       OpenAICompatibleProviderName,
		BaseURL:        baseURL,
		Model:          "text-embedding-test",
		Dimensions:     3,
		APIKey:         "test-key",
		MaxConcurrency: 1,
		BatchSize:      1,
		Timeout:        2 * time.Second,
		MaxRetries:     0,
		Generation:     1,
	}
}

func newTestGateway(t *testing.T, settings Settings) *Gateway {
	t.Helper()
	gateway, err := NewGateway(settings, nil, nil)
	if err != nil {
		t.Fatalf("new gateway: %v", err)
	}
	// Keep retry tests fast and deterministic.
	gateway.backoff = func(int) time.Duration { return time.Millisecond }
	gateway.jitter = func(d time.Duration) time.Duration { return d }
	return gateway
}

func TestGatewayEmbedSucceeds(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("authorization") != "Bearer test-key" {
			t.Errorf("authorization header = %q", r.Header.Get("authorization"))
		}
		_, _ = w.Write(embeddingResponse([]float32{1, 2, 3}))
	}))
	defer server.Close()
	gateway := newTestGateway(t, openAIsettings(server.URL))
	result, err := gateway.Embed(context.Background(), []string{"hello"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if len(result.Vectors) != 1 || len(result.Vectors[0]) != 3 || result.Vectors[0][2] != 3 {
		t.Fatalf("vectors = %v", result.Vectors)
	}
}

func TestGatewayRetriesServerErrorsThenSucceeds(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(embeddingResponse([]float32{1, 2, 3}))
	}))
	defer server.Close()
	settings := openAIsettings(server.URL)
	settings.MaxRetries = 3
	gateway := newTestGateway(t, settings)
	if _, err := gateway.Embed(context.Background(), []string{"hello"}); err != nil {
		t.Fatalf("embed: %v", err)
	}
	if got := requests.Load(); got != 3 {
		t.Fatalf("requests = %d, want 3", got)
	}
}

func TestGatewayDoesNotRetryAuthenticationFailures(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"type":"invalid_api_key","code":"invalid_api_key"}}`))
	}))
	defer server.Close()
	settings := openAIsettings(server.URL)
	settings.MaxRetries = 3
	gateway := newTestGateway(t, settings)
	_, err := gateway.Embed(context.Background(), []string{"hello"})
	if err == nil {
		t.Fatal("embed succeeded with a rejected credential")
	}
	if code := CodeOf(err); code != CodeAuthenticationFailed {
		t.Fatalf("error code = %s, want %s", code, CodeAuthenticationFailed)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want no retry", got)
	}
	if Retryable(err) {
		t.Fatal("authentication failure reported retryable")
	}
}

func TestGatewayClassifiesRateLimitAndHonoursRetryAfter(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("retry-after", "7")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	gateway := newTestGateway(t, openAIsettings(server.URL))
	_, err := gateway.Embed(context.Background(), []string{"hello"})
	classified := AsError(err)
	if classified == nil || classified.Code != CodeRateLimited {
		t.Fatalf("error = %v, want RATE_LIMITED", err)
	}
	if classified.RetryAfter != 7*time.Second {
		t.Fatalf("retry after = %v, want 7s", classified.RetryAfter)
	}
	if !classified.Retryable() {
		t.Fatal("rate limit reported not retryable")
	}
}

func TestGatewayClassifiesQuotaAndContextLimit(t *testing.T) {
	t.Parallel()
	quota := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"type":"insufficient_quota"}}`))
	}))
	defer quota.Close()
	gateway := newTestGateway(t, openAIsettings(quota.URL))
	if _, err := gateway.Embed(context.Background(), []string{"hello"}); CodeOf(err) != CodeQuotaExceeded {
		t.Fatalf("quota error = %v", err)
	}

	contextLimit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"context_length_exceeded"}}`))
	}))
	defer contextLimit.Close()
	gateway = newTestGateway(t, openAIsettings(contextLimit.URL))
	if _, err := gateway.Embed(context.Background(), []string{"hello"}); CodeOf(err) != CodeContextLimit {
		t.Fatalf("context error = %v", err)
	}
}

func TestGatewayRejectsUnexpectedDimensions(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(embeddingResponse([]float32{1, 2}))
	}))
	defer server.Close()
	gateway := newTestGateway(t, openAIsettings(server.URL))
	_, err := gateway.Embed(context.Background(), []string{"hello"})
	if CodeOf(err) != CodeInvalidResponse {
		t.Fatalf("error = %v, want INVALID_RESPONSE", err)
	}
}

// TestGatewayConcurrencyIsAuthoritative proves the requirement that three
// workers at one do not become three simultaneous calls: while one request is
// in flight, every other caller waits.
func TestGatewayConcurrencyIsAuthoritative(t *testing.T) {
	t.Parallel()
	var current atomic.Int32
	var peak atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := current.Add(1)
		for {
			seen := peak.Load()
			if now <= seen || peak.CompareAndSwap(seen, now) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		current.Add(-1)
		_, _ = w.Write(embeddingResponse([]float32{1, 2, 3}))
	}))
	defer server.Close()
	gateway := newTestGateway(t, openAIsettings(server.URL))
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := gateway.Embed(context.Background(), []string{"hello"}); err != nil {
				t.Errorf("embed: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := peak.Load(); got != 1 {
		t.Fatalf("peak concurrent requests = %d, want 1", got)
	}
}

func TestGatewayRecordsUsageAndHealth(t *testing.T) {
	t.Parallel()
	usage := &recordingUsage{}
	health := &recordingHealth{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(embeddingResponse([]float32{1, 2, 3}))
	}))
	defer server.Close()
	gateway, err := NewGateway(openAIsettings(server.URL), usage, health)
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	if _, err := gateway.Embed(context.Background(), []string{"hello"}); err != nil {
		t.Fatalf("embed: %v", err)
	}
	if len(usage.records) != 1 {
		t.Fatalf("usage records = %d, want 1", len(usage.records))
	}
	record := usage.records[0]
	if record.Operation != "embed" || record.Outcome != "ok" || record.Requests != 1 {
		t.Fatalf("usage record = %+v", record)
	}
	if health.successes != 1 || health.failures != 0 {
		t.Fatalf("health = %+v", health)
	}
}

func TestFakeProviderIsDeterministic(t *testing.T) {
	t.Parallel()
	settings := Settings{
		Kind:           "embedding",
		Provider:       FakeProviderName,
		Model:          "fake",
		Dimensions:     8,
		MaxConcurrency: 1,
		BatchSize:      4,
		Timeout:        time.Second,
	}
	gateway := newTestGateway(t, settings)
	first, err := gateway.Embed(context.Background(), []string{"alpha", "beta"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	second, err := gateway.Embed(context.Background(), []string{"alpha"})
	if err != nil {
		t.Fatalf("embed again: %v", err)
	}
	if len(first.Vectors) != 2 || len(first.Vectors[0]) != 8 {
		t.Fatalf("vectors = %v", first.Vectors)
	}
	if first.Vectors[0][0] != second.Vectors[0][0] {
		t.Fatal("fake provider returned a different vector for the same text")
	}
	if first.Vectors[0][1] == first.Vectors[1][1] {
		t.Fatal("fake provider collided two different texts")
	}
}

func TestParseRetryAfter(t *testing.T) {
	t.Parallel()
	if got := parseRetryAfter("12"); got != 12*time.Second {
		t.Fatalf("seconds = %v", got)
	}
	if got := parseRetryAfter("not a date"); got != 0 {
		t.Fatalf("invalid = %v", got)
	}
}

type recordingUsage struct {
	mu      sync.Mutex
	records []Usage
}

func (r *recordingUsage) RecordUsage(_ context.Context, usage Usage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, usage)
	return nil
}

type recordingHealth struct {
	successes int
	failures  int
}

func (r *recordingHealth) RecordProviderSuccess(context.Context, string) error {
	r.successes++
	return nil
}

func (r *recordingHealth) RecordProviderFailure(context.Context, string, ErrorCode, string) error {
	r.failures++
	return nil
}
