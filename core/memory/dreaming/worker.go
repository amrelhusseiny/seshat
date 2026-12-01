package dreaming

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
)

// maxAttempts bounds how often one dream job is tried before it fails and waits
// for a person. The gateway already retries transient provider failures.
const maxAttempts = 3

// pollInterval is how long an idle worker sleeps.
const pollInterval = 2 * time.Second

// Worker drains the dream queue.
type Worker struct {
	db      *memory.Database
	gateway *provider.Gateway
	logger  *slog.Logger
}

// New builds a worker for an enabled gateway.
func New(db *memory.Database, gateway *provider.Gateway) *Worker {
	return &Worker{db: db, gateway: gateway, logger: slog.Default()}
}

// Run claims and processes dream jobs until the context is cancelled.
func (w *Worker) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := w.db.ClaimNextJob(ctx, []memory.JobKind{memory.JobKindDream}, time.Now())
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.logger.Warn("could not claim a dream job", slog.String("error", err.Error()))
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
			w.logger.Warn("dream job failed",
				slog.String("job", job.UID),
				slog.String("error", err.Error()))
		}
	}
}

// ProcessJob runs one consolidation. It reads only sanitized memories and
// sanitized chunks, and it writes only proposals.
func (w *Worker) ProcessJob(ctx context.Context, job *memory.Job) error {
	dreamUID := dreamUIDFromPayload(job.Payload)
	if dreamUID == "" {
		return w.completeJob(ctx, job, memory.JobOutcome{
			State:     memory.JobStateCancelled,
			ErrorCode: string(provider.CodeInvalidRequest),
			ErrorText: "the dream job has no dream reference",
		})
	}
	dream, err := w.db.GetDreamRow(ctx, dreamUID)
	if err != nil {
		return w.retryOrFail(ctx, job, dreamUID, err, memory.DreamCounts{})
	}
	if dream == nil {
		return w.completeJob(ctx, job, memory.JobOutcome{State: memory.JobStateSuperseded})
	}
	if dream.State.IsTerminal() {
		return w.completeJob(ctx, job, memory.JobOutcome{State: memory.JobStateSuperseded})
	}
	model := w.gateway.Settings().Model
	dream, err = w.db.MarkDreamRunning(ctx, dreamUID, model, memory.AuditEntry{
		ActorKind: memory.ActorAgent,
		Interface: memory.InterfaceSystem,
	})
	if err != nil {
		return w.retryOrFail(ctx, job, dreamUID, err, memory.DreamCounts{})
	}

	config, err := w.db.GetDreamConfig(ctx)
	if err != nil {
		return w.retryOrFail(ctx, job, dreamUID, err, memory.DreamCounts{})
	}
	maxMemories := config.MaxMemories
	if maxMemories <= 0 {
		maxMemories = 40
	}
	maxBatches := config.MaxBatches
	if maxBatches <= 0 {
		maxBatches = 4
	}
	candidates, err := w.db.SelectDreamCandidates(ctx, memory.DreamScope{
		SpaceUID:   dream.SpaceUID,
		CreatorID:  dream.CreatorID,
		MemoryUIDs: dream.ScopeMemoryUIDs,
		Limit:      maxMemories,
	})
	if err != nil {
		return w.retryOrFail(ctx, job, dreamUID, err, memory.DreamCounts{})
	}
	if len(candidates) == 0 {
		return w.finish(ctx, job, dreamUID, memory.DreamStateCompleted, memory.DreamCounts{}, "", "")
	}

	batchSize := w.gateway.Settings().BatchSize
	if batchSize < 1 {
		batchSize = 4
	}
	if batchSize > 8 {
		batchSize = 8
	}
	counts := memory.DreamCounts{Memories: len(candidates)}
	selected := make([]int64, 0, len(candidates))
	var failure error
	for start := 0; start < len(candidates) && counts.Batches < maxBatches; start += batchSize {
		if ctx.Err() != nil {
			failure = ctx.Err()
			break
		}
		end := min(start+batchSize, len(candidates))
		batchCandidates := candidates[start:end]
		batch := NewBatch(batchCandidates)
		if err := w.markExposed(ctx, batchCandidates); err != nil {
			failure = err
			break
		}
		result, err := w.gateway.Complete(ctx, provider.CompletionRequest{
			System:          SystemPrompt(),
			Prompt:          batch.Prompt(),
			MaxOutputTokens: 1600,
			Temperature:     0.2,
		})
		if err != nil {
			failure = err
			break
		}
		if result != nil {
			counts.InputUnits += result.InputUnits
			counts.OutputUnits += result.OutputUnits
		}
		proposals, err := batch.Verify(result.Text)
		if err != nil {
			failure = &provider.Error{Code: provider.CodeInvalidResponse, Message: err.Error()}
			break
		}
		for _, candidate := range proposals {
			if _, err := w.db.CreateDreamProposal(ctx, memory.CreateDreamProposalInput{
				DreamUID:            dreamUID,
				Kind:                candidate.Kind,
				TargetMemoryUID:     candidate.TargetUID,
				TargetMemoryVersion: candidate.TargetVersion,
				Title:               candidate.Title,
				Content:             candidate.Content,
				MemoryKind:          candidate.MemoryKind,
				Confidence:          candidate.Confidence,
				Rationale:           candidate.Rationale,
				MergeUIDs:           candidate.MergeUIDs,
				ConflictUID:         candidate.ConflictUID,
				ModelKind:           candidate.ModelKind,
				Evidence:            candidate.Evidence,
			}); err != nil {
				failure = err
				break
			}
			counts.Proposals++
		}
		if failure != nil {
			break
		}
		counts.Batches++
		for _, candidate := range batchCandidates {
			selected = append(selected, candidate.Memory.ID)
		}
	}
	if err := w.db.MarkMemoriesDreamed(ctx, selected, time.Now().Unix()); err != nil && failure == nil {
		failure = err
	}
	if failure == nil {
		return w.finish(ctx, job, dreamUID, memory.DreamStateCompleted, counts, "", "")
	}
	if counts.Proposals > 0 || counts.Batches > 0 {
		classified := provider.AsError(failure)
		if classified == nil {
			classified = &provider.Error{Code: provider.CodeUnknown, Message: failure.Error()}
		}
		return w.finish(ctx, job, dreamUID, memory.DreamStateCompletedWithErrors, counts,
			string(classified.Code), classified.SafeMessage())
	}
	return w.retryOrFail(ctx, job, dreamUID, failure, counts)
}

// markExposed records that the sanitized text of these sources has now been sent
// to a provider. A dream never reads unsanitized text, but exposure is still
// exposure.
func (w *Worker) markExposed(ctx context.Context, candidates []*memory.DreamCandidate) error {
	for _, candidate := range candidates {
		for _, evidence := range candidate.Evidence {
			source, err := w.db.GetSource(ctx, evidence.SourceKind, evidence.SourceUID)
			if err != nil {
				return err
			}
			if source == nil {
				continue
			}
			if err := w.db.MarkSourceExposed(ctx, source.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *Worker) finish(ctx context.Context, job *memory.Job, dreamUID string, state memory.DreamState,
	counts memory.DreamCounts, errCode, errMsg string) error {
	if _, err := w.db.FinishDream(ctx, dreamUID, state, counts, errCode, errMsg, memory.AuditEntry{
		ActorKind: memory.ActorAgent,
		Interface: memory.InterfaceSystem,
	}); err != nil {
		return w.retryOrFail(ctx, job, dreamUID, err, counts)
	}
	jobState := memory.JobStateDone
	if state == memory.DreamStateFailed {
		jobState = memory.JobStateFailed
	}
	if state == memory.DreamStateCompletedWithErrors {
		jobState = memory.JobStateCompletedWithErrors
	}
	return w.completeJob(ctx, job, memory.JobOutcome{State: jobState, ErrorCode: errCode, ErrorText: errMsg})
}

func (w *Worker) retryOrFail(ctx context.Context, job *memory.Job, dreamUID string, err error, counts memory.DreamCounts) error {
	classified := provider.AsError(err)
	if classified == nil {
		classified = &provider.Error{Code: provider.CodeUnknown, Message: "the dream failed"}
	}
	state := memory.DreamStateFailed
	outcome := memory.JobOutcome{
		State:     memory.JobStateFailed,
		ErrorCode: string(classified.Code),
		ErrorText: classified.SafeMessage(),
	}
	if ctx.Err() != nil {
		// Interrupted, not failed: keep the dream resumable. The write needs a
		// context of its own, because the worker's context is already cancelled.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if requeueErr := w.db.RequeueDream(cleanup, dreamUID, string(provider.CodeCancelled), "interrupted by shutdown"); requeueErr != nil {
			return requeueErr
		}
		return w.completeJob(ctx, job, memory.JobOutcome{
			State:      memory.JobStateRetryWait,
			RetryAfter: 30 * time.Second,
			ErrorCode:  string(provider.CodeCancelled),
			ErrorText:  "interrupted by shutdown",
		})
	}
	if provider.Retryable(classified) && job.Attempts < maxAttempts {
		if err := w.db.RequeueDream(ctx, dreamUID, string(classified.Code), classified.SafeMessage()); err != nil {
			return err
		}
		outcome.State = memory.JobStateRetryWait
		outcome.RetryAfter = retryDelay(job.Attempts)
		return w.completeJob(ctx, job, outcome)
	}
	if _, finishErr := w.db.FinishDream(ctx, dreamUID, state, counts, string(classified.Code),
		classified.SafeMessage(), memory.AuditEntry{
			ActorKind: memory.ActorAgent,
			Interface: memory.InterfaceSystem,
		}); finishErr != nil {
		return finishErr
	}
	return w.completeJob(ctx, job, outcome)
}

func (w *Worker) completeJob(ctx context.Context, job *memory.Job, outcome memory.JobOutcome) error {
	if err := w.db.CompleteJob(ctx, job.ID, outcome); err != nil {
		return errors.Wrapf(err, "complete dream job %s", job.UID)
	}
	return nil
}

func dreamUIDFromPayload(payload string) string {
	if payload == "" {
		return ""
	}
	var decoded struct {
		DreamUID string `json:"dream_uid"`
	}
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		return ""
	}
	return decoded.DreamUID
}

func retryDelay(attempts int) time.Duration {
	delay := 90 * time.Second << uint(min(max(attempts-1, 0), 4))
	if delay > 20*time.Minute {
		delay = 20 * time.Minute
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
