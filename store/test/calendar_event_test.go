package test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/store"
)

func newTestCalendarEvent(uid string, creatorID int32, start, end int64) *store.CreateCalendarEvent {
	return &store.CreateCalendarEvent{
		UID:         uid,
		CreatorID:   creatorID,
		CreatedTs:   1_700_000_000,
		UpdatedTs:   1_700_000_000,
		Title:       "Event " + uid,
		Description: "Details for " + uid,
		Location:    "Room " + uid,
		StartTs:     start,
		EndTs:       end,
	}
}

func TestCalendarEventCRUDAndOwnership(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	defer ts.Close()

	owner, err := createTestingUserWithRole(ctx, ts, "event-owner", store.RoleUser)
	require.NoError(t, err)
	peer, err := createTestingUserWithRole(ctx, ts, "event-peer", store.RoleUser)
	require.NoError(t, err)

	create := newTestCalendarEvent("event-created", owner.ID, 1_000, 2_000)
	create.AllDay = true
	create.Color = "#3366ff"
	create.Timezone = "Europe/Berlin"
	created, err := ts.CreateCalendarEvent(ctx, create)
	require.NoError(t, err)
	require.NotZero(t, created.ID)

	uid := "event-created"
	found, err := ts.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, found)
	require.Equal(t, created.ID, found.ID)
	require.True(t, found.AllDay)
	require.Equal(t, "#3366ff", found.Color)
	require.Equal(t, "Europe/Berlin", found.Timezone)

	// Another account can never see the event.
	other, err := ts.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &peer.ID})
	require.NoError(t, err)
	require.Nil(t, other)

	title := "Moved event"
	start, end := int64(3_000), int64(4_000)
	updated, err := ts.UpdateCalendarEvent(ctx, &store.UpdateCalendarEvent{
		ID:          created.ID,
		CreatorID:   owner.ID,
		UpdatedTs:   1_700_000_100,
		Title:       &title,
		StartTs:     &start,
		EndTs:       &end,
		AllDay:      new(bool),
		Description: new(string),
	})
	require.NoError(t, err)
	require.Equal(t, title, updated.Title)
	require.Equal(t, start, updated.StartTs)
	require.Equal(t, end, updated.EndTs)
	require.False(t, updated.AllDay)

	// A no-op update must still return the row (MySQL reports zero changed rows).
	same, err := ts.UpdateCalendarEvent(ctx, &store.UpdateCalendarEvent{
		ID: created.ID, CreatorID: owner.ID, UpdatedTs: 1_700_000_200, Title: &title,
	})
	require.NoError(t, err)
	require.Equal(t, created.ID, same.ID)

	stolen := "stolen"
	_, err = ts.UpdateCalendarEvent(ctx, &store.UpdateCalendarEvent{
		ID: created.ID, CreatorID: peer.ID, UpdatedTs: 1_700_000_300, Title: &stolen,
	})
	require.ErrorIs(t, err, sql.ErrNoRows)
	require.NoError(t, ts.DeleteCalendarEvent(ctx, &store.DeleteCalendarEvent{ID: created.ID, CreatorID: peer.ID}))
	stillThere, err := ts.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.NotNil(t, stillThere)

	require.NoError(t, ts.DeleteCalendarEvent(ctx, &store.DeleteCalendarEvent{ID: created.ID, CreatorID: owner.ID}))
	gone, err := ts.GetCalendarEvent(ctx, &store.FindCalendarEvent{UID: &uid, CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Nil(t, gone)
}

func TestCalendarEventOverlapRange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ts := NewTestingStore(ctx, t)
	defer ts.Close()

	owner, err := createTestingUserWithRole(ctx, ts, "event-range-owner", store.RoleUser)
	require.NoError(t, err)

	fixtures := []struct {
		uid        string
		start, end int64
	}{
		{"event-inside", 1_000, 2_000},
		{"event-starts-at-end", 2_000, 3_000},
		{"event-ends-at-start", 500, 1_000},
		{"event-spanning", 500, 3_000},
		{"event-before", 100, 200},
		{"event-after", 5_000, 6_000},
	}
	for _, fixture := range fixtures {
		_, err := ts.CreateCalendarEvent(ctx, newTestCalendarEvent(fixture.uid, owner.ID, fixture.start, fixture.end))
		require.NoError(t, err)
	}

	timeMin, timeMax := int64(1_000), int64(2_000)
	overlapping, err := ts.ListCalendarEvents(ctx, &store.FindCalendarEvent{
		CreatorID: &owner.ID, TimeMin: &timeMin, TimeMax: &timeMax,
	})
	require.NoError(t, err)
	uids := make([]string, 0, len(overlapping))
	for _, event := range overlapping {
		uids = append(uids, event.UID)
	}
	require.Equal(t, []string{"event-spanning", "event-inside"}, uids, "half-open overlap, ordered by start")

	// The range is required: without it every event of the user is listed.
	all, err := ts.ListCalendarEvents(ctx, &store.FindCalendarEvent{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Len(t, all, 6)

	query := "room event-spanning"
	matched, err := ts.ListCalendarEvents(ctx, &store.FindCalendarEvent{CreatorID: &owner.ID, Query: &query})
	require.NoError(t, err)
	require.Len(t, matched, 1, "search matches the location case-insensitively")
	require.Equal(t, "event-spanning", matched[0].UID)

	limit, offset := 2, 1
	page, err := ts.ListCalendarEvents(ctx, &store.FindCalendarEvent{
		CreatorID: &owner.ID, Limit: &limit, Offset: &offset,
	})
	require.NoError(t, err)
	require.Len(t, page, 2)
	// Ordered by start, then end: before, ends-at-start, spanning, inside, ...
	require.Equal(t, "event-ends-at-start", page[0].UID)
	require.Equal(t, "event-spanning", page[1].UID)
}
