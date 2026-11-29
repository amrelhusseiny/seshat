package personalrecord

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	mparser "github.com/usememos/memos/markdown/parser"
)

// Task workflow states, named as the TaskService enum values.
const (
	StatusTodo       = "TODO"
	StatusInProgress = "IN_PROGRESS"
	StatusDone       = "DONE"
	StatusCanceled   = "CANCELED"
)

// Task priorities, named as the TaskService enum values.
const (
	PriorityNone   = "NONE"
	PriorityLow    = "LOW"
	PriorityMedium = "MEDIUM"
	PriorityHigh   = "HIGH"
	PriorityUrgent = "URGENT"
)

// Task is a to-do read from, or written to, a memo.
type Task struct {
	Title       string
	Description string
	// Status and Priority hold the canonical enum names above.
	Status    string
	Priority  string
	Due       time.Time
	Completed time.Time
	Tags      []string
}

// Event is a calendar entry read from, or written to, a memo.
type Event struct {
	Title       string
	Description string
	Location    string
	// Color is a display color without the leading '#', as "#RGB" or
	// "#RRGGBB" renders.
	Color    string
	Timezone string
	Start    time.Time
	End      time.Time
	AllDay   bool
	Tags     []string
}

type field struct {
	key   string
	value string
}

type block struct {
	title  string
	fields []field
	body   string
}

// ParseTask reads a task from memo content. It reports false when the content
// does not begin with a Task marker.
func ParseTask(content string) (*Task, bool) {
	parsed, ok := parseBlock(content, "task")
	if !ok {
		return nil, false
	}
	task := &Task{
		Description: parsed.body,
		Status:      StatusTodo,
		Priority:    PriorityNone,
	}
	task.Title, task.Tags = splitTags(parsed.title)
	for _, field := range parsed.fields {
		switch field.key {
		case "due":
			if parsed, ok := ParseTime(field.value); ok {
				task.Due = parsed
			}
		case "completed":
			if parsed, ok := ParseTime(field.value); ok {
				task.Completed = parsed
			}
		case "status":
			if status := NormalizeStatus(field.value); status != "" {
				task.Status = status
			}
		case "priority":
			if priority := NormalizePriority(field.value); priority != "" {
				task.Priority = priority
			}
		default:
			// Unknown fields are ignored so a later reader can add one.
		}
	}
	return task, true
}

// ParseEvent reads a calendar event from memo content. It reports false when
// the content does not begin with an Event marker.
func ParseEvent(content string) (*Event, bool) {
	parsed, ok := parseBlock(content, "event")
	if !ok {
		return nil, false
	}
	event := &Event{Description: parsed.body}
	event.Title, event.Tags = splitTags(parsed.title)
	for _, field := range parsed.fields {
		switch field.key {
		case "start":
			if parsed, ok := ParseTime(field.value); ok {
				event.Start = parsed
			}
		case "end":
			if parsed, ok := ParseTime(field.value); ok {
				event.End = parsed
			}
		case "location", "where":
			event.Location = field.value
		case "color", "colour":
			event.Color = strings.TrimPrefix(strings.TrimSpace(field.value), "#")
		case "timezone", "time zone":
			event.Timezone = field.value
		case "all day", "allday":
			if parsed, err := strconv.ParseBool(strings.ToLower(field.value)); err == nil {
				event.AllDay = parsed
			}
		default:
			// Unknown fields are ignored so a later reader can add one.
		}
	}
	return event, true
}

// RenderTask writes a task as memo content. The result always begins with the
// Task marker, so parsing it again returns the same task.
func RenderTask(task *Task) string {
	var builder strings.Builder
	builder.WriteString("Task: ")
	builder.WriteString(escapeTitle(task.Title))
	writeTags(&builder, task.Tags)
	builder.WriteByte('\n')
	if !task.Due.IsZero() {
		fmt.Fprintf(&builder, "Due: %s\n", formatTime(task.Due))
	}
	if priority := NormalizePriority(task.Priority); priority != "" && priority != PriorityNone {
		fmt.Fprintf(&builder, "Priority: %s\n", strings.ToLower(priority))
	}
	status := NormalizeStatus(task.Status)
	if status == "" {
		status = StatusTodo
	}
	fmt.Fprintf(&builder, "Status: %s\n", statusWord(status))
	if !task.Completed.IsZero() {
		fmt.Fprintf(&builder, "Completed: %s\n", formatTime(task.Completed))
	}
	writeBody(&builder, task.Description)
	return builder.String()
}

// RenderEvent writes a calendar event as memo content.
func RenderEvent(event *Event) string {
	var builder strings.Builder
	builder.WriteString("Event: ")
	builder.WriteString(escapeTitle(event.Title))
	writeTags(&builder, event.Tags)
	builder.WriteByte('\n')
	start := event.Start
	end := event.End
	if end.IsZero() {
		end = start
	}
	fmt.Fprintf(&builder, "Start: %s\n", formatTime(start))
	fmt.Fprintf(&builder, "End: %s\n", formatTime(end))
	if event.AllDay {
		builder.WriteString("All day: true\n")
	}
	if location := strings.TrimSpace(event.Location); location != "" {
		fmt.Fprintf(&builder, "Location: %s\n", location)
	}
	if color := strings.TrimPrefix(strings.TrimSpace(event.Color), "#"); color != "" {
		fmt.Fprintf(&builder, "Color: %s\n", color)
	}
	if timezone := strings.TrimSpace(event.Timezone); timezone != "" {
		fmt.Fprintf(&builder, "Timezone: %s\n", timezone)
	}
	writeBody(&builder, event.Description)
	return builder.String()
}

// ParseTime reads a timestamp from a field value. Times with an offset or a
// trailing Z keep their instant; a bare date or local time is read in the
// server's local zone.
func ParseTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed, true
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

// NormalizeStatus maps a written workflow state onto the canonical enum name.
// It returns an empty string when the value is not recognized.
func NormalizeStatus(value string) string {
	switch normalizeWord(value) {
	case "todo", "to do", "open":
		return StatusTodo
	case "in progress", "inprogress", "doing", "started":
		return StatusInProgress
	case "done", "complete", "completed", "finished":
		return StatusDone
	case "canceled", "cancelled", "abandoned":
		return StatusCanceled
	}
	return ""
}

// NormalizePriority maps a written urgency onto the canonical enum name. It
// returns an empty string when the value is not recognized.
func NormalizePriority(value string) string {
	switch normalizeWord(value) {
	case "none", "no priority":
		return PriorityNone
	case "low":
		return PriorityLow
	case "medium", "normal":
		return PriorityMedium
	case "high":
		return PriorityHigh
	case "urgent", "critical":
		return PriorityUrgent
	}
	return ""
}

func parseBlock(content string, kind string) (*block, bool) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	index := 0
	for index < len(lines) && strings.TrimSpace(lines[index]) == "" {
		index++
	}
	if index == len(lines) {
		return nil, false
	}
	title, ok := markerValue(lines[index], kind)
	if !ok {
		return nil, false
	}
	parsed := &block{title: title}
	index++
	for ; index < len(lines); index++ {
		line := lines[index]
		if strings.TrimSpace(line) == "" {
			index++
			break
		}
		if key, value, ok := splitField(line); ok {
			parsed.fields = append(parsed.fields, field{key: key, value: value})
		}
	}
	parsed.body = strings.TrimRight(strings.Join(lines[index:], "\n"), "\n")
	return parsed, true
}

func markerValue(line string, kind string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	colon := strings.Index(trimmed, ":")
	if colon < 0 {
		return "", false
	}
	if !strings.EqualFold(strings.TrimSpace(trimmed[:colon]), kind) {
		return "", false
	}
	return strings.TrimSpace(trimmed[colon+1:]), true
}

func splitField(line string) (string, string, bool) {
	colon := strings.Index(line, ":")
	if colon <= 0 {
		return "", "", false
	}
	key := normalizeWord(line[:colon])
	if key == "" {
		return "", "", false
	}
	return key, strings.TrimSpace(line[colon+1:]), true
}

// splitTags removes the #tags from a title and returns them with it, leaving
// the title readable as the task or event name. A "#" that is part of the name
// is written "\#" by RenderTask, which the tag scanner skips, and is turned
// back into a plain "#" here.
func splitTags(line string) (string, []string) {
	matches := mparser.FindTagMatches([]byte(line))
	if len(matches) == 0 {
		return unescapeTitle(line), nil
	}
	var builder strings.Builder
	tags := make([]string, 0, len(matches))
	cursor := 0
	for _, match := range matches {
		builder.WriteString(line[cursor:match.Start])
		cursor = match.End
		if tag := string(match.Value); tag != "" {
			tags = append(tags, tag)
		}
	}
	builder.WriteString(line[cursor:])
	return unescapeTitle(strings.Join(strings.Fields(builder.String()), " ")), tags
}

// escapeTitle protects a "#" that belongs to the name from being read as a tag.
func escapeTitle(title string) string {
	return strings.ReplaceAll(strings.TrimSpace(title), "#", "\\#")
}

func unescapeTitle(title string) string {
	return strings.ReplaceAll(strings.TrimSpace(title), "\\#", "#")
}

func writeTags(builder *strings.Builder, tags []string) {
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		tag = strings.TrimPrefix(strings.TrimSpace(tag), "#")
		if tag == "" {
			continue
		}
		if _, duplicate := seen[tag]; duplicate {
			continue
		}
		seen[tag] = struct{}{}
		builder.WriteString(" #")
		builder.WriteString(tag)
	}
}

func writeBody(builder *strings.Builder, body string) {
	body = strings.TrimRight(body, "\n")
	if body == "" {
		return
	}
	builder.WriteByte('\n')
	builder.WriteString(body)
	builder.WriteByte('\n')
}

func statusWord(status string) string {
	switch status {
	case StatusInProgress:
		return "in progress"
	default:
		return strings.ToLower(status)
	}
}

func normalizeWord(value string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(strings.ToLower(strings.TrimSpace(value)))), " ")
}

func formatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339)
}
