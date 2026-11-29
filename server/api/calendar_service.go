package api

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lithammer/shortuuid/v4"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	apipb "github.com/usememos/memos/proto/gen/api"
	"github.com/usememos/memos/store"
)

const (
	maxCalendarEventTitleRunes       = 500
	maxCalendarEventDescriptionRunes = 20_000
	maxCalendarEventLocationRunes    = 500
	maxCalendarEventTimezoneRunes    = 64
	maxCalendarQueryRunes            = 2_000
)

var calendarEventColorPattern = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

func validateCalendarEventTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", status.Error(codes.InvalidArgument, "event title is required")
	}
	if utf8.RuneCountInString(title) > maxCalendarEventTitleRunes {
		return "", status.Errorf(codes.InvalidArgument, "event title must be at most %d characters", maxCalendarEventTitleRunes)
	}
	return title, nil
}

func validateCalendarEventDescription(description string) error {
	if utf8.RuneCountInString(description) > maxCalendarEventDescriptionRunes {
		return status.Errorf(codes.InvalidArgument, "event description must be at most %d characters", maxCalendarEventDescriptionRunes)
	}
	return nil
}

func validateCalendarEventLocation(location string) error {
	if utf8.RuneCountInString(location) > maxCalendarEventLocationRunes {
		return status.Errorf(codes.InvalidArgument, "event location must be at most %d characters", maxCalendarEventLocationRunes)
	}
	return nil
}

func normalizeCalendarEventColor(color string) (string, error) {
	color = strings.TrimSpace(color)
	if color == "" {
		return "", nil
	}
	if !calendarEventColorPattern.MatchString(color) {
		return "", status.Error(codes.InvalidArgument, "event color must be #RGB or #RRGGBB")
	}
	return color, nil
}

func validateCalendarEventTimezone(timezone string) error {
	if timezone == "" {
		return nil
	}
	if utf8.RuneCountInString(timezone) > maxCalendarEventTimezoneRunes {
		return status.Errorf(codes.InvalidArgument, "time zone must be at most %d characters", maxCalendarEventTimezoneRunes)
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return status.Errorf(codes.InvalidArgument, "unknown time zone %q", timezone)
	}
	return nil
}

func validateCalendarEventTimes(start, end int64) error {
	if end < start {
		return status.Error(codes.InvalidArgument, "event end time must not be before its start time")
	}
	return nil
}

func convertCalendarEventFromStore(event *store.CalendarEvent, creatorUsername string) *apipb.CalendarEvent {
	if event == nil {
		return nil
	}
	return &apipb.CalendarEvent{
		Name:        CalendarEventNamePrefix + event.UID,
		Creator:     UserNamePrefix + creatorUsername,
		Title:       event.Title,
		Description: event.Description,
		Location:    event.Location,
		StartTime:   timestamppb.New(time.Unix(event.StartTs, 0).UTC()),
		EndTime:     timestamppb.New(time.Unix(event.EndTs, 0).UTC()),
		AllDay:      event.AllDay,
		Color:       event.Color,
		Timezone:    event.Timezone,
		CreateTime:  timestamppb.New(time.Unix(event.CreatedTs, 0).UTC()),
		UpdateTime:  timestamppb.New(time.Unix(event.UpdatedTs, 0).UTC()),
	}
}

// ListCalendarEvents lists the caller's events overlapping a time range.
func (s *APIService) ListCalendarEvents(ctx context.Context, req *apipb.ListCalendarEventsRequest) (*apipb.ListCalendarEventsResponse, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.TimeMin == nil || req.TimeMax == nil {
		return nil, status.Error(codes.InvalidArgument, "time_min and time_max are required")
	}
	timeMin := req.TimeMin.AsTime().Unix()
	timeMax := req.TimeMax.AsTime().Unix()
	if timeMax < timeMin {
		return nil, status.Error(codes.InvalidArgument, "time_max must not be before time_min")
	}
	limit := int(req.PageSize)
	if limit <= 0 {
		limit = 100
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}
	pageToken := &apipb.PageToken{}
	if req.PageToken != "" {
		if err := unmarshalPageToken(req.PageToken, pageToken); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid page token: %v", err)
		}
	}
	offset := int(pageToken.Offset)
	query := strings.TrimSpace(req.Query)
	if utf8.RuneCountInString(query) > maxCalendarQueryRunes {
		return nil, status.Errorf(codes.InvalidArgument, "query must be at most %d characters", maxCalendarQueryRunes)
	}
	find := &store.FindCalendarEvent{
		CreatorID: &user.ID,
		TimeMin:   &timeMin,
		TimeMax:   &timeMax,
		Limit:     &limit,
		Offset:    &offset,
	}
	if query != "" {
		find.Query = &query
	}
	events, err := s.Store.ListCalendarEvents(ctx, find)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list calendar events: %v", err)
	}
	response := &apipb.ListCalendarEventsResponse{
		Events: make([]*apipb.CalendarEvent, 0, len(events)),
	}
	for _, event := range events {
		response.Events = append(response.Events, convertCalendarEventFromStore(event, user.Username))
	}
	if len(events) == limit {
		next, err := getPageToken(limit, offset+len(events))
		if err != nil {
			return nil, status.Errorf(codes.Internal, "failed to build page token: %v", err)
		}
		response.NextPageToken = next
	}
	return response, nil
}

// GetCalendarEvent returns one of the caller's events.
func (s *APIService) GetCalendarEvent(ctx context.Context, req *apipb.GetCalendarEventRequest) (*apipb.CalendarEvent, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	uid, err := ExtractCalendarEventUIDFromName(req.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid calendar event name: %v", err)
	}
	event, err := s.Store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &user.ID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get calendar event: %v", err)
	}
	if event == nil {
		return nil, status.Error(codes.NotFound, "calendar event not found")
	}
	return convertCalendarEventFromStore(event, user.Username), nil
}

// CreateCalendarEvent creates an event for the caller.
func (s *APIService) CreateCalendarEvent(ctx context.Context, req *apipb.CreateCalendarEventRequest) (*apipb.CalendarEvent, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.Event == nil {
		return nil, status.Error(codes.InvalidArgument, "event is required")
	}
	title, err := validateCalendarEventTitle(req.Event.Title)
	if err != nil {
		return nil, err
	}
	if err := validateCalendarEventDescription(req.Event.Description); err != nil {
		return nil, err
	}
	if err := validateCalendarEventLocation(req.Event.Location); err != nil {
		return nil, err
	}
	color, err := normalizeCalendarEventColor(req.Event.Color)
	if err != nil {
		return nil, err
	}
	if err := validateCalendarEventTimezone(req.Event.Timezone); err != nil {
		return nil, err
	}
	if req.Event.StartTime == nil || req.Event.EndTime == nil {
		return nil, status.Error(codes.InvalidArgument, "event start_time and end_time are required")
	}
	startTs := req.Event.StartTime.AsTime().Unix()
	endTs := req.Event.EndTime.AsTime().Unix()
	if err := validateCalendarEventTimes(startTs, endTs); err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	created, err := s.Store.CreateCalendarEvent(ctx, &store.CreateCalendarEvent{
		UID:         shortuuid.New(),
		CreatorID:   user.ID,
		CreatedTs:   now,
		UpdatedTs:   now,
		Title:       title,
		Description: req.Event.Description,
		Location:    req.Event.Location,
		StartTs:     startTs,
		EndTs:       endTs,
		AllDay:      req.Event.AllDay,
		Color:       color,
		Timezone:    req.Event.Timezone,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to create calendar event: %v", err)
	}
	return convertCalendarEventFromStore(created, user.Username), nil
}

// UpdateCalendarEvent updates one of the caller's events.
func (s *APIService) UpdateCalendarEvent(ctx context.Context, req *apipb.UpdateCalendarEventRequest) (*apipb.CalendarEvent, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.Event == nil {
		return nil, status.Error(codes.InvalidArgument, "event is required")
	}
	uid, err := ExtractCalendarEventUIDFromName(req.Event.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid calendar event name: %v", err)
	}
	existing, err := s.Store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &user.ID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get calendar event: %v", err)
	}
	if existing == nil {
		return nil, status.Error(codes.NotFound, "calendar event not found")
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
		case "title", "description", "location", "start_time", "end_time", "all_day", "color", "timezone":
			paths = append(paths, path)
		default:
			return nil, status.Errorf(codes.InvalidArgument, "unsupported update mask path: %s", path)
		}
	}
	if len(paths) == 0 {
		return nil, status.Error(codes.InvalidArgument, "update mask is required")
	}
	has := func(path string) bool { return slices.Contains(paths, path) }

	update := &store.UpdateCalendarEvent{ID: existing.ID, CreatorID: user.ID, UpdatedTs: time.Now().Unix()}
	title := existing.Title
	startTs, endTs := existing.StartTs, existing.EndTs
	if has("title") {
		title, err = validateCalendarEventTitle(req.Event.Title)
		if err != nil {
			return nil, err
		}
		update.Title = &title
	}
	if has("description") {
		if err := validateCalendarEventDescription(req.Event.Description); err != nil {
			return nil, err
		}
		description := req.Event.Description
		update.Description = &description
	}
	if has("location") {
		if err := validateCalendarEventLocation(req.Event.Location); err != nil {
			return nil, err
		}
		location := req.Event.Location
		update.Location = &location
	}
	if has("start_time") {
		if req.Event.StartTime == nil {
			return nil, status.Error(codes.InvalidArgument, "event start_time is required")
		}
		startTs = req.Event.StartTime.AsTime().Unix()
		update.StartTs = &startTs
	}
	if has("end_time") {
		if req.Event.EndTime == nil {
			return nil, status.Error(codes.InvalidArgument, "event end_time is required")
		}
		endTs = req.Event.EndTime.AsTime().Unix()
		update.EndTs = &endTs
	}
	if err := validateCalendarEventTimes(startTs, endTs); err != nil {
		return nil, err
	}
	if has("all_day") {
		allDay := req.Event.AllDay
		update.AllDay = &allDay
	}
	if has("color") {
		color, err := normalizeCalendarEventColor(req.Event.Color)
		if err != nil {
			return nil, err
		}
		update.Color = &color
	}
	if has("timezone") {
		if err := validateCalendarEventTimezone(req.Event.Timezone); err != nil {
			return nil, err
		}
		timezone := req.Event.Timezone
		update.Timezone = &timezone
	}

	updated, err := s.Store.UpdateCalendarEvent(ctx, update)
	if err != nil {
		return nil, mapPersonalResourceError(err, "calendar event not found")
	}
	return convertCalendarEventFromStore(updated, user.Username), nil
}

// DeleteCalendarEvent deletes one of the caller's events.
func (s *APIService) DeleteCalendarEvent(ctx context.Context, req *apipb.DeleteCalendarEventRequest) (*emptypb.Empty, error) {
	user, err := s.requireAuthenticatedUser(ctx)
	if err != nil {
		return nil, err
	}
	uid, err := ExtractCalendarEventUIDFromName(req.Name)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid calendar event name: %v", err)
	}
	event, err := s.Store.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &user.ID})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get calendar event: %v", err)
	}
	if event == nil {
		return nil, status.Error(codes.NotFound, "calendar event not found")
	}
	if err := s.Store.DeleteCalendarEvent(ctx, &store.DeleteCalendarEvent{ID: event.ID, CreatorID: user.ID}); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to delete calendar event: %v", err)
	}
	return &emptypb.Empty{}, nil
}
