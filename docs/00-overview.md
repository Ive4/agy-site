# 00 - DevSite 产品总览、全景架构与核心决策 (ADR)

> **文档定位**：本篇为 DevSite 设计文档全集的总纲，定义产品定位、核心用户旅程、设计原则与边界、系统全景架构、关键架构决策（ADR）以及其余各专项设计文档的索引契约。

---

## 1. 产品背景与核心目标

### 1.1 背景痛点

在个人开发者、独立产品经理及 AI 辅助编程（如 Antigravity / AGY）高频生成交互原型的日常工作流中，从「本地做出可交互的 HTML/前端原型」到「发给同事、客户或评审方在线查看并收集意见」，往往存在明显的最后一公里摩擦：

1. **交付方式原始**：打包 ZIP 通过聊天工具发送，接收方解压后常因 `file://` 协议跨域、相对路径失效或缺乏静态服务器而无法正常交互。
2. **发布链路过重**：自建静态托管或配置对象存储 + CDN + 域名 + 鉴权流程繁琐，难以匹配原型阶段「几分钟迭代一版」的高频节奏。
3. **缺乏版本与权限治理**：覆盖部署导致历史版本丢失，难以回溯对比；敏感业务原型缺乏口令保护、过期自动失效与独立分享链吊销能力。
4. **与 AI IDE 割裂**：在 Antigravity 中完成原型设计与修改后，仍需切出终端手动构建、压缩、上传并复制链接，打断创作心流。

### 1.2 核心目标

**DevSite** 是一个面向个人高效使用的 **轻量本机优先（Local-First）原型预览与一键远端发布系统**，以统一 Go 单二进制为核心，并深度提供 Antigravity (AGY) 原生插件：

- **一键发布，秒级可达**：在本地原型目录执行 `devsite publish` 或在 AGY 对话/侧边栏中触发，自动嗅探原型结构、过滤敏感文件、增量去重上传，即时返回可分享 URL。
- **开箱即用的版本与访问治理**：每次发布自动沉淀不可变版本快照，支持版本切换、一键回滚、公开/口令/独立分享 Token 访问控制与过期时间（TTL）。
- **零侵入的访客预览体验**：提供可收起悬浮预览壳（视口切换、版本对比、二维码分享、定点批注评论），在不修改原型 DOM 的前提下提供专业演示体验。
- **极简部署与本机优先**：单二进制 `devsite` 无外部数据库依赖（内置纯 Go SQLite + 本地 CAS 存储 + 嵌入式 Web UI），既可在个人电脑运行本地预览守护进程，也可一条命令部署至轻量 VPS，并预留无公网服务器时的隧道扩展能力。
- **原生融入 AGY 工作流**：通过 Go Stdio MCP Server、MCP App 侧边栏面板、Skills、Rules 与 Hooks，让 AI 助手安全、受控地协助完成原型预检、发布、访问策略调整与反馈读取。

---

## 2. 用户核心旅程

DevSite 围绕原型从诞生到评审迭代的 5 个核心阶段形成闭环：**本地设计 → 本地预览 → 一键发布 → 远端查看与反馈 → 版本迭代与回滚**。

```mermaid
flowchart LR
    A["1. 本地设计 (HTML/Axure/AI 生成)"] --> B["2. 本地预览 (devsite local 热重载)"]
    B --> C{"自检通过?"}
    C -- "继续修改" --> A
    C -- "确认发布" --> D["3. 一键发布 (devsite publish / AGY devsite_publish)"]
    D --> E["增量计划与安全过滤 (.env/.git 拦截)"]
    E --> F["远端 CAS 落盘与生成版本快照"]
    F --> G["4. 远端查看与反馈 (/s/slug/ 访客预览壳)"]
    G --> H["口令验证 / 视口切换 / 定点批注"]
    H --> I{"需要迭代或回退?"}
    I -- "修改原型" --> A
    I -- "版本回滚" --> J["5. 一键回滚 (devsite_rollback / Admin UI)"]
    J --> G
```

### 各阶段关键动作与产物

| 阶段 | 主要入口 | 核心系统动作 | 关键输出 / 产物 |
| :--- | :--- | :--- | :--- |
| **1. 本地设计** | 编辑器 / Antigravity 对话 | 生成或编辑单页 HTML、多页静态目录、Axure 导出或前端构建产物，维护 `.devsite.json` | 原型目录与可入 Git 的 `.devsite.json` |
| **2. 本地预览** | `devsite local` / AGY `devsite_local_preview` | 绑定 `127.0.0.1` 启动轻量静态服务，通过 `fsnotify` + SSE 实现自动刷新 | `http://127.0.0.1:<port>/...` 本地实时预览地址 |
| **3. 一键发布** | `devsite publish [dir]` / AGY `devsite_publish` / Web 拖拽 | 可选执行 `buildCmd` → 黑名单过滤敏感文件 → 计算 SHA-256 → 两阶段增量上传 Missing Blobs → 原子提交新版本 | 分享链接 `https://<host>/s/<slug>/`、版本链接 `/s/<slug>/v/<ver>/`、可选短链 `/l/<shareToken>` |
| **4. 远端查看与反馈** | 访客浏览器 | 访问预览壳；受保护项目校验口令并签发短期受限 Cookie；在安全沙箱 iframe 中渲染原型；访客在透明覆盖层留下定点批注 | 在线交互演示 + `comments` 表结构化反馈记录 |
| **5. 版本迭代与回滚** | AGY 侧边栏 (`ui://devsite/panel.html`) / `/admin/` / CLI | 查看评论、修改原型并发布 `v(N+1)`，或将 `active_version_id` 一键切回历史版本、调整口令/有效期、吊销泄露的分享链接 | 新版本上线或零停机回滚、审计日志留痕 |

---

## 3. 设计原则与明确的非目标（Non-Goals）

### 3.1 设计原则

1. **轻量本机优先，零外部重组件（Local-First & Zero-Bloat）**
   单个静态编译 Go 二进制同时覆盖本地预览、CLI 发布、远端托管与 MCP 服务；元数据仅依赖嵌入式 SQLite，静态资源直接落盘 CAS，不强制引入 PostgreSQL、Redis、Kafka 或 S3。
2. **安全默认与最小权限（Secure by Default）**
   静态原型视为不可信前端代码，与管理后台 `/admin/` 及 `/api/v1/` 强制隔离；默认黑名单自动拦截 `.env`、私钥与 `.git`；凭据隔离存于 `~/.devsite/credentials.json`（`0600`）或 `${PLUGIN_DATA}`，严禁写入 `.devsite.json`、日志或 AI 对话上下文。
3. **增量寻址与不可变版本（Immutable Versions over CAS）**
   文件内容以 SHA-256 去重存储，版本元数据不可变；重复发布仅传输变更文件，既极大加快二次发布速度，也让历史回滚成为零拷贝指针切换。
4. **零侵入渲染契约（Non-Intrusive Preview）**
   远端 `devsite serve` 绝不篡改或向用户原型的 HTML 注入带权限的业务脚本；工具栏与批注层完全外置于父页面 Viewer Shell，确保原型表现与独立打开一致且无安全逃逸面。
5. **渐进增强，零配置起步（Progressive Enhancement）**
   单域名单端口即可跑通完整功能（`/s/` + `/raw/` 无 `allow-same-origin` 沙箱）；有通配符域名条件时开启子域名隔离获得更高兼容性与隔离强度；无公网服务器时可通过隧道扩展临时分享。
6. **AI 原生协作（AGY-Native）**
   CLI 与 AGY 插件共享同一套领域逻辑与凭据体系，通过 Eager/Lazy/App-only 三层 MCP 工具分层与 `ui://devsite/panel.html` 侧边栏，最小化上下文 token 占用并提供直观可控的人机协同操作。

### 3.2 明确的非目标（Non-Goals）

为防止架构膨胀与范围蔓延，DevSite **明确不做**以下事项：

- **不做在线可视化原型编辑器**：不替代 Figma、Axure 或代码编辑器，只聚焦原型产出后的预览、发布、版本管理与评审反馈。
- **不做重型多租户 SaaS / 企业级权限平台**：默认面向个人或极小团队单管理员模型，不内置复杂组织树、RBAC 矩阵、计费系统或 SAML/OIDC 企业联合登录（远期多用户能力列为 Phase 3 可选扩展）。
- **不运行服务端动态代码**：不托管 Node.js/Python/Go 后端服务、Serverless 函数或数据库，仅托管纯静态原型资产（HTML/CSS/JS/字体/图片/JSON 等）。
- **不替代生产级 Web 托管与 CI/CD 平台**：不以高并发商用站点 CDN 分发为目标，不做复杂的构建流水线编排（仅支持 `.devsite.json` 中可选的单条本地 `buildCmd`）。
- **不在原型页面内注入追踪 SDK 或重型协作脚本**：不做跨浏览器 DOM 同步批注或录制回放，保持原型运行环境纯净。

---

## 4. 系统全景架构

```mermaid
flowchart TB
    subgraph LocalEnv["本机工作环境 (Local Machine)"]
        WS["原型工作区 (HTML/JS/CSS + .devsite.json)"]
        Creds["本地状态 (~/.devsite/credentials.json + local.db + cache/)"]
        PluginData["插件数据 (${PLUGIN_DATA})"]

        subgraph AGY["Antigravity IDE (AGY)"]
            Agent["AGY Agent (Skills + Rules + Hooks)"]
            MCPApp["MCP App 面板 (ui://devsite/panel.html)"]
        end

        subgraph DevSiteBin["devsite Go 单二进制 (本地模式)"]
            MCP["devsite mcp (Stdio MCP Server)"]
            LocalD["devsite local (127.0.0.1 热重载守护进程)"]
            PubCLI["devsite publish / login / remote"]
        end

        Tunnel["可选隧道适配器 (Cloudflare Tunnel / Tailscale Funnel)"]
    end

    subgraph RemoteEnv["远端轻量服务器 (Remote Host / Docker / VPS)"]
        Proxy["反向代理与 HTTPS (Caddy AutoTLS / Nginx)"]

        subgraph ServeBin["devsite serve (远端托管模式)"]
            API["HTTP API (/api/v1/)"]
            AdminUI["嵌入式管理台 (/admin/)"]
            Viewer["访客预览壳 (/s/slug/ & /l/token)"]
            Sandbox["安全沙箱静态源 (*.preview-domain 或 /raw/)"]
        end

        SQLite["SQLite WAL 数据库 (8 张核心表)"]
        CAS["CAS 不可变对象目录 (blobs/ab/cd/sha256)"]
    end

    Visitor["访客浏览器 (评审者 / 客户)"]

    WS --> LocalD
    WS --> PubCLI
    WS --> MCP
    Creds --- PubCLI
    Creds --- LocalD
    Creds --- MCP
    PluginData --- MCP

    Agent -- "Stdio JSON-RPC" --> MCP
    MCPApp -- "App-only Tools" --> MCP
    MCP -- "HTTP /api/v1/" --> Proxy
    PubCLI -- "HTTPS Bearer dsk_*" --> Proxy
    LocalD -- "一键推送 /api/v1/" --> Proxy

    Proxy --> API
    Proxy --> AdminUI
    Proxy --> Viewer
    Proxy --> Sandbox

    API --> SQLite
    API --> CAS
    AdminUI --> API
    Viewer --> SQLite
    Sandbox --> CAS

    Visitor -- "HTTPS 查看预览与批注" --> Proxy
    LocalD -. "无公网服务器临时只读分享" .-> Tunnel
    Tunnel -. "HTTPS 临时公网入口" .-> Visitor
```

### 4.1 共享架构契约速查表

全套 6 篇设计文档严格对齐以下统一契约：

| 维度 | 统一契约定义 |
| :--- | :--- |
| **Go Module 与二进制** | `github.com/devsite/devsite`；单一可执行文件 `devsite` |
| **核心子命令** | `devsite serve`（远端服务）、`devsite local`（本机守护进程）、`devsite publish [dir]`（一键发布）、`devsite login` / `devsite remote`（远端与 Token 配置）、`devsite mcp`（AGY Stdio MCP Server）、`devsite hook`（AGY Hooks 处理器） |
| **工作区配置文件** | `.devsite.json`（可入 Git，严禁存密钥）：`projectSlug`, `remote`, `rootDir`, `entry`（默认 `index.html`）, `buildCmd`, `ignore`, `defaultAccess`（`public` \| `password` \| `token`）, `defaultTTL`（如 `"7d"` / `"never"`） |
| **本地凭据与数据目录** | CLI/本机守护进程：`~/.devsite/`（`credentials.json` 权限 `0600`、`local.db`、`cache/`）；AGY 插件：`${PLUGIN_DATA}` |
| **访客预览路由** | 最新版 `https://<host>/s/<slug>/`；指定版本 `https://<host>/s/<slug>/v/<version>/`；独立分享短链 `https://<host>/l/<shareToken>` |
| **原型安全沙箱源** | 推荐子域名模式 `https://<slug>--v<ver>.<preview-domain>/...`；单域名默认回退 `/raw/<slug>/v/<ver>/...` + iframe `sandbox="allow-scripts allow-forms allow-downloads"`（不赋予 `allow-same-origin`）+ 严格 CSP |
| **管理台与 API** | 管理工作台 `https://<host>/admin/`（根路径 `/` 未登录展示极简落地/登录页，已登录跳 `/admin/`）；API 前缀 `/api/v1/` |
| **鉴权机制** | CLI / MCP：`Authorization: Bearer dsk_<token>`；Admin Web UI：`HttpOnly; SameSite=Lax` Session Cookie；受保护原型：口令校验后签发作用域受限的短期 Signed Cookie / Access Token |
| **SQLite 核心表（8 张）** | `projects`, `versions`, `blobs`, `version_files`, `share_links`, `comments`, `api_tokens`, `audit_logs` |
| **AGY 插件标识** | 目录 `~/.gemini/config/plugins/devsite/`；`plugin.json` `name: "devsite"`；`mcp_config.json` server key `"devsite"`（运行时命名空间 `devsite_devsite`） |
| **AGY MCP Tools（11 个）** | Eager（4）：`devsite_publish`, `devsite_list`, `devsite_get_info`, `devsite_open_panel`；Lazy（5）：`devsite_update_access`, `devsite_rollback`, `devsite_delete`, `devsite_local_preview`, `devsite_list_comments`；App-only（2）：`devsite_app_state`, `devsite_app_action` |
| **AGY MCP App** | 资源 `ui://devsite/panel.html`，MIME `text/html;profile=mcp-app`，入口点支持 `aux_pane` 与 `global` |

---

## 5. 核心架构决策记录（ADR）

### ADR-001：采用 Go 单二进制多子命令架构

- **状态**：已采纳
- **背景**：系统需要覆盖远端托管服务、本机预览守护进程、命令行发布工具与 AGY 插件 MCP Server 四种运行形态。若拆分为多个语言栈（例如 Node.js 插件 + Go/Python 后端），将带来多套环境依赖、发布逻辑双写以及跨平台分发难题。
- **决策**：全栈统一采用 Go（`github.com/devsite/devsite`），利用 `embed.FS` 将极简 Web UI 与 MCP App 单文件 HTML 内嵌进同一个二进制 `devsite`，通过子命令（`serve` / `local` / `publish` / `login` / `remote` / `mcp` / `hook`）切换角色。
- **权衡与缓解**：
  - *优势*：零运行时依赖，单文件复制即部署；客户端发布逻辑在 CLI、本机面板与 AGY MCP Server 之间 100% 复用代码；冷启动毫秒级，适合 Stdio MCP 与短生命周期 Hook。
  - *权衡*：二进制体积会包含前端静态资源与纯 Go SQLite，预计在 15–25 MiB 左右。通过裁剪前端体积（无重型框架依赖）与 Go 编译参数 `-ldflags="-s -w"` 控制分发大小。

### ADR-002：采用无 CGO 纯 Go SQLite（`modernc.org/sqlite`）+ WAL 模式

- **状态**：已采纳
- **背景**：个人轻量工具的跨平台构建（Windows amd64/arm64、macOS arm64/amd64、Linux amd64/arm64）如果依赖 `mattn/go-sqlite3`，将强依赖系统 C 编译器与跨平台交叉编译工具链，严重抬高构建与 AGY 插件分发门槛。
- **决策**：统一采用纯 Go 实现的 `modernc.org/sqlite`，全程 `CGO_ENABLED=0` 静态编译；服务端与本机端均开启 `PRAGMA journal_mode=WAL`、`PRAGMA foreign_keys=ON`、`PRAGMA busy_timeout=5000`、`PRAGMA synchronous=NORMAL`。
- **权衡与缓解**：
  - *优势*：真正实现任意宿主机一键全平台交叉编译，Docker 运行时可使用极简 `distroless/static` 镜像；单文件数据库备份极简。
  - *权衡*：`modernc.org/sqlite` 单核极限吞吐略低于 C 版 SQLite，但原型托管属于读多写少、低并发负载，完全绰绰有余。通过 Go 侧写连接池串行化（`SetMaxOpenConns(1)`）避免并发写锁竞争。

### ADR-003：基于 SHA-256 的内容寻址存储（CAS）与两阶段增量发布

- **状态**：已采纳
- **背景**：产品原型迭代频率高，每次往往只改 1–2 个 HTML/CSS/JS 文件，而字体、图标、第三方库及大体积图片保持不变。若每次发布都打包全量 ZIP 上传并解压存副本，会导致带宽浪费、发布迟缓与磁盘线性膨胀。
- **决策**：静态资产按内容 SHA-256 哈希落盘为不可变对象（`blobs/<h[0:2]>/<h[2:4]>/<sha256>`）；客户端发布采用两阶段协议：`POST /api/v1/publish/plan` 提交文件清单与哈希 → 仅上传缺失的 Missing Blobs (`PUT /api/v1/blobs/{sha256}`) → `POST /api/v1/publish/commit` 原子创建版本并递增引用计数。同时保留单包 ZIP 端点 `/api/v1/publish/archive` 供 Web 端拖拽上传补充。
- **权衡与缓解**：
  - *优势*：二次发布秒级完成，跨版本/跨项目相同静态依赖自动去重，历史版本回滚仅为修改 `projects.active_version_id` 指针，零磁盘拷贝。
  - *权衡*：引入孤儿对象回收复杂度。通过「引用计数 + 定时 Mark-and-Sweep 校验 + 24 小时安全宽限期」消除并发上传与 GC 之间的竞态删除风险（详见 [01-architecture-and-storage.md](./01-architecture-and-storage.md)）。

### ADR-004：本机优先 + 远端轻量自托管双模式，兼顾隧道扩展

- **状态**：已采纳
- **背景**：用户在原型设计阶段需要零延迟的本地热重载预览，评审阶段则需要稳定可访问的远端公网 URL；部分个人用户暂无固定公网 VPS，但仍希望临时向他人展示本地原型。
- **决策**：架构明确区分 `devsite local`（绑定 `127.0.0.1`，本地热重载、维护 `~/.devsite/local.db` 与一键推送）与 `devsite serve`（公网托管、持久化多版本与访客评论）；同时抽象 `TunnelProvider` 接口，允许通过外部 `cloudflared` 或 `tailscale funnel` 将本机只读预览临时暴露至公网。
- **权衡与缓解**：
  - *优势*：覆盖「纯本地开发 → 临时跨网演示 → 长期自托管站点」全生命周期，无需切换工具。
  - *权衡*：需清晰界定双模式安全边界——热重载脚本注入仅允许出现在 `devsite local`，隧道模式默认严禁暴露 `/admin/` 管理路由。

### ADR-005：静态原型托管采用双层安全隔离（子域名优先，单域名无 `allow-same-origin` 降级）

- **状态**：已采纳
- **背景**：原型中可能包含任意第三方脚本、未清洗的演示数据甚至恶意 XSS 代码。如果原型与 `/admin/` 管理后台同源运行，恶意脚本可直接读取管理态状态或冒充管理员调用 `/api/v1/` 删除/篡改所有项目。
- **决策**：
  1. **推荐生产模式（子域名隔离）**：为每个项目版本分配独立源 `https://<slug>--v<ver>.<preview-domain>/`，天然依赖浏览器同源策略（SOP）隔离管理后台 Cookie 与其他原型存储。
  2. **默认轻量模式（零 DNS 单域名沙箱）**：静态文件挂载于 `/raw/<slug>/v/<ver>/...`，由 Viewer Shell 通过 `<iframe sandbox="allow-scripts allow-forms allow-downloads">` 加载，**严格禁止添加 `allow-same-origin`**，强制 iframe 落入不透明源（opaque origin `null`），配合严格 CSP 与 `X-Content-Type-Options: nosniff` 阻断同源 Cookie 窃取与 API 越权。
- **权衡与缓解**：
  - *优势*：零配置单域名即可保证核心安全底线；配置通配符域名后即可无缝解锁 `localStorage`/相对根路径等完整 SPA 能力。
  - *权衡*：单域名无 `allow-same-origin` 模式下，原型内无法使用 `localStorage` 且父页面无法直接读取 iframe 内滚动位置。我们在 Viewer Shell 中提供优雅降级（批注坐标基于视口覆盖层记录，并提示按需开启子域名模式）。

### ADR-006：AGY 原生插件采用 Stdio Go MCP Server + MCP App + Skills/Rules/Hooks 协同架构

- **状态**：已采纳
- **背景**：仅提供裸 MCP 工具难以兼顾「低上下文开销」「可视化版本/链接管理」与「发布前防泄密强约束」。
- **决策**：在 `~/.gemini/config/plugins/devsite/` 构建完整的 Antigravity 原生插件：
  - **MCP Server (`devsite mcp`)**：按 Eager（4 个高频）/ Lazy（5 个低频）/ App-only（2 个面板专用）分层暴露 11 个工具，降低 LLM 提示词负担。
  - **MCP App (`ui://devsite/panel.html`)**：单文件内联 HTML 渲染于侧边栏（`aux_pane`）与全局视图（`global`），提供项目列表、版本切换、一键发布与内嵌预览入口。
  - **Skills + Rules + Hooks**：通过 `skills/devsite-publish/SKILL.md` 固化发布检查流、`rules/AGENTS.md` 约束安全准则、`hooks.json` 在发布前进行确定性敏感文件拦截。
- **权衡与缓解**：
  - *优势*：兼顾对话式自然触发、可视化直觉操作与确定性安全护栏。
  - *权衡*：需严格遵循 AGY 插件规范（`plugin.json` 字段白名单、Hook camelCase protojson、Token 严禁进入工具返回值），相关验证清单统一沉淀于 [04-agy-plugin-design.md](./04-agy-plugin-design.md) 与 [05-roadmap-and-testing.md](./05-roadmap-and-testing.md)。

---

## 6. 全套设计文档导航索引

| 序号 | 文档 | 核心主题 | 关键内容摘要 |
| :---: | :--- | :--- | :--- |
| **00** | [00-overview.md](./00-overview.md)（本文） | 产品总览、全景架构与 ADR | 产品目标、用户旅程、非目标、全景架构图、共享契约速查、6 项核心 ADR |
| **01** | [01-architecture-and-storage.md](./01-architecture-and-storage.md) | 运行架构、CAS 存储、安全隔离与部署 | `local`/`serve` 双模式、CAS 两阶段提交与 GC、子域名/单域名沙箱安全、8 张 SQLite 完整 DDL 与迁移、Systemd/Docker/Caddy 部署与隧道扩展 |
| **02** | [02-go-engineering-and-api.md](./02-go-engineering-and-api.md) | Go 工程结构、核心接口与 HTTP/SSE API | 代码目录与依赖选型、领域接口定义、`/api/v1/` 完整端点与错误码、一键发布客户端状态机、`devsite local` 守护进程与热重载实现 |
| **03** | [03-web-ui-and-preview.md](./03-web-ui-and-preview.md) | 嵌入式 Web UI 与访客预览壳设计 | 零外部依赖前端架构、暗亮双主题 Token、Viewer Shell 悬浮栏与定点批注、Admin Dashboard、Local Mode 面板与交互时序 |
| **04** | [04-agy-plugin-design.md](./04-agy-plugin-design.md) | Antigravity (AGY) 原生插件设计 | 插件目录与跨平台启动策略、`plugin.json`/`mcp_config.json`、11 个 MCP 工具完整 Schema、MCP App `ui://devsite/panel.html`、Skills/Rules/Hooks 完整规范 |
| **05** | [05-roadmap-and-testing.md](./05-roadmap-and-testing.md) | 实施路线图、测试矩阵与发布流水线 | MVP / V1 / V2 分阶段计划、单测/集成测/安全专项测试矩阵、AGY 插件合规验证清单、GoReleaser 跨平台构建与发版流程 |
