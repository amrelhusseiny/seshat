package memoexport

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func personalManifest(counts *Counts) *Manifest {
	return &Manifest{
		Format:     Format,
		Generator:  Generator{Name: "memos", Version: "0.32.0"},
		ExportTime: "2026-11-20T09:00:00Z",
		Scope:      Scope{Kind: ScopeKindUser, User: &ScopeUser{Username: "steven"}},
		Counts:     counts,
	}
}

func TestPersonalRecordsRoundTrip(t *testing.T) {
	manifest := personalManifest(&Counts{Tasks: 2, CalendarEvents: 1})
	tasks := []*Task{
		{
			UID: "Gt8Qm2xR", Creator: "steven", Title: "File the report",
			Description: "Include Q3 numbers", Status: "IN_PROGRESS", Priority: "HIGH",
			DueTime: "2026-11-25T17:00:00Z", Tags: []string{"work", "finance"},
			CreateTime: "2026-11-20T10:00:00Z", UpdateTime: "2026-11-21T08:30:00Z",
		},
		{
			UID: "Bk3Lp9wZ", Creator: "steven", Title: "Book a dentist",
			Status: "DONE", Priority: "NONE", CompletedTime: "2026-11-19T12:00:00Z",
			CreateTime: "2026-11-18T09:00:00Z", UpdateTime: "2026-11-19T12:00:00Z",
		},
	}
	events := []*CalendarEvent{
		{
			UID: "Nm4Vr7tY", Creator: "steven", Title: "Design review",
			Description: "Walk through the new month grid", Location: "Room 2",
			StartTime: "2026-11-24T14:00:00Z", EndTime: "2026-11-24T15:00:00Z",
			AllDay: false, Color: "#3366ff", Timezone: "Europe/Berlin",
			CreateTime: "2026-11-20T10:05:00Z", UpdateTime: "2026-11-20T10:05:00Z",
		},
	}

	var buffer bytes.Buffer
	writer := NewWriter(&buffer, fixtureExportTime)
	require.NoError(t, writer.WriteManifest(manifest))
	for _, task := range tasks {
		require.NoError(t, writer.WriteTask(task))
	}
	for _, event := range events {
		require.NoError(t, writer.WriteCalendarEvent(event))
	}
	require.NoError(t, writer.Close())

	archive := readArchive(t, buffer.Bytes())
	require.Empty(t, archive.Warnings)
	require.Empty(t, archive.Memos)
	require.Len(t, archive.Tasks, 2)
	require.Len(t, archive.CalendarEvents, 1)

	// Records come back ordered by create (tasks) and start (events) time.
	require.Equal(t, []string{"Bk3Lp9wZ", "Gt8Qm2xR"}, []string{archive.Tasks[0].UID, archive.Tasks[1].UID})
	require.Equal(t, tasks[0], archive.Tasks[1])
	require.Equal(t, events[0], archive.CalendarEvents[0])
}

func TestPersonalRecordsApplyFallbacks(t *testing.T) {
	manifest := personalManifest(&Counts{Tasks: 2, CalendarEvents: 0})
	var buffer bytes.Buffer
	writer := NewWriter(&buffer, fixtureExportTime)
	require.NoError(t, writer.WriteManifest(manifest))

	// Bypass writer validation so the archive carries values a later client wrote.
	raw, err := json.Marshal(map[string]any{
		"uid": "Gt8Qm2xR", "creator": "steven", "title": "Imported task",
		"status": "BLOCKED", "priority": "SOMEDAY", "unknownField": true,
		"createTime": "2026-11-20T10:00:00Z", "updateTime": "2026-11-20T10:00:00Z",
	})
	require.NoError(t, err)
	entry, err := writer.zip.Create(TaskRecordPath("Gt8Qm2xR"))
	require.NoError(t, err)
	_, err = entry.Write(raw)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	archive := readArchive(t, buffer.Bytes())
	require.Len(t, archive.Tasks, 1)
	require.Equal(t, "TODO", archive.Tasks[0].Status)
	require.Equal(t, "NONE", archive.Tasks[0].Priority)

	messages := make([]string, 0, len(archive.Warnings))
	for _, warning := range archive.Warnings {
		messages = append(messages, warning.Message)
	}
	require.Len(t, messages, 3) // status, priority, manifest count
	require.Contains(t, messages[0], "unknown status")
	require.Contains(t, messages[1], "unknown priority")
	require.Contains(t, messages[2], "manifest counts")
}

func TestPersonalRecordValidation(t *testing.T) {
	task := &Task{
		UID: "Gt8Qm2xR", Creator: "steven", Title: "Valid",
		Status: "TODO", Priority: "NONE",
		CreateTime: "2026-11-20T10:00:00Z", UpdateTime: "2026-11-20T10:00:00Z",
	}
	require.NoError(t, validateTask(task))

	emptyTitle := *task
	emptyTitle.Title = "  "
	require.ErrorContains(t, validateTask(&emptyTitle), "title is required")

	badStatus := *task
	badStatus.Status = "BLOCKED"
	// Unknown status is a soft deviation, not a rejection.
	require.NoError(t, validateTask(&badStatus))

	badEvent := &CalendarEvent{
		UID: "Nm4Vr7tY", Creator: "steven", Title: "Backwards",
		StartTime: "2026-11-24T15:00:00Z", EndTime: "2026-11-24T14:00:00Z",
		CreateTime: "2026-11-20T10:00:00Z", UpdateTime: "2026-11-20T10:00:00Z",
	}
	require.ErrorContains(t, validateCalendarEvent(badEvent), "endTime is before startTime")

	badColor := *badEvent
	badColor.StartTime, badColor.EndTime = badEvent.EndTime, badEvent.StartTime
	badColor.Color = "blue"
	require.ErrorContains(t, validateCalendarEvent(&badColor), "is not #RGB or #RRGGBB")

	badUID := *task
	badUID.UID = "../escape"
	require.Error(t, validateTask(&badUID))
}

func TestReaderRejectsMismatchedPersonalRecordUID(t *testing.T) {
	manifest := personalManifest(&Counts{Tasks: 1})
	var buffer bytes.Buffer
	writer := NewWriter(&buffer, fixtureExportTime)
	require.NoError(t, writer.WriteManifest(manifest))
	entry, err := writer.zip.Create(TaskRecordPath("Gt8Qm2xR"))
	require.NoError(t, err)
	_, err = entry.Write([]byte(`{"uid":"Other1","creator":"steven","title":"Task","status":"TODO","priority":"NONE","createTime":"2026-11-20T10:00:00Z","updateTime":"2026-11-20T10:00:00Z"}`))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	_, err = Read(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	require.ErrorContains(t, err, "does not match the file name")
}

func TestWriterOrdersPersonalRecordEntries(t *testing.T) {
	var buffer bytes.Buffer
	writer := NewWriter(&buffer, fixtureExportTime)
	require.NoError(t, writer.WriteManifest(personalManifest(&Counts{Tasks: 1, CalendarEvents: 1})))
	require.NoError(t, writer.WriteTask(&Task{
		UID: "Gt8Qm2xR", Creator: "steven", Title: "Task", Status: "TODO", Priority: "NONE",
		CreateTime: "2026-11-20T10:00:00Z", UpdateTime: "2026-11-20T10:00:00Z",
	}))
	require.NoError(t, writer.WriteCalendarEvent(&CalendarEvent{
		UID: "Nm4Vr7tY", Creator: "steven", Title: "Event",
		StartTime: "2026-11-24T14:00:00Z", EndTime: "2026-11-24T15:00:00Z",
		CreateTime: "2026-11-20T10:00:00Z", UpdateTime: "2026-11-20T10:00:00Z",
	}))
	require.NoError(t, writer.Close())

	reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	require.NoError(t, err)
	names := make([]string, 0, len(reader.File))
	for _, file := range reader.File {
		names = append(names, file.Name)
	}
	require.Equal(t, []string{
		ManifestEntry,
		TasksDir + "Gt8Qm2xR.json",
		CalendarEventsDir + "Nm4Vr7tY.json",
	}, names)
	require.Equal(t, fixtureExportTime, reader.File[1].Modified.UTC())
}

// The archive time helper accepts offsets and fractional seconds, which old
// clients may have written.
func TestParseArchiveTime(t *testing.T) {
	value, err := ParseTime("2026-11-20T10:00:00.250+02:00")
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC).Unix(), value)
}
