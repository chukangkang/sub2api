# 远程授权（Remote License）设计与部署指南

> 替代原有的本地 `-sn` ed25519 签名授权。授权有效期由中心服务端决定，网关每
> 小时回连一次；连续失败超过宽限期即关闭 **API 网关转发**（管理面板保持可用）。

最后更新：2026-11-30

## 1. 行为定义

| 场景 | 结果 |
|---|---|
| `license.server_url` 或 `license.key` 为空 | **不启用**，网关不受限制（保证升级不断流） |
| 首次启动、从未成功校验过 | 关闭网关，`X-Sub2API-License-Status: license_never_verified` |
| 校验成功 | 正常放行 |
| 校验失败（网络/5xx/超时） | 仍在上次成功 + 宽限期内 → 放行；超过 → 关闭网关 |
| 服务端明确判定无效（吊销/机器码不符/过期） | **立即**关闭网关，不吃宽限期 |
| 授权 `expires_at` 已过 | 立即关闭网关，`license_expired` |
| 机器码无法采集（缺 hostname/machine-id/product-uuid） | 立即关闭网关，`machine_code_unavailable` |

「关闭网关」的范围：`/v1/*`、`/v1beta/*`、`/backend-api/codex/*`、
`/antigravity/*` 以及根路径别名（`/responses`、`/chat/completions` 等）返回 `403`；
`/api/v1/*` 管理面、登录、设置页**不受影响**，便于续期与排障。

错误按入口协议分别输出：

- Anthropic（`.../messages`）：`{"type":"error","error":{"type":"permission_error","message":...}}`
- OpenAI：`{"error":{"type":"invalid_request_error","code":"<reason>","message":...}}`
- Gemini：`{"error":{"code":403,"status":"PERMISSION_DENIED","message":...}}`

响应头 `X-Sub2API-License-Status` 携带阻塞原因，且**不会**泄漏服务端地址或
网络错误详情。

## 2. 网关侧配置

`backend/config.yaml`（或环境变量 `LICENSE_SERVER_URL` / `LICENSE_KEY`）：

```yaml
license:
  server_url: https://license.example.com   # 授权服务端地址
  key: lic_0123456789abcdef0123456789abcdef # 由服务端签发
  check_interval_seconds: 3600              # 默认 1 小时
  grace_period_seconds: 7200                # 默认 2 小时
  timeout_seconds: 15
  state_file: data/license-state.json       # 宽限期状态，重启不清零
```

机器码：

```bash
./sub2api -machine-code
# mc1.<64 hex>
```

机器码 = `sha256("sub2api-machine-code-salt-v1\n" + 归一化身份)`，
身份固定为 hostname + `/etc/machine-id` + `/sys/class/dmi/id/product_uuid`
（可用 `SUB2API_DMI_PRODUCT_UUID` 覆盖，容器场景常用）。
**算法与旧版本一致**，已发放的注册码可继续用于登记。

状态文件只信任同 `license.key` 的记录：换 key 后宽限期立即失效，避免用旧 key
的残留状态白嫖。

## 3. 授权服务端

代码在 `backend/internal/licenseserver`，可执行入口 `backend/cmd/licenseserver`。
部署方式（Docker Compose / systemd / TLS 反代 / 运维命令）见
[`../deploy/licenseserver/README.md`](../deploy/licenseserver/README.md)。

```bash
LICENSE_ADMIN_TOKEN=<strong-random> \
LICENSE_STORE_PATH=/var/lib/sub2api/licenses.json \
go run ./cmd/licenseserver -addr :8090 -release
```

环境变量：

| 变量 | 默认 | 说明 |
|---|---|---|
| `LICENSE_LISTEN_ADDR` | `:8090` | 监听地址 |
| `LICENSE_STORE_PATH` | `data/licenses.json` | 授权记录（原子写入） |
| `LICENSE_ADMIN_TOKEN` | 空 | 管理接口 Bearer token；**为空时管理接口整体关闭** |

### 3.1 接口

客户端调用（无需认证）：

```http
POST /api/v1/license/check
Content-Type: application/json

{"license_key":"lic_...","machine_code":"mc1...."}
```

响应：

```json
{"valid":true,"expires_at":"2027-11-30T10:00:00Z"}
{"valid":false,"reason":"machine_mismatch"}
```

`reason` 取值：`unknown_license` / `machine_mismatch` / `expired` / `revoked`。

管理接口（需要 `Authorization: Bearer <LICENSE_ADMIN_TOKEN>`）：

```http
POST /api/v1/admin/licenses
{"machine_code":"mc1....","expires_at":"2027-11-30T10:00:00Z","note":"客户 A"}
→ 201 {"license_key":"lic_...","machine_code":..., ...}

GET  /api/v1/admin/licenses
POST /api/v1/admin/licenses/<key>/revoke   {"note":"退款"}
POST /api/v1/admin/licenses/<key>/renew    {"expires_at":"2028-11-30T10:00:00Z"}
GET  /healthz
```

### 3.2 运维示例

```bash
# 为客户签发一年
curl -s -X POST https://license.example.com/api/v1/admin/licenses \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"machine_code":"mc1....","expires_at":"2027-11-30T10:00:00Z","note":"客户 A"}'

# 吊销
curl -s -X POST https://license.example.com/api/v1/admin/licenses/lic_xxx/revoke \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"note":"chargeback"}'
```

## 4. 上线顺序（重要）

1. 先部署授权服务端，签发客户的 license key。
2. 再升级网关，并在配置里填 `license.server_url` / `license.key`。
3. 若先升级网关但**不填**这两个配置项，网关保持不受限——不会因为漏配而断流。

## 5. 测试

```bash
cd backend
go test -tags unit -count=1 ./internal/license/ ./internal/licenseserver/ ./internal/server/middleware/
```

覆盖点：状态机（首次/成功/宽限期/过期/吊销/机器码不符/恢复）、状态文件持久化
与换 key 隔离、HTTP 客户端（超时、非 2xx、坏 JSON）、网关闸门三协议错误格式、
服务端签发/吊销/续期/列表与 token 鉴权。
