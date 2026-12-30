#!/bin/sh
# 容器入口：把环境变量转换为程序参数，额外参数原样透传。
set -eu

set -- \
  --data-dir "${TZPYTHONCENTER_DATA_DIR:-/data}" \
  --listen "${LISTEN_ADDR:-:9000}" \
  "$@"

# 仅首次启动（尚无管理员时）生效
if [ -n "${ADMIN_PASSWORD:-}" ]; then
  set -- "$@" --admin-password "$ADMIN_PASSWORD"
fi

exec /usr/local/bin/tzpythoncenter "$@"
