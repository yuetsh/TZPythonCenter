-- 支持考试场次：提交记录与上报批次增加场次字段，唯一键改为 (room_id, session_id, exam_no)
-- 旧数据无场次信息，用 exam_id 回填，兼容旧教师机上报。
CREATE TABLE submissions_new (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id           TEXT NOT NULL,
  school            TEXT NOT NULL DEFAULT '',
  room_name         TEXT NOT NULL DEFAULT '',
  teacher_name      TEXT NOT NULL DEFAULT '',
  exam_id           TEXT NOT NULL,
  session_id        TEXT NOT NULL DEFAULT '',
  session_name      TEXT NOT NULL DEFAULT '',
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
  UNIQUE(room_id, session_id, exam_no)
);

INSERT INTO submissions_new(
  id, room_id, school, room_name, teacher_name, exam_id, session_id, session_name, exam_no,
  client_uuid, revision, name, class_name, exam_title, submitted_at, updated_at, ip, ua,
  answers_json, scores_json, total_score, token_id, last_batch_id, first_received_at, last_received_at
)
SELECT
  id, room_id, school, room_name, teacher_name, exam_id, exam_id, '', exam_no,
  client_uuid, revision, name, class_name, exam_title, submitted_at, updated_at, ip, ua,
  answers_json, scores_json, total_score, token_id, last_batch_id, first_received_at, last_received_at
FROM submissions;

DROP TABLE submissions;
ALTER TABLE submissions_new RENAME TO submissions;

CREATE INDEX IF NOT EXISTS idx_submissions_exam ON submissions(room_id, exam_id);
CREATE INDEX IF NOT EXISTS idx_submissions_session ON submissions(room_id, session_id);
CREATE INDEX IF NOT EXISTS idx_submissions_received ON submissions(last_received_at);

ALTER TABLE report_batches ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE report_batches ADD COLUMN session_name TEXT NOT NULL DEFAULT '';
UPDATE report_batches SET session_id = exam_id WHERE session_id = '' AND exam_id != '';
