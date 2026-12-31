# ---------- 前端构建阶段 ----------
FROM oven/bun:1-alpine AS web

WORKDIR /web

COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile

COPY web/ ./
RUN bun run build

# ---------- 后端构建阶段 ----------
# 服务器只跑在 Linux 容器里，无需为 Win7 兼容而锁定 Go 1.20.14
FROM golang:1.27.5-alpine AS builder

WORKDIR /src

ENV CGO_ENABLED=0 \
    GOOS=linux \
    GOPROXY=https://goproxy.cn,direct

# 先拉取依赖；使用 BuildKit 缓存挂载，跨构建复用模块缓存与编译产物
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .
COPY --from=web /web/dist ./web/dist
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags "-s -w" -o /out/tzpythoncenter ./cmd/tzpythoncenter

# ---------- 运行阶段 ----------
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 app \
 && adduser -S -D -H -u 10001 -G app -h /data -s /sbin/nologin app \
 && mkdir -p /data/logs \
 && chown -R app:app /data

COPY --from=builder /out/tzpythoncenter /usr/local/bin/tzpythoncenter
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh

ENV TZ=Asia/Shanghai \
    TZPYTHONCENTER_DATA_DIR=/data \
    LISTEN_ADDR=:9000

WORKDIR /data
USER app:app

EXPOSE 9000
VOLUME ["/data"]

ENTRYPOINT ["docker-entrypoint.sh"]
