# API

Every screen in Seshat is an API call. The browser talks to the same HTTP
surface that scripts use, so anything the interface can do can be automated
with a personal access token. The interface is a single-user notebook with one
owner account; the inherited user and space resources remain in the API for
compatibility with Memos clients.

- **Base URL** — your instance URL, for example `http://localhost:8081`.
- **Base path** — `/api`. The old `/api/v1` prefix is gone and answers `410`.
- **Content type** — `application/json` on requests with a body.
- **Field names** — `camelCase`; enum values use their names
  (`MEMO_VISIBILITY_PRIVATE`, not `1`).
- **Transport** — the REST/JSON endpoints below are generated from the same
  protobuf services as the Connect/gRPC API. The contract is
  [`proto/gen/openapi.yaml`](../proto/gen/openapi.yaml).

## Authentication

A browser session uses the `accessToken` returned by sign-in and the HttpOnly
refresh cookie. Scripts should use a personal access token instead:

```bash
ACCESS_TOKEN=$(curl -s -X POST http://localhost:8081/api/auth/signin \
  -H 'content-type: application/json' \
  -d '{"passwordCredentials":{"username":"demo","password":"<your password>"}}' \
  | jq -r .accessToken)
```

Send the token on every request:

```bash
curl -s http://localhost:8081/api/memos \
  -H "authorization: Bearer $ACCESS_TOKEN"
```

## Personal access tokens

Create a token in **Settings → Access tokens**, or with the API:

```bash
curl -s -X POST http://localhost:8081/api/users/demo/personalAccessTokens \
  -H "authorization: Bearer $ACCESS_TOKEN" \
  -H 'content-type: application/json' \
  -d '{
    "description": "read-only memory access",
    "expiresInDays": 30,
    "scopes": ["memory:read"],
    "memorySpaces": ["personal"]
  }'
```

The response carries the token **once**:

```json
{
  "personalAccessToken": {
    "name": "users/demo/personalAccessTokens/a787b39a-…",
    "description": "read-only memory access",
    "expireTime": "2027-01-01T15:10:00Z",
    "scopes": ["memory:read"],
    "memorySpaces": ["personal"]
  },
  "token": "memos_pat_…"
}
```

Store it; it is not shown again. An empty `scopes` list gives a token with no
memory access, and an unknown scope is rejected rather than ignored. A token is
always limited to the permissions of the account that created it.

### Scopes

Memory endpoints require one of these scopes. Endpoints outside memory use the
account's ordinary permissions.

| Scope | Allows |
| --- | --- |
| `memory:read` | Overview, spaces, sources, search, memories, timeline, jobs, audit, export |
| `memory:write` | Create, update, review and delete memories; source controls; retry jobs; reconcile; import |
| `memory:reflect` | Read observations and mental models; resolve or dismiss conflicts |
| `dream:read` | Dream runs, proposals and the dream schedule |
| `dream:execute` | Queue a run and change the schedule |
| `dream:approve` | Apply or reject a proposal, resolve a conflict |

A call without its scope fails with HTTP `403`:

```json
{"code": 7, "message": "this token does not grant the memory:read scope", "details": []}
```

`memorySpaces` narrows a token to named spaces. A token limited to one space may
omit `space` from a request; a token limited to several must name one.

## Errors

Errors use the Connect error shape: an HTTP status, a numeric `code`, a
`message`, and optional `details`.

| HTTP | Code | Meaning |
| --- | --- | --- |
| `400` | `3` | Invalid argument, including a malformed filter or resource name |
| `401` | `16` | Missing, expired or invalid credentials |
| `403` | `7` | Authenticated but not allowed, including a missing token scope |
| `404` | `5` | The resource does not exist or is not visible to this account |
| `409` | `10` | A concurrent change conflicts with this request |
| `429` | `8` | Rate limited; retry after the advertised delay |
| `500` | `13` | Server error |

## Resource names

Resources use AIP-style names:

- `users/{username}`
- `memos/{memoUid}`
- `spaces/{spaceUid}`
- `attachments/{attachmentUid}`
- `users/{username}/personalAccessTokens/{tokenId}`
- `instance/settings/{setting}`

List endpoints accept `pageSize` and `pageToken`; the response returns
`nextPageToken`. Memo lists also accept `filter`, a CEL expression described in
[Filter expressions](usage/filter-expressions.md).

Treat `pageToken` as opaque. A memo list ordered by creation or last update
continues from a keyset cursor packed inside the token, so a page does not shift
when rows are inserted before it. A pinned ordering keeps offset pages. Tokens
issued by an older server use the previous offset format and are still accepted;
do not decode, edit or construct either form.

Memo lists may omit the derived `snippet` field, which costs a Markdown parse
per memo. Send `X-Memos-Include-Snippets: false` when the client renders the
full `content` instead. The full content still travels, an absent header keeps
the old behavior, and the header works over REST, Connect and gRPC.

## Endpoints

| Area | Guide |
| --- | --- |
| Memos, tasks, calendar, spaces, attachments, users | The OpenAPI document: [`proto/gen/openapi.yaml`](../proto/gen/openapi.yaml) |
| Memory | [Memory API](memory-api.md) |
| MCP clients | [MCP](mcp.md) |

The memory guide has verified request and response examples for every memory
endpoint. The OpenAPI document is the source of truth for the rest.
