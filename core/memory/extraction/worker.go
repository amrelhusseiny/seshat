package extraction

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
)

// maxAttempts bounds how often one extraction job is tried before it fails and
// waits for a human. The gateway already retries transient failures.
const maxAttempts = 4

// pollInterval is how long an idle worker sleeps.
const pollInterval = 2 * time.Second

// Worker drains extract jobs.
type Worker struct {
	db      *memory.Database
	gateway *provider.Gateway
	logger  *slog.Logger
}

// New builds a worker for an enabled gateway.
func New(db *memory.Database, gateway *provider.Gateway) *Worker {
	return &Worker{db: db, gateway: gateway, logger: slog.Default()}
}

// Run claims and processes extraction jobs until the context is cancelled.
func (w *Worker) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := w.db.ClaimNextJob(ctx, []memory.JobKind{memory.JobKindExtract}, time.Now())
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.logger.Warn("could not claim an extraction job", slog.String("error", err.Error()))
			if !sleep(ctx, 5*time.Second) {
				return
			}
			continue
		}
		if job == nil {
			if !sleep(ctx, pollInterval) {
				return
			}
			continue
		}
		if err := w.ProcessJob(ctx, job); err != nil && ctx.Err() == nil {
			w.logger.Warn("extraction job failed",
				slog.String("job", job.UID),
				slog.String("error", err.Error()))
		}
	}
}

// ProcessJob handles one claimed job. It writes only proposals; approval is a
// human action.
func (w *Worker) ProcessJob(ctx context.Context, job *memory.Job) error {
	if job.SourceID == nil {
		return w.complete(ctx, job, memory.JobOutcome{
			State:     memory.JobStateCancelled,
			ErrorCode: string(provider.CodeInvalidRequest),
			ErrorText: "an extraction job needs a source",
		})
	}
	sourceID := *job.SourceID
	current, err := w.db.SourceVersionIsCurrent(ctx, sourceID, job.SourceVersion)
	if err != nil {
		return w.retryOrFail(ctx, job, err, 0)
	}
	if !current {
		return w.complete(ctx, job, memory.JobOutcome{State: memory.JobStateSuperseded})
	}
	source, err := w.db.GetSourceByID(ctx, sourceID)
	if err != nil {
		return w.retryOrFail(ctx, job, err, 0)
	}
	if source == nil || source.Status != memory.SourceStatusActive || !source.IncludeInMemory {
		return w.complete(ctx, job, memory.JobOutcome{State: memory.JobStateSuperseded})
	}
	chunks, err := w.db.ListSourceChunks(ctx, sourceID)
	if err != nil {
		return w.retryOrFail(ctx, job, err, 0)
	}
	if len(chunks) == 0 {
		if err := w.db.MarkVersionProcessing(ctx, sourceID, job.SourceVersion, "INDEXED"); err != nil {
			return err
		}
		return w.complete(ctx, job, memory.JobOutcome{State: memory.JobStateDone})
	}

	batchSize := w.gateway.Settings().BatchSize
	if batchSize < 1 {
		batchSize = 4
	}
	if batchSize > maxMemoriesPerBatch {
		batchSize = maxMemoriesPerBatch
	}
	created := 0
	var failure error
	for start := 0; start < len(chunks); start += batchSize {
		if err := ctx.Err(); err != nil {
			return w.retryOrFail(ctx, job, err, created)
		}
		end := min(start+batchSize, len(chunks))
		batch := chunks[start:end]
		result, err := w.gateway.Complete(ctx, provider.CompletionRequest{
			System:          fmt.Sprintf(systemPrompt, maxMemoriesPerBatch),
			Prompt:          BuildPrompt(batch),
			MaxOutputTokens: 1200,
			Temperature:     0.1,
		})
		if err != nil {
			failure = err
			break
		}
		if err := w.db.MarkSourceExposed(ctx, sourceID); err != nil {
			return w.retryOrFail(ctx, job, err, created)
		}
		candidates, err := ParseMemories(result.Text, len(batch))
		if err != nil {
			failure = &provider.Error{Code: provider.CodeInvalidResponse, Message: err.Error()}
			break
		}
		for _, candidate := range candidates {
			evidence := make([]memory.EvidenceRef, 0, len(candidate.Evidence))
			for _, id := range candidate.Evidence {
				piece := batch[id-1]
				chunkID := piece.ID
				evidence = append(evidence, memory.EvidenceRef{
					SourceKind:    source.Kind,
					SourceUID:     source.SourceUID,
					SourceVersion: job.SourceVersion,
					ChunkID:       &chunkID,
					Relation:      "supports",
				})
			}
			duplicate, err := w.db.MemoryExistsForSourceVersion(ctx, batch[0].VersionID, candidate.Title, candidate.Content)
			if err != nil {
				return w.retryOrFail(ctx, job, err, created)
			}
			if duplicate {
				continue
			}
			if _, err := w.db.CreateMemory(ctx, memory.CreateMemoryInput{
				SpaceUID:   source.SpaceUID,
				CreatorID:  source.CreatorID,
				Kind:       memory.MemoryKind(candidate.Kind),
				Title:      candidate.Title,
				Content:    candidate.Content,
				Confidence: candidate.Confidence,
				Origin:     memory.MemoryOriginExtraction,
				Actor:      memory.AuditEntry{ActorKind: memory.ActorAgent, Interface: memory.InterfaceSystem},
				Model:      w.gateway.Settings().Model,
				Evidence:   evidence,
			}); err != nil {
				return w.retryOrFail(ctx, job, err, created)
			}
			created++
		}
	}
	if failure != nil {
		if created > 0 {
			// Some proposals were stored and some were not. This is not success
			// and must not be reported as success.
			classified := provider.AsError(failure)
			if classified == nil {
				classified = &provider.Error{Code: provider.CodeUnknown, Message: failure.Error()}
			}
			return w.complete(ctx, job, memory.JobOutcome{
				State:     memory.JobStateCompletedWithErrors,
				ErrorCode: string(classified.Code),
				ErrorText: classified.SafeMessage(),
			})
		}
		return w.retryOrFail(ctx, job, failure, created)
	}
	if err := w.db.MarkVersionProcessing(ctx, sourceID, job.SourceVersion, "INDEXED"); err != nil {
		return err
	}
	return w.complete(ctx, job, memory.JobOutcome{State: memory.JobStateDone})
}

func (w *Worker) retryOrFail(ctx context.Context, job *memory.Job, err error, created int) error {
	classified := provider.AsError(err)
	if classified == nil {
		classified = &provider.Error{Code: provider.CodeUnknown, Message: "extraction failed"}
	}
	outcome := memory.JobOutcome{
		ErrorCode: string(classified.Code),
		ErrorText: classified.SafeMessage(),
	}
	if created > 0 {
		// Retrying would duplicate what already exists; the partial result is
		// recorded honestly instead.
		outcome.State = memory.JobStateCompletedWithErrors
	} else if provider.Retryable(classified) && job.Attempts < maxAttempts {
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
	if ctx.Err() != nil && outcome.State == memory.JobStateFailed {
		outcome.State = memory.JobStateRetryWait
		outcome.RetryAfter = 30 * time.Second
		outcome.ErrorCode = string(provider.CodeCancelled)
		outcome.ErrorText = "interrupted by shutdown"
	}
	if err := w.db.CompleteJob(ctx, job.ID, outcome); err != nil {
		return errors.Wrapf(err, "complete extraction job %s", job.UID)
	}
	return nil
}

func retryDelay(attempts int) time.Duration {
	delay := 45 * time.Second << uint(min(max(attempts-1, 0), 5))
	if delay > 15*time.Minute {
		delay = 15 * time.Minute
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
