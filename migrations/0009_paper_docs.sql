-- 试卷库结构化存储：试卷文档 JSON、默认考试时长与题干图片
ALTER TABLE papers ADD COLUMN paper_json TEXT NOT NULL DEFAULT '';
ALTER TABLE papers ADD COLUMN duration_min INTEGER NOT NULL DEFAULT 60;

CREATE TABLE IF NOT EXISTS paper_images (
  paper_id   TEXT NOT NULL,
  name       TEXT NOT NULL,
  mime       TEXT NOT NULL,
  data       BLOB NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (paper_id, name)
);
