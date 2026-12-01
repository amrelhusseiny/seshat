package embedding

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/usememos/memos/core/memory"
)

// supervisorPoll is how often the supervisor compares the saved provider
// configuration with the workers it is running. A settings change takes effect
// without a restart; the delay is bounded by this interval.
const supervisorPoll = 10 * time.Second

// Supervisor starts, stops and restarts embedding workers as the provider
// configuration changes. The durable queue makes restarts lossless: a worker
// that is stopped mid-job returns its job to the queue.
type Supervisor struct {
	db     *memory.Database
	logger *slog.Logger

	mu        sync.Mutex
	signature string
	cancel    context.CancelFunc
}

// NewSupervisor builds a supervisor for one memory database.
func NewSupervisor(db *memory.Database) *Supervisor {
	return &Supervisor{db: db, logger: slog.Default()}
}

// Run polls the configuration until the context is cancelled.
func (s *Supervisor) Run(ctx context.Context) {
	defer s.stop()
	s.sync(ctx)
	ticker := time.NewTicker(supervisorPoll)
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

// sync starts or stops workers so they match the saved configuration.
func (s *Supervisor) sync(ctx context.Context) {
	config, err := s.db.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("could not read the embedding provider config", slog.String("error", err.Error()))
		}
		return
	}
	signature := embeddingSignature(config)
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
	gateway, err := s.db.BuildGateway(ctx, memory.ProviderKindEmbedding)
	if err != nil {
		s.logger.Warn("embedding provider is configured but unusable", slog.String("error", err.Error()))
		s.signature = ""
		return
	}
	if gateway == nil {
		return
	}
	workerCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	for index := 0; index < config.WorkerCount; index++ {
		worker := New(s.db, gateway)
		go worker.Run(workerCtx)
	}
	s.logger.Info("embedding workers started",
		slog.String("provider", config.Provider),
		slog.String("model", config.Model),
		slog.Int("workers", config.WorkerCount),
		slog.Int("max_concurrency", config.MaxConcurrency))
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

// embeddingSignature identifies one worker configuration. It intentionally
// includes the generation, so a vector-space change restarts workers with the
// new settings even if the model string were reused.
func embeddingSignature(config *memory.ProviderConfig) string {
	if config == nil || !config.Enabled {
		return ""
	}
	return config.Provider + "|" + config.Model + "|" + config.BaseURL + "|" +
		strconv.Itoa(config.Dimensions) + "|" + strconv.FormatInt(config.Generation, 10) + "|" +
		strconv.Itoa(config.WorkerCount) + "|" + strconv.Itoa(config.MaxConcurrency)
}
