package api

import (
	"context"
	"time"

	"github.com/lithammer/shortuuid/v4"
	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memoexport"
	"github.com/usememos/memos/core/memopayload"
	"github.com/usememos/memos/core/personalrecord"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

// importPersonalRecords imports the tasks and calendar events of an archive
// written before tasks and events were memos. A current archive carries them as
// memos instead, and importing those memos derives the records already, so this
// path only serves the older layout. Each record becomes the memo it should have
// been, which then fills in the index row. Records belong to the importing
// user, so the archive's creator is ignored.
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
	task := &personalrecord.Task{
		Title:       record.Title,
		Description: record.Description,
		Status:      record.Status,
		Priority:    record.Priority,
		Tags:        record.Tags,
	}
	if record.DueTime != "" {
		due, err := memoexport.ParseTime(record.DueTime)
		if err != nil {
			return errors.Wrap(err, "invalid due time")
		}
		task.Due = time.Unix(due, 0)
	}
	if record.CompletedTime != "" {
		completed, err := memoexport.ParseTime(record.CompletedTime)
		if err != nil {
			return errors.Wrap(err, "invalid completed time")
		}
		task.Completed = time.Unix(completed, 0)
	}
	result, err := s.importPersonalRecordMemo(ctx, user, record.UID, createTime, updateTime, personalrecord.RenderTask(task), policy)
	if err != nil {
		return err
	}
	switch result {
	case personalRecordImportCreated:
		report.TasksCreated++
	case personalRecordImportUpdated:
		report.TasksUpdated++
	case personalRecordImportSkipped:
		report.TasksSkipped++
	default:
		// Unreachable: every result is handled above.
	}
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
	event := &personalrecord.Event{
		Title:       record.Title,
		Description: record.Description,
		Location:    record.Location,
		Color:       record.Color,
		Timezone:    record.Timezone,
		Start:       time.Unix(startTs, 0),
		End:         time.Unix(endTs, 0),
		AllDay:      record.AllDay,
	}
	result, err := s.importPersonalRecordMemo(ctx, user, record.UID, createTime, updateTime, personalrecord.RenderEvent(event), policy)
	if err != nil {
		return err
	}
	switch result {
	case personalRecordImportCreated:
		report.CalendarEventsCreated++
	case personalRecordImportUpdated:
		report.CalendarEventsUpdated++
	case personalRecordImportSkipped:
		report.CalendarEventsSkipped++
	default:
		// Unreachable: every result is handled above.
	}
	return nil
}

type personalRecordImportResult int

const (
	personalRecordImportCreated personalRecordImportResult = iota
	personalRecordImportUpdated
	personalRecordImportSkipped
)

// importPersonalRecordMemo writes an archived record as a memo following the
// archive's conflict policy, then lets memo derivation fill in the index row.
// A record whose UID another account holds is created under a fresh UID.
func (s *APIService) importPersonalRecordMemo(
	ctx context.Context,
	user *store.User,
	uid string,
	createdTs, updatedTs int64,
	content string,
	policy apipb.ImportMemosRequest_ConflictPolicy,
) (personalRecordImportResult, error) {
	existing, err := s.Store.GetMemo(ctx, &store.FindMemo{UID: &uid})
	if err != nil {
		return personalRecordImportCreated, errors.Wrap(err, "failed to look up memo")
	}
	if existing != nil {
		if existing.CreatorID != user.ID {
			uid = shortuuid.New()
		} else {
			switch policy {
			case apipb.ImportMemosRequest_SKIP:
				return personalRecordImportSkipped, nil
			case apipb.ImportMemosRequest_REPLACE:
				next := *existing
				next.Content = content
				if err := memopayload.RebuildMemoPayload(ctx, &next, s.MarkdownService); err != nil {
					return personalRecordImportCreated, errors.Wrap(err, "failed to build the memo payload")
				}
				update := &store.UpdateMemo{
					ID:        existing.ID,
					Content:   &next.Content,
					Payload:   next.Payload,
					CreatedTs: &createdTs,
					UpdatedTs: &updatedTs,
				}
				if err := s.applyMemoMutation(ctx, existing, nil, update, nil, nil); err != nil {
					return personalRecordImportCreated, errors.Wrap(err, "failed to replace memo")
				}
				return personalRecordImportUpdated, nil
			default:
				// DUPLICATE keeps the user's memo and adds the archive's
				// version beside it.
				uid = shortuuid.New()
			}
		}
	}
	memo := &store.Memo{
		UID:        uid,
		CreatorID:  user.ID,
		Content:    content,
		Visibility: store.Private,
		CreatedTs:  createdTs,
		UpdatedTs:  updatedTs,
	}
	if err := memopayload.RebuildMemoPayload(ctx, memo, s.MarkdownService); err != nil {
		return personalRecordImportCreated, errors.Wrap(err, "failed to build the memo payload")
	}
	if err := s.createMemoWithMutation(ctx, user, memo, nil, nil, nil, nil); err != nil {
		return personalRecordImportCreated, errors.Wrap(err, "failed to create memo")
	}
	return personalRecordImportCreated, nil
}
