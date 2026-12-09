# =============================================================================
# Sub2API License Server
# 远程授权服务端（无前端、无数据库，单二进制 + JSON 文件存储）
#
# Build:
#   docker build -f deploy/licenseserver/Dockerfile -t sub2api-licenseserver:0.2.28 .
# Run:
#   docker run -d --name licenseserver -p 8090:8090 \
#     -e LICENSE_ADMIN_TOKEN=<strong-random> \
#     -v licenseserver_data:/data \
#     sub2api-licenseserver:0.2.28
# =============================================================================

ARG GOLANG_IMAGE=golang:1.27.4-alpine
ARG ALPINE_IMAGE=alpine:3.20
ARG GOPROXY=https://goproxy.cn,direct

# -----------------------------------------------------------------------------
# Stage 1: build
# -----------------------------------------------------------------------------
FROM ${GOLANG_IMAGE} AS builder

ARG GOPROXY
# 镜像标签必须 >= backend/go.mod 的 go 指令版本（当前 1.27.4）；版本不足时会
# 通过 GOPROXY 自动下载对应 toolchain。
ENV GOPROXY=${GOPROXY} \
    CGO_ENABLED=0

WORKDIR /src

# 先复制依赖清单，最大化利用层缓存。
COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./

RUN go build -trimpath \
      -ldflags="-s -w" \
      -o /out/licenseserver ./cmd/licenseserver

# -----------------------------------------------------------------------------
# Stage 2: runtime
# -----------------------------------------------------------------------------
FROM ${ALPINE_IMAGE}

RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 licenseserver \
 && adduser -S -u 10001 -G licenseserver -H -s /sbin/nologin licenseserver \
 && mkdir -p /data \
 && chown -R licenseserver:licenseserver /data

COPY --from=builder /out/licenseserver /usr/local/bin/licenseserver

# 授权记录持久化目录（务必挂载为卷）。
VOLUME ["/data"]

USER licenseserver
WORKDIR /data

ENV LICENSE_LISTEN_ADDR=":8090" \
    LICENSE_STORE_PATH="/data/licenses.json" \
    LICENSE_RELEASE=1 \
    TZ=Asia/Shanghai

EXPOSE 8090

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8090/healthz >/dev/null 2>&1 || exit 1

ENTRYPOINT ["/usr/local/bin/licenseserver"]
