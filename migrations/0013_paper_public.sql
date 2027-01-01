-- 试卷公开（允许拉取）开关：关闭后教师机无法在公开试卷库列表中看到或拉取该试卷
ALTER TABLE papers ADD COLUMN public INTEGER NOT NULL DEFAULT 1;
