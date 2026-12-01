-- Memory database, schema version 5: dreaming and the cognition layer.
--
-- Dreaming consolidates what extraction already recorded. It never reads
-- authoritative Memos text: it reads sanitized memories and the sanitized
-- chunks they cite. Every proposal cites evidence, a verifier checks that the
-- evidence exists and belongs to the same space, and nothing is applied until a
-- person approves it.
--
-- The tables below separate three things on purpose:
--   dream             one consolidation run (manual, scheduled or scoped)
--   dream_proposal    one proposed operation, with its evidence and decision
--   memory_conflict   an acknowledged contradiction that a person chooses how
--                     to settle; a dream never deletes a side of it itself
-- Observations and mental models are the cognition layer: statements about
-- patterns, hypotheses and reflections, each with the same evidence discipline.

-- Dreams rotate through memories instead of revisiting the same ones. The
-- timestamp makes candidate selection deterministic and progressive.
ALTER TABLE memory ADD COLUMN last_dream_ts BIGINT NOT NULL DEFAULT 0;

-- A dream job needs to name its dream row. Jobs carry a small JSON payload
-- instead of gaining a column per work type.
ALTER TABLE job ADD COLUMN payload TEXT NOT NULL DEFAULT '{}';

CREATE TABLE dream (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  -- A dream is always confined to one space and one person. It can never widen
  -- the audience of the evidence it reads.
  space_id INTEGER NOT NULL REFERENCES memory_space(id),
  creator_id INTEGER NOT NULL,
  initiated_by TEXT NOT NULL CHECK (initiated_by IN ('manual', 'scheduled', 'scoped')),
  state TEXT NOT NULL CHECK (state IN
    ('QUEUED', 'RUNNING', 'COMPLETED', 'COMPLETED_WITH_ERRORS', 'FAILED', 'CANCELLED', 'SUPERSEDED'))
    DEFAULT 'QUEUED',
  model TEXT NOT NULL DEFAULT '',
  -- The scope is a list of memory uids; empty means every eligible memory.
  scope TEXT NOT NULL DEFAULT '{}',
  memory_count INTEGER NOT NULL DEFAULT 0,
  batch_count INTEGER NOT NULL DEFAULT 0,
  proposal_count INTEGER NOT NULL DEFAULT 0,
  input_units INTEGER NOT NULL DEFAULT 0,
  output_units INTEGER NOT NULL DEFAULT 0,
  error_code TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  job_id INTEGER,
  created_ts BIGINT NOT NULL,
  started_ts BIGINT NOT NULL DEFAULT 0,
  finished_ts BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_dream_space ON dream(space_id, creator_id, created_ts);
CREATE INDEX idx_dream_state ON dream(state, created_ts);

CREATE TABLE dream_proposal (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  dream_id INTEGER NOT NULL REFERENCES dream(id) ON DELETE CASCADE,
  space_id INTEGER NOT NULL REFERENCES memory_space(id),
  creator_id INTEGER NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN
    ('add', 'update', 'obsolete', 'merge', 'conflict', 'observation', 'mental_model')),
  -- update/obsolete/merge/conflict name a memory and the version they saw. A
  -- proposal against a version that has since changed is not applied.
  target_memory_id INTEGER REFERENCES memory(id),
  target_memory_version INTEGER NOT NULL DEFAULT 0,
  title TEXT NOT NULL DEFAULT '',
  content TEXT NOT NULL DEFAULT '',
  memory_kind TEXT NOT NULL DEFAULT 'note',
  confidence REAL NOT NULL DEFAULT 0,
  rationale TEXT NOT NULL DEFAULT '',
  -- Merge sources, the conflicting counterpart, or the mental-model kind.
  payload TEXT NOT NULL DEFAULT '{}',
  state TEXT NOT NULL CHECK (state IN
    ('proposed', 'approved', 'applied', 'rejected', 'stale', 'failed')) DEFAULT 'proposed',
  result_uid TEXT NOT NULL DEFAULT '',
  review_actor_kind TEXT NOT NULL DEFAULT '',
  review_actor_id TEXT NOT NULL DEFAULT '',
  review_note TEXT NOT NULL DEFAULT '',
  reviewed_ts BIGINT NOT NULL DEFAULT 0,
  error_code TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL
);

CREATE INDEX idx_dream_proposal_dream ON dream_proposal(dream_id, id);
CREATE INDEX idx_dream_proposal_state ON dream_proposal(state, kind);
CREATE INDEX idx_dream_proposal_target ON dream_proposal(target_memory_id, state);

-- Proposal evidence is linked the same way memory provenance is: by source
-- version, so exclusion and deletion can find and reevaluate it.
CREATE TABLE dream_proposal_evidence (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  proposal_id INTEGER NOT NULL REFERENCES dream_proposal(id) ON DELETE CASCADE,
  source_id INTEGER NOT NULL REFERENCES source(id),
  source_version_id INTEGER NOT NULL REFERENCES source_version(id) ON DELETE CASCADE,
  chunk_id INTEGER REFERENCES chunk(id) ON DELETE SET NULL,
  relation TEXT NOT NULL CHECK (relation IN ('supports', 'contradicts')) DEFAULT 'supports',
  UNIQUE (proposal_id, source_version_id, relation)
);

CREATE INDEX idx_dream_proposal_evidence_source ON dream_proposal_evidence(source_id);

-- A contradiction is recorded, not resolved, by the dream. A person settles it
-- later; until then both memories stay visible with the conflict attached.
CREATE TABLE memory_conflict (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  space_id INTEGER NOT NULL REFERENCES memory_space(id),
  creator_id INTEGER NOT NULL,
  memory_a_id INTEGER NOT NULL REFERENCES memory(id),
  memory_b_id INTEGER NOT NULL REFERENCES memory(id),
  description TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK (state IN ('open', 'resolved', 'dismissed')) DEFAULT 'open',
  resolution TEXT NOT NULL DEFAULT '',
  proposal_id INTEGER REFERENCES dream_proposal(id),
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL
);

CREATE INDEX idx_memory_conflict_state ON memory_conflict(state, space_id);

CREATE TABLE observation (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  space_id INTEGER NOT NULL REFERENCES memory_space(id),
  creator_id INTEGER NOT NULL,
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  confidence REAL NOT NULL DEFAULT 0 CHECK (confidence >= 0 AND confidence <= 1),
  status TEXT NOT NULL CHECK (status IN
    ('proposed', 'active', 'stale', 'retired', 'rejected')) DEFAULT 'proposed',
  review_state TEXT NOT NULL CHECK (review_state IN ('unreviewed', 'approved', 'rejected')) DEFAULT 'unreviewed',
  evidence_state TEXT NOT NULL CHECK (evidence_state IN
    ('supported', 'partial', 'unsupported')) DEFAULT 'supported',
  version INTEGER NOT NULL DEFAULT 1,
  dream_id INTEGER REFERENCES dream(id) ON DELETE SET NULL,
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL,
  last_confirmed_ts BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_observation_space ON observation(space_id, creator_id, status);

CREATE TABLE observation_evidence (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  observation_id INTEGER NOT NULL REFERENCES observation(id) ON DELETE CASCADE,
  source_id INTEGER NOT NULL REFERENCES source(id),
  source_version_id INTEGER NOT NULL REFERENCES source_version(id) ON DELETE CASCADE,
  chunk_id INTEGER REFERENCES chunk(id) ON DELETE SET NULL,
  relation TEXT NOT NULL CHECK (relation IN ('supports', 'contradicts')) DEFAULT 'supports',
  UNIQUE (observation_id, source_version_id, relation)
);

CREATE INDEX idx_observation_evidence_source ON observation_evidence(source_id);

CREATE TABLE mental_model (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  space_id INTEGER NOT NULL REFERENCES memory_space(id),
  creator_id INTEGER NOT NULL,
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  model_kind TEXT NOT NULL CHECK (model_kind IN ('pattern', 'hypothesis', 'reflection', 'summary')),
  confidence REAL NOT NULL DEFAULT 0 CHECK (confidence >= 0 AND confidence <= 1),
  status TEXT NOT NULL CHECK (status IN
    ('proposed', 'active', 'stale', 'retired', 'rejected')) DEFAULT 'proposed',
  review_state TEXT NOT NULL CHECK (review_state IN ('unreviewed', 'approved', 'rejected')) DEFAULT 'unreviewed',
  evidence_state TEXT NOT NULL CHECK (evidence_state IN
    ('supported', 'partial', 'unsupported')) DEFAULT 'supported',
  version INTEGER NOT NULL DEFAULT 1,
  dream_id INTEGER REFERENCES dream(id) ON DELETE SET NULL,
  created_ts BIGINT NOT NULL,
  updated_ts BIGINT NOT NULL,
  last_confirmed_ts BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX idx_mental_model_space ON mental_model(space_id, creator_id, status);

CREATE TABLE mental_model_evidence (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  mental_model_id INTEGER NOT NULL REFERENCES mental_model(id) ON DELETE CASCADE,
  source_id INTEGER NOT NULL REFERENCES source(id),
  source_version_id INTEGER NOT NULL REFERENCES source_version(id) ON DELETE CASCADE,
  chunk_id INTEGER REFERENCES chunk(id) ON DELETE SET NULL,
  relation TEXT NOT NULL CHECK (relation IN ('supports', 'contradicts')) DEFAULT 'supports',
  UNIQUE (mental_model_id, source_version_id, relation)
);

CREATE INDEX idx_mental_model_evidence_source ON mental_model_evidence(source_id);

-- Observations and mental models are revised too. Their history is kept in one
-- table because their shape is the same.
CREATE TABLE cognition_version (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  layer TEXT NOT NULL CHECK (layer IN ('observation', 'mental_model')),
  object_id INTEGER NOT NULL,
  version INTEGER NOT NULL,
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  status TEXT NOT NULL,
  change_kind TEXT NOT NULL,
  actor_kind TEXT NOT NULL,
  actor_id TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  created_ts BIGINT NOT NULL,
  UNIQUE (layer, object_id, version)
);

CREATE INDEX idx_cognition_version_object ON cognition_version(layer, object_id, version);

-- One row of schedule and budget settings. A dream is deliberately bounded:
-- a fixed number of memories and batches, and no more often than the interval.
CREATE TABLE dream_config (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  enabled INTEGER NOT NULL DEFAULT 0,
  hour INTEGER NOT NULL DEFAULT 3 CHECK (hour >= 0 AND hour <= 23),
  max_memories INTEGER NOT NULL DEFAULT 40,
  max_batches INTEGER NOT NULL DEFAULT 4,
  min_interval_hours INTEGER NOT NULL DEFAULT 20,
  -- JSON array of memory space uids. Empty means every space.
  spaces TEXT NOT NULL DEFAULT '[]',
  last_run_ts BIGINT NOT NULL DEFAULT 0,
  updated_ts BIGINT NOT NULL
);

INSERT INTO dream_config (id, updated_ts) VALUES (1, 0);
