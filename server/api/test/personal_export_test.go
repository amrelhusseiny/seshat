package test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memoexport"
	"github.com/usememos/memos/core/personalrecord"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/api"
	"github.com/usememos/memos/store"
)

// Tasks and calendar events are memos, so they travel in an archive as memos:
// the exporter writes no task or event directory, and importing the memos makes
// the records again.
func TestExportAndImportTasksAndCalendarEvents(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()

	owner, err := ts.CreateRegularUser(ctx, "planner")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)

	due := time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)
	task, err := ts.Service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{Task: &apipb.Task{
		Title:       "File the report",
		Description: "Include Q3 numbers",
		Status:      apipb.TaskStatus_TASK_STATUS_IN_PROGRESS,
		Priority:    apipb.TaskPriority_TASK_PRIORITY_HIGH,
		DueTime:     timestamppb.New(due),
		Tags:        []string{"work", "finance"},
	}})
	require.NoError(t, err)
	finished, err := ts.Service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{Task: &apipb.Task{
		Title: "Book a dentist",
	}})
	require.NoError(t, err)
	finished, err = ts.Service.UpdateTask(ownerCtx, &apipb.UpdateTaskRequest{
		Task:       &apipb.Task{Name: finished.Name, Status: apipb.TaskStatus_TASK_STATUS_DONE},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"status"}},
	})
	require.NoError(t, err)
	require.NotNil(t, finished.CompletedTime)

	start := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)
	event, err := ts.Service.CreateCalendarEvent(ownerCtx, &apipb.CreateCalendarEventRequest{Event: &apipb.CalendarEvent{
		Title:       "Design review",
		Description: "Walk through the month grid",
		Location:    "Room 2",
		StartTime:   timestamppb.New(start),
		EndTime:     timestamppb.New(start.Add(time.Hour)),
		Color:       "#3366ff",
		Timezone:    "Europe/Berlin",
	}})
	require.NoError(t, err)

	// A peer's plan never enters the owner's archive.
	peer, err := ts.CreateRegularUser(ctx, "peer-planner")
	require.NoError(t, err)
	peerCtx := ts.CreateUserContext(ctx, peer.ID)
	_, err = ts.Service.CreateTask(peerCtx, &apipb.CreateTaskRequest{Task: &apipb.Task{Title: "Peer task"}})
	require.NoError(t, err)
	_, err = ts.Service.CreateCalendarEvent(peerCtx, &apipb.CreateCalendarEventRequest{Event: &apipb.CalendarEvent{
		Title: "Peer event", StartTime: timestamppb.New(start), EndTime: timestamppb.New(start.Add(time.Hour)),
	}})
	require.NoError(t, err)

	archive := exportArchive(t, ts, owner)
	require.Equal(t, &memoexport.Counts{Memos: 3}, archive.Manifest.Counts)
	require.Empty(t, archive.Tasks)
	require.Empty(t, archive.CalendarEvents)

	taskUID := taskUIDFromName(t, task.Name)
	eventUID := eventUIDFromName(t, event.Name)

	// The records are memos, with their fields written out.
	byUID := make(map[string]string, len(archive.Memos))
	for _, record := range archive.Memos {
		content, err := archive.Content(record)
		require.NoError(t, err)
		byUID[record.UID] = string(content)
	}
	exportedTask, ok := personalrecord.ParseTask(byUID[taskUID])
	require.True(t, ok)
	require.Equal(t, "File the report", exportedTask.Title)
	require.Equal(t, "Include Q3 numbers", exportedTask.Description)
	require.Equal(t, personalrecord.StatusInProgress, exportedTask.Status)
	require.Equal(t, personalrecord.PriorityHigh, exportedTask.Priority)
	require.Equal(t, []string{"work", "finance"}, exportedTask.Tags)
	require.Equal(t, due, exportedTask.Due)
	require.True(t, exportedTask.Completed.IsZero())

	exportedEvent, ok := personalrecord.ParseEvent(byUID[eventUID])
	require.True(t, ok)
	require.Equal(t, "Design review", exportedEvent.Title)
	require.Equal(t, "Room 2", exportedEvent.Location)
	require.Equal(t, start, exportedEvent.Start)
	require.Equal(t, start.Add(time.Hour), exportedEvent.End)
	require.Equal(t, "3366ff", exportedEvent.Color)
	require.Equal(t, "Europe/Berlin", exportedEvent.Timezone)

	// Importing into another account owns the memos and rerolls their UIDs,
	// because the exporter still holds the originals. Derivation makes the
	// records from the imported memos.
	importer, err := ts.CreateRegularUser(ctx, "importer")
	require.NoError(t, err)
	importerCtx := ts.CreateUserContext(ctx, importer.ID)
	report, err := ts.Service.ImportMemoExport(importerCtx, importer, archive, apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.Equal(t, int32(3), report.Created)
	require.Zero(t, report.TasksCreated)
	require.Zero(t, report.CalendarEventsCreated)
	require.Zero(t, report.Failed)
	require.Empty(t, report.Failures)

	importedTasks, err := ts.Store.ListTasks(ctx, &store.FindTask{CreatorID: &importer.ID})
	require.NoError(t, err)
	require.Len(t, importedTasks, 2)
	for _, imported := range importedTasks {
		require.Equal(t, importer.ID, imported.CreatorID)
		require.NotEqual(t, taskUID, imported.UID)
	}
	importedEvents, err := ts.Store.ListCalendarEvents(ctx, &store.FindCalendarEvent{CreatorID: &importer.ID})
	require.NoError(t, err)
	require.Len(t, importedEvents, 1)
	require.Equal(t, "Design review", importedEvents[0].Title)
	require.Equal(t, start.Unix(), importedEvents[0].StartTs)
	require.Equal(t, start.Add(time.Hour).Unix(), importedEvents[0].EndTs)

	// Re-importing into the exporter replaces their own memos in place, so the
	// records keep their UIDs.
	replaceReport, err := ts.Service.ImportMemoExport(ownerCtx, owner, archive, apipb.ImportMemosRequest_REPLACE)
	require.NoError(t, err)
	require.Equal(t, int32(3), replaceReport.Updated)
	require.Zero(t, replaceReport.Created)
	require.Zero(t, replaceReport.Failed)

	keep, err := ts.Store.GetTask(ctx, &store.FindTask{UID: &taskUID, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, keep)
	require.Equal(t, "File the report", keep.Title)

	// Re-importing under SKIP leaves the memos alone.
	skipReport, err := ts.Service.ImportMemoExport(ownerCtx, owner, archive, apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.Equal(t, int32(3), skipReport.Skipped)

	// DUPLICATE keeps the owner's memos and adds the archive's copies beside
	// them, which derivation turns into a second set of records.
	duplicateReport, err := ts.Service.ImportMemoExport(ownerCtx, owner, archive, apipb.ImportMemosRequest_DUPLICATE)
	require.NoError(t, err)
	require.Equal(t, int32(3), duplicateReport.Created)

	ownerTasks, err := ts.Store.ListTasks(ctx, &store.FindTask{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Len(t, ownerTasks, 4)
	ownerEvents, err := ts.Store.ListCalendarEvents(ctx, &store.FindCalendarEvent{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Len(t, ownerEvents, 2)
}

// An older archive keeps its tasks and calendar events in their own
// directories. Importing it still yields working records, now as memos.
func TestImportLegacyPersonalRecordDirectories(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()

	user, err := ts.CreateRegularUser(ctx, "legacy-planner")
	require.NoError(t, err)
	userCtx := ts.CreateUserContext(ctx, user.ID)

	due := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	archive := &memoexport.File{
		Manifest: &memoexport.Manifest{
			Format:     memoexport.Format,
			Generator:  memoexport.Generator{Name: "memos", Version: "0.32.0"},
			ExportTime: "2026-11-20T09:00:00Z",
			Scope:      memoexport.Scope{Kind: memoexport.ScopeKindUser, User: &memoexport.ScopeUser{Username: "legacy-planner"}},
			Counts:     &memoexport.Counts{Tasks: 1, CalendarEvents: 1},
		},
		Tasks: []*memoexport.Task{{
			UID:         "LegacyTask1",
			Creator:     "legacy-planner",
			Title:       "Renew the passport",
			Description: "Book an appointment",
			Status:      "TODO",
			Priority:    "HIGH",
			DueTime:     memoexport.FormatTime(due.Unix()),
			Tags:        []string{"admin"},
			CreateTime:  "2026-11-18T09:00:00Z",
			UpdateTime:  "2026-11-19T09:00:00Z",
		}},
		CalendarEvents: []*memoexport.CalendarEvent{{
			UID:        "LegacyEvent",
			Creator:    "legacy-planner",
			Title:      "Visa interview",
			Location:   "Embassy",
			StartTime:  memoexport.FormatTime(due.Add(48 * time.Hour).Unix()),
			EndTime:    memoexport.FormatTime(due.Add(49 * time.Hour).Unix()),
			Color:      "#112233",
			Timezone:   "Europe/Berlin",
			CreateTime: "2026-11-18T09:00:00Z",
			UpdateTime: "2026-11-19T09:00:00Z",
		}},
	}

	report, err := ts.Service.ImportMemoExport(userCtx, user, archive, apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.Equal(t, int32(1), report.TasksCreated)
	require.Equal(t, int32(1), report.CalendarEventsCreated)

	// Each record now has the memo it should have had, and the memo alone
	// describes it.
	uid := "LegacyTask1"
	memo, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid, CreatorID: &user.ID})
	require.NoError(t, err)
	require.NotNil(t, memo)
	task, ok := personalrecord.ParseTask(memo.Content)
	require.True(t, ok)
	require.Equal(t, "Renew the passport", task.Title)
	require.Equal(t, personalrecord.PriorityHigh, task.Priority)
	require.True(t, strings.Contains(memo.Content, "Task: Renew the passport #admin"))

	eventUID := "LegacyEvent"
	eventMemo, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &eventUID, CreatorID: &user.ID})
	require.NoError(t, err)
	require.NotNil(t, eventMemo)
	event, ok := personalrecord.ParseEvent(eventMemo.Content)
	require.True(t, ok)
	require.Equal(t, "Visa interview", event.Title)
	require.Equal(t, "Embassy", event.Location)
}

func taskUIDFromName(t *testing.T, name string) string {
	t.Helper()
	uid, err := api.ExtractTaskUIDFromName(name)
	require.NoError(t, err)
	return uid
}

func eventUIDFromName(t *testing.T, name string) string {
	t.Helper()
	uid, err := api.ExtractCalendarEventUIDFromName(name)
	require.NoError(t, err)
	return uid
}
