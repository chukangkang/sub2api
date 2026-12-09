# 授权服务端部署

> 对应 `backend/cmd/licenseserver`。客户端（网关）侧配置与协议见
> [`../../docs/REMOTE_LICENSE.md`](../../docs/REMOTE_LICENSE.md)。

## 0. 拉取代码

```bash
git clone -b anthropic-api-style-v0.2.28 https://github.com/chukangkang/sub2api.git
cd sub2api
```

验证关键文件存在：

```bash
ls backend/cmd/licenseserver/main.go   # 服务端入口
ls deploy/licenseserver/Dockerfile     # 容器构建
ls deploy/licenseserver/docker-compose.yml
```

> 如果只需要授权服务端而不关心网关本体，也可以 sparse checkout：
>
> ```bash
> git clone --filter=blob:none --sparse -b anthropic-api-style-v0.2.28 \
>   https://github.com/chukangkang/sub2api.git
> cd sub2api
> git sparse-checkout set backend deploy/licenseserver
> ```

> **网关本体（sub2api）部署**：本文档只覆盖授权服务端。网关的完整部署流程
> （拉代码 → 构建 → 启动 → 接入授权）见
> [`../DEPLOY_GATEWAY_CN.md`](../DEPLOY_GATEWAY_CN.md)。

## 1. 前置

| 项 | 要求 |
|---|---|
| 端口 | 默认 `8090`（仅内网/本机监听，由反代对外） |
| 存储 | 单文件 `licenses.json`，容量极小，但**必须持久化** |
| TLS | 必须在 Caddy/Nginx 终止；服务端自身只提供 HTTP |
| 备份 | `licenses.json` 即全部授权数据，纳入日常备份 |

服务端无数据库、无 Redis、无前端，一个静态二进制即可运行。

## 2. 方式 A：Docker Compose（推荐）

```bash
cd deploy/licenseserver
cp .env.example .env
# 写入管理 token（强烈建议用随机值）
sed -i "s/^LICENSE_ADMIN_TOKEN=.*/LICENSE_ADMIN_TOKEN=$(openssl rand -hex 32)/" .env

docker compose up -d --build
curl -s http://127.0.0.1:8090/healthz    # {"status":"ok"}
```

`docker-compose.yml` 的 build context 指向仓库根，`Dockerfile` 在
`deploy/licenseserver/`，因此**必须在仓库内**执行（或把整个仓库拷过去）。

数据卷：`licenseserver_data:/data`，`docker compose down` 不会删除；
`down -v` 会删，届时授权全部丢失。

## 3. 方式 B：systemd（裸机）

```bash
# 1) 编译（可在任意机器交叉编译，纯 Go 无 cgo）
cd backend
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o licenseserver ./cmd/licenseserver

# 2) 安装
sudo useradd -r -s /sbin/nologin sub2api
sudo mkdir -p /opt/sub2api-licenseserver /var/lib/sub2api-licenseserver
sudo install -m 0755 licenseserver /opt/sub2api-licenseserver/
sudo chown -R sub2api:sub2api /var/lib/sub2api-licenseserver

# 3) 管理 token（仅 root 可读）
echo "LICENSE_ADMIN_TOKEN=$(openssl rand -hex 32)" | sudo tee /etc/sub2api-licenseserver.env >/dev/null
sudo chmod 600 /etc/sub2api-licenseserver.env

# 4) 服务
sudo cp deploy/licenseserver/sub2api-licenseserver.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now sub2api-licenseserver
curl -s http://127.0.0.1:8090/healthz
```

## 4. 对外暴露（必须走 TLS）

网关配置里 `license.server_url` 是 `https://`，所以需要反代。

**Caddy**（追加一段）：

```caddyfile
license.example.com {
    # 只暴露客户端校验接口与健康检查，管理接口请走内网/VPN。
    @client path /api/v1/license/check /healthz
    handle @client {
        reverse_proxy 127.0.0.1:8090
    }
    handle {
        respond 403
    }
}
```

**Nginx**：

```nginx
server {
    listen 443 ssl http2;
    server_name license.example.com;

    ssl_certificate     /etc/letsencrypt/live/license.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/license.example.com/privkey.pem;

    location = /api/v1/license/check {
        proxy_pass http://127.0.0.1:8090;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
    location = /healthz {
        proxy_pass http://127.0.0.1:8090;
    }
    # 管理接口不对外，拒绝公网访问
    location / {
        return 403;
    }
}
```

> 重要：管理接口（`/api/v1/admin/licenses/**`）能签发任意授权，
> **不要**暴露到公网。需要用 curl 时走 SSH 隧道：
> `ssh -L 8090:127.0.0.1:8090 user@license-host`。

## 5. 签发第一张授权

```bash
# 在客户机器上取机器码
./sub2api -machine-code           # mc1.<64 hex>

# 在授权服务器上签发（走隧道或本机）
export ADMIN_TOKEN=$(sudo grep -oP '(?<=^LICENSE_ADMIN_TOKEN=).*' /etc/sub2api-licenseserver.env)

curl -s -X POST http://127.0.0.1:8090/api/v1/admin/licenses \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"machine_code":"mc1.<...>","expires_at":"2027-11-30T10:00:00Z","note":"客户A"}'
# → {"license_key":"lic_...", ...}
```

把返回的 `license_key` 交给客户，填进网关配置：

```yaml
license:
  server_url: https://license.example.com
  key: lic_...
  check_interval_seconds: 3600
  grace_period_seconds: 7200
  state_file: data/license-state.json
```

## 6. 日常运维

```bash
# 列表（含 revoked 状态与备注）
curl -s http://127.0.0.1:8090/api/v1/admin/licenses -H "Authorization: Bearer $ADMIN_TOKEN" | jq

# 续期
curl -s -X POST http://127.0.0.1:8090/api/v1/admin/licenses/<key>/renew \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"expires_at":"2028-11-30T10:00:00Z"}'

# 吊销
curl -s -X POST http://127.0.0.1:8090/api/v1/admin/licenses/<key>/revoke \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"note":"chargeback"}'

# 备份
docker cp sub2api-licenseserver:/data/licenses.json ./licenses-$(date +%F).json
```

授权变更会在客户端下一次心跳（最迟 1 小时）生效；吊销后客户端立即禁用网关，
续期后客户端自动恢复。

## 7. 故障排查

| 现象 | 排查 |
|---|---|
| 客户端 `license_never_verified` | 第一次校验未成功：检查 `server_url` 可达、证书有效、`key` 拼写 |
| 客户端 `license_grace_expired` | 服务端长时间不可达；先看 `/healthz` 与反代日志 |
| 客户端 `machine_mismatch` | 机器码变了（换机/重建容器丢了 `SUB2API_DMI_PRODUCT_UUID`） |
| 客户端 `revoked` | 授权被吊销，管理接口 renew 即可恢复 |
| 管理接口 503 | `LICENSE_ADMIN_TOKEN` 为空，管理面被主动关闭 |
| 管理接口 401 | token 不匹配（注意 `Bearer ` 前缀与多余空格） |
