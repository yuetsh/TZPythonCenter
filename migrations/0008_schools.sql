-- 学校独立建档：先添加学校，再在学校下添加机房
CREATE TABLE IF NOT EXISTS schools (
  name       TEXT PRIMARY KEY,
  created_at TEXT NOT NULL
);

-- 兼容旧数据：从已有学校机房令牌、上报记录和批次日志中补齐学校
INSERT OR IGNORE INTO schools(name, created_at)
SELECT school, MIN(ts) FROM (
  SELECT school, created_at AS ts FROM report_tokens WHERE school <> ''
  UNION ALL
  SELECT school, first_received_at AS ts FROM submissions WHERE school <> ''
  UNION ALL
  SELECT school, created_at AS ts FROM report_batches WHERE school <> ''
) GROUP BY school;
