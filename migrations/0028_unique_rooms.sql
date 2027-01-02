-- 机房（学校 + 机房名称）与机房 ID 必须唯一，避免绑定/目录按名称取到不确定的记录。
CREATE UNIQUE INDEX IF NOT EXISTS uq_report_tokens_school_room ON report_tokens(school, room_name);
CREATE UNIQUE INDEX IF NOT EXISTS uq_report_tokens_room_id ON report_tokens(room_id) WHERE room_id <> '';
