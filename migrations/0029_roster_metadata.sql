-- 名单以条目为准，下载时生成CSV。
ALTER TABLE rosters DROP COLUMN content;
ALTER TABLE rosters DROP COLUMN size;
