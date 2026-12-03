# AirConnector

[![Docker build](https://github.com/AirConnector/AirConnector/actions/workflows/docker.yml/badge.svg)](https://github.com/AirConnector/AirConnector/actions/workflows/docker.yml)

AirConnector 是一款轻量级、单二进制部署的 WebSSH 与 SFTP 管理工具。浏览器直接连接 AirConnector，AirConnector 再以 SSH/SFTP 直连目标 Linux 主机，不依赖任何外部中间件。

- **后端**：Go 1.22+ · Gin · coder/websocket · x/crypto/ssh · pkg/sftp · modernc.org/sqlite
- **前端**：Vue 3 · TypeScript · Vite · Naive UI · lucide-vue-next · xterm.js · CodeMirror 6 · markdown-it · DOMPurify
- **存储**：单机 SQLite（WAL 模式），敏感凭据使用 AES-256-GCM 加密
- **交付**：前端构建产物通过 `embed.FS` 内嵌，最终产物是单个可执行文件

## 界面预览

![AirConnector 登录](docs/screenshots/login.png)

![终端工作区与快捷指令](docs/screenshots/workspace.png)

![SFTP 文件管理与传输队列](docs/screenshots/sftp.png)

## 功能

> **功能清单维护规则（必须遵守）**
>
> 本节是 AirConnector 的完整功能基线。每次新增、删除或修改功能行为时，必须在**同一个提交**中同步更新本节。
>
> - `[x]` 表示已实现并通过验收；后续规划项使用 `[ ]`。
> - 每项使用稳定 ID（如 `MODULE-01`），用于版本间增删对比；**不得复用或重排已有 ID**。
> - 新增功能追加新 ID；删除功能时删除对应条目，并在提交信息中注明功能 ID。
> - 仅修改实现而未同步本清单的变更不应合并。
>
> 清单最后核对：2026-12-01 · v1.3

### 认证、用户与登录保护

- [x] `AUTH-00` 运行模式：`APP_AUTH_MODE=single`（默认，单用户——仅管理员一人，用户管理 API 与界面不存在）或 `multi`（多用户管理）；`/api/auth/mode` 暴露当前模式供前端自适应
- [x] `AUTH-01` 用户名 + 密码登录，密码使用 bcrypt 校验
- [x] `AUTH-02` 无状态 JWT 鉴权，默认有效期 7 天；每次请求回查数据库用户状态
- [x] `AUTH-03` 前端退出登录并清理本地 Token 与用户信息
- [x] `AUTH-04` 所有用户均可修改自己的登录密码，并校验当前密码
- [x] `AUTH-05` 登录防爆破：同一用户名连续失败 3 次后登录冷却 10 分钟
- [x] `AUTH-06` 冷却期间即使密码正确也返回 `429 Too Many Requests`
- [x] `AUTH-07` 登录接口返回 `Retry-After` 与 `retry_after_seconds`，登录页显示实时倒计时
- [x] `AUTH-08` 用户维度失败计数独立隔离；成功登录立即清零该用户计数
- [x] `AUTH-09` 冷却状态仅保存在进程内存，不写入数据库，进程重启自动清空
- [x] `AUTH-10` 失败计数具备 10 分钟不活动过期策略与 10,000 个用户/IP 计数桶的容量上限
- [x] `AUTH-11` 登录失败时提示剩余可尝试次数
- [x] `AUTH-12` 同时按 `ClientIP()` 维护独立 IP 限流桶（10 次失败/10 分钟），用于防护跨账号爆破
- [x] `AUTH-13` 登录页锁定提示同时覆盖账号维度与当前网络维度
- [x] `USER-01` 管理员可查看用户列表并创建用户
- [x] `USER-02` 支持 `admin` / `user` 两种角色，并可在用户管理中调整角色
- [x] `USER-03` 管理员可禁用、启用账号；已登录的禁用账号立即失效
- [x] `USER-04` 管理员可重置任意用户密码
- [x] `USER-05` 管理员可删除用户，关联主机、指令与指令适配项级联删除
- [x] `USER-06` 禁止删除或禁用当前登录账号
- [x] `USER-07` 禁止移除最后一个可用管理员
- [x] `USER-08` 数据库为空时自动初始化管理员；未提供初始密码时随机生成并仅在启动日志打印一次

### 主机资产与凭据

- [x] `HOST-01` 主机资产完整 CRUD，严格绑定当前用户
- [x] `HOST-02` 支持自定义主机分组、地址、端口、SSH 用户、别名与备注
- [x] `HOST-03` 支持密码认证、私钥认证，以及可选私钥口令
- [x] `HOST-04` 密码、私钥、私钥口令使用 AES-256-GCM 加密后写入 SQLite
- [x] `HOST-05` 主机接口仅返回 `has_password`、`has_private_key`、`has_passphrase`，不返回凭据明文或密文
- [x] `HOST-06` 更新主机时空凭据字段保留原加密值
- [x] `HOST-07` 提供 SSH 连接测试，成功后自动探测并回写操作系统与版本
- [x] `HOST-08` 支持手动填写/修正系统标识，作为自动探测失败时的回退
- [x] `HOST-09` 主机列表支持分组筛选、关键词搜索、系统与认证方式展示
- [x] `HOST-10` 主机列表展示加密凭据状态，不展示凭据内容
- [x] `HOST-11` 管理员也不能查看、修改或连接其他用户的私有主机
- [x] `HOST-12` 支持从主机资产直接打开终端或 SFTP 工作区
- [x] `HOST-13` 解析粘贴/上传的 SSH config，跳过含通配符的 Host 块，提取 HostName/Port/User
- [x] `HOST-14` 主机端口测活：2 秒 TCP 超时、最多 20 并发，返回在线状态与毫秒延迟
- [x] `HOST-15` 主机列表展示端口测活结果与凭据库绑定状态

- [x] `HOST-16` SSH 主机 SHA-256 指纹 TOFU 记录、变更拒绝、显式信任接口与高警示确认弹窗
- [x] `HOST-17` 主机新增 `persist_session` 开关，默认开启弱网持久会话，关闭后使用 raw Shell

### Web 终端

- [x] `TERM-01` 基于 xterm.js 的 Web 终端，WebSocket Binary Frame 传输 PTY 原始字节流
- [x] `TERM-02` WebSocket Text Frame 承载 `resize`、`ping` / `pong` 控制信令
- [x] `TERM-03` 建立 SSH PTY、独立 SSH Session 静默探测 `/etc/os-release`
- [x] `TERM-04` 操作系统探测成功后更新主机缓存，并推送 `os_info` 触发指令面板刷新
- [x] `TERM-05` 多标签终端工作区，可同时保持多个 SSH 会话
- [x] `TERM-06` 标签页、当前标签与终端/SFTP 模式写入 `sessionStorage`，刷新后可恢复并自动重连
- [x] `TERM-07` 连接状态展示、错误提示与手动重新连接
- [x] `TERM-08` 窗口尺寸、侧栏折叠/拖动、标签切换时自动执行 `fitAddon.fit()`
- [x] `TERM-09` 终端内容选中后自动复制，优先 Clipboard API，失败时降级到隐藏 textarea
- [x] `TERM-10` 右键屏蔽浏览器菜单并粘贴剪贴板内容；权限失败时给出快捷键与 HTTPS 指引
- [x] `TERM-11` 支持 `Ctrl+Shift+C` / `Ctrl+Shift+V`，不拦截 `Ctrl+C`、`Ctrl+D`、`Ctrl+Z`
- [x] `TERM-12` 支持终端内 HTTP/HTTPS 链接的安全新窗口打开
- [x] `TERM-13` 底部状态条展示连接状态、端点、SSH 用户与操作提示
- [x] `TERM-14` 执行快捷指令后自动将焦点交回终端
- [x] `TERM-15` 终端外观支持深色主题、光标闪烁与滚动历史
- [x] `TERM-16` SSH KeepAlive：每 30 秒发送 `keepalive@openssh.com`，单次超时 10 秒，连续 3 次失败主动断开
- [x] `TERM-17` WebSocket 非主动断开时显示顶部非侵入提示条，一键重连、清屏并输出重连分割线
- [x] `TERM-18` 集成 `@xterm/addon-search`，`Ctrl+Shift+F` 呼出历史搜索，支持上下文、大小写、正则、上下匹配与 Esc 关闭
- [x] `TERM-19` 终端外观弹窗支持 12–22px 字号与 Default Dark / OneDark / Solarized Dark / Dracula 主题，实时生效并持久化
- [x] `TERM-20` 单屏、左右分屏、上下分屏布局切换，窗格独立 ResizeObserver 自适应
- [x] `TERM-21` 每个分屏窗格可独立选择当前用户的任意主机并建立独立 SSH 会话
- [x] `TERM-22` 分屏广播模式：键盘输入、粘贴与指令执行同步到全部参与窗格，边框高亮提示
- [x] `TERM-23` 无 Agent 指标条：每 4 秒采集 Load/Mem/Disk，支持开关、隐藏与阈值着色
- [x] `TERM-24` 终端指标在切后台或隐藏时停止采集，重新可见时恢复

- [x] `TERM-25` `SessionHub` 双向解耦托管：UUID `session_id`/`short_id`、用户/主机绑定、A/B 状态机与可配置字节环形缓冲
- [x] `TERM-26` WebSocket 非主动断开进入 detached 宽限期，`APP_PTY_GRACE_SECONDS` 默认 120 秒
- [x] `TERM-27` 携带相同 `session_id` 与 `last_offset` 重连时仅补齐缺失字节；溢出时 `buffer_reset` + 全量快照并触发 SIGWINCH 重绘
- [x] `TERM-28` 主动 `close` 销毁本地会话并按模式清理远端 tmux/screen；`detach` 仅释放本地链路并保留远端任务
- [x] `TERM-29` 标签列表、`session_id` 与最新 `last_offset` 实时写入 sessionStorage，F5 后自动恢复并走快照/增量重连
- [x] `TERM-30` 终端日志一键导出完整 scrollback 文本，文件名 `<host>-YYYYMMDD-HHMMSS.log`
- [x] `TERM-31` 全局 `Ctrl/Cmd+K` 命令面板，xterm 自定义键盘处理避免向远端发送控制字符
- [x] `TERM-32` 命令面板模糊检索主机、已打开会话与当前 OS 适配指令，支持 ↑/↓/Enter/Esc 纯键盘操作
- [x] `TERM-33` 命令面板执行占位符指令时复用参数填写弹窗，并支持跨路由挂载终端后的指令排队

- [x] `TERM-34` 链路 A/B 双向解耦：浏览器 WS 断开不关闭 SSH，SSH 重拨不关闭浏览器画面
- [x] `TERM-35` `OffsetRingBuffer` 单调写入/基线偏移、`ReadSince(lastOffset)` 与 `truncated` 判定
- [x] `TERM-36` 下行二进制帧 `[8 字节 BigEndian end_offset][PTY 数据]`，前端按偏移无重复拼接
- [x] `TERM-37` 链路 A 静默重连：300ms→500ms→1s→2s→4s→5s 退避，`online`/`visibilitychange` 瞬时唤醒
- [x] `TERM-38` 3 秒/4 KB 输入护栏：宽限内补发，超时清空并提示「网络中断，已暂停输入」
- [x] `TERM-39` 链路 A/B 合并状态灯：标签圆点与终端底部绿色/黄色呼吸/红色失败，失败时提供重试
- [x] `TERM-40` 链路 B 10 秒应用层 KeepAlive/5 秒超时/连续 3 次失败判定，TCP KeepAlive 15 秒
- [x] `TERM-41` 链路 B 后台重拨 1s→2s→4s→8s→15s，总时长受 `APP_SSH_RECONNECT_TIMEOUT_SECONDS` 限制
- [x] `TERM-42` 透明 tmux/screen 能力探测与托管；tmux 使用专属 socket、`-f /dev/null`、关闭 status/mouse 与 10000 行历史
- [x] `TERM-43` SSH 重连后 tmux/screen 自动 attach 并同步尺寸；raw 模式新建 Shell 并写入恢复提示
- [x] `TERM-44` B 重连期间暂停指标采集，A 保持在线并同步 `ssh_state` 状态帧
- [x] `TERM-45` 标签右键“后台挂起”，仅 tmux/screen 可用；挂起后远端任务继续运行
- [x] `TERM-46` `GET /api/hosts/:id/tmux-sessions` 发现 `ac_` 挂起会话，支持恢复或删除
- [x] `TERM-47` 新建连接时发现挂起 tmux 会话，弹窗选择恢复挂起会话或新建独立会话
- [x] `TERM-48` 终端标签关闭按钮发送 close 并清理 sessionStorage；后台挂起发送 detach
- [x] `TERM-49` 普通会话徽标「普通会话」，提示目标机无 tmux/screen 时断线自动新建 Shell

### 常用指令库

- [x] `CMD-01` 个人指令库完整 CRUD，仅创建者本人可见、可修改
- [x] `CMD-02` 共享指令库对全部登录用户只读，仅管理员可新增、修改、删除
- [x] `CMD-03` 指令包含名称、Shell 内容、说明与多组系统适配目标
- [x] `CMD-04` 内置 Ubuntu、Debian、CentOS、Rocky、AlmaLinux、Alpine、RHEL、Fedora、openSUSE 版本字典
- [x] `CMD-05` 支持自定义系统标识与版本号，并以多选 Tag 形式维护适配项
- [x] `CMD-06` 支持 `*/*` 通用指令、`*` 全版本与版本前缀匹配（如 `22.04` 匹配 `22.04.4`）
- [x] `CMD-07` 终端右侧指令面板默认选中个人库，可切换共享库
- [x] `CMD-08` 面板展示当前会话系统与版本，支持手动临时切换过滤条件
- [x] `CMD-09` 指令标题/内容关键词实时搜索
- [x] `CMD-10` 指令列表展示单行预览、完整 Tooltip、适配系统数量
- [x] `CMD-11` 点击选中指令后展示完整命令预览与“在终端中执行”按钮
- [x] `CMD-12` 执行时自动追加 `\r` 回车并发送至当前活跃 PTY，立即上屏
- [x] `CMD-13` 右侧指令面板支持折叠、展开、拖动调宽，并在宽度变化时自适应终端
- [x] `CMD-14` 指令占位符语法 `{{param}}` / `{{param:defaultValue}}`，参数名限字母、数字、下划线
- [x] `CMD-15` 执行含占位符指令时弹出参数表单，自动填默认值并实时预览替换后的命令
- [x] `CMD-16` 同名占位符去重，必填参数校验，确认后替换并回车写入活跃终端
- [x] `CMD-17` 指令执行区与参数弹窗支持「后台防断连执行 nohup」，生成 PID/日志路径并 tail 日志

### SFTP 文件管理与传输

- [x] `SFTP-01` 按 `userId + hostId` 维护 SFTP 连接池，10 分钟空闲自动回收
- [x] `SFTP-02` 目录浏览、隐藏文件开关、目录优先排序
- [x] `SFTP-03` 支持按名称、大小、修改时间排序及升降序切换
- [x] `SFTP-04` 面包屑导航、上一级、刷新与直接输入路径跳转
- [x] `SFTP-05` 新建目录，支持 `MkdirAll` 递归创建
- [x] `SFTP-06` 文件/目录重命名与移动
- [x] `SFTP-07` 删除文件与递归删除非空目录，前端二次确认
- [x] `SFTP-08` 流式上传，服务端直接 `io.Copy` 至 SFTP，不缓存整个文件到内存或临时磁盘
- [x] `SFTP-09` 上传时自动递归创建远程父目录
- [x] `SFTP-10` 拖拽上传文件夹，递归读取 `webkitGetAsEntry()`，循环处理每批最多 100 条的 `readEntries()`
- [x] `SFTP-11` 支持文件选择与 `webkitdirectory` 文件夹选择上传
- [x] `SFTP-12` 保留文件夹相对目录结构
- [x] `SFTP-13` 上传队列最多 3 个并发任务，剩余任务排队
- [x] `SFTP-14` 上传/下载实时进度、已传输/总大小、状态、错误信息与取消
- [x] `SFTP-15` 可折叠传输队列抽屉，支持清除已完成记录
- [x] `SFTP-16` 服务端流式下载，设置 `Content-Length` 与 `Content-Disposition`
- [x] `SFTP-17` 支持 HTTP Range 请求
- [x] `SFTP-18` Axios 下载实时进度；超过 500 MB 可改用浏览器原生下载通道
- [x] `SFTP-19` 在线文本编辑，CodeMirror 6 自动语法高亮 Shell、Nginx、YAML、JSON、Python、Go、JS/TS、HTML、XML、INI、TOML、CSS、SQL、Dockerfile
- [x] `SFTP-20` `Ctrl+S` 快捷保存
- [x] `SFTP-21` 编辑读取限制 5 MB，检测前 512 字节 NUL 并拒绝二进制文件
- [x] `SFTP-22` 保存时保留原文件权限
- [x] `SFTP-23` 上传相对路径拒绝 `..`、NUL 与目录逃逸
- [x] `SFTP-24` 下载/编辑接口路径参数鉴权，其他用户伪造 hostId 返回 404
- [x] `SFTP-25` 多选文件/目录后流式打包下载，服务端执行 `tar -czf -`，不产生本地或目标机临时文件
- [x] `SFTP-26` 对 `.tar.gz` / `.tgz` / `.tar` / `.zip` 在线解压至当前目录或指定目录
- [x] `SFTP-27` 文件/目录权限可视化修改，Owner/Group/Other rwx 与八进制双向联动
- [x] `SFTP-28` 目录权限可递归应用到子文件与子目录
- [x] `SFTP-29` 跨服务器 SFTP 直传，服务端 `io.Copy` 流式传输，数据不经过浏览器或本机磁盘
- [x] `SFTP-30` 源路径为目录时跨服递归同步，保留目录层级
- [x] `SFTP-31` 跨服传输异步任务、进度轮询、总字节统计与取消
- [x] `SFTP-32` 跨服任务并入全局传输队列，支持源/目标主机进度展示
- [x] `SFTP-33` SFTP 空白处/目录行右键“在此目录打开终端”，自动切换终端并发送安全转义的 `cd`

- [x] `SFTP-34` `sftp_bookmarks` 表与按用户/主机隔离的书签增删查接口
- [x] `SFTP-35` SFTP 路径栏收藏星标、书签下拉列表、一键跳转与快捷删除
- [x] `SFTP-36` WebSocket 日志追踪接口，`tail -n -F`、10–2000 行限制与关闭时远端进程清理
- [x] `SFTP-37` 只读日志追踪抽屉：关键词高亮、自动滚底/滚动暂停、继续滚动与清屏
- [x] `SFTP-38` 远端 `find`/`grep` 检索接口，10 秒超时、最多 200 条、文件名/内容双模式
- [x] `SFTP-39` SFTP 工具栏远端检索面板、结果抽屉、目录定位与 CodeMirror 指定行打开
- [x] `SFTP-40` 只读文件 Raw 流式接口，10 MB 上限、扩展名 Content-Type 与 `nosniff`
- [x] `SFTP-41` 图片预览：缩放、旋转、重置与原始分辨率显示
- [x] `SFTP-42` Markdown 预览：`markdown-it` 渲染 + `DOMPurify` 消毒后注入 DOM

### 凭据库（Credential Vault）

- [x] `CRED-01` 新增用户级 `credentials` 表，密码、私钥、口令均以 AES-256-GCM 加密存储
- [x] `CRED-02` 凭据库支持列表、创建、编辑与删除，按 `user_id` 严格隔离
- [x] `CRED-03` 主机表增加 `credential_id` 外键，可绑定可复用凭据
- [x] `CRED-04` 绑定时读取凭据库认证方式；未绑定时回退主机内联加密凭据
- [x] `CRED-05` 删除凭据前检查引用主机，存在引用时返回 409 并提示解除绑定
- [x] `CRED-06` 服务端生成 Ed25519 OpenSSH 私钥与 authorized_keys 公钥
- [x] `CRED-07` 支持查看并复制已有密钥凭据的公钥
- [x] `CRED-08` 凭据可绑定到同一用户的多个主机并复用连接
- [x] `CRED-09` 一键部署公钥：密码登录后安全追加 `~/.ssh/authorized_keys`、设置权限并去重
- [x] `CRED-10` 部署后使用密钥实际登录验证，可选自动切换主机认证方式
- [x] `CRED-11` 凭据库独立管理页，展示密码/密钥类型、口令状态与更新时间
- [x] `CRED-12` 凭据更新支持空值保留原密文，并校验私钥可解析性

### 安全、隔离与存储

- [x] `SEC-01` 主机凭据 AES-256-GCM 加密，每次加密使用 12 字节随机 Nonce
- [x] `SEC-02` 所有主机、指令、SFTP、WebSocket 查询强制附加 `user_id`
- [x] `SEC-03` 管理员与普通用户执行相同的资产隔离规则
- [x] `SEC-04` 共享指令写操作仅管理员可用
- [x] `SEC-05` 禁用用户立即失效，不依赖 JWT 过期
- [x] `SEC-06` JWT 使用 HS256；未配置密钥时由主密钥通过 HMAC-SHA256 确定性派生
- [x] `SEC-07` `APP_MASTER_KEY` 缺失或长度非法时进程 Fail-Fast 退出
- [x] `SEC-08` SQLite 开启 WAL、外键约束、`busy_timeout=5000`，数据库文件权限 `0600`
- [x] `SEC-09` 安全响应头：CSP、`X-Frame-Options: DENY`、`nosniff`、`Referrer-Policy`、`Permissions-Policy`
- [x] `SEC-10` WebSocket 与原生下载才允许 Query Token，访问日志不记录查询字符串
- [x] `SEC-11` 登录防爆破内存结构带互斥锁、过期清理与容量上限，防止无限增长
- [x] `SEC-12` SQL 查询全部参数化，动态条件仅拼接固定片段
- [x] `SEC-13` 密码哈希使用 bcrypt，接口不返回密码哈希
- [x] `SEC-14` `APP_TRUSTED_PROXIES` 支持 IP/CIDR 列表，Gin 显式配置可信反代并使用真实客户端 IP
- [x] `SEC-15` 登录限流同时使用用户名与 `ClientIP()`，不同客户端 IP 的限流状态互不混淆
- [x] `SEC-16` 打包/解压/递归 chmod 参数执行 Shell 单引号转义与路径穿越校验
- [x] `SEC-17` 凭据库与主机查询绑定当前用户；用户/备份等管理接口要求管理员权限

- [x] `SEC-18` 首次连接自动记录 `ssh.FingerprintSHA256`，后续握手进行常量时间指纹比对
- [x] `SEC-19` 指纹变更时拒绝连接；信任接口严格校验 `SHA256:<43字符base64>` 并清理旧 SFTP/PTY
- [x] `SEC-20` SessionHub `session_id`/字节偏移回放绑定 `user_id` 与 `host_id`，跨用户/主机不可接管或读取
- [x] `SEC-21` SessionHub 宽限回收、主动 close 与 detach 的远端清理语义分离
- [x] `SEC-22` tail/search 参数全部 Shell 单引号转义，tail 关闭发送 SIGTERM 并关闭通道
- [x] `SEC-23` Raw 预览仅接受绝对路径，限制 10 MB 并强制 `X-Content-Type-Options: nosniff`
- [x] `SEC-24` Markdown 禁用原始 HTML、DOMPurify 白名单消毒；日志高亮先逃逸 HTML 再加入 `<mark>`
- [x] `SEC-25` 链路 B 重拨复用 TOFU 指纹校验；重连期间发现指纹变更立即停止并推送告警
- [x] `SEC-26` tmux 会话名严格匹配 `^ac_[a-f0-9]{8}$`，tmux/screen 命令与 nohup 载荷均单引号转义
- [x] `SEC-27` 活动 close 仅 kill 当前 `ac_` 会话；detach 不执行 kill，避免误杀远端长任务

### 界面与交互

- [x] `UI-01` Vue 3 + TypeScript + Naive UI 高密度开发者工作台（默认暗色，Logo 色板 Design Tokens，52px 图标导航轨，全组件 size=small）
- [x] `UI-02` 独立登录页，展示产品视觉、登录错误与防爆破倒计时
- [x] `UI-03` 主机资产统计卡片、主机表格、分组过滤、连接/测试/编辑/删除操作
- [x] `UI-04` 指令库个人/共享切换、适配系统 Tag、关键词搜索与编辑弹窗
- [x] `UI-05` 用户管理表格、角色调整、禁用开关、重置密码与删除确认
- [x] `UI-06` 终端/SFTP 模式切换、标签页和工作区状态栏
- [x] `UI-07` 全局 Toast、确认弹窗、空状态、加载状态与错误提示
- [x] `UI-08` 桌面与移动端响应式布局；移动端侧栏覆盖并默认折叠
- [x] `UI-09` 主机、指令、用户、终端、SFTP 页面均使用统一品牌与深色终端主题
- [x] `UI-10` 凭据库管理页、密钥生成弹窗、公钥查看/复制与引用删除提示
- [x] `UI-11` 主机凭据来源选择、密钥部署弹窗、SSH config 导入预览和端口测活
- [x] `UI-12` 分屏布局、广播状态、监控状态条、搜索条与外观配置弹窗
- [x] `UI-13` 管理员下拉菜单下载 SQLite 热备份，侧边栏展示版本号

- [x] `UI-14` 全局命令面板、终端日志导出按钮与 TOFU 指纹变更高警示弹窗
- [x] `UI-15` SFTP 书签星标/下拉、远端检索抽屉、实时日志抽屉、图片与 Markdown 预览弹窗
- [x] `UI-16` 静默重连状态点、标签链路圆点、失败重试、网络暂停输入提示与普通会话徽标
- [x] `UI-17` 挂起 tmux 会话选择弹窗、标签右键后台挂起入口与 nohup 复选项

### 构建、部署与运维

- [x] `OPS-01` 前端构建产物通过 Go `embed.FS` 内嵌，最终交付单个可执行文件
- [x] `OPS-02` URL 路由 SPA 回退、静态资源缓存与内嵌资源服务
- [x] `OPS-03` 环境变量配置：监听地址、数据库路径、主密钥、JWT 密钥、初始管理员
- [x] `OPS-04` 自动创建 SQLite 父目录、数据库文件权限与 WAL 初始化
- [x] `OPS-05` 优雅退出：HTTP Server 关闭与连接池回收
- [x] `OPS-06` 多阶段 Dockerfile，构建 `linux/amd64` 与 `linux/arm64` 镜像
- [x] `OPS-07` Docker 运行时使用非 root 用户，健康检查 `/api/health`，数据卷 `/data`
- [x] `OPS-08` GitHub Actions 自动构建并推送 GHCR 多架构镜像，支持 GHA 缓存、SBOM 与 provenance
- [x] `OPS-09` Docker Compose 部署模板，支持必需主密钥校验、数据卷与安全能力限制
- [x] `OPS-10` Makefile 提供依赖安装、前端构建、Go 构建、测试与本地 Docker 构建
- [x] `OPS-11` README 包含架构、环境变量、API、安全、部署与完整功能清单
- [x] `OPS-12` Go 单元/HTTP 集成测试、Go Vet、前端类型检查与生产构建
- [x] `OPS-13` `rotate-key` CLI 子命令：旧/新主密钥校验、`BEGIN IMMEDIATE`、全量事务重加密、失败回滚
- [x] `OPS-14` 管理员 SQLite 热备份：`VACUUM INTO` 临时快照、流式下载、响应后清理
- [x] `OPS-15` `--version` / `-v` 输出版本号、Git Commit 与编译时间，Docker 构建注入元数据
- [x] `OPS-16` 管理员后台展示当前版本号
- [x] `OPS-17` 凭据与主机表使用幂等迁移（`CREATE TABLE IF NOT EXISTS` + `PRAGMA table_info` + `ALTER TABLE`）
- [x] `OPS-18` Docker Compose 支持 APP_TRUSTED_PROXIES 与 CLI 运维说明

- [x] `OPS-19` `APP_PTY_GRACE_SECONDS` 接入 Docker/Compose 默认值 120
- [x] `OPS-20` 幂等迁移新增 `hosts.host_key_fingerprint` 与 `sftp_bookmarks` 表
- [x] `OPS-21` 增加 RingBuffer、PTY UUID、TOFU 指纹、搜索转义/预览 MIME 与旧库迁移测试
- [x] `OPS-22` v1.2.0 版本、Commit、构建时间注入与 README 功能基线同步发布
- [x] `OPS-23` 新增 `APP_PTY_BUFFER_KB`（512）与 `APP_SSH_RECONNECT_TIMEOUT_SECONDS`（300）并接入 Docker/Compose
- [x] `OPS-24` 幂等迁移新增 `hosts.persist_session INTEGER NOT NULL DEFAULT 1`
- [x] `OPS-25` SessionHub/OffsetRingBuffer/tmux 命令/环境变量/迁移测试与 A/B 链路 E2E
- [x] `OPS-26` v1.3.0 版本、Commit、构建时间注入与 README 功能基线同步发布

### 边界与非目标

以下内容不属于当前版本功能范围，使用无状态编号保留边界定义：

- `LIM-01` 操作审计、命令日志、终端录屏与回放
- `LIM-02` 2FA、OAuth 或第三方身份登录
- `LIM-03` 资产跨用户共享、团队空间或资产转交
- `LIM-04` 跳板机、代理中转或多级 SSH 隧道
- `LIM-05` 内置 HTTPS/TLS 终止；生产环境建议由反向代理提供 TLS
- `LIM-06` `known_hosts` 主机密钥校验；当前为受控内网直连信任模式
- `LIM-07` 多实例间共享登录冷却状态；当前状态为单进程内存
- `LIM-08` 超过 5 MB 或含二进制的文件在线编辑；此类文件请下载后处理
- `LIM-09` 非 HTTPS 安全上下文下的浏览器剪贴板读取；复制仍可降级使用
- `LIM-10` 在线解压依赖目标机已安装 `tar` / `unzip`，目录打包依赖目标机已安装 `tar`
- `LIM-11` 跨服传输与指令广播不提供断点续传；取消后需重新发起
- `LIM-12` 终端状态监控仅支持已实现的 Linux `/proc` 与 `df -P /` 采集口径
- `LIM-13` SessionHub 仅存在于单进程内存；进程重启后未持久化到目标机的会话无法恢复
- `LIM-14` 实时追踪依赖目标机提供 `tail`；远端检索依赖 `find`/`grep`，文件预览上限 10 MB
- `LIM-15` 单个 PTY 仅保留一个活动 WebSocket sink；新连接会替换并关闭旧连接
- `LIM-16` 透明长任务托管依赖目标机 tmux 或 screen；两者均缺失时回退 raw，B 重连会新建 Shell
- `LIM-17` 挂起会话发现仅支持 tmux `ac_` 命名空间；screen 会话由用户自行管理
- `LIM-18` 浏览器持续离线时链路 A 会按上限 5 秒继续重试，服务端不可达期间状态保持黄色/红色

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
make build    # 构建前端 + Go 单二进制，并注入版本/commit/编译时间
make test     # Go race 测试 + 前端单测 + 类型检查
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

## 运维 CLI 与备份

### 版本信息

```bash
./airconnector --version
# AirConnector 1.2.3
# commit: <git-sha>
# built: 2026-11-30T15:00:00Z
```

Docker 镜像同样支持：

```bash
docker run --rm ghcr.io/airconnector/airconnector:latest --version
```

### 主密钥轮换

主密钥轮换会使用 `BEGIN IMMEDIATE` 独占事务遍历 `hosts` 与 `credentials` 的全部密文字段，任何一条解密失败都会整体回滚。建议停服后执行，然后使用新密钥启动。

```bash
./airconnector rotate-key \
  --old="<old-key>" \
  --new="<new-key>" \
  --db=/data/webssh.db
```

Docker 方式：

```bash
docker run --rm -v airconnector-data:/data \
  ghcr.io/airconnector/airconnector:latest \
  rotate-key --old="<old-key>" --new="<new-key>" --db=/data/webssh.db
```

### SQLite 热备份

管理员可在右上角账号菜单点击「下载数据库备份」，或调用：

```bash
curl -H "Authorization: Bearer <jwt>" \
  -o airconnector-backup.db \
  http://localhost:8080/api/admin/backup
```

服务端使用 `VACUUM INTO` 生成事务一致性快照，下载完成后清理临时文件。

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

部署在 Nginx/Caddy/Traefik 后方时，请显式设置可信代理网段，否则登录限流只会看到网关地址。浏览器刷新后的 PTY 宽限期可通过 `APP_PTY_GRACE_SECONDS` 调整（默认 120 秒）：

```bash
-e APP_TRUSTED_PROXIES="127.0.0.1,172.16.0.0/12,10.0.0.0/8"
```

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

## 升级既有部署

1. 先通过管理员菜单下载 SQLite 热备份，或复制 `/data/webssh.db`。
2. 停止旧容器/进程，替换为新镜像或二进制，继续使用原数据卷与同一个 `APP_MASTER_KEY`。
3. 新版本启动时执行幂等迁移：保留 `credentials`、`hosts.credential_id`、`hosts.host_key_fingerprint` 与 `sftp_bookmarks`，新增 `hosts.persist_session`（默认 1）与 `users.token_version`（默认 0），不修改或删除旧数据。
4. 若需要更换主密钥，在停服状态下先执行 `rotate-key`，再用新密钥启动。
5. 登录冷却状态保存在进程内存中，升级/重启后会自然清空；升级到含 `token_version` 的版本后，首次修改密码会使升级前签发的 JWT 失效（用户需重新登录）。

## 环境变量

| 变量 | 必填 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `APP_MASTER_KEY` | 是 | — | 32 字节主密钥，支持 64 位 Hex 或 32 字节 Base64。非法或缺失时进程立即退出 |
| `APP_JWT_SECRET` | 否 | 由主密钥 HMAC 派生 | JWT 签名密钥；设置时必须 ≥32 字符，未设置时按 `HMAC-SHA256(masterKey, "jwt-secret")` 确定性派生 |
| `APP_LISTEN_ADDR` | 否 | `:8080` | HTTP 监听地址 |
| `APP_DB_PATH` | 否 | `./data/webssh.db`（容器内 `/data/webssh.db`） | SQLite 文件路径，自动创建父目录 |
| `APP_INIT_ADMIN_USER` | 否 | `admin` | 空数据库时初始化的管理员用户名 |
| `APP_INIT_ADMIN_PASS` | 否 | 随机生成并打印 | 空数据库时初始化的管理员密码 |
| `APP_AUTH_MODE` | 否 | `single` | 运行模式：`single`（单用户，默认）仅有管理员一人，用户管理 API 与界面不存在；`multi` 开启多用户管理。非法值启动即失败 |
| `APP_TRUSTED_PROXIES` | 否 | 空（不信任代理头） | 逗号分隔的可信反向代理 IP/CIDR。配置后 Gin 使用 `ClientIP()` 识别真实客户端 IP |
| `APP_PTY_GRACE_SECONDS` | 否 | `120` | 链路 A 非主动断开后保留 SessionHub 会话的宽限秒数，`0` 表示立即回收，最大 86400 |
| `APP_PTY_BUFFER_KB` | 否 | `512` | 每个托管会话的 OffsetRingBuffer 容量（KB），允许 16–16384 |
| `APP_SSH_RECONNECT_TIMEOUT_SECONDS` | 否 | `300` | 链路 B 中断后后台静默重拨的最大总时长（秒） |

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
│   │   ├── ssh_client.go       # SSH 拨号、凭据解析、TOFU 与系统探测
│   │   ├── session_hub.go      # SessionHub、OffsetRingBuffer、tmux/screen/raw 双链路
│   │   ├── sftp_pool.go        # SFTP/SSH 连接池、健康检查与空闲回收
│   │   ├── transfer_manager.go # 服务端跨主机 SFTP 直传任务
│   │   ├── remote_exec.go      # KeepAlive、远程命令、指标采集与 Shell 转义
│   │   ├── keys.go             # Ed25519 OpenSSH 密钥生成
│   │   └── ssh_config.go       # SSH config 解析
│   ├── maintenance/
│   │   └── rotate.go           # 主密钥事务轮换
│   └── handler/
│       ├── auth.go             # 登录、当前用户、修改密码
│       ├── user.go             # 管理员用户管理
│       ├── host.go             # 主机 CRUD、导入、测活
│       ├── credential.go       # 凭据库、密钥生成与部署
│       ├── command.go          # 指令 CRUD 与系统匹配
│       ├── ws_ssh.go           # WebSocket 会话协议、偏移帧、SessionHub 绑定
│       ├── sftp.go             # SFTP 浏览、上传、下载、在线读写
│       ├── sftp_advanced.go    # 打包、解压、chmod
│       ├── sftp_transfer.go    # 跨服直传 API
│       ├── sftp_bookmarks.go   # SFTP 目录书签
│       ├── sftp_search.go      # 远端检索与 Raw 预览
│       ├── sftp_tail.go        # WebSocket 日志追踪
│       ├── host_tmux.go        # 挂起 tmux 会话发现/删除
│       └── admin.go            # 版本信息与 SQLite 热备份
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

工作流启用了 GitHub Actions 缓存、SBOM 与 build provenance，并通过 Docker build args 将版本、Git Commit 和 UTC 编译时间注入 `airconnector --version` 及管理员后台。首次发布后，可在仓库的 **Packages** 页面将 GHCR 包设为 Public，或以 GitHub Token 登录后拉取。

## API 概览

所有 `/api` 接口（除登录和健康检查）均要求 `Authorization: Bearer <jwt>`。WebSocket 与原生下载支持通过 `?token=<jwt>` 传入令牌。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `POST` | `/api/auth/login` | 登录；连续失败 3 次返回 `429` 与 `Retry-After` |
| `GET` | `/api/auth/me` | 当前用户 |
| `POST` | `/api/auth/ticket` | 用 Bearer JWT 换取单次使用、2 分钟有效的一次性凭据（用于 WS/下载 URL） |
| `POST` | `/api/auth/change-password` | 修改自己的密码（会使已签发 token 全部失效） |
| `GET/POST` | `/api/hosts` | 主机列表 / 新增 |
| `GET/PUT/DELETE` | `/api/hosts/:id` | 主机详情 / 更新 / 删除 |
| `POST` | `/api/hosts/:id/test` | 测试 SSH 连接并探测系统；指纹变更返回 409 |
| `POST` | `/api/hosts/import-ssh-config` | 解析 SSH config 预览 |
| `POST` | `/api/hosts/ping` | 批量 TCP 端口测活 |
| `POST` | `/api/hosts/:id/deploy-key` | 部署 Ed25519 公钥 |
| `POST` | `/api/hosts/:id/trust-host-key` | 显式信任新的 SSH 主机指纹 |
| `GET` | `/api/hosts/:id/tmux-sessions` | 发现目标机挂起的 `ac_` tmux 会话 |
| `DELETE` | `/api/hosts/:id/tmux-sessions/:name` | 删除指定挂起 tmux 会话 |
| `GET/POST` | `/api/credentials` | 凭据库列表 / 新增 |
| `POST` | `/api/credentials/generate-key` | 生成 Ed25519 密钥 |
| `GET` | `/api/credentials/:id/public-key` | 查看公钥 |
| `PUT/DELETE` | `/api/credentials/:id` | 编辑 / 删除凭据 |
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
| `POST` | `/api/sftp/:hostId/archive-download` | 多选目录/文件流式打包下载 |
| `POST` | `/api/sftp/:hostId/extract` | 在线解压 tar.gz/tgz/tar/zip |
| `POST` | `/api/sftp/:hostId/chmod` | 修改权限，可递归 |
| `GET` | `/api/sftp/:hostId/bookmarks` | 当前主机目录书签 |
| `POST` | `/api/sftp/:hostId/bookmarks` | 新增目录书签 |
| `DELETE` | `/api/sftp/:hostId/bookmarks/:bookmarkId` | 删除目录书签 |
| `POST` | `/api/sftp/:hostId/search` | 远端文件名/内容检索 |
| `GET` | `/api/sftp/:hostId/raw` | 只读文件预览流，最大 10 MB |
| `GET` | `/api/ws/sftp/:hostId/tail` | WebSocket `tail -f` 日志追踪 |
| `POST` | `/api/sftp/transfer` | 创建跨服务器流式直传任务 |
| `GET` | `/api/sftp/transfer/:taskId` | 查询跨服传输进度 |
| `POST` | `/api/sftp/transfer/:taskId/cancel` | 取消跨服传输 |
| `GET` | `/api/admin/version` | 管理员读取版本、Commit、编译时间 |
| `GET` | `/api/admin/backup` | 管理员下载 SQLite 热备份 |
| `GET` | `/api/ws/ssh/:hostId` | WebSocket SSH PTY；支持 `session_id`、`last_offset`、`attach_tmux` |
| `GET/POST/PUT/DELETE` | `/api/users[...]` | 管理员用户管理 |

### v1.3 WebSocket 会话协议

- **下行 Binary**：`[8 字节 Big-Endian uint64 end_offset][PTY 输出字节]`；前端用 `BigInt` 保存偏移。
- **上行 Binary**：纯键盘/粘贴输入字节，不带偏移包装。
- **下行 Text JSON**：`session_meta`（session/mode/tmux_name）、`ssh_state`（connected/reconnecting/failed + attempt）、`buffer_reset`、`os_info`、`metrics`、`host_key_mismatch`、`pong`、`error`、`exit`。
- **上行 Text JSON**：`resize`、`ping`、`metrics_toggle`、`retry_ssh`、`close`、`detach`。
- `session_id` + `last_offset` 可增量续传；偏移溢出时服务端先发 `buffer_reset` 再发当前缓冲快照。

## 安全设计

- 主机密码、私钥、私钥口令均以 AES-256-GCM 加密后落库；每次使用 12 字节随机 Nonce，存储格式为 `base64(nonce || ciphertext)`。
- 主机 API 只返回 `has_password`、`has_private_key`、`has_passphrase` 布尔状态，不返回明文或密文。
- 更新主机时，空凭据字段保留原加密值；绑定凭据库凭据后，内联密文会被清空，避免敏感数据滞留。
- 凭据库 auth_type 在 password/key 之间切换时，旧认证方式的密文同样会被清空。
- 所有主机、SFTP、WebSocket 查询都强制附带 `user_id`；管理员也不能访问其他用户资产。
- 指令库：个人库仅创建者可见可改；共享库全部用户可见，仅管理员可写；指令 UPDATE/DELETE 语句本身带归属谓词。
- JWT 每次请求都会回查用户状态与 `token_version`；修改密码（自助或管理员重置）、禁用/降权账号都会使已签发 token 立即失效；默认有效期 7 天。`APP_JWT_SECRET` 必须至少 32 字符。
- 禁用或删除账号时会同时终止该用户全部活跃 SSH 会话（SessionHub）并关闭其 SFTP 连接池。
- 一次性短时凭据（ticket）：浏览器 WebSocket 与 `<a download>` 无法携带 Authorization 头，客户端先 `POST /api/auth/ticket` 用 Bearer JWT 换取**单次使用、2 分钟有效**的 192 位随机 ticket，再拼入 URL（`?uid=<id>&ticket=<value>`）。ticket 用后即焚、进程内存储（仅存 SHA-256 哈希），泄漏的 URL 最多重放失败一次，不会泄漏 7 天账号会话。该通道仅在精确路由 `/api/ws/*` 与 `/api/sftp/<id>/download` 上接受；长期 JWT 已不再出现在任何 URL 中，下载响应带 `no-store`。
- WebSocket 握手强制校验 Origin 与 Host 一致，阻断跨站 WebSocket 劫持（CSWSH）。
- 登录防爆破：同一用户名连续失败 3 次后进入 10 分钟冷却，期间即使密码正确也会返回 `429 Too Many Requests`，并携带 `Retry-After` 与 `retry_after_seconds`。成功登录会立即清零该用户计数。
- 反代真实 IP：`APP_TRUSTED_PROXIES` 为空时完全忽略 `X-Forwarded-For`；配置可信 IP/CIDR 后使用 Gin `ClientIP()`。除用户维度外，同一客户端 IP 在 10 分钟内失败 10 次也会进入 10 分钟网络层冷却。
- 冷却计数仅保存在服务进程内存，不写入 SQLite；服务重启后自动清空。不同账号之间的计数互相独立，登录页允许切换到其他账号。
- 安全响应头包含 CSP、`X-Frame-Options: DENY`、`nosniff`、`Referrer-Policy` 等。
- 数据库启用 WAL、外键约束与 `busy_timeout=5000`；数据库文件权限设为 `0600`。
- 在线编辑限制 5 MB，并检查前 512 字节中的 NUL 字节。
- 上传使用 `multipart.Reader` + `io.Copy` 直接写入 SFTP，不将整个文件缓存在内存或临时磁盘；仅新建文件才设置 `0644`，覆盖上传保留远端原有权限。
- 上传 `relative_path` 会拒绝 `..`、NUL 和绝对路径逃逸。
- tar/unzip/chmod 参数使用 Shell 单引号安全转义，打包项拒绝 `/`、`..`、NUL 和以 `-` 开头的参数注入。
- 凭据库与主机内联凭据共用同一 AES-256-GCM 加密实现；绑定凭据时主机只保存 `credential_id`，读取时再次强校验 `user_id`。
- 主密钥轮换与 SQLite 热备份均为管理员/运维操作；热备份临时文件在响应结束后自动删除。
- SSH TOFU：首次连接记录 `SHA256` 指纹；后续指纹不一致直接拒绝，只有用户明确确认后才更新指纹并关闭旧连接。
- SessionHub：`session_id` 为随机 UUID，恢复前强校验用户与主机归属；每用户最多 20 个并发会话；同一会话被新连接接管时旧的 WebSocket 会被主动关闭；`OffsetRingBuffer` 默认 512 KB（可由 `APP_PTY_BUFFER_KB` 调整），A 链路断线宽限默认 120 秒，B 链路后台独立重拨。
- 实时追踪使用独立 SSH exec 通道，WebSocket 关闭时发送 SIGTERM 并关闭 Session，避免远端残留 `tail`；远端检索限制 10 秒和 200 条结果。
- 文件 Raw 预览限制 10 MB 且强制 `nosniff`；Content-Type 采用静态白名单，SVG/HTML 等活动内容一律按 `application/octet-stream` 下载而非同源内联渲染；Markdown 使用 `markdown-it` 且禁用原始 HTML，再经 `DOMPurify` 消毒后注入 DOM。
- 跨服传输按物理端点（Host/Port/Username）识别同机场景，阻断“复制目录到自身内部”的无限递归。
- SFTP 连接池健康检查不持锁做网络往返且带 10 秒超时，半开 TCP 连接不再阻塞整池。
- SessionHub 把浏览器 WS（链路 A）与 SSH 会话（链路 B）解耦：A 断开只进入宽限，B 断开只在后台重拨，会话状态、偏移缓冲与指标均在进程内维护。
- 链路 A 使用 8 字节 BigEndian 偏移帧做增量续传；偏移溢出时先 `buffer_reset` 再发快照，并触发一次 SIGWINCH 强制全屏应用重绘；终端输入帧上限 64 KB。
- 链路 B 重拨复用 TOFU 指纹；tmux/screen 名称严格校验，活动 close 会清理远端 `ac_` 会话，detach 则保留远端任务。

> SSH 主机密钥当前采用直连信任模式（未维护 `known_hosts`），适合受控内网。若运行在不可信网络，建议在反向代理或网络层增加额外校验。

## 验收与测试

```bash
make test-unit   # CGO_ENABLED=1 go test -race ./... + Vitest
make vet
make test-e2e    # Playwright（需先启动应用）
```

需要真实 SSH/SFTP、tmux/screen 与无 tmux 裸机的场景，使用 Docker testbed：

```bash
docker compose -f testbed/docker-compose.yml up -d --build
AIRCONNECTOR_TEST_SSH=1 \
AIRCONNECTOR_TEST_SSH_PORT=2222 \
AIRCONNECTOR_TEST_ALPINE_PORT=2223 \
AIRCONNECTOR_TEST_SCREEN_PORT=2224 \
AIRCONNECTOR_TEST_EXPECT_OS=ubuntu \
AIRCONNECTOR_TEST_EXPECT_OS_VERSION=22.04 \
CGO_ENABLED=1 go test -race -count=1 ./...

E2E_BASE_URL=http://127.0.0.1:18080 \
E2E_SSH_HOST=target-ubuntu E2E_SSH_PORT=22 \
make test-e2e
```

完整拓扑与清理命令见 [testbed/README.md](testbed/README.md)，测试结论见 [docs/TEST-REPORT.md](docs/TEST-REPORT.md)。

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
- 指令占位符参数弹窗、默认值替换、实时预览与广播执行
- 终端 KeepAlive、断线提示/一键重连、搜索、外观持久化、左右/上下分屏、广播与指标条
- SFTP 多选打包下载、tar.gz 在线解压、递归 chmod、跨服递归直传与进度轮询/取消、路径终端联动
- 凭据库 CRUD、主机绑定回退、Ed25519 生成/公钥查看、一键部署并验证切换
- SSH config 解析预览、TCP 端口测活
- `APP_TRUSTED_PROXIES` 真实 IP 限流、`rotate-key` 事务轮换、管理员热备份、版本信息
- 旧数据库仅含旧版表结构时可幂等新增 `credentials` 表与 `hosts.credential_id` 列且不丢数据
- PTY 会话断开后 3 秒宽限内重连回放、超时生成新会话、主动关闭释放远端进程
- 全局 `Ctrl+K` 命令面板跨路由执行指令、主机/会话切换、参数弹窗与无终端页面的指令排队
- TOFU 首次记录、数据库指纹篡改后的 WebSocket 告警、信任接口更新与自动重连
- SessionHub 偏移帧续传、Overflow `buffer_reset`、A 断线静默重连、3 秒输入护栏和暂停输入
- B 断线 10s KeepAlive/3 次失败后的自动重拨、tmux 长任务不中断与 raw 新 Shell 恢复提示
- tmux/screen 模式探测、无状态栏/无鼠标接管、挂起会话发现/恢复/删除与标签右键 detach
- raw `nohup` 包装、PID/日志路径输出、B 断线后任务继续写入 `/tmp/ac_task_*.log`
- 终端日志导出、SFTP 书签增删/跳转、tail 流式输出/关键词/清屏/无残留进程
- 远端文件名与内容检索、CodeMirror 指定行、图片缩放旋转、Markdown XSS 消毒
- 单二进制在仅配置 `APP_MASTER_KEY` 的干净目录中启动
- Dockerfile 使用 `$BUILDPLATFORM` 原生构建前端，并通过 `GOOS/GOARCH` 交叉编译后端；多架构工作流由 GitHub Actions 执行
- 修改密码/管理员重置后旧 JWT 立即失效（token_version 撤销机制）
- 禁用账号同时终止其活跃 SSH 会话与 SFTP 池连接
- WebSocket Origin 校验拒绝跨站握手；WS/下载仅接受一次性短时 ticket
- 凭据 auth_type 切换与主机绑定凭据后的密文清理
- Raw 预览对 SVG/HTML 等活动内容一律以 octet-stream 下载
- 一次性 ticket：签发需 Bearer JWT、单次使用、重放拒绝、跨用户拒绝、过期拒绝、每用户上限淘汰旧 ticket；长期 JWT 不再出现在任何 URL
