CREATE TABLE IF NOT EXISTS admins (
  username      TEXT PRIMARY KEY,
  password_hash TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
  token      TEXT PRIMARY KEY,
  kind       TEXT NOT NULL,
  subject    TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);

-- 教师机上报使用的令牌（可绑定机房）
CREATE TABLE IF NOT EXISTS report_tokens (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  name         TEXT NOT NULL DEFAULT '',
  token        TEXT NOT NULL UNIQUE,
  room_id      TEXT NOT NULL DEFAULT '',
  enabled      INTEGER NOT NULL DEFAULT 1,
  created_at   TEXT NOT NULL,
  last_used_at TEXT NOT NULL DEFAULT ''
);

-- 汇总后的学生提交记录，唯一键 (room_id, exam_id, exam_no)
CREATE TABLE IF NOT EXISTS submissions (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id           TEXT NOT NULL,
  exam_id           TEXT NOT NULL,
  exam_no           TEXT NOT NULL,
  client_uuid       TEXT NOT NULL DEFAULT '',
  revision          INTEGER NOT NULL DEFAULT 0,
  name              TEXT NOT NULL DEFAULT '',
  class_name        TEXT NOT NULL DEFAULT '',
  exam_title        TEXT NOT NULL DEFAULT '',
  submitted_at      TEXT NOT NULL DEFAULT '',
  updated_at        TEXT NOT NULL DEFAULT '',
  ip                TEXT NOT NULL DEFAULT '',
  ua                TEXT NOT NULL DEFAULT '',
  answers_json      TEXT NOT NULL DEFAULT '{}',
  scores_json       TEXT NOT NULL DEFAULT '[]',
  total_score       REAL,
  token_id          INTEGER,
  last_batch_id     TEXT NOT NULL DEFAULT '',
  first_received_at TEXT NOT NULL,
  last_received_at  TEXT NOT NULL,
  UNIQUE(room_id, exam_id, exam_no)
);
CREATE INDEX IF NOT EXISTS idx_submissions_exam ON submissions(room_id, exam_id);
CREATE INDEX IF NOT EXISTS idx_submissions_received ON submissions(last_received_at);

-- 上报批次日志
CREATE TABLE IF NOT EXISTS report_batches (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  batch_id   TEXT NOT NULL DEFAULT '',
  room_id    TEXT NOT NULL DEFAULT '',
  exam_id    TEXT NOT NULL DEFAULT '',
  count      INTEGER NOT NULL DEFAULT 0,
  inserted   INTEGER NOT NULL DEFAULT 0,
  updated    INTEGER NOT NULL DEFAULT 0,
  ignored    INTEGER NOT NULL DEFAULT 0,
  status     TEXT NOT NULL,
  error      TEXT NOT NULL DEFAULT '',
  remote_ip  TEXT NOT NULL DEFAULT '',
  token_id   INTEGER,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_batches_created ON report_batches(created_at);
