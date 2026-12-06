# How Seshat compares to Memos

Seshat is a fork of [Memos](https://github.com/usememos/memos). It keeps the
engine, data model and API vocabulary — a note is still a **memo**, the endpoint
is still `/api/memos`, and configuration still uses `MEMOS_*` — and adds a
product layer on top of it. This page is the short comparison; each section
links to the guide with the details.

Seshat is a **single-user notebook**: one owner account and one Home timeline.
There is no Explore feed, member list, invitation flow or audience picker. The
inherited space and identity-provider APIs remain in the engine for data
compatibility, but the interface does not expose them.

## At a glance

| Area | Upstream Memos | Seshat |
| --- | --- | --- |
| Workspace | Shared instance with users, Spaces and an Explore feed | Single-user notebook: one owner, one Home timeline, no member or audience management |
| Notes | Memos on a timeline | Memos on a timeline, plus tasks and calendar events stored as memos |
| Tasks | Not built in | A personal task list with due dates, priorities, status and tags |
| Calendar | A memo activity calendar | A separate events calendar with month, week and agenda views, all-day events, colours and time zones |
| Search | Memo search and filter expressions | One phrase, regex and expression search across memos, tasks and events, sortable by creation or last update |
| Memory | Not part of the core product | A separate, auditable memory database with sources, provenance, review, conflicts, cognition, audit and export |
| Dreaming | Not part of Memos | A scheduled reflection pass that proposes corrections, merges and missing connections for approval |
| Limits | A built-in memo-size cap | No built-in memo-size cap; only the upload cap remains, and the owner may still set a content limit |
| Export and import | Whole account archive | Whole account or a selected subset, optional attachment bytes, optional memory vectors and a portable memory bundle |
| API | Memos, attachments, spaces and users over REST, Connect and gRPC | The same canonical API plus tasks, calendar and memory services |
| MCP | Not exposed by the core app | `/mcp` with 57 tools, including 29 memory and dream tools; five core tools stay loaded and the rest use client-side tool search |
| Themes | Upstream Light and Dark palettes | Paper Terminal design with Seshat, Seshat Dark and Paper palettes |
| Interface | A conventional sidebar | A folding icon rail, Edit and Focus Mode on each memo card, a full-screen Mermaid viewer, and task and calendar sidebars |

The canonical data stays compatible in both directions. An existing Memos data
directory or archive can be opened by Seshat, and a Seshat archive without
derived data imports into upstream Memos.

## Notes, tasks and calendar

Tasks and calendar events are **ordinary memos** whose content starts with a
`Task:` or `Event:` block. The tasks and calendar tables are derived indexes
over those memos, not a second source of truth. That choice has visible
consequences:

- A task or event exports, imports, searches, tags and appears on the timeline
  like any other memo.
- The same record opens in an upstream Memos instance as a readable note,
  because it is just Markdown.
- Deleting either the memo or its derived task/event row deletes both.
- An older archive that still has `tasks/` or `calendar-events/` directories is
  imported by rendering the memo each record should have had.

The interface adds a Tasks page and a Calendar with month, week and agenda
views, each with its own sidebar panel. The memo composer can create a task or
event without leaving the draft. See [Filter expressions](usage/filter-expressions.md)
for searching the resulting records.

## Search

Quick Find opens one search across everything or narrows the collection you are
looking at. It has three modes:

- **Text** matches the whole query as one case-insensitive phrase.
- **Regex** matches a case-insensitive regular expression.
- **Expression** uses the server's CEL filter language.

The everything scope opens `/search` with one section each for memos, tasks and
calendar events. Memo hits are paged by the server; tasks and events are matched
locally against their full lists. The query and mode live in the URL, so a
search can be bookmarked or shared, and results can be ordered by creation or
last update.

On SQLite, `content.contains(...)` is served by an FTS5 trigram index instead of
a full table scan. The index is Unicode-folded, kept current by triggers, and
rebuilt on startup when it is missing or was written by another revision. Terms
shorter than three characters and terms containing a NUL keep the scan path.
MySQL and PostgreSQL use the scan path as well; the result set is the same on
every driver. See [Filter expressions](usage/filter-expressions.md#text).

## Memory

Memory is the fork's own layer. It never edits your notes: it projects memos,
tasks and calendar events into a separate `memory.db` beside the canonical
database, stores a sanitized copy for retrieval, and lets a configured model
propose derived facts, preferences and connections.

- **Sources** lists every projected record with its chunks, versions, detected
  sensitive fields, sanitized text for AI, exposure and pending work.
- **Memories** holds derived facts and preferences. Every model proposal waits
  for approval, and each memory keeps its version history and evidence.
- **Dreaming** proposes merges, updates and contradictions on a schedule.
- **Conflicts, Cognition and Audit** record disagreement, observations, mental
  models and every change.
- **Search** fuses exact, full-text and vector rankings; it stays useful in
  keyword-only mode when no embedding provider is configured.
- **Export & Import** writes a portable bundle of the derived layer. The account
  export carries it beside the canonical records.

Dreaming is a review pass, not an edit. It is inspired by Anthropic's description
of *dreaming* in
[The components of agent memory](https://www.anthropic.com/research/components-of-agent-memory):
an offline pass that revisits what an agent has written down, reconciles it and
proposes a cleaner memory. Seshat runs the pass on your schedule and waits for
your approval before changing anything.

Memory is also available over the API and MCP with its own scopes, so a token
can read memories without being able to write them. Read the
[Memory guide](memory.md), [Memory API](memory-api.md) and
[MCP guide](mcp.md).

## Interface and design

Seshat uses the **Paper Terminal** design language: paper on a desk, ink
hairlines, sharp corners and hard offset shadows. It ships with the **Seshat**
and **Seshat Dark** palettes plus **Paper**, a warm light appearance; a saved
upstream Light or Dark selection resolves to the matching Seshat palette. Fonts
are self-hosted, so a private instance loads no third-party font.

Smaller interface changes follow the same idea:

- The desktop sidebar folds to an icon rail.
- Edit and Focus Mode sit on the memo card.
- Mermaid diagrams open in a full-screen viewer.
- The first memo card is painted before the rest of the page.
- Search results can sort by last update.
- The Tasks and Calendar pages have their own sidebar panels.

## Performance and storage

Seshat spends its optimizations on large personal archives, not only on the
first page. The comparison is against the Memos baseline before these changes:

| Area | Upstream Memos | Seshat |
| --- | --- | --- |
| Content at rest | Plain SQLite text | An optional zstd envelope for bodies of 256 B or more when it saves at least 16 B; short or incompressible bodies stay plain |
| Storage maintenance | No compression backfill or compact command | `memos db compact` backfills or decompresses content, checkpoints the WAL, refreshes the planner and vacuums the file |
| Content search | A scan for `content.contains(...)` | An SQLite FTS5 trigram index kept current by triggers; terms under three characters still scan |
| Deep pages | Offset pages | A keyset cursor for time-ordered memo lists; older offset tokens are still accepted |
| List responses | The server always computes a Markdown snippet | `X-Memos-Include-Snippets: false` skips the parse when the client renders full content |
| Timeline queries | A scan plus a temporary B-tree | Covering indexes for creation and last-update order, globally and per creator |
| Sidebar statistics | Pages through memos to count them | One aggregate query; on 30,000 memos, about 770 ms became about 160 ms |
| Activity calendar | Two timestamp lists per memo | Per-day counts; on 50,000 memos, about 782 KB became about 3.2 KB (741 B compressed instead of 223 KB) |
| HTTP responses | Uncompressed JSON | Pooled gzip at BestSpeed above 512 B; a 50,000-memo stats response fell from about 2.3 MB to about 320 KB |
| Frontend assets | gzip on the first request | Brotli precompressed at build time with a gzip fallback; initial assets fell from about 538 KB to 456 KB |
| Initial bundle | Settings, composer and memo-view code in the shared shell | Route and lazy chunks for settings, the composer, the memo sidebar, the emoji catalog and relative-time formatting; the MemoView chunk fell from 234 KB to 59 KB, the composer is 21 KB lighter, the settings entry chunk is about a third smaller, and the custom relative-time element was replaced by Intl (7 KB) |
| First paint | The memo list is committed in one render | The first memo paints, then the rest on the next frame; 152 ms became 107 ms after first contentful paint, and long tasks fell from 633 ms to 542 ms |
| Live updates | Refetch on every change event | Bursts collapse into one refetch round per client every 200 ms |
| Export size | Whole-archive export | A selected subset, attachment-free exports, best-level deflate, and memory vectors are opt-in |

Compression and the FTS5 index are SQLite features. MySQL and PostgreSQL keep
plain memo text and the scan path for content search, and all three drivers
support the same API and keyset behavior. The figures above come from the
fork's benchmark notes and vary with data and hardware.

See [Storage and export size](deploy.md#storage-and-export-size) for the
operational details.

## Export, backup and migration

The account archive keeps the normal `memos/` and `attachments/` layout. On top
of the upstream export route, Seshat adds:

| Option | Effect |
| --- | --- |
| `ids=<uid>,<uid>` | Export only those memos |
| `filter=<expression>` | Export the memos matching a memo-list expression |
| `attachments=0` | Write records without attachment bytes |
| `vectors=1` | Include rebuildable memory vectors in the memory bundle |

A selected archive is partial by design: it carries no memory bundle, because
the bundle is derived from the whole account. It still imports into upstream
Memos. A whole-account archive carries the canonical records **and** the memory
bundle; upstream readers ignore the members they do not know.

Back up `memory.db` and `memory.db.key` with `memos_prod.db`. Derived memories
are rebuildable from the canonical records, but an unexported proposed memory or
dream is not. See [Data and backup](deploy.md#data-directory) and
[the archive format](design/memos-export-format.md).

## API, MCP and automation

Every screen is an API call, as in Memos. The shared Connect, gRPC and REST
surface is unchanged, including resource names, pagination fields and the CEL
filter language. Seshat adds:

- Memory services and scoped personal access tokens (`memory:read`,
  `memory:write`, `memory:reflect`, `dream:read`, `dream:approve`).
- Task and calendar RPCs.
- An MCP server that exposes memos, attachments, tasks, calendar and memory
  tools. A current build lists 57 tools, including 29 memory and dream tools;
  the inherited space and identity tools are not in the MCP catalog.

The [API guide](api.md) and [MCP guide](mcp.md) are the entry points.

## Compatibility and caveats

What stays the same:

- The Go module path, `/api/memos`, `MEMOS_*` environment variables, data
  directory and canonical database schema keep their Memos names.
- Memos, attachments, comments, reactions, webhooks, personal access tokens and
  the CEL filter language work as before. The inherited space and
  identity-provider APIs remain for compatibility, but the interface is a
  single-user notebook.
- Whole-account archives use the documented Memos export format; the memory
  bundle is additive, and readers ignore what they do not recognize.
- A database migrated by Seshat still serves the upstream API surface.

What differs:

- **SQLite memo bodies may be compressed.** Expand them with
  `memos db compact --data <dir> --decompress` before moving a data directory to
  an upstream Memos build or an older Seshat release. Exports are always plain
  Markdown and need no conversion.
- **The FTS5 index is SQLite-only.** On MySQL and PostgreSQL, `content.contains`
  still scans decoded content. Results are identical; only the query plan
  differs.
- **Memo page tokens are opaque.** New tokens use a keyset cursor; tokens issued
  by an older server are still accepted. Do not decode, edit or construct them.
- **A selected export is partial.** It contains only the chosen memos and no
  derived memory. Use a whole-account export when you need everything.
- **The memory layer is not read by upstream Memos.** Upstream sees the
  canonical records and ignores the memory database and bundle.
- **The earlier in-app AI features are gone.** Tag suggestions and audio
  transcription were removed; agents use the API and MCP, and derived knowledge
  belongs to Memory.

Moving in either direction is a data operation, not a rewrite: point the binary
at the existing data directory, or import a whole-account archive, then run the
migrations for that release. Coming from a release before v0.31.0, run upstream
v0.31.0 once first; see [Upgrades](deploy.md#upgrades).
