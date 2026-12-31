# DevSite

**DevSite** 是一个单二进制、自托管的产品原型托管、侧栏实时预览与一键发布平台（Go 1.26 / `CGO_ENABLED=0`，内嵌 SQLite WAL、CAS 去重存储、Web UI 与 Antigravity 原生 MCP App 插件）。

它把「本地设计好 HTML 原型」到「生成可分享的在线审阅链接」之间的一切路径选择、CLI 命令和 Slug 命名摩擦全部隐藏起来：在 Antigravity (AGY) 侧边栏直接预览自动发现的原型，首次输入服务端地址与管理员密码即可一键发布为无冲突随机短码站点，后续修改原地更新。

## 核心特性

### 1. Antigravity (AGY) 原生侧栏预览插件（v1.1.0）
- **零路径自动发现**：自动扫描工作区内的 HTML 原型目录（`index.html` / `index.htm` / Axure `start.html`）与独立 `.html` 文件，基于 `<title>` 或目录名展示友好标题，也支持通过 `devsite_open_panel` 传入指定目录或单文件聚焦。
- **侧栏实时预览与热刷新**：在 `aux_pane` 容器内通过本地内嵌 `127.0.0.1` 预览服务实时渲染原型，未连接远端服务端也能立即预览，本地改动自动热刷新。
- **插件内直连服务端（零 CLI）**：点击「发布为站点」时在轻量浮层内输入服务端地址与管理员密码，后端自动登录并签发专用 `dsk_*` API Token，以 `0600` 权限持久化至 `~/.devsite/credentials.json`（同时折叠提供手动粘贴 `dsk_*` Token 入口）。
- **一键发布与原地更新**：首次发布自动分配 8 位无冲突随机短码链接（如 `/s/k8m2x9q4`），后续改动原地点击「更新站点」发布新版本，始终复用同一链接。
- **轻浮层全周期管理（无独立管理页）**：预览工具栏浮层内直接完成链接复制与离线二维码分享、口令/有效期保护、历史版本预览与一键回滚、访客定点批注查看/处理（可一键回传 AI 修改）以及站点下线删除（内联二次确认）。

### 2. 单二进制自托管服务端（`devsite serve`）
- **两阶段 CAS 内容寻址上传**：按文件 SHA-256 增量去重秒传，同时支持 `--archive` 单 ZIP 包上传。
- **内置管理与审阅界面**：
  - `/admin/`：项目、版本、Token、分享与站点管理控制台。
  - `/s/<slug>/` & `/l/<slug>/`：访客审阅壳，支持版本切换、定点批注、口令/分享 Token 访问门禁。
  - `/api/v1/`：完整的登录、Token、发布、项目、版本、分享与批注 REST API。
- **隔离与穿透能力**：支持可选通配符子域名沙箱（`DEVSITE_PREVIEW_DOMAIN`）与临时公网隧道（`--tunnel cloudflared|tailscale`）。

### 3. 默认安全机制
- **敏感文件与逃逸拦截**：发布扫描器与 `PreToolUse` Hook 双重阻断 `.env`、`.env.*`、`.git/`、`node_modules/`、`*.pem`、`*.key`、`id_rsa*`、本地数据库文件及指向目录外的逃逸软链接。
- **零凭据泄密红线**：`dsk_*` Token 与管理员密码绝不写入 `.devsite.json`、`${PLUGIN_DATA}/state.json` 或暴露给 AI 上下文与日志输出（日志自动脱敏）。

## 快速开始

### 1) Linux 服务器部署

在本地使用打包脚本生成静态 Linux 发行包（`amd64` + `arm64`，`CGO_ENABLED=0`）：

```powershell
pwsh -File scripts/package-linux.ps1 -Version 1.1.0
```

产物位于 `dist/linux/`，包含 `devsite_1.1.0_linux_amd64.tar.gz`、`devsite_1.1.0_linux_arm64.tar.gz`、`devsite_linux_<arch>` 与 `checksums.txt`。

上传至 Linux 服务器后启动：

```bash
tar -xzf devsite_1.1.0_linux_amd64.tar.gz
cd devsite-linux-amd64
cp devsite.env.example devsite.env
vi devsite.env
./start.sh
```

常用环境变量说明（详见 [deploy/linux/devsite.env.example](deploy/linux/devsite.env.example)）：

| 变量 | 说明 |
| :--- | :--- |
| `DEVSITE_LISTEN` | 监听地址，默认 `0.0.0.0:8080` |
| `DEVSITE_PUBLIC_URL` | 对外访问基址（用于拼接分享链接，HTTPS 代理后填写 `https://...`） |
| `DEVSITE_ADMIN_PASSWORD` | 管理员密码（未设置时 `start.sh` 会在首次启动日志中自动生成并打印） |
| `DEVSITE_ALLOW_INSECURE_COOKIE` | 纯 HTTP 部署时设为 `true`（HTTPS 反向代理场景务必设为 `false`） |
| `DEVSITE_PREVIEW_DOMAIN` | 可选通配符预览子域名（如 `preview.example.com`），启用严格子域名沙箱隔离 |
| `DEVSITE_ALLOW_FRAME_EMBED` | 生产环境保持 `false` 防点击劫持 |

停止与升级：

```bash
./stop.sh            # 优雅停止（超时可加 --force）
# 升级：./stop.sh -> 解压覆盖 devsite（保留 devsite.env 与 ./data/）-> ./start.sh
```

### 2) 安装 Antigravity (AGY) 原生插件

先完成构建，再执行内置安装命令（默认安装至 `~/.gemini/config/plugins/devsite`）：

```powershell
# Windows
.\bin\devsite.exe plugin install

# macOS / Linux
./bin/devsite plugin install
```

校验插件包合规性：

```bash
agy plugin validate ~/.gemini/config/plugins/devsite --strict --json
```

刷新 Antigravity 中的 `devsite_devsite` MCP 服务（或重启 IDE）后，直接对 AI 说「**打开 DevSite 预览面板**」即可在右侧侧边栏实时预览并发布当前工作区的原型。

### 3) 本地源码构建与 CLI 使用

**前置依赖**：
- **Go 1.26+**（必须）
- **Node.js / npm**（仅修改 `web/` 前端时需要；只改 Go 代码可直接复用仓库内已构建的 `web/*/dist/` 静态产物）

```bash
# 重新构建管理端、审阅壳与 MCP App 面板前端
make web

# 构建 bin/devsite 与 plugins/devsite/bin/devsite
make build
```

常用 CLI 示例：

```bash
# 启动本地服务端（HTTP 开发模式）
./bin/devsite serve \
  --listen localhost:18888 \
  --public-url http://localhost:18888 \
  --data-dir ./data \
  --admin-password change-me \
  --allow-insecure-cookie

# 启动本地热重载预览守护进程（默认 127.0.0.1:4173）
./bin/devsite local --port 4173 --register ./docs/prototypes

# 配置远端 Token（通过 stdin 避免明文进入 Shell 历史）
echo "$DEVSITE_TOKEN" | ./bin/devsite login --remote https://proto.example.com --token-stdin

# 预扫描 / 发布本地原型目录
./bin/devsite publish ./my-proto --dry-run
./bin/devsite publish ./my-proto --access password --password your-pass --ttl 7d
```

## CLI 子命令总览

| 命令 | 说明 |
| :--- | :--- |
| `devsite serve` | 启动自托管服务端（`/api/v1/`、`/admin/`、`/s/`、`/l/`、`/raw/`），支持 `--tunnel cloudflared\|tailscale` |
| `devsite local` | 启动本地热重载原型预览守护进程（默认 `127.0.0.1:4173`） |
| `devsite publish [dir]` | 扫描并发布本地原型目录（默认两阶段 CAS，支持 `--archive`、`--dry-run`、`--json`、`--strict`） |
| `devsite login` | 配置并验证远端 DevSite 凭据（写入 `~/.devsite/credentials.json`） |
| `devsite remote` | 管理已配置的多个远端服务端别名（如 `devsite remote list`） |
| `devsite mcp` | 以 Stdio JSON-RPC 2.0 + SEP-1865 MCP App 协议运行 AGY 插件服务端 |
| `devsite hook` | 处理 AGY 生命周期 Hook（`session-start` / `pre-publish-guard`） |
| `devsite plugin` | 安装或严格校验 AGY 原生插件包（`install` / `validate`） |
| `devsite version` | 输出构建版本、Commit 与编译时间 |

## 目录结构

```text
cmd/devsite/        # CLI 入口与各子命令实现（serve/local/publish/login/remote/mcp/hook/plugin）
internal/
  auth/             # 鉴权、会话与 Token
  config/           # 服务端 / 本地 / 凭据 / 工作区配置
  domain/           # 领域模型与错误码
  locald/           # 本地热重载预览守护进程与文件监听
  mcpserver/        # MCP Server、原型自动发现、内嵌预览 HTTP 服务与工具处理器
  pkg/              # 安全路径、日志脱敏、ID 生成等公共工具
  publisher/        # 客户端 API、原型扫描、预检与两阶段 CAS 上传引擎
  server/           # HTTP 服务端与 /api/v1/ 路由处理器
  storage/          # CAS 对象存储实现
  store/            # SQLite WAL 存储与内嵌迁移
  tunnel/           # cloudflared / tailscale 临时隧道封装
  version/          # 构建版本信息注入
  viewer/           # /s/、/l/、/raw/ 审阅壳与沙箱响应头
web/
  admin/            # /admin/ 管理控制台源码与构建产物
  viewer/           # /s/ 访客审阅壳源码与构建产物
  mcp-app/          # AGY 侧栏预览面板（单文件 dist/panel.html）
plugins/devsite/    # AGY 原生插件清单、hooks.json、rules/AGENTS.md、skills/
deploy/linux/       # Linux 部署模板（start.sh / stop.sh / devsite.env.example / README.txt）
scripts/            # 打包脚本（package-linux.ps1 / mktargz / package-agy-plugin.*）
tests/e2e/          # Go 端到端测试与 Chrome CDP 真实浏览器 E2E 脚本
docs/               # 架构、API、UI、插件设计与测试文档
```

## 测试与校验

```bash
# 静态检查
CGO_ENABLED=0 go vet ./...

# 单元测试
CGO_ENABLED=0 go test -count=1 ./...

# Go 端到端测试（包含 agy plugin validate）
CGO_ENABLED=0 go test -count=1 -v ./tests/e2e/...

# 真实 Chrome 浏览器端到端测试
node tests/e2e/browser_e2e.mjs

# 严格校验仓库内插件目录
agy plugin validate plugins/devsite --strict --json
```

## 文档导航

- [PRODUCT.md](PRODUCT.md) — 产品定位、设计原则与核心约束
- [deploy/linux/README.txt](deploy/linux/README.txt) — Linux 部署包说明
- [docs/00-overview.md](docs/00-overview.md) — 项目总览
- [docs/01-architecture-and-storage.md](docs/01-architecture-and-storage.md) — 架构与 SQLite/CAS 存储设计
- [docs/02-go-engineering-and-api.md](docs/02-go-engineering-and-api.md) — Go 工程规范与 REST API
- [docs/03-web-ui-and-preview.md](docs/03-web-ui-and-preview.md) — 管理端、审阅壳与预览机制
- [docs/04-agy-plugin-design.md](docs/04-agy-plugin-design.md) — Antigravity 原生插件设计
- [docs/05-roadmap-and-testing.md](docs/05-roadmap-and-testing.md) — 路线图与测试方案
