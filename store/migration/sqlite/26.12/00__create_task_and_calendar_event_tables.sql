-- task: personal to-do items, separate from memos
-- IF NOT EXISTS keeps a re-run safe on a database built from LATEST.sql.
CREATE TABLE IF NOT EXISTS task (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  creator_id INTEGER NOT NULL,
  created_ts BIGINT NOT NULL DEFAULT (strftime('%s', 'now')),
  updated_ts BIGINT NOT NULL DEFAULT (strftime('%s', 'now')),
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('TODO', 'IN_PROGRESS', 'DONE', 'CANCELED')) DEFAULT 'TODO',
  priority TEXT NOT NULL CHECK (priority IN ('NONE', 'LOW', 'MEDIUM', 'HIGH', 'URGENT')) DEFAULT 'NONE',
  due_ts BIGINT DEFAULT NULL,
  completed_ts BIGINT DEFAULT NULL,
  tags TEXT NOT NULL DEFAULT '[]'
);

CREATE INDEX IF NOT EXISTS idx_task_creator_status_due ON task(creator_id, status, due_ts);
CREATE INDEX IF NOT EXISTS idx_task_creator_due ON task(creator_id, due_ts);
CREATE INDEX IF NOT EXISTS idx_task_creator_created ON task(creator_id, created_ts DESC);

-- calendar_event: personal calendar entries
CREATE TABLE IF NOT EXISTS calendar_event (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  uid TEXT NOT NULL UNIQUE,
  creator_id INTEGER NOT NULL,
  created_ts BIGINT NOT NULL DEFAULT (strftime('%s', 'now')),
  updated_ts BIGINT NOT NULL DEFAULT (strftime('%s', 'now')),
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  location TEXT NOT NULL DEFAULT '',
  start_ts BIGINT NOT NULL,
  end_ts BIGINT NOT NULL,
  all_day INTEGER NOT NULL DEFAULT 0,
  color TEXT NOT NULL DEFAULT '',
  timezone TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_calendar_event_creator_start ON calendar_event(creator_id, start_ts, end_ts);
