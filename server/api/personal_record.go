package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memopayload"
	"github.com/usememos/memos/core/personalrecord"
	"github.com/usememos/memos/store"
)

// A task or a calendar event is stored as an ordinary memo. The memo is the
// record: its content carries a Task:/Event: block (see core/personalrecord),
// it is exported, searched, tagged and commented on like any other memo, and a
// plain Memos instance that has no task concept still shows it. The task and
// calendar_event tables are a derived index over those memos, rebuilt from the
// content on every memo write so the tabs keep their paging, filtering and
// ordering without a second source of truth.

// derivePersonalRecord brings the task or event index row in step with a memo
// that was just written. A memo without a Task:/Event: block has no record, so
// a row that used to exist for it is removed. Derivation is a side effect of a
// committed memo write, so a failure is logged rather than returned: the memo
// stays the truth and the next write to it tries again.
func (s *APIService) derivePersonalRecord(ctx context.Context, memo *store.Memo) {
	if memo == nil {
		return
	}
	// A comment is a memo too, but never a personal record.
	if memo.ParentUID != nil && *memo.ParentUID != "" {
		return
	}
	if err := s.syncPersonalRecord(ctx, memo); err != nil {
		slog.Warn("Failed to derive a task or calendar event from its memo", slog.String("memo", memo.UID), slog.Any("err", err))
	}
}

func (s *APIService) syncPersonalRecord(ctx context.Context, memo *store.Memo) error {
	if task, ok := personalrecord.ParseTask(memo.Content); ok {
		if err := s.deleteCalendarEventForMemo(ctx, memo.UID, memo.CreatorID); err != nil {
			return err
		}
		return s.upsertTaskForMemo(ctx, memo, task)
	}
	if event, ok := personalrecord.ParseEvent(memo.Content); ok {
		if err := s.deleteTaskForMemo(ctx, memo.UID, memo.CreatorID); err != nil {
			return err
		}
		return s.upsertCalendarEventForMemo(ctx, memo, event)
	}
	if err := s.deleteTaskForMemo(ctx, memo.UID, memo.CreatorID); err != nil {
		return err
	}
	return s.deleteCalendarEventForMemo(ctx, memo.UID, memo.CreatorID)
}

func (s *APIService) upsertTaskForMemo(ctx context.Context, memo *store.Memo, task *personalrecord.Task) error {
	creatorID := memo.CreatorID
	existing, err := s.Store.GetTask(ctx, &store.FindTask{UID: &memo.UID, CreatorID: &creatorID})
	if err != nil {
		return errors.Wrap(err, "failed to look up the task")
	}
	status := store.TaskStatus(task.Status)
	if !status.IsValid() {
		status = store.TaskStatusTodo
	}
	priority := store.TaskPriority(task.Priority)
	if !priority.IsValid() {
		priority = store.TaskPriorityNone
	}
	dueTs := optionalUnix(task.Due)
	completedTs := optionalUnix(task.Completed)
	// A finished task without a completion time falls back to the write that
	// finished it, matching TaskService.UpdateTask.
	if status == store.TaskStatusDone && completedTs == nil {
		completedTs = optionalUnix(time.Unix(memo.UpdatedTs, 0))
	}
	if status != store.TaskStatusDone {
		completedTs = nil
	}
	tags := memo.Payload.GetTags()
	if existing == nil {
		_, err := s.Store.CreateTask(ctx, &store.CreateTask{
			UID:         memo.UID,
			CreatorID:   creatorID,
			CreatedTs:   memo.CreatedTs,
			UpdatedTs:   memo.UpdatedTs,
			Title:       task.Title,
			Description: task.Description,
			Status:      status,
			Priority:    priority,
			DueTs:       dueTs,
			CompletedTs: completedTs,
			Tags:        tags,
		})
		return errors.Wrap(err, "failed to create the task index row")
	}
	_, err = s.Store.UpdateTask(ctx, &store.UpdateTask{
		ID:          existing.ID,
		CreatorID:   creatorID,
		UpdatedTs:   memo.UpdatedTs,
		Title:       &task.Title,
		Description: &task.Description,
		Status:      &status,
		Priority:    &priority,
		DueTs:       store.OptionalInt64{Value: dueTs, Set: true},
		CompletedTs: store.OptionalInt64{Value: completedTs, Set: true},
		Tags:        &tags,
	})
	return errors.Wrap(err, "failed to update the task index row")
}

func (s *APIService) upsertCalendarEventForMemo(ctx context.Context, memo *store.Memo, event *personalrecord.Event) error {
	creatorID := memo.CreatorID
	existing, err := s.Store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &memo.UID, CreatorID: &creatorID})
	if err != nil {
		return errors.Wrap(err, "failed to look up the calendar event")
	}
	startTs := event.Start.Unix()
	if event.Start.IsZero() {
		startTs = memo.CreatedTs
	}
	endTs := event.End.Unix()
	if event.End.IsZero() {
		endTs = startTs
	}
	if endTs < startTs {
		endTs = startTs
	}
	// A memo writes a colour without its leading "#", because the marker line
	// would otherwise read as a tag. The store keeps the "#", as the API
	// always has.
	color := ""
	if candidate := "#" + event.Color; calendarEventColorPattern.MatchString(candidate) {
		color = candidate
	}
	if existing == nil {
		_, err := s.Store.CreateCalendarEvent(ctx, &store.CreateCalendarEvent{
			UID:         memo.UID,
			CreatorID:   creatorID,
			CreatedTs:   memo.CreatedTs,
			UpdatedTs:   memo.UpdatedTs,
			Title:       event.Title,
			Description: event.Description,
			Location:    event.Location,
			StartTs:     startTs,
			EndTs:       endTs,
			AllDay:      event.AllDay,
			Color:       color,
			Timezone:    event.Timezone,
		})
		return errors.Wrap(err, "failed to create the calendar event index row")
	}
	_, err = s.Store.UpdateCalendarEvent(ctx, &store.UpdateCalendarEvent{
		ID:          existing.ID,
		CreatorID:   creatorID,
		UpdatedTs:   memo.UpdatedTs,
		Title:       &event.Title,
		Description: &event.Description,
		Location:    &event.Location,
		StartTs:     &startTs,
		EndTs:       &endTs,
		AllDay:      &event.AllDay,
		Color:       &color,
		Timezone:    &event.Timezone,
	})
	return errors.Wrap(err, "failed to update the calendar event index row")
}

// deletePersonalRecords removes the index rows a deleted memo owned.
func (s *APIService) deletePersonalRecords(ctx context.Context, uid string, creatorID int32) {
	if err := s.deleteTaskForMemo(ctx, uid, creatorID); err != nil {
		slog.Warn("Failed to delete the task of a deleted memo", slog.String("memo", uid), slog.Any("err", err))
	}
	if err := s.deleteCalendarEventForMemo(ctx, uid, creatorID); err != nil {
		slog.Warn("Failed to delete the calendar event of a deleted memo", slog.String("memo", uid), slog.Any("err", err))
	}
}

func (s *APIService) deleteTaskForMemo(ctx context.Context, uid string, creatorID int32) error {
	task, err := s.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &creatorID})
	if err != nil {
		return errors.Wrap(err, "failed to look up the task")
	}
	if task == nil {
		return nil
	}
	return errors.Wrap(s.Store.DeleteTask(ctx, &store.DeleteTask{ID: task.ID, CreatorID: creatorID}), "failed to delete the task")
}

func (s *APIService) deleteCalendarEventForMemo(ctx context.Context, uid string, creatorID int32) error {
	event, err := s.Store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &creatorID})
	if err != nil {
		return errors.Wrap(err, "failed to look up the calendar event")
	}
	if event == nil {
		return nil
	}
	return errors.Wrap(
		s.Store.DeleteCalendarEvent(ctx, &store.DeleteCalendarEvent{ID: event.ID, CreatorID: creatorID}),
		"failed to delete the calendar event",
	)
}

// BackfillPersonalRecordMemos gives every task and calendar event that predates
// memo-backed records the memo it should have had. It runs once at startup and
// is idempotent: a record whose memo already exists is left alone, because the
// memo is the truth from then on.
func (s *APIService) BackfillPersonalRecordMemos(ctx context.Context) error {
	tasks, err := s.Store.ListTasks(ctx, &store.FindTask{})
	if err != nil {
		return errors.Wrap(err, "failed to list tasks")
	}
	for _, task := range tasks {
		if err := s.backfillTaskMemo(ctx, task); err != nil {
			slog.Warn("Failed to backfill a task memo", slog.String("task", task.UID), slog.Any("err", err))
		}
	}
	events, err := s.Store.ListCalendarEvents(ctx, &store.FindCalendarEvent{})
	if err != nil {
		return errors.Wrap(err, "failed to list calendar events")
	}
	for _, event := range events {
		if err := s.backfillCalendarEventMemo(ctx, event); err != nil {
			slog.Warn("Failed to backfill a calendar event memo", slog.String("event", event.UID), slog.Any("err", err))
		}
	}
	return nil
}

func (s *APIService) backfillTaskMemo(ctx context.Context, task *store.Task) error {
	creatorID := task.CreatorID
	existing, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &task.UID, CreatorID: &creatorID})
	if err != nil {
		return errors.Wrap(err, "failed to look up the memo")
	}
	if existing != nil {
		return nil
	}
	content := personalrecord.RenderTask(&personalrecord.Task{
		Title:       task.Title,
		Description: task.Description,
		Status:      string(task.Status),
		Priority:    string(task.Priority),
		Due:         unixTime(task.DueTs),
		Completed:   unixTime(task.CompletedTs),
		Tags:        task.Tags,
	})
	return s.createMemoForPersonalRecord(ctx, task.UID, creatorID, task.CreatedTs, task.UpdatedTs, content)
}

func (s *APIService) backfillCalendarEventMemo(ctx context.Context, event *store.CalendarEvent) error {
	creatorID := event.CreatorID
	existing, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &event.UID, CreatorID: &creatorID})
	if err != nil {
		return errors.Wrap(err, "failed to look up the memo")
	}
	if existing != nil {
		return nil
	}
	content := personalrecord.RenderEvent(&personalrecord.Event{
		Title:       event.Title,
		Description: event.Description,
		Location:    event.Location,
		Color:       event.Color,
		Timezone:    event.Timezone,
		Start:       unixTime(&event.StartTs),
		End:         unixTime(&event.EndTs),
		AllDay:      event.AllDay,
	})
	return s.createMemoForPersonalRecord(ctx, event.UID, creatorID, event.CreatedTs, event.UpdatedTs, content)
}

// createMemoForPersonalRecord writes the memo a backfilled record needs without
// going through the request path: there is no session, no quota to charge and
// no webhook to send for data that already existed.
func (s *APIService) createMemoForPersonalRecord(ctx context.Context, uid string, creatorID int32, createdTs, updatedTs int64, content string) error {
	memo := &store.Memo{
		UID:        uid,
		CreatorID:  creatorID,
		Content:    content,
		Visibility: store.Private,
		CreatedTs:  createdTs,
		UpdatedTs:  updatedTs,
	}
	if err := memopayload.RebuildMemoPayload(ctx, memo, s.MarkdownService); err != nil {
		return errors.Wrap(err, "failed to build the memo payload")
	}
	created, err := s.Store.CreateMemo(ctx, memo)
	if err != nil {
		return errors.Wrap(err, "failed to create the memo")
	}
	slog.Info("Backfilled a personal record memo", slog.String("memo", created.UID))
	return nil
}

// optionalUnix renders a timestamp as the nullable store field.
func optionalUnix(value time.Time) *int64 {
	if value.IsZero() {
		return nil
	}
	unix := value.Unix()
	return &unix
}

// unixTime reads a nullable store timestamp.
func unixTime(value *int64) time.Time {
	if value == nil {
		return time.Time{}
	}
	return time.Unix(*value, 0)
}
