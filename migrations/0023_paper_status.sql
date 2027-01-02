-- 试卷草稿/已发布状态；pulled_at 记录教师机首次拉取时间，非空表示已被拉取。
ALTER TABLE papers ADD COLUMN status TEXT NOT NULL DEFAULT 'draft';
ALTER TABLE papers ADD COLUMN pulled_at TEXT NOT NULL DEFAULT '';

-- 不再保留历史试卷版本归档；发布后的试卷内容不可修改。
DROP TABLE IF EXISTS paper_versions;
