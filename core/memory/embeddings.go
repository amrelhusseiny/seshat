package memory

import (
	"context"
	"database/sql"
	"encoding/binary"
	"math"

	"github.com/pkg/errors"
)

// Embedding is one vector for one chunk in one vector space generation.
type Embedding struct {
	ID         int64
	ChunkID    int64
	SourceID   int64
	Generation int64
	Provider   string
	Model      string
	Dimensions int
	Vector     []float32
	CreatedTs  int64
}

// EmbeddingKey identifies one reusable vector. It is content addressed by the
// sanitized chunk hash, and names the exact vector space so two models never
// share a value.
type EmbeddingKey struct {
	TextHash   string
	Generation int64
	Provider   string
	Model      string
	Dimensions int
}

// EncodeVector stores float32 samples little endian. A vector is disposable and
// rebuildable; this encoding is the storage format, not an export format.
func EncodeVector(vector []float32) []byte {
	encoded := make([]byte, len(vector)*4)
	for index, value := range vector {
		binary.LittleEndian.PutUint32(encoded[index*4:], math.Float32bits(value))
	}
	return encoded
}

// DecodeVector reads the storage format.
func DecodeVector(data []byte) []float32 {
	vector := make([]float32, len(data)/4)
	for index := range vector {
		vector[index] = math.Float32frombits(binary.LittleEndian.Uint32(data[index*4:]))
	}
	return vector
}

// PutEmbedding stores one chunk vector and updates the content-addressed cache
// in the same transaction. Re-embedding the same chunk replaces its vector
// rather than accumulating copies.
func (d *Database) PutEmbedding(ctx context.Context, embedding Embedding, key EmbeddingKey) error {
	if len(embedding.Vector) == 0 {
		return errors.New("embedding vector is empty")
	}
	if embedding.Dimensions == 0 {
		embedding.Dimensions = len(embedding.Vector)
	}
	encoded := EncodeVector(embedding.Vector)
	now := d.now().Unix()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin embedding write")
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO embedding_cache (content_hash, generation, provider, model, dimensions, vector, created_ts, last_used_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (content_hash, generation, provider, model, dimensions) DO UPDATE SET
  vector = excluded.vector, last_used_ts = excluded.last_used_ts`,
		key.TextHash, key.Generation, key.Provider, key.Model, key.Dimensions, encoded, now, now); err != nil {
		return errors.Wrap(err, "upsert embedding cache")
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO embedding (chunk_id, source_id, generation, provider, model, dimensions, vector, created_ts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (chunk_id) DO UPDATE SET
  source_id = excluded.source_id, generation = excluded.generation, provider = excluded.provider,
  model = excluded.model, dimensions = excluded.dimensions, vector = excluded.vector,
  created_ts = excluded.created_ts`,
		embedding.ChunkID, embedding.SourceID, embedding.Generation, embedding.Provider,
		embedding.Model, embedding.Dimensions, encoded, now); err != nil {
		return errors.Wrap(err, "upsert embedding")
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "commit embedding write")
	}
	return nil
}

// LookupCachedVector returns a cached vector and refreshes its last-used time.
func (d *Database) LookupCachedVector(ctx context.Context, key EmbeddingKey) ([]float32, bool, error) {
	var encoded []byte
	err := d.db.QueryRowContext(ctx, `
SELECT vector FROM embedding_cache
WHERE content_hash = ? AND generation = ? AND provider = ? AND model = ? AND dimensions = ?`,
		key.TextHash, key.Generation, key.Provider, key.Model, key.Dimensions).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, errors.Wrap(err, "read embedding cache")
	}
	if _, err := d.db.ExecContext(ctx, `
UPDATE embedding_cache SET last_used_ts = ?
WHERE content_hash = ? AND generation = ? AND provider = ? AND model = ? AND dimensions = ?`,
		d.now().Unix(), key.TextHash, key.Generation, key.Provider, key.Model, key.Dimensions); err != nil {
		return nil, false, errors.Wrap(err, "touch embedding cache")
	}
	return DecodeVector(encoded), true, nil
}

// CountEmbeddings returns how many chunk vectors are stored.
func (d *Database) CountEmbeddings(ctx context.Context) (int64, error) {
	var count int64
	if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM embedding`).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "count embeddings")
	}
	return count, nil
}

// CountEmbeddingCache returns how many reusable vectors are cached.
func (d *Database) CountEmbeddingCache(ctx context.Context) (int64, error) {
	var count int64
	if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM embedding_cache`).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "count embedding cache")
	}
	return count, nil
}

// CountSourceEmbeddings returns how many vectors exist for a source.
func (d *Database) CountSourceEmbeddings(ctx context.Context, sourceID int64) (int64, error) {
	var count int64
	if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM embedding WHERE source_id = ?`, sourceID).Scan(&count); err != nil {
		return 0, errors.Wrapf(err, "count embeddings of source %d", sourceID)
	}
	return count, nil
}

// PruneEmbeddingCache deletes cache entries no stored vector references. A
// removed source loses its chunks and vectors in the same transaction, and this
// pass then removes any cache entry that only it used, so deletion propagates
// all the way through the cache.
func (d *Database) PruneEmbeddingCache(ctx context.Context) (int64, error) {
	result, err := d.db.ExecContext(ctx, pruneEmbeddingCacheSQL)
	if err != nil {
		return 0, errors.Wrap(err, "prune embedding cache")
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "prune embedding cache rows")
	}
	return removed, nil
}

func pruneEmbeddingCacheTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, pruneEmbeddingCacheSQL); err != nil {
		return errors.Wrap(err, "prune embedding cache")
	}
	return nil
}

const pruneEmbeddingCacheSQL = `
DELETE FROM embedding_cache
WHERE NOT EXISTS (
  SELECT 1 FROM chunk c JOIN embedding e ON e.chunk_id = c.id
  WHERE c.text_hash = embedding_cache.content_hash
    AND e.generation = embedding_cache.generation
    AND e.provider = embedding_cache.provider
    AND e.model = embedding_cache.model
    AND e.dimensions = embedding_cache.dimensions
)`

// HasCurrentEmbeddings reports whether a source has a vector for every chunk in
// the given generation. It is used by inspection and by the processing view.
func (d *Database) HasCurrentEmbeddings(ctx context.Context, sourceID, generation int64) (bool, error) {
	var chunks, vectors int64
	if err := d.db.QueryRowContext(ctx, `
SELECT (SELECT COUNT(*) FROM chunk WHERE source_id = ?),
  (SELECT COUNT(*) FROM embedding WHERE source_id = ? AND generation = ?)`,
		sourceID, sourceID, generation).Scan(&chunks, &vectors); err != nil {
		return false, errors.Wrapf(err, "check embeddings of source %d", sourceID)
	}
	return chunks > 0 && chunks == vectors, nil
}

// EnqueueMissingEmbeddingJobs queues embedding work for active sources that
// have a chunk without a vector in the current generation. A job that finished
// through the embedding cache used to leave its chunk without a vector, so this
// pass repairs an install that ran the older worker. Failed jobs are left
// visible for an operator instead of being retried forever.
func (d *Database) EnqueueMissingEmbeddingJobs(ctx context.Context) (int, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, errors.Wrap(err, "begin missing embedding scan")
	}
	defer func() { _ = tx.Rollback() }()

	config, err := getProviderConfigTx(ctx, tx, ProviderKindEmbedding)
	if err != nil {
		return 0, err
	}
	if config == nil || !config.Enabled {
		return 0, nil
	}

	rows, err := tx.QueryContext(ctx, `
SELECT s.id, s.observed_version, s.sanitized_hash
FROM source s
WHERE s.status = 'active' AND s.include_in_memory = 1
  AND EXISTS (
    SELECT 1 FROM chunk c
    WHERE c.source_id = s.id
      AND NOT EXISTS (
        SELECT 1 FROM embedding e
        WHERE e.chunk_id = c.id AND e.generation = ?
      )
  )
  AND NOT EXISTS (
    SELECT 1 FROM job j
    WHERE j.source_id = s.id AND j.kind = 'embed'
      AND j.state IN ('QUEUED', 'RUNNING', 'RETRY_WAIT', 'FAILED')
  )`, config.Generation)
	if err != nil {
		return 0, errors.Wrap(err, "select sources missing embeddings")
	}
	type target struct {
		id      int64
		version string
	}
	targets := make([]target, 0, 16)
	for rows.Next() {
		var id int64
		var observed, hash string
		if err := rows.Scan(&id, &observed, &hash); err != nil {
			_ = rows.Close()
			return 0, errors.Wrap(err, "scan source missing embeddings")
		}
		targets = append(targets, target{id: id, version: versionKeyFor(observed, hash)})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, errors.Wrap(err, "read sources missing embeddings")
	}
	_ = rows.Close()

	now := d.now().Unix()
	for _, target := range targets {
		sourceID := target.id
		if _, err := d.enqueueJobTx(ctx, tx, now, EnqueueJob{
			Kind:          JobKindEmbed,
			SourceID:      &sourceID,
			SourceVersion: target.version,
		}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, errors.Wrap(err, "commit missing embedding repair")
	}
	return len(targets), nil
}

// MarkVersionProcessing records the terminal processing state of a version.
func (d *Database) MarkVersionProcessing(ctx context.Context, sourceID int64, version, state string) error {
	if _, err := d.db.ExecContext(ctx, `
UPDATE source_version SET processing_state = ? WHERE source_id = ? AND version = ?`,
		state, sourceID, version); err != nil {
		return errors.Wrapf(err, "mark version %s of source %d as %s", version, sourceID, state)
	}
	return nil
}
