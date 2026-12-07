<h1 id="seshat">
  <img src="web/public/logo.svg" alt="" width="64" align="left" />
  &nbsp;Seshat
</h1>

### A self-hosted notebook for your memos, tasks and calendar — with a memory you can audit.

Seshat is an open-source, self-hosted, single-user note-taking app: a personal
timeline for everyday writing, with tasks and a calendar beside it, and a
long-term memory that derives facts and preferences from what you write — every
one of them traceable back to the memo, task or event it came from.

![The Seshat home timeline: calendar and views in the sidebar, memos in the centre](docs/assets/screenshots/home.png)

> **Seshat is a fork of [Memos](https://github.com/usememos/memos)**, which is
> MIT licensed. The engine, API, data directory and export format stay
> compatible with Memos, so existing installs and archives keep working. See
> [Credits](#credits).

## How Seshat differs from Memos

Seshat keeps the Memos engine and data model and adds a layer on top of it:

### Feature set

| Area | Upstream Memos | Seshat |
| --- | --- | --- |
| Workspace | A shared instance with users, Spaces and an Explore feed | A single-user notebook: one owner, one Home timeline, no member or audience management |
| Notes | Memos on a timeline | Memos, plus tasks and calendar events stored as ordinary memos |
| Tasks | Not built in | A personal task list with due dates, priorities, status and tags |
| Calendar | A memo activity calendar | A separate events calendar with month, week and agenda views, all-day events, colours and time zones |
| Search | Memo search and filter expressions | One phrase, regex and expression search across memos, tasks and events, sortable by creation or last update |
| Memory | Not part of the core product | A separate, auditable memory database with sources, provenance, review, conflicts, cognition, audit and export |
| Dreaming | Not part of Memos | A scheduled reflection pass that proposes corrections, merges and missing connections for your approval |
| Limits | A built-in memo-size cap | No built-in memo-size cap; only the upload cap remains, and the owner may still set a content limit |
| Export and import | Whole account archive | Whole account or a selected subset, optional attachment bytes, optional memory vectors and a portable memory bundle |
| API | Memos, attachments, spaces and users over REST, Connect and gRPC | The same canonical API plus tasks, calendar and memory services |
| MCP | Not exposed by the core app | `/mcp` with 57 tools, including 29 memory and dream tools; five core tools stay loaded and the rest use client-side tool search |
| Themes | Upstream Light and Dark | Paper Terminal design with Seshat, Seshat Dark and Paper palettes |
| Interface | A conventional sidebar | A folding icon rail, Edit and Focus Mode on each memo card, a full-screen Mermaid viewer, and task and calendar sidebars |

The interface also puts a task or an event in the same timeline as any other
note: both are ordinary memos in a documented `Task:` / `Event:` format, so
they export, import and open as a note anywhere, including on an upstream Memos
instance.

The canonical data stays compatible in both directions: an existing Memos data
directory or archive opens in Seshat, and a Seshat archive without derived data
imports into upstream Memos. Read
**[How Seshat compares to Memos](docs/seshat-vs-memos.md)** for the detailed
list and the compatibility caveats.

### What makes it faster

Seshat spends its optimizations on large personal archives, not only on the
first page:

| Area | Upstream Memos | Seshat |
| --- | --- | --- |
| Content at rest | Plain SQLite text | Optional zstd envelope for bodies of 256 B or more when it saves at least 16 B; short or incompressible bodies stay plain |
| Storage maintenance | No compression backfill or compact command | `memos db compact` backfills or decompresses content, checkpoints the WAL, refreshes the planner and vacuums the file |
| Content search | A scan for `content.contains(...)` | SQLite FTS5 trigram index kept current by triggers; terms under three characters still scan |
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

Compression and the FTS5 index are SQLite-only. MySQL and PostgreSQL keep plain
text and the scan path; the API and keyset behaviour are the same on all three.
The figures above come from the fork's benchmark notes and vary with data and
hardware.

- **Everyday writing.** A single sentence can be a whole memo, or you can take
  your time with a longer entry, using Markdown to give your words structure.
- **A personal timeline.** Each memo stays with the day you wrote it. Tags
  connect related thoughts across those days.
- **Tasks and a calendar.** Track what is left to do and see the month, week or
  agenda, next to the notes they belong to. A task or an event is a memo in a
  documented `Task:` / `Event:` format, so it exports, imports and opens as a
  note anywhere, including on an upstream Memos instance.
- **One search, three places.** A sentence or a regular expression across
  memos, tasks and calendar events, from a single field.
- **Memory, on your terms.** Seshat indexes your own records into a separate
  database, shows you exactly what it stored, and lets you exclude any memo,
  approve or reject every proposal, and export the whole layer or delete it and
  rebuild it from your records.
- **Your own data.** The notebook lives on your own server. The owner can export
  the account archive as one ZIP, and the memory layer as a portable bundle.

| Tasks | Calendar |
| --- | --- |
| ![Task list with due dates, priorities and completion state](docs/assets/screenshots/tasks.png) | ![Month view with events, all-day entries and the agenda](docs/assets/screenshots/calendar.png) |

| Unified search | Memory |
| --- | --- |
| ![One search across memos, tasks and calendar events](docs/assets/screenshots/search.png) | ![The Memory overview: sources, memories, vectors and pending jobs](docs/assets/screenshots/memory-overview.png) |

## Search

The search pill in the sidebar opens Quick Find. Type a query and press Enter;
the **Everything** scope opens `/search` with one section each for memos, tasks
and calendar events. **This view** keeps the old behaviour and narrows the
collection you are looking at instead.

- **Text** matches the whole query as a single phrase, ignoring case. `the
  calendar now has` finds that sentence, not every memo containing either word.
- **Regex** matches a case-insensitive regular expression, so `sprint\s+\d+`
  finds "sprint 12". A leading `(?i)` is implied.
- **Expression** is the server's filter language, for queries a pattern cannot
  write. It stays inside the collection you are looking at, since it filters on
  more than text.

Memos are matched by the server, page by page; tasks and events are matched
locally against their full lists. A memo hit opens the memo, and a task or
event hit opens its editor without leaving the results. The query and mode live
in the URL (`/search?q=…&mode=regex`), so a search can be bookmarked or shared.

## Memory

Memory is this fork's own layer. It never edits your notes: it projects them —
memos, tasks and calendar events — into a separate `memory.db` next to the Memos
database, stores a sanitized copy for retrieval, and lets a model propose derived
facts, preferences and connections.

Everything the model writes waits for you:

- **Sources** lists every projected memo, task and event with what memory holds
  for it: chunk count, versions, detected sensitive fields, the exact sanitized
  text stored for AI, and whether a provider has seen it. Each source can be
  excluded, which purges its stored text immediately.
- **Memories** holds the derived facts and preferences. Each one shows its
  status, kind, space, version history and the evidence it rests on. Nothing a
  model proposes becomes active without approval.
- **Dreaming** looks for merges, updates and contradictions across memories and
  proposes them for review. It follows a schedule you set, and a proposal is
  only a suggestion until you approve it.
- **Conflicts, Cognition and Audit** record where derived claims disagree, what
  observations and mental models were formed, and who changed what, through
  which interface.
- **Export & Import** writes a portable bundle of the derived layer; the account
  archive from **Settings → Export memos** carries it alongside the canonical
  records as one ZIP.

| Memory search | Sources and what is stored for AI |
| --- | --- |
| ![Hybrid memory search with match reasons](docs/assets/screenshots/memory-search.png) | ![Source inspection with chunks, detections and exposure](docs/assets/screenshots/memory-source-detail.png) |

| Per-memo controls | Export and import |
| --- | --- |
| ![Memory settings for a single memo: include in memory and allow dreaming](docs/assets/screenshots/memo-memory-controls.png) | ![Portable memory bundle with restore modes](docs/assets/screenshots/memory-portability.png) |

Dreaming is deliberately a review, not an edit. Seshat's version is inspired by
Anthropic's description of *dreaming* in
[The components of agent memory](https://www.anthropic.com/research/components-of-agent-memory):
an offline pass that revisits what an agent has written down, reconciles it and
proposes a cleaner memory. In Seshat the pass follows the schedule you set in
**Memory → Settings**, and every result waits for your approval.

Memory runs without a model provider, but semantic retrieval and extraction
need one. Until the owner enables a provider, search is keyword-only and
the interface says so. Providers are configured in **Memory → Settings**;
credentials pasted there are encrypted at rest, never returned by the API and
never included in an export. Environment variables remain a fallback for
deployments that inject secrets.

Read the full guide: **[Memory](docs/memory.md)** ·
**[Memory API](docs/memory-api.md)**.

## Quick start

This checkout is built from source. Release images are published only from
release tags (`YY.MM.N` or `YY.MM.N-rc.K`); the canary image workflow runs only
when dispatched by hand, so there is no prebuilt image for a development
checkout.
The Go binary embeds the SPA at compile time, so build the frontend **before**
the binary or the image — otherwise the embedded frontend is the placeholder
page.

### Docker

```bash
# 1. Build the SPA into server/frontend/dist, where go:embed picks it up.
cd web && pnpm install && pnpm release && cd ..

# 2. Build the image. VERSION is a required build arg; COMMIT is optional.
docker build -t seshat \
  -f scripts/Dockerfile \
  --build-arg VERSION="$(bash scripts/release_version.sh development-version)" \
  --build-arg COMMIT="$(git rev-parse HEAD)" .

# 3. Run it.
docker run -d \
  --name seshat \
  -p 5230:5230 \
  -v ~/.memos:/var/opt/memos \
  seshat
```

Open http://localhost:5230 and create the owner account: Seshat is a single-user
notebook, so this is the only account. Everything it keeps is in `~/.memos`, so
back up that one folder.

### From source

Requires Go 1.27 and Node 24 with pnpm 11.

```bash
cd web && pnpm install && pnpm release && cd ..
go build -o seshat ./cmd/memos
./seshat --port 8081 --data ~/.seshat
```

Open http://localhost:8081. `go build` embeds the commit metadata; `go run`
needs `-buildvcs=true` to do the same.

### Development

Run the API and Vite side by side; Vite proxies `/api` to the backend.

```bash
# terminal 1
go run -buildvcs=true ./cmd/memos --port 8081 --data ./.devdata

# terminal 2
cd web && pnpm install && pnpm dev
```

Open http://localhost:3001. Details, tests and release steps are in
[docs/development.md](docs/development.md).

## Configuration

Flags map to `MEMOS_*` environment variables with dashes replaced by
underscores, so `--log-level` is `MEMOS_LOG_LEVEL`.

| Flag | Environment | Default | Meaning |
| --- | --- | --- | --- |
| `--port` | `MEMOS_PORT` | `8081` | HTTP port |
| `--data` | `MEMOS_DATA` | `/var/opt/memos` if writable, else the working directory | Data directory |
| `--driver` | `MEMOS_DRIVER` | `sqlite` | `sqlite`, `mysql` or `postgres` |
| `--dsn` | `MEMOS_DSN` | `<data>/memos_prod.db` | Database source name |
| `--demo` | `MEMOS_DEMO` | `false` | Demo mode; uses `memos_demo.db` and a fixed secret |
| `--instance-url` | `MEMOS_INSTANCE_URL` | empty | Canonical external URL, used in links and MCP origin checks |
| `--log-level` | `MEMOS_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `--rate-limit` | `MEMOS_RATE_LIMIT` | `true` | Request rate limiting |
| `--memo-content-compression` | `MEMOS_MEMO_CONTENT_COMPRESSION` | `true` | Store SQLite memo content compressed at rest; reads and exports see plain text |
| `--backup-before-migrate` | `MEMOS_BACKUP_BEFORE_MIGRATE` | `true` | Snapshot SQLite databases before a schema migration |
| `--backup-dir` | `MEMOS_BACKUP_DIR` | `<data>/backups` | Where pre-migration and manual snapshots are written |
| `--backup-retention` | `MEMOS_BACKUP_RETENTION` | `3` | Number of automatic snapshots to keep |

AI provider credentials can be managed entirely in **Memory → Settings**. A key
pasted there is encrypted with a key file beside the memory database
(`memory.db.key`); it is never returned by the API and never leaves in an
export. The environment variables `MEMORY_EMBEDDING_API_KEY`,
`MEMORY_EXTRACTION_API_KEY` and `MEMORY_DREAM_API_KEY` remain supported as a
fallback when no key is saved in the interface. The optional Hindsight engine is
selected separately with `MEMOS_MEMORY_ENGINE=hindsight` and its own
`HINDSIGHT_*` variables; see
[Memory → External engine](docs/memory.md#external-memory-engine-optional).

## Data and backup

The data directory holds the canonical Memos database and the derived memory
database:

| File | Contents | Recoverable |
| --- | --- | --- |
| `memos_prod.db` | Memos, the owner account, tasks, events and settings | Back this up |
| `memory.db` | Projections, derived memories, dreams, audit trail | Rebuilt from sources, or restored from a bundle |
| `memory.db.key` | Encrypts provider keys saved in the interface | Re-enter the keys if lost |
| `assets/` | Locally stored attachment files | Back this up when `STORAGE` uses local storage |

Instances created before the storage default changed store attachment bytes in
`memos_prod.db`; new installations use local storage under `assets/`. Either
way, copy the whole data directory. If the instance uses external object
storage, back that bucket up separately. If `--dsn` points outside `--data`,
that database file is not in the directory copy.

Back up `memory.db.key` with the same care as the databases: without it, keys
saved in **Memory → Settings** must be entered again. It is not in the database,
so a copied or exported `memory.db` alone cannot disclose them.

Stop the server, copy the directory, and you have a complete backup. For a
running instance, `memos db backup --data <dir>` writes a consistent snapshot of
both SQLite databases, the key and local attachments to
`<data>/backups/manual-<timestamp>`. Restore it with the server stopped:

```sh
memos db restore --data <dir> --from <data>/backups/manual-<timestamp>
```

Existing files are moved to `backups/pre-restore-<timestamp>` rather than
deleted, and restore refuses while the server lock at `<data>/.memos.lock` is
held. While the server runs, the owner can also use **Settings → Export
memos** for a consistent account archive: it carries the canonical records
**and** the portable memory bundle, so an import can restore both. To export
only some memos, add `?ids=<uid>,<uid>` or a memo-list `?filter=...` expression;
the archive keeps the normal layout and imports into upstream Memos, but carries
no derived memory bundle.
Memory → **Export & Import** writes the derived layer alone, with two restore
modes: derived memories without vectors, or everything including vectors. The
account archive adds a third choice, which restores memos only and skips memory.

On SQLite, memo bodies are compressed at rest by default. The API, search and
every export still see the original Markdown, and an archive imports into
upstream Memos unchanged. Existing rows are compacted with
`memos db compact --data <dir>` while the server is stopped; `--decompress`
expands them again before a downgrade. Export with `?attachments=0` for a
text-only archive, and leave out rebuildable vectors unless the destination uses
the same embedding provider. See
[Storage and export size](docs/deploy.md#storage-and-export-size).

## API and MCP

Every feature in the interface is an API call, and the memory layer is scoped
separately so a token can read memories without being able to write them.

- **[API guide](docs/memory-api.md)** — authenticate, create a scoped personal
  access token, and call the memory endpoints with `curl`.
- **[MCP guide](docs/mcp.md)** — point an MCP client at `/mcp` and give an agent
  the memory tools it needs.

```bash
# A token with read-only memory access
curl -s -X POST http://localhost:8081/api/users/demo/personalAccessTokens \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -H 'content-type: application/json' \
  -d '{"description":"read only","expiresInDays":30,"scopes":["memory:read"]}'
```

## Documentation

| Document | What it covers |
| --- | --- |
| [docs/README.md](docs/README.md) | Index of every guide |
| [Seshat vs Memos](docs/seshat-vs-memos.md) | What this fork adds over upstream, and what stays compatible |
| [Deploy](docs/deploy.md) | Docker, source builds, configuration, backups and upgrades |
| [API](docs/api.md) | HTTP authentication, tokens, errors and the endpoint index |
| [Filter expressions](docs/usage/filter-expressions.md) | Search and saved-view expressions |
| [Webhooks](docs/integrations/webhooks.md) | Events, payloads and signature verification |
| [Single sign-on](docs/integrations/sso.md) | An OAuth2 identity for the owner account, configured outside the interface |
| [Web Clipper](docs/integrations/web-clipper.md) | Installing and connecting the browser extension |
| [Memory](docs/memory.md) | The twelve tabs, privacy controls, providers, backup and restore |
| [Memory API](docs/memory-api.md) | REST endpoints, scoped tokens, verified examples |
| [MCP](docs/mcp.md) | Client setup, tool names, scopes and examples |
| [Development](docs/development.md) | Build, test, lint, regenerate protos, release |
| [Archive format](docs/design/memos-export-format.md) | The account ZIP, including the memory bundle |
| [Memory implementation](docs/design/memory-implementation-tracker.md) | Phase-by-phase record of the memory subsystem |

## Upgrading

Releases are tagged `YY.MM.N`, with release candidates as `YY.MM.N-rc.K` and no
`v` prefix. Coming from a release before v0.31.0, run
[v0.31.0](https://github.com/usememos/memos/releases/tag/v0.31.0) once first; see
the [upgrade requirements](store/migration/README.md).

The memory database migrates itself on startup and is separate from the Memos
schema. If `memory.db` cannot be opened or migrated, the server stops startup
with a clear error instead of serving a half-initialized memory layer; deleting
the file and restarting rebuilds it from your canonical data. Derived memories
and dreams are lost unless you exported a bundle first.

Before an upgrade, on SQLite:

1. Stop the server and run `memos db backup --data <dir>`.
2. Keep a copy of `<data>/memory.db.key` and, when using local storage,
   `<data>/assets/`.
3. Pin the image or binary to a version; `stable` moves.
4. Start the new version once and check `/healthz` before starting replicas.

Pre-migration snapshots are created automatically by default under
`<data>/backups` before a schema change. If the snapshot cannot be written,
startup stops instead of migrating without a rollback copy. A snapshot from a
release with content compression is not readable by an older binary until you
run `memos db compact --decompress`. The database rejects a schema newer than the
binary, so rolling back means restoring the snapshot, not running the old
binary against migrated files. On MySQL or PostgreSQL, take a `mysqldump` or
`pg_dump` first; automatic snapshots are SQLite-only. The `26.12` migration
removes the inherited `AI` setting and its provider keys; re-enter credentials
in **Memory → Settings**.

On SQLite, the first start after the `26.12` release builds the memo search
index once and logs the row count and elapsed time. Memo bodies written from
then on are compressed at rest; run `memos db compact` while the server is
stopped to compact older rows. Before moving the data directory back to upstream
Memos, expand the rows with `memos db compact --decompress`; exports need no
conversion. See [Search index](docs/deploy.md#search-index) and
[Storage and export size](docs/deploy.md#storage-and-export-size).

## Around Seshat

- [Web Clipper](docs/integrations/web-clipper.md) saves pages, selections and
  images to your memos as Markdown with a link to the source.
- [Webhooks](docs/integrations/webhooks.md) deliver memo activity to your own
  service, signed with a per-hook secret.
- The [API](docs/api.md) and [MCP server](docs/mcp.md) connect Seshat to your own
  scripts and AI tools.

## Design

Seshat uses the Paper Terminal design language: paper on a desk, ink hairlines,
sharp corners and hard offset shadows. It ships as **Light** and **Dark** — the
Seshat and Seshat Dark palettes — plus **Paper**, a warm light appearance. Light
and Dark share the same shapes, spacing and component tokens; a saved selection
of the old upstream Light or Dark palette resolves to the matching Seshat
palette. The whole system is built on the
[`@usememos/ui`](web/node_modules/@usememos/ui) tokens, so the engine and its
components are unchanged.

## Credits

Seshat is a fork of [Memos](https://github.com/usememos/memos), Copyright the
Memos authors, used under the MIT License. The upstream project, its docs and
its companion tools are at [usememos.com](https://usememos.com/). Memos and the
Memos name belong to their authors; this fork does not claim them.

## Help and contributing

Questions and bugs for this fork go to
[this repository's issues](https://github.com/amrelhusseiny/seshat/issues).
The guides start at [docs/README.md](docs/README.md); code changes start with
the [development guide](docs/development.md) and [AGENTS.md](AGENTS.md).
Upstream Memos documentation describes the shared engine, but the fork's own
surface — memory, providers, themes and the pages in this repository — is
documented here.
