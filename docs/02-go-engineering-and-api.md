# 02 · DevSite Go 工程架构、核心领域接口、HTTP/SSE API 契约与客户端/守护进程设计

> 本文档是 **DevSite** 的 Go 后端与客户端工程实现规范，面向 Go 研发工程师、MCP Server 开发者及接口联调方，严格遵循全局共享架构契约（二进制名 `devsite`，Go Module `github.com/devsite/devsite`，单二进制多子命令形态）。

---

## 1. Go 工程目录结构与依赖边界

DevSite 采用 **单仓、单二进制、多子命令（Single-Binary Multi-Subcommand）** 工程布局。远端托管服务端（`devsite serve`）、本机守护进程（`devsite local`）、发布 CLI（`devsite publish` / `login` / `remote`）与 Antigravity Stdio MCP Server（`devsite mcp`）共享同一套领域模型、凭据管理、发布状态机与工具库，通过 `embed.FS` 内嵌极简管理台、访客预览壳和 MCP App 静态资源，实现零外部运行时依赖分发。

### 1.1 完整工程目录树

```text
dev-site/
├── go.mod                              # module github.com/devsite/devsite (go 1.23+)
├── go.sum
├── Makefile                            # 交叉编译、前端打包、lint、测试目标
├── cmd/
│   └── devsite/
│       ├── main.go                     # 入口：初始化 slog、信号上下文、注册 Cobra 根命令
│       ├── cmd_serve.go                # devsite serve（远端托管服务端）
│       ├── cmd_local.go                # devsite local（本机轻量守护进程）
│       ├── cmd_publish.go              # devsite publish [dir]（一键发布 CLI）
│       ├── cmd_login.go                # devsite login（远端登录与 Token 保存）
│       ├── cmd_remote.go               # devsite remote（多远端配置切换/查看）
│       ├── cmd_mcp.go                  # devsite mcp（Stdio MCP Server + MCP App）
│       ├── cmd_hook.go                 # devsite hook（AGY 原生 Hook 协议子命令：session-start / pre-publish-guard）
│       ├── cmd_plugin.go               # devsite plugin（可选：本地安装/校验 AGY 插件包）
│       └── cmd_version.go              # devsite version（构建版本/Commit/目标平台）
├── internal/
│   ├── domain/                         # 纯领域模型、枚举、错误码与校验规则（零内部依赖）
│   │   ├── models.go                   # Project/Version/Blob/VersionFile/ShareLink/Comment/APIToken/AuditLog
│   │   ├── errors.go                   # 统一 AppError 与 ERR_* 业务错误码定义
│   │   └── validation.go               # slug、路径、TTL、AccessMode 等纯函数校验
│   ├── config/                         # 配置与凭据管理
│   │   ├── workspace.go                # .devsite.json 读写（物理隔离，绝不序列化 Token）
│   │   ├── credentials.go              # ~/.devsite/credentials.json（0600 权限）与环境变量覆盖
│   │   ├── server_config.go            # devsite serve 服务端配置（Flag + Env + 可选 YAML/JSON）
│   │   └── local_config.go             # devsite local 配置与 ~/.devsite/locald.lock 锁文件
│   ├── store/                          # 数据持久化抽象层
│   │   ├── store.go                    # Store 组合接口、Tx 事务接口与分页/过滤选项
│   │   └── sqlite/                     # SQLite 具体实现（modernc.org/sqlite，CGO_ENABLED=0）
│   │       ├── db.go                   # 连接池（WAL/busy_timeout/foreign_keys）与迁移执行器
│   │       ├── migrations/             # embed.FS 内嵌 DDL 迁移脚本
│   │       │   ├── server/             # 远端 server.db 迁移（8 张核心 canonical 表）
│   │       │   └── local/              # 本机 ~/.devsite/local.db 迁移
│   │       ├── project_repo.go
│   │       ├── version_repo.go
│   │       ├── blob_repo.go
│   │       ├── share_repo.go
│   │       ├── comment_repo.go
│   │       ├── token_repo.go
│   │       ├── audit_repo.go
│   │       └── local_repo.go           # 本机纳管项目与发布历史缓存仓储
│   ├── storage/                        # 对象/静态内容存储抽象层
│   │   ├── storage.go                  # BlobStorage 接口定义
│   │   └── cas/                        # 本地文件系统内容寻址存储（CAS）
│   │       ├── cas.go                  # 两级前缀目录 blobs/ab/cd/<sha256>、原子写入、流式校验
│   │       └── gc.go                   # 引用计数归零与孤儿文件扫描回收
│   ├── auth/                           # 鉴权与密码学服务
│   │   ├── password.go                 # Argon2id 哈希与校验（兼容旧 bcrypt）
│   │   ├── token.go                    # dsk_<token> 生成、前缀截取、SHA-256 摘要校验、Scope 判定
│   │   ├── session.go                  # Admin HttpOnly Session Cookie 签发与校验
│   │   └── access_cookie.go            # 受保护原型 HMAC-SHA256 短期 Signed Cookie / Access Token
│   ├── server/                         # 远端托管服务（devsite serve）
│   │   ├── server.go                   # HTTP/HTTPS Server 启停、路由装配、优雅关机
│   │   ├── middleware.go               # RequestID、结构化日志、Recover、Auth、CSRF、限流
│   │   ├── handler_auth.go             # /api/v1/auth/* 与 /api/v1/tokens/*
│   │   ├── handler_project.go          # /api/v1/projects/*
│   │   ├── handler_publish.go          # /api/v1/publish/plan, /blobs/{sha256}, /commit, /archive
│   │   ├── handler_version.go          # /api/v1/projects/{ref}/versions/*
│   │   ├── handler_share.go            # /api/v1/projects/{ref}/shares/* 与 /api/v1/public/*
│   │   ├── handler_comment.go          # /api/v1/projects/{ref}/comments/*
│   │   ├── handler_system.go           # /api/v1/healthz、/api/v1/admin/gc 与 /api/v1/admin/audit-logs
│   │   └── admin_ui.go                 # 根路径 / 重定向与 /admin/ 内嵌静态 UI 托管
│   ├── viewer/                         # 访客预览壳与沙箱内容分发（无热重载注入）
│   │   ├── router.go                   # /s/<slug>/, /s/<slug>/v/<ver>/, /l/<token>, /raw/... 及子域名路由
│   │   ├── sandbox.go                  # CSP、iframe sandbox、X-Content-Type-Options 强制头
│   │   ├── gate.go                     # 口令门禁页渲染与访问授权校验
│   │   └── content.go                  # 从 CAS 按 version_files 流式读取 + ETag/Immutable 缓存
│   ├── publisher/                      # 一键发布客户端引擎（CLI / locald / mcp 复用）
│   │   ├── client.go                   # 远端 HTTP API 客户端（Bearer Token、重试退避）
│   │   ├── detector.go                 # 原型类型自动嗅探（single_html/axure/spa_static/static_dir）
│   │   ├── scanner.go                  # 文件遍历、黑名单过滤、SHA-256 并发哈希
│   │   ├── preflight.go                # 入口校验、绝对路径风险告警、体积与明文密钥检测
│   │   ├── uploader.go                 # Worker Pool 并发 Blob 上传与断点续传
│   │   ├── archive.go                  # ZIP 打包与 /publish/archive 回退通道
│   │   └── publisher.go                # 发布状态机主编排与回执生成
│   ├── locald/                         # 本机轻量守护进程（devsite local）
│   │   ├── daemon.go                   # 守护进程生命周期、端口探测、锁文件管理
│   │   ├── security.go                 # 127.0.0.1 绑定、Host 白名单防 DNS Rebinding、Origin 校验
│   │   ├── preview.go                  # 本地目录静态预览服务与热重载脚本注入中间件
│   │   ├── watcher.go                  # fsnotify 递归监听 + 150ms 防抖合并
│   │   ├── sse.go                      # SSE Broker 扇出、心跳与慢消费者保护
│   │   ├── queue.go                    # 本机异步发布任务队列与项目级互斥锁
│   │   └── handler_local.go            # /api/v1/local/projects, /publish, /jobs/{id}, /events
│   ├── tunnel/                         # 可选临时隧道扩展层
│   │   ├── provider.go                 # TunnelProvider 接口定义
│   │   ├── cloudflared.go              # Cloudflare Quick Tunnel 适配器
│   │   └── tailscale.go                # Tailscale Funnel 适配器
│   ├── mcpserver/                      # Antigravity 原生 Stdio MCP Server
│   │   ├── server.go                   # Stdio Transport 初始化、能力声明与脱敏日志
│   │   ├── tools_eager.go              # devsite_publish/list/get_info/open_panel
│   │   ├── tools_lazy.go               # devsite_update_access/rollback/delete/local_preview/list_comments
│   │   ├── tools_app.go                # devsite_app_state/devsite_app_action（App-only）
│   │   └── resources.go                # ui://devsite/panel.html（text/html;profile=mcp-app）
│   └── pkg/                            # 无业务状态的通用小工具包
│       ├── safepath/                   # 路径规范化与防目录穿越（Path Traversal）校验
│       ├── safezip/                    # 防 Zip-Slip / Zip Bomb 流式解压器
│       ├── mimeutil/                   # 扩展名与文件头 MIME 精准映射（防错误 text/plain）
│       ├── idgen/                      # 字典序递增 ID（ULID/UUIDv7）与高熵短链 Token 生成
│       └── redact/                     # 日志与错误消息中的 Token/Cookie 自动脱敏
├── web/                                # 前端构建产物与 Go embed 包装
│   ├── embed.go                        # //go:embed admin/dist viewer/dist mcp-app/dist
│   ├── admin/                          # 个人管理工作台前端源码（轻量原生/Preact/Vite）
│   ├── viewer/                         # 访客预览壳、评论浮层与口令输入页
│   └── mcp-app/                        # MCP App 侧边栏/全局面板单文件 HTML 产物
├── plugins/
│   └── devsite/                        # Antigravity 插件源码（发布后安装到 ~/.gemini/config/plugins/devsite/）
│       ├── plugin.json
│       ├── mcp_config.json
│       ├── hooks.json                  # 必须位于插件根目录，遵循 AGY 插件规范
│       ├── skills/
│       └── rules/
└── docs/                               # 系统设计文档（00~05）
```

### 1.2 包职责与单向依赖约束

为保证单二进制内部边界清晰、测试可高度 mock 化，全仓库严格执行 **单向分层依赖规则（禁止任何循环依赖，且禁止反向跨层引入）**：

```mermaid
flowchart TD
    CMD["cmd/devsite (CLI子命令入口)"]
    WEB["web (embed.FS 静态资源)"]

    SRV["internal/server (远端API与管理台)"]
    VIEW["internal/viewer (预览壳与沙箱分发)"]
    LOC["internal/locald (本机守护进程)"]
    MCP["internal/mcpserver (Stdio MCP Server)"]

    PUB["internal/publisher (发布状态机与客户端)"]
    TUN["internal/tunnel (临时隧道适配)"]
    AUTH["internal/auth (鉴权与加密)"]
    CFG["internal/config (配置与0600凭据)"]

    SQLITE["internal/store/sqlite (SQLite仓储实现)"]
    CAS["internal/storage/cas (本地CAS实现)"]
    STORE["internal/store (Store接口)"]
    STORAGE["internal/storage (BlobStorage接口)"]

    DOMAIN["internal/domain (纯领域模型与错误码)"]
    PKG["internal/pkg (safepath/safezip/idgen)"]

    CMD --> SRV
    CMD --> LOC
    CMD --> PUB
    CMD --> MCP
    CMD --> SQLITE
    CMD --> CAS
    CMD --> CFG
    CMD --> TUN

    SRV --> VIEW
    SRV --> AUTH
    SRV --> STORE
    SRV --> STORAGE
    SRV --> CFG
    SRV --> WEB
    SRV --> PKG

    VIEW --> AUTH
    VIEW --> STORE
    VIEW --> STORAGE
    VIEW --> WEB
    VIEW --> PKG

    LOC --> PUB
    LOC --> TUN
    LOC --> STORE
    LOC --> CFG
    LOC --> PKG

    MCP --> PUB
    MCP --> CFG
    MCP --> WEB
    MCP --> PKG

    PUB --> CFG
    PUB --> DOMAIN
    PUB --> PKG

    SQLITE --> STORE
    SQLITE --> DOMAIN
    CAS --> STORAGE
    CAS --> DOMAIN
    CAS --> PKG

    AUTH --> DOMAIN
    CFG --> DOMAIN
    STORE --> DOMAIN
    STORAGE --> DOMAIN
```

**关键依赖铁律（CI 使用 `golangci-lint` 的 `depguard` 强制检查）：**
1. **`internal/domain` 零内部依赖**：不得导入除 Go 标准库以外的任何项目内包，确保所有层级均可安全引用领域类型与 `ERR_*` 错误码。
2. **远端与本机物理隔离**：`internal/server` 与 `internal/viewer` **严禁导入 `internal/locald`**，从编译期杜绝热重载脚本注入或本机调试接口泄露到远端 `devsite serve` 服务。
3. **接口与实现分离**：`internal/server`、`internal/viewer`、`internal/locald` 仅依赖 `internal/store` 与 `internal/storage` 接口，仅在 `cmd/devsite` 装配层实例化 `sqlite.Store` 和 `cas.Storage`，便于单元测试注入内存实现或临时 SQLite。
4. **`internal/mcpserver` 不直连远端数据库**：MCP Server 作为客户端侧组件，统一复用 `internal/publisher`（调用远端 `/api/v1/`）以及本机 `locald` 控制接口，绝不绕过鉴权直接读取远端存储。
5. **配置安全隔离**：`internal/config/workspace.go` 不得引用 `credentials.go` 中的明文 Token 类型，避免 `.devsite.json` 意外序列化敏感凭据。

---

## 2. 关键 Go 依赖选型、版本约束与体积控制

### 2.1 Go 工具链与编译基线

- **最低 Go 版本**：**Go 1.23+**（推荐跟随当前最新稳定版 Go 1.23/1.24）。
  - 依赖 Go 1.22+ 增强型 `net/http.ServeMux`（原生支持 `METHOD /path/{param}` 路由匹配与 `r.PathValue("param")`），省去第三方 Web 框架。
  - 依赖 Go 1.21+ 标准库 `log/slog`、`slices`、`maps` 及 Go 1.23 的 `iter` 与改进定时器回收（`time.Timer` 不再泄漏，利于防抖与超时控制）。
- **零 CGO 编译**：全平台强制支持 **`CGO_ENABLED=0`**，无需在目标机安装 `glibc`、GCC 或 `libsqlite3`。

### 2.2 核心依赖选型对比

| 能力域 | 选定方案 | 备选方案 | 选型理由 | CGO 兼容 |
| :--- | :--- | :--- | :--- | :---: |
| HTTP 路由与服务 | Go 标准库 `net/http`（1.22+ `ServeMux`） | `go-chi/chi`, `gin-gonic/gin` | 原生支持方法+路径参数，零外部依赖，中间件栈清晰可控，性能与长期稳定性最优 | 纯 Go |
| SQLite 驱动 | `modernc.org/sqlite` | `mattn/go-sqlite3`, `ncruces/go-sqlite3` | 纯 Go 翻译版 SQLite，完全支持 `CGO_ENABLED=0` 跨平台交叉编译；生态成熟、支持 WAL/FTS5/外键，适合单机个人与轻量服务端并发模型 | 纯 Go |
| 静态资源内嵌 | Go 标准库 `embed.FS` | 外部静态目录分发 | 将 `/admin/`、`/viewer/`、MCP App `panel.html` 与 SQL 迁移脚本全部编译进单二进制，开箱即用 | 纯 Go |
| 结构化日志 | Go 标准库 `log/slog` | `zap`, `zerolog` | 零依赖支持 JSON/Text 输出与自定义脱敏 `ReplaceAttr`；`devsite mcp` 模式下强制将日志定向到 `os.Stderr`，绝不污染 Stdio JSON-RPC 通道 | 纯 Go |
| CLI 子命令解析 | `github.com/spf13/cobra`（不引入 `viper`） | 标准库 `flag`, `alecthomas/kong` | 子命令树、自动帮助、补全脚本成熟；剔除 `viper` 避免拉入数十个间接依赖导致二进制膨胀 | 纯 Go |
| MCP 协议实现 | `github.com/modelcontextprotocol/go-sdk` | `mark3labs/mcp-go` 或手写 JSON-RPC | 官方 Go SDK，完整覆盖 MCP 规范、Stdio Transport、Tool JSON Schema 与 Resource MIME（含 `text/html;profile=mcp-app`）；封装在 `internal/mcpserver` 内保持低耦合 | 纯 Go |
| 文件变更监听 | `github.com/fsnotify/fsnotify` | 轮询扫描（`radovskyb/watcher`） | 原生调用 Windows `ReadDirectoryChangesW`、macOS `kqueue`、Linux `inotify`，低 CPU 占用，由 `internal/locald/watcher.go` 补齐递归目录监听与防抖 | 纯 Go |
| 口令哈希与加密 | `golang.org/x/crypto/argon2` + 标准库 `crypto/*` | `golang.org/x/crypto/bcrypt` | Argon2id 抗 GPU/ASIC 爆破且无 72 字节密码截断限制；同时保留对 `$2a$`/`$2b$` bcrypt 哈希的兼容校验（按哈希前缀路由） | 纯 Go |
| Glob 忽略匹配 | `github.com/bmatcuk/doublestar/v4` | 标准库 `filepath.Match` | 标准库不支持 `**` 递归通配符，`doublestar/v4` 轻量无依赖，精确匹配 `.devsite.json` 的 `ignore` 规则 | 纯 Go |
| 压缩与归档 | Go 标准库 `archive/zip`, `compress/gzip` | `klauspost/compress` | 标准库即可满足原型上传打包与安全流式解压需求，零额外体积开销 | 纯 Go |
| 字典序 ID / Token | `internal/pkg/idgen`（基于 `crypto/rand` 自研 ULID/UUIDv7） | `google/uuid`, `oklog/ulid` | 仅需 ~80 行标准库代码即可生成时间有序、URL 安全、高熵 ID 与 `dsk_` Token，避免冗余依赖 | 纯 Go |

### 2.3 跨平台编译与体积控制策略

**标准发布构建矩阵（全部 `CGO_ENABLED=0`）：**
- `linux/amd64`、`linux/arm64`（远端轻量 VPS / Docker Scratch 或 Distroless 镜像）
- `darwin/arm64`、`darwin/amd64`（macOS 本地 CLI / Daemon / AGY 插件）
- `windows/amd64`（Windows 本地 CLI / Daemon / AGY 插件，生成 `devsite.exe`）

**二进制体积控制红线（目标单文件 18 ~ 28 MB，硬上限 < 45 MB）：**
1. **编译裁剪参数**：统一启用 `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/devsite/devsite/cmd/devsite.version=${VER}" ./cmd/devsite`。
2. **禁止重量级前端依赖进 `embed.FS`**：`/admin/`、`/viewer/` 与 MCP App `panel.html` 使用极简现代前端产物（gzip 后总计 < 500 KB），禁止打入 sourcemap（`*.map`）或冗余字体包。
3. **禁止引入臃肿间接依赖**：禁止引入 `viper`、大型 ORM（如 `gorm`）或全套云 SDK；数据库迁移与 SQL 均使用精简手写 SQL + `database/sql`。
4. **不做 UPX 加壳**：Windows Defender / macOS Gatekeeper 对 UPX 压缩的 Go 二进制极易误报木马，且影响启动速度，保持标准 ELF/PE/Mach-O 产出。

---

## 3. 核心领域接口与关键 DTO

本节定义可直接指导编码的核心结构体与接口契约。所有持久化实体字段均与全局共享 SQLite 表结构（`projects`, `versions`, `blobs`, `version_files`, `share_links`, `comments`, `api_tokens`, `audit_logs`）保持 100% 映射一致。

### 3.1 核心领域模型与配置 DTO（`internal/domain` & `internal/config`）

```go
package domain

import "time"

type AccessMode string

const (
	AccessPublic   AccessMode = "public"
	AccessPassword AccessMode = "password"
	AccessToken    AccessMode = "token"
)

type SourceType string

const (
	SourceSingleHTML SourceType = "single_html"
	SourceStaticDir  SourceType = "static_dir"
	SourceAxure      SourceType = "axure"
	SourceSPAStatic  SourceType = "spa_static"
	SourceZipArchive SourceType = "zip_archive"
)

type TokenScope string

const (
	ScopeRead    TokenScope = "read"
	ScopePublish TokenScope = "publish"
	ScopeComment TokenScope = "comment"
	ScopeAdmin   TokenScope = "admin"
)

// Project 对应 SQLite 表 projects
type Project struct {
	ID              string     `json:"id"`
	Slug            string     `json:"slug"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	ActiveVersionID *string    `json:"active_version_id,omitempty"`
	AccessMode      AccessMode `json:"access_mode"`
	PasswordHash    string     `json:"-"` // 严禁序列化到 API 响应
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// Version 对应 SQLite 表 versions
type Version struct {
	ID             string     `json:"id"`
	ProjectID      string     `json:"project_id"`
	VersionNum     int        `json:"version_num"`
	Label          string     `json:"label,omitempty"`
	EntryPath      string     `json:"entry_path"`
	FileCount      int        `json:"file_count"`
	TotalBytes     int64      `json:"total_bytes"`
	ManifestSHA256 string     `json:"manifest_sha256"`
	SourceType     SourceType `json:"source_type"`
	Changelog      string     `json:"changelog,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Blob 对应 SQLite 表 blobs
type Blob struct {
	SHA256      string    `json:"sha256"`
	SizeBytes   int64     `json:"size_bytes"`
	ContentType string    `json:"content_type"`
	StorageKey  string    `json:"storage_key"`
	RefCount    int       `json:"ref_count"`
	CreatedAt   time.Time `json:"created_at"`
}

// VersionFile 对应 SQLite 表 version_files
type VersionFile struct {
	VersionID   string `json:"version_id"`
	RelPath     string `json:"rel_path"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
}

// ShareLink 对应 SQLite 表 share_links
type ShareLink struct {
	ID           string     `json:"id"`
	ProjectID    string     `json:"project_id"`
	VersionID    *string    `json:"version_id,omitempty"` // nil 表示始终跟随项目最新版
	Token        string     `json:"token"`
	AccessMode   AccessMode `json:"access_mode"`
	PasswordHash string     `json:"-"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	ViewCount    int64      `json:"view_count"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// Comment 对应 SQLite 表 comments
type Comment struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	VersionID  string    `json:"version_id"`
	PagePath   string    `json:"page_path"`
	AuthorName string    `json:"author_name"`
	Body       string    `json:"body"`
	AnchorX    *float64  `json:"anchor_x,omitempty"` // 相对页面归一化坐标 [0, 1]
	AnchorY    *float64  `json:"anchor_y,omitempty"`
	Resolved   bool      `json:"resolved"`
	CreatedAt  time.Time `json:"created_at"`
}

// APIToken 对应 SQLite 表 api_tokens
type APIToken struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	TokenPrefix string       `json:"token_prefix"` // 例如 "dsk_a1b2c3"
	TokenHash   string       `json:"-"`            // SHA-256 hex，绝不返回客户端
	Scopes      []TokenScope `json:"scopes"`
	LastUsedAt  *time.Time   `json:"last_used_at,omitempty"`
	ExpiresAt   *time.Time   `json:"expires_at,omitempty"`
	RevokedAt   *time.Time   `json:"revoked_at,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
}

// AuditLog 对应 SQLite 表 audit_logs
type AuditLog struct {
	ID         string    `json:"id"`
	Action     string    `json:"action"`      // 如 "version.publish", "project.rollback", "token.create"
	Actor      string    `json:"actor"`       // 如 "admin:session" 或 "token:dsk_a1b2c3"
	TargetType string    `json:"target_type"` // "project" | "version" | "share_link" | "token"
	TargetID   string    `json:"target_id"`
	DetailJSON string    `json:"detail_json"`
	CreatedAt  time.Time `json:"created_at"`
}
```

工作区与本地凭据 DTO（`internal/config`）：

```go
package config

import "github.com/devsite/devsite/internal/domain"

// WorkspaceConfig 对应项目根目录的 .devsite.json（可提交 Git，严禁包含任何凭据）
type WorkspaceConfig struct {
	ProjectSlug   string            `json:"projectSlug"`
	Remote        string            `json:"remote,omitempty"`        // 如 "https://proto.example.com" 或别名 "default"
	RootDir       string            `json:"rootDir,omitempty"`       // 相对项目根目录的发布子目录，默认 "."
	Entry         string            `json:"entry,omitempty"`         // 入口 HTML，默认 "index.html"
	BuildCmd      string            `json:"buildCmd,omitempty"`      // 可选构建命令，如 "npm run build"
	Ignore        []string          `json:"ignore,omitempty"`        // 额外 glob 忽略规则
	DefaultAccess domain.AccessMode `json:"defaultAccess,omitempty"` // public | password | token
	DefaultTTL    string            `json:"defaultTTL,omitempty"`    // 如 "7d" | "30d" | "never"
}

// CredentialsFile 对应 ~/.devsite/credentials.json（Unix 强制 0600 权限）
type CredentialsFile struct {
	ActiveRemote string                      `json:"active_remote"`
	Remotes      map[string]RemoteCredential `json:"remotes"`
}

type RemoteCredential struct {
	Name      string `json:"name"`
	BaseURL   string `json:"base_url"`
	Token     string `json:"token"` // 仅持久化于 ~/.devsite/credentials.json，绝不写入项目目录或日志
	UpdatedAt string `json:"updated_at"`
}
```

### 3.2 核心领域接口定义

```go
package store

import (
	"context"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

type ListProjectsFilter struct {
	Query  string
	Limit  int
	Offset int
}

type ListCommentsFilter struct {
	VersionID string
	PagePath  string
	Resolved  *bool
	Limit     int
	Offset    int
}

// Store 聚合远端服务端所需的所有仓储能力，并支持 SQLite 事务边界
type Store interface {
	// Tx 在单个数据库事务内执行 fn；fn 返回非 nil 错误时自动回滚
	Tx(ctx context.Context, fn func(tx Store) error) error
	Ping(ctx context.Context) error
	Close() error

	// Projects
	CreateProject(ctx context.Context, p *domain.Project) error
	GetProjectByID(ctx context.Context, id string) (*domain.Project, error)
	GetProjectBySlug(ctx context.Context, slug string) (*domain.Project, error)
	ListProjects(ctx context.Context, f ListProjectsFilter) ([]domain.Project, int, error)
	UpdateProject(ctx context.Context, p *domain.Project) error
	SetActiveVersion(ctx context.Context, projectID, versionID string) error
	DeleteProject(ctx context.Context, projectID string) error

	// Versions & Files
	NextVersionNum(ctx context.Context, projectID string) (int, error)
	CreateVersionWithFiles(ctx context.Context, v *domain.Version, files []domain.VersionFile) error
	GetVersionByID(ctx context.Context, id string) (*domain.Version, error)
	GetVersionByNum(ctx context.Context, projectID string, versionNum int) (*domain.Version, error)
	ListVersions(ctx context.Context, projectID string) ([]domain.Version, error)
	ListVersionFiles(ctx context.Context, versionID string) ([]domain.VersionFile, error)
	GetVersionFile(ctx context.Context, versionID, relPath string) (*domain.VersionFile, error)
	DeleteVersion(ctx context.Context, versionID string) (releasedBlobs []string, err error)

	// Blobs（元数据与引用计数）
	FindExistingBlobs(ctx context.Context, sha256List []string) (map[string]domain.Blob, error)
	UpsertBlob(ctx context.Context, b *domain.Blob) error
	AdjustBlobRefCounts(ctx context.Context, deltas map[string]int) error
	ListUnreferencedBlobs(ctx context.Context, createdBefore time.Time, limit int) ([]domain.Blob, error)
	DeleteBlobRecord(ctx context.Context, sha256 string) error

	// ShareLinks
	CreateShareLink(ctx context.Context, s *domain.ShareLink) error
	GetShareLinkByToken(ctx context.Context, token string) (*domain.ShareLink, error)
	GetShareLinkByID(ctx context.Context, id string) (*domain.ShareLink, error)
	ListShareLinks(ctx context.Context, projectID string) ([]domain.ShareLink, error)
	IncrementShareLinkView(ctx context.Context, id string) error
	RevokeShareLink(ctx context.Context, id string, revokedAt time.Time) error

	// Comments
	CreateComment(ctx context.Context, c *domain.Comment) error
	GetCommentByID(ctx context.Context, id string) (*domain.Comment, error)
	ListComments(ctx context.Context, projectID string, f ListCommentsFilter) ([]domain.Comment, int, error)
	UpdateCommentResolved(ctx context.Context, id string, resolved bool) error
	DeleteComment(ctx context.Context, id string) error

	// APITokens
	CreateAPIToken(ctx context.Context, t *domain.APIToken) error
	GetAPITokenByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error)
	ListAPITokens(ctx context.Context) ([]domain.APIToken, error)
	TouchAPITokenLastUsed(ctx context.Context, id string, usedAt time.Time) error
	RevokeAPIToken(ctx context.Context, id string, revokedAt time.Time) error

	// AuditLogs
	AppendAuditLog(ctx context.Context, log *domain.AuditLog) error
	ListAuditLogs(ctx context.Context, targetType, targetID string, limit int) ([]domain.AuditLog, error)
}
```

CAS 存储、发布器、隧道与本地预览引擎接口：

```go
package storage

import (
	"context"
	"io"
	"time"
)

type BlobMeta struct {
	SHA256     string
	SizeBytes  int64
	StorageKey string // 例如 "blobs/ab/cd/abcdef..."
	Existed    bool   // true 表示 CAS 命中去重
}

type GCReport struct {
	DryRun        bool          `json:"dry_run"`
	ScannedBlobs  int           `json:"scanned_blobs"`
	DeletedBlobs  int           `json:"deleted_blobs"`
	ReclaimedByte int64         `json:"reclaimed_bytes"`
	OrphanFiles   int           `json:"orphan_files"`
	Duration      time.Duration `json:"duration_ms"`
}

// BlobStorage 抽象内容寻址对象存储（默认本地文件系统 CAS）
type BlobStorage interface {
	// Put 流式写入并校验 SHA-256；若 expectedSHA256 非空且不匹配则丢弃临时文件并报错
	Put(ctx context.Context, r io.Reader, expectedSHA256 string, maxBytes int64) (*BlobMeta, error)
	Open(ctx context.Context, sha256 string) (io.ReadSeekCloser, int64, error)
	Exists(ctx context.Context, sha256 string) (bool, error)
	Delete(ctx context.Context, sha256 string) error
	// GC 清理 ref_count=0 且超过宽限期的对象，以及磁盘孤儿文件
	GC(ctx context.Context, dryRun bool, gracePeriod time.Duration) (*GCReport, error)
}
```

```go
package publisher

import (
	"context"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

type FileManifestEntry struct {
	RelPath     string `json:"rel_path"`
	AbsPath     string `json:"-"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
}

type PreflightWarning struct {
	Code    string `json:"code"`     // 如 "WARN_ABS_ASSET_PATH", "WARN_LARGE_FILE"
	Level   string `json:"level"`    // "warn" | "error"
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

type PublishPlan struct {
	UploadSessionID string              `json:"upload_session_id"`
	ProjectSlug     string              `json:"project_slug"`
	SourceType      domain.SourceType   `json:"source_type"`
	EntryPath       string              `json:"entry_path"`
	Files           []FileManifestEntry `json:"files"`
	MissingBlobs    []string            `json:"missing_blobs"`
	ReusedBlobs     int                 `json:"reused_blobs"`
	UploadBytes     int64               `json:"upload_bytes"`
	TotalBytes      int64               `json:"total_bytes"`
	Warnings        []PreflightWarning  `json:"warnings"`
}

type PublishOptions struct {
	TargetDir    string
	ProjectSlug  string
	Remote       string
	Entry        string
	Label        string
	Changelog    string
	AccessMode   domain.AccessMode
	Password     string
	TTL          string
	SkipBuild    bool
	ForceArchive bool // 强制走单包 ZIP 上传
	Concurrency  int  // 默认 4
	OnProgress   func(PublishProgress)
}

type PublishProgress struct {
	Stage         string `json:"stage"` // scan | preflight | plan | upload | commit | done
	Completed     int    `json:"completed"`
	Total         int    `json:"total"`
	UploadedBytes int64  `json:"uploaded_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
	CurrentFile   string `json:"current_file,omitempty"`
}

type PublishReceipt struct {
	ProjectID      string     `json:"project_id"`
	ProjectSlug    string     `json:"project_slug"`
	VersionID      string     `json:"version_id"`
	VersionNum     int        `json:"version_num"`
	LatestURL      string     `json:"latest_url"`      // https://<host>/s/<slug>/
	VersionURL     string     `json:"version_url"`     // https://<host>/s/<slug>/v/<ver>/
	SandboxURL     string     `json:"sandbox_url"`     // 子域名或 /raw/<slug>/v/<ver>/
	AccessMode     string     `json:"access_mode"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	UploadedBlobs  int        `json:"uploaded_blobs"`
	ReusedBlobs    int        `json:"reused_blobs"`
	TotalBytes     int64      `json:"total_bytes"`
	Warnings       []PreflightWarning `json:"warnings,omitempty"`
}

// PublishPlanner 负责本地扫描、嗅探、预检与向远端申请发布计划
type PublishPlanner interface {
	Plan(ctx context.Context, opts PublishOptions) (*PublishPlan, error)
}

// Publisher 编排完整一键发布状态机
type Publisher interface {
	Publish(ctx context.Context, opts PublishOptions) (*PublishReceipt, error)
}
```

```go
package tunnel

import "context"

type TunnelOptions struct {
	LocalAddr string // 例如 "127.0.0.1:4173"
	Protocol  string // "http"
}

type TunnelStatus struct {
	Provider  string `json:"provider"` // "cloudflared" | "tailscale"
	Active    bool   `json:"active"`
	PublicURL string `json:"public_url,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

// TunnelProvider 预留临时隧道扩展接口（无远端服务器时快速暴露本地原型）
type TunnelProvider interface {
	Name() string
	Available(ctx context.Context) bool
	Start(ctx context.Context, opts TunnelOptions) (publicURL string, err error)
	Stop(ctx context.Context) error
	Status() TunnelStatus
}
```

```go
package locald

import (
	"context"
	"net/http"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

type LocalProject struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	DirPath        string            `json:"dir_path"`
	EntryPath      string            `json:"entry_path"`
	SourceType     domain.SourceType `json:"source_type"`
	PreviewURL     string            `json:"preview_url"`
	ProjectSlug    string            `json:"project_slug,omitempty"`
	LastRemoteURL  string            `json:"last_remote_url,omitempty"`
	LastPublished  *time.Time        `json:"last_published_at,omitempty"`
	Watching       bool              `json:"watching"`
}

type LocalEvent struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // connected | file_changed | reload | publish_progress | publish_done | publish_error | heartbeat
	ProjectID string `json:"project_id,omitempty"`
	JobID     string `json:"job_id,omitempty"`
	Payload   any    `json:"payload,omitempty"`
	Timestamp int64  `json:"timestamp"`
}

// PreviewEngine 负责本机静态服务、原型嗅探与热重载事件流（仅用于 devsite local）
type PreviewEngine interface {
	Register(ctx context.Context, dirPath string) (*LocalProject, error)
	Unregister(ctx context.Context, localID string) error
	List(ctx context.Context) ([]LocalProject, error)
	DetectPrototype(dirPath string) (sourceType domain.SourceType, entryPath string, err error)
	ServePreview(w http.ResponseWriter, r *http.Request, localID string)
	Subscribe(projectID string) (ch <-chan LocalEvent, cancel func())
}
```

### 3.3 核心接口协作关系

```mermaid
classDiagram
    class Store {
        <<interface>>
        +Tx(ctx, fn) error
        +CreateProject(ctx, p) error
        +CreateVersionWithFiles(ctx, v, files) error
        +FindExistingBlobs(ctx, hashes) map
        +AdjustBlobRefCounts(ctx, deltas) error
    }
    class BlobStorage {
        <<interface>>
        +Put(ctx, r, sha256, maxBytes) BlobMeta
        +Open(ctx, sha256) ReadSeekCloser
        +Exists(ctx, sha256) bool
        +GC(ctx, dryRun, grace) GCReport
    }
    class Publisher {
        <<interface>>
        +Publish(ctx, opts) PublishReceipt
    }
    class PublishPlanner {
        <<interface>>
        +Plan(ctx, opts) PublishPlan
    }
    class PreviewEngine {
        <<interface>>
        +Register(ctx, dir) LocalProject
        +ServePreview(w, r, id)
        +Subscribe(projectID) chan
    }
    class TunnelProvider {
        <<interface>>
        +Start(ctx, opts) string
        +Stop(ctx) error
        +Status() TunnelStatus
    }

    Publisher --> PublishPlanner : uses
    PreviewEngine ..> Publisher : triggers async publish
    PreviewEngine ..> TunnelProvider : optional public tunnel
    SQLiteStore ..|> Store : implements
    CASStorage ..|> BlobStorage : implements
```

---

## 4. 完整 HTTP / SSE API 契约（`/api/v1/`）

### 4.1 协议规范与鉴权矩阵

- **基础前缀**：所有结构化 API 均位于 `/api/v1/`；非 API 路由保留给访客预览壳（`/s/<slug>/`, `/s/<slug>/v/<version>/`, `/l/<shareToken>`）、沙箱资源源（`/raw/<slug>/v/<ver>/...` 或子域名 `<slug>--v<ver>.<preview-domain>`）与管理工作台（`/`、`/admin/`）。
- **时间格式**：所有 JSON 时间字段统一采用 RFC 3339 UTC 字符串（如 `"2026-05-01T08:30:00Z"`）。
- **项目引用 `{projectRef}`**：支持传入项目 `slug`（如 `checkout-redesign`）或内部 `id`（如 `prj_01J...`）；服务端先按 `id` 前缀 `prj_` 判断，否则按 `slug` 精确查找。

| 鉴权级别 | 凭证载体 | 适用调用方 | 安全策略 |
| :--- | :--- | :--- | :--- |
| **Public** | 无 | 访客登录页、口令校验、`healthz` | 严格 IP 滑动窗口限流 |
| **Viewer** | `devsite_access_<projectId>`（Signed Cookie）或 `X-DevSite-Access-Token` | 受保护原型访客、访客评论读取/提交 | HMAC-SHA256 签名，绑定 `project_id`/`share_id` 与有效期，仅作用于目标原型 |
| **API Token** | `Authorization: Bearer dsk_<token>` | `devsite publish` CLI、`devsite mcp`、CI 脚本 | 按 `scopes`（`read`/`publish`/`comment`/`admin`）最小权限校验，支持随时吊销 |
| **Admin Session** | `devsite_session` Cookie（`HttpOnly; Secure; SameSite=Lax`） | `/admin/` 管理台 Web UI | 单用户管理员口令或一次性登录链接换取；所有变更请求强制校验 `Origin`/`Sec-Fetch-Site` 防 CSRF |
| **Local Only** | 仅允许 `127.0.0.1` + `Host`/`Origin` 白名单 | `devsite local` 本机管理面与 `devsite mcp` | 绝不在 `devsite serve` 中注册 |

### 4.2 统一成功/错误响应信封与 `ERR_*` 错误码表

**标准错误响应格式（所有 4xx / 5xx API 均遵循）：**

```json
{
  "request_id": "req_01JX9A4F7B2M8N0P3Q5R7S9T1V",
  "error": {
    "code": "ERR_BLOB_HASH_MISMATCH",
    "message": "Uploaded blob SHA-256 does not match path parameter.",
    "details": {
      "expected": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
      "actual": "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
    },
    "retryable": true
  }
}
```

**完整业务错误码定义表：**

| 错误码 | HTTP 状态码 | Retryable | 触发场景与处理建议 |
| :--- | :---: | :---: | :--- |
| `ERR_INVALID_REQUEST` | 400 | false | JSON 语法错误、缺失必填字段或参数类型非法 |
| `ERR_INVALID_SLUG` | 400 | false | `slug` 不符合 `^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$` 或命中保留字（`admin`, `api`, `raw`, `s`, `l`） |
| `ERR_INVALID_PATH` | 400 | false | `rel_path` 或 `entry_path` 含 `..`、绝对路径、反斜杠或非法控制字符 |
| `ERR_UNAUTHENTICATED` | 401 | false | 缺失或无效的 Session Cookie / `Bearer dsk_...` Token |
| `ERR_TOKEN_EXPIRED` | 401 | false | API Token 或受保护原型 Access Token 已过期 |
| `ERR_TOKEN_REVOKED` | 401 | false | API Token 已被吊销 |
| `ERR_FORBIDDEN` | 403 | false | Token 缺少所需 `scope`，或 CSRF/Origin/Host 校验不通过 |
| `ERR_ACCESS_PASSWORD_REQUIRED` | 401 | false | 受密码保护的原型或分享链尚未通过口令校验 |
| `ERR_ACCESS_PASSWORD_INVALID` | 401 | false | 访客口令校验失败 |
| `ERR_PROJECT_NOT_FOUND` | 404 | false | 目标项目（按 `slug` 或 `id`）不存在 |
| `ERR_VERSION_NOT_FOUND` | 404 | false | 指定版本号不存在 |
| `ERR_SHARE_NOT_FOUND` | 404 | false | 分享链不存在、已吊销或已过期 |
| `ERR_COMMENT_NOT_FOUND` | 404 | false | 评论 ID 不存在 |
| `ERR_PROJECT_EXPIRED` | 410 | false | 项目或分享链接已超过 `expires_at` 有效期 |
| `ERR_SLUG_CONFLICT` | 409 | false | 创建项目时 `slug` 已被占用 |
| `ERR_VERSION_ACTIVE_CONFLICT` | 409 | false | 试图删除当前激活版本且未传 `force=true` |
| `ERR_PUBLISH_SESSION_EXPIRED` | 410 | true | 两阶段发布 `upload_session_id` 超时失效（默认 30 分钟），客户端需重新 `plan` |
| `ERR_MISSING_BLOBS_INCOMPLETE` | 409 | true | `commit` 时仍有清单引用的 Blob 未上传完成，`details.missing_blobs` 列出缺失哈希 |
| `ERR_BLOB_HASH_MISMATCH` | 422 | true | `PUT /blobs/{sha256}` 流式校验发现内容摘要与路径哈希不一致 |
| `ERR_PAYLOAD_TOO_LARGE` | 413 | false | 单文件超过 50 MB、单版本总大小超过 200 MB 或单次上传包超限 |
| `ERR_FILE_COUNT_EXCEEDED` | 422 | false | 单版本文件数超过 5,000 上限 |
| `ERR_ARCHIVE_UNSAFE` | 422 | false | ZIP 包含 Zip-Slip 路径穿越、符号链接、非法压缩比（Zip Bomb）或无有效 HTML 入口 |
| `ERR_FORBIDDEN_FILE` | 422 | false | 命中强制安全黑名单的敏感文件（如 `.env`、`*.pem`、`*.key`、`credentials.json` 或尝试通过 `!.env` 否定规则强制包含）被硬阻断 |
| `ERR_SYMLINK_ESCAPE` | 422 | false | 扫描或解压遇到指向项目根目录之外的符号链接逃逸风险 |
| `ERR_PREFLIGHT_BLOCKED` | 422 | false | 发布预检发现阻断性错误（缺失入口文件、命中疑似私钥/明文凭据） |
| `ERR_RATE_LIMITED` | 429 | true | 触发口令校验、评论提交或 API 频率限制（附 `Retry-After` 头） |
| `ERR_LOCAL_PUBLISH_BUSY` | 409 | true | 本机守护进程中同一项目已有进行中的发布任务 |
| `ERR_INTERNAL` | 500 | true | 服务端未预期错误（脱敏返回，详情记录至结构化日志与 `request_id`） |

---

### 4.3 认证与 Token 管理

#### 1) 管理员登录与登出

- `POST /api/v1/auth/login`（Public）
  - Request:
    ```json
    {
      "password": "your-admin-passphrase"
    }
    ```
  - Response `200 OK`（同时下发 `Set-Cookie: devsite_session=<opaque>; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=604800`）：
    ```json
    {
      "authenticated": true,
      "actor": "admin",
      "expires_at": "2026-05-08T08:30:00Z"
    }
    ```
- `POST /api/v1/auth/logout`（Admin Session）-> `204 No Content`（清除 `devsite_session` Cookie 并销毁服务端 Session 记录）。
- `GET /api/v1/auth/session`（Public / Admin Session）-> `200 OK`：
  ```json
  {
    "authenticated": true,
    "mode": "serve",
    "sandbox_mode": "subdomain",
    "preview_domain": "preview.example.com"
  }
  ```

#### 2) API Token CRUD（用于 CLI / MCP 鉴权）

- `GET /api/v1/tokens`（Admin Session 或 `admin` Scope）-> `200 OK`（仅返回 `token_prefix`，绝不返回哈希或明文）。
- `POST /api/v1/tokens`（Admin Session 或 `admin` Scope）
  - Request:
    ```json
    {
      "name": "MacBook Pro CLI & AGY",
      "scopes": ["read", "publish", "comment"],
      "expires_in": "90d"
    }
    ```
  - Response `201 Created`（`plain_token` **仅此次创建响应返回一次**，客户端写入 `~/.devsite/credentials.json`）：
    ```json
    {
      "id": "tok_01JX9A9K2M4N6P8Q0R2S4T6V8W",
      "name": "MacBook Pro CLI & AGY",
      "token_prefix": "dsk_7f9a2c",
      "plain_token": "dsk_7f9a2c8e1b4d0f3a6c9e2b5d8f1a4c7e0b3d6f9a",
      "scopes": ["read", "publish", "comment"],
      "expires_at": "2026-07-30T08:30:00Z",
      "created_at": "2026-05-01T08:30:00Z"
    }
    ```
- `DELETE /api/v1/tokens/{id}`（Admin Session 或 `admin` Scope）-> `204 No Content`（立即写入 `revoked_at`）。

---

### 4.4 项目管理（Projects CRUD）

- `GET /api/v1/projects?q=checkout&limit=20&offset=0`（Admin Session 或 `read` Scope）-> `200 OK`：
  ```json
  {
    "items": [
      {
        "id": "prj_01JX9AA1B2C3D4E5F6G7H8J9K0",
        "slug": "checkout-redesign",
        "name": "Checkout Redesign v2",
        "description": "移动端结账流程高保真原型",
        "active_version_id": "ver_01JX9AB1C2D3E4F5G6H7J8K9L0",
        "active_version_num": 3,
        "access_mode": "password",
        "expires_at": "2026-05-08T08:30:00Z",
        "latest_url": "https://proto.example.com/s/checkout-redesign/",
        "created_at": "2026-04-28T10:00:00Z",
        "updated_at": "2026-05-01T08:30:00Z"
      }
    ],
    "total": 1,
    "limit": 20,
    "offset": 0
  }
  ```
- `POST /api/v1/projects`（Admin Session 或 `publish` Scope）
  - Request:
    ```json
    {
      "slug": "checkout-redesign",
      "name": "Checkout Redesign v2",
      "description": "移动端结账流程高保真原型",
      "access_mode": "password",
      "password": "demo-2026",
      "ttl": "7d"
    }
    ```
  - Response `201 Created`（返回项目详情与 `latest_url`）。
- `GET /api/v1/projects/{projectRef}`（Admin Session 或 `read` Scope）-> `200 OK`（返回项目完整元数据 + 当前激活版本摘要 + 有效分享链接数）。
- `PATCH /api/v1/projects/{projectRef}`（Admin Session 或 `publish` Scope）
  - 支持部分更新：`name`, `description`, `access_mode`, `password`（传空串且切 `public` 时清空哈希）, `ttl`（支持 `"7d"` / `"never"` / RFC3339 时间戳）。
  - Response `200 OK`（返回更新后的项目对象）。
- `DELETE /api/v1/projects/{projectRef}`（Admin Session 或 `admin` Scope）-> `204 No Content`（事务内删除项目、关联版本、分享链接、评论，并批量递减 `blobs.ref_count` 交由后续 GC 回收磁盘文件）。

---

### 4.5 两阶段增量发布（CAS 核心协议）与单包 ZIP 上传

#### 两阶段增量发布时序

```mermaid
sequenceDiagram
    participant CLI as "devsite publish / MCP"
    participant API as "devsite serve (/api/v1)"
    participant DB as "SQLite (server.db)"
    participant CAS as "CAS Storage"

    CLI->>CLI: "扫描目录 / 过滤黑名单 / 计算全量 SHA-256"
    CLI->>API: "POST /api/v1/publish/plan (文件清单与摘要)"
    API->>DB: "FindExistingBlobs(sha256List)"
    DB-->>API: "已存在 Blob 集合"
    API-->>CLI: "200 OK {upload_session_id, missing_blobs[]}"

    par "Worker Pool (并发度 4)"
        CLI->>API: "PUT /api/v1/blobs/{sha256} (仅上传缺失文件)"
        API->>CAS: "流式落盘 tmp -> 校验 SHA-256 -> atomic rename"
        API->>DB: "UpsertBlob (ref_count=0)"
        API-->>CLI: "201 Created (已存在则 200 OK)"
    end

    CLI->>API: "POST /api/v1/publish/commit (session_id, label, changelog)"
    API->>DB: "Tx: 校验全部 Blob 存在 -> 写 versions/version_files -> ref_count+1 -> 更新 active_version_id -> 写 audit_logs"
    DB-->>API: "Commit 成功"
    API-->>CLI: "201 Created {version_num, latest_url, version_url, sandbox_url}"
```

#### 1) Step 1：申请发布计划

- `POST /api/v1/publish/plan`（Admin Session 或 `publish` Scope）
  - 说明：若 `project_slug` 尚不存在且 `auto_create` 为 `true`（默认），服务端记录待创建项目信息，待 `commit` 时原子创建，避免中断产生空壳项目。
  - Request:
    ```json
    {
      "project_slug": "checkout-redesign",
      "project_name": "Checkout Redesign v2",
      "auto_create": true,
      "source_type": "spa_static",
      "entry_path": "index.html",
      "files": [
        {
          "rel_path": "index.html",
          "sha256": "5e884898da28047151d0e56f8dc6292773603d0d6aabbdd62a11ef721d1542d8",
          "size_bytes": 4218,
          "content_type": "text/html; charset=utf-8"
        },
        {
          "rel_path": "assets/app.js",
          "sha256": "8d969eef6ecad3c29a3a629280e686cf0c3f5d5a86aff3ca12020c923adc6c92",
          "size_bytes": 184320,
          "content_type": "application/javascript; charset=utf-8"
        }
      ]
    }
    ```
  - Response `200 OK`:
    ```json
    {
      "upload_session_id": "ups_01JX9AC3E5G7J9L1N3P5R7T9V1",
      "expires_at": "2026-05-01T09:00:00Z",
      "manifest_sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
      "missing_blobs": [
        "5e884898da28047151d0e56f8dc6292773603d0d6aabbdd62a11ef721d1542d8"
      ],
      "reused_blobs": 1,
      "total_files": 2,
      "total_bytes": 188538,
      "limits": {
        "max_file_bytes": 52428800,
        "max_version_bytes": 209715200,
        "max_files": 5000
      }
    }
    ```

#### 2) Step 2：并发上传缺失 Blob

- `PUT /api/v1/blobs/{sha256}`（Admin Session 或 `publish` Scope）
  - Headers:
    - `Content-Type: application/octet-stream`
    - `X-Upload-Session: ups_01JX9AC3E5G7J9L1N3P5R7T9V1`
    - `X-Blob-Content-Type: text/html; charset=utf-8`（可选）
    - `Content-Length: 4218`
  - Body：原始文件二进制流。
  - 服务端行为：使用 `io.LimitReader(r, maxFileBytes+1)` 边写入 CAS 临时文件边计算 SHA-256；校验通过后原子 `rename` 至 `<data_dir>/blobs/<sha[:2]>/<sha[2:4]>/<sha>`，并在 SQLite 执行 `UpsertBlob`（初始 `ref_count = 0`）。
  - Response：`201 Created`（首次写入）或 `200 OK`（并发重复上传命中幂等）：
    ```json
    {
      "sha256": "5e884898da28047151d0e56f8dc6292773603d0d6aabbdd62a11ef721d1542d8",
      "size_bytes": 4218,
      "existed": false
    }
    ```

#### 3) Step 3：提交生成不可变版本

- `POST /api/v1/publish/commit`（Admin Session 或 `publish` Scope）
  - Request:
    ```json
    {
      "upload_session_id": "ups_01JX9AC3E5G7J9L1N3P5R7T9V1",
      "label": "v2.1-review",
      "changelog": "优化支付失败弹窗与空状态交互",
      "activate": true,
      "access_mode": "password",
      "password": "demo-2026",
      "ttl": "7d"
    }
    ```
  - Response `201 Created`:
    ```json
    {
      "project_id": "prj_01JX9AA1B2C3D4E5F6G7H8J9K0",
      "project_slug": "checkout-redesign",
      "version_id": "ver_01JX9AD4F6H8K0M2P4R6T8V0W2",
      "version_num": 4,
      "label": "v2.1-review",
      "entry_path": "index.html",
      "file_count": 2,
      "total_bytes": 188538,
      "manifest_sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
      "urls": {
        "latest": "https://proto.example.com/s/checkout-redesign/",
        "version": "https://proto.example.com/s/checkout-redesign/v/4/",
        "sandbox": "https://checkout-redesign--v4.preview.example.com/index.html"
      },
      "access_mode": "password",
      "expires_at": "2026-05-08T08:30:00Z",
      "created_at": "2026-05-01T08:30:00Z"
    }
    ```

#### 4) 单包 ZIP 快速上传（Web UI 拖拽 / 无 CLI 备选通道）

- `POST /api/v1/publish/archive`（Admin Session 或 `publish` Scope）
  - Content-Type：`multipart/form-data`
    - `file`：`.zip` 归档文件（最大 100 MB 压缩包）
    - `meta`：JSON 字段（`project_slug`, `project_name`, `entry_path`, `label`, `changelog`, `access_mode`, `password`, `ttl`）
  - **服务端强制安全校验（`internal/pkg/safezip`）**：
    1. **防 Zip-Slip**：每个条目路径经 `path.Clean` 规范化后，拒绝以 `/`、`\` 开头、含 `..` 段、含 Windows 盘符或空字符的条目，直接返回 `422 ERR_ARCHIVE_UNSAFE`。
    2. **拒绝符号链接与特殊设备文件**：检查 `f.Mode()&os.ModeSymlink != 0` 或非普通文件模式，直接拒绝。
    3. **防 Zip Bomb 与配额硬上限**：
       - 单文件解压流强制套用 `io.LimitReader(rc, 50*1024*1024 + 1)`（单文件上限 **50 MB**）；
       - 累计解压总字节上限 **200 MB**；
       - 文件总数上限 **5,000**；路径最大目录深度 **32 层**；
       - 解压压缩比超过 `100:1` 且解压体积 > 10 MB 立即中止并返 `ERR_ARCHIVE_UNSAFE`。
    4. **自动去顶层单包裹目录**：若 ZIP 内所有文件共享唯一顶层目录（如 `prototype-export/index.html`），自动剥离该顶层前缀；同时复用黑名单规则自动跳过 `.DS_Store`、`__MACOSX/`、`.git/`、`.env*`。
    5. **零落盘中间目录**：直接从 ZIP 条目流式写入 CAS（同 `Put`），完成后事务提交 `versions` 与 `version_files`。
  - Response `201 Created`：与 `/api/v1/publish/commit` 响应结构完全一致。

---

### 4.6 版本管理与文件清单

- `GET /api/v1/projects/{projectRef}/versions`（Admin Session 或 `read` Scope）-> `200 OK`（按 `version_num DESC` 返回版本列表，标注 `is_active: true/false`）。
- `GET /api/v1/projects/{projectRef}/versions/{versionNum}`（Admin Session 或 `read` Scope）-> `200 OK`。
- `GET /api/v1/projects/{projectRef}/versions/{versionNum}/files`（Admin Session 或 `read` Scope）-> `200 OK`：
  ```json
  {
    "version_id": "ver_01JX9AD4F6H8K0M2P4R6T8V0W2",
    "version_num": 4,
    "entry_path": "index.html",
    "files": [
      {
        "rel_path": "index.html",
        "sha256": "5e884898da28047151d0e56f8dc6292773603d0d6aabbdd62a11ef721d1542d8",
        "size_bytes": 4218,
        "content_type": "text/html; charset=utf-8"
      }
    ]
  }
  ```
- `POST /api/v1/projects/{projectRef}/versions/{versionNum}/rollback`（Admin Session 或 `publish` Scope）
  - 行为：在事务中将 `projects.active_version_id` 原子切换至指定版本，并写入 `audit_logs`（`action = "project.rollback"`）；不删除高版本记录，支持随时切回。
  - Response `200 OK`:
    ```json
    {
      "project_slug": "checkout-redesign",
      "previous_version_num": 4,
      "active_version_num": 3,
      "active_version_id": "ver_01JX9AB1C2D3E4F5G6H7J8K9L0",
      "latest_url": "https://proto.example.com/s/checkout-redesign/"
    }
    ```
- `DELETE /api/v1/projects/{projectRef}/versions/{versionNum}?force=false`（Admin Session 或 `admin` Scope）
  - 若目标为当前激活版本且 `force=false`，返回 `409 ERR_VERSION_ACTIVE_CONFLICT`；否则删除版本、清理 `version_files` 并递减关联 `blobs.ref_count`。
  - Response `204 No Content`。
- `GET /api/v1/blobs/{sha256}`（Admin Session 或 `read` Scope，供管理台只读文件清单浏览器查看源码/文本预览）
  - 安全响应头：强制返回 `X-Content-Type-Options: nosniff`、`Content-Security-Policy: default-src 'none'; sandbox`、`Cache-Control: private, immutable`；对 HTML/SVG 等可执行类型强制降级为 `text/plain; charset=utf-8` 或附带 `Content-Disposition: attachment`，严禁在管理台同源下直接解析渲染。
  - Response `200 OK`（返回只读原始内容流；不存在返回 `404`）。

---

### 4.7 分享链接与受保护原型校验

- `GET /api/v1/projects/{projectRef}/shares`（Admin Session 或 `read` Scope）-> `200 OK`（返回该项目下所有有效及已吊销分享链）。
- `POST /api/v1/projects/{projectRef}/shares`（Admin Session 或 `publish` Scope）
  - Request:
    ```json
    {
      "version_num": 4,
      "access_mode": "password",
      "password": "stakeholder-only",
      "ttl": "14d"
    }
    ```
    （`version_num` 省略或为 `null` 时表示动态跟随项目最新激活版本。）
  - Response `201 Created`:
    ```json
    {
      "id": "shr_01JX9AE5G7J9L1N3P5R7T9V1X3",
      "project_id": "prj_01JX9AA1B2C3D4E5F6G7H8J9K0",
      "version_id": "ver_01JX9AD4F6H8K0M2P4R6T8V0W2",
      "token": "k9mP2xQ7vN4wR8sT",
      "share_url": "https://proto.example.com/l/k9mP2xQ7vN4wR8sT",
      "access_mode": "password",
      "expires_at": "2026-05-15T08:30:00Z",
      "view_count": 0,
      "created_at": "2026-05-01T08:30:00Z"
    }
    ```
- `DELETE /api/v1/projects/{projectRef}/shares/{shareId}`（Admin Session 或 `publish` Scope）-> `204 No Content`（吊销该分享链，设置 `revoked_at`）。
- `POST /api/v1/public/verify`（Public，带 IP 限流：单 IP 每分钟最多 10 次失败尝试）
  - Request（二选一传入 `slug` 或 `share_token`）：
    ```json
    {
      "slug": "checkout-redesign",
      "share_token": "",
      "password": "demo-2026"
    }
    ```
  - Response `200 OK`（受 HTTP 规范单条 `Set-Cookie` 仅支持单一 `Path` 的限制，服务端下发 `Set-Cookie: devsite_access_<projectId>=<signed_token>; Path=/; HttpOnly; Secure; SameSite=Lax; Max-Age=43200`，有效期默认 12 小时且不超过项目/链接 `expires_at`；作用域隔离由 HMAC-SHA256 载荷中的 `project_id`/`share_id`/`exp` 密码学绑定保证——服务端仅在对应原型的预览路由 `/s/`、`/l/`、`/raw/` 及项目评论 API 中验签，**绝不用于 `/admin/` 管理面鉴权或跨项目复用**；同时返回 `access_token` 供客户端按需通过 `X-DevSite-Access-Token` 请求头传递）：
    ```json
    {
      "verified": true,
      "access_token": "dsa_eyJwcm9qZWN0X2lkIjoicHJqXy4uLiJ9.<hmac_sig>",
      "expires_at": "2026-05-01T20:30:00Z",
      "redirect_url": "https://proto.example.com/s/checkout-redesign/"
    }
    ```
- `GET /api/v1/public/meta?slug=checkout-redesign&version=4` 或 `?share_token=k9mP2xQ7vN4wR8sT`（Public / Viewer）
  - 返回访客预览壳渲染所需的非敏感元数据（项目名、是否需口令认证、当前版本与历史版本切换列表、沙箱 iframe URL、评论数量），若需认证且未通过则仅返回 `locked: true` 与项目名称，不泄露版本文件与评论。

---

### 4.8 访客评论 API

- `GET /api/v1/projects/{projectRef}/comments?version_num=4&page_path=index.html&resolved=false`（Viewer / Admin Session / `read` Scope）
  - Response `200 OK`:
    ```json
    {
      "items": [
        {
          "id": "cmt_01JX9AF6H8K0M2P4R6T8V0W2Y4",
          "project_id": "prj_01JX9AA1B2C3D4E5F6G7H8J9K0",
          "version_id": "ver_01JX9AD4F6H8K0M2P4R6T8V0W2",
          "version_num": 4,
          "page_path": "index.html",
          "author_name": "产品评审-林",
          "body": "优惠券入口建议上移到支付方式上方。",
          "anchor_x": 0.42,
          "anchor_y": 0.68,
          "resolved": false,
          "created_at": "2026-05-01T09:12:00Z"
        }
      ],
      "total": 1
    }
    ```
- `POST /api/v1/projects/{projectRef}/comments`（Viewer / Admin Session / `comment` Scope；带频率限制防刷）
  - Request:
    ```json
    {
      "version_num": 4,
      "page_path": "index.html",
      "author_name": "产品评审-林",
      "body": "优惠券入口建议上移到支付方式上方。",
      "anchor_x": 0.42,
      "anchor_y": 0.68
    }
    ```
  - 校验：`author_name` 长度 1~40 字符，`body` 长度 1~2,000 字符（纯文本存储，前端安全渲染防 XSS），`anchor_x`/`anchor_y` 若提供须位于 `[0.0, 1.0]`。
  - Response `201 Created`（返回创建的评论对象）。
- `PATCH /api/v1/projects/{projectRef}/comments/{commentId}`（Admin Session 或 `comment`/`publish` Scope）
  - Request：`{"resolved": true}` -> Response `200 OK`。
- `DELETE /api/v1/projects/{projectRef}/comments/{commentId}`（Admin Session 或 `admin` Scope）-> `204 No Content`。

---

### 4.9 本机守护进程 API 与热重载 SSE（仅 `devsite local`）

> 以下路由 **仅在 `devsite local` 进程中注册**，默认绑定 `127.0.0.1`，供本地预览壳、CLI、以及 AGY 插件（MCP Server / MCP App）调用。

- `GET /api/v1/local/projects` -> `200 OK`（返回 `~/.devsite/local.db` 中纳管的本地原型列表、预览 URL、监听状态与上次远端发布地址）。
- `POST /api/v1/local/projects`
  - Request：`{"dir_path": "D:/Prototypes/checkout-v2", "watch": true}`
  - 行为：自动执行原型类型嗅探并分配稳定 `local_id`，挂载目录监听器。
  - Response `201 Created`:
    ```json
    {
      "id": "loc_01JX9AG7J9L1N3P5R7T9V1X3Z5",
      "name": "checkout-v2",
      "dir_path": "D:/Prototypes/checkout-v2",
      "entry_path": "index.html",
      "source_type": "static_dir",
      "preview_url": "http://127.0.0.1:4173/preview/loc_01JX9AG7J9L1N3P5R7T9V1X3Z5/",
      "watching": true
    }
    ```
- `POST /api/v1/local/publish`（触发异步一键发布）
  - Request:
    ```json
    {
      "local_id": "loc_01JX9AG7J9L1N3P5R7T9V1X3Z5",
      "project_slug": "checkout-redesign",
      "label": "review-rc1",
      "changelog": "新增深色模式预览",
      "access_mode": "public",
      "ttl": "7d"
    }
    ```
  - Response `202 Accepted`:
    ```json
    {
      "job_id": "job_01JX9AH8K0M2P4R6T8V0W2Y4A6",
      "status": "queued",
      "events_url": "http://127.0.0.1:4173/api/v1/local/events?job_id=job_01JX9AH8K0M2P4R6T8V0W2Y4A6"
    }
    ```
- `GET /api/v1/local/jobs/{jobId}` -> `200 OK`（返回 `status: queued | running | succeeded | failed`、实时 `progress`、成功时的 `receipt` 或失败时的 `error`）。
- `GET /api/v1/local/events?project_id=...&job_id=...`（`Content-Type: text/event-stream; charset=utf-8`，`Cache-Control: no-cache`，`Connection: keep-alive`）
  - SSE 事件流格式示例：
    ```text
    id: 101
    event: connected
    data: {"daemon_version":"0.1.0","server_time":1777624200}

    id: 102
    event: reload
    data: {"project_id":"loc_01JX9AG7J9L1N3P5R7T9V1X3Z5","changed_files":["styles/main.css"],"css_only":true}

    id: 103
    event: publish_progress
    data: {"job_id":"job_01JX9AH8K0M2P4R6T8V0W2Y4A6","stage":"upload","completed":3,"total":5,"uploaded_bytes":92160,"total_bytes":188538}

    id: 104
    event: publish_done
    data: {"job_id":"job_01JX9AH8K0M2P4R6T8V0W2Y4A6","latest_url":"https://proto.example.com/s/checkout-redesign/","version_num":5}

    : heartbeat 1777624225
    ```

---

### 4.10 系统健康检查与存储 GC

- `GET /api/v1/healthz`（Public）-> `200 OK`（当 SQLite 不可用时返回 `503 Service Unavailable`）：
  ```json
  {
    "status": "ok",
    "mode": "serve",
    "version": "0.1.0",
    "uptime_seconds": 86412,
    "db": {
      "status": "ok",
      "journal_mode": "wal"
    },
    "storage": {
      "free_bytes": 42949672960
    }
  }
  ```
- `POST /api/v1/admin/gc`（Admin Session 或 `admin` Scope）
  - Request:
    ```json
    {
      "dry_run": true,
      "grace_period_seconds": 86400
    }
    ```
  - 说明：生产默认宽限期 `86400` 秒（24 小时，生产硬下限 `3600` 秒 = 1 小时；单元测试可按需缩短）。仅清理满足 `blobs.ref_count = 0` 且 `created_at < now - grace_period` 的记录与对应 CAS 文件（防止误删正在两阶段上传中的活跃 Session Blob），并扫描磁盘上无 SQLite 记录对应的孤儿临时/残留文件。
  - Response `200 OK`：返回 `storage.GCReport` JSON。
- `GET /api/v1/admin/audit-logs?target_type=project&target_id=&limit=50&offset=0`（Admin Session 或 `admin` Scope，供管理工作台设置页查看操作审计流水）
  - Response `200 OK`:
    ```json
    {
      "items": [
        {
          "id": "aud_01JX9AJ9L1N3P5R7T9V1X3Z5B7",
          "action": "version.publish",
          "actor": "token:dsk_7f9a2c",
          "target_type": "project",
          "target_id": "prj_01JX9AA1B2C3D4E5F6G7H8J9K0",
          "detail_json": "{\"version_num\":4,\"file_count\":2}",
          "created_at": "2026-05-01T08:30:00Z"
        }
      ],
      "total": 1,
      "limit": 50,
      "offset": 0
    }
    ```

---

## 5. 一键发布客户端状态机（`devsite publish`）

`internal/publisher` 封装完整的发布编排引擎，供 `devsite publish` CLI、`devsite local` 异步队列以及 `devsite mcp`（`devsite_publish` 工具）统一调用，保证不同入口行为 100% 一致。

### 5.1 状态机流转图

```mermaid
stateDiagram-v2
    [*] --> LoadConfig : "触发 publish(dir, opts)"
    LoadConfig --> ResolveAuth : "合并 .devsite.json 与 CLI 参数"
    ResolveAuth --> Failed : "未配置 Remote 或 Token 缺失"
    ResolveAuth --> OptionalBuild : "加载 ~/.devsite/credentials.json 或 DEVSITE_TOKEN"

    OptionalBuild --> DetectAndScan : "无 buildCmd 或 skipBuild=true"
    OptionalBuild --> DetectAndScan : "buildCmd 退出码为 0"
    OptionalBuild --> Failed : "buildCmd 执行失败"

    DetectAndScan --> PreflightCheck : "原型嗅探 + 过滤黑名单 + 并发 SHA-256"
    PreflightCheck --> Aborted : "存在 ERROR 级阻断项 (如缺入口/疑似密钥)"
    PreflightCheck --> RequestPlan : "预检通过 (保留 WARN 告警列表)"
    PreflightCheck --> FallbackArchive : "用户指定 --archive 强制单包模式"

    RequestPlan --> UploadBlobs : "missing_blobs 非空"
    RequestPlan --> CommitVersion : "missing_blobs 为空 (100% 增量命中)"
    RequestPlan --> Failed : "鉴权失败或配额超限"

    UploadBlobs --> RetryBackoff : "单 Blob 网络/5xx/429 瞬时失败"
    RetryBackoff --> UploadBlobs : "指数退避重试 (最多 4 次)"
    RetryBackoff --> Failed : "重试耗尽或收到不可重试 4xx"
    UploadBlobs --> CommitVersion : "全部 missing_blobs 上传成功"

    FallbackArchive --> WriteReceipt : "POST /publish/archive 返回 201"
    FallbackArchive --> Failed : "上传失败"

    CommitVersion --> RequestPlan : "410 Session 过期 (自动重建 Plan 续传一次)"
    CommitVersion --> WriteReceipt : "201 Created 生成不可变版本"
    CommitVersion --> Failed : "不可恢复错误"

    WriteReceipt --> Done : "输出分享链接回执 + 按需更新 .devsite.json (不含 Token)"
    Done --> [*]
    Aborted --> [*]
    Failed --> [*]
```

### 5.2 原型类型自动嗅探规则（`detector.go`）

当用户未显式指定 `--entry` 或 `.devsite.json` 未定义 `rootDir`/`entry` 时，按以下**严格优先级**自动识别：

| 优先级 | 识别条件 | 判定 `source_type` | 默认发布目录 `rootDir` | 默认入口 `entry_path` |
| :---: | :--- | :--- | :--- | :--- |
| 1 | 目标参数本身是一个 `.html` / `.htm` 文件，或目录内仅包含 1 个 HTML 文件且无构建工程特征 | `single_html` | 文件所在目录（若为单文件则仅打包该文件及同级引用的本地相对资源或该单文件） | 该 HTML 文件名（如 `index.html` 或 `demo.html`） |
| 2 | 目录内存在 `start.html` 且同时存在 `resources/scripts/axure/` 或 `data/document.js` | `axure` | 目标目录 | `start.html`（若存在 `index.html` 且用户指定则优先用户值） |
| 3 | 目录含 `package.json`（含 `vite`/`next`/`react-scripts`/`astro`）且已存在非空构建目录 `dist/`、`out/` 或 `build/`（且其内含 `index.html`）；或配置了 `buildCmd` | `spa_static` | 优先取 `.devsite.json` 的 `rootDir`，其次自动探测 `dist/` -> `out/` -> `build/` | `index.html` |
| 4 | 目录内存在 `index.html` 或至少一个 `.html` 文件 | `static_dir` | 目标目录 | `index.html`（无则取根目录字典序首个 `.html` 并记录 `WARN`） |
| 5 | 以上均不命中（无任何可渲染 HTML 文件） | — | — | 直接在 `PreflightCheck` 阻断，提示用户执行构建或通过 `--entry` 指定入口 |

### 5.3 默认敏感文件与无关目录黑名单过滤（`scanner.go`）

文件扫描器对每个相对路径（统一转为 `/` 分隔）应用**两层过滤机制**：

1. **强制安全黑名单（Hard Deny，防止敏感凭据随原型泄露至公网，与 AGY `pre-publish-guard` Hook 及服务端校验构成三层阻断）**：
   - 环境变量与密钥文件：`.env`、`.env.*`（不含 `.env.example`）、`*.pem`、`*.key`、`*.p12`、`*.pfx`、`*.jks`、`id_rsa`、`id_rsa.*`、`id_ed25519*`
   - DevSite 与版本控制私有文件：`credentials.json`、`.devsite.local.json`、`local.db`、`local.db-*`、`.git/**`、`.svn/**`、`.hg/**`
   - 行为：常规扫描自动跳过上述目录/文件并计入 `skipped_sensitive_count`；**若目标文件未被忽略规则排除且落入待上传清单（例如用户显式指定为入口、在 `.devsite.json`/`ignore` 中尝试使用 `!.env` 等否定规则强制包含、或单文件模式下直接指向敏感文件），扫描/预检阶段强制硬阻断并返回 `ERR_FORBIDDEN_FILE`**（服务端在 `/publish/plan` 与 `/publish/archive` 侧同步执行兜底校验并拒绝 `ERR_FORBIDDEN_FILE`）。
2. **默认无关产物忽略列表（Default Ignore，可通过 `.devsite.json` 的 `ignore` 追加，并自动叠加读取 `.devsiteignore`）**：
   - `node_modules/**`、`.pnpm-store/**`、`vendor/**`、`__pycache__/**`
   - `.DS_Store`、`Thumbs.db`、`desktop.ini`、`__MACOSX/**`
   - `.idea/**`、`.vscode/**`、`*.swp`、`*.log`、`*.tmp`、`.cache/**`
   - 符号链接保护：扫描阶段调用 `filepath.EvalSymlinks` 校验真实路径，任何指向项目根目录之外的符号链接均阻断/拒绝打包并上报 `ERR_SYMLINK_ESCAPE`（普通目录扫描可按配置跳过并记录 `WARN_SYMLINK_SKIPPED`，显式引用或归档解压遇到符号链接逃逸一律返回 `ERR_SYMLINK_ESCAPE` / `ERR_ARCHIVE_UNSAFE`）。

### 5.4 本地预检与分级告警（`preflight.go`）

在发起任何网络请求前，客户端执行离线静态预检，分为 **`ERROR`（阻断发布）** 与 **`WARN`（打印醒目提示但默认允许继续，支持 `--strict` 将警告升级为阻断）**：

| 检查项 | 级别 | 检查规则 | 原因与修复建议 |
| :--- | :---: | :--- | :--- |
| 入口文件存在性 | `ERROR` | 校验 `entry_path` 在扫描结果集中存在且非空 | 避免发布后访客打开 404 |
| 单文件与总体积硬上限 | `ERROR` / `WARN` | 单文件 > 20 MB `WARN`，> 50 MB `ERROR`；总大小 > 100 MB `WARN`，> 200 MB `ERROR`；文件数 > 3,000 `WARN`，> 5,000 `ERROR` | 提前暴露超限，避免上传半途被远端 `413` 拒绝 |
| 疑似明文密钥内容扫描 | `ERROR` | 对文本类文件（`.html`/`.js`/`.json`/`.css`，<= 2 MB）扫描高置信度密钥特征：`dsk_[a-f0-9]{24,}`、`-----BEGIN .* PRIVATE KEY-----`、`AKIA[0-9A-Z]{16}`、`ghp_[A-Za-z0-9]{36}` | 防止原型代码中硬编码 API Key 泄露到分享链接 |
| 绝对根路径资源引用 | `WARN` | 扫描 HTML/CSS 中的 `src="/..."`、`href="/..."`、`url(/...)`（排除 `//` 协议相对 URL 与 `#` 锚点） | 当远端运行在单域名回退沙箱路径 `/raw/<slug>/v/<ver>/` 时，绝对根路径会请求到站点根而 404；提示改用相对路径 `./`、`base: './'` 或在服务端启用子域名隔离模式 |
| 外部混合内容（HTTP） | `WARN` | 扫描 HTML 中明文 `http://` 外链脚本/样式（排除 `localhost` / `127.0.0.1`） | 远端 HTTPS 预览壳加载 HTTP 子资源会被浏览器 Mixed Content 拦截 |

### 5.5 断点续传、并发上传与重试退避（`uploader.go`）

1. **高并发本地哈希**：使用 `min(runtime.NumCPU(), 8)` 个 Worker 流式计算全量文件 SHA-256，大文件零整块内存拷贝。
2. **CAS 跨版本秒级增量**：`POST /api/v1/publish/plan` 提交全量清单后，远端比对 `blobs` 表，仅返回真正缺失的 `missing_blobs` 集合。通常修改单个页面样式或文案时，95% 以上静态资源直接命中复用。
3. **有界并发上传池**：默认 `Concurrency = 4`（CLI 可调 `--concurrency 1..8`），每个 Worker 从通道拉取缺失 Blob，通过 `PUT /api/v1/blobs/{sha256}` 流式上传并携带 `X-Upload-Session`。
4. **指数退避与分类重试**：
   - 可重试错误：网络超时/断连、`408`、`429`（优先遵循 `Retry-After`）、`500/502/503/504`、`422 ERR_BLOB_HASH_MISMATCH`。
   - 退避序列：`500ms -> 1s -> 2s -> 4s` 叠加 `±25%` 随机抖动（Jitter），单 Blob 最多重试 4 次。
   - 快速失败错误：`401`/`403`/`413`/`400` 立即取消 `context` 中止所有 Worker，避免无效重试。
5. **天然无状态断点续传**：每个已成功 `PUT` 的 Blob 已原子写入远端 CAS 与 `blobs` 表（`ref_count=0`，宽限期内不会被 GC 回收）。若中途断网或 `upload_session_id` 过期（`410`），重新触发 `plan` 时所有已上传成功的 Blob 自动从 `missing_blobs` 中消失，无需客户端在本地维护复杂的分片进度文件。

### 5.6 发布回执与 `.devsite.json` 安全读写规则

- **首次初始化回写**：若目标目录尚无 `.devsite.json` 且非 `--no-write-config`，发布成功后以原子写（`temp -> rename`）创建 `.devsite.json`，仅写入 `projectSlug`, `remote`, `rootDir`, `entry`, `defaultAccess`, `defaultTTL`。
- **绝对不写凭据**：`WorkspaceConfig` 结构体不包含任何 `Token` / `Password` 字段；若检测到已有 `.devsite.json` 中存在未知敏感键名（如 `token`, `apiKey`, `password`），客户端主动输出安全警告并提示立即清除且轮换 Token。
- **凭据读取优先级**：`DEVSITE_TOKEN` 环境变量 > `~/.devsite/credentials.json`（按 `remote` 名称/URL 匹配）> 提示执行 `devsite login`。
- **双模式回执输出**：默认输出简洁终端摘要（含最新分享链接、固定版本链接、增量复用率与预检告警）；传入 `--json` 时输出纯 `PublishReceipt` JSON 到 `stdout`（日志全走 `stderr`），供脚本或 `devsite mcp` 无损解析。

---

## 6. 本机守护进程（`devsite local`）架构设计

`devsite local` 是面向个人原型高频迭代设计的轻量常驻进程，提供**本地毫秒级热重载预览**、**本地原型库管理**与**一键异步发布**，并作为 AGY 插件在本地侧的协同运行时。

### 6.1 并发模型与 Goroutine 拓扑

```mermaid
flowchart LR
    SIG["Signal Context (SIGINT/SIGTERM)"]

    HTTP["HTTP Server (127.0.0.1:4173)"]
    SEC["Security Middleware (Host/Origin 防 DNS Rebinding)"]
    PREV["Preview Router (/preview/{localId}/...)"]
    INJ["LiveReload Injector (仅 locald 存在)"]
    API["Local API Router (/api/v1/local/*)"]

    WATCH["Watcher Manager (fsnotify + 150ms 防抖)"]
    SSE["SSE Broker (扇出 + 25s 心跳)"]
    QUEUE["Async Publish Queue (按 project 互斥)"]
    PUB["internal/publisher (远端推送)"]
    LDB["SQLite (~/.devsite/local.db)"]
    CRED["~/.devsite/credentials.json (只读 0600)"]

    SIG --> HTTP
    SIG --> WATCH
    SIG --> SSE
    SIG --> QUEUE

    HTTP --> SEC
    SEC --> PREV
    SEC --> API
    PREV --> INJ

    WATCH --> SSE
    API --> LDB
    API --> WATCH
    API --> SSE
    API --> QUEUE

    QUEUE --> PUB
    PUB --> CRED
    QUEUE --> SSE
    QUEUE --> LDB
```

**各并发组件职责与防泄漏设计：**
1. **统一生命周期根上下文**：`signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)` 驱动所有后台 Goroutine；收到退出信号后先停止接收新 HTTP 连接（`srv.Shutdown` 10 秒宽限），再依次关闭 `Watcher`、`SSE Broker`（关闭所有订阅通道解除长连接阻塞）、等待活跃发布任务刷盘并关闭 `local.db`。
2. **File Watcher Manager（`watcher.go`）**：
   - 基于 `fsnotify.NewWatcher()`，在注册项目时递归遍历添加非黑名单子目录（自动跳过 `.git`、`node_modules` 等，避免耗尽 Linux `fs.inotify.max_user_watches`）。
   - 监听到 `Create` 事件且为新目录时自动动态挂接监听；监听到 `Write`/`Create`/`Remove`/`Rename` 时进入项目级 **150ms 防抖定时器（Debounce）**，合并 IDE 一次保存产生的多次写/临时文件重命名事件，并收集窗口内去重后的变更文件列表。
   - 若窗口内全部变更为 `.css` 文件，标记 `css_only: true` 推送给 SSE Broker，使前端可无刷新替换样式表。
3. **SSE Broker（`sse.go`）**：
   - 使用 `sync.RWMutex` 管理订阅者映射 `map[subID]subscriber`，每个订阅者拥有容量为 `32` 的有界缓冲通道 `chan LocalEvent`。
   - **非阻塞扇出**：广播事件时采用 `select { case ch <- ev: default: }`，慢消费者丢弃旧事件而不阻塞 `Watcher` 或 `Publish Queue`。
   - 每 25 秒向活跃连接发送 SSE 注释帧 `: heartbeat <ts>\n\n`，及时感知断连客户端并清理订阅。
4. **Async Publish Queue（`queue.go`）**：
   - 接收 `/api/v1/local/publish` 提交的发布任务，按 `local_id` 维护项目级运行态集合：同一原型若已有进行中发布直接返 `409 ERR_LOCAL_PUBLISH_BUSY`，防止竞态写 `.devsite.json` 或错乱版本号。
   - 执行 `publisher.Publish` 时通过 `OnProgress` 回调将阶段进度实时广播至 SSE Broker，并在结束时将最新远端 URL 与版本号回写 `~/.devsite/local.db`。

### 6.2 端口分配、冲突回退与本地安全防御

1. **端口探测与服务发现**：
   - 默认监听 `127.0.0.1:4173`（支持 `--port` 指定）。
   - 若未显式锁定端口且 `4173` 已被占用，自动顺序探测 `4173..4183`（共 11 个端口）；若全被占用则回退到操作系统分配随机空闲端口 `127.0.0.1:0`。
   - 绑定成功后立即将运行元数据原子写入 `~/.devsite/locald.lock`：
     ```json
     {
       "pid": 28412,
       "addr": "127.0.0.1:4173",
       "base_url": "http://127.0.0.1:4173",
       "version": "0.1.0",
       "started_at": "2026-05-01T08:00:00Z"
     }
     ```
   - `devsite mcp` 和 `devsite local status` 通过读取 `locald.lock` 并探活 `/api/v1/healthz` 自动发现运行中的守护进程，避免重复拉起多实例。
2. **默认仅绑定回环地址**：
   - 默认硬绑定 `127.0.0.1`，绝不监听 `0.0.0.0`。仅当用户显式传 `--lan` 时才放开局域网预览，且此时 **仅暴露只读 `/preview/*` 路由**，`/api/v1/local/*` 控制接口依然拒绝非回环来源。
3. **防 DNS Rebinding 与跨站请求伪造（`security.go`）**：
   - **`Host` Header 严格校验**：在最外层中间件校验 `r.Host` 必须严格匹配 `127.0.0.1:<port>`、`localhost:<port>` 或 `[::1]:<port>`（不含任意第三方域名），阻断恶意网页利用 DNS Rebinding 将 `evil.com` 解析到 `127.0.0.1` 进而调用 `/api/v1/local/publish` 的攻击链。
   - **`Origin` / `Sec-Fetch-Site` 校验**：
     - 对所有 `/api/v1/local/*` 路由，绝不返回 `Access-Control-Allow-Origin: *`。
     - 若请求携带 `Origin` 头（浏览器发起），其值必须严格等于当前守护进程监听的本机 Origin（`http://127.0.0.1:<port>` 或 `http://localhost:<port>`），否则直接 `403 ERR_FORBIDDEN`。
     - 无 `Origin` 头的非浏览器请求（如 `devsite mcp`、`curl`）通过 `Host` 白名单后允许访问。
   - **路径穿越防护**：本地预览读取文件前统一通过 `internal/pkg/safepath.ResolveUnderRoot(projectRoot, reqRelPath)` 解析真实路径（含 `filepath.EvalSymlinks`），确保最终物理路径严格位于原型根目录之下。

### 6.3 热重载注入机制与严格环境边界

> **架构红线**：热重载注入逻辑 **仅存在于 `internal/locald/preview.go`**，只在 `devsite local` 模式下对本地开发预览生效。远端托管服务 `devsite serve`（`internal/server` 与 `internal/viewer`）**严禁注入任何热重载脚本**，确保生产分享页面纯净、零额外网络请求、不破坏严格 CSP 策略。

**本地热重载注入实现细节：**
1. **触发条件**：仅当 `devsite local` 服务 `/preview/{localId}/...` 路由、HTTP 方法为 `GET`、上游静态文件响应状态码为 `200 OK`、且响应 `Content-Type` 以 `text/html` 开头时触发。
2. **禁止压缩干扰**：本地静态预览对 HTML 响应显式关闭 `gzip` 压缩（本机回环带宽极高），避免解压再重压开销。
3. **安全 HTML 注入**：
   - 将受控大小内（<= 10 MB）的 HTML 响应读入缓冲，使用大小写不敏感匹配定位最后一个 `</body>` 标签并在其之前插入极简内联脚本（无外部 JS 依赖）；若文档无 `</body>`（片段原型），则追加至文末。
   - 同步重新计算并设置 `Content-Length`（或删除 `Content-Length` 交由 `net/http` 自动 Chunked 编码），同时附加 `Cache-Control: no-store` 避免浏览器强缓存旧原型。
4. **注入脚本行为（< 1 KB）**：
   - 建立 `new EventSource("/api/v1/local/events?project=" + encodeURIComponent(localId))` 连接。
   - 收到 `reload` 事件时：若 `payload.css_only === true`，遍历文档 `<link rel="stylesheet">` 通过附加 `?_devsite_ts=<now>` 无刷新重载样式；否则执行 `window.location.reload()`。
   - 守护进程重启断线时采用指数退避自动重连，重连成功后自动刷新一次确保画面同步。

### 6.4 本地数据持久化（`~/.devsite/`）与进程生命周期

| 本地路径 | 权限要求 | 维护者 | 职责与安全约束 |
| :--- | :---: | :--- | :--- |
| `~/.devsite/credentials.json` | `0600`（Unix）/ 当前用户私有目录 ACL（Windows） | `devsite login` / `devsite remote` 写；`locald` / `publish` / `mcp` 只读 | 存储远端站点地址与 `dsk_` Token；启动时校验权限过宽（如 `0644`）并输出安全告警，日志中经 `redact` 脱敏 |
| `~/.devsite/local.db` | `0600` | `devsite local`（SQLite WAL 模式） | 存储 `local_projects`（本机纳管原型目录、嗅探元数据、关联 `project_slug`）与 `local_publish_history`（近期发布回执缓存，供本地面板与 AGY MCP 快速读取） |
| `~/.devsite/cache/` | `0700` | `devsite publish` / `locald` | 可选本地文件哈希缓存（按 `mtime + size` 加速大型原型二次扫描），随时可清空重建 |
| `~/.devsite/locald.lock` | `0600` | `devsite local` | 记录运行中守护进程 PID、监听地址与版本号；启动时先探活已有实例防双开，异常退出残留的僵死锁文件自动覆盖接管 |
| `${PLUGIN_DATA}`（AGY 插件侧） | 插件沙箱私有 | AGY `devsite` 插件 | 仅存插件 UI 偏好与非敏感状态缓存；远端鉴权复用 `~/.devsite/credentials.json` 或受控凭据通道，绝不向模型上下文或日志回显明文 Token |

**`devsite local` 生命周期状态流转：**
- **启动阶段**：初始化 `~/.devsite/` 目录（0700） -> 校验 `locald.lock`（若已有健康实例则打印其 URL 并退出码 `0` 复用）-> 打开 `local.db` 并执行幂等迁移 -> 探测可用端口并绑定 `127.0.0.1` -> 写 `locald.lock` -> 恢复已标记 `watching=true` 的本地原型监听器 -> 输出就绪面板（含本地管理台与预览地址）。
- **运行阶段**：响应热重载预览、本地 API、SSE 推送与 `devsite mcp` 协同调用；定期清理已完成超 1 小时的内存 Job 状态（持久化结果保留在 `local.db`）。
- **优雅停机阶段**：捕获 `SIGINT`/`SIGTERM` -> 删除 `locald.lock` -> 优雅排空 HTTP 请求并关闭 SSE 长连接 -> 停止 `fsnotify` 监听器与可选 `TunnelProvider` -> 等待当前正在提交的发布任务完成或安全取消 -> 执行 SQLite `PRAGMA wal_checkpoint(TRUNCATE)` 并关闭数据库连接。
