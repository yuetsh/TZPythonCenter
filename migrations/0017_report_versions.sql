-- 每条提交指向自己的不可变题目快照。旧记录保留升级前可用的那一份。
ALTER TABLE submissions ADD COLUMN score_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE submissions ADD COLUMN snapshot_key TEXT NOT NULL DEFAULT '';
ALTER TABLE submission_papers RENAME TO old_submission_papers;
CREATE TABLE submission_papers (
  snapshot_key TEXT PRIMARY KEY,
  paper_json TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
INSERT INTO submission_papers(snapshot_key, paper_json, updated_at)
  SELECT 'legacy-' || rowid, paper_json, updated_at FROM old_submission_papers;
UPDATE submissions SET snapshot_key=COALESCE((
  SELECT 'legacy-' || p.rowid FROM old_submission_papers p
  WHERE p.room_id=submissions.room_id AND p.session_id=submissions.session_id AND p.exam_id=submissions.exam_id
),'');
DROP TABLE old_submission_papers;
