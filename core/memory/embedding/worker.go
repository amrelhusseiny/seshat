// Package embedding runs the embedding worker: it claims durable embed jobs,
// proves the job still names the current source version, turns sanitized chunks
// into vectors through the provider gateway, and stores the vectors and cache
// entries.
//
// The worker never reads the authoritative Memos text and never sanitizes: the
// chunks it sees are already the sanitized representation. A source edited
// while a job waits supersedes that job, so the worker spends no provider
// request on an obsolete version.
package embedding

import (
	"context"
	"log/slog"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
)

// maxAttempts bounds how many times one job is tried before it fails and waits
// for a human. The gateway already retries transient failures internally, so a
// job attempt that still failed is a stronger signal.
const maxAttempts = 5

// pollInterval is how long a worker sleeps when the queue is empty.
const pollInterval = time.Second

// pruneInterval is how often a worker removes cache entries no chunk references.
const pruneInterval = 10 * time.Minute

// Worker drains embed jobs.
type Worker struct {
	db        *memory.Database
	gateway   *provider.Gateway
	logger    *slog.Logger
	lastPrune time.Time
}

// cachedVector pairs the embedding row for one chunk with the cache key that
// supplied its vector.
type cachedVector struct {
	embedding memory.Embedding
	key       memory.EmbeddingKey
}

// New builds a worker for an enabled gateway.
func New(db *memory.Database, gateway *provider.Gateway) *Worker {
	return &Worker{db: db, gateway: gateway, logger: slog.Default()}
}

// Run claims and processes jobs until the context is cancelled. Several
// workers may run at once; the gateway's concurrency budget is authoritative,
// so extra workers queue rather than multiply provider load.
func (w *Worker) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := w.db.ClaimNextJob(ctx, []memory.JobKind{memory.JobKindEmbed}, time.Now())
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.logger.Warn("could not claim an embedding job", slog.String("error", err.Error()))
			if !sleep(ctx, 5*time.Second) {
				return
			}
			continue
		}
		if job == nil {
			w.maybePrune(ctx)
			if !sleep(ctx, pollInterval) {
				return
			}
			continue
		}
		if err := w.ProcessJob(ctx, job); err != nil && ctx.Err() == nil {
			w.logger.Warn("embedding job failed",
				slog.String("job", job.UID),
				slog.String("error", err.Error()))
		}
	}
}

func (w *Worker) maybePrune(ctx context.Context) {
	if time.Since(w.lastPrune) < pruneInterval {
		return
	}
	w.lastPrune = time.Now()
	if _, err := w.db.PruneEmbeddingCache(ctx); err != nil && ctx.Err() == nil {
		w.logger.Warn("could not prune the embedding cache", slog.String("error", err.Error()))
	}
}

// ProcessJob handles one claimed job. It always records a terminal or retrying
// state, except when the database itself is unreachable.
func (w *Worker) ProcessJob(ctx context.Context, job *memory.Job) error {
	if job.SourceID == nil {
		return w.complete(ctx, job, memory.JobOutcome{
			State:     memory.JobStateCancelled,
			ErrorCode: string(provider.CodeInvalidRequest),
			ErrorText: "an embedding job needs a source",
		})
	}
	sourceID := *job.SourceID

	current, err := w.db.SourceVersionIsCurrent(ctx, sourceID, job.SourceVersion)
	if err != nil {
		return w.retryOrFail(ctx, job, err)
	}
	if !current {
		// This is the no-cost supersession path: the source moved on, so the
		// job is closed before any provider call.
		if err := w.db.MarkVersionProcessing(ctx, sourceID, job.SourceVersion, "SUPERSEDED"); err != nil {
			return err
		}
		return w.complete(ctx, job, memory.JobOutcome{State: memory.JobStateSuperseded})
	}

	source, err := w.db.GetSourceByID(ctx, sourceID)
	if err != nil {
		return w.retryOrFail(ctx, job, err)
	}
	if source == nil || source.Status != memory.SourceStatusActive || !source.IncludeInMemory {
		return w.complete(ctx, job, memory.JobOutcome{State: memory.JobStateSuperseded})
	}

	chunks, err := w.db.ListSourceChunks(ctx, sourceID)
	if err != nil {
		return w.retryOrFail(ctx, job, err)
	}
	if len(chunks) == 0 {
		if err := w.db.MarkVersionProcessing(ctx, sourceID, job.SourceVersion, "INDEXED"); err != nil {
			return err
		}
		return w.complete(ctx, job, memory.JobOutcome{State: memory.JobStateDone})
	}

	settings := w.gateway.Settings()
	misses := make([]*memory.Chunk, 0, len(chunks))
	texts := make([]string, 0, len(chunks))
	cached := make([]cachedVector, 0, len(chunks))
	for _, piece := range chunks {
		key := memory.EmbeddingKey{
			TextHash:   piece.Hash,
			Generation: settings.Generation,
			Provider:   settings.Provider,
			Model:      settings.Model,
			Dimensions: settings.Dimensions,
		}
		vector, hit, err := w.db.LookupCachedVector(ctx, key)
		if err != nil {
			return w.retryOrFail(ctx, job, err)
		}
		if hit && len(vector) > 0 {
			// A cache hit still needs its own embedding row. Chunk vectors are
			// looked up by chunk id during search, so reusing the cache without
			// attaching the vector would leave this chunk keyword-only even
			// though the job finished.
			cached = append(cached, cachedVector{
				embedding: memory.Embedding{
					ChunkID:    piece.ID,
					SourceID:   piece.SourceID,
					Generation: settings.Generation,
					Provider:   settings.Provider,
					Model:      settings.Model,
					Dimensions: len(vector),
					Vector:     vector,
				},
				key: key,
			})
			continue
		}
		misses = append(misses, piece)
		texts = append(texts, piece.Text)
	}

	for _, hit := range cached {
		if err := w.db.PutEmbedding(ctx, hit.embedding, hit.key); err != nil {
			return w.retryOrFail(ctx, job, err)
		}
	}

	if len(texts) > 0 {
		result, err := w.gateway.Embed(ctx, texts)
		if err != nil {
			return w.retryOrFail(ctx, job, err)
		}
		if err := w.db.MarkSourceExposed(ctx, sourceID); err != nil {
			return w.retryOrFail(ctx, job, err)
		}
		for index, piece := range misses {
			vector := result.Vectors[index]
			if len(vector) == 0 {
				return w.retryOrFail(ctx, job, errors.New("provider returned an empty vector"))
			}
			key := memory.EmbeddingKey{
				TextHash:   piece.Hash,
				Generation: settings.Generation,
				Provider:   settings.Provider,
				Model:      settings.Model,
				Dimensions: settings.Dimensions,
			}
			if err := w.db.PutEmbedding(ctx, memory.Embedding{
				ChunkID:    piece.ID,
				SourceID:   piece.SourceID,
				Generation: settings.Generation,
				Provider:   settings.Provider,
				Model:      settings.Model,
				Dimensions: len(vector),
				Vector:     vector,
			}, key); err != nil {
				return w.retryOrFail(ctx, job, err)
			}
		}
	}

	if err := w.db.MarkVersionProcessing(ctx, sourceID, job.SourceVersion, "INDEXED"); err != nil {
		return err
	}
	return w.complete(ctx, job, memory.JobOutcome{State: memory.JobStateDone})
}

// retryOrFail maps a failure onto the durable queue. Retryable provider errors
// wait with a growing delay; everything else fails and stays visible.
func (w *Worker) retryOrFail(ctx context.Context, job *memory.Job, err error) error {
	classified := provider.AsError(err)
	if classified == nil {
		classified = &provider.Error{Code: provider.CodeUnknown, Message: "embedding failed"}
	}
	outcome := memory.JobOutcome{
		ErrorCode: string(classified.Code),
		ErrorText: classified.SafeMessage(),
	}
	if provider.Retryable(classified) && job.Attempts < maxAttempts {
		outcome.State = memory.JobStateRetryWait
		outcome.RetryAfter = retryDelay(job.Attempts)
	} else {
		outcome.State = memory.JobStateFailed
		if job.SourceID != nil {
			_ = w.db.MarkVersionProcessing(ctx, *job.SourceID, job.SourceVersion, "FAILED")
		}
	}
	return w.complete(ctx, job, outcome)
}

func (w *Worker) complete(ctx context.Context, job *memory.Job, outcome memory.JobOutcome) error {
	// A cancelled shutdown is not a job failure: the job returns to the queue
	// so the next process resumes it.
	if ctx.Err() != nil && outcome.State == memory.JobStateFailed {
		outcome.State = memory.JobStateRetryWait
		outcome.RetryAfter = 30 * time.Second
		outcome.ErrorCode = string(provider.CodeCancelled)
		outcome.ErrorText = "interrupted by shutdown"
	}
	if err := w.db.CompleteJob(ctx, job.ID, outcome); err != nil {
		return errors.Wrapf(err, "complete embedding job %s", job.UID)
	}
	return nil
}

func retryDelay(attempts int) time.Duration {
	delay := 30 * time.Second << uint(min(max(attempts-1, 0), 5))
	if delay > 10*time.Minute {
		delay = 10 * time.Minute
	}
	return delay
}

func sleep(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
