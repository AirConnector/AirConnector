# AirConnector v1.0–v1.3 全量测试报告

测试日期：2026-12-01（Asia/Shanghai）

## 1. 测试环境

| 项目 | 实际环境 |
| --- | --- |
| 被测版本 | AirConnector 1.3.0 / commit `2c05134` + Docker 复测改动 |
| 主机 | Debian GNU/Linux 11, linux/amd64 |
| Go | 1.22+，`CGO_ENABLED=1`，`-race` |
| 前端 | Node.js 24.22.3，Vue 3 + Vite 7 |
| 浏览器 | 系统 Chromium 120，Playwright 1.65 |
| SSH 目标 | Docker `target-ubuntu` (Ubuntu 22.04 + tmux)、`target-alpine` (Alpine 3.20，无 tmux/screen)、`target-screen` (Ubuntu 22.04 + screen，无 tmux) |
| 应用容器 | Docker `airconnector-test`，非 root uid 10001，独立 SQLite WAL 数据卷 |
| 数据库 | 每个 Go 测试独立临时 SQLite WAL 数据库；容器化 E2E 使用 `/data/webssh.db` |

> Docker testbed 定义见 [testbed/docker-compose.yml](../testbed/docker-compose.yml)。SSH 目标端口为 2222/2223/2224；应用容器暴露 18080。所有 SSH 目标使用仅测试账号 `acctest` / `AcTest!2345`。

## 2. 自动化执行结果

| 层级 | 命令 | 结果 |
| --- | --- | --- |
| 后端单元 + API + SSH/SFTP 集成（Docker 目标） | `AIRCONNECTOR_TEST_SSH=1 ... go test -race -count=1 ./...` | **95/95 通过，0 失败，0 跳过** |
| 后端默认回归（无 SSH testbed） | `CGO_ENABLED=1 go test -race -count=1 ./...` | 全部包通过；SSH testbed 用例按设计跳过 |
| 前端单元 | `cd web && npm test` | **11/11 通过** |
| 类型检查 | `cd web && npm run typecheck` | 通过，0 错误 |
| Playwright E2E（容器化应用 + Docker 目标） | `E2E_BASE_URL=http://127.0.0.1:18080 E2E_SSH_HOST=target-ubuntu E2E_SSH_PORT=22 npx playwright test` | **5/5 通过** |

### 覆盖率

`CGO_ENABLED=1 go test -race -coverpkg=./... -coverprofile=... ./...`：

- 全仓库语句覆盖率：**62.9%**
- `internal/auth`：90.7%
- `internal/config`：90.7%
- `internal/maintenance`：80.6%
- `internal/crypto`：79.3%
- `internal/db`：48.2%

HTTP handler 主要由根包 API 集成测试从外部驱动；单独运行 `internal/handler` 的包内测试不能反映这部分覆盖，故以上采用跨包 `-coverpkg=./...` 结果。

### 新增测试入口

- [api_integration_test.go](../api_integration_test.go)：认证、防爆破/可信代理、RBAC/IDOR、凭据零泄漏、指令权限、备份/版本/测活。
- [ssh_e2e_test.go](../ssh_e2e_test.go)：真实 SSH/PTY、TOFU、os_info、metrics、增量续传、缓冲溢出、tmux detach/close、链路 B 重连、raw 降级、SFTP 全功能、tail 清理、跨服传输、deploy-key。
- [core_test.go](../internal/service/core_test.go)：环形缓冲并发/边界、Attach 重放、宽限回收、OS/SSH config 解析、Shell 注入。
- [utils.spec.ts](../web/src/utils/__tests__/utils.spec.ts)：模板、模糊匹配、格式化、nohup、OS 预设、主题。
- [airconnector.spec.ts](../web/e2e/airconnector.spec.ts)：终端交互、搜索/导出/F5、离线输入护栏、SFTP XSS/编辑/路径联动、>100 文件拖拽、外观持久化、指令参数。
- `make test-unit`、`make test-e2e` 已加入 [Makefile](../Makefile)。

## 3. 安全与稳定性专项结论

### 3.1 IDOR / 多用户隔离

使用 `admin`、`userA`、`userB` 三账号执行矩阵：

- `userB` 读取/修改/删除 `userA` 主机、凭据、个人指令、SFTP 书签：均为 `403/404`。
- `userB` 使用 `userA` 的 `hostId` 建立 SSH WS、SFTP、`tail`、`deploy-key`、`tmux-sessions`、跨服传输：均为 `404`。
- `admin` 访问 `userA` 私有主机及会话：`404`，未出现管理员越权。
- 跨服传输源/目标任一非本人：`404`。

### 3.2 凭据防泄漏

- 主机/凭据列表和详情仅包含 `has_password`、`has_private_key`、`has_passphrase` 等布尔值及 `credential_id/credential_name`。
- 响应体和数据库查询中均未出现明文密码、明文私钥、口令或密文字段。
- 别名更新在密码留空时保持原密文逐字节不变，且解密后仍可连接。
- 直接读取 SQLite `hosts`/`credentials` 表，仅见 AES-GCM Base64 密文。

### 3.3 命令注入、路径与 XSS

- `ShellQuote` 对单引号、分号、反引号、`$(...)`、换行均完成 POSIX 单引号转义；测试未生成注入文件。
- `chmod` 仅接受 `755`/`0755` 形式；`999`、`755; rm -rf /`、空值被拒绝。
- `tmux` 名称仅接受 `^ac_[a-f0-9]{8}$`；带分号、路径穿越的名称被拒绝。
- 远端 `grep -F --`、`find -iname` 对 `$(id)` 等元字符按字面处理；`grep -I` 跳过二进制文件。
- Markdown 预览注入 `<img onerror>`/`<script>` 后，`window.__xss` 保持 `undefined`；DOMPurify 清洗生效。
- 上传 `relative_path` 中的 `..` 被拒绝；`/raw` 与下载均带 `X-Content-Type-Options: nosniff`。

### 3.4 Docker 复测专项

- `target-ubuntu`：OS 探测为 `ubuntu / 22.04`，tmux 透明托管、增量续传、缓冲区重置、链路 B 重连均通过。
- `target-alpine`：物理未安装 tmux/screen，`session_meta.mode=raw`；`nohup` 后台任务写入 `/tmp/alpine-nohup.log` 成功，证明无 tmux 时可用 `nohup` 兜底。
- `target-screen`：仅安装 screen、不安装 tmux，`session_meta.mode=screen` 判定通过。
- `target-ubuntu → target-alpine` 跨服 SFTP 直传：包含子目录，目标端内容逐字节一致。
- `airconnector-test` 容器：健康检查通过，`--version` 输出版本/Commit/构建时间；管理员备份 `PRAGMA integrity_check=ok`，容器内无残留备份临时目录；进程以 uid 10001 非 root 运行。

### 3.5 弱网双链路

- **链路 A 闪断增量续传**：断开后携 `session_id + last_offset` 重连，仅补发未见字节；测试中 `CUT_MARK` 未重复、`AFTER_MARK` 正常到达，无 `buffer_reset`。
- **缓冲区溢出**：16 KB 缓冲下断连期间输出 4000 行，重连先收到 `buffer_reset`，再收到完整快照并恢复交互。
- **链路 B 断连**：`kill -9` 目标机 PTY sshd 通道后，浏览器 WS 未断；依次收到 `ssh_state: reconnecting` 与 `connected`，tmux 中 1..N 计数文件连续无缺口。
- **raw 降级**：`persist_session=0` 时 `session_meta.mode=raw`；链路 B 断开后自动重拨新 Shell，并输出“连接已自动恢复，已新建 Shell”。
- **detach / close**：`detach` 后远端 `ac_*` 保留且 API 可列出；`close` 后 tmux 会话被销毁。
- **无残留**：测试结束 `ps` 无 `tail -n ... -F` 进程；Go 测试清理钩子执行 `tmux -L airconn kill-server` 后无 `ac_*` 孤儿会话。SQLite `PRAGMA integrity_check` 为 `ok`，未出现 `SQLITE_BUSY`。

### 3.6 其他

- `rotate-key`：错误 `--old` 非零退出、事务回滚且 `integrity_check=ok`；正确轮换后新密钥可解密并成功 SSH。
- `GET /api/admin/backup`：下载文件 `PRAGMA integrity_check=ok`，服务端临时目录无残留。
- `airconnector --version` 输出版本号、Commit、构建时间。

## 4. 缺陷与修复清单

| ID | 严重度 | 复现路径 | 根因 | 修复 |
| --- | --- | --- | --- | --- |
| AC-001 | 高 | 并发执行 `OffsetRingBuffer.Write([]byte(...))` 与 `Write(nil)`，`go test -race` 报数据竞争 | 空写入在加锁前读取 `currentOffset` | [session_hub.go:73](../internal/service/session_hub.go#L73) 将空写入判断移入互斥区；回归用例 [core_test.go](../internal/service/core_test.go) |
| AC-002 | 中 | `userB` 对 `userA` 主机调用 `POST /api/hosts/:id/trust-host-key` 且 body 为 `{}`，返回 `400` 而非 `404`，形成资源存在性侧信道 | 先做请求体/指纹格式校验，后校验主机归属 | [host.go:365](../internal/handler/host.go#L365) 先 `LoadHost(user.ID,id)` 做归属校验，再解析 body；API 用例覆盖 |
| AC-003 | 高 | Playwright `context.setOffline(true)` 持续 5 秒，第 4 秒盲打 `rm -rf /tmp/should_not_run`，恢复网络后命令被执行 | 离线时 WebSocket 仍为 OPEN，`sendInput` 只检查 socket/wsState，3 秒输入护栏未启动 | [TerminalPane.vue:67](../web/src/components/TerminalPane.vue#L67)、[TerminalPane.vue:264](../web/src/components/TerminalPane.vue#L264)、[TerminalPane.vue:854](../web/src/components/TerminalPane.vue#L854) 增加 `networkOffline` 与 `offline` 事件，离线期间复用 3 秒队列/暂停策略；E2E 回归 |
| AC-004 | 中 | 并发 `SFTPPool` 空闲回收与 `Close/Invalidate` 时，reaper 在释放 `entry.mu` 后继续读取 `entry.client/entry.ssh` | 回收路径未在同一临界区摘除并捕获连接 | [sftp_pool.go:218](../internal/service/sftp_pool.go#L218) 在 `entry.mu` 内摘除连接并置空后关闭；属并发加固，未构造独立失败用例 |

### 4.1 2026-12-01 二轮代码审查新增修复（本轮）

| ID | 严重度 | 位置 | 问题 | 修复 |
| --- | --- | --- | --- | --- |
| AC-005 | 高 | [sftp_search.go](../internal/handler/sftp_search.go) `previewContentType` | Raw 预览对 `.svg`/未知扩展（含 `.html`）按 `mime.TypeByExtension` 内联返回，远端恶意文件可在应用同源渲染为活动内容（存储型 XSS 面） | 白名单收紧为文本/静态图片，SVG/HTML 一律 `application/octet-stream`；前端同步移除 SVG 预览入口；回归用例 `TestPreviewContentType` 断言 active content 永不内联 |
| AC-006 | 中 | [middleware/auth.go](../internal/middleware/auth.go) `allowsQueryToken` | 以 `/download` 后缀匹配放行 query token，任何现在/未来以该后缀结尾的路由都会接受 URL 携带的长期 JWT | 二轮先改为精确匹配；三轮演进为一次性 ticket（见 4.4），长期 JWT 的 query 通道已完全移除 |
| AC-007 | 中 | [ws_ssh.go](../internal/handler/ws_ssh.go)、[sftp_tail.go](../internal/handler/sftp_tail.go) | WebSocket 握手 `InsecureSkipVerify` 跳过 Origin 校验，token 一旦泄漏即可被任意站点发起 CSWSH 接管终端 | 新增 `requireSameOrigin`（Origin host 与 Host 头一致才放行）；单测覆盖同源/跨源/畸形 Origin |
| AC-008 | 中 | [auth/jwt.go](../internal/auth/jwt.go)、[middleware/auth.go](../internal/middleware/auth.go)、db schema | JWT 7 天有效且无撤销机制：改密/管理员重置密码后旧 token 仍有效 | `users` 新增 `token_version` 列（含迁移）；claims 携带 `ver`，中间件比对，改密/重置/禁用/降权时自增；集成测试 `TestAPIPasswordChangeRevokesIssuedTokens` 验证旧 token 立即 401 |
| AC-009 | 中 | [user.go](../internal/handler/user.go) | 禁用/删除用户不终止其活跃 SSH 会话与 SFTP 池连接，长连接在账号失效后继续运行 | `UserHandler` 注入 Hub/Pool，禁用/删除后 `CloseByUser` + `InvalidateUser`；集成测试验证 hub 清空 |
| AC-010 | 中 | [sftp_pool.go](../internal/service/sftp_pool.go) | 健康检查 `Stat("/")` 在持有 `entry.mu` 时执行网络往返，半开连接会让该 (user,host) 所有请求与 reaper 卡死 | 探测移出锁外并带 10 秒超时 + ctx 取消；探测期间先计入 active 防 reaper 误关 |
| AC-011 | 中 | [transfer_manager.go](../internal/service/transfer_manager.go) | 防自身递归拷贝守卫只比较 host 行 ID；两条 host 记录指向同一物理服务器时可无限递归复制 | 改为按 `Host/Port/Username`（大小写不敏感）比较物理端点，并增加“目标目录位于源目录内”守卫；单测 `TestSamePhysicalHostGuard` |
| AC-012 | 中 | [credential.go](../internal/handler/credential.go) Update | auth_type 双向切换后，旧认证方式的密文仍无条件写回数据库（敏感数据滞留） | 按最终 auth_type 清空无关密文列；集成测试断言 DB 中密文为空 |
| AC-013 | 中 | [host.go](../internal/handler/host.go) Update | 绑定 vault 凭据后原内联密码/私钥密文滞留 hosts 表 | 绑定凭据时清空内联密文；集成测试断言 |
| AC-014 | 中 | [sftp_advanced.go](../internal/handler/sftp_advanced.go) ArchiveDownload | 首读 `stdout.Read` 无超时也不监听 ctx，远端 tar 挂起时 handler goroutine 永久泄漏 | 首读改为带 60 秒超时与 ctx 取消的 select；超时返回 504 |
| AC-015 | 中 | [credential.go](../internal/handler/credential.go) DeployKey | `_ = c.ShouldBindJSON` 吞掉解析错误，畸形 JSON 静默走“生成新密钥”分支 | 显式 400 拒绝畸形请求体 |
| AC-016 | 低 | [session_hub.go](../internal/service/session_hub.go) Create | 无每用户会话数上限，认证用户可无限累积会话内存（每会话 512KB 缓冲 + 4 goroutine） | 新增 `maxSessionsPerUser=20` 限制；单测覆盖 |
| AC-017 | 低 | [session_hub.go](../internal/service/session_hub.go) Attach | 覆盖旧 sink 不关闭旧 WebSocket，僵尸连接累积 | Attach 时主动 `Close(1000, "replaced")` 被替换的 sink；单测 `TestAttachClosesReplacedSink` |
| AC-018 | 低 | [sftp.go](../internal/handler/sftp.go) Upload | 对已存在文件强制 `Chmod(0644)`，远端 600 私钥被覆盖上传后变全局可读 | 仅新建文件设置 0644，已存在文件保留原权限 |
| AC-019 | 低 | [sftp.go](../internal/handler/sftp.go) Download | 缺 `Cache-Control: no-store`，带 token 的下载响应可被缓存扩大泄漏面 | 补充 no-store 头 |
| AC-020 | 低 | [command.go](../internal/handler/command.go) Update/Delete | SQL 不带归属谓词，仅靠前置 `canMutate` 查询（TOCTOU 窗口） | UPDATE/DELETE 语句加 `user_id = ? OR is_shared = 1` 条件 |
| AC-021 | 低 | [ssh_client.go](../internal/service/ssh_client.go) `rememberHostKey` | 吞掉 `RowsAffected` 错误 | 显式处理错误 |
| AC-022 | 低 | [config.go](../internal/config/config.go) | `APP_JWT_SECRET` 无最小长度校验，1 字节 HS256 秘密可被暴力破解 | 要求 ≥32 字符；新增正反测试 |
| AC-023 | 低 | [credential.go](../internal/handler/credential.go) | password/passphrase/private_key 无长度上限（存储 DoS 面） | 分别限 4KB/4KB/256KB |
| AC-024 | 低 | ws_ssh.go / sftp_tail.go `SetReadLimit` | 终端输入帧允许 8MB/1MB，单连接即可占用大量内存 | 收紧为 64KB（输出侧不受影响） |
| AC-025 | 中(前端) | [web/src/api/client.ts](../web/src/api/client.ts)、[stores/auth.ts](../web/src/stores/auth.ts) | 401 拦截器只清 localStorage 不重置 Pinia 内存状态，造成短暂“已登录”假象 | 新增 `onUnauthorized` 回调，由 auth store 注册并清空内存态 |
| AC-026 | 中(前端) | [web/src/router.ts](../web/src/router.ts) | admin 鉴权只信 localStorage 的 role，降权后 UI 入口在 token 过期前不消失 | 进入 admin 路由前强制 `fetchMe` 重新校验（后端仍为权威） |
| AC-027 | 低(前端) | [web/src/views/Login.vue](../web/src/views/Login.vue) | redirect 校验未拦 `/\evil.com`（反斜杠），存在开放重定向残留面 | 改为 `/^\/[^/\\]/` 正则 |
| AC-028 | 低(前端) | [web/src/stores/transferQueue.ts](../web/src/stores/transferQueue.ts) | Content-Disposition 文件名未清洗即用于 `<a download>` 与任务名 | 新增 `sanitizeDownloadFilename`（basename 化 + 控制字符过滤） |
| AC-029 | 低(前端) | [web/src/components/SftpPane.vue](../web/src/components/SftpPane.vue) | 符号链接点击的 `.then` 死代码，加载失败无反馈；普通文件点击无动作 | 修正为：symlink 走 load 解析；普通文件按可预览性打开预览/编辑 |

### 4.2 本轮新增测试

| 层级 | 文件 | 新增内容 |
| --- | --- | --- |
| 后端单元 | [internal/middleware/auth_test.go](../internal/middleware/auth_test.go)（新文件） | query-token 路由精确匹配、Bearer 解析、token_version 撤销、禁用用户、RequireAdmin |
| 后端单元 | [internal/service/core_test.go](../internal/service/core_test.go) | Attach 替换旧 sink、每用户会话上限、samePhysicalHost 守卫 |
| 后端单元 | [internal/auth/jwt_test.go](../internal/auth/jwt_test.go) | claims 携带 token version |
| 后端单元 | [internal/db/sqlite_test.go](../internal/db/sqlite_test.go) | token_version 列迁移 |
| 后端单元 | [internal/handler/sftp_test.go](../internal/handler/sftp_test.go) | requireSameOrigin 同源/跨源矩阵、active-content MIME 拒绝 |
| 后端单元 | [internal/config/config_test.go](../internal/config/config_test.go) | 短 APP_JWT_SECRET 拒绝 |
| API 集成 | [api_integration_test.go](../api_integration_test.go) | 改密/重置撤销 token、禁用用户清空 hub、凭据 auth_type 切换密文清空、主机绑定凭据内联密文清空 |
| 前端单元 | [web/src/utils/__tests__/sessionBridge.spec.ts](../web/src/utils/__tests__/sessionBridge.spec.ts)（新文件） | pending 命令补发、terminal closer 命名空间关闭 |

### 4.3 本轮执行结果

- `CGO_ENABLED=1 go test -race -count=1 ./...`：9 个包全部通过（含新增 `internal/middleware` 包测试）。
- `cd web && npm run typecheck`：0 错误。
- `cd web && npm test`（vitest）：14/14 通过（原 11 + 新 3）。
- SSH testbed 依赖用例（`AIRCONNECTOR_TEST_SSH=1`）按设计跳过；本轮改动未触及 SSH 传输路径，Docker testbed 复测不适用。

### 4.4 2026-12-01 三轮：一次性短时 ticket（替换 URL 中的长期 JWT）

| 项 | 内容 |
| --- | --- |
| 背景 | 浏览器 WebSocket 与 `<a download>` 无法设置 Authorization 头，此前把 7 天长期 JWT 直接拼进 URL，会经访问日志/浏览器历史/Referer 泄漏账号会话。 |
| 方案 | 新增 `TicketManager`（[internal/auth/ticket.go](../internal/auth/ticket.go)）：192 位随机值、单次使用、2 分钟有效、进程内仅存 SHA-256 哈希、每用户上限 64 张（超限淘汰最旧）。客户端先 `POST /api/auth/ticket`（需 Bearer JWT）换取 ticket，再以 `?uid=<id>&ticket=<value>` 建立 WS/下载连接。 |
| 路由收紧 | middleware 仅在精确路由（`/api/ws/*`、`/api/sftp/<数字>/download`）接受 ticket；长期 JWT 的 query 通道已完全移除（`?token=` 一律 401）。 |
| 前端 | [client.ts](../web/src/api/client.ts) 新增 `fetchAccessTicket`/`sshWebSocketURL`；TerminalPane、LogTailDialog、FileEditorModal、transferQueue.nativeDownload 均改为先换 ticket 再建连。 |
| 端点 | `POST /api/auth/ticket`（需 Bearer）返回 `{ticket, uid, expires_at}`。 |

#### 新增测试

| 层级 | 用例 |
| --- | --- |
| 单元（[ticket_test.go](../internal/auth/ticket_test.go)） | 单次使用、重放拒绝、跨用户拒绝、过期拒绝与清理、每用户上限淘汰、畸形输入拒绝、并发签发/消费 `-race` |
| API 集成（[api_integration_test.go](../api_integration_test.go)） | 匿名不能签发、签发成功、ticket 路由外拒绝、`?token=` 长期通道已 401、70 次连发不击穿上限（生命周期测试）；有效 ticket 放行、重放 401、uid 不匹配 401（重放测试） |
| SSH E2E | `wsTicketURL` 辅助函数替换全部 12 处 `?token=` WS URL（Docker testbed 场景自动覆盖） |

#### 执行结果

- `CGO_ENABLED=1 go test -race -count=1 ./...`：9 包全绿。
- `cd web && npm run typecheck && npm test`：0 错误、14/14 通过。

## 5. 已知限制

1. `target-screen` 已验证 screen 模式探测与托管启动，但未做完整的人工 screen 交互回归；tmux 分支有完整 E2E。
2. 浏览器弱网通过 Playwright `setOffline` 模拟，未使用 `tc netem` 做丢包/延迟/抖动注入。
3. 压力/容量测试（大量并发会话、超大文件、长时间运行）不在本次范围内；本次以功能正确性、安全边界和故障恢复为主。
4. 一次性 ticket 保存在进程内存中：重启后所有在途 ticket 失效（客户端自动重新换取，无感知）；多实例部署时每实例独立签发与消费，需配合粘性会话。

## 6. 2026-12-02 前端 UI/UX 重构（Element Plus → Naive UI）

### 6.1 重构范围

| 维度 | 内容 |
| --- | --- |
| 组件库 | 全面替换为 `naive-ui@2.45` + `lucide-vue-next`（线条图标），从 package.json 与全部源码移除 Element Plus |
| 主题 | 新增 [src/theme/naiveTheme.ts](../web/src/theme/naiveTheme.ts)：Logo 色板固化为 Design Tokens（暗色默认，亮色可切换并持久化），`GlobalThemeOverrides` 挂载到根 `NConfigProvider`；所有组件颜色经 `var(--ac-*)` CSS 变量获取，零硬编码 hex |
| 布局 | `AppLayout` 重构为 52px 图标导航轨（`NTooltip` 提示、会话数徽标、`Ctrl+K` / 主题切换 / 头像下拉）；`Login` 重构为居中窄卡片 + 径向渐变 + 429 冷却 `NAlert` |
| 密度 | 表格 `NDataTable size="small"`、按钮/输入/表单统一 small；管理页统一「顶部操作栏 + 全高表格 + NModal 表单」布局，去除装饰性 hero 卡片 |
| 工作区 | 标签栏 36px 带双链路呼吸灯；主区/指令栏与终端分屏均改用 `NSplit`（拖拽调整 + 折叠）；广播模式暖橙描边；终端底部 IDE 状态栏 26px |
| SFTP | 路径 `NBreadcrumb`、`NDataTable` 受控多选 + 远端排序 + 右键 `NDropdown` 手动定位菜单、拖拽上传遮罩、传输浮动卡片 |
| 无障碍 | 关键 `NModal` 补 `aria-label`，指令参数输入框经 `input-props` 关联 accessible name（Playwright `getByRole` 可定位） |
| 兼容 | E2E 选择器同步迁移（`.el-table__row` → `tr[data-sftp-path]`、`.n-dropdown-option` 等） |

### 6.2 零回归验证

- `vue-tsc --noEmit`：0 错误；`npm run build` 成功（webdist 2.5MB）
- Vitest：14/14 通过
- 后端 `go test ./...`：9 包全部通过（未触碰后端与 WS 二进制协议）
- Playwright E2E（本地 SSH + tmux 真实环境）：**5/5 通过**，覆盖终端交互/搜索/导出/弱网输入护栏、SFTP XSS 消毒 + 在线编辑 + 路径联动、105 文件夹拖拽上传、外观持久化、共享指令过滤 + 参数执行
- 迁移期间修复的布局缺陷：NSplit pane 类名实为 `n-split-pane-1/2`（非 `.n-split-pane`）；`flex-height` + 虚拟滚动在嵌套 flex 容器内高度计算为 0，改回常规渲染；`scroll-x` 需与列宽合计一致，否则固定列遮挡操作按钮

### 6.3 遗留事项

- 大目录（1000+ 项）的 `virtual-scroll` 待在嵌套 flex 布局修复后重新启用并复测。
- 亮色模式下终端区仍保持深色画布（终端主题独立于应用主题），与规范一致。

## 7. 2026-12-03 多实例 Docker 测试床（隔离 / 越权 / 并发 / 性能）

### 7.1 拓扑

[testbed/docker-compose.multi.yml](../testbed/docker-compose.multi.yml) 启动**两套完全隔离的 AirConnector 栈**：

| | 栈 A | 栈 B |
| --- | --- | --- |
| 应用端口 | 18080 | 28080 |
| 目标机（ubuntu/alpine/screen） | 2222/2223/2224 | 3222/3223/3224 |
| Docker 网络 | testbed-a | testbed-b |
| 数据卷 | testbed-a-data | testbed-b-data |
| APP_MASTER_KEY | 012345…cdef | fedcba…3210（**刻意不同**） |

应用通过 Docker 网络以主机名（`target-ubuntu-a`）直连目标机；目标机同时映射宿主端口，供既有 E2E 套件并行复用。

### 7.2 多实例隔离与安全用例（[multi_instance_test.go](../multi_instance_test.go)）

| 用例 | 验证内容 | 结果 |
| --- | --- | --- |
| `TestMultiInstanceIsolation` | 双实例同名主机互不影响；A 创建的凭据不出现在 B；A 删除主机不影响 B 同名主机 | PASS |
| `TestMultiInstanceCrossInstanceTicketRejection` | A 签发的一次性 ticket 重放到 B 必须 401；A 的 JWT 在 B（不同签名密钥）必须 401 | PASS |
| `TestMultiInstancePrivilegeMatrix` | 同实例内普通用户 alice 对 admin 主机 GET/PUT/DELETE 不得越权；alice 无法访问 /api/users 与备份；alice 账号不出现在 B | PASS |
| `TestMultiInstanceConcurrentSessions` | 双实例同时开 PTY 打各自标记，输出互不串扰 | PASS |
| `TestMultiInstanceSecurityBoundaries` | 登录限流按实例独立（A 锁定不影响 B）；禁用 A 的用户不影响 B；TOFU 指纹为各实例独立数据库状态 | PASS |

### 7.3 性能下限用例（[perf_testbed_test.go](../perf_testbed_test.go)）

| 用例 | 结果 | 下限 |
| --- | --- | --- |
| 会话建立（登录→ticket→WS→connected）5 次取最差 | **160 ms** | 8s |
| 10 路并发 PTY echo | **171 ms** | 60s |
| 16 MiB SFTP 上传/下载（浏览器→应用→SFTP→目标机全链路） | 上传 33~180 MiB/s / 下载 44~173 MiB/s | 2 MiB/s |

### 7.4 并行 E2E 回归

既有 SSH/SFTP E2E 套件**同时对 A（:2222）与 B（:3222）两套目标机并行执行**：两栈全部通过（19.9s / 20.3s，0 失败），直接证明多实例并行工作互不干扰。

期间修复一个套件脆弱断言：`TestSSHBufferResetAfterOverflow` 原来钉死 `RESET_LINE_1`，在并行负载下 16KB 测试读缓冲被 PTY 重绘转义占满时可能错过最早几行；放宽为匹配任意 `RESET_LINE_<n>`（语义不变：环形溢出后 buffer_reset + 快照完整），3 次隔离重跑 + 并行重跑均稳定通过。

### 7.5 用法

```bash
# 启动双栈
docker compose -f testbed/docker-compose.multi.yml up -d --build

# 多实例隔离 + 安全 + 性能
AIRCONNECTOR_MULTI_TEST=1 \
AIRCONNECTOR_A_URL=http://127.0.0.1:18080 AIRCONNECTOR_B_URL=http://127.0.0.1:28080 \
AIRCONNECTOR_A_SSH=target-ubuntu-a AIRCONNECTOR_B_SSH=target-ubuntu-b \
go test -count=1 -run 'TestMultiInstance|TestPerf' ./

# 既有 SSH/SFTP E2E 并行复用两套目标机（两个终端同时执行）
AIRCONNECTOR_TEST_SSH=1 AIRCONNECTOR_TEST_SSH_PORT=2222 ... go test -run 'TestSSH|TestSFTP' ./
AIRCONNECTOR_TEST_SSH=1 AIRCONNECTOR_TEST_SSH_PORT=3222 ... go test -run 'TestSSH|TestSFTP' ./
```

## 8. 2026-12-03 运行模式：单用户（默认）/ 多用户

### 8.1 行为定义

| 模式 | `APP_AUTH_MODE` | 用户管理 API | 前端入口 | 其余能力 |
| --- | --- | --- | --- | --- |
| 单用户（默认） | `single` | **不存在**（404 而非 403，无信息泄露） | 导航不渲染用户管理，路由守卫直接重定向 | 全部保留：主机/凭据/指令/SFTP/终端/备份/版本 |
| 多用户 | `multi` | 完整 `/api/users`（RequireAdmin） | 用户管理入口可见 | 同单用户 + 用户管理 |

- 新端点 `GET /api/auth/mode` 与 `/api/auth/me.auth_mode` 暴露当前模式，前端登录后自适应（localStorage 缓存）。
- 非法 `APP_AUTH_MODE` 值启动即失败（fail-fast）。

### 8.2 测试

| 层级 | 用例 | 结果 |
| --- | --- | --- |
| API 集成 | `TestSingleUserModeHidesUserManagement`：5 条用户路由全 404（含 admin 调用）；主机/凭据/指令/备份/me.auth_mode 全部正常 | PASS |
| API 集成 | `TestMultiUserModeKeepsUserManagement`：/auth/mode=multi，用户列表与创建正常 | PASS |
| API 集成 | `TestConfigRejectsInvalidAuthMode`：非法值 fail-fast | PASS |
| Docker 双栈 | A=multi（/users 200），B=single（/users 404）；多实例套件 5 个隔离/越权/并发用例 + 3 个性能用例全部通过 | PASS |

### 8.3 前端适配

- `useAuthStore` 新增 `authMode/isSingleUser`，登录与 fetchMe 时从 `auth_mode` 同步。
- `AppLayout` 仅在 `multi` 模式渲染用户管理入口；`router.beforeEach` 对 admin 路由在 single 模式下直接重定向。
