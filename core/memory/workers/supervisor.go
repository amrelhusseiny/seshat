// Package workers runs a role's durable queue. One supervisor exists per
// provider role; it starts, stops and restarts workers as the saved settings
// change, so enabling AI never needs a restart.
//
// The durable queue makes restarts lossless. A worker stopped mid-job leaves a
// RUNNING row that the next process requeues at startup, and the worker checks
// the source version again before it spends a provider request.
package workers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
)

// PollInterval is how often a supervisor compares the saved configuration with
// the workers it is running. A settings change takes effect within it.
const PollInterval = 10 * time.Second

// Runner is one worker loop. Run returns when the context is cancelled.
type Runner interface {
	Run(ctx context.Context)
}

// Factory builds a runner for an enabled gateway.
type Factory func(gateway *provider.Gateway) Runner

// Supervisor keeps a role's worker count in step with its configuration.
type Supervisor struct {
	db      *memory.Database
	kind    memory.ProviderKind
	factory Factory
	logger  *slog.Logger

	mu        sync.Mutex
	signature string
	cancel    context.CancelFunc
}

// New builds a supervisor for one role.
func New(db *memory.Database, kind memory.ProviderKind, factory Factory) *Supervisor {
	return &Supervisor{
		db:      db,
		kind:    kind,
		factory: factory,
		logger:  slog.Default().With(slog.String("role", string(kind))),
	}
}

// Run polls the configuration until the context is cancelled.
func (s *Supervisor) Run(ctx context.Context) {
	defer s.stop()
	s.sync(ctx)
	ticker := time.NewTicker(PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sync(ctx)
		}
	}
}

// Sync applies the saved configuration immediately, which tests use to avoid
// waiting for a poll.
func (s *Supervisor) Sync(ctx context.Context) {
	s.sync(ctx)
}

func (s *Supervisor) sync(ctx context.Context) {
	config, err := s.db.GetProviderConfig(ctx, s.kind)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("could not read the provider configuration", slog.String("error", err.Error()))
		}
		return
	}
	signature := signatureOf(config)
	s.mu.Lock()
	defer s.mu.Unlock()
	if signature == s.signature {
		return
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.signature = signature
	if config == nil || !config.Enabled {
		return
	}
	gateway, err := s.db.BuildGateway(ctx, s.kind)
	if err != nil {
		s.logger.Warn("provider is configured but unusable", slog.String("error", err.Error()))
		s.signature = ""
		return
	}
	if gateway == nil {
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	for range config.WorkerCount {
		runner := s.factory(gateway)
		go runner.Run(workerCtx)
	}
	s.logger.Info("memory workers started",
		slog.String("provider", config.Provider),
		slog.String("model", config.Model),
		slog.Int("workers", config.WorkerCount),
		slog.Int("max_concurrency", config.MaxConcurrency),
		slog.Int64("generation", config.Generation))
}

func (s *Supervisor) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.signature = ""
}

// signatureOf identifies one worker configuration. It includes the generation
// so a vector-space change restarts workers even if the model string is reused.
func signatureOf(config *memory.ProviderConfig) string {
	if config == nil || !config.Enabled {
		return ""
	}
	hash := sha256.New()
	for _, field := range []string{
		string(config.Kind), config.Provider, config.Model, config.BaseURL,
		strconv.Itoa(config.Dimensions), strconv.Itoa(config.WorkerCount),
		strconv.Itoa(config.MaxConcurrency), strconv.Itoa(config.RequestsPerMinute),
		strconv.Itoa(config.BatchSize), strconv.Itoa(config.TimeoutSeconds),
		strconv.Itoa(config.MaxRetries), strconv.FormatInt(config.Generation, 10),
		strconv.FormatInt(config.CredentialVersion, 10),
	} {
		_, _ = hash.Write([]byte(field))
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}
