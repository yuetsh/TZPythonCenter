-- 机房绑定申请增加申请人备注，便于中心管理员确认申请来源
ALTER TABLE room_bindings ADD COLUMN remark TEXT NOT NULL DEFAULT '';
