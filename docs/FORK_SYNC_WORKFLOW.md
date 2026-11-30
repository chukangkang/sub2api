# Fork 同步与功能分支维护指南

> 适用对象：`chukangkang/sub2api`（fork）相对上游 `Wei-Shaw/sub2api` 的自有功能分支。
> 本文档描述如何在上游持续更新时，低成本地把自有功能同步到新版本基线上。
> 最后更新：2026-11-30

## 1. 仓库与远程布局

| 远程 | 地址 | 用途 |
|---|---|---|
| `origin` | https://github.com/chukangkang/sub2api.git | 自己的 fork，日常推送目标 |
| `upstream` | https://github.com/Wei-Shaw/sub2api.git | 原始仓库，版本源头 |

### 分支角色

| 分支 | 基点 | 状态 |
|---|---|---|
| `main` | 始终跟随 `upstream/main` | 只接受 fast-forward，不做本地提交 |
| `anthropic-api-style-v0.2.4` | 0.2.4（分叉点 `bdb42e2`） | **存档分支**，不再更新，仅作移植来源参照 |
| `anthropic-api-style-v0.2.8` | 上游 v0.2.8 | **存档分支**（2026-10-19 起），仅作移植来源参照 |
| `anthropic-api-style-v0.2.17` | 上游 v0.2.17 | **存档分支**（2026-11-30 起），仅作移植来源参照 |
| `anthropic-api-style-v0.2.26` | 上游最新 main（v0.2.26） | **活跃功能分支**，承载全部自有功能 |

### 分支命名约定

`anthropic-api-style-v<基础版本号>`，后缀是该分支所基于的上游版本（不是下一个发布版本）。
例：基于 v0.2.8 的 main → `anthropic-api-style-v0.2.8`；上游出 v0.2.9 后 rebase 到位即改名为 `anthropic-api-style-v0.2.9`（`git branch -m` + 推新删旧）。

## 2. 自有功能清单（当前在 v0.2.26 分支上）

| 功能 | 主要文件 | 备注 |
|---|---|---|
| License 机器码绑定 | `backend/cmd/server/main.go` | ed25519 校验（`-sn` 参数）、`-machine-code` 打印注册码、机器码 = hostname + machine-id + product-uuid 三项必填（`SUB2API_DMI_PRODUCT_UUID` 可 env 覆盖）、内置 `LicensePublicKey`。**只动这一个文件**，是与上游冲突的唯一高风险点 |
| Anthropic `/v1/messages` 官方对齐 | `backend/internal/handler/gateway_anthropic_validation*.go`、`gateway_handler.go`、`openai_gateway_handler*.go`、`backend/internal/pkg/claude/constants.go`、`backend/internal/service/{domain_constants,setting_features}.go` | 请求校验、thinking 签名校验、max_tokens 上限表、错误 wire 类型对齐 |
| 杂项 | `.gitignore`（`backend/sub2api-linux*`）、`frontend/package.json`（pnpm `onlyBuiltDependencies`） | 低冲突风险 |

> 原则：**每个功能尽量收敛在自己的文件集合内**，这样 rebase 冲突面可控、可按功能独立提 PR。

## 3. 常规更新流程（上游出了新版本 / main 前进后）

### 3.1 同步 main

```powershell
git fetch upstream --tags --force
git checkout main
git merge --ff-only upstream/main   # 必须是 ff，否则说明 main 被污染，需排查
git push origin main
```

### 3.2 功能分支 rebase

```powershell
git checkout anthropic-api-style-v0.2.26
git rebase main
```

> 若 rebase 后上游 VERSION 已升版（如 0.2.26 → 0.2.27），顺手改名：
> `git branch -m anthropic-api-style-v0.2.26 anthropic-api-style-v0.2.27`，
> `git push -u origin anthropic-api-style-v0.2.27 && git push origin --delete anthropic-api-style-v0.2.26`

预期冲突点（按概率排序）：

1. **`backend/cmd/server/main.go`**（license 区）
   - 上游改了 import 区 / `var (...)` 构建变量区 / `main()` 开头的 flag 解析时必冲突。
   - 解决口诀：保留上游的新增内容 + 叠加 license 的四块代码：
     - import：`crypto/ed25519`、`crypto/sha256`、`encoding/base64`、`encoding/hex`、`fmt`
     - `var` 块：`LicensePublicKey` 常量
     - `const` 块 + `licenseIdentity` 结构体
     - `main()` 中 `-machine-code` / `-sn` flag 及其处理逻辑
     - 文件尾部的 license 函数群（`verifyLicense` … `isASCIISpace`）
2. **`backend/internal/handler/*.go`**（Anthropic 对齐区）
   - 常见于 `gateway_handler.go`、`openai_gateway_handler.go` 的同区域并行修改。
   - 解决原则：以上游新逻辑为底，把校验调用点（validate 入口、request_id 对齐、错误类型映射）重新挂回去。
3. **wire 相关文件**（`backend/cmd/server/wire.go`、`wire_gen.go`）
   - 若上游改了 DI 图，rebase 后需重新生成：`cd backend && go generate ./cmd/server`（wire）。
4. **测试文件**：多为「双方都在文件尾部追加测试」型冲突，两边都保留即可。

### 3.3 验证（每次 rebase 后必做）

```powershell
cd backend
go build ./...
go test -tags unit ./internal/handler/ ./internal/server/routes/ ./internal/pkg/claude/ -count=1
go test -tags unit ./internal/service/ -count=1
```

注意事项：
- `internal/service` 整包跑存在**上游预存的 flaky 测试**（`TestOllamaProbeCallback_StaleLongDoesNotOverrideNewShort`、`TestRecordCyberPolicyEvent_RuntimeSnapshotRefreshFailureKeepsStaleScope`，时序/CAS 敏感）。判定时先在纯净 `main` 上整包跑一遍作对照，失败集合相同即为预存问题，不算回归。
- Windows 下 Go 环境与坑见 `docs/FORK_SYNC_WORKFLOW.md` §5 与仓库记忆 `build-env.md`。

### 3.4 推送

```powershell
git push --force-with-lease origin anthropic-api-style-v0.2.26
```

rebase 改写历史，必须强推；用 `--force-with-lease` 防覆盖他人提交。

> 实战补充（2026-10-19，v0.2.15 → v0.2.17）：
> - rebase 前若有上次中断的残留（暂存区脏 + 一堆与 main 相同的未跟踪文件），先 `git reset --hard <分支>`，再用 `git hash-object` 对比未跟踪文件与 `main:<path>` 的 blob，一致的删掉再 rebase。
> - 本轮冲突点：`wire.go`/`wire_gen.go`（上游新增 CompositeRouteResolver/GeminiCachedContent 注入 vs 我方 SettingService 注入，两侧叠加）、`no_account_error.go`（上游 GPT-5.5 退役文案 vs 我方 not_found_error 统一，保留双方）、上游新测试 `TestClassifyNoAccountError_GPT55Retirement` 断言旧 wire type 需同步改为 `not_found_error`。

> 实战补充（2026-11-30，v0.2.17 → v0.2.26，走 §4 重建）：
> - 上游跨度 806 提交 / 1265 文件，判定重建优于 27 个提交逐个 rebase。
> - 分组应用净 diff（`git diff b0a02a330..<旧分支> -- <文件集>` + `git apply -3`）：license（`main.go`）、Anthropic 对齐（`backend/internal` + wire）、杂项（`.gitignore`、`frontend/package.json`、`backend/scripts/build-linux.*`、本文档）。
> - 实际冲突仅 3 文件：`gateway_handler.go`（上游把 body 读取错误处理抽成 `handleRequestBodyReadError`，保留上游）、`gateway_upstream_response.go`（上游新增 `writeGatewayErrorResponse` 统一出口，我方 error.type 归一改为在该出口传参 `NormalizeClaudeErrorType(...)`）、`openai_gateway_messages.go`（仅注释合并）、`.gitignore`（双方 allowlist 合并）。
> - 注意：`git apply -3` 的 `ours` = 目标分支（main/上游），`theirs` = 旧功能分支。

### 3.5 提 PR

- 每个功能独立一个 PR（license 一个、Anthropic 对齐一个），便于上游风格审查与回滚。
- PR 目标：`chukangkang/sub2api:main`。

## 4. 大版本跳跃时的重建流程（可选，替代长期 rebase）

当上游跨度太大（数百提交）、rebase 成本高于重建时：

1. 新建分支：`git checkout -b anthropic-api-style-v<新版本> main`
2. **License 功能**：取旧分支 license 提交的净 diff 应用
   ```powershell
   # 假设旧分支 license 区间为 A..B（只动 main.go）
   cmd /c "git diff A^..B -- backend\cmd\server\main.go > tmp_license.patch"
   git apply -3 tmp_license.patch   # 有冲突则手工按 §3.2-1 口诀解决
   git add backend/cmd/server/main.go
   git commit -m "feat(license): ..."
   ```
3. **其余功能**：按文件集取净 diff 一次性应用（冲突只解一次），比逐个 `cherry-pick` 更省：
   ```powershell
   cmd /c "git diff <旧基点>..<旧分支> -- backend\internal backend\cmd\server\wire.go backend\cmd\server\wire_gen.go > tmp_anthropic.patch"
   git apply -3 tmp_anthropic.patch
   ```
4. 验证（§3.3）→ 强推新分支 → 旧分支留档。

> 2026-09-23 的 v0.2.4 → v0.2.7 迁移就是按本节执行的，全程仅 2 处实质冲突（main.go license 区、一个测试文件尾部追加）。
>
> 2026-11-30 的 v0.2.17 → v0.2.26（上游 806 提交）同样走本节：license / Anthropic 对齐 / 杂项三组净 diff，实质冲突仅 3 个 Go 文件 + `.gitignore`。

## 5. 构建环境备忘

### WSL（首选）

- Debian 发行版内已装：Go 1.27.0（`~/go`，阿里云镜像）、git、python3.13-venv。
- 打包一行命令（`build-linux.sh` 自带环境自检，无需任何 export）：
  ```bash
  wsl -e bash /mnt/e/sd/sub2api/backend/scripts/build-linux.sh
  ```
- 产物 `backend/bin/sub2api`（ELF，embed 前端，~117MB）。
- 坑：`wsl -e bash -c "..."` 里嵌套引号/`$` 极易翻车，复杂命令写成 `.sh` 文件再执行。

### Windows（备用）

- Go 1.27.0 临时 SDK：`%TEMP%\gosdk-parent\go`（`tar -xf` 解压，勿用 Expand-Archive）；
  损坏特征 `package unsafe is not in std` → 重新下载解压，验证 `Test-Path "%TEMP%\gosdk-parent\go\src\unsafe\unsafe.go"`。
- 环境变量：`$env:GOROOT`、`$env:GOPATH="%TEMP%\gopath"`、`$env:GOPROXY="https://goproxy.cn,direct"`（proxy.golang.org 直连不通）。
- **PowerShell 编码陷阱**：`git diff ... > file` 会写成 UTF-16 导致 `git apply` 报 corrupt patch；
  一律用 `cmd /c "git diff ... > file"`。管道 `git diff | git apply` 同样会被 PS 编码破坏。
- 终端 cwd 可能在 `backend/` 或仓库根之间漂移，git 路径报错（`did not match any files`）时先 `pwd` 确认。

## 6. 快速检查清单（每次更新照做）

- [ ] `git fetch upstream --tags --force`
- [ ] `main` fast-forward 到 `upstream/main` 并推送 origin
- [ ] 功能分支 `git rebase main`（或按 §4 重建）
- [ ] 冲突解决后 `go build ./...` 通过
- [ ] 四组单元测试通过（flaky 对照法排除预存失败）
- [ ] `git push --force-with-lease`
- [ ] 按功能拆分 PR
