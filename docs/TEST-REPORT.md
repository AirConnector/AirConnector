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

修复后已重新执行全量 Go race 测试、前端单测/类型检查与 Playwright E2E，结果均为通过。

## 5. 已知限制

1. `target-screen` 已验证 screen 模式探测与托管启动，但未做完整的人工 screen 交互回归；tmux 分支有完整 E2E。
2. 浏览器弱网通过 Playwright `setOffline` 模拟，未使用 `tc netem` 做丢包/延迟/抖动注入。
3. 压力/容量测试（大量并发会话、超大文件、长时间运行）不在本次范围内；本次以功能正确性、安全边界和故障恢复为主。
