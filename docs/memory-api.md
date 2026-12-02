# Memory API

The memory API is part of the same HTTP surface as the rest of Seshat: JSON over
`/api/...`, authenticated with a bearer token. The request and response shapes
below are taken from a running instance; responses are trimmed to the fields
that matter, and examples that need existing state say so.

- **Base URL** — `http://localhost:8081` for a local build, or your instance URL.
- **Authentication** — `Authorization: Bearer <token>`.
- **Content type** — `application/json` on every request with a body.
- **Field names** — `camelCase`; enums are their string names
  (`MEMORY_SOURCE_KIND_MEMO`, not `1`).
- **Bytes** — base64 strings in JSON.

## 1. Get a token

A browser session token works for everything the signed-in user can do. For
scripts, mint a personal access token with only the memory scopes it needs.

```bash
# Sign in as a user and keep the access token.
ACCESS_TOKEN=$(curl -s -X POST http://localhost:8081/api/auth/signin \
  -H 'content-type: application/json' \
  -d '{"passwordCredentials":{"username":"demo","password":"<your password>"}}' \
  | jq -r .accessToken)
```

Create a read-only token:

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

Store it; it is not shown again. `scopes` may be empty (no memory access at
all), and an unknown scope is rejected rather than silently ignored.

### Scopes

| Scope | Allows |
| --- | --- |
| `memory:read` | Overview, spaces, sources, search, memories, timeline, jobs, audit, provider config (read), export |
| `memory:write` | Create, update, review and delete memories; source controls; retry jobs; reconcile; import |
| `memory:reflect` | Read observations and mental models; resolve or dismiss conflicts |
| `dream:read` | Dream runs, proposals and the dream schedule |
| `dream:execute` | Queue a run and change the schedule |
| `dream:approve` | Apply or reject a proposal, resolve a conflict |

Calls that need a scope the token lacks fail with HTTP `403`:

```json
{"code": 7, "message": "this token does not grant the memory:read scope", "details": []}
```

### Space limits

`memorySpaces` narrows a token to specific spaces. A token limited to one space
may omit `space` from a request; a token limited to several must name one:

```json
{"code": 3, "message": "this token is limited to 2 memory spaces; name one in the request", "details": []}
```

## 2. Endpoints

| Method | Path | Scope | Purpose |
| --- | --- | --- | --- |
| `GET` | `/api/memory/overview` | read | Counters for sources, memories, vectors, jobs, spaces |
| `GET` | `/api/memory/spaces` | read | Memory spaces |
| `POST` | `/api/memory/spaces` | write | Create a space |
| `PATCH` | `/api/memory/spaces/{uid}` | write | Rename, describe or archive a space |
| `GET` | `/api/memory/search` | read | Hybrid search over chunks |
| `GET` | `/api/memory/sources` | read | Projected sources |
| `GET` | `/api/memory/sources/{kind}/{uid}` | read | What is stored for one source |
| `PATCH` | `/api/memory/sources/{kind}/{uid}` | write | Include/exclude, allow/deny dreaming, change space |
| `GET` | `/api/memory/memories` | read | Derived memories |
| `GET` | `/api/memory/memories/{uid}` | read | One memory with versions and evidence |
| `POST` | `/api/memory/memories` | write | Write a memory by hand |
| `PATCH` | `/api/memory/memories/{uid}` | write | Write a new version |
| `DELETE` | `/api/memory/memories/{uid}` | write | Forget a memory |
| `POST` | `/api/memory/memories/{uid}:review` | write | Approve or reject a proposal |
| `GET` | `/api/memory/timeline` | read | Dated records from every layer |
| `GET` | `/api/memory/jobs` | read | Processing jobs |
| `POST` | `/api/memory/jobs/{uid}:retry` | write | Retry a job |
| `GET` | `/api/memory/audit` | read | Audit events |
| `GET` | `/api/memory/conflicts` | read or reflect | Open conflicts |
| `POST` | `/api/memory/conflicts/{uid}:resolve` | reflect or approve | Resolve or dismiss |
| `GET` | `/api/memory/observations` | read or reflect | Observations |
| `GET` | `/api/memory/mental-models` | read or reflect | Mental models |
| `POST` | `/api/memory/dreams` | execute | Queue a run |
| `GET` | `/api/memory/dreams` | dream read | Dream runs |
| `GET` | `/api/memory/dreams/{uid}` | dream read | One run |
| `GET` | `/api/memory/dream-proposals` | dream read | Proposals |
| `POST` | `/api/memory/dream-proposals/{uid}:review` | approve | Apply or reject a proposal |
| `GET` | `/api/memory/dream-config` | dream read | Schedule |
| `PATCH` | `/api/memory/dream-config` | execute | Change the schedule |
| `GET` | `/api/memory/providers` | read | Provider roles and health |
| `GET` | `/api/memory/providers/{kind}` | read | One role |
| `PATCH` | `/api/memory/providers/{kind}` | write (admin) | Configure a role |
| `POST` | `/api/memory/providers/{kind}:test` | write (admin) | Test a role |
| `POST` | `/api/memory:reconcile` | write | Re-project every canonical object |
| `GET` | `/api/memory/export` | read | Portable bundle |
| `POST` | `/api/memory/import` | write | Restore a bundle |

Enums used in query strings and bodies:

- Source kind: `MEMORY_SOURCE_KIND_MEMO`, `..._TASK`, `..._CALENDAR`,
  `..._EXTERNAL`.
- Source status: `MEMORY_SOURCE_STATUS_ACTIVE`, `..._EXCLUDED`, `..._DELETED`.
- Memory kind: `MEMORY_KIND_FACT`, `..._PREFERENCE`, `..._EVENT`,
  `..._RELATIONSHIP`, `..._PROFILE`, `..._NOTE`.
- Memory status: `MEMORY_STATUS_PROPOSED`, `..._ACTIVE`, `..._STALE`,
  `..._OBSOLETE`, `..._REMOVED`, `..._REJECTED`.
- Job kind: `MEMORY_JOB_KIND_EMBED`, `..._EXTRACT`, `..._DREAM`, `..._REINDEX`.
- Job state: `MEMORY_JOB_STATE_QUEUED`, `..._RUNNING`, `..._RETRY_WAIT`,
  `..._DONE`, `..._FAILED`, `..._SUPERSEDED`, `..._CANCELLED`,
  `..._COMPLETED_WITH_ERRORS`.

## 3. Read the overview

```bash
curl -s http://localhost:8081/api/memory/overview \
  -H "authorization: Bearer $TOKEN"
```

```json
{
  "sourceCount": 31,
  "memoCount": 20,
  "taskCount": 5,
  "calendarCount": 6,
  "excludedCount": 0,
  "deletedCount": 0,
  "chunkCount": 32,
  "spaceCount": 1,
  "pendingJobCount": 7,
  "failedJobCount": 0,
  "embeddingCount": 32,
  "embeddingCacheCount": 32,
  "memoryCount": 9,
  "proposedMemoryCount": 0
}
```

`deletedCount` counts tombstones: sources whose canonical object is gone but
whose audit history remains. `memoryCount` excludes removed memories; an export
still carries them, so its `memories` count can be higher.

## 4. Search

```bash
curl -s -G http://localhost:8081/api/memory/search \
  -H "authorization: Bearer $TOKEN" \
  --data-urlencode 'query=Berlin' \
  --data-urlencode 'pageSize=2'
```

```json
{
  "hits": [
    {
      "sourceKind": "MEMORY_SOURCE_KIND_MEMO",
      "sourceUid": "AspGdCSaSCqwzNhSbWs226",
      "space": "personal",
      "creator": "users/1",
      "snippet": "Event: Sprint planning\nStart: 2026-11-26T09:00:00Z\n…Timezone: Europe/Berlin",
      "score": 0.07716,
      "matchedBy": ["exact", "fts", "vector"],
      "updatedTime": "2026-12-01T21:13:22Z"
    }
  ],
  "embeddingUsed": true,
  "embeddingErrorCode": ""
}
```

| Parameter | Meaning |
| --- | --- |
| `query` (required) | The text to search for. It is never stored. |
| `kinds` | Repeatable source kinds, e.g. `kinds=MEMORY_SOURCE_KIND_MEMO` |
| `space` | Restrict to one memory space uid |
| `pageSize` | Defaults to 20 |
| `pageToken` | Opaque cursor from a previous response |

`matchedBy` tells you which rankings contributed: `exact`, `fts`, `vector`. When
`embeddingUsed` is `false`, `embeddingErrorCode` explains why and the results are
keyword-only — the UI surfaces the same thing as a banner. The snippet above is
shortened; the full response also carries `totalSize` and `nextPageToken`.

## 5. Sources

List the projections:

```bash
curl -s -G http://localhost:8081/api/memory/sources \
  -H "authorization: Bearer $TOKEN" \
  --data-urlencode 'kind=MEMORY_SOURCE_KIND_MEMO' \
  --data-urlencode 'pageSize=2'
```

Inspect one — chunk count, versions, detections, the stored text mode and
external exposure (timestamps and the creator are omitted; hashes are
shortened):

```bash
curl -s http://localhost:8081/api/memory/sources/MEMORY_SOURCE_KIND_MEMO/btYm8FKrt3EXqkhAqaobbc \
  -H "authorization: Bearer $TOKEN"
```

```json
{
  "source": {
    "kind": "MEMORY_SOURCE_KIND_MEMO",
    "uid": "btYm8FKrt3EXqkhAqaobbc",
    "space": "personal",
    "includeInMemory": true,
    "allowDreaming": true,
    "status": "MEMORY_SOURCE_STATUS_ACTIVE",
    "observedVersion": "1796229725",
    "originalHash": "beda73af…",
    "sanitizedHash": "beda73af…",
    "detections": []
  },
  "chunkCount": 2,
  "versionCount": 3,
  "detectedFields": 0,
  "storedAiText": "SANITIZED",
  "externalAiExposure": "SANITIZED",
  "derivedMemories": 0,
  "pendingJobs": 1,
  "embeddingCount": 2
}
```

Exclude it from memory, then put it back:

```bash
curl -s -X PATCH \
  http://localhost:8081/api/memory/sources/MEMORY_SOURCE_KIND_MEMO/btYm8FKrt3EXqkhAqaobbc \
  -H "authorization: Bearer $TOKEN" \
  -H 'content-type: application/json' \
  -d '{"includeInMemory": false}'
```

```json
{
  "kind": "MEMORY_SOURCE_KIND_MEMO",
  "uid": "btYm8FKrt3EXqkhAqaobbc",
  "includeInMemory": false,
  "allowDreaming": true,
  "status": "MEMORY_SOURCE_STATUS_EXCLUDED"
}
```

Excluding purges the stored AI text. Memories that cited the source are not
deleted: their evidence is re-checked, a memory with other usable evidence
becomes `partial`, and an active memory with none left turns `stale`.
`{"includeInMemory": true}` reverses it; the next pass rebuilds the projection
and can restore the memory. `{"allowDreaming": false}` only stops consolidation
from citing the source.

## 6. Memories

List with filters:

```bash
curl -s -G http://localhost:8081/api/memory/memories \
  -H "authorization: Bearer $TOKEN" \
  --data-urlencode 'statuses=MEMORY_STATUS_PROPOSED' \
  --data-urlencode 'query=lease'
```

Filters: `space`, repeated `statuses`, `reviewState`, `kind`, `origin`, `query`,
`pageSize`, `pageToken`.

Write one by hand. The request body **is the memory**, not a wrapper:

```bash
curl -s -X POST http://localhost:8081/api/memory/memories \
  -H "authorization: Bearer $TOKEN" \
  -H 'content-type: application/json' \
  -d '{
    "space": "personal",
    "kind": "MEMORY_KIND_FACT",
    "title": "Package locker code",
    "content": "The building locker code is 4417.",
    "confidence": 0.9
  }'
```

```json
{
  "memory": {
    "uid": "7c57bf11-935f-4086-b527-9456b1841697",
    "space": "personal",
    "kind": "MEMORY_KIND_FACT",
    "title": "Package locker code",
    "content": "The building locker code is 4417.",
    "status": "MEMORY_STATUS_ACTIVE",
    "reviewState": "MEMORY_REVIEW_STATE_APPROVED",
    "origin": "MEMORY_ORIGIN_MANUAL",
    "evidenceState": "MEMORY_EVIDENCE_STATE_SUPPORTED",
    "version": "1",
    "confidence": 0.9
  },
  "versions": [ … ]
}
```

A memory you create is approved immediately and records you as the actor; the
origin is `manual` so it is never confused with a model proposal.

Read one with its history and evidence:

```bash
curl -s http://localhost:8081/api/memory/memories/04e1595b-aad9-4cd9-bc8a-af4d50d479a3 \
  -H "authorization: Bearer $TOKEN"
```

Approve or reject a proposal. This is the only way a proposed memory becomes
active, and it requires `memory:write`:

```bash
curl -s -X POST \
  http://localhost:8081/api/memory/memories/<uid>:review \
  -H "authorization: Bearer $TOKEN" \
  -H 'content-type: application/json' \
  -d '{"approve": true, "note": "Correct, the lease does end in June."}'
```

Forget a memory. The record and its history stay auditable, and retrieval stops
returning it:

```bash
curl -s -X DELETE \
  http://localhost:8081/api/memory/memories/<uid> \
  -H "authorization: Bearer $TOKEN"
```

A memory exists in `PROPOSED` state after extraction or a dream run; without an
`extraction` or `dream` provider there is nothing to review, and `:review` on an
active memory is not the way to edit it (use `PATCH`).

## 7. Timeline, jobs and audit

```bash
curl -s -G http://localhost:8081/api/memory/timeline \
  -H "authorization: Bearer $TOKEN" \
  --data-urlencode 'pageSize=2'
```

```json
{
  "entries": [
    {
      "kind": "source",
      "uid": "btYm8FKrt3EXqkhAqaobbc",
      "title": "memo btYm8FKrt3EXqkhAqaobbc",
      "space": "personal",
      "status": "active",
      "detail": "memo",
      "time": "2026-12-02T16:45:30Z"
    },
    {
      "kind": "dream",
      "uid": "8162dc9b-12ce-4f37-883d-bdfb5f9468a6",
      "title": "Consolidation",
      "space": "personal",
      "status": "QUEUED",
      "detail": "QUEUED",
      "time": "2026-12-02T15:48:32Z"
    }
  ]
}
```

```bash
curl -s -G http://localhost:8081/api/memory/jobs \
  -H "authorization: Bearer $TOKEN" \
  --data-urlencode 'state=MEMORY_JOB_STATE_QUEUED'

curl -s -X POST \
  http://localhost:8081/api/memory/jobs/<uid>:retry \
  -H "authorization: Bearer $TOKEN"

curl -s -G http://localhost:8081/api/memory/audit \
  -H "authorization: Bearer $TOKEN" \
  --data-urlencode 'action=dream.queued'
```

Job filters: `kind`, `state`, `pageSize`, `pageToken`. Audit filters:
`targetKind`, `targetId`, `action`, `pageSize`, `pageToken`.

## 8. Dreaming

Queue a run for a space (`dream:execute`):

```bash
curl -s -X POST http://localhost:8081/api/memory/dreams \
  -H "authorization: Bearer $TOKEN" \
  -H 'content-type: application/json' \
  -d '{"space": "personal"}'
```

```json
{
  "uid": "8162dc9b-12ce-4f37-883d-bdfb5f9468a6",
  "space": "personal",
  "initiatedBy": "DREAM_INITIATION_MANUAL",
  "state": "DREAM_STATE_QUEUED",
  "memoryCount": 0,
  "proposalCount": 0
}
```

Read the schedule and proposals:

```bash
curl -s http://localhost:8081/api/memory/dream-config \
  -H "authorization: Bearer $TOKEN"
curl -s http://localhost:8081/api/memory/dream-proposals \
  -H "authorization: Bearer $TOKEN"
```

Apply or reject a proposal (`dream:approve`):

```bash
curl -s -X POST \
  http://localhost:8081/api/memory/dream-proposals/<uid>:review \
  -H "authorization: Bearer $TOKEN" \
  -H 'content-type: application/json' \
  -d '{"approve": true, "note": "Merge them."}'
```

With no `dream` provider enabled the run queues and waits; that is a
configuration state, not a failure.

## 9. Export and import

Export the derived layer:

```bash
curl -s http://localhost:8081/api/memory/export \
  -H "authorization: Bearer $TOKEN" \
  > memory-bundle.json
```

```json
{
  "data": "eyJzY2hlbWFWZXJzaW9uIjoxLC…",
  "filename": "memory-demo-20261202-170300.json",
  "summary": {
    "spaces": 1, "sources": 31, "sourceVersions": 33,
    "memories": 12, "memoryVersions": 13, "provenance": 0,
    "dreams": 1, "proposals": 0, "conflicts": 0,
    "observations": 0, "mentalModels": 0, "cognitionVersions": 0,
    "auditEvents": 17, "chunks": 0, "embeddings": 0,
    "hasVectors": false, "hasSettings": false
  }
}
```

`data` is the bundle itself, base64-encoded JSON — decode it to get the portable
file. Add `?includeVectors=true` to carry chunks and vectors as well.

Import accepts the bundle; two modes change how a direct import is restored.
Validate first (`validateOnly` reads the bundle, reports what it would write,
and changes nothing):

```bash
B64=$(jq -r .data memory-bundle.json)
jq -n --arg data "$B64" '{
  data: $data,
  mode: "MEMORY_RESTORE_MODE_IMPORTANT",
  validateOnly: true
}' > import-request.json

curl -s -X POST http://localhost:8081/api/memory/import \
  -H "authorization: Bearer $TOKEN" \
  -H 'content-type: application/json' \
  -d @import-request.json
```

```json
{
  "summary": { "spaces": 1, "sources": 31, "memories": 12, "…": 0 },
  "imported": false,
  "warnings": []
}
```

Set `"validateOnly": false` to write; `imported` becomes `true` and `report`
lists what was written. Import merges by identifier and never deletes existing
data. The modes:

| Mode | Restores |
| --- | --- |
| `MEMORY_RESTORE_MODE_IMPORTANT` (default) | Memories, provenance, dreams, observations, audit; vectors are rebuilt |
| `MEMORY_RESTORE_MODE_FULL` | Everything, including vectors that match the destination's embedding generation |

`MEMORY_RESTORE_MODE_NONE` is the account archive's "Memos only, skip memory"
choice: the archive import restores canonical memos and skips its memory bundle.
A direct memory bundle has no canonical memos, so `/api/memory/import` treats
`NONE` like `IMPORTANT`; use `IMPORTANT` or `FULL` explicitly.

## 10. Re-project everything

Force a full reconciliation pass over memos, tasks and calendar events:

```bash
curl -s -X POST http://localhost:8081/api/memory:reconcile \
  -H "authorization: Bearer $TOKEN" \
  -H 'content-type: application/json' -d '{}'
```

```json
{"projectedCount": 31, "changedCount": 0, "deletedCount": 0, "failedCount": 0}
```

The server already reconciles on startup and on a five-minute safety pass; this
endpoint is for scripts and for repairing an instance after a restore.

## 11. Pagination and errors

List endpoints take `pageSize` and return `nextPageToken` when more exists. Pass
it back as `pageToken`; do not build cursors yourself.

Errors use the gRPC code in a JSON envelope:

```json
{"code": 5, "message": "Not Found", "details": []}
```

Common codes: `3` invalid argument, `5` not found, `7` permission denied
(missing scope or space), `16` unauthenticated.

## 12. From an MCP client

The same operations are exposed as MCP tools, so an agent can read memories
without a bespoke integration. See the [MCP guide](mcp.md); the tool names are
`memory_search_memory`, `memory_list_memories`, `memory_create_memory` and so
on.
