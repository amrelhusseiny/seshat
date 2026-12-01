-- Memory database, schema version 2: provider settings, embeddings and usage.
--
-- Provider configuration here is runtime state, not credentials. Credentials
-- are read from the environment variable named in credential_env at call time,
-- so they never enter memory.db and can never be exported.

CREATE TABLE provider_config (
  kind TEXT NOT NULL PRIMARY KEY
    CHECK (kind IN ('embedding', 'extraction', 'dream')),
  -- "openai_compatible" or "fake". Empty means not configured.
  provider TEXT NOT NULL DEFAULT '',
  base_url TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  dimensions INTEGER NOT NULL DEFAULT 0 CHECK (dimensions >= 0),
  -- The name of the environment variable holding the API key, never the key.
  credential_env TEXT NOT NULL DEFAULT '',
  -- Global provider concurrency is authoritative: every worker and every
  -- provider kind that shares a gateway contends for this one budget.
  max_concurrency INTEGER NOT NULL DEFAULT 1 CHECK (max_concurrency >= 1),
  -- Zero means no client-side rate limit.
  requests_per_minute INTEGER NOT NULL DEFAULT 0 CHECK (requests_per_minute >= 0),
  batch_size INTEGER NOT NULL DEFAULT 16 CHECK (batch_size >= 1),
  timeout_seconds INTEGER NOT NULL DEFAULT 60 CHECK (timeout_seconds >= 1),
  max_retries INTEGER NOT NULL DEFAULT 3 CHECK (max_retries >= 0),
  -- How many workers of this kind may run. The gateway concurrency still caps
  -- the number of simultaneous calls, so three idle workers never mean three
  -- concurrent requests.
  worker_count INTEGER NOT NULL DEFAULT 1 CHECK (worker_count >= 1),
  -- AI is off until an administrator configures it.
  enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
  -- Bumped whenever provider, model or dimensions change. Vectors from an
  -- older generation are never mixed with a newer one.
  generation INTEGER NOT NULL DEFAULT 1,
  updated_ts BIGINT NOT NULL
);

CREATE TABLE provider_status (
  kind TEXT NOT NULL PRIMARY KEY,
  healthy INTEGER NOT NULL DEFAULT 1 CHECK (healthy IN (0, 1)),
  consecutive_failures INTEGER NOT NULL DEFAULT 0,
  last_success_ts BIGINT NOT NULL DEFAULT 0,
  last_error_code TEXT NOT NULL DEFAULT '',
  last_error_ts BIGINT NOT NULL DEFAULT 0,
  -- A classified, cleaned message. Never provider payloads or text.
  last_error_message TEXT NOT NULL DEFAULT ''
);

-- embedding is one vector for one chunk. It is derived data: deleting the
-- chunk deletes the vector, and changing provider settings makes older
-- generations unreachable rather than mixed with newer vectors.
CREATE TABLE embedding (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  chunk_id INTEGER NOT NULL UNIQUE REFERENCES chunk(id) ON DELETE CASCADE,
  source_id INTEGER NOT NULL REFERENCES source(id) ON DELETE CASCADE,
  generation INTEGER NOT NULL,
  provider TEXT NOT NULL,
  model TEXT NOT NULL,
  dimensions INTEGER NOT NULL,
  vector BLOB NOT NULL,
  created_ts BIGINT NOT NULL
);

CREATE INDEX idx_embedding_source ON embedding(source_id);
CREATE INDEX idx_embedding_generation ON embedding(generation, provider, model);

-- embedding_cache is content addressed by the sanitized text hash plus the
-- exact vector space. A cache entry is retained only while a chunk references
-- it, or until an administrator prunes; it is never the only copy of a vector
-- the system needs.
CREATE TABLE embedding_cache (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  content_hash TEXT NOT NULL,
  generation INTEGER NOT NULL,
  provider TEXT NOT NULL,
  model TEXT NOT NULL,
  dimensions INTEGER NOT NULL,
  vector BLOB NOT NULL,
  created_ts BIGINT NOT NULL,
  last_used_ts BIGINT NOT NULL,
  UNIQUE (content_hash, generation, provider, model, dimensions)
);

CREATE INDEX idx_embedding_cache_used ON embedding_cache(last_used_ts);

-- provider_usage is append-only accounting. It records counts, never content.
CREATE TABLE provider_usage (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts BIGINT NOT NULL,
  kind TEXT NOT NULL,
  provider TEXT NOT NULL,
  model TEXT NOT NULL,
  operation TEXT NOT NULL,
  outcome TEXT NOT NULL,
  input_units INTEGER NOT NULL DEFAULT 0,
  output_units INTEGER NOT NULL DEFAULT 0,
  requests INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX idx_provider_usage_ts ON provider_usage(ts);
