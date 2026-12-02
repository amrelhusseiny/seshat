# Memory

Memory is the layer that lets Seshat answer questions about your own notebook:
what you are reading, when the lease ends, which meeting time works, what you
still owe someone. It is built from your memos, tasks and calendar events, and
every derived claim keeps a path back to the record it came from.

This guide covers the interface, the privacy controls, the provider settings and
how to back the layer up or remove it. For HTTP examples see the
[Memory API](memory-api.md); for agent access see [MCP](mcp.md).

![The Memory overview](assets/screenshots/memory-overview.png)

## What memory is, and what it is not

Seshat keeps three layers apart:

| Layer | Stored in | Authority |
| --- | --- | --- |
| **Canonical records** | `memos_prod.db` | Memos, tasks, calendar events, attachments, users. The only source of truth. |
| **Derived memories** | `memory.db` | Facts, preferences, events, relationships, profiles and notes inferred from canonical records. Always citations, never edits. |
| **Cognition** | `memory.db` | Observations, mental models, conflicts and dream proposals about the derived layer. |

Two rules follow from that:

- **Memory never writes to your notes.** Approving, rejecting, editing or
  deleting a memory changes only `memory.db`. A memo stays byte-for-byte what
  you wrote.
- **Canonical data wins.** If a memo changes, its projection is re-read and the
  old version becomes history. If you delete a memo, retrieval stops returning
  it — but the audit trail keeps the fact that it existed.

## Opening Memory

Memory lives at `/memory` and has its own icon in the main navigation. The
twelve tabs across the top are the whole subsystem:

| Tab | What it answers |
| --- | --- |
| **Overview** | How many sources, memories, vectors and jobs exist right now |
| **Search** | What does my notebook know about this? |
| **Memories** | What has been derived, and is it approved? |
| **Timeline** | What happened, newest first, across every layer |
| **Sources** | What is projected, and what exactly is stored for it? |
| **Dreams** | What did consolidation propose? |
| **Conflicts** | Where do two memories disagree? |
| **Cognition** | Observations and mental models built on the memories |
| **Processing** | Which jobs are queued, running, failed or obsolete? |
| **Audit** | Who changed what, through which interface? |
| **Settings** | Which providers may run, and when does dreaming run? |
| **Export & Import** | Take the derived layer with you, or restore it |

A space selector sits in the header. `personal` is the default space; memos that
belong to a Memos space are projected into a memory space named `space-<uid>`,
so a boundary is never widened silently.

## Overview

The overview is the health page: eight counters and the dreaming panel. Sources
are the canonical objects that have been projected; memories are the derived
ones; vectors show how many chunks have embeddings; pending and failed jobs tell
you whether the workers are keeping up; excluded sources are the ones you opted
out; spaces counts the memory spaces in view.

The counters refresh with the page: if you exclude a memo on the **Sources** tab
and come back, the numbers move.

## Search

Search is hybrid retrieval. One query is answered by up to three rankings, fused
into a single order:

- **exact** — the phrase itself,
- **fts** — full-text search over sanitized chunks,
- **vector** — cosine similarity, when an embedding provider is enabled.

Each hit shows the source, a short snippet of the *sanitized* text (never the
original if a sensitive field was detected), a score, and the rankings that
matched it — `matchedBy: ["exact","fts","vector"]` in the API. The snippet is a
window around the match, not the whole record.

![Memory search with match reasons](assets/screenshots/memory-search.png)

If embeddings are unavailable, the results are still useful: the page says
`Results are keyword-only right now (…)` and explains the reason. Search works
without any AI provider configured.

## Memories

The **Memories** tab lists derived memories, newest first. Each row shows its
status, title, kind, space and version count:

- **Status** — `active`, `stale`, `obsolete`, `removed`, `rejected`, or
  `proposed` when it is waiting for review.
- **Kind** — fact, preference, event, relationship, profile or note.
- **Review state** — `proposed` memories show **Approve** and **Reject**;
  nothing a model wrote becomes active without one of those two actions.
- **Evidence and history** opens the version list and the sources the memory
  rests on, with `included` or `not usable` for each.

You can also write a memory yourself: give it a title, choose a kind, and write
the content. A memory you create is active immediately, has origin `manual`, and
records you as the actor.

Editing a memory writes a new version rather than overwriting the old one. The
history shows what changed, who changed it, and when — through the UI, the API,
an import or a dream.

![Derived memories with status, kind and version history](assets/screenshots/memory-memories.png)

## Timeline

The timeline interleaves dated records from every layer — memories,
observations, mental models, dreams and sources — newest first, with the layer,
space and status on each line. It is the fastest way to see *when* the system
changed its mind.

![Dated records from every layer](assets/screenshots/memory-timeline.png)

## Sources

A source is one canonical object projected into memory: a memo, a task, or a
calendar event (tasks and events are memos in the `Task:` / `Event:` format, so
each has a memo projection and a task or calendar projection). The tab lists
them with two controls:

- **Remove from memory** / **Include in memory** — the per-object switch.
  Removing purges the stored AI text and the derived memories that depended on
  it, immediately. Including it again rebuilds the projection on the next pass.
- **Inspect** — opens what is actually stored: chunk count, source versions,
  sensitive fields detected, the exact text stored for AI, whether it was
  exposed to an external provider, how many derived memories and vectors it
  has, and how many jobs are pending.

![Sources, with inclusion state and inspection](assets/screenshots/memory-sources.png)

### What "sanitized" means

Before any text leaves the process, Seshat runs a detector set over it: IBANs
(checked with mod-97), payment card numbers (Luhn), JWTs, PEM private keys,
known provider key formats, bearer tokens and credential assignments. Matches
are reported as `N sensitive fields detected` on the source, and the text that
is stored for retrieval is the sanitized copy, not your original.

The source inspection is deliberately blunt: **Text stored for AI** shows either
`NONE` or `SANITIZED`, and **Exposed to external AI** shows whether an external
provider has seen it. With no provider enabled, nothing leaves the machine.

![What is stored for one source](assets/screenshots/memory-source-detail.png)

### Per-memo controls

The same switches are available where you write: open a memo's **⋯** menu and
choose **Memory settings**.

![Per-memo memory settings](assets/screenshots/memo-memory-controls.png)

- **Include in memory** — use this memo for retrieval and extraction. Turning
  it off removes its chunks and derived memories.
- **Allow dreaming** — let consolidation cite this memo when it proposes
  updates, merges or observations. It is disabled automatically when the memo is
  not in memory.

The dialog says it explicitly: these settings only affect what Seshat derives
from the memo. The memo itself never changes.

## Dreams

Dreaming is consolidation. It reads a set of memories, looks for patterns, and
proposes **additions, updates, obsolescence, merges, conflicts, observations and
mental models**. Two things make it safe:

1. **It proposes, it does not apply.** Every proposal lands in the **Dreams**
   tab as `proposed`, with its target and rationale.
2. **A person approves.** Approve writes the new memory or version; reject
   records the decision and leaves the memories alone. Resolving a conflict is
   equally explicit.

**Dream now** queues a run for the current space. A schedule can run it
automatically: enable **Dream on a schedule** in Settings and choose the hour
and the maximum number of memories per run.

Dreaming needs a `dream` provider. With none enabled, the tab stays empty and a
run has nothing to work with — that is a configuration state, not an error.

## Conflicts

When two derived memories disagree — two different lease end dates, two
different meeting preferences — the conflict appears here with both sides. You
resolve it with a note explaining the decision, or dismiss it if it is not a real
conflict. Resolving changes only the conflict record and its audit event; the
memories themselves keep their content and history, so the disagreement stays
readable.

## Cognition

Beyond individual memories, Seshat keeps a small cognition layer:

- **Observations** — statements about patterns it noticed, each with evidence.
- **Mental models** — higher-level summaries built from several memories.

Both are versioned like memories: a change writes a new cognition version with
its actor and reason, and both are readable through the timeline and the API.
They exist so a later dream can reason about *why* a memory exists, not just what
it says.

## Processing

Every projection that needs a provider call becomes a durable job: `embed`,
`extract`, `dream`, plus `reindex`. The **Processing** tab shows queued, running,
retry-wait, done, failed, superseded, cancelled and completed-with-errors jobs
with their attempt counts.

Jobs are safe to retry: a job re-checks the source version before dispatch, and
a job whose source version is no longer current is marked superseded instead of
calling a provider with stale text. A failed provider call is retried with
backoff; a permanently failed job stays visible with its error code so it can be
retried after the provider is fixed.

## Audit

Audit events are append-only — enforced by database triggers, not just by
convention — and record time, actor, interface (`gui`, `api`, `mcp`, `worker`,
`system`, `import`), action and target. Source inclusion changes, memory reviews,
conflict resolutions, dream approvals and imports all land here.

The audit trail is the answer to "why does Seshat think this?" when the memory
itself has already been superseded.

## Settings

Settings has two halves.

### AI providers

Three roles can be configured independently:

| Role | Used for |
| --- | --- |
| `embedding` | Vectors for semantic search |
| `extraction` | Turning sources into proposed memories |
| `dream` | Consolidation runs and proposals |

Each role has a provider, base URL, model, max concurrency and credential
environment variable. The provider is a free-text field; the supported values
are:

- `fake` — deterministic in-process embeddings and responses. Useful for demos
  and tests; it never leaves the process.
- `openai_compatible` — any service that speaks the OpenAI embeddings and chat
  completions shape (OpenAI, Azure OpenAI, Ollama, LM Studio, vLLM, …).
- `hindsight` — the optional external memory engine, selected at the engine
  level with `MEMOS_MEMORY_ENGINE=hindsight`.

Credentials are read from the environment when a call is made. The defaults are
`MEMORY_EMBEDDING_API_KEY`, `MEMORY_EXTRACTION_API_KEY` and
`MEMORY_DREAM_API_KEY`; the field is editable if your deployment uses another
name. The key is never stored in `memory.db` and never appears in an export — the
provider row shows only **Credential set** or **Credential missing**.

A role is **disabled** until an administrator fills it in and enables it. Only
administrators can change providers.

![Provider roles and the dream schedule](assets/screenshots/memory-settings.png)

### Dream schedule

Enable scheduled dreaming, pick the hour of day, and cap how many memories one
run may consider. The cap is the cost control: a run reads at most that many
memories and can only propose that much.

## Export and import

**Export & Import** moves the derived layer as a portable JSON bundle. It
contains spaces, sources and their versions, memories and their versions,
provenance, dreams, proposals, conflicts, observations, mental models and the
audit trail. It never contains a credential.

Vectors are optional. They are rebuildable, and they are only portable when the
destination uses the same embedding provider and model — otherwise the workers
rebuild them from sources.

![Export and import modes](assets/screenshots/memory-portability.png)

Import merges by identifier and never deletes anything that already exists. The
three restore modes match the API enum:

| Mode | Restores |
| --- | --- |
| **Derived memories but not vectors** (`IMPORTANT`, default) | Memories, provenance, dreams, observations, audit; vectors are rebuilt |
| **Everything, including vectors** (`FULL`) | The above plus chunks and vectors that match the destination's embedding generation |
| **Canonical memos only** (`NONE`) | Ignores the bundle's derived data; canonical memos come from the archive itself |

The full-account ZIP export (**Settings → Export memos**, administrators) carries
the canonical records *and* the memory bundle, so restoring an account archive
restores both. If the destination has the memory subsystem disabled, the archive
still imports its memos and the interface tells you memory was not restored.

## Scopes and access

Browser sessions see everything their user can see. Personal access tokens are
narrower: they carry an explicit scope list and, optionally, a list of memory
spaces.

| Scope | Grants |
| --- | --- |
| `memory:read` | Read sources, memories, observations, conflicts and the timeline |
| `memory:write` | Create, edit, review and remove memories; change source controls |
| `memory:reflect` | Read and write the cognition layer |
| `dream:read` | Read dream runs and proposals |
| `dream:execute` | Queue a dream run |
| `dream:approve` | Apply or reject a proposal; resolve a conflict |

An empty scope list grants **no** memory access. Scopes cannot be widened later:
revoke the token and create a new one. A token limited to one space may omit the
space in a request; a token limited to several must name one, because silently
mixing spaces is exactly the widening a token must not allow.

The [Memory API](memory-api.md) shows how to mint a token and what each scope
unlocks.

## Operating memory

### Files

`memory.db` sits next to the Memos database in the data directory. It is its own
SQLite database (WAL, busy timeout, embedded migrations), so memory work never
blocks ordinary memo serving and a memory migration failure never prevents the
server from starting.

### Backup and restore

- **Stop and copy** the data directory for a complete backup of both layers.
- **Account export** (**Settings → Export memos**, administrators) for a
  consistent archive while running.
- **Memory → Export** for the derived layer alone.

Restoring a bundle is additive by design. There is no "replace everything"
mode: import merges, and you delete what you no longer want.

### Rebuilding

Deleting `memory.db` is always safe. On the next start Seshat recreates it,
projects every canonical object, and rebuilds chunks and vectors. Derived
memories, dreams and cognition are lost unless you exported a bundle first — they
are derived, so nothing canonical is lost.

### Turning memory off

Excluding a memo or event removes it from retrieval and purges its stored text.
Disabling the providers stops all external calls. If you want no memory layer at
all, delete `memory.db` and leave the providers disabled: the Sources tab will
still show projections (they are local and cheap), but nothing is embedded,
extracted or dreamed.

### Troubleshooting

| Symptom | Check |
| --- | --- |
| Search says keyword-only | No `embedding` provider is enabled, or its credential is missing |
| Sources grow but jobs stay pending | The role's provider is disabled or failing; see **Processing** for the error |
| No dream proposals | The `dream` provider is disabled, or the schedule has not run |
| A memory cites "not usable" evidence | Its source was excluded or deleted; the memory remains, the citation does not |
| `Credential missing` after setting the key | The variable is read from the server process environment — restart with the key exported |

## Limits

- Memory needs a provider for semantic search and extraction. Keyword search,
  projections, source controls, audit and export work without one.
- Vectors are model-specific. A bundle exported with one embedding model does
  not carry usable vectors into an instance using another; they are rebuilt.
- Dreaming is conservative by design: a run is bounded by the configured memory
  cap and can only propose, never apply.
- Memory is per instance, not a sync service. To move it, export a bundle or the
  account archive.
