-- 名单类型：student 学生名单 / teacher 教师名单（教师考生：班级为「教师」）
ALTER TABLE rosters ADD COLUMN kind TEXT NOT NULL DEFAULT 'student';
CREATE INDEX IF NOT EXISTS idx_rosters_kind ON rosters(kind);
