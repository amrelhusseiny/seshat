package memoexport

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pkg/errors"
)

// Warning records a recoverable deviation found while reading a record. The
// reader applies the documented fallback and continues.
type Warning struct {
	UID     string
	Message string
}

func (w Warning) String() string {
	if w.UID == "" {
		return w.Message
	}
	return w.UID + ": " + w.Message
}

var (
	knownStates       = map[string]struct{}{"NORMAL": {}, "ARCHIVED": {}}
	knownVisibilities = map[string]struct{}{"PRIVATE": {}, "PROTECTED": {}, "PUBLIC": {}, "SPACE": {}}
	knownTaskStatuses = map[string]struct{}{"TODO": {}, "IN_PROGRESS": {}, "DONE": {}, "CANCELED": {}}
	knownPriorities   = map[string]struct{}{"NONE": {}, "LOW": {}, "MEDIUM": {}, "HIGH": {}, "URGENT": {}}
)

// parseFormatVersion splits MAJOR.MINOR.
func parseFormatVersion(version string) (int, int, error) {
	major, minor, ok := strings.Cut(version, ".")
	if !ok {
		return 0, 0, errors.Errorf("formatVersion %q is not MAJOR.MINOR", version)
	}
	majorNumber, err := strconv.Atoi(major)
	if err != nil || majorNumber < 0 {
		return 0, 0, errors.Errorf("formatVersion %q has an invalid major version", version)
	}
	minorNumber, err := strconv.Atoi(minor)
	if err != nil || minorNumber < 0 {
		return 0, 0, errors.Errorf("formatVersion %q has an invalid minor version", version)
	}
	return majorNumber, minorNumber, nil
}

func validateManifest(manifest *Manifest) error {
	if manifest.Format != Format && manifest.Format != legacyFormat {
		return errors.Errorf("format %q is not %q", manifest.Format, Format)
	}
	major, _, err := parseFormatVersion(manifest.FormatVersion)
	if err != nil {
		return err
	}
	if major != FormatMajor {
		return errors.Errorf("format version %s is not supported by this reader (supports %d.x)", manifest.FormatVersion, FormatMajor)
	}
	if manifest.Generator.Name == "" || manifest.Generator.Version == "" {
		return errors.New("generator name and version are required")
	}
	if _, err := ParseTime(manifest.ExportTime); err != nil {
		return errors.Wrap(err, "exportTime is invalid")
	}
	if manifest.Scope.Kind == "" {
		return errors.New("scope.kind is required")
	}
	if manifest.Scope.Kind == ScopeKindUser && (manifest.Scope.User == nil || manifest.Scope.User.Username == "") {
		return errors.New("scope.user.username is required for a USER archive")
	}
	if manifest.Scope.Kind == ScopeKindSelection {
		if manifest.Scope.User == nil || manifest.Scope.User.Username == "" {
			return errors.New("scope.user.username is required for a SELECTION archive")
		}
		if manifest.Scope.Selection != nil && manifest.Scope.Selection.Memos < 0 {
			return errors.New("scope.selection.memos must not be negative")
		}
	}
	if manifest.Counts != nil && (manifest.Counts.Memos < 0 || manifest.Counts.Attachments < 0 ||
		manifest.Counts.Tasks < 0 || manifest.Counts.CalendarEvents < 0) {
		return errors.New("counts must not be negative")
	}
	return nil
}

// validateMemo checks the hard rules of a memo record and applies the
// documented fallbacks for soft ones, returning a warning for each fallback.
func validateMemo(memo *Memo) ([]Warning, error) {
	if err := ValidateUID(memo.UID); err != nil {
		return nil, err
	}
	fail := func(format string, args ...any) error {
		return errors.Errorf("memo %s: %s", memo.UID, fmt.Sprintf(format, args...))
	}
	if memo.Creator == "" {
		return nil, fail("creator is required")
	}
	if _, err := ParseTime(memo.CreateTime); err != nil {
		return nil, fail("createTime is invalid: %v", err)
	}
	if _, err := ParseTime(memo.UpdateTime); err != nil {
		return nil, fail("updateTime is invalid: %v", err)
	}
	if memo.ContentPath == "" {
		return nil, fail("contentPath is required")
	}
	if err := ValidateEntryName(memo.ContentPath); err != nil {
		return nil, fail("contentPath: %v", err)
	}
	if memo.Parent != "" {
		if err := ValidateUID(memo.Parent); err != nil {
			return nil, fail("parent: %v", err)
		}
		if memo.Parent == memo.UID {
			return nil, fail("parent must not be the memo itself")
		}
	}
	if memo.Space != nil {
		if err := ValidateUID(memo.Space.UID); err != nil {
			return nil, fail("space: %v", err)
		}
	}
	if memo.Location != nil {
		if memo.Location.Latitude < -90 || memo.Location.Latitude > 90 || memo.Location.Longitude < -180 || memo.Location.Longitude > 180 {
			return nil, fail("location is out of range")
		}
	}

	var warnings []Warning
	if _, ok := knownStates[memo.State]; !ok {
		warnings = append(warnings, Warning{UID: memo.UID, Message: fmt.Sprintf("unknown state %q, using NORMAL", memo.State)})
		memo.State = "NORMAL"
	}
	if _, ok := knownVisibilities[memo.Visibility]; !ok {
		warnings = append(warnings, Warning{UID: memo.UID, Message: fmt.Sprintf("unknown visibility %q, using PRIVATE", memo.Visibility)})
		memo.Visibility = "PRIVATE"
	}

	relations := memo.Relations[:0]
	for _, relation := range memo.Relations {
		if relation.Type != RelationReference {
			warnings = append(warnings, Warning{UID: memo.UID, Message: fmt.Sprintf("unknown relation type %q, skipping relation", relation.Type)})
			continue
		}
		if err := ValidateUID(relation.Memo); err != nil {
			return nil, fail("relation: %v", err)
		}
		relations = append(relations, relation)
	}
	memo.Relations = relations

	seenAttachmentUIDs := make(map[string]struct{}, len(memo.Attachments))
	for index := range memo.Attachments {
		attachment := &memo.Attachments[index]
		if err := ValidateUID(attachment.UID); err != nil {
			return nil, fail("attachment: %v", err)
		}
		if _, dup := seenAttachmentUIDs[attachment.UID]; dup {
			return nil, fail("attachment %s is listed twice", attachment.UID)
		}
		seenAttachmentUIDs[attachment.UID] = struct{}{}
		if attachment.Filename == "" {
			return nil, fail("attachment %s: filename is required", attachment.UID)
		}
		if !mediaTypePattern.MatchString(attachment.Type) {
			return nil, fail("attachment %s: type %q is not a media type", attachment.UID, attachment.Type)
		}
		if attachment.Size < 0 {
			return nil, fail("attachment %s: size must not be negative", attachment.UID)
		}
		if _, err := ParseTime(attachment.CreateTime); err != nil {
			return nil, fail("attachment %s: createTime is invalid: %v", attachment.UID, err)
		}
		switch {
		case attachment.Path != "" && attachment.ExternalLink != "":
			return nil, fail("attachment %s: path and externalLink are mutually exclusive", attachment.UID)
		case attachment.Path != "":
			if err := ValidateEntryName(attachment.Path); err != nil {
				return nil, fail("attachment %s: path: %v", attachment.UID, err)
			}
			if !strings.HasPrefix(attachment.Path, AttachmentsDir) {
				return nil, fail("attachment %s: path must be under %s", attachment.UID, AttachmentsDir)
			}
			if !sha256Pattern.MatchString(attachment.SHA256) {
				return nil, fail("attachment %s: sha256 is required with path", attachment.UID)
			}
		case attachment.ExternalLink != "":
		default:
			return nil, fail("attachment %s: one of path or externalLink is required", attachment.UID)
		}
	}
	for _, reaction := range memo.Reactions {
		if reaction.ReactionType == "" || reaction.Creator == "" {
			return nil, fail("reaction requires reactionType and creator")
		}
	}
	return warnings, nil
}

// validateTask checks a task record written by this package.
func validateTask(task *Task) error {
	_, err := checkTask(task)
	return err
}

// checkTask checks the hard rules of a task record and applies the documented
// fallbacks for soft ones.
func checkTask(task *Task) ([]Warning, error) {
	if err := ValidateUID(task.UID); err != nil {
		return nil, err
	}
	fail := func(format string, args ...any) error {
		return errors.Errorf("task %s: %s", task.UID, fmt.Sprintf(format, args...))
	}
	if task.Creator == "" {
		return nil, fail("creator is required")
	}
	if strings.TrimSpace(task.Title) == "" {
		return nil, fail("title is required")
	}
	if utf8.RuneCountInString(task.Title) > 500 {
		return nil, fail("title is longer than 500 characters")
	}
	if _, err := ParseTime(task.CreateTime); err != nil {
		return nil, fail("createTime is invalid: %v", err)
	}
	if _, err := ParseTime(task.UpdateTime); err != nil {
		return nil, fail("updateTime is invalid: %v", err)
	}
	if task.DueTime != "" {
		if _, err := ParseTime(task.DueTime); err != nil {
			return nil, fail("dueTime is invalid: %v", err)
		}
	}
	if task.CompletedTime != "" {
		if _, err := ParseTime(task.CompletedTime); err != nil {
			return nil, fail("completedTime is invalid: %v", err)
		}
	}
	if len(task.Tags) > 50 {
		return nil, fail("more than 50 tags")
	}
	for _, tag := range task.Tags {
		if utf8.RuneCountInString(tag) > 64 {
			return nil, fail("tag %q is longer than 64 characters", tag)
		}
	}

	var warnings []Warning
	if _, ok := knownTaskStatuses[task.Status]; !ok {
		warnings = append(warnings, Warning{UID: task.UID, Message: fmt.Sprintf("unknown status %q, using TODO", task.Status)})
		task.Status = "TODO"
	}
	if _, ok := knownPriorities[task.Priority]; !ok {
		warnings = append(warnings, Warning{UID: task.UID, Message: fmt.Sprintf("unknown priority %q, using NONE", task.Priority)})
		task.Priority = "NONE"
	}
	if task.Status == "DONE" && task.CompletedTime == "" {
		warnings = append(warnings, Warning{UID: task.UID, Message: "DONE task has no completedTime"})
	}
	return warnings, nil
}

// validateCalendarEvent checks the hard rules of a calendar event record.
func validateCalendarEvent(event *CalendarEvent) error {
	fail := func(format string, args ...any) error {
		return errors.Errorf("calendar event %s: %s", event.UID, fmt.Sprintf(format, args...))
	}
	if err := ValidateUID(event.UID); err != nil {
		return err
	}
	if event.Creator == "" {
		return fail("creator is required")
	}
	if strings.TrimSpace(event.Title) == "" {
		return fail("title is required")
	}
	if utf8.RuneCountInString(event.Title) > 500 {
		return fail("title is longer than 500 characters")
	}
	start, err := ParseTime(event.StartTime)
	if err != nil {
		return fail("startTime is invalid: %v", err)
	}
	end, err := ParseTime(event.EndTime)
	if err != nil {
		return fail("endTime is invalid: %v", err)
	}
	if end < start {
		return fail("endTime is before startTime")
	}
	if _, err := ParseTime(event.CreateTime); err != nil {
		return fail("createTime is invalid: %v", err)
	}
	if _, err := ParseTime(event.UpdateTime); err != nil {
		return fail("updateTime is invalid: %v", err)
	}
	if event.Color != "" {
		color := strings.TrimSpace(event.Color)
		valid := len(color) == 4 || len(color) == 7
		if !strings.HasPrefix(color, "#") {
			valid = false
		}
		for _, r := range strings.TrimPrefix(color, "#") {
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				valid = false
				break
			}
		}
		if !valid {
			return fail("color %q is not #RGB or #RRGGBB", event.Color)
		}
	}
	return nil
}
