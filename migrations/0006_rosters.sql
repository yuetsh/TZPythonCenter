-- 学生名单库：保存可被教师机拉取的名单原始文件（.csv / .json）
CREATE TABLE IF NOT EXISTS rosters (
  id         TEXT PRIMARY KEY,
  title      TEXT NOT NULL,
  filename   TEXT NOT NULL,
  size       INTEGER NOT NULL,
  content    BLOB NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_rosters_updated ON rosters(updated_at);
