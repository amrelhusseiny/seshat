package personalrecord

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTask(t *testing.T) {
	content := `Task: Ship the tasks API #api #backend
Due: 2026-11-28T12:00:00Z
Priority: high
Status: in progress
Completed: 2026-11-29T09:30:00Z

Pagination, tag filter, and tests.

#extra`

	task, ok := ParseTask(content)
	require.True(t, ok)
	assert.Equal(t, "Ship the tasks API", task.Title)
	assert.Equal(t, []string{"api", "backend"}, task.Tags)
	assert.Equal(t, StatusInProgress, task.Status)
	assert.Equal(t, PriorityHigh, task.Priority)
	assert.Equal(t, time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC), task.Due.UTC())
	assert.Equal(t, time.Date(2026, 11, 29, 9, 30, 0, 0, time.UTC), task.Completed.UTC())
	assert.Equal(t, "Pagination, tag filter, and tests.\n\n#extra", task.Description)
}

func TestParseTaskDefaults(t *testing.T) {
	task, ok := ParseTask("  \n\nTask:Water the plants\n")
	require.True(t, ok)
	assert.Equal(t, "Water the plants", task.Title)
	assert.Equal(t, StatusTodo, task.Status)
	assert.Equal(t, PriorityNone, task.Priority)
	assert.True(t, task.Due.IsZero())
	assert.Empty(t, task.Description)
}

func TestParseTaskAcceptsWrittenTimesAndStates(t *testing.T) {
	task, ok := ParseTask("Task: Call the dentist\nDue: 2026-12-02 09:15\nStatus: DONE\nPriority: URGENT\n")
	require.True(t, ok)
	require.False(t, task.Due.IsZero())
	assert.Equal(t, 2026, task.Due.In(time.Local).Year())
	assert.Equal(t, 9, task.Due.In(time.Local).Hour())
	assert.Equal(t, 15, task.Due.In(time.Local).Minute())
	assert.Equal(t, StatusDone, task.Status)
	assert.Equal(t, PriorityUrgent, task.Priority)
}

func TestParseTaskIgnoresForeignFields(t *testing.T) {
	task, ok := ParseTask("Task: Ship it\nLabels: later\nDue: not a date\nStatus: someday\n\nBody")
	require.True(t, ok)
	assert.Equal(t, StatusTodo, task.Status)
	assert.True(t, task.Due.IsZero())
	assert.Equal(t, "Body", task.Description)
}

func TestParseTaskRejectsOtherContent(t *testing.T) {
	for _, content := range []string{
		"",
		"Just a note",
		"Tasks: plural is not the marker",
		"Event: Design review\nStart: 2026-11-24T13:00:00Z\n",
	} {
		_, ok := ParseTask(content)
		assert.False(t, ok, content)
	}
}

func TestRenderTaskRoundTrip(t *testing.T) {
	original := &Task{
		Title:       "Ship the tasks API",
		Description: "Pagination, tag filter, and tests.\n",
		Status:      StatusInProgress,
		Priority:    PriorityHigh,
		Due:         time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC),
		Completed:   time.Date(2026, 11, 29, 9, 30, 0, 0, time.UTC),
		Tags:        []string{"api", "api", "backend"},
	}
	rendered := RenderTask(original)
	assert.Equal(t, `Task: Ship the tasks API #api #backend
Due: 2026-11-28T12:00:00Z
Priority: high
Status: in progress
Completed: 2026-11-29T09:30:00Z

Pagination, tag filter, and tests.
`, rendered)

	parsed, ok := ParseTask(rendered)
	require.True(t, ok)
	assert.Equal(t, original.Title, parsed.Title)
	assert.Equal(t, original.Description, parsed.Description+"\n")
	assert.Equal(t, original.Status, parsed.Status)
	assert.Equal(t, original.Priority, parsed.Priority)
	assert.Equal(t, original.Due, parsed.Due)
	assert.Equal(t, original.Completed, parsed.Completed)
	assert.Equal(t, []string{"api", "backend"}, parsed.Tags)
}

func TestRenderTaskMinimal(t *testing.T) {
	assert.Equal(t, "Task: Water the plants\nStatus: todo\n", RenderTask(&Task{Title: "Water the plants", Status: StatusTodo, Priority: PriorityNone}))
}

func TestParseEvent(t *testing.T) {
	content := `Event: Design review #travel
Start: 2026-11-24T13:00:00Z
End: 2026-11-24T14:00:00Z
All day: false
Location: Zoom
Color: #4f46e5
Timezone: Europe/Berlin

Walk through the month view.`

	event, ok := ParseEvent(content)
	require.True(t, ok)
	assert.Equal(t, "Design review", event.Title)
	assert.Equal(t, []string{"travel"}, event.Tags)
	assert.Equal(t, "Zoom", event.Location)
	assert.Equal(t, "4f46e5", event.Color)
	assert.Equal(t, "Europe/Berlin", event.Timezone)
	assert.False(t, event.AllDay)
	assert.Equal(t, time.Date(2026, 11, 24, 13, 0, 0, 0, time.UTC), event.Start.UTC())
	assert.Equal(t, "Walk through the month view.", event.Description)
}

func TestParseEventAllDay(t *testing.T) {
	event, ok := ParseEvent("Event: Team offsite\nStart: 2026-11-30\nEnd: 2026-12-01\nAll day: true\n")
	require.True(t, ok)
	assert.True(t, event.AllDay)
	require.False(t, event.Start.IsZero())
	assert.Equal(t, 30, event.Start.In(time.Local).Day())
}

func TestRenderEventRoundTrip(t *testing.T) {
	original := &Event{
		Title:       "Design review",
		Description: "Walk through the month view.",
		Location:    "Zoom",
		Color:       "#4f46e5",
		Timezone:    "Europe/Berlin",
		Start:       time.Date(2026, 11, 24, 13, 0, 0, 0, time.UTC),
		End:         time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC),
		Tags:        []string{"travel"},
	}
	rendered := RenderEvent(original)
	assert.Equal(t, `Event: Design review #travel
Start: 2026-11-24T13:00:00Z
End: 2026-11-24T14:00:00Z
Location: Zoom
Color: 4f46e5
Timezone: Europe/Berlin

Walk through the month view.
`, rendered)

	parsed, ok := ParseEvent(rendered)
	require.True(t, ok)
	assert.Equal(t, original.Title, parsed.Title)
	assert.Equal(t, original.Location, parsed.Location)
	assert.Equal(t, "4f46e5", parsed.Color)
	assert.Equal(t, original.Timezone, parsed.Timezone)
	assert.Equal(t, original.Start, parsed.Start)
	assert.Equal(t, original.End, parsed.End)
	assert.Equal(t, []string{"travel"}, parsed.Tags)
}

func TestRenderEventWithoutEndUsesStart(t *testing.T) {
	event, ok := ParseEvent(RenderEvent(&Event{Title: "Lunch", Start: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)}))
	require.True(t, ok)
	assert.Equal(t, event.Start, event.End)
}

func TestNormalizeStatusAndPriority(t *testing.T) {
	assert.Equal(t, StatusTodo, NormalizeStatus("TODO"))
	assert.Equal(t, StatusInProgress, NormalizeStatus("in-progress"))
	assert.Equal(t, StatusCanceled, NormalizeStatus("Cancelled"))
	assert.Equal(t, "", NormalizeStatus("later"))
	assert.Equal(t, PriorityNone, NormalizePriority("no priority"))
	assert.Equal(t, PriorityMedium, NormalizePriority("Normal"))
	assert.Equal(t, "", NormalizePriority("someday"))
}

func TestParseTime(t *testing.T) {
	parsed, ok := ParseTime("2026-11-28T12:00:00+02:00")
	require.True(t, ok)
	assert.Equal(t, 10, parsed.UTC().Hour())

	parsed, ok = ParseTime("2026-11-28")
	require.True(t, ok)
	assert.Equal(t, 28, parsed.In(time.Local).Day())

	_, ok = ParseTime("next friday")
	assert.False(t, ok)
}

func TestRenderTaskProtectsHashInTitle(t *testing.T) {
	original := &Task{Title: "Fix #42", Status: StatusTodo, Priority: PriorityNone, Tags: []string{"bug"}}
	rendered := RenderTask(original)
	assert.Equal(t, "Task: Fix \\#42 #bug\nStatus: todo\n", rendered)

	parsed, ok := ParseTask(rendered)
	require.True(t, ok)
	assert.Equal(t, "Fix #42", parsed.Title)
	assert.Equal(t, []string{"bug"}, parsed.Tags)
}

func TestRenderEventProtectsHashInTitle(t *testing.T) {
	original := &Event{Title: "C# meetup", Start: time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)}
	parsed, ok := ParseEvent(RenderEvent(original))
	require.True(t, ok)
	assert.Equal(t, "C# meetup", parsed.Title)
	assert.Empty(t, parsed.Tags)
}
