# ---------- 构建阶段 ----------
# 服务器只跑在 Linux 容器里，无需为 Win7 兼容而锁定 Go 1.20.14
FROM golang:1.27.5-alpine AS builder

WORKDIR /src

ENV CGO_ENABLED=0 \
    GOOS=linux \
    GOPROXY=https://goproxy.cn,direct

# 先拉取依赖，充分利用 Docker 层缓存
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags "-s -w" -o /out/tzpythoncenter ./cmd/tzpythoncenter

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
