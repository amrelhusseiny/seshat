-- Memory database, schema version 1.
--
-- This database is a first-class portable artifact: spaces, source
-- projections, source versions, audit events and (in later migrations)
-- memories, provenance and dreams survive export and import. Chunks are the
-- only table here whose rows are derived and rebuildable; they are marked as
-- such in the export manifest.
--
-- Timestamps are Unix seconds, matching the Memos schema.
-- Secrets never appear in this database: detection records counts and kinds
-- only, and the text stored for AI is the sanitized representation.

-- memory_space is the boundary evidence and derived memories belong to.
-- Spaces are logical; they are not the same as Memos Spaces, though a Memos
-- Space can map to one. The default "personal" space is created on open.
CREATE TABLE memory_space (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL UNIQUE,
  description TEXT NOT NULL DEFAULT '',
  archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL
);

-- source projects one authoritative object into the memory system. It never
-- stores the object's text: Memos keeps that. The hashes say which version of
-- the source was last seen, and the flags decide whether AI may use it.
CREATE TABLE source (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL CHECK (kind IN ('memo', 'task', 'calendar', 'external')),
  source_uid TEXT NOT NULL,
  space_id INTEGER NOT NULL REFERENCES memory_space(id),
  creator_id INTEGER NOT NULL DEFAULT 0,
  -- observed_version is the source's own version marker: updated_ts for
  -- Memos objects, or the content hash for external documents.
  observed_version TEXT NOT NULL DEFAULT '',
  original_hash TEXT NOT NULL DEFAULT '',
  sanitized_hash TEXT NOT NULL DEFAULT '',
  sanitizer_version INTEGER NOT NULL DEFAULT 0,
  -- JSON array of detected sensitive kinds and counts. Values are never stored.
  detections TEXT NOT NULL DEFAULT '[]',
  include_in_memory INTEGER NOT NULL DEFAULT 1 CHECK (include_in_memory IN (0, 1)),
  allow_dreaming INTEGER NOT NULL DEFAULT 1 CHECK (allow_dreaming IN (0, 1)),
  status TEXT NOT NULL CHECK (status IN ('active', 'excluded', 'deleted')) DEFAULT 'active',
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL,
  last_indexed_ts BIGINT NOT NULL DEFAULT 0,
  UNIQUE (kind, source_uid)
);

CREATE INDEX idx_source_space ON source(space_id, status, kind);
CREATE INDEX idx_source_status ON source(status, kind);

-- source_version records one observed version of a source by hash. It keeps
-- no sanitized text: the representation lives in chunk, which is disposable.
-- A version row is the anchor provenance refers to, so it survives even after
-- the source is deleted.
CREATE TABLE source_version (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  source_id INTEGER NOT NULL REFERENCES source(id) ON DELETE CASCADE,
  version TEXT NOT NULL,
  original_hash TEXT NOT NULL,
  sanitized_hash TEXT NOT NULL,
  sanitizer_version INTEGER NOT NULL,
  detections TEXT NOT NULL DEFAULT '[]',
  processing_state TEXT NOT NULL DEFAULT 'PENDING'
    CHECK (processing_state IN ('PENDING', 'INDEXED', 'FAILED', 'SUPERSEDED')),
  created_ts BIGINT NOT NULL,
  UNIQUE (source_id, version)
);

CREATE INDEX idx_source_version_hash ON source_version(sanitized_hash);

-- chunk holds the sanitized text the memory system is allowed to process.
-- These rows are derived: they are deleted when a source is excluded, edited
-- or removed, and rebuilt by re-reading the source. Export treats them as
-- rebuildable cache, not as archive content.
CREATE TABLE chunk (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  source_id INTEGER NOT NULL REFERENCES source(id) ON DELETE CASCADE,
  source_version_id INTEGER NOT NULL REFERENCES source_version(id) ON DELETE CASCADE,
  ordinal INTEGER NOT NULL,
  text TEXT NOT NULL,
  text_hash TEXT NOT NULL,
  start_offset INTEGER NOT NULL,
  end_offset INTEGER NOT NULL,
  created_ts BIGINT NOT NULL,
  UNIQUE (source_version_id, ordinal)
);

CREATE INDEX idx_chunk_text_hash ON chunk(text_hash);
CREATE INDEX idx_chunk_source ON chunk(source_id);

-- job is the durable processing queue. A job names the exact source version
-- it was created for, so a worker can prove the version is still current
-- before spending a provider request. A newer version supersedes older
-- queued or running jobs for the same source.
CREATE TABLE job (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  kind TEXT NOT NULL CHECK (kind IN ('embed', 'extract', 'dream', 'reindex')),
  source_id INTEGER REFERENCES source(id) ON DELETE CASCADE,
  source_version TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL
    CHECK (state IN ('QUEUED', 'RUNNING', 'RETRY_WAIT', 'DONE', 'FAILED', 'SUPERSEDED', 'CANCELLED'))
    DEFAULT 'QUEUED',
  attempts INTEGER NOT NULL DEFAULT 0,
  next_run_ts BIGINT NOT NULL DEFAULT 0,
  -- Only a classified, non-sensitive code and message may be stored here.
  error_code TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  correlation_id TEXT NOT NULL DEFAULT '',
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL
);

CREATE INDEX idx_job_state_next ON job(state, next_run_ts, id);
CREATE INDEX idx_job_source ON job(source_id, kind, state);

-- audit_event is append-only. Triggers make that a database invariant, not a
-- convention. Detail carries identifiers and hashes, never source text.
CREATE TABLE audit_event (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts BIGINT NOT NULL,
  actor_kind TEXT NOT NULL CHECK (actor_kind IN ('user', 'agent', 'dream', 'system', 'import')),
  actor_id TEXT NOT NULL DEFAULT '',
  interface TEXT NOT NULL CHECK (interface IN ('gui', 'api', 'mcp', 'worker', 'system', 'import')),
  action TEXT NOT NULL,
  target_kind TEXT NOT NULL,
  target_id TEXT NOT NULL,
  before_hash TEXT NOT NULL DEFAULT '',
  after_hash TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT '{}',
  correlation_id TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_audit_target ON audit_event(target_kind, target_id, id);
CREATE INDEX idx_audit_ts ON audit_event(ts, id);

CREATE TRIGGER audit_event_append_only_update
BEFORE UPDATE ON audit_event
BEGIN
  SELECT RAISE(ABORT, 'audit_event is append-only');
END;

CREATE TRIGGER audit_event_append_only_delete
BEFORE DELETE ON audit_event
BEGIN
  SELECT RAISE(ABORT, 'audit_event is append-only');
END;
