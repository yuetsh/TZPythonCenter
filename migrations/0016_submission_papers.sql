-- 上报时随附的题目快照，用于数据中心管理台展示可读的答题详情
CREATE TABLE IF NOT EXISTS submission_papers (
  room_id     TEXT NOT NULL,
  session_id  TEXT NOT NULL,
  exam_id     TEXT NOT NULL,
  paper_json  TEXT NOT NULL DEFAULT '',
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (room_id, session_id, exam_id)
);
