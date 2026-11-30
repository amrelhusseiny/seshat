-- The timeline orders by creation or last update, per creator or across the
-- instance, and none of those scans could use an index. Replace the single
-- creator index with wider ones: creator_id is their first column, so plain
-- creator lookups still use them.
--
-- MySQL has no CREATE INDEX IF NOT EXISTS and no DROP INDEX IF EXISTS, so each
-- step checks information_schema first; a replay on a database built from
-- LATEST.sql is a no-op.

SET @sql = (SELECT IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'memo' AND INDEX_NAME = 'idx_memo_creator_id') = 1,
  'DROP INDEX `idx_memo_creator_id` ON `memo`',
  'SELECT 1'
));
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @sql = (SELECT IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'memo' AND INDEX_NAME = 'idx_memo_timeline_created') = 0,
  'CREATE INDEX `idx_memo_timeline_created` ON `memo`(`created_ts`, `id`)',
  'SELECT 1'
));
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @sql = (SELECT IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'memo' AND INDEX_NAME = 'idx_memo_timeline_updated') = 0,
  'CREATE INDEX `idx_memo_timeline_updated` ON `memo`(`updated_ts`, `id`)',
  'SELECT 1'
));
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @sql = (SELECT IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'memo' AND INDEX_NAME = 'idx_memo_creator_timeline_created') = 0,
  'CREATE INDEX `idx_memo_creator_timeline_created` ON `memo`(`creator_id`, `created_ts`, `id`)',
  'SELECT 1'
));
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @sql = (SELECT IF(
  (SELECT COUNT(*) FROM information_schema.STATISTICS
   WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'memo' AND INDEX_NAME = 'idx_memo_creator_timeline_updated') = 0,
  'CREATE INDEX `idx_memo_creator_timeline_updated` ON `memo`(`creator_id`, `updated_ts`, `id`)',
  'SELECT 1'
));
PREPARE stmt FROM @sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
