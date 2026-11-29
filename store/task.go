package store

import (
	"context"
	"encoding/json"
	"slices"
)

// TaskStatus is the workflow state of a task.
type TaskStatus string

const (
	// TaskStatusTodo marks a task that has not been started.
	TaskStatusTodo TaskStatus = "TODO"
	// TaskStatusInProgress marks a task that is being worked on.
	TaskStatusInProgress TaskStatus = "IN_PROGRESS"
	// TaskStatusDone marks a finished task.
	TaskStatusDone TaskStatus = "DONE"
	// TaskStatusCanceled marks an abandoned task.
	TaskStatusCanceled TaskStatus = "CANCELED"
)

// IsValid reports whether the status is recognized.
func (s TaskStatus) IsValid() bool {
	return s == TaskStatusTodo || s == TaskStatusInProgress || s == TaskStatusDone || s == TaskStatusCanceled
}

// TaskPriority is the urgency of a task.
type TaskPriority string

const (
	// TaskPriorityNone is the default priority.
	TaskPriorityNone TaskPriority = "NONE"
	// TaskPriorityLow is a low-priority task.
	TaskPriorityLow TaskPriority = "LOW"
	// TaskPriorityMedium is a medium-priority task.
	TaskPriorityMedium TaskPriority = "MEDIUM"
	// TaskPriorityHigh is a high-priority task.
	TaskPriorityHigh TaskPriority = "HIGH"
	// TaskPriorityUrgent is the most urgent priority.
	TaskPriorityUrgent TaskPriority = "URGENT"
)

// IsValid reports whether the priority is recognized.
func (p TaskPriority) IsValid() bool {
	return slices.Contains([]TaskPriority{TaskPriorityNone, TaskPriorityLow, TaskPriorityMedium, TaskPriorityHigh, TaskPriorityUrgent}, p)
}

// Task is a personal to-do item owned by exactly one user.
type Task struct {
	ID          int32
	UID         string
	CreatorID   int32
	CreatedTs   int64
	UpdatedTs   int64
	Title       string
	Description string
	Status      TaskStatus
	Priority    TaskPriority
	DueTs       *int64
	CompletedTs *int64
	Tags        []string
}

// FindTask selects tasks.
type FindTask struct {
	ID         *int32
	UID        *string
	UIDList    []string
	CreatorID  *int32
	StatusList []TaskStatus
	// DueAfter includes tasks due at or after the instant; tasks without a due
	// time never match.
	DueAfter *int64
	// DueBefore includes tasks due strictly before the instant; tasks without a
	// due time never match.
	DueBefore *int64
	// Query matches the title or description, case-insensitively.
	Query  *string
	Limit  *int
	Offset *int
}

// CreateTask contains the fields of a new task.
type CreateTask struct {
	UID         string
	CreatorID   int32
	CreatedTs   int64
	UpdatedTs   int64
	Title       string
	Description string
	Status      TaskStatus
	Priority    TaskPriority
	DueTs       *int64
	CompletedTs *int64
	Tags        []string
}

// OptionalInt64 is a nullable timestamp update: nil leaves the field alone,
// Set with a nil Value clears it, and Set with a Value writes it.
type OptionalInt64 struct {
	Value *int64
	Set   bool
}

// UpdateTask contains the mutable fields of a task.
type UpdateTask struct {
	ID          int32
	CreatorID   int32
	UpdatedTs   int64
	Title       *string
	Description *string
	Status      *TaskStatus
	Priority    *TaskPriority
	DueTs       OptionalInt64
	CompletedTs OptionalInt64
	Tags        *[]string
}

// DeleteTask identifies a task to hard-delete. CreatorID guards the delete so
// a stale ID cannot remove another user's task.
type DeleteTask struct {
	ID        int32
	CreatorID int32
}

// ListTasks returns the tasks matching find.
func (s *Store) ListTasks(ctx context.Context, find *FindTask) ([]*Task, error) {
	return s.driver.ListTasks(ctx, find)
}

// CountTasks returns the number of tasks matching find, ignoring pagination.
func (s *Store) CountTasks(ctx context.Context, find *FindTask) (int32, error) {
	return s.driver.CountTasks(ctx, find)
}

// GetTask returns the first matching task, or nil when none matches.
func (s *Store) GetTask(ctx context.Context, find *FindTask) (*Task, error) {
	tasks, err := s.ListTasks(ctx, find)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, nil
	}
	return tasks[0], nil
}

// CreateTask stores a new task.
func (s *Store) CreateTask(ctx context.Context, create *CreateTask) (*Task, error) {
	return s.driver.CreateTask(ctx, create)
}

// UpdateTask applies the provided fields to one task.
func (s *Store) UpdateTask(ctx context.Context, update *UpdateTask) (*Task, error) {
	return s.driver.UpdateTask(ctx, update)
}

// DeleteTask hard-deletes one task.
func (s *Store) DeleteTask(ctx context.Context, delete *DeleteTask) error {
	return s.driver.DeleteTask(ctx, delete)
}

// EncodeTaskTags serializes tags for storage.
func EncodeTaskTags(tags []string) (string, error) {
	if tags == nil {
		tags = []string{}
	}
	data, err := json.Marshal(tags)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// DecodeTaskTags parses stored tags, tolerating a malformed value by treating
// it as empty rather than failing the whole read.
func DecodeTaskTags(data string) []string {
	tags := []string{}
	if data == "" {
		return tags
	}
	if err := json.Unmarshal([]byte(data), &tags); err != nil {
		return []string{}
	}
	if tags == nil {
		return []string{}
	}
	return tags
}
