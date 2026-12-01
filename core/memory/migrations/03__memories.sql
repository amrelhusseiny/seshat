-- Memory database, schema version 4: derived memories, their history and their
-- provenance.
--
-- A memory is never the source of truth. It is a derived statement whose every
-- version cites the evidence it came from. Nothing here is silently
-- overwritten: a correction writes a new memory_version row, and a removal is a
-- status change with an audit event.
--
-- The content column holds sanitized text only. Extraction reads sanitized
-- chunks and its output is sanitized again, so a model cannot reintroduce a
-- sensitive value that detection removed.

-- external_exposure records that a provider has actually seen sanitized text
-- for this source. It is the answer to "has this ever left the device?".
ALTER TABLE source ADD COLUMN external_exposure TEXT NOT NULL DEFAULT 'NONE'
  CHECK (external_exposure IN ('NONE', 'SANITIZED'));

CREATE TABLE memory (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  -- A memory inherits the scope of its evidence. It is never wider.
  space_id INTEGER NOT NULL REFERENCES memory_space(id),
  -- The person whose evidence produced it. Visibility follows it.
  creator_id INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL CHECK (kind IN ('fact', 'preference', 'event', 'relationship', 'profile', 'note')),
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN
    ('proposed', 'active', 'stale', 'obsolete', 'removed', 'rejected')) DEFAULT 'proposed',
  review_state TEXT NOT NULL CHECK (review_state IN ('unreviewed', 'approved', 'rejected')) DEFAULT 'unreviewed',
  confidence REAL NOT NULL DEFAULT 0 CHECK (confidence >= 0 AND confidence <= 1),
  origin TEXT NOT NULL CHECK (origin IN ('manual', 'extraction', 'dream', 'import')),
  -- supported: every citing source is usable. partial: some evidence is gone.
  -- unsupported: no usable evidence remains; the memory is stale.
  evidence_state TEXT NOT NULL CHECK (evidence_state IN
    ('supported', 'partial', 'unsupported')) DEFAULT 'supported',
  version INTEGER NOT NULL DEFAULT 1,
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL,
  last_confirmed_ts BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_memory_space ON memory(space_id, status);
CREATE INDEX idx_memory_status ON memory(status, review_state);
CREATE INDEX idx_memory_kind ON memory(kind, status);

-- memory_version keeps the full history. "Before" is never lost.
CREATE TABLE memory_version (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  memory_id INTEGER NOT NULL REFERENCES memory(id) ON DELETE CASCADE,
  version INTEGER NOT NULL,
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  status TEXT NOT NULL,
  confidence REAL NOT NULL,
  change_kind TEXT NOT NULL CHECK (change_kind IN
    ('create', 'update', 'correct', 'review', 'merge', 'obsolete', 'remove', 'stale', 'restore')),
  actor_kind TEXT NOT NULL CHECK (actor_kind IN ('user', 'model', 'dream', 'import', 'system')),
  actor_id TEXT NOT NULL DEFAULT '',
  -- The model that produced this version, when it was not a person.
  model TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  created_ts BIGINT NOT NULL,
  UNIQUE (memory_id, version)
);

CREATE INDEX idx_memory_version_memory ON memory_version(memory_id, version);

-- memory_provenance ties one memory version to the exact evidence it cited.
-- The source version is the anchor, not the chunk: chunks are rebuildable and
-- their ids change, while a source_version row survives.
CREATE TABLE memory_provenance (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  memory_id INTEGER NOT NULL REFERENCES memory(id) ON DELETE CASCADE,
  memory_version INTEGER NOT NULL,
  source_id INTEGER NOT NULL REFERENCES source(id),
  source_version_id INTEGER NOT NULL REFERENCES source_version(id) ON DELETE CASCADE,
  chunk_id INTEGER REFERENCES chunk(id) ON DELETE SET NULL,
  relation TEXT NOT NULL CHECK (relation IN ('supports', 'contradicts')) DEFAULT 'supports',
  created_ts BIGINT NOT NULL,
  UNIQUE (memory_id, memory_version, source_version_id, relation)
);

CREATE INDEX idx_memory_provenance_memory ON memory_provenance(memory_id, memory_version);
CREATE INDEX idx_memory_provenance_source ON memory_provenance(source_id);
CREATE INDEX idx_memory_provenance_version ON memory_provenance(source_version_id);

-- The job table gains COMPLETED_WITH_ERRORS, the honest state for a job whose
-- work partly committed. SQLite cannot alter a CHECK constraint, so the table
-- is rebuilt in place; ids, uids and history are preserved.
CREATE TABLE job_rebuilt (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  kind TEXT NOT NULL CHECK (kind IN ('embed', 'extract', 'dream', 'reindex')),
  source_id INTEGER REFERENCES source(id) ON DELETE CASCADE,
  source_version TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL
    CHECK (state IN ('QUEUED', 'RUNNING', 'RETRY_WAIT', 'DONE', 'FAILED', 'SUPERSEDED',
      'CANCELLED', 'COMPLETED_WITH_ERRORS'))
    DEFAULT 'QUEUED',
  attempts INTEGER NOT NULL DEFAULT 0,
  next_run_ts BIGINT NOT NULL DEFAULT 0,
  error_code TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  correlation_id TEXT NOT NULL DEFAULT '',
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL
);

INSERT INTO job_rebuilt (id, uid, kind, source_id, source_version, state, attempts,
  next_run_ts, error_code, error_message, correlation_id, created_ts, updated_ts)
SELECT id, uid, kind, source_id, source_version, state, attempts,
  next_run_ts, error_code, error_message, correlation_id, created_ts, updated_ts
FROM job;

DROP TABLE job;
ALTER TABLE job_rebuilt RENAME TO job;

CREATE INDEX idx_job_state_next ON job(state, next_run_ts, id);
CREATE INDEX idx_job_source ON job(source_id, kind, state);

-- The audit log gains the "model" actor, so a derived change names the model
-- that produced it rather than an anonymous agent. Rebuilding keeps the ids,
-- the rows and the append-only triggers.
CREATE TABLE audit_event_rebuilt (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts BIGINT NOT NULL,
  actor_kind TEXT NOT NULL CHECK (actor_kind IN ('user', 'agent', 'model', 'dream', 'system', 'import')),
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

INSERT INTO audit_event_rebuilt (id, ts, actor_kind, actor_id, interface, action, target_kind,
  target_id, before_hash, after_hash, detail, correlation_id)
SELECT id, ts, actor_kind, actor_id, interface, action, target_kind,
  target_id, before_hash, after_hash, detail, correlation_id
FROM audit_event;

DROP TABLE audit_event;
ALTER TABLE audit_event_rebuilt RENAME TO audit_event;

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
