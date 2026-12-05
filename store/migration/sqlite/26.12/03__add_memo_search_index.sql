-- Full-text search over memo content. The trigram tokenizer gives the
-- substring matching that content.contains promises, the index stores
-- Unicode-folded text so folding happens once at write time, and the triggers
-- keep it in step with every write path (including bulk deletes).
-- IF NOT EXISTS keeps a re-run safe on a database built from LATEST.sql.
CREATE VIRTUAL TABLE IF NOT EXISTS memo_fts USING fts5(content, tokenize='trigram');

-- Records which revision of the index the rows were built for. The driver
-- rebuilds the index when it finds a different value, which covers upgrades
-- and restores from older backups.
CREATE TABLE IF NOT EXISTS memo_search_meta (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  version INTEGER NOT NULL
);

CREATE TRIGGER IF NOT EXISTS memo_fts_insert AFTER INSERT ON memo FOR EACH ROW
BEGIN
  INSERT INTO memo_fts(rowid, content)
  VALUES (new.id, memos_unicode_lower(memos_content_text(new.content)));
END;

CREATE TRIGGER IF NOT EXISTS memo_fts_update AFTER UPDATE OF content ON memo FOR EACH ROW
BEGIN
  UPDATE memo_fts
  SET content = memos_unicode_lower(memos_content_text(new.content))
  WHERE rowid = new.id;
END;

CREATE TRIGGER IF NOT EXISTS memo_fts_delete AFTER DELETE ON memo FOR EACH ROW
BEGIN
  DELETE FROM memo_fts WHERE rowid = old.id;
END;
