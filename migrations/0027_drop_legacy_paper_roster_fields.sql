-- 清理旧版试卷仅保存原始文件、旧名单待回填的遗留字段。
ALTER TABLE papers DROP COLUMN content;
ALTER TABLE rosters DROP COLUMN entries_synced;
