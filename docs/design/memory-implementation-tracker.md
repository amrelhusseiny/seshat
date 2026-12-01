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

- [ ] Runtime provider config (kind, base URL, model, dimensions, batch,
      concurrency, RPM, timeout, retries), credentials encrypted at rest and
      excluded from export.
- [ ] Central gateway: token bucket, global and per-operation concurrency,
      batching, timeout, retries with backoff+jitter, pause/resume, usage
      accounting, structured error classes.
- [ ] OpenAI-compatible embeddings provider; fake provider for tests.
- [ ] Job worker for `embed`; `COMPLETED_WITH_ERRORS` partial-success model.
- [ ] Processing API and Overview UI.

## Phase 3 — generations, cache, hybrid retrieval

- [ ] Embedding generations and content-addressed cache; vectors rebuildable.
- [ ] Exact + FTS5/BM25 + vector + filters, fused by reciprocal rank.
- [ ] `MemoryService` search/read/CRUD; Explorer and Search UI.

## Phase 4 — extraction, memories, provenance

- [ ] LLM extraction behind the gateway, sanitized text only.
- [ ] Memories, versions, provenance links, observation tiers.
- [ ] Source invalidation and dependency analysis; conflicts.

## Phase 5 — dreaming

- [ ] Experience → consolidation → verification → proposal.
- [ ] Review workflow, approval policy per space and memory type.
- [ ] Dream schedule (manual, nightly, scoped) and budget controls.

## Phase 6 — scoped MCP

- [ ] PAT scopes and space allowlists, revocable and expiring.
- [ ] Memory/dream tools in the curated MCP catalog; MCP audit.
- [ ] Identical authorization for GUI, API and MCP.

## Phase 7 — portable export/import

- [ ] Versioned bundle with canonical, derived-important and
      derived-rebuildable sections.
- [ ] Full, memory-without-vectors, and canonical-only restore modes.
- [ ] Provider config exported without credentials; round-trip test.

## Phase 8 — optional engine and hardening

- [ ] `MemoryEngine` interface and internal implementation.
- [ ] Hindsight adapter behind the interface, disabled by default.
- [ ] Failure injection, migration and performance validation.

## Phase log

| Phase | Commit | Notes |
| --- | --- | --- |
| 0–1 | `7607bfc6d` | Schema v1, projection, sanitizer, chunker, audit, jobs, reconciler, MemoryService, startup and five-minute reconcile. Phase 1 review gate: proceed to Phase 2 only after approval. |
