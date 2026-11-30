-- The timeline orders by creation or last update, per creator or across the
-- instance, and none of those scans could use an index. Replace the single
-- creator index with wider ones: creator_id is their first column, so plain
-- creator lookups still use them.
DROP INDEX IF EXISTS idx_memo_creator_id;
CREATE INDEX IF NOT EXISTS idx_memo_timeline_created ON memo(created_ts, id);
CREATE INDEX IF NOT EXISTS idx_memo_timeline_updated ON memo(updated_ts, id);
CREATE INDEX IF NOT EXISTS idx_memo_creator_timeline_created ON memo(creator_id, created_ts, id);
CREATE INDEX IF NOT EXISTS idx_memo_creator_timeline_updated ON memo(creator_id, updated_ts, id);
