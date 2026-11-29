package test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memoexport"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/api"
	"github.com/usememos/memos/store"
)

// Tasks and calendar events travel with the same archive as memos: the exporter
// writes their records, and an importer gets fresh UIDs and their own owner.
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
	require.Equal(t, &memoexport.Counts{Tasks: 2, CalendarEvents: 1}, archive.Manifest.Counts)
	require.Len(t, archive.Tasks, 2)
	require.Len(t, archive.CalendarEvents, 1)

	taskUID := taskUIDFromName(t, task.Name)
	finishedUID := taskUIDFromName(t, finished.Name)
	eventUID := eventUIDFromName(t, event.Name)

	byUID := make(map[string]*memoexport.Task, len(archive.Tasks))
	for _, record := range archive.Tasks {
		byUID[record.UID] = record
		require.Equal(t, "planner", record.Creator)
	}
	exportedTask := byUID[taskUID]
	require.NotNil(t, exportedTask)
	require.Equal(t, "File the report", exportedTask.Title)
	require.Equal(t, "Include Q3 numbers", exportedTask.Description)
	require.Equal(t, "IN_PROGRESS", exportedTask.Status)
	require.Equal(t, "HIGH", exportedTask.Priority)
	require.Equal(t, []string{"work", "finance"}, exportedTask.Tags)
	require.Equal(t, due.Format(time.RFC3339), exportedTask.DueTime)
	require.Empty(t, exportedTask.CompletedTime)

	exportedFinished := byUID[finishedUID]
	require.NotNil(t, exportedFinished)
	require.Equal(t, "DONE", exportedFinished.Status)
	require.NotEmpty(t, exportedFinished.CompletedTime)

	exportedEvent := archive.CalendarEvents[0]
	require.Equal(t, eventUID, exportedEvent.UID)
	require.Equal(t, "planner", exportedEvent.Creator)
	require.Equal(t, "Design review", exportedEvent.Title)
	require.Equal(t, "Room 2", exportedEvent.Location)
	require.Equal(t, start.Format(time.RFC3339), exportedEvent.StartTime)
	require.Equal(t, start.Add(time.Hour).Format(time.RFC3339), exportedEvent.EndTime)
	require.Equal(t, "#3366ff", exportedEvent.Color)
	require.Equal(t, "Europe/Berlin", exportedEvent.Timezone)

	// Importing into another account owns the records and rerolls their UIDs,
	// because the exporter still holds the originals.
	importer, err := ts.CreateRegularUser(ctx, "importer")
	require.NoError(t, err)
	importerCtx := ts.CreateUserContext(ctx, importer.ID)
	report, err := ts.Service.ImportMemoExport(importerCtx, importer, archive, apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.Equal(t, int32(2), report.TasksCreated)
	require.Equal(t, int32(1), report.CalendarEventsCreated)
	require.Zero(t, report.TasksFailed)
	require.Zero(t, report.CalendarEventsFailed)
	require.Empty(t, report.Failures)

	importedTasks, err := ts.Store.ListTasks(ctx, &store.FindTask{CreatorID: &importer.ID})
	require.NoError(t, err)
	require.Len(t, importedTasks, 2)
	for _, imported := range importedTasks {
		require.Equal(t, importer.ID, imported.CreatorID)
		require.NotEqual(t, taskUID, imported.UID)
		require.NotEqual(t, finishedUID, imported.UID)
	}

	importedEvents, err := ts.Store.ListCalendarEvents(ctx, &store.FindCalendarEvent{CreatorID: &importer.ID})
	require.NoError(t, err)
	require.Len(t, importedEvents, 1)
	require.Equal(t, importer.ID, importedEvents[0].CreatorID)
	require.NotEqual(t, eventUID, importedEvents[0].UID)
	require.Equal(t, "Design review", importedEvents[0].Title)
	require.Equal(t, start.Unix(), importedEvents[0].StartTs)
	require.Equal(t, start.Add(time.Hour).Unix(), importedEvents[0].EndTs)

	// Re-importing into the exporter replaces their own records in place.
	replaceReport, err := ts.Service.ImportMemoExport(ownerCtx, owner, archive, apipb.ImportMemosRequest_REPLACE)
	require.NoError(t, err)
	require.Equal(t, int32(2), replaceReport.TasksUpdated)
	require.Equal(t, int32(1), replaceReport.CalendarEventsUpdated)
	require.Zero(t, replaceReport.TasksCreated)
	require.Zero(t, replaceReport.CalendarEventsCreated)
	require.Zero(t, replaceReport.TasksFailed)

	keepUID := taskUID
	keep, err := ts.Store.GetTask(ctx, &store.FindTask{UID: &keepUID, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, keep)
	require.Equal(t, "File the report", keep.Title)

	// Re-importing under SKIP leaves the records alone.
	skipReport, err := ts.Service.ImportMemoExport(ownerCtx, owner, archive, apipb.ImportMemosRequest_SKIP)
	require.NoError(t, err)
	require.Equal(t, int32(2), skipReport.TasksSkipped)
	require.Equal(t, int32(1), skipReport.CalendarEventsSkipped)

	// DUPLICATE keeps the owner's records and adds the archive's copies beside them.
	duplicateReport, err := ts.Service.ImportMemoExport(ownerCtx, owner, archive, apipb.ImportMemosRequest_DUPLICATE)
	require.NoError(t, err)
	require.Equal(t, int32(2), duplicateReport.TasksCreated)
	require.Equal(t, int32(1), duplicateReport.CalendarEventsCreated)
	require.Zero(t, duplicateReport.TasksSkipped)
	require.Zero(t, duplicateReport.CalendarEventsSkipped)

	ownerTasks, err := ts.Store.ListTasks(ctx, &store.FindTask{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Len(t, ownerTasks, 4)
	ownerEvents, err := ts.Store.ListCalendarEvents(ctx, &store.FindCalendarEvent{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Len(t, ownerEvents, 2)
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
