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
)

func calendarEventMask(paths ...string) *fieldmaskpb.FieldMask {
	return &fieldmaskpb.FieldMask{Paths: paths}
}

func TestCalendarServiceRequiresAuthentication(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	now := timestamppb.New(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC))

	_, err := service.ListCalendarEvents(ctx, &apipb.ListCalendarEventsRequest{TimeMin: now, TimeMax: now})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.CreateCalendarEvent(ctx, &apipb.CreateCalendarEventRequest{Event: &apipb.CalendarEvent{Title: "Event"}})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.GetCalendarEvent(ctx, &apipb.GetCalendarEventRequest{Name: "calendar-events/abc"})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.UpdateCalendarEvent(ctx, &apipb.UpdateCalendarEventRequest{Event: &apipb.CalendarEvent{Name: "calendar-events/abc"}})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	_, err = service.DeleteCalendarEvent(ctx, &apipb.DeleteCalendarEventRequest{Name: "calendar-events/abc"})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestCalendarServiceCRUD(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	owner := createTaskTestUser(ctx, t, service, "event-api-owner")
	ownerCtx := userCtx(ctx, owner.ID)

	start := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	created, err := service.CreateCalendarEvent(ownerCtx, &apipb.CreateCalendarEventRequest{
		Event: &apipb.CalendarEvent{
			Title:       "  Design review  ",
			Description: "Walk through the grid",
			Location:    "Room 2",
			StartTime:   timestamppb.New(start),
			EndTime:     timestamppb.New(end),
			Color:       "#3366ff",
			Timezone:    "Europe/Berlin",
		},
	})
	require.NoError(t, err)
	require.Equal(t, "Design review", created.Title)
	require.Equal(t, BuildUserName(owner.Username), created.Creator)
	require.Equal(t, start.Unix(), created.StartTime.AsTime().Unix())
	require.Equal(t, end.Unix(), created.EndTime.AsTime().Unix())
	require.Equal(t, "#3366ff", created.Color)

	got, err := service.GetCalendarEvent(ownerCtx, &apipb.GetCalendarEventRequest{Name: created.Name})
	require.NoError(t, err)
	require.Equal(t, created.Name, got.Name)

	// A masked update changes only the named fields.
	renamed, err := service.UpdateCalendarEvent(ownerCtx, &apipb.UpdateCalendarEventRequest{
		Event:      &apipb.CalendarEvent{Name: created.Name, Title: "Design review v2"},
		UpdateMask: calendarEventMask("title"),
	})
	require.NoError(t, err)
	require.Equal(t, "Design review v2", renamed.Title)
	require.Equal(t, created.StartTime.AsTime().Unix(), renamed.StartTime.AsTime().Unix())
	require.Equal(t, "Room 2", renamed.Location)

	// Moving only the start past the end is rejected when the two no longer fit.
	_, err = service.UpdateCalendarEvent(ownerCtx, &apipb.UpdateCalendarEventRequest{
		Event:      &apipb.CalendarEvent{Name: created.Name, StartTime: timestamppb.New(end.Add(time.Hour))},
		UpdateMask: calendarEventMask("start_time"),
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	moved, err := service.UpdateCalendarEvent(ownerCtx, &apipb.UpdateCalendarEventRequest{
		Event: &apipb.CalendarEvent{
			Name:      created.Name,
			StartTime: timestamppb.New(start.AddDate(0, 0, 1)),
			EndTime:   timestamppb.New(end.AddDate(0, 0, 1)),
			Color:     "",
		},
		UpdateMask: calendarEventMask("start_time", "end_time", "color"),
	})
	require.NoError(t, err)
	require.Equal(t, start.AddDate(0, 0, 1).Unix(), moved.StartTime.AsTime().Unix())
	require.Empty(t, moved.Color, "the default color can be restored")

	_, err = service.DeleteCalendarEvent(ownerCtx, &apipb.DeleteCalendarEventRequest{Name: created.Name})
	require.NoError(t, err)
	_, err = service.GetCalendarEvent(ownerCtx, &apipb.GetCalendarEventRequest{Name: created.Name})
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestCalendarServiceValidatesInput(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	owner := createTaskTestUser(ctx, t, service, "event-api-validation")
	ownerCtx := userCtx(ctx, owner.ID)
	start := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)

	valid := func() *apipb.CalendarEvent {
		return &apipb.CalendarEvent{
			Title:     "Event",
			StartTime: timestamppb.New(start),
			EndTime:   timestamppb.New(start.Add(time.Hour)),
		}
	}

	for name, mutate := range map[string]func(*apipb.CalendarEvent){
		"empty title":         func(event *apipb.CalendarEvent) { event.Title = "  " },
		"missing start":       func(event *apipb.CalendarEvent) { event.StartTime = nil },
		"missing end":         func(event *apipb.CalendarEvent) { event.EndTime = nil },
		"end before start":    func(event *apipb.CalendarEvent) { event.EndTime = timestamppb.New(start.Add(-time.Hour)) },
		"bad color":           func(event *apipb.CalendarEvent) { event.Color = "blue" },
		"bad timezone":        func(event *apipb.CalendarEvent) { event.Timezone = "Mars/Olympus" },
		"description too big": func(event *apipb.CalendarEvent) { event.Description = string(make([]rune, 20_001)) },
		"location too long":   func(event *apipb.CalendarEvent) { event.Location = string(make([]rune, 501)) },
	} {
		t.Run(name, func(t *testing.T) {
			event := valid()
			mutate(event)
			_, err := service.CreateCalendarEvent(ownerCtx, &apipb.CreateCalendarEventRequest{Event: event})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}

	created, err := service.CreateCalendarEvent(ownerCtx, &apipb.CreateCalendarEventRequest{Event: valid()})
	require.NoError(t, err)

	_, err = service.UpdateCalendarEvent(ownerCtx, &apipb.UpdateCalendarEventRequest{Event: &apipb.CalendarEvent{Name: created.Name}})
	require.Equal(t, codes.InvalidArgument, status.Code(err), "an update needs a mask")

	_, err = service.UpdateCalendarEvent(ownerCtx, &apipb.UpdateCalendarEventRequest{
		Event:      &apipb.CalendarEvent{Name: created.Name, Title: "Event"},
		UpdateMask: calendarEventMask("creator"),
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err), "unknown mask paths are rejected")

	_, err = service.ListCalendarEvents(ownerCtx, &apipb.ListCalendarEventsRequest{})
	require.Equal(t, codes.InvalidArgument, status.Code(err), "a range is required")

	_, err = service.ListCalendarEvents(ownerCtx, &apipb.ListCalendarEventsRequest{
		TimeMin: timestamppb.New(start), TimeMax: timestamppb.New(start.Add(-time.Hour)),
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	_, err = service.GetCalendarEvent(ownerCtx, &apipb.GetCalendarEventRequest{Name: "tasks/not-an-event"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestCalendarServiceIsPrivateToItsCreator(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	owner := createTaskTestUser(ctx, t, service, "event-api-private-owner")
	peer := createTaskTestUser(ctx, t, service, "event-api-private-peer")
	ownerCtx := userCtx(ctx, owner.ID)
	peerCtx := userCtx(ctx, peer.ID)
	start := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)

	created, err := service.CreateCalendarEvent(ownerCtx, &apipb.CreateCalendarEventRequest{Event: &apipb.CalendarEvent{
		Title: "Private", StartTime: timestamppb.New(start), EndTime: timestamppb.New(start.Add(time.Hour)),
	}})
	require.NoError(t, err)

	_, err = service.GetCalendarEvent(peerCtx, &apipb.GetCalendarEventRequest{Name: created.Name})
	require.Equal(t, codes.NotFound, status.Code(err))

	_, err = service.UpdateCalendarEvent(peerCtx, &apipb.UpdateCalendarEventRequest{
		Event:      &apipb.CalendarEvent{Name: created.Name, Title: "Hijacked"},
		UpdateMask: calendarEventMask("title"),
	})
	require.Equal(t, codes.NotFound, status.Code(err))

	_, err = service.DeleteCalendarEvent(peerCtx, &apipb.DeleteCalendarEventRequest{Name: created.Name})
	require.Equal(t, codes.NotFound, status.Code(err))

	listed, err := service.ListCalendarEvents(peerCtx, &apipb.ListCalendarEventsRequest{
		TimeMin: timestamppb.New(start.Add(-24 * time.Hour)),
		TimeMax: timestamppb.New(start.Add(24 * time.Hour)),
	})
	require.NoError(t, err)
	require.Empty(t, listed.Events)
}

func TestCalendarServiceListOverlapAndPagination(t *testing.T) {
	service := newIntegrationService(t)
	ctx := context.Background()
	owner := createTaskTestUser(ctx, t, service, "event-api-list")
	ownerCtx := userCtx(ctx, owner.ID)

	makeEvent := func(title string, startOffset, endOffset time.Duration) {
		base := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
		_, err := service.CreateCalendarEvent(ownerCtx, &apipb.CreateCalendarEventRequest{Event: &apipb.CalendarEvent{
			Title:     title,
			StartTime: timestamppb.New(base.Add(startOffset)),
			EndTime:   timestamppb.New(base.Add(endOffset)),
		}})
		require.NoError(t, err)
	}
	makeEvent("Inside", 2*time.Hour, 3*time.Hour)
	makeEvent("Starts at end", 4*time.Hour, 5*time.Hour)
	makeEvent("Ends at start", 0, 2*time.Hour)
	makeEvent("Spanning", 0, 6*time.Hour)

	base := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	timeMin := base.Add(2 * time.Hour)
	timeMax := base.Add(4 * time.Hour)
	listed, err := service.ListCalendarEvents(ownerCtx, &apipb.ListCalendarEventsRequest{
		TimeMin: timestamppb.New(timeMin), TimeMax: timestamppb.New(timeMax),
	})
	require.NoError(t, err)
	require.Len(t, listed.Events, 2)
	require.Equal(t, "Spanning", listed.Events[0].Title, "events are ordered by start time")
	require.Equal(t, "Inside", listed.Events[1].Title)

	query, err := service.ListCalendarEvents(ownerCtx, &apipb.ListCalendarEventsRequest{
		TimeMin: timestamppb.New(base), TimeMax: timestamppb.New(base.Add(7 * time.Hour)), Query: "span",
	})
	require.NoError(t, err)
	require.Len(t, query.Events, 1)
	require.Equal(t, "Spanning", query.Events[0].Title)

	first, err := service.ListCalendarEvents(ownerCtx, &apipb.ListCalendarEventsRequest{
		TimeMin: timestamppb.New(base), TimeMax: timestamppb.New(base.Add(7 * time.Hour)), PageSize: 3,
	})
	require.NoError(t, err)
	require.Len(t, first.Events, 3)
	require.NotEmpty(t, first.NextPageToken)

	seen := map[string]struct{}{}
	token := ""
	for pages := 0; pages < 10; pages++ {
		response, err := service.ListCalendarEvents(ownerCtx, &apipb.ListCalendarEventsRequest{
			TimeMin: timestamppb.New(base), TimeMax: timestamppb.New(base.Add(7 * time.Hour)),
			PageSize: 3, PageToken: token,
		})
		require.NoError(t, err)
		for _, event := range response.Events {
			_, duplicate := seen[event.Name]
			require.False(t, duplicate, "page tokens must not repeat an event")
			seen[event.Name] = struct{}{}
		}
		token = response.NextPageToken
		if token == "" {
			break
		}
	}
	require.Len(t, seen, 4)
}

// Store-level user deletion is covered elsewhere; this keeps the generated
// resource name round trip honest for the new service.
func TestCalendarEventNameRoundTrip(t *testing.T) {
	uid, err := ExtractCalendarEventUIDFromName(CalendarEventNamePrefix + "Nm4Vr7tY")
	require.NoError(t, err)
	require.Equal(t, "Nm4Vr7tY", uid)

	_, err = ExtractCalendarEventUIDFromName("calendar-events/")
	require.Error(t, err)
	_, err = ExtractCalendarEventUIDFromName("tasks/Nm4Vr7tY")
	require.Error(t, err)

	taskUID, err := ExtractTaskUIDFromName(TaskNamePrefix + "Gt8Qm2xR")
	require.NoError(t, err)
	require.Equal(t, "Gt8Qm2xR", taskUID)
	_, err = ExtractTaskUIDFromName("memos/Gt8Qm2xR")
	require.Error(t, err)
}
