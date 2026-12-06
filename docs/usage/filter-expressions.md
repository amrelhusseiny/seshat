# Filter expressions

Quick Find's **Expression** mode, memo list filters and saved views use the
server's CEL filter language. An expression is evaluated against each memo and
returns true or false; only matching memos are returned.

The reference implementation, including every operator the renderer supports,
is in [`filter/README.md`](../../filter/README.md). This page covers the fields and
the expressions people actually write.

## Fields

| Field | Type | Examples |
| --- | --- | --- |
| `content` | string | `content.contains("roadmap")` |
| `name` | string | `name == "memos/abc123"` |
| `creator` | string | `creator == "users/demo"` |
| `creator_id` | int | `creator_id == 1` |
| `created_ts` | timestamp | `created_ts >= now - duration("168h")` |
| `updated_ts` | timestamp | `updated_ts < timestamp("2026-01-01T00:00:00Z")` |
| `pinned` | bool | `pinned` |
| `visibility` | string | `visibility == "PUBLIC"` |
| `space` | string or null | `space == null` (the normal state in a single-user notebook) |
| `parent` | string or null | `parent == null` (top-level memos) |
| `tags` | string list | `"work" in tags`, `tags.exists(t, t == "docs")` |
| `tag` | string | `tag == "work"` (same as `"work" in tags`) |
| `has_task_list` | bool | `has_task_list` |
| `has_incomplete_tasks` | bool | `has_incomplete_tasks` |
| `has_link` | bool | `has_link` |
| `has_code` | bool | `has_code` |
| `has_location` | bool | `has_location` |
| `has_attachments` | bool | `has_attachments` |
| `has_image` | bool | `has_image` |
| `now` | timestamp | `created_ts.getMonth() == now.getMonth()` |

The interface no longer exposes creator or Space filters, because there is one
owner and one notebook. `creator` and `space` remain in the expression language
for API compatibility; `creator` is always the owner and `space` is normally
null.

Fields named `has_*` are true when the memo has that property. A false flag is
just the negation: `!has_link` or `has_link == false`.

## Common expressions

```cel
"work" in tags && !has_incomplete_tasks
tags.exists(t, t == "docs" || t == "design")
content.contains("release") && visibility == "PRIVATE"
created_ts >= now - duration("24h")
pinned && parent == null
```

Combine terms with `&&`, `||`, `!` and parentheses:

```cel
("work" in tags || "planning" in tags) && has_incomplete_tasks
```

## Tags

Tags are stored as a set, so membership is the usual check:

```cel
"work" in tags
tags.exists(t, t.startsWith("project/"))
tags.all(t, t != "archive")
size(tags) > 2
```

`sets.contains`, `sets.intersects` and `sets.equivalent` are also available:

```cel
sets.contains(tags, ["work", "planning"])
sets.intersects(tags, ["work", "personal"])
sets.equivalent(tags, ["work", "planning"])
```

Matching is case-sensitive and does not normalize Unicode.

## Text

`content` supports case-insensitive helpers:

```cel
content.contains("meeting notes")
content.startsWith("TODO")
content.endsWith("?")
content.matches("sprint\\s+\\d+")
```

`contains`, `startsWith` and `endsWith` treat `%`, `_` and `\` literally.
`matches` uses a regular expression. Patterns are validated as RE2 when the
filter is compiled, but the database engine evaluates the pattern: SQLite uses
Go's regexp, PostgreSQL uses POSIX ERE, and MySQL uses ICU. Portable patterns
are the safe choice.

On SQLite, `content.contains(...)` is served by an FTS5 trigram index rather than
a table scan. The index stores Unicode-folded text and is kept current by
triggers, so edits and deletes are visible immediately. A term needs at least
three characters to use the index; shorter terms and terms containing a NUL fall
back to the scan path. MySQL and PostgreSQL always use the scan path. The
matching rules and results are the same on every driver; only the query plan
differs. The index is built once on startup when it is missing or outdated; see
[Deploy → Search index](../deploy.md#search-index).

## Time

`created_ts`, `updated_ts` and `now` are timestamps. Use `duration()` for
relative windows and `timestamp()` for a fixed instant:

```cel
created_ts >= now - duration("168h")
created_ts < timestamp("2026-01-01T00:00:00Z")
updated_ts.getFullYear() == now.getFullYear()
created_ts.getMonth() == now.getMonth() && created_ts.getDate() == now.getDate()
```

Date accessors: `getFullYear`, `getMonth`, `getDate`, `getDayOfMonth`,
`getDayOfWeek`, `getDayOfYear`, `getHours`, `getMinutes`, `getSeconds`.
Months are 0-based and weekdays are 0-based with Sunday as 0. `now` is frozen
once per request, so an "on this day" view is consistent within a page.

## Limits

An expression is limited to 8 KiB. The server compiles it to SQL, so it can
only narrow the memos the account is already allowed to read; it cannot widen
visibility or reach records outside the owner's notebook.
