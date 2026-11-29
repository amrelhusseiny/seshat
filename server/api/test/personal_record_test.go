package test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/usememos/memos/core/personalrecord"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/server/api"
	"github.com/usememos/memos/store"
)

// A memo written by hand in the Task:/Event: format becomes a task or an event
// as soon as it is saved, and editing or deleting the memo takes the record
// with it.
func TestMemoContentDrivesTasksAndEvents(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()

	owner, err := ts.CreateRegularUser(ctx, "note-taker")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)

	memo, err := ts.Service.CreateMemo(ownerCtx, &apipb.CreateMemoRequest{Memo: &apipb.Memo{
		Content: "Task: Water the plants #home\nDue: 2026-12-03 08:00\nPriority: low\n\nThey look thirsty.",
	}})
	require.NoError(t, err)
	uid, err := api.ExtractMemoUIDFromName(memo.Name)
	require.NoError(t, err)

	task, err := ts.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, task)
	require.Equal(t, "Water the plants", task.Title)
	require.Equal(t, "They look thirsty.", task.Description)
	require.Equal(t, store.TaskPriorityLow, task.Priority)
	require.Equal(t, store.TaskStatusTodo, task.Status)
	require.Equal(t, []string{"home"}, task.Tags)
	require.NotNil(t, task.DueTs)
	require.Equal(t, 8, time.Unix(*task.DueTs, 0).In(time.Local).Hour())

	// Editing the memo content rewrites the record, including its state.
	_, err = ts.Service.UpdateMemo(ownerCtx, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{
			Name:    memo.Name,
			Content: "Task: Water the plants #home #garden\nStatus: done\n\nThey look happy.",
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)
	task, err = ts.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, task)
	require.Equal(t, store.TaskStatusDone, task.Status)
	require.Equal(t, []string{"home", "garden"}, task.Tags)
	require.Equal(t, "They look happy.", task.Description)
	require.NotNil(t, task.CompletedTs)

	// Replacing the marker turns the same memo into an event.
	_, err = ts.Service.UpdateMemo(ownerCtx, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{
			Name:    memo.Name,
			Content: "Event: Garden club\nStart: 2026-12-04T18:00:00Z\nEnd: 2026-12-04T19:00:00Z\nLocation: The shed",
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)
	task, err = ts.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Nil(t, task)
	event, err := ts.Store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, event)
	require.Equal(t, "Garden club", event.Title)
	require.Equal(t, "The shed", event.Location)

	// Dropping the marker drops the record.
	_, err = ts.Service.UpdateMemo(ownerCtx, &apipb.UpdateMemoRequest{
		Memo:       &apipb.Memo{Name: memo.Name, Content: "Just a note now"},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)
	event, err = ts.Store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Nil(t, event)

	// Deleting a record memo deletes the record.
	_, err = ts.Service.UpdateMemo(ownerCtx, &apipb.UpdateMemoRequest{
		Memo: &apipb.Memo{
			Name:    memo.Name,
			Content: "Task: One last thing\n\nBefore the memo goes.",
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)
	_, err = ts.Service.DeleteMemo(ownerCtx, &apipb.DeleteMemoRequest{Name: memo.Name})
	require.NoError(t, err)
	task, err = ts.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Nil(t, task)
}

// The task and event APIs write memos, so every record they create is also a
// memo with the documented format.
func TestTaskAndEventAPIsWriteMemos(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()

	owner, err := ts.CreateRegularUser(ctx, "api-writer")
	require.NoError(t, err)
	ownerCtx := ts.CreateUserContext(ctx, owner.ID)

	task, err := ts.Service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{Task: &apipb.Task{
		Title: "Publish the notes", Tags: []string{"writing"},
	}})
	require.NoError(t, err)
	uid := taskUIDFromName(t, task.Name)
	memo, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, memo)
	parsed, ok := personalrecord.ParseTask(memo.Content)
	require.True(t, ok)
	require.Equal(t, "Publish the notes", parsed.Title)
	require.Equal(t, []string{"writing"}, parsed.Tags)

	// Editing the memo (not the task RPC) updates the task.
	_, err = ts.Service.UpdateMemo(ownerCtx, &apipb.UpdateMemoRequest{
		Memo:       &apipb.Memo{Name: "memos/" + uid, Content: "Task: Publish the notes\nStatus: canceled\n\nDropped."},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content"}},
	})
	require.NoError(t, err)
	reloaded, err := ts.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	require.Equal(t, store.TaskStatusCanceled, reloaded.Status)
	require.Equal(t, "Dropped.", reloaded.Description)

	// Deleting the record deletes its memo.
	_, err = ts.Service.DeleteTask(ownerCtx, &apipb.DeleteTaskRequest{Name: task.Name})
	require.NoError(t, err)
	memo, err = ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Nil(t, memo)
}

// Records created before memos backed tasks and events are given their memo at
// startup. The backfill is idempotent, so a restart does not duplicate memos.
func TestBackfillPersonalRecordMemos(t *testing.T) {
	ts := NewTestService(t)
	defer ts.Cleanup()
	ctx := context.Background()

	owner, err := ts.CreateRegularUser(ctx, "early-adopter")
	require.NoError(t, err)
	due := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	created, err := ts.Store.CreateTask(ctx, &store.CreateTask{
		UID:         "EarlyTask",
		CreatorID:   owner.ID,
		CreatedTs:   time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC).Unix(),
		UpdatedTs:   time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC).Unix(),
		Title:       "Old task",
		Description: "Kept from before the change",
		Status:      store.TaskStatusInProgress,
		Priority:    store.TaskPriorityHigh,
		DueTs:       new(due.Unix()),
		Tags:        []string{"legacy"},
	})
	require.NoError(t, err)
	require.NotNil(t, created)

	require.NoError(t, ts.Service.BackfillPersonalRecordMemos(ctx))
	uid := "EarlyTask"
	memo, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, memo)
	parsed, ok := personalrecord.ParseTask(memo.Content)
	require.True(t, ok)
	require.Equal(t, "Old task", parsed.Title)
	require.Equal(t, "Kept from before the change", parsed.Description)
	require.Equal(t, personalrecord.StatusInProgress, parsed.Status)
	require.Equal(t, personalrecord.PriorityHigh, parsed.Priority)
	require.Equal(t, []string{"legacy"}, parsed.Tags)
	require.Equal(t, due, parsed.Due)
	require.Equal(t, memo.CreatedTs, created.CreatedTs)
	require.Equal(t, memo.UpdatedTs, created.UpdatedTs)

	// A second pass finds the memo and leaves it alone.
	require.NoError(t, ts.Service.BackfillPersonalRecordMemos(ctx))
	reloaded, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Equal(t, memo.ID, reloaded.ID)
}
