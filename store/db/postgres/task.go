package postgres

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
	var id int32
	if err := d.db.QueryRowContext(ctx, `
		INSERT INTO task (uid, creator_id, created_ts, updated_ts, title, description, status, priority, due_ts, completed_ts, tags)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id
	`, create.UID, create.CreatorID, create.CreatedTs, create.UpdatedTs, create.Title, create.Description, create.Status, create.Priority, create.DueTs, create.CompletedTs, tags).Scan(&id); err != nil {
		return nil, errors.Wrap(err, "failed to create task")
	}
	return d.getPostgresTask(ctx, id, create.CreatorID)
}

func (d *DB) taskQuery(find *store.FindTask) (string, []any) {
	where, args := []string{"1 = 1"}, []any{}
	if find.ID != nil {
		where, args = append(where, "id = "+placeholder(len(args)+1)), append(args, *find.ID)
	}
	if find.UID != nil {
		where, args = append(where, "uid = "+placeholder(len(args)+1)), append(args, *find.UID)
	}
	if len(find.UIDList) > 0 {
		placeholders := make([]string, 0, len(find.UIDList))
		for _, uid := range find.UIDList {
			placeholders = append(placeholders, placeholder(len(args)+1))
			args = append(args, uid)
		}
		where = append(where, "uid IN ("+strings.Join(placeholders, ", ")+")")
	}
	if find.CreatorID != nil {
		where, args = append(where, "creator_id = "+placeholder(len(args)+1)), append(args, *find.CreatorID)
	}
	if len(find.StatusList) > 0 {
		placeholders := make([]string, 0, len(find.StatusList))
		for _, status := range find.StatusList {
			placeholders = append(placeholders, placeholder(len(args)+1))
			args = append(args, status)
		}
		where = append(where, "status IN ("+strings.Join(placeholders, ", ")+")")
	}
	if find.DueAfter != nil {
		where, args = append(where, "due_ts IS NOT NULL AND due_ts >= "+placeholder(len(args)+1)), append(args, *find.DueAfter)
	}
	if find.DueBefore != nil {
		where, args = append(where, "due_ts IS NOT NULL AND due_ts < "+placeholder(len(args)+1)), append(args, *find.DueBefore)
	}
	if find.Query != nil && strings.TrimSpace(*find.Query) != "" {
		pattern := "%" + strings.ToLower(strings.TrimSpace(*find.Query)) + "%"
		where, args = append(where, "(LOWER(title) LIKE "+placeholder(len(args)+1)+" OR LOWER(description) LIKE "+placeholder(len(args)+2)+")"), append(args, pattern, pattern)
	}
	return " FROM task WHERE " + strings.Join(where, " AND "), args
}

func (d *DB) ListTasks(ctx context.Context, find *store.FindTask) ([]*store.Task, error) {
	query, args := d.taskQuery(find)
	query = "SELECT id, uid, creator_id, created_ts, updated_ts, title, description, status, priority, due_ts, completed_ts, tags" + query +
		" ORDER BY CASE WHEN status IN ('DONE', 'CANCELED') THEN 1 ELSE 0 END, CASE WHEN due_ts IS NULL THEN 1 ELSE 0 END, due_ts ASC, created_ts DESC, id DESC"
	query = appendPostgresLimit(query, find.Limit, find.Offset)
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := []*store.Task{}
	for rows.Next() {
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
		set, args = append(set, "title = "+placeholder(len(args)+1)), append(args, *update.Title)
	}
	if update.Description != nil {
		set, args = append(set, "description = "+placeholder(len(args)+1)), append(args, *update.Description)
	}
	if update.Status != nil {
		set, args = append(set, "status = "+placeholder(len(args)+1)), append(args, *update.Status)
	}
	if update.Priority != nil {
		set, args = append(set, "priority = "+placeholder(len(args)+1)), append(args, *update.Priority)
	}
	if update.DueTs.Set {
		set, args = append(set, "due_ts = "+placeholder(len(args)+1)), append(args, update.DueTs.Value)
	}
	if update.CompletedTs.Set {
		set, args = append(set, "completed_ts = "+placeholder(len(args)+1)), append(args, update.CompletedTs.Value)
	}
	if update.Tags != nil {
		tags, err := store.EncodeTaskTags(*update.Tags)
		if err != nil {
			return nil, errors.Wrap(err, "failed to encode task tags")
		}
		set, args = append(set, "tags = "+placeholder(len(args)+1)), append(args, tags)
	}
	if len(set) == 0 {
		return d.getPostgresTask(ctx, update.ID, update.CreatorID)
	}
	set = append(set, "updated_ts = "+placeholder(len(args)+1))
	args = append(args, update.UpdatedTs)
	idPlaceholder := placeholder(len(args) + 1)
	args = append(args, update.ID)
	creatorPlaceholder := placeholder(len(args) + 1)
	args = append(args, update.CreatorID)
	if _, err := d.db.ExecContext(ctx, "UPDATE task SET "+strings.Join(set, ", ")+" WHERE id = "+idPlaceholder+" AND creator_id = "+creatorPlaceholder, args...); err != nil {
		return nil, errors.Wrap(err, "failed to update task")
	}
	return d.getPostgresTask(ctx, update.ID, update.CreatorID)
}

func (d *DB) getPostgresTask(ctx context.Context, id, creatorID int32) (*store.Task, error) {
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
	_, err := d.db.ExecContext(ctx, "DELETE FROM task WHERE id = $1 AND creator_id = $2", delete.ID, delete.CreatorID)
	return err
}
