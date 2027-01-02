-- 清理已移除的审批/换绑流程字段，以及未使用的令牌启用标记。
CREATE TABLE room_bindings_new (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  token_id    INTEGER NOT NULL,
  school      TEXT NOT NULL DEFAULT '',
  room_name   TEXT NOT NULL DEFAULT '',
  room_id     TEXT NOT NULL DEFAULT '',
  client_name TEXT NOT NULL DEFAULT '',
  client_ip   TEXT NOT NULL DEFAULT '',
  user_agent  TEXT NOT NULL DEFAULT '',
  remark      TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL DEFAULT 'pending',
  created_at  TEXT NOT NULL,
  decided_at  TEXT NOT NULL DEFAULT '',
  decided_by  TEXT NOT NULL DEFAULT ''
);
INSERT INTO room_bindings_new (id, token_id, school, room_name, room_id, client_name, client_ip, user_agent, remark, status, created_at, decided_at, decided_by)
SELECT id, token_id, school, room_name, room_id, client_name, client_ip, user_agent, remark, status, created_at, decided_at, decided_by FROM room_bindings;
DROP TABLE room_bindings;
ALTER TABLE room_bindings_new RENAME TO room_bindings;
CREATE INDEX IF NOT EXISTS idx_room_bindings_token ON room_bindings(token_id);
CREATE INDEX IF NOT EXISTS idx_room_bindings_status ON room_bindings(status);
ALTER TABLE report_tokens DROP COLUMN enabled;
