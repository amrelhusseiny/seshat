# Seshat documentation

Seshat is a self-hosted notebook for memos, tasks and a calendar, with a
long-term memory layer you can inspect and take with you. These guides describe
the fork's own surface; the engine, API and data format stay compatible with
[Memos](https://github.com/usememos/memos).

New here? Start with the [README](../README.md) and the five-minute
[quick start](../README.md#quick-start).

## Guides

| Guide | Read it when |
| --- | --- |
| [Memory](memory.md) | You want to understand what Seshat derives, what it stores, and how to switch it off |
| [Memory API](memory-api.md) | You are calling the REST API, writing a script, or creating a scoped token |
| [MCP](mcp.md) | You are connecting an AI client to `/mcp` |
| [Development](development.md) | You are building, testing or releasing Seshat |

## Screenshots

All screenshots in these guides come from a running instance seeded with a small
personal notebook. They live in [`assets/screenshots/`](assets/screenshots/).

| Screenshot | Shows |
| --- | --- |
| `home.png` | The timeline, sidebar views and the calendar |
| `tasks.png` | Tasks with due dates, priorities and status |
| `calendar.png` | The month view with events and tasks |
| `search.png` | One search across memos, tasks and events |
| `memory-overview.png` | Counts for sources, memories, vectors and jobs |
| `memory-search.png` | Hybrid retrieval with match reasons |
| `memory-memories.png` | Derived memories with status and kind |
| `memory-timeline.png` | Dated records from every layer |
| `memory-sources.png` | Projected sources and their inclusion state |
| `memory-source-detail.png` | What is stored for one source, and its exposure |
| `memo-memory-controls.png` | Per-memo include and dreaming checkboxes |
| `memory-settings.png` | Provider roles, credentials and the dream schedule |
| `memory-portability.png` | Export and import modes |

## Design documents

Behaviour that needs a decision record lives in [`design/`](design/):

- [Archive format](design/memos-export-format.md) — the account ZIP and the
  memory bundle it carries.
- [Memory implementation tracker](design/memory-implementation-tracker.md) —
  what was built in each phase, with deviations and open items.
- [Multi-spaces](design/multi-spaces.md), [declarative
  configuration](design/declarative-configuration.md), [API abuse
  controls](design/api-abuse-controls.md) and the other Memos designs remain the
  reference for the shared engine.

## Conventions

- **Memo** is still the common noun for a note, including in API paths
  (`/api/memos`), environment variables (`MEMOS_*`) and the data directory.
- **Memory** means derived data: projections, memories, cognition, dreams and
  their audit trail. It is never the source of truth.
- Interface labels are quoted from the English locale
  (`web/src/locales/en.json`), so they match the running app.
