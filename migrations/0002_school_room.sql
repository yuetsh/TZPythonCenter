-- 学校 / 机房 展示信息：上报令牌与上报数据按学校、机房归类
ALTER TABLE report_tokens ADD COLUMN school TEXT NOT NULL DEFAULT '';
ALTER TABLE report_tokens ADD COLUMN room_name TEXT NOT NULL DEFAULT '';

-- 兼容旧数据：把原令牌名称作为机房名称
UPDATE report_tokens SET room_name = name WHERE room_name = '' AND name != '';

ALTER TABLE submissions ADD COLUMN school TEXT NOT NULL DEFAULT '';
ALTER TABLE submissions ADD COLUMN room_name TEXT NOT NULL DEFAULT '';
ALTER TABLE report_batches ADD COLUMN school TEXT NOT NULL DEFAULT '';
ALTER TABLE report_batches ADD COLUMN room_name TEXT NOT NULL DEFAULT '';

UPDATE submissions SET
  school = COALESCE((SELECT t.school FROM report_tokens t WHERE t.id = submissions.token_id), ''),
  room_name = COALESCE((SELECT t.room_name FROM report_tokens t WHERE t.id = submissions.token_id), '')
WHERE token_id IS NOT NULL;

UPDATE report_batches SET
  school = COALESCE((SELECT t.school FROM report_tokens t WHERE t.id = report_batches.token_id), ''),
  room_name = COALESCE((SELECT t.room_name FROM report_tokens t WHERE t.id = report_batches.token_id), '')
WHERE token_id IS NOT NULL;
