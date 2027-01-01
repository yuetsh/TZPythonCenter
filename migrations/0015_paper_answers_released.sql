-- 标准答案是否已由数据中心发布；未发布时教师机考后取答案会被拒绝
ALTER TABLE papers ADD COLUMN answers_released INTEGER NOT NULL DEFAULT 0;
