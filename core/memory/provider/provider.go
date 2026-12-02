package provider

import (
	"context"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"github.com/pkg/errors"
	"golang.org/x/sync/semaphore"
	"golang.org/x/time/rate"
)

// FakeProviderName is the provider used in tests and demos. It never leaves the
// process and produces deterministic vectors.
const FakeProviderName = "fake"

// OpenAICompatibleProviderName is any service that speaks the OpenAI
// embeddings and chat completions HTTP shape.
const OpenAICompatibleProviderName = "openai_compatible"

// HindsightProviderName is an optional external memory engine. It speaks a
// small JSON API of its own and is disabled unless explicitly selected.
const HindsightProviderName = "hindsight"

// Settings is the fully resolved configuration for one provider kind. It is
// built from the memory database by the caller; APIKey is resolved from the
// environment at the same moment and is never persisted or exported.
type Settings struct {
	Kind              string
	Provider          string
	BaseURL           string
	Model             string
	Dimensions        int
	APIKey            string
	MaxConcurrency    int
	RequestsPerMinute int
	BatchSize         int
	Timeout           time.Duration
	MaxRetries        int
	Generation        int64
}

// Validate reports whether the settings can drive a gateway.
func (s Settings) Validate() error {
	if strings.TrimSpace(s.Kind) == "" {
		return errors.New("provider kind is required")
	}
	switch s.Provider {
	case FakeProviderName:
		if s.Model == "" {
			return errors.New("provider model is required")
		}
	case OpenAICompatibleProviderName, HindsightProviderName:
		if strings.TrimSpace(s.BaseURL) == "" {
			return errors.New("provider base url is required")
		}
		if strings.TrimSpace(s.Model) == "" {
			return errors.New("provider model is required")
		}
		if strings.TrimSpace(s.APIKey) == "" {
			return errors.New("provider credential is not set")
		}
	default:
		return errors.Errorf("unsupported provider %q", s.Provider)
	}
	if s.MaxConcurrency < 1 {
		return errors.New("provider max concurrency must be at least 1")
	}
	if s.BatchSize < 1 {
		return errors.New("provider batch size must be at least 1")
	}
	if s.RequestsPerMinute < 0 {
		return errors.New("provider requests per minute cannot be negative")
	}
	if s.Timeout <= 0 {
		return errors.New("provider timeout must be positive")
	}
	if s.Dimensions < 0 {
		return errors.New("provider dimensions cannot be negative")
	}
	return nil
}

// Usage is one accounting record. It carries counts, never text.
type Usage struct {
	Kind        string
	Provider    string
	Model       string
	Operation   string
	Outcome     string
	InputUnits  int
	OutputUnits int
	Requests    int
}

// UsageSink receives usage records. Implementations must not block for long and
// must never receive content.
type UsageSink interface {
	RecordUsage(ctx context.Context, usage Usage) error
}

// HealthSink receives provider health transitions.
type HealthSink interface {
	RecordProviderSuccess(ctx context.Context, kind string) error
	RecordProviderFailure(ctx context.Context, kind string, code ErrorCode, message string) error
}

// EmbedResult is a batch of vectors in input order.
type EmbedResult struct {
	Vectors    [][]float32
	InputUnits int
}

// CompletionRequest is one bounded generation request.
type CompletionRequest struct {
	System          string
	Prompt          string
	MaxOutputTokens int
	Temperature     float64
}

// CompletionResult is one generated answer.
type CompletionResult struct {
	Text        string
	InputUnits  int
	OutputUnits int
}

// transport is the wire implementation. It performs exactly one request and
// classifies transport-level failures; the gateway adds budgeting and retries.
type transport interface {
	embed(ctx context.Context, texts []string) ([][]float32, int, error)
	complete(ctx context.Context, request CompletionRequest) (CompletionResult, error)
	// call performs one engine-specific JSON operation. It exists so an
	// optional memory engine still travels through this gateway's budget,
	// timeout, retries and health tracking instead of opening its own path.
	call(ctx context.Context, operation string, body, out any) error
}

type attempt struct {
	inputUnits  int
	outputUnits int
}

// Gateway is the only component that talks to an AI provider. One gateway
// exists per configured provider kind. Its concurrency semaphore is the
// authoritative limit: workers of every kind that share a gateway contend for
// the same slots.
type Gateway struct {
	settings  Settings
	transport transport

	budget  *semaphore.Weighted
	limiter *rate.Limiter

	usage  UsageSink
	health HealthSink

	// backoff is replaceable in tests to keep retry tests fast.
	backoff func(attempt int) time.Duration
	jitter  func(time.Duration) time.Duration
}

// NewGateway builds a gateway for settings. It performs no network call.
func NewGateway(settings Settings, usage UsageSink, health HealthSink) (*Gateway, error) {
	if err := settings.Validate(); err != nil {
		return nil, errors.Wrap(err, "invalid provider settings")
	}
	g := &Gateway{
		settings: settings,
		budget:   semaphore.NewWeighted(int64(settings.MaxConcurrency)),
		usage:    usage,
		health:   health,
		backoff: func(attempt int) time.Duration {
			base := 500 * time.Millisecond << uint(min(attempt, 6))
			return base
		},
		jitter: func(d time.Duration) time.Duration {
			if d <= 0 {
				return 0
			}
			// Full jitter keeps a fleet of retries from synchronising.
			return time.Duration(rand.Int63n(int64(d)) + int64(d)/2)
		},
	}
	if settings.RequestsPerMinute > 0 {
		interval := time.Minute / time.Duration(settings.RequestsPerMinute)
		if interval <= 0 {
			interval = time.Millisecond
		}
		g.limiter = rate.NewLimiter(rate.Every(interval), 1)
	}
	switch settings.Provider {
	case FakeProviderName:
		g.transport = newFakeTransport(settings)
	case OpenAICompatibleProviderName, HindsightProviderName:
		g.transport = &openAITransport{
			baseURL:    strings.TrimRight(settings.BaseURL, "/"),
			apiKey:     settings.APIKey,
			model:      settings.Model,
			dimensions: settings.Dimensions,
			client: &http.Client{
				Timeout: settings.Timeout,
				Transport: &http.Transport{
					MaxIdleConns:        4,
					MaxIdleConnsPerHost: 2,
					IdleConnTimeout:     90 * time.Second,
				},
			},
		}
	default:
		return nil, errors.Errorf("unsupported provider %q", settings.Provider)
	}
	return g, nil
}

// Settings returns the gateway's settings.
func (g *Gateway) Settings() Settings { return g.settings }

// Embed returns one vector per input string, in order. Inputs are split into
// batches of the configured size; each batch is one or more provider requests.
func (g *Gateway) Embed(ctx context.Context, texts []string) (*EmbedResult, error) {
	if len(texts) == 0 {
		return &EmbedResult{}, nil
	}
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			return nil, newError(CodeInvalidRequest, "embedding input is empty", nil)
		}
	}
	result := &EmbedResult{Vectors: make([][]float32, 0, len(texts))}
	batchSize := g.settings.BatchSize
	for start := 0; start < len(texts); start += batchSize {
		end := min(start+batchSize, len(texts))
		var vectors [][]float32
		var units int
		err := g.do(ctx, "embed", func(attemptCtx context.Context) (attempt, error) {
			found, inputUnits, err := g.transport.embed(attemptCtx, texts[start:end])
			if err != nil {
				return attempt{}, err
			}
			if len(found) != end-start {
				return attempt{}, newError(CodeInvalidResponse,
					"provider returned a different number of vectors than inputs", nil)
			}
			for _, vector := range found {
				if len(vector) == 0 {
					return attempt{}, newError(CodeInvalidResponse, "provider returned an empty vector", nil)
				}
				if g.settings.Dimensions > 0 && len(vector) != g.settings.Dimensions {
					return attempt{}, newError(CodeInvalidResponse,
						"provider returned a vector with unexpected dimensions", nil)
				}
			}
			vectors = found
			units = inputUnits
			return attempt{inputUnits: inputUnits}, nil
		})
		if err != nil {
			return nil, err
		}
		result.Vectors = append(result.Vectors, vectors...)
		result.InputUnits += units
	}
	return result, nil
}

// Call performs one engine-specific JSON operation under the same concurrency
// budget, rate limit, timeout and retry policy as embeddings and completions.
// Only engines selected at startup use it.
func (g *Gateway) Call(ctx context.Context, operation string, request, response any) error {
	if strings.TrimSpace(operation) == "" {
		return newError(CodeInvalidRequest, "engine operation is required", nil)
	}
	return g.do(ctx, operation, func(attemptCtx context.Context) (attempt, error) {
		if err := g.transport.call(attemptCtx, operation, request, response); err != nil {
			return attempt{}, err
		}
		return attempt{}, nil
	})
}

// Complete runs one bounded completion. Callers pass sanitized prompts only.
func (g *Gateway) Complete(ctx context.Context, request CompletionRequest) (*CompletionResult, error) {
	if strings.TrimSpace(request.Prompt) == "" {
		return nil, newError(CodeInvalidRequest, "completion prompt is empty", nil)
	}
	var result CompletionResult
	err := g.do(ctx, "complete", func(attemptCtx context.Context) (attempt, error) {
		found, err := g.transport.complete(attemptCtx, request)
		if err != nil {
			return attempt{}, err
		}
		result = found
		return attempt{inputUnits: found.InputUnits, outputUnits: found.OutputUnits}, nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// do runs call under the rate limit, the concurrency budget and the timeout,
// retrying only classified transient failures with exponential backoff and
// jitter. A 429's Retry-After is honoured when it is longer than the backoff.
func (g *Gateway) do(ctx context.Context, operation string, call func(context.Context) (attempt, error)) error {
	for try := 0; ; try++ {
		if err := ctx.Err(); err != nil {
			g.record(ctx, operation, string(CodeCancelled), attempt{})
			return newError(CodeCancelled, "request was cancelled", err)
		}
		if g.limiter != nil {
			if err := g.limiter.Wait(ctx); err != nil {
				g.record(ctx, operation, string(CodeCancelled), attempt{})
				return newError(CodeCancelled, "request was cancelled while waiting for the rate limit", err)
			}
		}
		if err := g.budget.Acquire(ctx, 1); err != nil {
			g.record(ctx, operation, string(CodeCancelled), attempt{})
			return newError(CodeCancelled, "request was cancelled while waiting for a provider slot", err)
		}
		attemptCtx, cancel := context.WithTimeout(ctx, g.settings.Timeout)
		units, err := call(attemptCtx)
		cancel()
		g.budget.Release(1)
		if err == nil {
			g.record(ctx, operation, "ok", units)
			g.recordSuccess(ctx)
			return nil
		}
		classified := classify(err)

		g.record(ctx, operation, string(classified.Code), attempt{})
		if !classified.Retryable() || try >= g.settings.MaxRetries {
			g.recordFailure(ctx, classified)
			return classified
		}
		delay := g.jitter(g.backoff(try))
		if classified.RetryAfter > delay {
			delay = classified.RetryAfter
		}
		if delay > 30*time.Second {
			delay = 30 * time.Second
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			g.recordFailure(ctx, newError(CodeCancelled, "request was cancelled while waiting to retry", ctx.Err()))
			return newError(CodeCancelled, "request was cancelled while waiting to retry", ctx.Err())
		case <-timer.C:
		}
	}
}

// classify turns any error into a provider Error, preserving classification.
func classify(err error) *Error {
	if classified := AsError(err); classified != nil {
		return classified
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return newError(CodeTimeout, "provider request timed out", err)
	}
	if errors.Is(err, context.Canceled) {
		return newError(CodeCancelled, "provider request was cancelled", err)
	}
	var netErr interface{ Timeout() bool }
	if errors.As(err, &netErr) && netErr.Timeout() {
		return newError(CodeTimeout, "provider request timed out", err)
	}
	return newError(CodeUnknown, "provider request failed", err)
}

func (g *Gateway) record(ctx context.Context, operation, outcome string, units attempt) {
	if g.usage == nil {
		return
	}
	// Usage is accounting, not something a user waits for. A short timeout
	// keeps a busy database from stalling the call path.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = g.usage.RecordUsage(recordCtx, Usage{
		Kind:        g.settings.Kind,
		Provider:    g.settings.Provider,
		Model:       g.settings.Model,
		Operation:   operation,
		Outcome:     outcome,
		InputUnits:  units.inputUnits,
		OutputUnits: units.outputUnits,
		Requests:    1,
	})
}

func (g *Gateway) recordSuccess(ctx context.Context) {
	if g.health == nil {
		return
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = g.health.RecordProviderSuccess(recordCtx, g.settings.Kind)
}

func (g *Gateway) recordFailure(ctx context.Context, err *Error) {
	if g.health == nil {
		return
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = g.health.RecordProviderFailure(recordCtx, g.settings.Kind, err.Code, err.SafeMessage())
}
