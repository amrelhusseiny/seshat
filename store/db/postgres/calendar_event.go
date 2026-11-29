package postgres

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

func (d *DB) CreateCalendarEvent(ctx context.Context, create *store.CreateCalendarEvent) (*store.CalendarEvent, error) {
	var id int32
	if err := d.db.QueryRowContext(ctx, `
		INSERT INTO calendar_event (uid, creator_id, created_ts, updated_ts, title, description, location, start_ts, end_ts, all_day, color, timezone)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		RETURNING id
	`, create.UID, create.CreatorID, create.CreatedTs, create.UpdatedTs, create.Title, create.Description, create.Location, create.StartTs, create.EndTs, create.AllDay, create.Color, create.Timezone).Scan(&id); err != nil {
		return nil, errors.Wrap(err, "failed to create calendar event")
	}
	return d.getPostgresCalendarEvent(ctx, id, create.CreatorID)
}

func (d *DB) calendarEventQuery(find *store.FindCalendarEvent) (string, []any) {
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
	if find.TimeMin != nil {
		where, args = append(where, "end_ts > "+placeholder(len(args)+1)), append(args, *find.TimeMin)
	}
	if find.TimeMax != nil {
		where, args = append(where, "start_ts < "+placeholder(len(args)+1)), append(args, *find.TimeMax)
	}
	if find.Query != nil && strings.TrimSpace(*find.Query) != "" {
		pattern := "%" + strings.ToLower(strings.TrimSpace(*find.Query)) + "%"
		where, args = append(where, "(LOWER(title) LIKE "+placeholder(len(args)+1)+" OR LOWER(description) LIKE "+placeholder(len(args)+2)+" OR LOWER(location) LIKE "+placeholder(len(args)+3)+")"), append(args, pattern, pattern, pattern)
	}
	return " FROM calendar_event WHERE " + strings.Join(where, " AND "), args
}

func (d *DB) ListCalendarEvents(ctx context.Context, find *store.FindCalendarEvent) ([]*store.CalendarEvent, error) {
	query, args := d.calendarEventQuery(find)
	query = "SELECT id, uid, creator_id, created_ts, updated_ts, title, description, location, start_ts, end_ts, all_day, color, timezone" + query +
		" ORDER BY start_ts ASC, end_ts ASC, id ASC"
	query = appendPostgresLimit(query, find.Limit, find.Offset)
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []*store.CalendarEvent{}
	for rows.Next() {
		event := &store.CalendarEvent{}
		if err := rows.Scan(&event.ID, &event.UID, &event.CreatorID, &event.CreatedTs, &event.UpdatedTs, &event.Title, &event.Description, &event.Location, &event.StartTs, &event.EndTs, &event.AllDay, &event.Color, &event.Timezone); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (d *DB) UpdateCalendarEvent(ctx context.Context, update *store.UpdateCalendarEvent) (*store.CalendarEvent, error) {
	set, args := []string{}, []any{}
	if update.Title != nil {
		set, args = append(set, "title = "+placeholder(len(args)+1)), append(args, *update.Title)
	}
	if update.Description != nil {
		set, args = append(set, "description = "+placeholder(len(args)+1)), append(args, *update.Description)
	}
	if update.Location != nil {
		set, args = append(set, "location = "+placeholder(len(args)+1)), append(args, *update.Location)
	}
	if update.StartTs != nil {
		set, args = append(set, "start_ts = "+placeholder(len(args)+1)), append(args, *update.StartTs)
	}
	if update.EndTs != nil {
		set, args = append(set, "end_ts = "+placeholder(len(args)+1)), append(args, *update.EndTs)
	}
	if update.AllDay != nil {
		set, args = append(set, "all_day = "+placeholder(len(args)+1)), append(args, *update.AllDay)
	}
	if update.Color != nil {
		set, args = append(set, "color = "+placeholder(len(args)+1)), append(args, *update.Color)
	}
	if update.Timezone != nil {
		set, args = append(set, "timezone = "+placeholder(len(args)+1)), append(args, *update.Timezone)
	}
	if len(set) == 0 {
		return d.getPostgresCalendarEvent(ctx, update.ID, update.CreatorID)
	}
	set = append(set, "updated_ts = "+placeholder(len(args)+1))
	args = append(args, update.UpdatedTs)
	idPlaceholder := placeholder(len(args) + 1)
	args = append(args, update.ID)
	creatorPlaceholder := placeholder(len(args) + 1)
	args = append(args, update.CreatorID)
	if _, err := d.db.ExecContext(ctx, "UPDATE calendar_event SET "+strings.Join(set, ", ")+" WHERE id = "+idPlaceholder+" AND creator_id = "+creatorPlaceholder, args...); err != nil {
		return nil, errors.Wrap(err, "failed to update calendar event")
	}
	return d.getPostgresCalendarEvent(ctx, update.ID, update.CreatorID)
}

func (d *DB) getPostgresCalendarEvent(ctx context.Context, id, creatorID int32) (*store.CalendarEvent, error) {
	events, err := d.ListCalendarEvents(ctx, &store.FindCalendarEvent{ID: &id, CreatorID: &creatorID})
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, sql.ErrNoRows
	}
	return events[0], nil
}

func (d *DB) DeleteCalendarEvent(ctx context.Context, delete *store.DeleteCalendarEvent) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM calendar_event WHERE id = $1 AND creator_id = $2", delete.ID, delete.CreatorID)
	return err
}
