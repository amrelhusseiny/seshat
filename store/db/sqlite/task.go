package sqlite

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

func (d *DB) CreateTask(ctx context.Context, create *store.CreateTask) (*store.Task, error) {
	tags, err := store.EncodeTaskTags(create.Tags)
	if err != nil {
		return nil, errors.Wrap(err, "failed to encode task tags")
	}
	task := &store.Task{
		UID:         create.UID,
		CreatorID:   create.CreatorID,
		CreatedTs:   create.CreatedTs,
		UpdatedTs:   create.UpdatedTs,
		Title:       create.Title,
		Description: create.Description,
		Status:      create.Status,
		Priority:    create.Priority,
		DueTs:       create.DueTs,
		CompletedTs: create.CompletedTs,
	}
	if err := d.db.QueryRowContext(ctx, `
		INSERT INTO task (uid, creator_id, created_ts, updated_ts, title, description, status, priority, due_ts, completed_ts, tags)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id
	`, create.UID, create.CreatorID, create.CreatedTs, create.UpdatedTs, create.Title, create.Description, create.Status, create.Priority, create.DueTs, create.CompletedTs, tags).Scan(&task.ID); err != nil {
		if isSQLiteUniqueViolation(err) {
			return nil, errors.Wrap(err, "task uid already exists")
		}
		return nil, errors.Wrap(err, "failed to create task")
	}
	task.Tags = store.DecodeTaskTags(tags)
	return task, nil
}

func (d *DB) taskQuery(find *store.FindTask) (string, []any) {
	where, args := []string{"1 = 1"}, []any{}
	if find.ID != nil {
		where, args = append(where, "id = ?"), append(args, *find.ID)
	}
	if find.UID != nil {
		where, args = append(where, "uid = ?"), append(args, *find.UID)
	}
	if len(find.UIDList) > 0 {
		placeholders := make([]string, 0, len(find.UIDList))
		for _, uid := range find.UIDList {
			placeholders = append(placeholders, "?")
			args = append(args, uid)
		}
		where = append(where, "uid IN ("+strings.Join(placeholders, ", ")+")")
	}
	if find.CreatorID != nil {
		where, args = append(where, "creator_id = ?"), append(args, *find.CreatorID)
	}
	if len(find.StatusList) > 0 {
		placeholders := make([]string, 0, len(find.StatusList))
		for _, status := range find.StatusList {
			placeholders = append(placeholders, "?")
			args = append(args, status)
		}
		where = append(where, "status IN ("+strings.Join(placeholders, ", ")+")")
	}
	if find.DueAfter != nil {
		where, args = append(where, "due_ts IS NOT NULL AND due_ts >= ?"), append(args, *find.DueAfter)
	}
	if find.DueBefore != nil {
		where, args = append(where, "due_ts IS NOT NULL AND due_ts < ?"), append(args, *find.DueBefore)
	}
	if find.Query != nil && strings.TrimSpace(*find.Query) != "" {
		pattern := "%" + strings.ToLower(strings.TrimSpace(*find.Query)) + "%"
		where, args = append(where, "(LOWER(title) LIKE ? OR LOWER(description) LIKE ?)"), append(args, pattern, pattern)
	}
	return " FROM task WHERE " + strings.Join(where, " AND "), args
}

func (d *DB) ListTasks(ctx context.Context, find *store.FindTask) ([]*store.Task, error) {
	query, args := d.taskQuery(find)
	query = "SELECT id, uid, creator_id, created_ts, updated_ts, title, description, status, priority, due_ts, completed_ts, tags" + query +
		" ORDER BY CASE WHEN status IN ('DONE', 'CANCELED') THEN 1 ELSE 0 END, CASE WHEN due_ts IS NULL THEN 1 ELSE 0 END, due_ts ASC, created_ts DESC, id DESC"
	query = appendSQLiteLimit(query, find.Limit, find.Offset)
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []*store.Task{}
	for rows.Next() {
		task, err := scanSQLiteTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (d *DB) CountTasks(ctx context.Context, find *store.FindTask) (int32, error) {
	query, args := d.taskQuery(find)
	var count int32
	if err := d.db.QueryRowContext(ctx, "SELECT COUNT(*)"+query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (d *DB) UpdateTask(ctx context.Context, update *store.UpdateTask) (*store.Task, error) {
	set, args := []string{}, []any{}
	if update.Title != nil {
		set, args = append(set, "title = ?"), append(args, *update.Title)
	}
	if update.Description != nil {
		set, args = append(set, "description = ?"), append(args, *update.Description)
	}
	if update.Status != nil {
		set, args = append(set, "status = ?"), append(args, *update.Status)
	}
	if update.Priority != nil {
		set, args = append(set, "priority = ?"), append(args, *update.Priority)
	}
	if update.DueTs.Set {
		set, args = append(set, "due_ts = ?"), append(args, update.DueTs.Value)
	}
	if update.CompletedTs.Set {
		set, args = append(set, "completed_ts = ?"), append(args, update.CompletedTs.Value)
	}
	if update.Tags != nil {
		tags, err := store.EncodeTaskTags(*update.Tags)
		if err != nil {
			return nil, errors.Wrap(err, "failed to encode task tags")
		}
		set, args = append(set, "tags = ?"), append(args, tags)
	}
	if len(set) == 0 {
		return d.getSQLiteTask(ctx, update.ID, update.CreatorID)
	}
	set = append(set, "updated_ts = ?")
	args = append(args, update.UpdatedTs, update.ID, update.CreatorID)
	if _, err := d.db.ExecContext(ctx, "UPDATE task SET "+strings.Join(set, ", ")+" WHERE id = ? AND creator_id = ?", args...); err != nil {
		return nil, errors.Wrap(err, "failed to update task")
	}
	return d.getSQLiteTask(ctx, update.ID, update.CreatorID)
}

func (d *DB) getSQLiteTask(ctx context.Context, id, creatorID int32) (*store.Task, error) {
	tasks, err := d.ListTasks(ctx, &store.FindTask{ID: &id, CreatorID: &creatorID})
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, sql.ErrNoRows
	}
	return tasks[0], nil
}

func (d *DB) DeleteTask(ctx context.Context, delete *store.DeleteTask) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM task WHERE id = ? AND creator_id = ?", delete.ID, delete.CreatorID)
	return err
}

func scanSQLiteTask(rows *sql.Rows) (*store.Task, error) {
	task := &store.Task{}
	var tags string
	var dueTs, completedTs sql.NullInt64
	if err := rows.Scan(&task.ID, &task.UID, &task.CreatorID, &task.CreatedTs, &task.UpdatedTs, &task.Title, &task.Description, &task.Status, &task.Priority, &dueTs, &completedTs, &tags); err != nil {
		return nil, err
	}
	if dueTs.Valid {
		task.DueTs = &dueTs.Int64
	}
	if completedTs.Valid {
		task.CompletedTs = &completedTs.Int64
	}
	task.Tags = store.DecodeTaskTags(tags)
	return task, nil
}
