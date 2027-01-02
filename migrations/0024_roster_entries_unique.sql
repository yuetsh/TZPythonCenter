-- 名单条目在同一份名单内考号唯一；上传校验与在线维护都依赖此约束。
CREATE UNIQUE INDEX IF NOT EXISTS uq_roster_entries_exam_no ON roster_entries(roster_id, exam_no);
