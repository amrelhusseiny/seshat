// Package personalrecord reads and writes a task or calendar event stored as an
// ordinary memo.
//
// A memo whose first non-blank line begins with "Task:" or "Event:" carries one
// personal record. The lines after that marker, up to the first blank line, are
// "Key: value" fields; everything after the blank line is the Markdown body.
// Tags are ordinary #tags on the marker line, so the memo payload keeps them
// and the tag tree, search and export need no special case.
//
// The format exists so a task or event survives a round trip through a plain
// Memos instance, which has no task or calendar concept: it is exported as a
// memo, reads as a memo, and is picked up again when the memo comes back.
//
//	Task: Ship the tasks API #api
//	Due: 2026-11-28T12:00:00Z
//	Priority: high
//	Status: todo
//
//	Pagination, tag filter, and tests.
//
//	Event: Design review
//	Start: 2026-11-24T13:00:00Z
//	End: 2026-11-24T14:00:00Z
//	Location: Zoom
//	Color: 4f46e5
//	Timezone: Europe/Berlin
//
//	Walk through the month view.
//
// Times are written in UTC so an instant survives a change of viewer zone.
// Readers also accept a bare local time ("2026-11-28 12:00" or "2026-11-28"),
// which they resolve in the server's local zone, so the format stays writable
// by hand. Unknown fields are ignored, which leaves room to add fields without
// breaking older readers.
package personalrecord
