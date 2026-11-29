package api

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

func createTaskTestUser(ctx context.Context, t *testing.T, service *APIService, username string) *store.User {
	t.Helper()
	user, err := service.Store.CreateUser(ctx, &store.User{
		Username: username,
		Role:     store.RoleUser,
		Email:    username + "@example.com",
	})
	require.NoError(t, err)
	return user
}

func manyTaskTags(count int) []string {
	tags := make([]string, 0, count)
	for index := range count {
		tags = append(tags, "tag-"+string(rune('a'+index)))
	}
	return tags
}

func taskMask(paths ...string) *fieldmaskpb.FieldMask {
	return &fieldmaskpb.FieldMask{Paths: paths}
}

func TestTaskServiceRequiresAuthentication(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()

	_, err := service.ListTasks(ctx, &apipb.ListTasksRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.CreateTask(ctx, &apipb.CreateTaskRequest{Task: &apipb.Task{Title: "Task"}})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.GetTask(ctx, &apipb.GetTaskRequest{Name: "tasks/abc"})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.UpdateTask(ctx, &apipb.UpdateTaskRequest{Task: &apipb.Task{Name: "tasks/abc"}})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.DeleteTask(ctx, &apipb.DeleteTaskRequest{Name: "tasks/abc"})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestTaskServiceCRUD(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	owner := createTaskTestUser(ctx, t, service, "task-api-owner")
	ownerCtx := userCtx(ctx, owner.ID)

	due := time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)
	created, err := service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{
		Task: &apipb.Task{
			Title:    "  File the report  ",
			Status:   apipb.TaskStatus_TASK_STATUS_IN_PROGRESS,
			Priority: apipb.TaskPriority_TASK_PRIORITY_HIGH,
			DueTime:  timestamppb.New(due),
			Tags:     []string{" work ", "work", "", "finance"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, "File the report", created.Title)
	require.Equal(t, apipb.TaskStatus_TASK_STATUS_IN_PROGRESS, created.Status)
	require.Equal(t, apipb.TaskPriority_TASK_PRIORITY_HIGH, created.Priority)
	require.Equal(t, []string{"work", "finance"}, created.Tags)
	require.Equal(t, due.Unix(), created.DueTime.AsTime().Unix())
	require.Equal(t, BuildUserName(owner.Username), created.Creator)
	require.Nil(t, created.CompletedTime)

	got, err := service.GetTask(ownerCtx, &apipb.GetTaskRequest{Name: created.Name})
	require.NoError(t, err)
	require.Equal(t, created.Name, got.Name)

	done, err := service.UpdateTask(ownerCtx, &apipb.UpdateTaskRequest{
		Task:       &apipb.Task{Name: created.Name, Status: apipb.TaskStatus_TASK_STATUS_DONE},
		UpdateMask: taskMask("status"),
	})
	require.NoError(t, err)
	require.Equal(t, apipb.TaskStatus_TASK_STATUS_DONE, done.Status)
	require.NotNil(t, done.CompletedTime, "marking a task done records the completion time")
	require.Equal(t, "File the report", done.Title, "masked updates keep the other fields")

	reopened, err := service.UpdateTask(ownerCtx, &apipb.UpdateTaskRequest{
		Task:       &apipb.Task{Name: created.Name, Status: apipb.TaskStatus_TASK_STATUS_TODO},
		UpdateMask: taskMask("status"),
	})
	require.NoError(t, err)
	require.Equal(t, apipb.TaskStatus_TASK_STATUS_TODO, reopened.Status)
	require.Nil(t, reopened.CompletedTime, "leaving DONE clears the completion time")

	cleared, err := service.UpdateTask(ownerCtx, &apipb.UpdateTaskRequest{
		Task:       &apipb.Task{Name: created.Name},
		UpdateMask: taskMask("due_time"),
	})
	require.NoError(t, err)
	require.Nil(t, cleared.DueTime)

	// Toggling done again sets a fresh completion time.
	redone, err := service.UpdateTask(ownerCtx, &apipb.UpdateTaskRequest{
		Task:       &apipb.Task{Name: created.Name, Status: apipb.TaskStatus_TASK_STATUS_DONE},
		UpdateMask: taskMask("status", "priority"),
	})
	require.NoError(t, err)
	require.NotNil(t, redone.CompletedTime)

	listed, err := service.ListTasks(ownerCtx, &apipb.ListTasksRequest{})
	require.NoError(t, err)
	require.Len(t, listed.Tasks, 1)
	require.Equal(t, int32(1), listed.TotalSize)
	require.Empty(t, listed.NextPageToken)

	_, err = service.DeleteTask(ownerCtx, &apipb.DeleteTaskRequest{Name: created.Name})
	require.NoError(t, err)
	_, err = service.GetTask(ownerCtx, &apipb.GetTaskRequest{Name: created.Name})
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestTaskServiceValidatesInput(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	owner := createTaskTestUser(ctx, t, service, "task-api-validation")
	ownerCtx := userCtx(ctx, owner.ID)

	for name, task := range map[string]*apipb.Task{
		"missing task":        nil,
		"empty title":         {Title: "   "},
		"too long title":      {Title: string(make([]rune, 501))},
		"invalid status":      {Title: "Task", Status: apipb.TaskStatus(99)},
		"invalid priority":    {Title: "Task", Priority: apipb.TaskPriority(99)},
		"too many tags":       {Title: "Task", Tags: manyTaskTags(51)},
		"tag is too long":     {Title: "Task", Tags: []string{string(make([]rune, 65))}},
		"description too big": {Title: "Task", Description: string(make([]rune, 20_001))},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{Task: task})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}

	created, err := service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{Task: &apipb.Task{Title: "Task"}})
	require.NoError(t, err)

	_, err = service.UpdateTask(ownerCtx, &apipb.UpdateTaskRequest{Task: &apipb.Task{Name: created.Name}})
	require.Equal(t, codes.InvalidArgument, status.Code(err), "an update needs a mask")

	_, err = service.UpdateTask(ownerCtx, &apipb.UpdateTaskRequest{
		Task:       &apipb.Task{Name: created.Name, Title: "Task"},
		UpdateMask: taskMask("creator"),
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err), "unknown mask paths are rejected")

	_, err = service.UpdateTask(ownerCtx, &apipb.UpdateTaskRequest{
		Task:       &apipb.Task{Name: created.Name, Title: "  "},
		UpdateMask: taskMask("title"),
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	_, err = service.GetTask(ownerCtx, &apipb.GetTaskRequest{Name: "memos/not-a-task"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestTaskServiceIsPrivateToItsCreator(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	owner := createTaskTestUser(ctx, t, service, "task-api-private-owner")
	peer := createTaskTestUser(ctx, t, service, "task-api-private-peer")
	ownerCtx := userCtx(ctx, owner.ID)
	peerCtx := userCtx(ctx, peer.ID)

	created, err := service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{Task: &apipb.Task{Title: "Secret"}})
	require.NoError(t, err)

	_, err = service.GetTask(peerCtx, &apipb.GetTaskRequest{Name: created.Name})
	require.Equal(t, codes.NotFound, status.Code(err))

	_, err = service.UpdateTask(peerCtx, &apipb.UpdateTaskRequest{
		Task:       &apipb.Task{Name: created.Name, Title: "Hijacked"},
		UpdateMask: taskMask("title"),
	})
	require.Equal(t, codes.NotFound, status.Code(err))

	_, err = service.DeleteTask(peerCtx, &apipb.DeleteTaskRequest{Name: created.Name})
	require.Equal(t, codes.NotFound, status.Code(err))

	peerList, err := service.ListTasks(peerCtx, &apipb.ListTasksRequest{})
	require.NoError(t, err)
	require.Empty(t, peerList.Tasks)

	// An administrator is not a bypass either.
	admin := createTaskTestUser(ctx, t, service, "task-api-private-admin")
	adminRole := store.RoleAdmin
	_, err = service.Store.UpdateUser(ctx, &store.UpdateUser{ID: admin.ID, Role: &adminRole})
	require.NoError(t, err)
	_, err = service.GetTask(userCtx(ctx, admin.ID), &apipb.GetTaskRequest{Name: created.Name})
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestTaskServiceListFiltersAndPagination(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	owner := createTaskTestUser(ctx, t, service, "task-api-list")
	ownerCtx := userCtx(ctx, owner.ID)

	base := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for index := range 5 {
		_, err := service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{Task: &apipb.Task{
			Title:    "Task " + string(rune('A'+index)),
			Status:   apipb.TaskStatus_TASK_STATUS_TODO,
			Priority: apipb.TaskPriority_TASK_PRIORITY_NONE,
			DueTime:  timestamppb.New(base.AddDate(0, 0, index)),
		}})
		require.NoError(t, err)
	}
	_, err := service.CreateTask(ownerCtx, &apipb.CreateTaskRequest{Task: &apipb.Task{
		Title:  "Finished",
		Status: apipb.TaskStatus_TASK_STATUS_DONE,
	}})
	require.NoError(t, err)

	first, err := service.ListTasks(ownerCtx, &apipb.ListTasksRequest{PageSize: 2})
	require.NoError(t, err)
	require.Len(t, first.Tasks, 2)
	require.Equal(t, int32(6), first.TotalSize)
	require.NotEmpty(t, first.NextPageToken)

	seen := map[string]struct{}{}
	token := ""
	for pages := 0; pages < 10; pages++ {
		response, err := service.ListTasks(ownerCtx, &apipb.ListTasksRequest{PageSize: 2, PageToken: token})
		require.NoError(t, err)
		for _, task := range response.Tasks {
			_, duplicate := seen[task.Name]
			require.False(t, duplicate, "page tokens must not repeat a task")
			seen[task.Name] = struct{}{}
		}
		token = response.NextPageToken
		if token == "" {
			break
		}
	}
	require.Len(t, seen, 6)

	done, err := service.ListTasks(ownerCtx, &apipb.ListTasksRequest{Statuses: []apipb.TaskStatus{apipb.TaskStatus_TASK_STATUS_DONE}})
	require.NoError(t, err)
	require.Len(t, done.Tasks, 1)
	require.Equal(t, "Finished", done.Tasks[0].Title)

	query, err := service.ListTasks(ownerCtx, &apipb.ListTasksRequest{Query: "task c"})
	require.NoError(t, err)
	require.Len(t, query.Tasks, 1)

	after := base.AddDate(0, 0, 3)
	dueAfter, err := service.ListTasks(ownerCtx, &apipb.ListTasksRequest{DueAfter: timestamppb.New(after)})
	require.NoError(t, err)
	require.Len(t, dueAfter.Tasks, 2)

	_, err = service.ListTasks(ownerCtx, &apipb.ListTasksRequest{Statuses: []apipb.TaskStatus{apipb.TaskStatus(99)}})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	_, err = service.ListTasks(ownerCtx, &apipb.ListTasksRequest{PageToken: "not-a-token"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
