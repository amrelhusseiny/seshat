# Seshat documentation

Seshat is a self-hosted, single-user notebook for memos, tasks and a calendar,
with a long-term memory layer you can inspect and take with you. These guides
describe the fork's own surface; the engine, API and data format stay compatible
with Memos.

New here? Start with the [README](../README.md) and the five-minute
[quick start](../README.md#quick-start). If you are deciding whether to move
from Memos, read [How Seshat compares to Memos](seshat-vs-memos.md) first.

## Guides

| Guide | Read it when |
| --- | --- |
| [Seshat vs Memos](seshat-vs-memos.md) | You want the fork's additions and compatibility caveats at a glance |
| [Deploy](deploy.md) | You are installing, configuring, backing up or upgrading an instance |
| [API](api.md) | You are calling the HTTP API, writing a script, or creating a token |
| [Filter expressions](usage/filter-expressions.md) | You are writing a search expression or a saved view |
| [Webhooks](integrations/webhooks.md) | You want memo activity delivered to your own service |
| [Single sign-on](integrations/sso.md) | You want the owner account to sign in through GitHub, GitLab, Google or another OAuth2 provider |
| [Web Clipper](integrations/web-clipper.md) | You are saving pages from the browser |
| [Memory](memory.md) | You want to understand what Seshat derives, what it stores, and how to switch it off |
| [Memory API](memory-api.md) | You are calling the memory endpoints or creating a scoped token |
| [MCP](mcp.md) | You are connecting an AI client to `/mcp` |
| [Development](development.md) | You are building, testing or releasing Seshat |
| [Security audit](security-audit.md) | You are exposing an instance to the internet, or reviewing what was checked |

## Screenshots

All screenshots in these guides come from a running single-user instance seeded
with a small personal notebook. They are captured in the Light theme at
1920×1280 with a 1.5× device scale (2880×1920 pixels), and live in
[`assets/screenshots/`](assets/screenshots/).

| Screenshot | Shows |
| --- | --- |
| `home.png` | The Home timeline, sidebar views and the calendar |
| `tasks.png` | Tasks with due dates, priorities and status |
| `calendar.png` | The month view with events, all-day entries and the agenda |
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
- [Multi-spaces](design/multi-spaces.md) is retained as a historical engine
  design; the interface itself is a single-user notebook. [Declarative
  configuration](design/declarative-configuration.md), [API abuse
  controls](design/api-abuse-controls.md) and the other Memos designs remain the
  reference for the shared engine.

## Conventions

- **Single-user** means one owner account, one Home timeline and no Explore
  feed. Inherited Memos resources such as Spaces and identity providers can
  still appear in the API but not in the interface.
- **Memo** is still the common noun for a note, including in API paths
  (`/api/memos`), environment variables (`MEMOS_*`) and the data directory.
- **Memory** means derived data: projections, memories, cognition, dreams and
  their audit trail. It is never the source of truth.
- Interface labels are quoted from the English locale
  (`web/src/locales/en.json`), so they match the running app.
