# Sub2API 网关部署（fork 版）

> 本文档覆盖 `chukangkang/sub2api` fork 的网关本体部署，包含远程授权（license）集成。
> 授权服务端部署见 [`licenseserver/README.md`](licenseserver/README.md)，
> 客户端协议与配置详解见 [`../docs/REMOTE_LICENSE.md`](../docs/REMOTE_LICENSE.md)。

## 0. 拉取代码

```bash
git clone -b anthropic-api-style-v0.2.33 https://github.com/chukangkang/sub2api.git
cd sub2api
```

验证关键文件：

```bash
ls Dockerfile                        # 多阶段构建（前端 + 后端）
ls deploy/docker-compose.local.yml   # Compose 编排
ls backend/scripts/build-linux.sh    # 二进制构建脚本
```

## 1. 前置

| 项 | 要求 |
|---|---|
| 系统 | Linux amd64/arm64（Docker 方式）或 macOS（Apple container） |
| 依赖 | Docker 24+ / Compose v2（Docker 方式）；Go 1.27+（二进制方式） |
| 端口 | 默认 `8080`（管理面板 + API 网关共用） |
| 数据库 | PostgreSQL 15+（Compose 自带，无需另装） |
| 缓存 | Redis 7+（Compose 自带，无需另装） |
| 磁盘 | ≥ 5 GB（镜像 + 数据） |

## 2. 方式 A：Docker Compose（推荐）

### 2.1 本地打包镜像

fork 版不在 Docker Hub 上，需从源码构建。`Dockerfile` 是多阶段构建
（前端 pnpm → 后端 Go 交叉编译 → Alpine 运行时），**必须在仓库根目录执行**：

```bash
cd /path/to/sub2api          # 仓库根目录（含 Dockerfile、frontend/、backend/）
docker build -t sub2api:local -f Dockerfile .
```

常用选项：

```bash
# 手动指定版本号（默认自动读 backend/scripts/resolve-version.sh → 0.2.33）
docker build -t sub2api:local --build-arg VERSION=0.2.33 -f Dockerfile .

# ARM 机器（Apple Silicon 等）
docker build --platform linux/arm64 -t sub2api:local-arm -f Dockerfile .

# 国内网络加速（GOPROXY 已是 goproxy.cn 默认值，一般无需再加）
docker build --build-arg GOPROXY=https://goproxy.cn,direct -t sub2api:local -f Dockerfile .
```

首次构建约 5–10 分钟（前端 pnpm + 后端 Go 交叉编译）。

验证镜像：

```bash
docker images sub2api
docker run --rm sub2api:local /app/sub2api -version   # 应打印 0.2.33
docker run --rm sub2api:local /app/sub2api -machine-code   # 取机器码（见 §4.1）
```

> 镜像名 `sub2api:local` 与 `docker-compose.yml` / `docker-compose.local.yml` 里的
> `${SUB2API_IMAGE:-sub2api:local}` 默认值一致，**无需改 compose**。
> 若推到私有 registry，在 `.env` 设 `SUB2API_IMAGE=registry/your/sub2api:tag` 覆盖即可。

### 2.2 初始化配置

```bash
cd deploy
cp .env.example .env
chmod 600 .env
```

先生成密钥：

```bash
openssl rand -hex 32   # → JWT_SECRET
openssl rand -hex 32   # → TOTP_ENCRYPTION_KEY
openssl rand -hex 16   # → 数据库密码
```

根据数据库来源二选一：

#### 内置数据库（`docker-compose.local.yml`，推荐单机起步）

compose 自带 PostgreSQL + Redis 容器，`.env` 填：

```dotenv
POSTGRES_PASSWORD=<生成的密码>
JWT_SECRET=<生成的密钥>
TOTP_ENCRYPTION_KEY=<生成的密钥>
SERVER_PORT=8080
BIND_HOST=0.0.0.0
TZ=Asia/Shanghai
```

#### 外部数据库（`docker-compose.yml` 精简版 / `standalone.yml`）

compose 不自带 PG/Redis，连接地址必须显式给出。库/缓存在宿主机时
`HOST` 填 `host.docker.internal`（compose 已映射到本机 loopback）；远程库填 IP/域名：

```dotenv
# 外部 PostgreSQL（必填）
DATABASE_HOST=host.docker.internal
DATABASE_PORT=5432
DATABASE_USER=sub2api
DATABASE_PASSWORD=<你的PG密码>
DATABASE_DBNAME=sub2api

# 外部 Redis（必填）
REDIS_HOST=host.docker.internal
REDIS_PORT=6379
REDIS_PASSWORD=

# 通用密钥（必填）
JWT_SECRET=<生成的密钥>
TOTP_ENCRYPTION_KEY=<生成的密钥>
SERVER_PORT=8080
BIND_HOST=0.0.0.0
TZ=Asia/Shanghai
```

### 2.3 接入远程授权（可选）

`docker-compose.local.yml` 已内置 license 环境变量，**默认留空 = 不启用授权**（与上游行为一致）。
要接入远程授权，在 `.env` 里填两项即可，无需挂载 config.yaml：

```dotenv
# .env
LICENSE_SERVER_URL=https://license.your-domain.com
LICENSE_KEY=lic_xxxxxxxxxxxxxxxx
# 以下为可选，默认 3600 / 7200
# LICENSE_CHECK_INTERVAL_SECONDS=3600
# LICENSE_GRACE_PERIOD_SECONDS=7200
```

> 不想启用授权就把这两行留空（或不写），网关不受限制。
>
> 备选：也可挂载自定义 `config.yaml`（`cp config.example.yaml config.yaml` 后编辑
> `license:` 段，并在 compose 中取消注释 `./config.yaml:/app/data/config.yaml:ro`）。
> 环境变量优先级高于 config.yaml 同名键。

### 2.4 启动

**内置数据库**（`docker-compose.local.yml`）：

```bash
cd deploy
mkdir -p data postgres_data redis_data
docker compose -f docker-compose.local.yml up -d
```

**外部数据库**（`docker-compose.yml` 精简版）：

```bash
cd deploy
docker compose -f docker-compose.yml up -d
```

### 2.5 验证

> 下面命令里的 `-f <compose文件>` 换成你实际用的那个
> （`docker-compose.local.yml` 或 `docker-compose.yml`）。

```bash
# 健康检查
curl -s http://127.0.0.1:8080/health
# → {"status":"ok"}

# 查看日志（首次启动含 DB migration，约 10–30s）
docker compose -f docker-compose.local.yml logs -f sub2api

# 浏览器访问管理面板
# http://<服务器IP>:8080
```

首次启动会自动创建管理员账户（若 `.env` 配了 `ADMIN_EMAIL`/`ADMIN_PASSWORD`），
否则在 Web UI 引导页设置。

## 3. 方式 B：二进制 + systemd（裸机）

适合已有 PostgreSQL / Redis 的生产服务器。

### 3.1 编译

```bash
# WSL 或 Linux（脚本自带 Go 环境自检）
wsl -e bash /mnt/e/sd/sub2api/backend/scripts/build-linux.sh
# 产物：backend/bin/sub2api（ELF x86-64 静态链接 stripped，~126 MB，embed 前端）
```

或手动交叉编译（任意机器）：

```bash
cd backend
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -tags=embed -trimpath -ldflags="-s -w" -o sub2api ./cmd/server
```

### 3.2 安装

```bash
sudo useradd -r -s /sbin/nologin sub2api
sudo mkdir -p /opt/sub2api /var/lib/sub2api
sudo install -m 0755 sub2api /opt/sub2api/
sudo chown -R sub2api:sub2api /var/lib/sub2api

# 配置文件
sudo cp deploy/config.example.yaml /opt/sub2api/config.yaml
sudo chown sub2api:sub2api /opt/sub2api/config.yaml
# 按需编辑 /opt/sub2api/config.yaml（database、redis、license 等）
```

### 3.3 服务

```bash
sudo cp deploy/sub2api.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now sub2api
systemctl status sub2api
curl -s http://127.0.0.1:8080/health
```

## 4. 接入远程授权

前提：授权服务端已部署（见 [`licenseserver/README.md`](licenseserver/README.md)）。

### 4.1 获取机器码

机器码 = `sha256(hostname + machine-id + product-uuid)`，**三项缺一即报错**。
其中：

- `hostname`：进程看到的 hostname；
- `machine-id`：读自 `/etc/machine-id`（或 `/var/lib/dbus/machine-id`），**只能来自文件**，无 env 覆盖；
- `product-uuid`：优先读 env `SUB2API_DMI_PRODUCT_UUID`，否则读 `/sys/class/dmi/id/product_uuid`。

**二进制方式**（直接在宿主机跑，三项天然齐全）：

```bash
# 在网关所在机器上执行
/opt/sub2api/sub2api -machine-code
# → mc1.a3f2b8c9...（64 位 hex）
```

**Docker 方式**：容器里默认**没有** `/etc/machine-id`，也读不到 sysfs 的
`product_uuid`，裸跑会报 `required machine identity is unavailable:
machine-id, product-uuid`。必须把三项**显式固定**，并且**生成机器码与运行时
保持一致**（网关每次校验 license 都会用同样三项重算，不一致会 `machine_mismatch`）：

```bash
# 取宿主的 product-uuid 作为稳定值（也可换成任意固定字符串）
HOST_PU=$(cat /sys/class/dmi/id/product_uuid)

docker run --rm \
  --hostname sub2api \
  -e SUB2API_DMI_PRODUCT_UUID="$HOST_PU" \
  -v /etc/machine-id:/etc/machine-id:ro \
  sub2api:local /app/sub2api -machine-code
# → mc1.<64 hex>
```

> 若宿主机没有 `/etc/machine-id`，可自行造一个稳定文件挂入，例如
> `printf 'sub2api-prod-01' > /opt/sub2api-machine-id`，然后把下面两处挂载都改成
> `/opt/sub2api-machine-id:/etc/machine-id:ro`——关键是**生成与运行挂同一个文件**。

**运行时（compose）必须用一模一样的三项**。在 `deploy/docker-compose.yml` 的
`sub2api` 服务里确保存在以下三处（本仓库模板已内置）：

```yaml
    hostname: sub2api                          # 显式固定，勿依赖默认随机名
    environment:
      - SUB2API_DMI_PRODUCT_UUID=${SUB2API_DMI_PRODUCT_UUID:-}   # 与生成时同值
    volumes:
      - sub2api_data:/app/data
      - /etc/machine-id:/etc/machine-id:ro     # 挂载宿主 machine-id
```

并在 `deploy/.env` 里写入与生成时相同的 `SUB2API_DMI_PRODUCT_UUID`。

### 4.2 签发授权

在授权服务端上（SSH 隧道或本机）：

```bash
curl -s -X POST http://127.0.0.1:8090/api/v1/admin/licenses \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"machine_code":"mc1.a3f2b8c9...","expires_at":"2027-12-31T00:00:00Z","note":"生产网关"}'
# → {"license_key":"lic_abc123...", ...}
```

### 4.3 配置网关

**Docker 方式**：在 `deploy/.env` 填入（见 §2.3），无需改 config.yaml：

```dotenv
LICENSE_SERVER_URL=https://license.your-domain.com
LICENSE_KEY=lic_abc123...
```

**二进制方式**：在 `/opt/sub2api/config.yaml` 的 `license` 段填入：

```yaml
license:
  server_url: "https://license.your-domain.com"
  key: "lic_abc123..."
  check_interval_seconds: 3600
  grace_period_seconds: 7200
```

重启网关生效：

```bash
# Docker
docker compose -f docker-compose.local.yml restart sub2api

# systemd
sudo systemctl restart sub2api
```

### 4.4 验证授权状态

```bash
# 查看日志中的 license 相关信息
docker compose -f docker-compose.local.yml logs sub2api 2>&1 | grep -i license
# 或
journalctl -u sub2api --no-pager | grep -i license
```

正常输出类似：

```
license: check ok, expires_at=2028-12-30T10:00:00Z
```

异常输出（license 无效时）：

```
license: gateway disabled, reason=unknown_license expires_at=never
license: gateway disabled, reason=machine_mismatch expires_at=never
license: gateway disabled, reason=revoked expires_at=2028-12-30T10:00:00Z
```

此时 `/v1/*` 转发路由返回 **403** + 响应头 `X-Sub2api-License-Status: <reason>`，
管理面板（`/api/v1`）和登录不受影响。

快速验证 gate 是否生效（在服务器上）：

```bash
# 临时换假 key
cd deploy && cp .env .env.bak && sed -i 's/^LICENSE_KEY=.*/LICENSE_KEY=lic_FAKE/' .env
docker compose -f docker-compose.yml up -d sub2api && sleep 6

# 打请求，期望 403 + X-Sub2api-License-Status: unknown_license
curl -s -D - -o /dev/null http://127.0.0.1:8080/v1/chat/completions \
  -H "Authorization: Bearer <你的sk-key>" -H "Content-Type: application/json" \
  -d '{"model":"test","messages":[{"role":"user","content":"hi"}]}'

# 恢复
mv .env.bak .env && docker compose -f docker-compose.yml up -d sub2api
```

## 5. 反向代理（生产必做）

网关默认监听 HTTP，生产环境必须走 TLS。参考 [`EDGE_SECURITY.md`](EDGE_SECURITY.md)。

**Caddy** 示例：

```caddyfile
api.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

**Nginx** 示例：

```nginx
server {
    listen 443 ssl http2;
    server_name api.example.com;

    ssl_certificate     /etc/letsencrypt/live/api.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/api.example.com/privkey.pem;

    client_max_body_size 256m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 300s;
    }
}
```

## 6. 日常运维

```bash
# 查看状态
docker compose -f docker-compose.local.yml ps

# 查看日志
docker compose -f docker-compose.local.yml logs -f sub2api

# 升级（重新构建镜像后）
docker build -t sub2api:local -f Dockerfile .
docker compose -f docker-compose.local.yml up -d sub2api

# 备份（Docker 方式）
tar czf sub2api-backup-$(date +%F).tar.gz deploy/data deploy/postgres_data deploy/redis_data

# 备份（二进制方式）
tar czf sub2api-backup-$(date +%F).tar.gz /opt/sub2api /var/lib/sub2api
# 别忘了 pg_dump 数据库
```

### 6.1 热更新二进制到运行中的容器

适用于**不想重建镜像**、只想快速替换容器内二进制的场景（如紧急修复、灰度验证）。
前提是你在本地已完成编译（见 §3.1），产物为 `backend/bin/sub2api`（ELF x86-64，embed 前端）。

#### 步骤

```bash
# ── ① 传输到服务器（在 Windows 开发机上执行）──
# 传 gzip 压缩件（~39MB，推荐）
scp e:\sd\sub2api\backend\sub2api-linux.gz user@server:/tmp/sub2api-linux.gz
# 或传裸文件（~126MB）
scp e:\sd\sub2api\backend\bin\sub2api user@server:/tmp/sub2api

# ── ② 在服务器上：解压（若传的是 .gz）──
gunzip -c /tmp/sub2api-linux.gz > /tmp/sub2api
chmod +x /tmp/sub2api

# ── ③ 拷入容器（容器名固定为 sub2api，二进制路径 /app/sub2api）──
docker cp /tmp/sub2api sub2api:/app/sub2api

# ── ④ 修属主（容器内 uid/gid 1000 = sub2api 用户）──
docker exec sub2api chown 1000:1000 /app/sub2api
docker exec sub2api chmod 755 /app/sub2api

# ── ⑤ 重启容器（entrypoint 会重新 exec 新二进制）──
docker restart sub2api

# ── ⑥ 验证 ──
curl -s http://127.0.0.1:8080/health          # → {"status":"ok"}
docker exec sub2api /app/sub2api -version     # → Sub2API 0.2.xx (...)
docker logs sub2api --tail 20                 # 确认无 panic / migration 报错
```

#### 注意事项

| 点 | 说明 |
|---|---|
| **不持久** | `docker cp` 只改运行中容器的 overlay 层。一旦容器被 `docker rm` 后重建（`docker compose up -d` 检测到镜像变化、`docker compose down && up`），新二进制丢失，回退到镜像内旧版。**正式发版仍建议重建镜像**（§6 升级流程）。 |
| **前端已内嵌** | 编译时 `-tags embed` 已将最新前端打进二进制，无需另外拷 `dist`。 |
| **数据卷不受影响** | `./data:/app/data` 是独立 bind mount，重启不丢数据。 |
| **license 不受影响** | 机器身份（hostname + machine-id + product-uuid）由容器配置决定，换二进制不改变这三项。 |
| **资源文件** | 若本次更新涉及 `backend/resources/`（如 i18n 翻译、模板），还需一并 `docker cp` 到 `/app/resources/`。 |
| **buildx 缓存** | Dockerfile 里 `--mount=type=cache,id=sub2api-gobuild` 的 named cache **不受 `--no-cache` 影响**，会跨构建复用 Go 编译产物。改了源码但二进制没变时，先 `docker buildx prune -af` 再重建。 |

## 7. 故障排查

| 现象 | 排查 |
|---|---|
| 容器反复重启 | `docker compose logs sub2api`，常见：`POSTGRES_PASSWORD` 未设、端口占用 |
| 首次启动卡在 migration | 正常，PG 冷启动 + migration 约 10–30s；超时看 `SETUP_MIGRATION_TIMEOUT_SECONDS` |
| 登录后立刻退出 | `JWT_SECRET` 未固定（每次重启随机生成），在 `.env` 设固定值 |
| 2FA 扫码后无法登录 | `TOTP_ENCRYPTION_KEY` 未固定，同上 |
| 网关 **403** + `X-Sub2api-License-Status: revoked` | license 已被吊销；在授权服务端重新签发或撤销吊销 |
| 网关 **403** + `X-Sub2api-License-Status: unknown_license` | `LICENSE_KEY` 不正确或服务端无此记录；检查 `.env` 的 `LICENSE_KEY` 拼写 |
| 网关 **403** + `X-Sub2api-License-Status: machine_mismatch` | 机器码不匹配；通常是 compose 缺 `hostname: sub2api`（随机 hostname → 机器码漂移）；固定 hostname 后重新签发 license |
| 网关 **403** + `X-Sub2api-License-Status: expired` | license 已过期；在授权服务端 `renew` 延长有效期 |
| 网关 **403** + `X-Sub2api-License-Status: grace_expired` | 授权服务端不可达超过宽限期；检查 `server_url` 网络连通性与证书 |
| 网关 **403** + `X-Sub2api-License-Status: never_verified` | 首次校验未成功；检查 `key` 是否正确、`server_url` 是否可达 |
| 前端白屏 | 确认镜像是从 fork 构建的（含前端 embed），非上游 `weishaw/sub2api` 镜像 |
| 内存持续增长 | 检查 `GATEWAY_MAX_IDLE_CONNS` 等连接池参数是否过大 |

## 8. 与上游的区别

| 项 | 上游 `Wei-Shaw/sub2api` | 本 fork `chukangkang/sub2api` |
|---|---|---|
| 镜像来源 | Docker Hub `weishaw/sub2api:latest` | 需从源码 `docker build` |
| 授权机制 | 无 | 远程授权（`license.*` 配置 + licenseserver） |
| Anthropic 对齐 | 基础 | `/v1/messages` 完整官方对齐（校验、签名、错误类型） |
| 分支 | `main` | `anthropic-api-style-v0.2.33` |