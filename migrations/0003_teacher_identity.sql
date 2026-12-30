-- 免上报码上报：记录上报教师姓名
ALTER TABLE submissions ADD COLUMN teacher_name TEXT NOT NULL DEFAULT '';
ALTER TABLE report_batches ADD COLUMN teacher_name TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_report_tokens_school_room ON report_tokens(school, room_name);
