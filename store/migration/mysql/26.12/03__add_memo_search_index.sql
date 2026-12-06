-- Memo full-text search is maintained in SQLite, where memo.content can be
-- compressed and the trigram tokenizer gives content.contains its substring
-- semantics. MySQL and PostgreSQL keep scanning decoded content for now, so
-- this migration only advances the shared schema version.
SELECT 1;
