-- Memory database, schema version 3: full-text index over sanitized chunks.
--
-- The index is derived and rebuildable: it is an external-content FTS5 table
-- over chunk, kept current by triggers. Removing a chunk removes its index row
-- in the same statement, so exclusion and deletion cannot leave searchable text
-- behind.

CREATE VIRTUAL TABLE chunk_fts USING fts5(
  text,
  content='chunk',
  content_rowid='id',
  tokenize='unicode61 remove_diacritics 2'
);

INSERT INTO chunk_fts(rowid, text) SELECT id, text FROM chunk;

CREATE TRIGGER chunk_fts_insert AFTER INSERT ON chunk
BEGIN
  INSERT INTO chunk_fts(rowid, text) VALUES (new.id, new.text);
END;

CREATE TRIGGER chunk_fts_delete AFTER DELETE ON chunk
BEGIN
  INSERT INTO chunk_fts(chunk_fts, rowid, text) VALUES ('delete', old.id, old.text);
END;

CREATE TRIGGER chunk_fts_update AFTER UPDATE ON chunk
BEGIN
  INSERT INTO chunk_fts(chunk_fts, rowid, text) VALUES ('delete', old.id, old.text);
  INSERT INTO chunk_fts(rowid, text) VALUES (new.id, new.text);
END;
