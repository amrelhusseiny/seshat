package dreaming

import (
	"context"
	"log/slog"
	"time"

	"github.com/usememos/memos/core/memory"
)

// SchedulePoll is how often the scheduler checks whether a nightly dream is
// due. The database keeps the minimum interval, so polling is cheap and safe.
const SchedulePoll = time.Minute

// Scheduler queues scheduled dreams. It starts no provider work itself: the
// dream worker behind the provider gateway does that with its own budget.
type Scheduler struct {
	db     *memory.Database
	logger *slog.Logger
}

// NewScheduler builds a scheduler for one memory database.
func NewScheduler(db *memory.Database) *Scheduler {
	return &Scheduler{db: db, logger: slog.Default().With(slog.String("component", "dream-scheduler"))}
}

// Run checks the schedule until the context is cancelled.
func (s *Scheduler) Run(ctx context.Context) {
	s.check(ctx)
	ticker := time.NewTicker(SchedulePoll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.check(ctx)
		}
	}
}

func (s *Scheduler) check(ctx context.Context) {
	queued, err := s.db.MaybeScheduleDreams(ctx, time.Now().Unix())
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("could not schedule dreams", slog.String("error", err.Error()))
		}
		return
	}
	if queued > 0 {
		s.logger.Info("scheduled dreams", slog.Int("dreams", queued))
	}
}
