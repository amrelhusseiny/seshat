package store

import "context"

// CalendarEvent is a personal calendar entry owned by exactly one user.
type CalendarEvent struct {
	ID          int32
	UID         string
	CreatorID   int32
	CreatedTs   int64
	UpdatedTs   int64
	Title       string
	Description string
	Location    string
	StartTs     int64
	EndTs       int64
	AllDay      bool
	Color       string
	Timezone    string
}

// FindCalendarEvent selects calendar events.
type FindCalendarEvent struct {
	ID        *int32
	UID       *string
	UIDList   []string
	CreatorID *int32
	// TimeMin and TimeMax select events that overlap the half-open range
	// [TimeMin, TimeMax): start_ts < TimeMax and end_ts > TimeMin.
	TimeMin *int64
	TimeMax *int64
	// Query matches the title, description, or location, case-insensitively.
	Query  *string
	Limit  *int
	Offset *int
}

// CreateCalendarEvent contains the fields of a new calendar event.
type CreateCalendarEvent struct {
	UID         string
	CreatorID   int32
	CreatedTs   int64
	UpdatedTs   int64
	Title       string
	Description string
	Location    string
	StartTs     int64
	EndTs       int64
	AllDay      bool
	Color       string
	Timezone    string
}

// UpdateCalendarEvent contains the mutable fields of a calendar event.
type UpdateCalendarEvent struct {
	ID          int32
	CreatorID   int32
	UpdatedTs   int64
	Title       *string
	Description *string
	Location    *string
	StartTs     *int64
	EndTs       *int64
	AllDay      *bool
	Color       *string
	Timezone    *string
}

// DeleteCalendarEvent identifies an event to hard-delete. CreatorID guards the
// delete so a stale ID cannot remove another user's event.
type DeleteCalendarEvent struct {
	ID        int32
	CreatorID int32
}

// ListCalendarEvents returns the events matching find, ordered by start time.
func (s *Store) ListCalendarEvents(ctx context.Context, find *FindCalendarEvent) ([]*CalendarEvent, error) {
	return s.driver.ListCalendarEvents(ctx, find)
}

// GetCalendarEvent returns the first matching event, or nil when none matches.
func (s *Store) GetCalendarEvent(ctx context.Context, find *FindCalendarEvent) (*CalendarEvent, error) {
	events, err := s.ListCalendarEvents(ctx, find)
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, nil
	}
	return events[0], nil
}

// CreateCalendarEvent stores a new calendar event.
func (s *Store) CreateCalendarEvent(ctx context.Context, create *CreateCalendarEvent) (*CalendarEvent, error) {
	return s.driver.CreateCalendarEvent(ctx, create)
}

// UpdateCalendarEvent applies the provided fields to one calendar event.
func (s *Store) UpdateCalendarEvent(ctx context.Context, update *UpdateCalendarEvent) (*CalendarEvent, error) {
	return s.driver.UpdateCalendarEvent(ctx, update)
}

// DeleteCalendarEvent hard-deletes one calendar event.
func (s *Store) DeleteCalendarEvent(ctx context.Context, delete *DeleteCalendarEvent) error {
	return s.driver.DeleteCalendarEvent(ctx, delete)
}
