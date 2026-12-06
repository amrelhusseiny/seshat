# MCP

Seshat serves a [Model Context Protocol](https://modelcontextprotocol.io/) endpoint
at `/mcp`, so an AI client can read and write your memos, tasks, calendar and
memory with the same permissions as the token it presents.

The server is OpenAPI-driven: each tool is one operation from the public API,
executed in-process against the same HTTP handler. There is no second
authorization path and no shadow store.

Seshat is a single-user notebook. The MCP catalog is scoped to that product:
memos, attachments, tasks, calendar, memory and two orientation tools. It does
not expose the inherited Space, member, invitation or identity-provider tools;
the REST API keeps them for Memos compatibility.

## Connect a client

1. Mint a personal access token with the scopes the client needs
   ([Memory API §1](memory-api.md#1-get-a-token)).
2. Point the client at `https://<your-instance>/mcp` with that token as a bearer
   credential.

```json
{
  "mcpServers": {
    "seshat": {
      "type": "http",
      "url": "https://<your-instance>/mcp",
      "headers": {
        "Authorization": "Bearer memos_pat_…"
      }
    }
  }
}
```

- **Transport** — Streamable HTTP, stateless, JSON responses. `POST /mcp` is the
  only method; `GET` and `DELETE` return `405`.
- **Protocol** — `2026-07-28` down to `2024-11-05`.
- **Headers** — a `2026-07-28` client sends `Mcp-Protocol-Version` and
  `Mcp-Method` on every request, plus `Mcp-Name` for `tools/call`. The protocol
  version and client capabilities travel in each request's `_meta`; there is no
  `initialize` handshake. Call `server/discover` first to read the supported
  versions and capabilities. Older clients still negotiate through `initialize`
  and receive the same tools.
- **Capabilities** — tools only. The catalog is fixed at startup, so clients get
  a 24-hour cache hint instead of change notifications.
- **Request size** — up to 256 MiB per request.

The server tracks the current protocol revision with the official
`github.com/modelcontextprotocol/go-sdk`; the build in this tree uses v1.9.0.

If the instance sits behind a proxy, set `--instance-url` (or
`MEMOS_INSTANCE_URL`) to its public URL. Requests with an `Origin` header must
match the request host or that URL; requests without an `Origin` (most desktop
clients) are allowed.

## Tool loading

The server exposes the complete tool catalog through `tools/list`. A current
build lists **57 tools**: 29 memory and dream tools plus memos, attachments,
tasks, calendar and two read-only orientation tools. The catalog is fixed at
startup and advertises a 24-hour cache hint.

Five high-use entry points are marked with the Claude Code hint
`_meta: {"anthropic/alwaysLoad": true}` so they stay in context:

- `memo_list_memos`
- `memo_create_memo`
- `memory_search_memory`
- `task_list_tasks`
- `calendar_list_calendar_events`

Everything else is left to the client’s tool search. That is the recommended
MCP pattern called **progressive discovery**: the client fetches the catalog but
defers injecting the full schemas until the model searches for a capability.
Claude Code enables it by default; OpenAI exposes `tool_search` and
`defer_loading`; the MCP client guidance recommends switching once definitions
reach roughly 1–5% of the context window, while Anthropic’s threshold is 10+
tools or more than 10,000 tokens of definitions.

The server deliberately does **not** hide tools from `tools/list`. The MCP
specification requires a server to answer with the tools currently available,
and hiding them would break clients that do not implement tool search. The
client decides what enters the model context; the server keeps the catalog
small and well described. See the
[MCP client best practices](https://modelcontextprotocol.io/docs/2026-07-28/develop/clients/client-best-practices)
and [Anthropic’s advanced tool use](https://www.anthropic.com/engineering/advanced-tool-use).

## Authenticate

The `Authorization` header of the MCP request is forwarded to the in-process API
call, so everything in the [scopes table](memory-api.md#scopes) applies:

- a token with `memory:read` can search and list;
- `memory:write` adds create, update, review and source controls;
- dream tools need `dream:read`, `dream:execute` or `dream:approve`.

A token without a memory scope gets the same `403` it would get from REST.
Public reads may work without a token, exactly as the REST API allows.

Verify a connection by hand. A `2026-07-28` client starts with discovery:

```bash
curl -s http://localhost:8081/mcp \
  -H 'content-type: application/json' \
  -H 'accept: application/json, text/event-stream' \
  -H 'Mcp-Protocol-Version: 2026-07-28' \
  -H 'Mcp-Method: server/discover' \
  -d '{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{
        "io.modelcontextprotocol/protocolVersion":"2026-07-28",
        "io.modelcontextprotocol/clientCapabilities":{},
        "io.modelcontextprotocol/clientInfo":{"name":"curl","version":"1"}}}}'
```

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "resultType": "complete",
    "_meta": {
      "io.modelcontextprotocol/serverInfo": { "name": "memos", "version": "26.12.2-dev.…" }
    },
    "ttlMs": 86400000,
    "cacheScope": "public",
    "supportedVersions": ["2026-07-28", "2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"],
    "capabilities": { "tools": {} }
  }
}
```

An older client can still use the legacy handshake:

```bash
curl -s http://localhost:8081/mcp \
  -H 'content-type: application/json' \
  -H 'accept: application/json, text/event-stream' \
  -H "authorization: Bearer $TOKEN" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{
        "protocolVersion":"2025-11-25",
        "capabilities":{},
        "clientInfo":{"name":"curl","version":"1"}}}'
```

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "capabilities": { "tools": {} },
    "protocolVersion": "2025-11-25",
    "serverInfo": { "name": "memos", "version": "26.12.2-dev.…" }
  }
}
```

The version is the build's calendar version; a development build appends
`-dev.<sha7>`, and a release build is the tag alone.

The server name is `memos` because the protocol identifiers keep their Memos
names.

## Tool names

Tools are named from the OpenAPI operation: drop the `Service` suffix and convert
both parts from camelCase to snake_case.

| Operation | Tool |
| --- | --- |
| `MemoService_ListMemos` | `memo_list_memos` |
| `TaskService_CreateTask` | `task_create_task` |
| `CalendarService_ListCalendarEvents` | `calendar_list_calendar_events` |
| `MemoryService_SearchMemory` | `memory_search_memory` |
| `MemoryService_CreateMemory` | `memory_create_memory` |

## Memory tools

A running instance exposes 29 memory and dream tools. The set is curated;
administrative provider configuration is not available over MCP.

| Area | Tools |
| --- | --- |
| Orientation | `memory_get_memory_overview`, `memory_list_memory_spaces` |
| Search | `memory_search_memory` |
| Memories | `memory_list_memories`, `memory_get_memory`, `memory_create_memory`, `memory_update_memory`, `memory_delete_memory`, `memory_review_memory` |
| Sources | `memory_list_memory_sources`, `memory_get_memory_source`, `memory_update_memory_source_controls` |
| Timeline | `memory_list_memory_timeline` |
| Cognition | `memory_list_memory_observations`, `memory_list_memory_mental_models`, `memory_list_memory_conflicts`, `memory_resolve_memory_conflict` |
| Dreaming | `memory_run_dream`, `memory_list_dreams`, `memory_get_dream`, `memory_list_dream_proposals`, `memory_review_dream_proposal`, `memory_get_dream_config`, `memory_update_dream_config` |
| Operations | `memory_list_memory_jobs`, `memory_retry_memory_job`, `memory_list_memory_audit_events` |
| Portability | `memory_export_memory`, `memory_import_memory` |

Write tools carry honest annotations: read-only for `GET`, destructive for
`DELETE`, and corrected by hand where the method heuristic is wrong (a replacing
`PATCH` reports destructive). Annotations are hints; the token and scope still
decide.

## Call a tool

```bash
curl -s http://localhost:8081/mcp \
  -H 'content-type: application/json' \
  -H 'accept: application/json, text/event-stream' \
  -H "authorization: Bearer $TOKEN" \
  -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{
        "name":"memory_search_memory",
        "arguments":{"query":"Berlin"}}}'
```

```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "result": {
    "content": [
      {
        "type": "text",
        "text": "{\"embeddingUsed\":true,\"hits\":[{\"sourceKind\":\"MEMORY_SOURCE_KIND_MEMO\",\"sourceUid\":\"AspGdCSaSCqwzNhSbWs226\",\"snippet\":\"Event: Sprint planning … Europe/Berlin\",\"score\":0.07716,\"matchedBy\":[\"exact\",\"fts\",\"vector\"]}]}"
      }
    ]
  }
}
```

The result is the REST response serialized inside a text content block, so a
client sees the same fields it would see from `/api/memory/search`. The example
is trimmed to one hit and a shortened snippet.

List the catalog:

```bash
curl -s http://localhost:8081/mcp \
  -H 'content-type: application/json' \
  -H 'accept: application/json, text/event-stream' \
  -H "authorization: Bearer $TOKEN" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}'
```

On a current build this returns 57 tools across memos, attachments, tasks,
calendar, the current user and memory. The inherited space tools are not in the
MCP catalog.

## Guidance for agents

- **Search before writing.** `memory_search_memory` is cheaper and safer than
  listing everything.
- **Cite, do not invent.** A memory created through MCP has origin `manual` and
  is attributed to the token's user. It is not a model proposal and is not
  approved by a second person.
- **Dreaming proposes.** `memory_run_dream` queues work; applying a proposal
  needs `dream:approve`. Do not treat a queued run as a result.
- **Respect the switches.** `memory_update_memory_source_controls` is how a
  person excludes a memo; an agent should not re-include a source it was told to
  leave out.
- **Export before bulk edits.** `memory_export_memory` returns a base64 bundle;
  store it if you are about to change many memories.

The transport, origin checks, annotations and tool catalog are documented for
contributors in [`server/mcp/README.md`](../server/mcp/README.md).
