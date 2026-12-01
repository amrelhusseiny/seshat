package api

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lithammer/shortuuid/v4"
	"github.com/pkg/errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/personalrecord"
	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

const (
	maxTaskTitleRunes       = 500
	maxTaskDescriptionRunes = 20_000
	maxTaskTags             = 50
	maxTaskTagRunes         = 64
	maxTaskQueryRunes       = 2_000
)

// requireAuthenticatedUser returns the signed-in caller or an Unauthenticated
// error. Personal resources are never readable by anyone else.
func (s *APIService) requireAuthenticatedUser(ctx context.Context) (*store.User, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get current user: %v", err)
	}
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "user not authenticated")
	}
	return user, nil
}

func convertTaskStatusFromStore(value store.TaskStatus) apipb.TaskStatus {
	switch value {
	case store.TaskStatusTodo:
		return apipb.TaskStatus_TASK_STATUS_TODO
	case store.TaskStatusInProgress:
		return apipb.TaskStatus_TASK_STATUS_IN_PROGRESS
	case store.TaskStatusDone:
		return apipb.TaskStatus_TASK_STATUS_DONE
	case store.TaskStatusCanceled:
		return apipb.TaskStatus_TASK_STATUS_CANCELED
	default:
		return apipb.TaskStatus_TASK_STATUS_UNSPECIFIED
	}
}

func convertTaskStatusToStore(value apipb.TaskStatus) (store.TaskStatus, bool) {
	switch value {
	case apipb.TaskStatus_TASK_STATUS_TODO:
		return store.TaskStatusTodo, true
	case apipb.TaskStatus_TASK_STATUS_IN_PROGRESS:
		return store.TaskStatusInProgress, true
	case apipb.TaskStatus_TASK_STATUS_DONE:
		return store.TaskStatusDone, true
	case apipb.TaskStatus_TASK_STATUS_CANCELED:
		return store.TaskStatusCanceled, true
	default:
		return "", false
	}
}

func convertTaskPriorityFromStore(value store.TaskPriority) apipb.TaskPriority {
	switch value {
	case store.TaskPriorityNone:
		return apipb.TaskPriority_TASK_PRIORITY_NONE
	case store.TaskPriorityLow:
		return apipb.TaskPriority_TASK_PRIORITY_LOW
	case store.TaskPriorityMedium:
		return apipb.TaskPriority_TASK_PRIORITY_MEDIUM
	case store.TaskPriorityHigh:
		return apipb.TaskPriority_TASK_PRIORITY_HIGH
	case store.TaskPriorityUrgent:
		return apipb.TaskPriority_TASK_PRIORITY_URGENT
	default:
		return apipb.TaskPriority_TASK_PRIORITY_UNSPECIFIED
	}
}

func convertTaskPriorityToStore(value apipb.TaskPriority) (store.TaskPriority, bool) {
	switch value {
	case apipb.TaskPriority_TASK_PRIORITY_NONE, apipb.TaskPriority_TASK_PRIORITY_UNSPECIFIED:
		return store.TaskPriorityNone, true
	case apipb.TaskPriority_TASK_PRIORITY_LOW:
		return store.TaskPriorityLow, true
	case apipb.TaskPriority_TASK_PRIORITY_MEDIUM:
		return store.TaskPriorityMedium, true
	case apipb.TaskPriority_TASK_PRIORITY_HIGH:
		return store.TaskPriorityHigh, true
	case apipb.TaskPriority_TASK_PRIORITY_URGENT:
		return store.TaskPriorityUrgent, true
	default:
		return "", false
	}
}

// normalizeTaskTags trims, drops empty, deduplicates, and bounds tags. The
// order the caller wrote is preserved.
func normalizeTaskTags(tags []string) ([]string, error) {
	normalized := make([]string, 0, len(tags))
	seen := map[string]struct{}{}
	for _, tag := range tags {
		trimmed := strings.TrimSpace(tag)
		if trimmed == "" {
			continue
		}
		if utf8.RuneCountInString(trimmed) > maxTaskTagRunes {
			return nil, status.Errorf(codes.InvalidArgument, "tag %q is longer than %d characters", trimmed, maxTaskTagRunes)
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	if len(normalized) > maxTaskTags {
		return nil, status.Errorf(codes.InvalidArgument, "a task may carry at most %d tags", maxTaskTags)
	}
	return normalized, nil
}

func validateTaskTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", status.Error(codes.InvalidArgument, "task title is required")
	}
	if utf8.RuneCountInString(title) > maxTaskTitleRunes {
		return "", status.Errorf(codes.InvalidArgument, "task title must be at most %d characters", maxTaskTitleRunes)
	}
	// A memo writes the title on the Task: line, so it has to stay one line.
	if strings.ContainsAny(title, "\r\n") {
		return "", status.Error(codes.InvalidArgument, "task title must be a single line")
	}
	return title, nil
}

func validateTaskDescription(description string) error {
	if utf8.RuneCountInString(description) > maxTaskDescriptionRunes {
		return status.Errorf(codes.InvalidArgument, "task description must be at most %d characters", maxTaskDescriptionRunes)
	}
	return nil
}

func timestampToUnix(value *timestamppb.Timestamp) *int64 {
	if value == nil {
		return nil
	}
	seconds := value.AsTime().Unix()
	return &seconds
}

func unixToTimestamp(value *int64) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamppb.New(time.Unix(*value, 0).UTC())
}

func convertTaskFromStore(task *store.Task, creatorUsername string) *apipb.Task {
	if task == nil {
		return nil
	}
	return &apipb.Task{
		Name:          TaskNamePrefix + task.UID,
		Creator:       UserNamePrefix + creatorUsername,
		Title:         task.Title,
		Description:   task.Description,
		Status:        convertTaskStatusFromStore(task.Status),
		Priority:      convertTaskPriorityFromStore(task.Priority),
		DueTime:       unixToTimestamp(task.DueTs),
		CompletedTime: unixToTimestamp(task.CompletedTs),
		Tags:          task.Tags,
		CreateTime:    timestamppb.New(time.Unix(task.CreatedTs, 0).UTC()),
		UpdateTime:    timestamppb.New(time.Unix(task.UpdatedTs, 0).UTC()),
	}
}

func mapPersonalResourceError(err error, notFoundMessage string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return status.Error(codes.NotFound, notFoundMessage)
	case status.Code(err) != codes.Unknown:
		return err
	default:
		return status.Errorf(codes.Internal, "failed to access %s: %v", notFoundMessage, err)
	}
}

// ListTasks lists the caller's tasks.
func (s *APIService) ListTasks(ctx context.Context, req *apipb.ListTasksRequest) (*apipb.ListTasksResponse, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	limit := normalizePageSize(req.PageSize)
	if limit <= 0 {
		limit = 50
	}
	pageToken := &apipb.PageToken{}
	if req.PageToken != "" {
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
		if pageToken.Limit != 0 {
			limit = int(pageToken.Limit)
		}
	}
	offset := int(pageToken.Offset)
	statusList := make([]store.TaskStatus, 0, len(req.Statuses))
	for _, value := range req.Statuses {
		converted, ok := convertTaskStatusToStore(value)
		if !ok {
			return nil, status.Errorf(codes.InvalidArgument, "invalid task status %v", value)
		}
		if !slices.Contains(statusList, converted) {
			statusList = append(statusList, converted)
		}
	}
	query := strings.TrimSpace(req.Query)
	if utf8.RuneCountInString(query) > maxTaskQueryRunes {
		return nil, status.Errorf(codes.InvalidArgument, "query must be at most %d characters", maxTaskQueryRunes)
	}
	find := &store.FindTask{
		CreatorID:  &user.ID,
		StatusList: statusList,
		Limit:      &limit,
		Offset:     &offset,
	}
	if req.DueAfter != nil {
		find.DueAfter = timestampToUnix(req.DueAfter)
	}
	if req.DueBefore != nil {
		find.DueBefore = timestampToUnix(req.DueBefore)
	}
	if query != "" {
		find.Query = &query
	}
	tasks, err := s.Store.ListTasks(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list tasks: %v", err)
	}
	countFind := *find
	countFind.Limit = nil
	countFind.Offset = nil
	total, err := s.Store.CountTasks(ctx, &countFind)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to count tasks: %v", err)
	}
	response := &apipb.ListTasksResponse{
		Tasks:     make([]*apipb.Task, 0, len(tasks)),
		TotalSize: total,
	}
	for _, task := range tasks {
		response.Tasks = append(response.Tasks, convertTaskFromStore(task, user.Username))
	}
	if offset+len(tasks) < int(total) {
		next, err := getPageToken(limit, offset+len(tasks))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = next
	}
	return response, nil
}

// GetTask returns one of the caller's tasks.
func (s *APIService) GetTask(ctx context.Context, req *apipb.GetTaskRequest) (*apipb.Task, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	uid, err := ExtractTaskUIDFromName(req.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid task name: %v", err)
	}
	task, err := s.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &user.ID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get task: %v", err)
	}
	if task == nil {
		return nil, status.Error(codes.NotFound, "task not found")
	}
	return convertTaskFromStore(task, user.Username), nil
}

// CreateTask creates a task for the caller.
func (s *APIService) CreateTask(ctx context.Context, req *apipb.CreateTaskRequest) (*apipb.Task, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.Task == nil {
		return nil, status.Error(codes.InvalidArgument, "task is required")
	}
	title, err := validateTaskTitle(req.Task.Title)
	if err != nil {
		return nil, err
	}
	if err := validateTaskDescription(req.Task.Description); err != nil {
		return nil, err
	}
	tags, err := normalizeTaskTags(req.Task.Tags)
	if err != nil {
		return nil, err
	}
	taskStatus := store.TaskStatusTodo
	if req.Task.Status != apipb.TaskStatus_TASK_STATUS_UNSPECIFIED {
		converted, ok := convertTaskStatusToStore(req.Task.Status)
		if !ok {
			return nil, status.Errorf(codes.InvalidArgument, "invalid task status %v", req.Task.Status)
		}
		taskStatus = converted
	}
	priority := store.TaskPriorityNone
	if req.Task.Priority != apipb.TaskPriority_TASK_PRIORITY_UNSPECIFIED {
		converted, ok := convertTaskPriorityToStore(req.Task.Priority)
		if !ok {
			return nil, status.Errorf(codes.InvalidArgument, "invalid task priority %v", req.Task.Priority)
		}
		priority = converted
	}
	now := time.Now().Unix()
	var completed time.Time
	if taskStatus == store.TaskStatusDone {
		completed = time.Unix(now, 0)
	}
	uid := shortuuid.New()
	if err := s.checkMemoQuota(ctx, user.ID); err != nil {
		return nil, err
	}
	content := personalrecord.RenderTask(&personalrecord.Task{
		Title:       title,
		Description: req.Task.Description,
		Status:      string(taskStatus),
		Priority:    string(priority),
		Due:         unixTime(timestampToUnix(req.Task.DueTime)),
		Completed:   completed,
		Tags:        tags,
	})
	if err := s.writePersonalRecordMemo(ctx, user, uid, content, now, now); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to create task: %v", err)
	}
	created, err := s.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &user.ID})
	if err != nil || created == nil {
		return nil, status.Errorf(codes.Internal, "failed to create task")
	}
	s.projectMemoryBestEffort(memory.SourceKindMemo, uid)
	s.projectMemoryBestEffort(memory.SourceKindTask, uid)
	return convertTaskFromStore(created, user.Username), nil
}

// UpdateTask updates one of the caller's tasks.
func (s *APIService) UpdateTask(ctx context.Context, req *apipb.UpdateTaskRequest) (*apipb.Task, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.Task == nil {
		return nil, status.Error(codes.InvalidArgument, "task is required")
	}
	uid, err := ExtractTaskUIDFromName(req.Task.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid task name: %v", err)
	}
	existing, err := s.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &user.ID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get task: %v", err)
	}
	if existing == nil {
		return nil, status.Error(codes.NotFound, "task not found")
	}

	paths := []string{}
	if req.UpdateMask == nil || len(req.UpdateMask.Paths) == 0 {
		return nil, status.Error(codes.InvalidArgument, "update mask is required")
	}
	for _, path := range req.UpdateMask.Paths {
		if path == "" {
			continue
		}
		switch path {
		case "title", "description", "status", "priority", "due_time", "tags":
			paths = append(paths, path)
		default:
			return nil, status.Errorf(codes.InvalidArgument, "unsupported update mask path: %s", path)
		}
	}
	if len(paths) == 0 {
		return nil, status.Error(codes.InvalidArgument, "update mask is required")
	}
	has := func(path string) bool { return slices.Contains(paths, path) }

	now := time.Now().Unix()
	record := &personalrecord.Task{
		Title:       existing.Title,
		Description: existing.Description,
		Status:      string(existing.Status),
		Priority:    string(existing.Priority),
		Due:         unixTime(existing.DueTs),
		Completed:   unixTime(existing.CompletedTs),
		Tags:        existing.Tags,
	}
	if has("title") {
		title, err := validateTaskTitle(req.Task.Title)
		if err != nil {
			return nil, err
		}
		record.Title = title
	}
	if has("description") {
		if err := validateTaskDescription(req.Task.Description); err != nil {
			return nil, err
		}
		record.Description = req.Task.Description
	}
	if has("priority") {
		priority := existing.Priority
		if req.Task.Priority != apipb.TaskPriority_TASK_PRIORITY_UNSPECIFIED {
			converted, ok := convertTaskPriorityToStore(req.Task.Priority)
			if !ok {
				return nil, status.Errorf(codes.InvalidArgument, "invalid task priority %v", req.Task.Priority)
			}
			priority = converted
		}
		record.Priority = string(priority)
	}
	if has("due_time") {
		record.Due = unixTime(timestampToUnix(req.Task.DueTime))
	}
	if has("tags") {
		tags, err := normalizeTaskTags(req.Task.Tags)
		if err != nil {
			return nil, err
		}
		record.Tags = tags
	}
	if has("status") {
		next := existing.Status
		if req.Task.Status != apipb.TaskStatus_TASK_STATUS_UNSPECIFIED {
			converted, ok := convertTaskStatusToStore(req.Task.Status)
			if !ok {
				return nil, status.Errorf(codes.InvalidArgument, "invalid task status %v", req.Task.Status)
			}
			next = converted
		}
		record.Status = string(next)
		if next != existing.Status {
			if next == store.TaskStatusDone {
				record.Completed = time.Unix(now, 0)
			} else if existing.Status == store.TaskStatusDone {
				record.Completed = time.Time{}
			}
		}
	}

	if err := s.writePersonalRecordMemo(ctx, user, uid, personalrecord.RenderTask(record), existing.CreatedTs, now); err != nil {
		return nil, mapPersonalResourceError(err, "task not found")
	}
	updated, err := s.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &user.ID})
	if err != nil || updated == nil {
		return nil, status.Errorf(codes.Internal, "failed to update task")
	}
	s.projectMemoryBestEffort(memory.SourceKindMemo, uid)
	s.projectMemoryBestEffort(memory.SourceKindTask, uid)
	return convertTaskFromStore(updated, user.Username), nil
}

// DeleteTask deletes one of the caller's tasks.
func (s *APIService) DeleteTask(ctx context.Context, req *apipb.DeleteTaskRequest) (*emptypb.Empty, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	uid, err := ExtractTaskUIDFromName(req.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid task name: %v", err)
	}
	task, err := s.Store.GetTask(ctx, &store.FindTask{UID: &uid, CreatorID: &user.ID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get task: %v", err)
	}
	if task == nil {
		return nil, status.Error(codes.NotFound, "task not found")
	}
	// The memo is the record. Deleting it also removes the index row; a task
	// written before memos backed tasks has no memo to delete.
	hadMemo, err := s.deletePersonalRecordMemo(ctx, uid, user.ID)
	if err != nil {
		return nil, err
	}
	if !hadMemo {
		if err := s.Store.DeleteTask(ctx, &store.DeleteTask{ID: task.ID, CreatorID: user.ID}); err != nil {
			return nil, status.Errorf(codes.Internal, "failed to delete task: %v", err)
		}
	}
	s.projectMemoryBestEffort(memory.SourceKindMemo, uid)
	s.projectMemoryBestEffort(memory.SourceKindTask, uid)
	return &emptypb.Empty{}, nil
}
