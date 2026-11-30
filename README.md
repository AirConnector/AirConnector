# AirConnector

[![Docker build](https://github.com/AirConnector/AirConnector/actions/workflows/docker.yml/badge.svg)](https://github.com/AirConnector/AirConnector/actions/workflows/docker.yml)

AirConnector 是一款轻量级、单二进制部署的 WebSSH 与 SFTP 管理工具。浏览器直接连接 AirConnector，AirConnector 再以 SSH/SFTP 直连目标 Linux 主机，不依赖任何外部中间件。

- **后端**：Go 1.22+ · Gin · coder/websocket · x/crypto/ssh · pkg/sftp · modernc.org/sqlite
- **前端**：Vue 3 · TypeScript · Vite · Element Plus · xterm.js · CodeMirror 6
- **存储**：单机 SQLite（WAL 模式），敏感凭据使用 AES-256-GCM 加密
- **交付**：前端构建产物通过 `embed.FS` 内嵌，最终产物是单个可执行文件

## 界面预览

![AirConnector 登录](docs/screenshots/login.png)

![终端工作区与快捷指令](docs/screenshots/workspace.png)

![SFTP 文件管理与传输队列](docs/screenshots/sftp.png)

## 功能

- 多用户 JWT 鉴权，`admin` / `user` 两种角色
- 登录防爆破：同一账号连续失败 3 次后冷却 10 分钟，登录页实时倒计时
- 主机资产、分组与凭据严格按用户隔离
- WebSocket SSH 终端：PTY、窗口自适应、心跳、断线重连提示
- Linux/PuTTY 风格复制粘贴：选中即复制、右键粘贴、`Ctrl+Shift+C/V` 快捷复制粘贴
- 静默系统探测：独立 SSH Session 读取 `/etc/os-release`，缓存并通知前端
- 个人/共享指令库，按系统与版本多选适配；共享库仅管理员可维护
- 终端右侧快捷指令面板：系统过滤、关键词搜索、选中后一键上屏执行
- SFTP 文件浏览、路径跳转、隐藏文件、排序、新建、重命名/移动、递归删除
- 在线文本编辑：CodeMirror 6 语法高亮、`Ctrl+S` 保存、5 MB 与二进制安全限制
- 流式上传/下载、拖拽文件夹递归上传、最多 3 个并发的传输队列、进度与取消
- 超过 500 MB 的文件自动引导至浏览器原生下载通道

## 快速开始

### 构建

要求：Go 1.22+、Node.js 20.19+、npm。构建已在 Go 1.22.12 与 Go 1.27 下验证。

```bash
# 1. 安装并构建前端（产物输出到 ../webdist）
cd web
npm ci
npm run build
cd ..

# 2. 编译单二进制
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o airconnector .
```

也可以直接使用 Makefile：

```bash
make deps     # 安装前端依赖
make build    # 构建前端 + Go 单二进制
make test     # Go 测试 + 前端类型检查
```

### 运行

```bash
export APP_MASTER_KEY="$(openssl rand -hex 32)"
./airconnector
```

首次启动会创建管理员。如果未设置 `APP_INIT_ADMIN_PASS`，随机密码会打印到 stdout，仅显示一次：

```text
  AirConnector initial administrator created
  Username: admin
  Password: xxxxxxxxxxxxxxxx
```

打开 `http://<服务器地址>:8080` 登录。

## Docker 部署

GitHub Actions 会自动构建并推送多架构镜像到 GitHub Container Registry：

- `linux/amd64`
- `linux/arm64`

镜像地址：`ghcr.io/airconnector/airconnector:latest`

Docker 会根据宿主机架构自动选择对应镜像。

### docker run

请妥善保存 `APP_MASTER_KEY`：后续重启必须使用同一密钥，否则已存的主机凭据无法解密。

```bash
export APP_MASTER_KEY="$(openssl rand -hex 32)"

docker run -d --name airconnector \
  --restart unless-stopped \
  -p 8080:8080 \
  -e APP_MASTER_KEY="$APP_MASTER_KEY" \
  -v airconnector-data:/data \
  ghcr.io/airconnector/airconnector:latest

docker logs airconnector
```

首次启动时，随机管理员密码会出现在容器日志中。数据持久化在 `airconnector-data` 卷的 `/data/webssh.db`。

如 GHCR 包未设为公开，需要先登录：

```bash
echo "$GITHUB_TOKEN" | docker login ghcr.io -u <github-user> --password-stdin
```

### Docker Compose

```bash
cp .env.example .env
# 编辑 .env，填入 APP_MASTER_KEY
docker compose pull
docker compose up -d
docker compose logs -f airconnector
```

也可以直接在本机构建：

```bash
docker compose up -d --build
# 或
make docker-build
```

容器使用非 root 用户 `airconnector` 运行，仅暴露 8080，`/data` 挂载为持久卷。若使用 bind mount，请确保目录对 UID/GID `10001` 可写。

> 剪贴板读取 API 仅在 HTTPS 或 localhost 安全上下文中可用。局域网 HTTP 访问时，选中即复制会自动降级到 `execCommand('copy')`；右键粘贴会提示改用 `Shift+Insert` 或 `Ctrl+Shift+V`。生产环境建议通过反向代理启用 HTTPS。

## 环境变量

| 变量 | 必填 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `APP_MASTER_KEY` | 是 | — | 32 字节主密钥，支持 64 位 Hex 或 32 字节 Base64。非法或缺失时进程立即退出 |
| `APP_JWT_SECRET` | 否 | 由主密钥 HMAC 派生 | JWT 签名密钥；未设置时按 `HMAC-SHA256(masterKey, "jwt-secret")` 确定性派生 |
| `APP_LISTEN_ADDR` | 否 | `:8080` | HTTP 监听地址 |
| `APP_DB_PATH` | 否 | `./data/webssh.db`（容器内 `/data/webssh.db`） | SQLite 文件路径，自动创建父目录 |
| `APP_INIT_ADMIN_USER` | 否 | `admin` | 空数据库时初始化的管理员用户名 |
| `APP_INIT_ADMIN_PASS` | 否 | 随机生成并打印 | 空数据库时初始化的管理员密码 |

## 项目结构

```text
.
├── main.go                     # 配置加载、依赖装配、路由、嵌入前端、优雅退出
├── internal/
│   ├── config/                 # 环境变量解析与主密钥强校验
│   ├── crypto/                 # AES-256-GCM
│   ├── auth/                   # JWT 签发与校验、内存登录限流
│   ├── db/                     # SQLite WAL、DDL、管理员种子
│   ├── middleware/             # JWT 鉴权、管理员拦截、安全响应头
│   ├── model/                  # 数据模型
│   ├── service/
│   │   ├── ssh_client.go       # SSH 拨号、密码/私钥认证、系统探测
│   │   └── sftp_pool.go        # 带空闲回收的 SFTP 连接池
│   └── handler/
│       ├── auth.go             # 登录、当前用户、修改密码
│       ├── user.go             # 管理员用户管理
│       ├── host.go             # 主机 CRUD、连接测试
│       ├── command.go          # 指令 CRUD 与系统匹配
│       ├── ws_ssh.go           # WebSocket ↔ SSH PTY
│       └── sftp.go             # SFTP 浏览、上传、下载、在线读写
├── web/                        # Vue 3 + Vite 源码
├── webdist/                    # 构建后的前端资源（嵌入二进制）
├── Dockerfile                  # 多阶段、多架构镜像构建
├── compose.yaml                # Docker Compose 部署
├── .env.example                # 环境变量模板
└── .github/workflows/docker.yml # GitHub Actions 多架构构建与推送
```

## GitHub Actions 与镜像发布

工作流文件：[.github/workflows/docker.yml](.github/workflows/docker.yml)

触发条件：

- 推送到 `main`
- 推送 `v*` 标签
- 手动 `workflow_dispatch`

工作流使用 QEMU + Docker Buildx 构建 `linux/amd64` 与 `linux/arm64`，并推送到：

```text
ghcr.io/airconnector/airconnector
```

镜像标签：

- `main`：主分支最新构建
- `latest`：默认分支最新构建
- `v1.2.3` / `1.2.3` / `1.2`：Git 版本标签
- `sha-<short>`：提交级不可变标签

工作流启用了 GitHub Actions 缓存、SBOM 与 build provenance。首次发布后，可在仓库的 **Packages** 页面将 GHCR 包设为 Public，或以 GitHub Token 登录后拉取。

## API 概览

所有 `/api` 接口（除登录和健康检查）均要求 `Authorization: Bearer <jwt>`。WebSocket 与原生下载支持通过 `?token=<jwt>` 传入令牌。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/auth/login` | 登录；连续失败 3 次返回 `429` 与 `Retry-After` |
| `GET` | `/api/auth/me` | 当前用户 |
| `POST` | `/api/auth/change-password` | 修改自己的密码 |
| `GET/POST` | `/api/hosts` | 主机列表 / 新增 |
| `GET/PUT/DELETE` | `/api/hosts/:id` | 主机详情 / 更新 / 删除 |
| `POST` | `/api/hosts/:id/test` | 测试 SSH 连接并探测系统 |
| `GET/POST` | `/api/commands` | 指令列表 / 新增 |
| `GET` | `/api/commands/match` | 按 `scope`、`os_name`、`os_version` 过滤 |
| `PUT/DELETE` | `/api/commands/:id` | 修改 / 删除指令 |
| `GET` | `/api/sftp/:hostId/list` | 列目录 |
| `POST` | `/api/sftp/:hostId/mkdir` | 递归创建目录 |
| `POST` | `/api/sftp/:hostId/rename` | 重命名 / 移动 |
| `DELETE` | `/api/sftp/:hostId/remove` | 删除文件或递归删除目录 |
| `GET/PUT` | `/api/sftp/:hostId/read` / `write` | 在线读取 / 保存 |
| `POST` | `/api/sftp/:hostId/upload` | 流式上传 |
| `GET` | `/api/sftp/:hostId/download` | 流式下载（支持 Range） |
| `GET` | `/api/ws/ssh/:hostId` | WebSocket SSH PTY |
| `GET/POST/PUT/DELETE` | `/api/users[...]` | 管理员用户管理 |

WebSocket 帧约定：

- **Binary**：PTY 标准输入/输出字节流
- **Text JSON**：`resize`、`ping`，以及后端下发的 `pong`、`os_info`、`error`、`exit`

## 安全设计

- 主机密码、私钥、私钥口令均以 AES-256-GCM 加密后落库；每次使用 12 字节随机 Nonce，存储格式为 `base64(nonce || ciphertext)`。
- 主机 API 只返回 `has_password`、`has_private_key`、`has_passphrase` 布尔状态，不返回明文或密文。
- 更新主机时，空凭据字段保留原加密值。
- 所有主机、SFTP、WebSocket 查询都强制附带 `user_id`；管理员也不能访问其他用户资产。
- 指令库：个人库仅创建者可见可改；共享库全部用户可见，仅管理员可写。
- JWT 每次请求都会回查用户状态，禁用账号立即失效；默认有效期 7 天。
- 登录防爆破：同一用户名连续失败 3 次后进入 10 分钟冷却，期间即使密码正确也会返回 `429 Too Many Requests`，并携带 `Retry-After` 与 `retry_after_seconds`。成功登录会立即清零失败计数。
- 冷却计数仅保存在服务进程内存，不写入 SQLite；服务重启后自动清空。不同账号之间的计数互相独立，登录页允许切换到其他账号。
- 安全响应头包含 CSP、`X-Frame-Options: DENY`、`nosniff`、`Referrer-Policy` 等。
- 数据库启用 WAL、外键约束与 `busy_timeout=5000`；数据库文件权限设为 `0600`。
- 在线编辑限制 5 MB，并检查前 512 字节中的 NUL 字节。
- 上传使用 `multipart.Reader` + `io.Copy` 直接写入 SFTP，不将整个文件缓存在内存或临时磁盘。
- 上传 `relative_path` 会拒绝 `..`、NUL 和绝对路径逃逸。

> SSH 主机密钥当前采用直连信任模式（未维护 `known_hosts`），适合受控内网。若运行在不可信网络，建议在反向代理或网络层增加额外校验。

## 验收与测试

```bash
go test ./...
go vet ./...
cd web && npm run typecheck && npm run build
```

已覆盖：

- 缺少/非法 `APP_MASTER_KEY` 时 Fail-Fast
- 凭据密文落库、接口不泄漏凭据、更新时空凭据保留
- 用户隔离：伪造 hostId / commandId 返回 404/403，管理员同样受限
- 共享指令写权限、个人指令隔离、系统版本匹配（含 `*` 与版本前缀）
- 禁用用户即时失效、管理员自保护、级联删除、WAL 模式
- 登录连续失败 3 次触发 10 分钟冷却、正确密码在冷却期仍被拒绝、成功登录清零、其他用户不受影响、进程重启后冷却状态清空
- WebSocket 二进制 PTY 输入输出、resize、ping/pong、静默 OS 探测
- 密码与私钥（含加密私钥）认证
- SFTP 列表、递归建目录、流式上传、路径穿越阻断、在线编辑、二进制/超限拒绝、Range 下载、递归删除
- 浏览器端：登录、主机连接、多标签会话、终端自适应、选中复制/右键粘贴、指令面板个人/共享切换与手动系统过滤、一键执行、SFTP 文件夹递归拖拽上传、传输队列、CodeMirror 编辑与 `Ctrl+S` 保存、下载
- 单二进制在仅配置 `APP_MASTER_KEY` 的干净目录中启动
- Dockerfile 使用 `$BUILDPLATFORM` 原生构建前端，并通过 `GOOS/GOARCH` 交叉编译后端；多架构工作流由 GitHub Actions 执行
