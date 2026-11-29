-- task: personal to-do items, separate from memos
--
-- MySQL has no CREATE INDEX IF NOT EXISTS, so the lookup keys live in the table
-- definition; the table itself is created idempotently so a migration replay on
-- a database built from LATEST.sql is a no-op.
CREATE TABLE IF NOT EXISTS `task` (
  `id`           INT          NOT NULL AUTO_INCREMENT PRIMARY KEY,
  `uid`          VARCHAR(256) NOT NULL UNIQUE,
  `creator_id`   INT          NOT NULL,
  `created_ts`   BIGINT       NOT NULL DEFAULT (UNIX_TIMESTAMP()),
  `updated_ts`   BIGINT       NOT NULL DEFAULT (UNIX_TIMESTAMP()),
  `title`        TEXT         NOT NULL,
  `description`  LONGTEXT     NOT NULL,
  `status`       VARCHAR(32)  NOT NULL DEFAULT 'TODO',
  `priority`     VARCHAR(32)  NOT NULL DEFAULT 'NONE',
  `due_ts`       BIGINT       DEFAULT NULL,
  `completed_ts` BIGINT       DEFAULT NULL,
  `tags`         LONGTEXT     NOT NULL,
  INDEX `idx_task_creator_status_due` (`creator_id`, `status`, `due_ts`),
  INDEX `idx_task_creator_due` (`creator_id`, `due_ts`),
  INDEX `idx_task_creator_created` (`creator_id`, `created_ts`)
);

-- calendar_event: personal calendar entries
CREATE TABLE IF NOT EXISTS `calendar_event` (
  `id`          INT          NOT NULL AUTO_INCREMENT PRIMARY KEY,
  `uid`         VARCHAR(256) NOT NULL UNIQUE,
  `creator_id`  INT          NOT NULL,
  `created_ts`  BIGINT       NOT NULL DEFAULT (UNIX_TIMESTAMP()),
  `updated_ts`  BIGINT       NOT NULL DEFAULT (UNIX_TIMESTAMP()),
  `title`       TEXT         NOT NULL,
  `description` LONGTEXT     NOT NULL,
  `location`    TEXT         NOT NULL,
  `start_ts`    BIGINT       NOT NULL,
  `end_ts`      BIGINT       NOT NULL,
  `all_day`     TINYINT(1)   NOT NULL DEFAULT 0,
  `color`       VARCHAR(32)  NOT NULL DEFAULT '',
  `timezone`    VARCHAR(64)  NOT NULL DEFAULT '',
  INDEX `idx_calendar_event_creator_start` (`creator_id`, `start_ts`, `end_ts`)
);
