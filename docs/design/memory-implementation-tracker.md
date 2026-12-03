# Memory subsystem — implementation tracker

Status of the long-term memory work. Update this file at the end of each phase,
before the phase commit, so the repository itself records what is done, what is
next, and what is deliberately deferred.

Scope: nine phases (0–8). Each phase is shippable and is committed and pushed
on its own.

Legend: `[x]` done and tested, `[~]` partially done, `[ ]` not started,
`[!]` blocked on a decision, `[-]` deliberately out of scope.

## Phase 0 — memory.db foundation

- [x] `core/memory` package with its own SQLite database, WAL, busy timeout.
- [x] Embedded migration framework with `schema_migration` and per-file
      transactions; reopening is idempotent.
- [x] `VACUUM INTO` backup that includes committed WAL pages.
- [x] Schema v1: `memory_space`, `source`, `source_version`, `chunk`, `job`,
      `audit_event`.
- [x] Audit append-only enforced by triggers, not only by convention.
- [x] Fake-provider seam is not needed yet; no provider code exists.

## Phase 1 — projection, sanitize, chunk, audit, jobs

- [x] Memory spaces; `personal` created on open; Memos spaces map to
      `space-<uid>` so a boundary is never widened silently.
- [x] Source projection for memos, tasks and calendar events.
- [x] Source versioning by observed version + sanitized hash, with original
      and sanitized hashes, sanitizer version and detection counts.
- [x] Sanitizer: IBAN mod-97, Luhn cards, JWT, PEM keys, provider key formats,
      bearer tokens, credential assignments, configurable patterns.
- [x] Deterministic blank-line chunker with rune-based long-paragraph split and
      content-addressed chunk hashes.
- [x] Include-in-memory / allow-dreaming flags, exclusion purges chunk text and
      supersedes queued jobs.
- [x] Deletion tombstones the projection, purges AI text and keeps provenance
      anchors; dependency analysis over derived memories lands with Phase 4.
- [x] Persisted job state machine, obsolete-version suppression and a
      current-version check before dispatch.
- [x] Append-only audit for source create/update/delete/exclude/include.
- [x] Full reconciliation pass plus per-object hooks.
- [x] `MemoryService` over Connect/gRPC-Gateway: overview, spaces, sources,
      inspection, source controls, jobs, audit, reconcile.
- [x] Server opens `memory.db` beside the data directory, runs one startup
      reconcile and a five-minute safety pass, and closes the database on
      shutdown.
- [x] Write hooks schedule a bounded, off-request-path projection after memo,
      task and calendar mutations; the periodic pass repairs anything missed.
- [x] Demo verification: 25 sources projected from the showcase data; a memo
      containing an IBAN, a card and a token reported three detections, stored
      sanitized text, no external exposure, and purged its chunks immediately
      when excluded and again when deleted.

### Phase 1 deviations, recorded

- Per-write projection runs only for the object just written (and its memo
  twin for tasks/events); a full pass every five minutes catches anything a
  process restart or a crash dropped. No provider work exists yet.
- `external_ai_exposure` is always `NONE` in Phase 1 because no provider call
  exists. The field is already in the inspection response so Phase 2 changes
  only its value.
- Audit listing is append-only and payload-free. Per-user filtering uses the
  event actor and the target source's creator; per-token scoping arrives with
  Phase 6.

## Phase 2 — provider gateway and embeddings

- [x] Runtime provider config per role (embedding, extraction, dream): provider,
      base URL, model, dimensions, batch, max concurrency, RPM, timeout,
      retries, worker count, enabled, generation.
- [x] Credentials are never stored: `memory.db` keeps only the name of the
      environment variable, so a database or bundle cannot leak a key.
- [x] Central gateway in `core/memory/provider`: one concurrency budget per
      configured provider, optional token-bucket rate limit, batching, per
      attempt timeout, retries with exponential backoff and jitter, `Retry-After`
      support, cancellation, usage accounting and health tracking.
- [x] Structured error classes: RATE_LIMITED, AUTHENTICATION_FAILED,
      PROVIDER_UNAVAILABLE, TIMEOUT, NETWORK_ERROR, INVALID_REQUEST,
      INVALID_RESPONSE, MODEL_UNAVAILABLE, CONTEXT_LIMIT, QUOTA_EXCEEDED,
      CANCELLED, UNKNOWN. Only 429, timeout, network and 5xx errors retry.
- [x] OpenAI-compatible embeddings and chat completions; deterministic fake
      provider for tests and the demo.
- [x] Durable embed worker: claims jobs, re-checks the source version before
      dispatch, embeds only sanitized chunks, records terminal and retry states.
- [x] Interrupted `RUNNING` jobs are requeued at startup.
- [x] Supervisor starts, stops and restarts workers when configuration changes,
      without a restart.
- [x] Embedding generations and a content-addressed cache keyed by text hash,
      provider, model, dimensions and generation. Changing provider, model or
      dimensions deletes old vectors, clears the cache and queues every source.
- [x] Exclusion and deletion remove vectors through `ON DELETE CASCADE` and
      prune cache entries no remaining vector references.
- [x] `MemoryService` provider surface: list/get/update/test, admin-only for
      writes and tests; overview and source inspection report vector counts.
- [x] Tests: classification, retry/no-retry, concurrency ceiling, usage and
      health, deterministic fake vectors, cache reuse across sources, obsolete
      job suppression without a provider call, exhausted-attempt failure,
      exclusion propagation, API permissions and credential redaction.
- [x] Demo verification: the live memory.db migrated from schema v1 to v2 in
      place; enabling the fake provider embedded all 25 chunks within one
      supervisor interval and the provider test answered with 32 dimensions.

### Phase 2 deviations, recorded

- Credentials can now be saved from **Memory → Settings**. They are encrypted
  with AES-256-GCM under `memory.db.key`, a separate owner-only key file beside
  the database, so a database copy or export carries no usable secret. The
  `credential_env` variable remains as a fallback, and a saved key wins. Renaming
  the key file or losing it makes saved keys undecryptable; the interface asks
  for them again instead of silently calling a provider unauthenticated.
- Pause and resume are the `enabled` flag. Disabling stops worker dispatch while
  queued jobs stay durable; re-enabling starts the supervisor again and
  backfills sources whose chunks have no vector in the current generation.
- `COMPLETED_WITH_ERRORS` is not used yet: an embedding job is all-or-nothing
  for one source version. The state arrives with extraction, where one chunk can
  fail while the rest commit.
- The Processing screen is part of the Phase 7 GUI. Its API is complete now:
  jobs, errors, usage, health, retries and vector counts.
- Generation and cache work moved from Phase 3 into Phase 2, because a vector
  stored without its generation could be mixed with another model's output.

## Phase 3 — retrieval

- [x] Exact + FTS5/BM25 + vector + filters, fused by reciprocal rank.
- [x] `MemoryService.SearchMemory` with the same authorization as sources: a
      user searches their own evidence, an administrator searches everything.
- [x] FTS index over sanitized chunks is kept by triggers, so exclusion and
      deletion remove searchable text in the same statement.
- [x] Search does not require an embedding provider; a failing provider loses
      only the vector ranking and its error class is reported.
- [~] Explorer and Search UI are built in Phase 7 with the rest of the Memory
      section, so the navigation is designed once rather than twice.

### Phase 3 deviations, recorded

- Memory CRUD moved to Phase 4, where derived memories first exist. Phase 3
  therefore ships retrieval, the search API and its tests.
- Search uses one shared gateway per provider role (`BuildGateway` caches by
  configuration hash). A per-request gateway would have doubled the allowed
  concurrency.
- Reciprocal rank fusion weights exact matches 3 and identifiers 40, so an IP,
  CVE, UUID or ticket number cannot lose to a semantically similar paragraph.

## Phase 4 — extraction, memories, provenance

- [x] LLM extraction behind the gateway, sanitized chunks only, with a system
      prompt that treats the excerpt as data and forbids secrets.
- [x] Evidence verifier: an answer citing an excerpt that does not exist is
      rejected and the job fails; nothing is stored.
- [x] Memories with versions, provenance to source versions, confidence,
      status, review state and auto/manual origin.
- [x] Extracted and dreamed memories arrive as proposals. Nothing a model writes
      is active before a person approves it.
- [x] Every change is a new version; removal is a status with an audit event.
- [x] Dependency analysis: losing one source marks a memory partial, losing the
      last marks it stale, and returning evidence restores an approved memory.
- [x] Memory API: list, get with history and evidence, create, update, delete
      and review, scoped to the creator unless the caller is an administrator.
- [x] External exposure is recorded per source once sanitized text has actually
      reached a provider, and source inspection reports derived memory counts.
- [x] A job whose work partly committed is `COMPLETED_WITH_ERRORS`, never
      `DONE`.
- [x] Tests: versioning, review, evidence validation, deletion dependency
      chain, re-sanitizing model output, obsolete-job suppression, invalid
      evidence rejection, idempotent retry, partial success.

### Phase 4 deviations, recorded

- Approving an extracted memory is a review action, not a new version. Versions
  record content; status transitions are audit events with before and after
  values. The history is complete either way.
- Conflicts are represented by a `contradicts` evidence relation from the
  start. Conflict proposals arrive in Phase 5, where dreaming can detect them.
- A memory cites source versions rather than chunk ids alone, because chunks are
  disposable and are deleted when a source is excluded. The chunk id is kept
  when it is still meaningful.
- Extraction is queued for every projected version even when no provider is
  configured, so enabling AI later does not require reprocessing history.

## Phase 5 — dreaming

- [x] Experience → consolidation → verification → proposal: deterministic
      selection, one bounded model pass, and a verifier that rejects an answer
      citing a memory or excerpt the batch did not contain.
- [x] Proposals cover add, update, obsolete, merge, conflict, observation and
      mental model. Nothing is applied until a person approves it.
- [x] Review re-verifies evidence usability and the target memory version, so a
      dream can never overwrite an edit made after it ran.
- [x] A dream is confined to one space and one creator. A proposal cannot name a
      memory or cite evidence outside that scope.
- [x] Observations and mental models are separate layers with their own
      history, evidence and stale/restore rules. Source loss reaches them in the
      same transaction as the memory reconciliation.
- [x] Conflicts are recorded, never auto-resolved: both memories stay visible
      until a person resolves or dismisses the contradiction.
- [x] Dream schedule: manual, nightly and scoped runs, with an hourly window, a
      minimum interval and memory/batch budgets. Scheduling requires an enabled
      dream provider, so a disabled AI never fills the queue.
- [x] Dream worker through the provider gateway: one durable job per run,
      retry with backoff on transient errors, `COMPLETED_WITH_ERRORS` when a
      later batch fails after proposals were stored.
- [x] API and Connect surface: run, list, get, proposal review, conflicts,
      observations, mental models and the schedule. Callers see their own
      dreams; an administrator sees all.
- [x] Tests: candidate rotation and scope, proposal verification against the
      batch, approval of every kind, version guard, conflict recording,
      cognition reconciliation, stale and restored evidence, scheduler
      idempotency, provider failure handling and batch budgets.

### Phase 5 deviations, recorded

- There is no per-space approval policy yet. Every dream action becomes a
  proposal, which is the strictest policy; a space-level auto-approval setting
  needs a product decision about which operations are safe to apply unattended.
- Merging marks absorbed memories obsolete instead of deleting them, and the
  merged memory keeps every citation. History stays readable end to end.
- A conflict approval records an open conflict and changes neither memory. The
  resolution is a separate, audited decision.
- The scheduler checks the server-local hour and the minimum interval, and
  enumerates (space, creator) pairs from approved memories. It never mixes two
  people's evidence in one prompt.

## Phase 6 — scoped MCP

- [x] Personal access tokens carry additive memory capabilities:
      `memory:read`, `memory:write`, `memory:reflect`, `dream:read`,
      `dream:execute` and `dream:approve`. A token with no scopes can use every
      ordinary endpoint and no memory endpoint; a signed-in session is not a
      token and keeps the account's access.
- [x] Tokens carry a memory-space allowlist. One allowed space is implied when a
      request omits the space; several must be named explicitly, so a request
      can never silently mix spaces. A space-limited token cannot create a new
      space or read another space's memories, sources, jobs or dreams.
- [x] Tokens stay revocable and expiring through the existing store. Memory
      capability changes are audited as `token.created` and `token.revoked`
      with scopes and expiry, never the secret or its hash.
- [x] Curated MCP catalog includes the memory and dream operations the API
      exposes: overview, spaces, sources and controls, search, memories and
      review, jobs and retry, audit, conflicts, observations, mental models,
      dreams, proposals and the dream schedule. The catalog listing does not
      grant a scope; the same handler check refuses without it.
- [x] MCP calls are marked at the adapter and audited with interface `mcp`, so
      the audit answers which door a change came through.
- [x] One authorization path: GUI, REST/Connect and MCP reach the same
      `MemoryService` handlers and the same scope/space checks.
- [x] Tests: scope gating per capability, write not implying read, dream
      execution not implying approval, token minting refused for tokens,
      single/multi-space behavior, foreign-space reads rejected, MCP audit
      interface, PAT scopes and spaces surviving authentication, and token
      lifecycle audit.

## Phase 7 — portable export/import

- [x] Versioned bundle (`memos-memory-bundle` 1.0) with canonical,
      derived-important and derived-rebuildable sections. Records are keyed by
      uid and source reference, never by a numeric id, so a bundle restores
      into any account; a uid owned by someone else becomes a stable derived
      copy instead of an overwrite.
- [x] The bundle travels inside the existing Memos archive as one JSON entry.
      The manifest says which sections it carries, and the import plan and
      report expose the memory counts before and after the restore.
- [x] Full, memory-without-vectors and canonical-only restore modes. Vectors
      restore only when they match the destination embedding generation and are
      otherwise reported as skipped and rebuilt by the workers.
- [x] Provider settings export only through the admin settings section and
      never carry a credential: the credential environment variable name is
      removed on export and not overwritten on import.
- [x] One Memory page in the existing visual language: overview, search,
      memories with versions and evidence, timeline, sources with per-source
      inclusion, dreams and proposals, conflicts, observations and mental
      models, jobs, audit, provider and dream settings, and portability.
- [x] Per-memo "Include in Memory" and "Allow Dreaming" controls in the memo
      action menu change only the projection in `memory.db`.
- [x] Token creation offers the memory scopes and a space allowlist.
- [x] Curated MCP catalog carries the timeline, export and import operations
      too, under the same scope checks.
- [x] Tests: bundle round trip into another account, idempotent re-import,
      vectors on request, no credential on export, foreign format rejected,
      timeline merge, archive plan/report with memory, canonical-only restore,
      space-limited tokens refused, and the Memory route behind authentication.

## Phase 8 — optional engine and hardening

- [x] `MemoryEngine` interface with three operations: retain a memory, recall a
      page of hits, reflect for consolidation. It lives in `core/memory`; the
      built-in implementation is `core/memory/engine`, and the API now reaches
      search and dreaming through the interface.
- [x] Hindsight adapter behind the interface, disabled by default. It is
      selected only when `MEMOS_MEMORY_ENGINE=hindsight`, reads its base URL
      from `HINDSIGHT_BASE_URL` and its credential from the variable named by
      `HINDSIGHT_CREDENTIAL_ENV` (default `HINDSIGHT_API_KEY`), and validates
      every answer: an empty uid or dream uid is a protocol error, never a
      success.
- [x] Every Hindsight request travels through the provider gateway's
      concurrency budget, rate limit, timeout, retry policy and health tracking.
      The gateway gained one JSON operation path for this; no engine opens its
      own network path.
- [x] Failure injection: a broken embedding provider loses only the vector
      signal; a failing engine falls back to the local index and the local dream
      queue; an authentication failure is classified and not retried.
- [x] Migration validation: embedded migrations must be ordered and uniquely
      versioned, reopening keeps the schema version, and retained memories and
      evidence survive the reopen.
- [x] Performance validation: `BenchmarkCoreRecall` over 500 projected memos
      answers in about 6.5 ms per hybrid query on the development machine with
      no vector provider; the benchmark is in `core/memory/engine`.
- [x] Tests: engine retain/recall/reflect, provenance written with the memory,
      recall with a broken provider, failing-engine API fallback, local dream
      fallback, Hindsight request shape and auth header, incomplete answers
      refused, provider failure classified, engine off by default, config
      errors, and migration ordering.

## Phase log

| Phase | Commit | Notes |
| --- | --- | --- |
| 0–1 | `06c098df1` | Schema v1, projection, sanitizer, chunker, audit, jobs, reconciler, MemoryService, startup and five-minute reconcile. Phase 1 review gate: proceed to Phase 2 only after approval. |
| 2 | `65194e96e` | Provider gateway, structured errors, retries, fake provider, generations, content-addressed cache, durable embed worker and supervisor, provider API, credentials by environment only. |
| 3 | `6623f27ba` | Hybrid retrieval: exact, FTS5/BM25 and vector ranking fused by reciprocal rank, identifiers weighted, search never blocked by an embedding failure. |
| 4 | `38b2236ef` | Extraction, memories, versions, provenance, review, evidence reconciliation, partial success and the memory API. |
| 5 | `fa9b63192` | Dreaming: durable runs, deterministic candidates, verified proposals, review and version guards, conflicts, observations and mental models, nightly schedule, dream API. |
| 6 | `da0bcfd52` | Scoped MCP: capability PATs with memory-space allowlists, one authorization path for GUI/REST/MCP, curated memory and dream tools, MCP audit, token lifecycle audit. |
| 7 | `be3fcb8d6` | Portable memory bundle in the Memos archive, restore modes, Memory page, per-memo memory controls, scoped token dialog, timeline/export/import over MCP. |
| 8 | `f1101e3f7` | MemoryEngine interface and built-in engine, optional Hindsight adapter through the provider gateway, local fallbacks, migration and performance validation. |
