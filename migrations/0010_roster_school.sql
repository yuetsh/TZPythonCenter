-- 名单归属学校：学校下按类型维护学生名单 / 教师名单；旧数据 school 为空视为未归属
ALTER TABLE rosters ADD COLUMN school TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_rosters_school_kind ON rosters(school, kind);
