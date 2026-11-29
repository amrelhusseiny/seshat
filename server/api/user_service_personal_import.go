package api

import (
	"context"

	"github.com/lithammer/shortuuid/v4"
	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memoexport"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// importPersonalRecords imports the tasks and calendar events of an archive.
// They belong to the importing user, so the archive's creator is ignored.
// A record whose UID another account holds is created under a fresh UID; a
// record the user already holds follows the conflict policy.
func (s *APIService) importPersonalRecords(ctx context.Context, user *store.User, archive *memoexport.File, policy apipb.ImportMemosRequest_ConflictPolicy, report *apipb.ImportMemosReport) {
	for _, record := range archive.Tasks {
		if ctx.Err() != nil {
			return
		}
		if err := s.importTaskRecord(ctx, user, record, policy, report); err != nil {
			report.TasksFailed++
			report.Failures = append(report.Failures, &apipb.ImportMemosIssue{ResourceUid: record.UID, Message: "task: " + err.Error()})
		}
	}
	for _, record := range archive.CalendarEvents {
		if ctx.Err() != nil {
			return
		}
		if err := s.importCalendarEventRecord(ctx, user, record, policy, report); err != nil {
			report.CalendarEventsFailed++
			report.Failures = append(report.Failures, &apipb.ImportMemosIssue{ResourceUid: record.UID, Message: "calendar event: " + err.Error()})
		}
	}
}

func (s *APIService) importTaskRecord(ctx context.Context, user *store.User, record *memoexport.Task, policy apipb.ImportMemosRequest_ConflictPolicy, report *apipb.ImportMemosReport) error {
	createTime, err := memoexport.ParseTime(record.CreateTime)
	if err != nil {
		return errors.Wrap(err, "invalid create time")
	}
	updateTime, err := memoexport.ParseTime(record.UpdateTime)
	if err != nil {
		return errors.Wrap(err, "invalid update time")
	}
	var dueTs, completedTs *int64
	if record.DueTime != "" {
		value, err := memoexport.ParseTime(record.DueTime)
		if err != nil {
			return errors.Wrap(err, "invalid due time")
		}
		dueTs = &value
	}
	if record.CompletedTime != "" {
		value, err := memoexport.ParseTime(record.CompletedTime)
		if err != nil {
			return errors.Wrap(err, "invalid completed time")
		}
		completedTs = &value
	}

	uid := record.UID
	existing, err := s.Store.GetTask(ctx, &store.FindTask{UID: &uid})
	if err != nil {
		return errors.Wrap(err, "failed to look up task")
	}
	if existing != nil {
		if existing.CreatorID != user.ID {
			uid = shortuuid.New()
		} else {
			switch policy {
			case apipb.ImportMemosRequest_REPLACE:
				status := store.TaskStatus(record.Status)
				priority := store.TaskPriority(record.Priority)
				tags := record.Tags
				update := &store.UpdateTask{
					ID:          existing.ID,
					CreatorID:   user.ID,
					UpdatedTs:   updateTime,
					Title:       &record.Title,
					Description: &record.Description,
					Status:      &status,
					Priority:    &priority,
					DueTs:       store.OptionalInt64{Value: dueTs, Set: true},
					CompletedTs: store.OptionalInt64{Value: completedTs, Set: true},
					Tags:        &tags,
				}
				if _, err := s.Store.UpdateTask(ctx, update); err != nil {
					return errors.Wrap(err, "failed to replace task")
				}
				report.TasksUpdated++
				return nil
			case apipb.ImportMemosRequest_DUPLICATE:
				// The user keeps their task and gets the archive's version beside it.
				uid = shortuuid.New()
			default:
				report.TasksSkipped++
				return nil
			}
		}
	}
	if _, err := s.Store.CreateTask(ctx, &store.CreateTask{
		UID:         uid,
		CreatorID:   user.ID,
		CreatedTs:   createTime,
		UpdatedTs:   updateTime,
		Title:       record.Title,
		Description: record.Description,
		Status:      store.TaskStatus(record.Status),
		Priority:    store.TaskPriority(record.Priority),
		DueTs:       dueTs,
		CompletedTs: completedTs,
		Tags:        record.Tags,
	}); err != nil {
		return errors.Wrap(err, "failed to create task")
	}
	report.TasksCreated++
	return nil
}

func (s *APIService) importCalendarEventRecord(ctx context.Context, user *store.User, record *memoexport.CalendarEvent, policy apipb.ImportMemosRequest_ConflictPolicy, report *apipb.ImportMemosReport) error {
	createTime, err := memoexport.ParseTime(record.CreateTime)
	if err != nil {
		return errors.Wrap(err, "invalid create time")
	}
	updateTime, err := memoexport.ParseTime(record.UpdateTime)
	if err != nil {
		return errors.Wrap(err, "invalid update time")
	}
	startTs, err := memoexport.ParseTime(record.StartTime)
	if err != nil {
		return errors.Wrap(err, "invalid start time")
	}
	endTs, err := memoexport.ParseTime(record.EndTime)
	if err != nil {
		return errors.Wrap(err, "invalid end time")
	}

	uid := record.UID
	existing, err := s.Store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid})
	if err != nil {
		return errors.Wrap(err, "failed to look up calendar event")
	}
	if existing != nil {
		if existing.CreatorID != user.ID {
			uid = shortuuid.New()
		} else {
			switch policy {
			case apipb.ImportMemosRequest_REPLACE:
				update := &store.UpdateCalendarEvent{
					ID:          existing.ID,
					CreatorID:   user.ID,
					UpdatedTs:   updateTime,
					Title:       &record.Title,
					Description: &record.Description,
					Location:    &record.Location,
					StartTs:     &startTs,
					EndTs:       &endTs,
					AllDay:      &record.AllDay,
					Color:       &record.Color,
					Timezone:    &record.Timezone,
				}
				if _, err := s.Store.UpdateCalendarEvent(ctx, update); err != nil {
					return errors.Wrap(err, "failed to replace calendar event")
				}
				report.CalendarEventsUpdated++
				return nil
			case apipb.ImportMemosRequest_DUPLICATE:
				// The user keeps their event and gets the archive's version beside it.
				uid = shortuuid.New()
			default:
				report.CalendarEventsSkipped++
				return nil
			}
		}
	}
	if _, err := s.Store.CreateCalendarEvent(ctx, &store.CreateCalendarEvent{
		UID:         uid,
		CreatorID:   user.ID,
		CreatedTs:   createTime,
		UpdatedTs:   updateTime,
		Title:       record.Title,
		Description: record.Description,
		Location:    record.Location,
		StartTs:     startTs,
		EndTs:       endTs,
		AllDay:      record.AllDay,
		Color:       record.Color,
		Timezone:    record.Timezone,
	}); err != nil {
		return errors.Wrap(err, "failed to create calendar event")
	}
	report.CalendarEventsCreated++
	return nil
}
