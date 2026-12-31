-- 教师名单库改为全局唯一一份，不再按学校分存：清空归属学校并合并旧版按学校重复保存的副本
DELETE FROM rosters WHERE kind = 'teacher' AND id NOT IN (
  SELECT id FROM (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY filename, size, content ORDER BY updated_at DESC, id DESC) AS rn
    FROM rosters WHERE kind = 'teacher'
  ) WHERE rn = 1
);
UPDATE rosters SET school = '' WHERE kind = 'teacher';
