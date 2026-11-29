package test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/store"
)

func int64Ptr(value int64) *int64 { return &value }

func TestTaskCRUDAndOwnership(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	defer ts.Close()

	owner, err := createTestingUserWithRole(ctx, ts, "task-owner", store.RoleUser)
	require.NoError(t, err)
	peer, err := createTestingUserWithRole(ctx, ts, "task-peer", store.RoleUser)
	require.NoError(t, err)

	uid := "task-created"
	due := int64(1_800_000_000)
	created, err := ts.CreateTask(ctx, &store.CreateTask{
		UID:         uid,
		CreatorID:   owner.ID,
		CreatedTs:   1_700_000_000,
		UpdatedTs:   1_700_000_000,
		Title:       "Plan the week",
		Description: "Sort the backlog",
		Status:      store.TaskStatusTodo,
		Priority:    store.TaskPriorityHigh,
		DueTs:       &due,
		Tags:        []string{"work", "planning"},
	})
	require.NoError(t, err)
	require.NotZero(t, created.ID)
	require.Equal(t, []string{"work", "planning"}, created.Tags)

	found, err := ts.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, found)
	require.Equal(t, created.ID, found.ID)
	require.Equal(t, store.TaskStatusTodo, found.Status)
	require.Equal(t, store.TaskPriorityHigh, found.Priority)
	require.NotNil(t, found.DueTs)
	require.Equal(t, due, *found.DueTs)

	// Another account can never see the task.
	other, err := ts.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &peer.ID})
	require.NoError(t, err)
	require.Nil(t, other)
	peerTasks, err := ts.ListTasks(ctx, &store.FindTask{CreatorID: &peer.ID})
	require.NoError(t, err)
	require.Empty(t, peerTasks)

	// A no-op update must still return the row (MySQL reports zero changed rows).
	same, err := ts.UpdateTask(ctx, &store.UpdateTask{
		ID:        created.ID,
		CreatorID: owner.ID,
		UpdatedTs: 1_700_000_100,
		Title:     &created.Title,
	})
	require.NoError(t, err)
	require.Equal(t, created.ID, same.ID)

	title := "Plan the next week"
	done := store.TaskStatusDone
	completed := int64(1_700_000_500)
	updated, err := ts.UpdateTask(ctx, &store.UpdateTask{
		ID:          created.ID,
		CreatorID:   owner.ID,
		UpdatedTs:   1_700_000_500,
		Title:       &title,
		Status:      &done,
		CompletedTs: store.OptionalInt64{Value: &completed, Set: true},
		DueTs:       store.OptionalInt64{Value: nil, Set: true},
	})
	require.NoError(t, err)
	require.Equal(t, title, updated.Title)
	require.Equal(t, store.TaskStatusDone, updated.Status)
	require.Nil(t, updated.DueTs, "an explicit clear removes the due time")
	require.NotNil(t, updated.CompletedTs)

	// A foreign creator id cannot update or delete the task.
	stolen := "stolen"
	_, err = ts.UpdateTask(ctx, &store.UpdateTask{
		ID: created.ID, CreatorID: peer.ID, UpdatedTs: 1_700_000_600, Title: &stolen,
	})
	require.ErrorIs(t, err, sql.ErrNoRows)
	require.NoError(t, ts.DeleteTask(ctx, &store.DeleteTask{ID: created.ID, CreatorID: peer.ID}))
	stillThere, err := ts.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, stillThere)

	require.NoError(t, ts.DeleteTask(ctx, &store.DeleteTask{ID: created.ID, CreatorID: owner.ID}))
	gone, err := ts.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Nil(t, gone)
}

func TestTaskFiltersPaginationAndTags(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	defer ts.Close()

	owner, err := createTestingUserWithRole(ctx, ts, "task-filter-owner", store.RoleUser)
	require.NoError(t, err)

	fixtures := []struct {
		uid    string
		status store.TaskStatus
		due    *int64
	}{
		{"task-early", store.TaskStatusTodo, int64Ptr(1_000)},
		{"task-middle", store.TaskStatusInProgress, int64Ptr(2_000)},
		{"task-late", store.TaskStatusDone, int64Ptr(3_000)},
		{"task-no-due", store.TaskStatusCanceled, nil},
		{"task-errands", store.TaskStatusTodo, nil},
	}
	for _, fixture := range fixtures {
		_, err := ts.CreateTask(ctx, &store.CreateTask{
			UID:         fixture.uid,
			CreatorID:   owner.ID,
			CreatedTs:   1_700_000_000,
			UpdatedTs:   1_700_000_000,
			Title:       "Task " + fixture.uid,
			Description: "Details for " + fixture.uid,
			Status:      fixture.status,
			Priority:    store.TaskPriorityNone,
			DueTs:       fixture.due,
		})
		require.NoError(t, err)
	}

	all, err := ts.ListTasks(ctx, &store.FindTask{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Len(t, all, 5)

	open, err := ts.ListTasks(ctx, &store.FindTask{
		CreatorID:  &owner.ID,
		StatusList: []store.TaskStatus{store.TaskStatusTodo, store.TaskStatusInProgress},
	})
	require.NoError(t, err)
	require.Len(t, open, 3)

	after, before := int64(1_500), int64(2_500)
	window, err := ts.ListTasks(ctx, &store.FindTask{CreatorID: &owner.ID, DueAfter: &after, DueBefore: &before})
	require.NoError(t, err)
	require.Len(t, window, 1)
	require.Equal(t, "task-middle", window[0].UID)

	query := "DETAILS FOR TASK-EARLY"
	matched, err := ts.ListTasks(ctx, &store.FindTask{CreatorID: &owner.ID, Query: &query})
	require.NoError(t, err)
	require.Len(t, matched, 1, "search is case-insensitive across title and description")
	require.Equal(t, "task-early", matched[0].UID)

	countFind := &store.FindTask{CreatorID: &owner.ID}
	total, err := ts.CountTasks(ctx, countFind)
	require.NoError(t, err)
	require.Equal(t, int32(5), total)

	limit, offset := 2, 0
	page, err := ts.ListTasks(ctx, &store.FindTask{CreatorID: &owner.ID, Limit: &limit, Offset: &offset})
	require.NoError(t, err)
	require.Len(t, page, 2)
	offset = 4
	tail, err := ts.ListTasks(ctx, &store.FindTask{CreatorID: &owner.ID, Limit: &limit, Offset: &offset})
	require.NoError(t, err)
	require.Len(t, tail, 1)
	require.NotEqual(t, page[0].UID, tail[0].UID)

	// Unfinished work sorts before finished work, then by due time.
	require.Equal(t, "task-early", page[0].UID)
	require.Equal(t, "task-middle", page[1].UID)

	require.Empty(t, store.DecodeTaskTags("not json"))
	require.Equal(t, []string{}, store.DecodeTaskTags(""))
	encoded, err := store.EncodeTaskTags(nil)
	require.NoError(t, err)
	require.Equal(t, "[]", encoded)
}

func TestDeleteUserRemovesOwnTasksAndCalendarEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	defer ts.Close()

	owner, err := createTestingUserWithRole(ctx, ts, "plan-owner", store.RoleUser)
	require.NoError(t, err)
	peer, err := createTestingUserWithRole(ctx, ts, "plan-peer", store.RoleUser)
	require.NoError(t, err)

	for _, fixture := range []struct {
		uid     string
		creator int32
	}{
		{"task-owner", owner.ID},
		{"task-peer", peer.ID},
	} {
		_, err := ts.CreateTask(ctx, &store.CreateTask{
			UID: fixture.uid, CreatorID: fixture.creator, CreatedTs: 1, UpdatedTs: 1,
			Title: fixture.uid, Status: store.TaskStatusTodo, Priority: store.TaskPriorityNone,
		})
		require.NoError(t, err)
		_, err = ts.CreateCalendarEvent(ctx, &store.CreateCalendarEvent{
			UID: "event-" + fixture.uid, CreatorID: fixture.creator, CreatedTs: 1, UpdatedTs: 1,
			Title: fixture.uid, StartTs: 1_000, EndTs: 2_000,
		})
		require.NoError(t, err)
	}

	_, err = ts.DeleteUser(ctx, &store.DeleteUser{ID: owner.ID})
	require.NoError(t, err)

	remainingTasks, err := ts.ListTasks(ctx, &store.FindTask{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Empty(t, remainingTasks)
	remainingEvents, err := ts.ListCalendarEvents(ctx, &store.FindCalendarEvent{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Empty(t, remainingEvents)

	peerTasks, err := ts.ListTasks(ctx, &store.FindTask{CreatorID: &peer.ID})
	require.NoError(t, err)
	require.Len(t, peerTasks, 1)
	peerEvents, err := ts.ListCalendarEvents(ctx, &store.FindCalendarEvent{CreatorID: &peer.ID})
	require.NoError(t, err)
	require.Len(t, peerEvents, 1)
}
