#!/usr/bin/env bash
# 构建脚本：交叉编译中心服务器（Windows / Linux amd64）。
# 服务器不需要兼容 Win7，直接使用本机安装的 Go 工具链即可（go.mod 要求 go 1.27.5）。
set -euo pipefail
cd "$(dirname "$0")"

export CGO_ENABLED=0

if [ "${SKIP_WEB:-0}" != "1" ]; then
  echo "==> 构建前端 (web/dist)"
  if [ ! -d web/node_modules ]; then
    (cd web && npm install)
  fi
  (cd web && npm run build)
fi

mkdir -p dist

echo "==> 构建 Linux amd64 可执行文件 ($(go version))"
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/tzpythoncenter-linux-amd64 ./cmd/tzpythoncenter

echo "==> 构建 Windows amd64 可执行文件"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/tzpythoncenter.exe ./cmd/tzpythoncenter

echo "==> 构建当前平台可执行文件（便于本机测试）"
go build -trimpath -ldflags "-s -w" -o dist/tzpythoncenter-local ./cmd/tzpythoncenter

ls -lh dist/
