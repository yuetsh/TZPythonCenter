-- 机房绑定申请：教师机自动申请绑定机房，中心管理员确认后下发机房令牌
CREATE TABLE IF NOT EXISTS room_bindings (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  claim_id    TEXT NOT NULL UNIQUE,
  poll_hash   TEXT NOT NULL,
  token_id    INTEGER NOT NULL,
  school      TEXT NOT NULL DEFAULT '',
  room_name   TEXT NOT NULL DEFAULT '',
  room_id     TEXT NOT NULL DEFAULT '',
  client_name TEXT NOT NULL DEFAULT '',
  client_ip   TEXT NOT NULL DEFAULT '',
  user_agent  TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL DEFAULT 'pending',
  created_at  TEXT NOT NULL,
  decided_at  TEXT NOT NULL DEFAULT '',
  decided_by  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_room_bindings_token ON room_bindings(token_id);
CREATE INDEX IF NOT EXISTS idx_room_bindings_status ON room_bindings(status);
