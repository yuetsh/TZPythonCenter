-- 记录换绑前旧机房的绑定凭据，新绑定生效后用于自动释放旧机房绑定
ALTER TABLE room_bindings ADD COLUMN prev_token_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE room_bindings ADD COLUMN prev_token_hash TEXT NOT NULL DEFAULT '';
