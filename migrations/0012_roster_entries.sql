-- 名单库条目：学生 / 教师名单支持逐条增删改查，编辑后自动重写对应名单文件
CREATE TABLE IF NOT EXISTS roster_entries (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  roster_id  TEXT NOT NULL,
  school     TEXT NOT NULL DEFAULT '',
  class_name TEXT NOT NULL DEFAULT '',
  name       TEXT NOT NULL DEFAULT '',
  exam_no    TEXT NOT NULL DEFAULT '',
  room_id    TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_roster_entries_roster ON roster_entries(roster_id);
ALTER TABLE rosters ADD COLUMN entries_synced INTEGER NOT NULL DEFAULT 0;
