-- 教师机已不再上报 teacher_name，移除提交与批次日志中的遗留字段。
ALTER TABLE submissions DROP COLUMN teacher_name;
ALTER TABLE report_batches DROP COLUMN teacher_name;
