package memoexport

import (
	"encoding/json"
	"time"
)

const (
	// Format is the value of the manifest's format member.
	Format = "memos-export"
	// legacyFormat identifies exports written before the format was renamed.
	legacyFormat = "memos-archive"
	// FormatVersion is the newest version this package writes.
	FormatVersion = "1.2"
	// FormatMajor is the major version this package reads.
	FormatMajor = 1
	// MediaType is the HTTP Content-Type of an export. It is deliberately not
	// stored inside the container: a leading "mimetype" entry makes macOS
	// Archive Utility treat the file as an unknown document package and
	// refuse to expand it.
	MediaType = "application/vnd.usememos.export+zip"

	// ManifestEntry holds the archive-level record and identifies the format.
	ManifestEntry = "manifest.json"
	// MemosDir holds one record and one content file per memo.
	MemosDir = "memos/"
	// AttachmentsDir holds attachment bytes under attachments/<uid>/<name>.
	AttachmentsDir = "attachments/"
	// TasksDir holds one record per task at tasks/<uid>.json.
	TasksDir = "tasks/"
	// CalendarEventsDir holds one record per calendar event at
	// calendar-events/<uid>.json.
	CalendarEventsDir = "calendar-events/"
	// MemoryEntry holds a portable memory bundle. It is optional: an archive
	// with canonical data only is a canonical-only export.
	MemoryEntry = "memory/bundle.json"

	// ScopeKindUser is a whole account. ScopeKindSelection is a subset the
	// user selected by UID or filter expression.
	ScopeKindUser      = "USER"
	ScopeKindSelection = "SELECTION"

	// RelationReference is the only relation type written in 1.0.
	RelationReference = "REFERENCE"
)

// Manifest is the archive-level record stored at manifest.json.
type Manifest struct {
	Format        string    `json:"format"`
	FormatVersion string    `json:"formatVersion"`
	Generator     Generator `json:"generator"`
	ExportTime    string    `json:"exportTime"`
	Scope         Scope     `json:"scope"`
	Counts        *Counts   `json:"counts,omitempty"`
	// Sections says which layers the archive carries. A reader can decide
	// what to restore without opening every entry.
	Sections *Sections `json:"sections,omitempty"`
}

// Sections describes the three layers a complete export separates.
type Sections struct {
	// Canonical is memos, tasks, calendar events and attachments.
	Canonical bool `json:"canonical"`
	// DerivedImportant is memories, provenance, dreams, cognition and audit.
	DerivedImportant bool `json:"derivedImportant"`
	// DerivedRebuildable is chunks, vectors and search indexes.
	DerivedRebuildable bool `json:"derivedRebuildable"`
}

// ExportOptions controls the optional sections of an archive.
type ExportOptions struct {
	// IncludeMemoryVectors adds chunks and vectors to the memory bundle. They
	// are rebuildable, so this is off unless the caller asks for a complete
	// index to restore without reprocessing.
	IncludeMemoryVectors bool
	// ExcludeAttachments writes the canonical records and Markdown without
	// attachment bytes. The archive stays a valid Memos export that any
	// reader imports; only the files are absent. It is the text-only export
	// for someone who wants their notes without the media.
	ExcludeAttachments bool
	// MemoUIDs limits the archive to these memos. An empty list means every
	// memo the user created. UIDs that do not belong to the user are ignored,
	// so a caller cannot use an export to read someone else's memo.
	MemoUIDs []string
	// Filter limits the archive to memos matching this filter expression, in
	// the same language as the memo list. It is applied together with MemoUIDs
	// and always within the exporting user's own memos.
	Filter string
}

// SelectsSubset reports whether the options narrow the archive to a selection
// rather than the whole account. A selection is a valid Memos export, but it
// leaves out derived sections such as the memory bundle, which describe every
// memo the user has.
func (o ExportOptions) SelectsSubset() bool {
	return len(o.MemoUIDs) > 0 || o.Filter != ""
}

// Generator names the software that wrote the archive.
type Generator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Scope says whose memos the archive holds.
type Scope struct {
	Kind string `json:"kind"`
	// User is the account whose memos the archive holds. It is set for both a
	// whole-account archive and a selection, because an importer needs to know
	// whose archive it is restoring.
	User      *ScopeUser      `json:"user,omitempty"`
	Selection *ScopeSelection `json:"selection,omitempty"`
}

// ScopeSelection describes how a SELECTION archive was narrowed. It is
// informational: the memos themselves are the authority, and an older reader
// that does not know the member imports them all.
type ScopeSelection struct {
	// Filter is the expression the writer used, when it selected by filter.
	Filter string `json:"filter,omitempty"`
	// Memos is the number of memo records selected. Because counts is
	// optional, this makes the partial nature visible on its own.
	Memos int `json:"memos"`
}

// ScopeUser identifies the exporting user.
type ScopeUser struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName,omitempty"`
}

// Counts lets readers detect truncation and report progress.
type Counts struct {
	Memos          int `json:"memos"`
	Attachments    int `json:"attachments"`
	Tasks          int `json:"tasks,omitempty"`
	CalendarEvents int `json:"calendarEvents,omitempty"`
}

// Task is the record stored at tasks/<uid>.json.
type Task struct {
	UID           string   `json:"uid"`
	Creator       string   `json:"creator"`
	Title         string   `json:"title"`
	Description   string   `json:"description,omitempty"`
	Status        string   `json:"status"`
	Priority      string   `json:"priority"`
	DueTime       string   `json:"dueTime,omitempty"`
	CompletedTime string   `json:"completedTime,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	CreateTime    string   `json:"createTime"`
	UpdateTime    string   `json:"updateTime"`
}

// CalendarEvent is the record stored at calendar-events/<uid>.json.
type CalendarEvent struct {
	UID         string `json:"uid"`
	Creator     string `json:"creator"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Location    string `json:"location,omitempty"`
	StartTime   string `json:"startTime"`
	EndTime     string `json:"endTime"`
	AllDay      bool   `json:"allDay,omitempty"`
	Color       string `json:"color,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
	CreateTime  string `json:"createTime"`
	UpdateTime  string `json:"updateTime"`
}

// Memo is the record stored at memos/<uid>.json.
type Memo struct {
	UID         string       `json:"uid"`
	Creator     string       `json:"creator"`
	CreateTime  string       `json:"createTime"`
	UpdateTime  string       `json:"updateTime"`
	State       string       `json:"state"`
	Visibility  string       `json:"visibility"`
	Pinned      bool         `json:"pinned"`
	ContentPath string       `json:"contentPath"`
	Tags        []string     `json:"tags,omitempty"`
	Location    *Location    `json:"location,omitempty"`
	Space       *Space       `json:"space,omitempty"`
	Parent      string       `json:"parent,omitempty"`
	Relations   []Relation   `json:"relations,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`
}

// Location mirrors the public API Location message.
type Location struct {
	Placeholder string  `json:"placeholder,omitempty"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
}

// Space names the Space a memo was placed in.
type Space struct {
	UID   string `json:"uid"`
	Title string `json:"title,omitempty"`
}

// Relation is an outgoing REFERENCE relation.
type Relation struct {
	Type string `json:"type"`
	Memo string `json:"memo"`
}

// Attachment is one entry of a memo record's attachments list.
type Attachment struct {
	UID          string `json:"uid"`
	Filename     string `json:"filename"`
	Type         string `json:"type"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256,omitempty"`
	Path         string `json:"path,omitempty"`
	ExternalLink string `json:"externalLink,omitempty"`
	CreateTime   string `json:"createTime"`
	// MediaMetadata is the public API MediaMetadata message in its proto3
	// JSON mapping. It is carried verbatim so this package needs no proto
	// dependency.
	MediaMetadata json.RawMessage `json:"mediaMetadata,omitempty"`
}

// Reaction mirrors the public API Reaction message with a username creator.
type Reaction struct {
	ReactionType string `json:"reactionType"`
	Creator      string `json:"creator"`
	CreateTime   string `json:"createTime,omitempty"`
}

// FormatTime renders a Unix timestamp as the archive's RFC 3339 UTC form.
func FormatTime(unix int64) string {
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}

// ParseTime reads an archive timestamp. It accepts fractional seconds and any
// RFC 3339 offset, and returns the instant as Unix seconds.
func ParseTime(value string) (int64, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return 0, err
	}
	return parsed.Unix(), nil
}

// ContentPath is the entry name writers use for a memo's content.
func ContentPath(uid string) string {
	return MemosDir + uid + ".md"
}

// RecordPath is the entry name of a memo record.
func RecordPath(uid string) string {
	return MemosDir + uid + ".json"
}

// AttachmentPath is the entry name writers use for attachment bytes.
func AttachmentPath(uid, filename string) string {
	return AttachmentsDir + uid + "/" + SafeFilename(filename)
}

// TaskRecordPath is the entry name of a task record.
func TaskRecordPath(uid string) string {
	return TasksDir + uid + ".json"
}

// CalendarEventRecordPath is the entry name of a calendar event record.
func CalendarEventRecordPath(uid string) string {
	return CalendarEventsDir + uid + ".json"
}
