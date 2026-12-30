# 01 - 双模式运行架构、CAS 存储、安全隔离、SQLite DDL 与部署方案

> **文档定位**：本文详述 DevSite 的运行时双模式拓扑、内容寻址存储（CAS）与垃圾回收机制、静态原型安全沙箱隔离体系、SQLite 规范化 DDL 与迁移策略、零依赖部署方案以及无公网服务器时的隧道扩展接口。

---

## 1. 双模式运行架构（`devsite local` vs `devsite serve`）

DevSite 使用同一个 `devsite` Go 二进制支撑「本机轻量守护进程」与「远端托管服务端」两种运行模式。二者共享核心静态打包、嗅探、CAS 哈希与配置解析模块，但在网络暴露面、数据职责与安全策略上严格区分。

### 1.1 职责划分对比矩阵

| 维度 | 本机守护进程 (`devsite local`) | 远端托管服务端 (`devsite serve`) |
| :--- | :--- | :--- |
| **核心定位** | 个人本地原型热重载预览、工作区索引与一键发布控制器 | 面向公网或内网的稳定原型托管站点、版本仓库与访客评审平台 |
| **默认监听地址** | 仅监听 `127.0.0.1:<port>`（默认 `4173`，冲突自动顺延），严禁默认绑定 `0.0.0.0` | 可配置监听地址（如 `:8080` 或反向代理后 `127.0.0.1:8080`），生产通过 HTTPS 对外服务 |
| **元数据数据库** | `~/.devsite/local.db`（本地工作区列表、发布历史缓存、远端绑定状态） | `<data-dir>/devsite.db`（完整 8 张规范核心表，WAL 模式） |
| **静态文件来源** | 直接读取本地项目目录（实时文件变更监听） | 读取本地不可变 CAS 目录 `<data-dir>/blobs/` |
| **HTML 热重载注入** | **允许**：仅在本地预览路由对 HTML 注入最小化 SSE 自动刷新脚本 | **严禁**：绝对不对任何托管原型 HTML 注入脚本 |
| **鉴权与安全** | 本地环回绑定 + `Host`/`Origin` 校验防 DNS Rebinding；读取 `~/.devsite/credentials.json` 推送远端 | Admin Session Cookie（`HttpOnly; SameSite=Lax`）+ CLI/MCP Bearer Token (`dsk_*`) + 访客口令 Signed Cookie |
| **访客评论与分享链** | 不承载远端持久化访客评论（可拉取远端评论列表查看） | 完整提供 `/s/<slug>/`、`/l/<shareToken>`、定点批注 `comments` 与审计日志 |
| **存储 GC** | 仅按需清理 `~/.devsite/cache/` 临时构建缓存 | 定期/手动执行 CAS Mark-and-Sweep + 宽限期孤儿块回收 |

### 1.2 进程通信拓扑与数据流

```mermaid
flowchart LR
    subgraph LocalNode["本机节点 (Local Workstation)"]
        Workspace["项目目录 + .devsite.json"]
        CredFile["~/.devsite/credentials.json (0600)"]
        LocalDB["~/.devsite/local.db"]
        LocalSrv["devsite local (127.0.0.1:4173)"]
        CLI["devsite publish / login / remote"]
        MCP["devsite mcp (Stdio)"]
        AGY["Antigravity IDE + MCP App"]
    end

    subgraph RemoteNode["远端托管节点 (devsite serve)"]
        HTTPS["Caddy / Reverse Proxy (TLS)"]
        APISrv["HTTP API (/api/v1/)"]
        WebShell["Admin UI (/admin/) + Viewer (/s/, /l/)"]
        RawHost["沙箱静态源 (*.preview-domain / /raw/)"]
        ServerDB["SQLite WAL (devsite.db)"]
        BlobDir["CAS Storage (blobs/ab/cd/sha256)"]
    end

    Workspace --> LocalSrv
    Workspace --> CLI
    Workspace --> MCP
    LocalDB --- LocalSrv
    LocalDB --- MCP
    CredFile --- LocalSrv
    CredFile --- CLI
    CredFile --- MCP

    AGY -- "Stdio JSON-RPC" --> MCP
    MCP -. "本地控制可选转发" .-> LocalSrv

    LocalSrv -- "HTTPS Bearer dsk_*" --> HTTPS
    CLI -- "HTTPS Bearer dsk_*" --> HTTPS
    MCP -- "HTTPS Bearer dsk_*" --> HTTPS

    HTTPS --> APISrv
    HTTPS --> WebShell
    HTTPS --> RawHost

    APISrv --> ServerDB
    APISrv --> BlobDir
    WebShell --> ServerDB
    RawHost --> BlobDir
```

### 1.3 本地配置、凭据与插件数据边界

为杜绝密钥误提交 Git 或泄露至 AI 上下文，本地文件职责严格切分如下：

1. **项目根目录 `.devsite.json`**（可安全提交 Git，**严禁存放任何 Token 或密码**）：
   ```json
   {
     "projectSlug": "checkout-redesign",
     "remote": "https://proto.example.com",
     "rootDir": "./dist",
     "entry": "index.html",
     "buildCmd": "npm run build",
     "ignore": [".env*", ".git/**", "node_modules/**", "*.map"],
     "defaultAccess": "password",
     "defaultTTL": "7d"
   }
   ```
2. **本机用户数据目录 `~/.devsite/`**：
   - `credentials.json`：按远端 URL 索引保存 `dsk_<token>`，POSIX 文件权限强制 `0600`（Windows 限制为当前用户 ACL），严禁打印至标准输出或日志。
   - `local.db`：记录本地已注册的原型项目路径、最近一次本地预览端口与最近一次发布回执缓存。
   - `cache/`：本地临时打包/哈希缓存（基于 `mtime + size` 加速二次扫描）。
3. **AGY 插件持久化目录 `${PLUGIN_DATA}`**：
   - 存放插件面板偏好、最近项目状态缓存与安全凭据引用；优先复用 `~/.devsite/credentials.json` 或受控读取，严禁向 LLM 工具响应、审计轨迹或 stderr 回显明文 Token。

---

## 2. 增量内容寻址存储（CAS）设计

### 2.1 物理存储目录布局

服务端数据目录 `<data-dir>` 采用两级十六进制前缀分片，避免单目录文件数量过多导致文件系统 inode 检索退化：

```text
<data-dir>/
├── devsite.db                 # SQLite 主库 (WAL 模式)
├── devsite.db-wal             # WAL 日志
├── devsite.db-shm             # WAL 共享内存索引
├── backups/                   # Schema 升级前自动快照
│   └── devsite-v0001-20261230.db
├── tmp/                       # 流式上传临时文件 (*.part，原子落盘前暂存)
│   └── up_01JXYZ9A2B.part
└── blobs/                     # 不可变内容寻址对象池
    ├── 2c/
    │   └── f2/
    │       └── 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824
    └── e3/
        └── b0/
            └── e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855
```

**原子写入保证（Crash-Safe Put）**：
1. 接收 `PUT /api/v1/blobs/{sha256}` 请求体时，边读取边写入 `tmp/<upload_id>.part` 并同步计算实际 SHA-256 与字节数。
2. 流结束后校验 `actual_sha256 == path_sha256`（不匹配直接删除 `.part` 并返回 `400`），且校验单文件大小未超阈值（默认 `50 MiB`）。
3. 对临时文件执行 `Sync()` 刷盘，随后调用 `os.Rename(tmpPath, finalBlobPath)` 原子切换至 `blobs/<h[0:2]>/<h[2:4]>/<sha256>`（若目标已存在则幂等成功并删除临时文件）。
4. 在 `blobs` 表执行 `INSERT OR IGNORE INTO blobs (...) VALUES (..., ref_count = 0, ...)`。

`blobs.storage_key` 字段统一存储相对键（例如 `blobs/2c/f2/2cf24d...`），为未来 Phase 3 可选扩展 S3 / Cloudflare R2 对象存储预留无缝兼容层。

### 2.2 两阶段增量发布协议（Plan → Upload → Commit）

```mermaid
sequenceDiagram
    participant Client as "发布客户端 (CLI / MCP / Local)"
    participant API as "devsite serve (/api/v1/)"
    participant DB as "SQLite (WAL)"
    participant CAS as "CAS Blob Store"

    Client->>Client: "扫描目录 + 黑名单过滤 + 计算全量文件 SHA-256"
    Client->>API: "POST /api/v1/publish/plan (project_slug, files[{rel_path, sha256, size_bytes, content_type}])"
    API->>DB: "批量查询 blobs 表中已存在的 sha256 并创建上传会话"
    DB-->>API: "返回 existing_sha256 集合"
    API-->>Client: "200 OK (upload_session_id, missing_blobs[], reused_blobs[])"

    loop "并发上传缺失对象 (Worker Pool = 4, 指数退避重试)"
        Client->>API: "PUT /api/v1/blobs/{sha256} (Content-Type + 原始字节流)"
        API->>CAS: "写入 tmp/*.part -> 校验 SHA-256 -> fsync -> 原子 rename"
        API->>DB: "INSERT OR IGNORE blobs (ref_count = 0)"
        API-->>Client: "201 Created / 200 OK"
    end

    Client->>API: "POST /api/v1/publish/commit (upload_session_id, entry_path, manifest_sha256, changelog, access...)"
    API->>DB: "BEGIN IMMEDIATE 事务"
    API->>DB: "按 upload_session_id 取出文件清单并校验所有 sha256 均存在于 blobs 表"
    API->>DB: "若项目不存在则创建 projects 记录; 分配递增 version_num"
    API->>DB: "插入 versions 与 version_files; 对去重后 sha256 执行 blobs.ref_count += 1"
    API->>DB: "更新 projects.active_version_id 与 updated_at; 写入 audit_logs"
    API->>DB: "COMMIT"
    API-->>Client: "201 Created (version_num, preview_url, version_url, share_url)"
```

> **重要细节**：单次 `commit` 中，即使同一版本内有多个路径指向同一个 `sha256`（例如重复图标），`blobs.ref_count` 既可以按 `version_files` 行数计数（每行 `+1`），也可按 `(version_id, sha256)` 计数。为保持与 `COUNT(*)` 校准公式绝对简单一致，**DevSite 规定 `blobs.ref_count` 严格等于 `version_files` 表中引用该 `sha256` 的总行数**。

### 2.3 Canonical `manifest_sha256` 计算规范

为保证 Windows、macOS、Linux 对同一套原型文件算出完全一致的 `manifest_sha256`（用于版本指纹比对、跳过无变更发布以及防篡改审计），制定如下规范：

1. 将每个文件的相对路径转换为 POSIX 斜杠 `/`、去除前导 `./` 与尾部 `/`，执行 UTF-8 规范化校验（拒绝包含 `..`、控制字符或反斜杠的非法路径）。
2. 将所有文件条目按 `rel_path` 的 **UTF-8 原始字节字典序（升序）** 排序。
3. 逐行拼接规范清单文本（无 BOM、强制 `\n` 换行）：
   ```text
   <rel_path>\t<lowercase_hex_sha256>\t<size_bytes_decimal>\n
   ```
   示例：
   ```text
   assets/app.js	9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08	18432
   index.html	2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824	4210
   ```
4. 对完整清单字节流计算 SHA-256，输出 64 位小写十六进制字符串作为 `versions.manifest_sha256`。
5. 服务端在 `commit` 时必须根据 `upload_session_id` 关联的文件清单独立重算 `manifest_sha256`，若客户端传入该字段且与服务端计算结果不一致，则拒绝提交并返回错误。

### 2.4 引用计数维护与安全垃圾回收（GC）

#### 为什么不能在 `ref_count == 0` 时立即删文件？

在高并发或慢速网络上传场景下，存在两个经典竞态风险：
1. **未提交上传态**：客户端 A 执行完 `PUT /api/v1/blobs/{h}`（此时 `ref_count = 0`），正在上传其余文件尚未 `commit`；若此时 GC 清理 `ref_count = 0` 的对象，将导致 A 提交失败。
2. **复用即将删除态**：客户端 B 执行 `plan` 得知服务端已有对象 `h`（跳过上传）；在 B `commit` 之前，管理员恰好删除了唯一引用 `h` 的旧版本使 `ref_count` 降为 0；若立即删盘，B 提交时 `h` 已物理丢失。

#### Mark-and-Sweep + 宽限期（Grace Period）两阶段 GC 机制

DevSite 默认每日低峰执行一次后台 GC（亦支持管理员在 `/admin/` 设置页手动触发），流程如下：

1. **宽限期保护（Grace Period）**：
   - 默认宽限期 `DEVSITE_GC_GRACE_PERIOD = 24h`（允许配置，最低下限 `1h`）。
   - 仅当某个 blob 的 `ref_count = 0` 且其创建/失联时间早于 `now - grace_period` 时，才具备回收资格。
   - 当版本被删除导致某些 blob 的 `ref_count` 降为 `0` 时，更新该 blob 的保留时间戳（或在内存中/GC 标记阶段确认其最后取消引用时间已过宽限期；简便可靠做法：在 `plan` 命中 `ref_count = 0` 的既有 blob 时，顺手将其 `created_at` 刷新为当前时间，相当于自动续租一个宽限期）。
2. **Phase 1：引用计数全量校准（Mark & Reconcile）**：
   在单个事务中以 `version_files` 为唯一事实源校验并修正可能因异常崩溃产生的计数漂移：
   ```sql
   UPDATE blobs
   SET ref_count = (
       SELECT COUNT(*) FROM version_files vf WHERE vf.sha256 = blobs.sha256
   )
   WHERE ref_count != (
       SELECT COUNT(*) FROM version_files vf WHERE vf.sha256 = blobs.sha256
   );
   ```
3. **Phase 2：条件删除记录并安全删盘（Sweep）**：
   - 查询候选集：`SELECT sha256, storage_key FROM blobs WHERE ref_count = 0 AND created_at < ? LIMIT 500`。
   - 对每个候选对象，在独立短事务中执行条件删除：
     ```sql
     DELETE FROM blobs WHERE sha256 = ? AND ref_count = 0 AND created_at < ?;
     ```
   - **仅当 `RowsAffected == 1` 时**，才调用 `os.Remove(blobPath)` 删除物理文件（先删 DB 行且带 `ref_count = 0` 守卫，彻底消除并发 `commit` 刚将其 `ref_count` 改为 `1` 的 TOCTOU 竞态）。
   - 同步清理 `tmp/` 目录中 `mtime` 超过 `grace_period` 的废弃 `.part` 文件，并记录一条 `audit_logs`（释放文件数与字节数）。

---

## 3. 静态原型托管安全隔离设计

### 3.1 威胁模型

产品原型来源广泛（Axure 导出、开源模板、AI 生成代码、外部合作方提交），在服务端视角下**所有原型文件均视为不可信（Untrusted）内容**。必须防御以下核心攻击面：

- **同源会话窃取（XSS → Admin Takeover）**：原型内 JS 若与 `/admin/` 或 `/api/v1/` 同源，可直接窃取管理权限、创建永久 API Token 或删库。
- **跨原型存储污染**：A 项目的原型脚本读取或篡改 B 项目的 `localStorage`、`sessionStorage`、`IndexedDB` 或 Service Worker。
- **路径穿越与 Zip-Slip**：利用 `../../etc/passwd`、反斜杠、URL 双重编码或软链接逃逸出沙箱目录。
- **MIME 嗅探与恶意矢量图**：伪装成图片的 `.html`/`.svg` 被浏览器嗅探为可执行脚本。
- **资源耗尽与 Zip Bomb**：恶意压缩包解压膨胀耗尽磁盘/内存。

### 3.2 双模式隔离架构对比

```mermaid
flowchart TB
    subgraph AdminOrigin["主站点源 (https://proto.example.com)"]
        Admin["管理工作台 (/admin/) + Session Cookie"]
        API["管理接口 (/api/v1/)"]
        Shell["访客预览壳 (/s/slug/ & /l/token)"]
    end

    subgraph IsoModeA["模式 A: 子域名隔离模式 (生产推荐)"]
        SubA["独立子域源 (https://slug--v3.preview.example.com/)"]
        ProtoA["原型内容 (独立 Cookie/Storage 边界, 支持 SPA 与 localStorage)"]
    end

    subgraph IsoModeB["模式 B: 单域名轻量沙箱模式 (默认零 DNS 配置)"]
        RawB["沙箱路由 (/raw/slug/v/3/...)"]
        FrameB["iframe sandbox=allow-scripts allow-forms allow-downloads (无 allow-same-origin)"]
        Opaque["强制不透明源 (Origin = null, 无法读取主站 Cookie 与 DOM)"]
    end

    Shell -- "启用预览通配域名时" --> SubA
    SubA --> ProtoA
    Shell -- "默认单域名模式" --> FrameB
    FrameB --> RawB
    RawB --> Opaque

    Opaque -. "浏览器同源策略强制阻断" .-> Admin
    SubA -. "跨站源隔离阻断 Cookie 共享" .-> Admin
```

| 对比维度 | 子域名隔离模式（生产推荐） | 单域名轻量沙箱模式（默认零配置） |
| :--- | :--- | :--- |
| **原型加载 URL** | `https://<slug>--v<ver>.<preview-domain>/...` | `https://<host>/raw/<slug>/v/<ver>/...` |
| **域名与证书要求** | 需要独立预览根域（推荐与主站不同注册域名，或严格隔离 Cookie 域）+ 通配符 DNS & TLS 证书 | **零额外要求**：仅需单个域名甚至裸 IP/端口即可开箱运行 |
| **iframe `sandbox` 属性** | `sandbox="allow-scripts allow-forms allow-downloads allow-same-origin allow-popups"`（因已跨源，可安全开放 `allow-same-origin`） | `sandbox="allow-scripts allow-forms allow-downloads"`（**严禁**赋予 `allow-same-origin`，严禁 `allow-top-navigation`） |
| **浏览器源隔离原理** | 独立 Origin（`<slug>--v<ver>.<preview-domain>`），天然无法访问主站 `HostOnly` Cookie | iframe 强制落入不透明源 `null`，即便 URL 位于同一主机下，也无法读取主站 Cookie、DOM 或发起同源凭证请求 |
| **原型内 Web API 兼容性** | 完整支持 `localStorage`、`IndexedDB`、History API 绝对路径 `/assets/...` | 受 `null` 源限制，`localStorage`/`sessionStorage` 不可用，建议使用相对路径引用资产 |
| **受保护原型鉴权传递** | 访问 `/s/<slug>/` 校验口令后，签发一次性短期作用域 Token 换取子域限定路径 Cookie | 通过签名 URL 参数或短效路径限定访问令牌校验 `/raw/<slug>/v/<ver>/`，且不复用 `/admin/` Cookie |
| **主站 Cookie 防护要点** | Admin Session Cookie **禁止设置 `Domain=` 属性**（强制 Host-Only Cookie，仅发往主域名，绝不泄露到子域名） | Admin Session Cookie 限定 `HttpOnly; SameSite=Lax; Path=/` 并在服务端对 `/raw/` 路由忽略且拒绝携带管理态鉴权逻辑 |

### 3.3 强制 HTTP 安全响应头规范

#### 1. 静态原型资产响应头（`/raw/...` 与子域名源）

| 响应头 | 推荐值 | 防护目的 |
| :--- | :--- | :--- |
| `Content-Security-Policy` | 默认严格策略：`default-src 'self' data: blob:; script-src 'self' 'unsafe-inline' 'unsafe-eval' blob:; style-src 'self' 'unsafe-inline' data:; img-src 'self' data: blob: https:; font-src 'self' data: https:; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors https://<host>;`（注：可按项目需要配置允许外链 CDN 的宽松开关，但 **`object-src 'none'` 与 `frame-ancestors` 永远强制**） | 限制原型外联数据渗出、禁止 Flash/Plugin、限制仅允许被本站点预览壳嵌入 |
| `X-Content-Type-Options` | `nosniff` | 彻底禁止浏览器 MIME 嗅探，防止伪装图片/文本被当成 JS/HTML 执行 |
| `Referrer-Policy` | `no-referrer` | 防止原型加载外部图片/字体时泄露包含 `shareToken` 或内部 `slug` 的完整 URL |
| `Cross-Origin-Resource-Policy` | `same-origin`（子域名模式下对父壳配置为 `cross-origin` 或由 `frame-ancestors` 控制） | 阻止第三方恶意站点盗链内网/受保护原型资产 |
| `Cache-Control` | 入口 `.html`：`private, no-cache`（受保护）或 `public, max-age=60`；带版本不可变静态资产（JS/CSS/图/字体）：`public, max-age=31536000, immutable`（受保护项目改为 `private, max-age=3600`） | 兼顾内容寻址高速缓存与撤销权限后快速失效 |
| `Content-Disposition` | 在主站非沙箱域若直接下载源文件，强制 `attachment`；对未知危险后缀（如 `.exe`/`.swf`）强制 `attachment` | 防止高危附件直接内联渲染 |

#### 2. 管理台 `/admin/` 与 API `/api/v1/` 响应头

- `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; object-src 'none'; frame-ancestors 'none'; base-uri 'self'`
- `X-Frame-Options: DENY`
- `X-Content-Type-Options: nosniff`
- `Referrer-Policy: strict-origin-when-cross-origin`
- Admin Session Cookie：`Set-Cookie: devsite_session=<opaque>; Path=/; HttpOnly; SameSite=Lax; Secure`（仅在 HTTPS 时附加 `Secure`，**绝不设置 `Domain` 属性**）

### 3.4 MIME 判定、路径穿越与 Zip-Slip 防护清单

1. **安全 MIME 判定**：
   - 服务端忽略客户端上传时声明的不可信 `Content-Type`，统一基于扩展名安全映射表确定 MIME（如 `.html` → `text/html; charset=utf-8`，`.js`/`.mjs` → `application/javascript; charset=utf-8`，`.css` → `text/css; charset=utf-8`，`.svg` → `image/svg+xml`），未知扩展名回退为 `application/octet-stream`。
   - 对独立访问的 `.svg`（若作为顶级文档打开而非 `<img>`）仍受严格沙箱源与 `Content-Security-Policy` 约束，阻断内嵌 `<script>` 越权。
2. **路径规范化与路径穿越防护**：
   - 发布阶段校验所有 `rel_path`：禁止以 `/` 或 `\` 开头、禁止包含 `\`、禁止包含空字节 `\x00`、禁止路径段中出现 `.` 或 `..`、禁止绝对驱动器前缀（如 `C:`）。
   - 扫描本地目录时，**默认拒绝跟随符号链接（Symlink）**，防止通过指向 `/etc/passwd` 或 `~/.ssh/` 的软链接将宿主机敏感文件打包发布。
   - HTTP 静态文件读取不直接拼接磁盘文件路径，而是用清洗后的 `rel_path` 查询 SQLite `version_files(version_id, rel_path)` 拿到已校验的 64 位十六进制 `sha256`，再按 `blobs/<h[0:2]>/<h[2:4]>/<h>` 读取对象，**从架构根源上彻底免疫 HTTP 路径穿越**。
3. **Zip-Slip 与 Zip Bomb 防护**（针对 `/api/v1/publish/archive` 单包上传）：
   - 逐个读取 ZIP 条目时校验条目名不含 `..`、非绝对路径、跳过符号链接 (`ModeSymlink`) 与特殊设备文件。
   - 强制流式限额：压缩包体积上限 `100 MiB`、解压后总文件数上限 `5,000`、单文件解压上限 `50 MiB`、解压总字节数上限 `200 MiB`、压缩比异常检测（如单文件解压超过 `10 MiB` 且压缩比 > `100:1` 立即熔断中止）。
4. **严禁向不可信原型 HTML 注入带权限脚本**：
   - 远端 `devsite serve` **严格禁止**解析修改用户 HTML 或注入任何 JS 片段（包括批注脚本、悬浮工具条或鉴权脚本）。
   - 预览壳控制栏、视口缩放器与定点批注全部运行在父窗口 Viewer Shell 及其独立透明覆盖层中，彻底杜绝原型脚本反向污染特权注入脚本的可能。

---

## 4. 完整 SQLite 数据库设计（DDL & 迁移机制）

### 4.1 SQLite 连接与 `PRAGMA` 初始化规范

无论是远端 `devsite.db` 还是本机 `local.db`，数据库连接打开时必须强制执行以下初始化语句（推荐通过 DSN 参数或连接池 `OnConnect` 钩子保证每条连接生效）：

```sql
PRAGMA foreign_keys = ON;
PRAGMA journal_mode = WAL;
PRAGMA busy_timeout = 5000;
PRAGMA synchronous = NORMAL;
PRAGMA temp_store = MEMORY;
PRAGMA cache_size = -16000;
```

**Go 并发访问约定**：
- 在 `modernc.org/sqlite` + WAL 模式下，Go `database/sql` 建议区分「单写连接池（`MaxOpenConns(1)`）」与「并发读连接池（`MaxOpenConns(min(4, NumCPU))`）」，或统一写事务入口并使用 `BEGIN IMMEDIATE`，避免多写并发触发 `SQLITE_BUSY` 锁升级失败。
- 所有时间字段统一使用 **RFC 3339 / ISO-8601 UTC 字符串**（例如 `2026-12-30T08:30:00Z`），支持字典序精确比较与跨时区一致性。
- 所有业务主键 `id` 采用时间有序的随机标识符（如 ULID / 带前缀随机 ID `prj_...`, `ver_...`, `lnk_...`, `cmt_...`, `tok_...`, `aud_...`），避免自增整数暴露业务总量。

### 4.2 实体关系图（ER Diagram）

```mermaid
erDiagram
    projects ||--o{ versions : "owns (project_id)"
    projects |o--o| versions : "active_version (active_version_id)"
    versions ||--o{ version_files : "contains (version_id)"
    blobs ||--o{ version_files : "referenced_by (sha256)"
    projects ||--o{ share_links : "has (project_id)"
    versions |o--o{ share_links : "pins (version_id)"
    projects ||--o{ comments : "receives (project_id)"
    versions ||--o{ comments : "attached_to (version_id)"

    projects {
        TEXT id PK
        TEXT slug UK
        TEXT name
        TEXT description
        TEXT active_version_id FK
        TEXT access_mode
        TEXT password_hash
        TEXT expires_at
        TEXT created_at
        TEXT updated_at
    }

    versions {
        TEXT id PK
        TEXT project_id FK
        INTEGER version_num
        TEXT label
        TEXT entry_path
        INTEGER file_count
        INTEGER total_bytes
        TEXT manifest_sha256
        TEXT source_type
        TEXT changelog
        TEXT created_at
    }

    blobs {
        TEXT sha256 PK
        INTEGER size_bytes
        TEXT content_type
        TEXT storage_key
        INTEGER ref_count
        TEXT created_at
    }

    version_files {
        TEXT version_id PK,FK
        TEXT rel_path PK
        TEXT sha256 FK
        INTEGER size_bytes
        TEXT content_type
    }

    share_links {
        TEXT id PK
        TEXT project_id FK
        TEXT version_id FK
        TEXT token UK
        TEXT access_mode
        TEXT password_hash
        TEXT expires_at
        INTEGER view_count
        TEXT revoked_at
        TEXT created_at
    }

    comments {
        TEXT id PK
        TEXT project_id FK
        TEXT version_id FK
        TEXT page_path
        TEXT author_name
        TEXT body
        REAL anchor_x
        REAL anchor_y
        INTEGER resolved
        TEXT created_at
    }

    api_tokens {
        TEXT id PK
        TEXT name
        TEXT token_prefix
        TEXT token_hash UK
        TEXT scopes
        TEXT last_used_at
        TEXT expires_at
        TEXT revoked_at
        TEXT created_at
    }

    audit_logs {
        TEXT id PK
        TEXT action
        TEXT actor
        TEXT target_type
        TEXT target_id
        TEXT detail_json
        TEXT created_at
    }
```

### 4.3 规范核心表完整 DDL（`0001_initial_schema.sql`）

以下 DDL 严格遵循共享架构契约中的 8 张核心表及全部字段命名：

```sql
-- ============================================================================
-- DevSite Remote Server SQLite Schema (v1)
-- Required connection PRAGMAs:
--   PRAGMA foreign_keys = ON;
--   PRAGMA journal_mode = WAL;
--   PRAGMA busy_timeout = 5000;
--   PRAGMA synchronous = NORMAL;
-- ============================================================================

-- 0. Schema 迁移记录表
CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL,
    checksum    TEXT    NOT NULL,
    applied_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

-- 1. 原型项目表
CREATE TABLE IF NOT EXISTS projects (
    id                TEXT PRIMARY KEY,
    slug              TEXT NOT NULL UNIQUE,
    name              TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    active_version_id TEXT NULL,
    access_mode       TEXT NOT NULL DEFAULT 'public'
                      CHECK (access_mode IN ('public', 'password', 'token')),
    password_hash     TEXT NULL,
    expires_at        TEXT NULL,
    created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (active_version_id) REFERENCES versions(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_projects_updated_at ON projects(updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_projects_expires_at ON projects(expires_at) WHERE expires_at IS NOT NULL;

-- 2. 原型版本快照表（不可变记录）
CREATE TABLE IF NOT EXISTS versions (
    id              TEXT    PRIMARY KEY,
    project_id      TEXT    NOT NULL,
    version_num     INTEGER NOT NULL CHECK (version_num >= 1),
    label           TEXT    NOT NULL DEFAULT '',
    entry_path      TEXT    NOT NULL DEFAULT 'index.html',
    file_count      INTEGER NOT NULL CHECK (file_count >= 0),
    total_bytes     INTEGER NOT NULL CHECK (total_bytes >= 0),
    manifest_sha256 TEXT    NOT NULL CHECK (length(manifest_sha256) = 64),
    source_type     TEXT    NOT NULL DEFAULT 'static_dir'
                    CHECK (source_type IN ('single_html', 'static_dir', 'axure', 'spa_static', 'zip_archive')),
    changelog       TEXT    NOT NULL DEFAULT '',
    created_at      TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    UNIQUE (project_id, version_num)
);

CREATE INDEX IF NOT EXISTS idx_versions_project_created ON versions(project_id, version_num DESC);
CREATE INDEX IF NOT EXISTS idx_versions_manifest ON versions(project_id, manifest_sha256);

-- 3. CAS 内容寻址对象表
CREATE TABLE IF NOT EXISTS blobs (
    sha256       TEXT    PRIMARY KEY CHECK (length(sha256) = 64),
    size_bytes   INTEGER NOT NULL CHECK (size_bytes >= 0),
    content_type TEXT    NOT NULL DEFAULT 'application/octet-stream',
    storage_key  TEXT    NOT NULL UNIQUE,
    ref_count    INTEGER NOT NULL DEFAULT 0 CHECK (ref_count >= 0),
    created_at   TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_blobs_gc ON blobs(ref_count, created_at) WHERE ref_count = 0;

-- 4. 版本文件清单映射表
CREATE TABLE IF NOT EXISTS version_files (
    version_id   TEXT    NOT NULL,
    rel_path     TEXT    NOT NULL,
    sha256       TEXT    NOT NULL,
    size_bytes   INTEGER NOT NULL CHECK (size_bytes >= 0),
    content_type TEXT    NOT NULL DEFAULT 'application/octet-stream',
    PRIMARY KEY (version_id, rel_path),
    FOREIGN KEY (version_id) REFERENCES versions(id) ON DELETE CASCADE,
    FOREIGN KEY (sha256)     REFERENCES blobs(sha256) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_version_files_sha256 ON version_files(sha256);

-- 5. 独立分享链接表 (/l/<token>)
CREATE TABLE IF NOT EXISTS share_links (
    id            TEXT    PRIMARY KEY,
    project_id    TEXT    NOT NULL,
    version_id    TEXT    NULL, -- NULL 表示跟随项目最新 active_version_id，非 NULL 表示锁定指定版本
    token         TEXT    NOT NULL UNIQUE,
    access_mode   TEXT    NOT NULL DEFAULT 'public'
                  CHECK (access_mode IN ('public', 'password', 'token')),
    password_hash TEXT    NULL,
    expires_at    TEXT    NULL,
    view_count    INTEGER NOT NULL DEFAULT 0 CHECK (view_count >= 0),
    revoked_at    TEXT    NULL,
    created_at    TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (version_id) REFERENCES versions(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_share_links_project ON share_links(project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_share_links_active  ON share_links(token) WHERE revoked_at IS NULL;

-- 6. 访客定点批注与评论表
CREATE TABLE IF NOT EXISTS comments (
    id          TEXT    PRIMARY KEY,
    project_id  TEXT    NOT NULL,
    version_id  TEXT    NOT NULL,
    page_path   TEXT    NOT NULL DEFAULT '/',
    author_name TEXT    NOT NULL,
    body        TEXT    NOT NULL,
    anchor_x    REAL    NULL CHECK (anchor_x IS NULL OR (anchor_x >= 0.0 AND anchor_x <= 1.0)),
    anchor_y    REAL    NULL CHECK (anchor_y IS NULL OR (anchor_y >= 0.0 AND anchor_y <= 1.0)),
    resolved    INTEGER NOT NULL DEFAULT 0 CHECK (resolved IN (0, 1)),
    created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (version_id) REFERENCES versions(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_comments_project_version ON comments(project_id, version_id, resolved, created_at DESC);

-- 7. API 鉴权令牌表 (Authorization: Bearer dsk_<token>)
CREATE TABLE IF NOT EXISTS api_tokens (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    token_prefix TEXT NOT NULL, -- 例如 "dsk_ab12cd"，仅用于 UI 识别展示
    token_hash   TEXT NOT NULL UNIQUE, -- SHA-256(raw_token)，服务端绝不存明文
    scopes       TEXT NOT NULL DEFAULT 'read,publish,comment', -- 枚举域: read / publish / comment / admin
    last_used_at TEXT NULL,
    expires_at   TEXT NULL,
    revoked_at   TEXT NULL,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_api_tokens_active ON api_tokens(revoked_at, expires_at);

-- 8. 审计日志表
CREATE TABLE IF NOT EXISTS audit_logs (
    id          TEXT PRIMARY KEY,
    action      TEXT NOT NULL, -- 例如 project.publish, version.rollback, token.create, gc.run
    actor       TEXT NOT NULL, -- 例如 admin:session, token:dsk_ab12cd, visitor:anon
    target_type TEXT NOT NULL, -- project, version, share_link, comment, api_token, system
    target_id   TEXT NOT NULL,
    detail_json TEXT NOT NULL DEFAULT '{}',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_target  ON audit_logs(target_type, target_id, created_at DESC);
```

### 4.4 循环外键写入与版本删除事务顺序

`projects.active_version_id` 与 `versions.project_id` 之间存在双向外键引用，借助 `active_version_id NULL` 与 `ON DELETE SET NULL` 保证严格参照完整性且无死锁：

1. **首次发布新项目**：
   - `INSERT INTO projects (..., active_version_id) VALUES (..., NULL)`
   - `INSERT INTO versions (...)`
   - `INSERT INTO version_files (...)` + `UPDATE blobs SET ref_count = ref_count + ...`
   - `UPDATE projects SET active_version_id = :ver_id, updated_at = :now WHERE id = :proj_id`
2. **删除历史版本**：
   - 先查询该版本关联的 `version_files` 按 `sha256` 聚合计数；
   - 若删除的是当前 `active_version_id`，需在事务内将其切回次新版本（或置 `NULL`）；
   - 执行 `DELETE FROM versions WHERE id = :ver_id`（级联删除 `version_files` 与 `comments`，并将绑定该版本的 `share_links.version_id` 置 `NULL` 或按业务要求同时吊销）；
   - 紧接着在同一事务内批量递减对应 `blobs.ref_count`（若降为 `0` 则保留交由宽限期 GC 回收，**不触发 `ON DELETE RESTRICT` 冲突**）。

### 4.5 Schema 版本迁移机制

- **迁移元数据存储**：采用 `schema_migrations` 表 + 同步写入 `PRAGMA user_version = <latest_version>` 双轨校验：
  - `schema_migrations` 记录每次迁移的版本号、文件名、SQL SHA-256 校验和与执行时间，便于审计和防止已应用迁移脚本被误改。
  - `PRAGMA user_version` 便于运维工具快速读取当前数据库版本号。
- **内嵌顺序迁移**：所有迁移文件置于 `internal/store/sqlite/migrations/0001_*.sql` 并通过 `//go:embed migrations/*.sql` 打包进二进制。
- **启动自动迁移与安全回滚保护**：
  1. `devsite serve` 启动检测到待执行迁移时，先通过 `VACUUM INTO '<data-dir>/backups/devsite-v<old>-<ts>.db'` 生成一份一致性热备快照。
  2. 对每个待执行迁移文件开启独占事务（`BEGIN IMMEDIATE`），执行 DDL 并写入 `schema_migrations`、更新 `PRAGMA user_version`，任一语句失败则全量回滚并中止进程启动，防止半升级状态提供服务。
  3. 若二进制版本低于数据库 `user_version`，拒绝启动并明确提示需要升级二进制，防止旧版代码破坏新版表结构。

### 4.6 本机数据库 `~/.devsite/local.db` 说明

本机守护进程 `devsite local` 使用轻量级独立表结构（同样遵循 WAL + 顺序迁移机制），仅维护本地开发态数据：
- `local_projects`（`id`, `dir_path`, `project_slug`, `remote_url`, `entry_path`, `last_published_version`, `last_published_url`, `last_opened_at`, `created_at`）
- `local_publish_history`（`id`, `local_project_id`, `remote_url`, `project_slug`, `version_num`, `preview_url`, `manifest_sha256`, `status`, `created_at`）

---

## 5. 零依赖部署方案

### 5.1 方案 A：Linux 单机二进制 + Systemd（最轻量推荐）

适用于 1C1G / 2C2G 个人轻量云主机，零容器运行时开销：

1. 安装单二进制至 `/usr/local/bin/devsite`，创建专用非特权用户与数据目录：
   ```bash
   sudo useradd --system --home /var/lib/devsite --shell /usr/sbin/nologin devsite
   sudo install -d -o devsite -g devsite -m 0750 /var/lib/devsite
   sudo install -d -o root -g devsite -m 0750 /etc/devsite
   ```
2. 环境配置 `/etc/devsite/env`（权限 `0640`）：
   ```env
   DEVSITE_LISTEN=127.0.0.1:8080
   DEVSITE_DATA_DIR=/var/lib/devsite
   DEVSITE_PUBLIC_URL=https://proto.example.com
   # 可选：配置独立预览通配域名即可自动启用子域名隔离模式；留空则使用默认单域名安全沙箱
   # DEVSITE_PREVIEW_DOMAIN=preview.example.com
   DEVSITE_ADMIN_PASSWORD_HASH=$2a$12$...
   DEVSITE_GC_GRACE_PERIOD=24h
   ```
3. Systemd 服务单元 `/etc/systemd/system/devsite.service`（含最小权限加固）：
   ```ini
   [Unit]
   Description=DevSite Prototype Hosting Service
   After=network-online.target
   Wants=network-online.target

   [Service]
   Type=simple
   User=devsite
   Group=devsite
   EnvironmentFile=/etc/devsite/env
   ExecStart=/usr/local/bin/devsite serve
   Restart=on-failure
   RestartSec=3s

   # 安全加固
   NoNewPrivileges=true
   PrivateTmp=true
   ProtectSystem=strict
   ProtectHome=true
   ReadWritePaths=/var/lib/devsite
   CapabilityBoundingSet=
   LimitNOFILE=65535

   [Install]
   WantedBy=multi-user.target
   ```

### 5.2 方案 B：多阶段最小化 `Dockerfile`

受益于纯 Go `CGO_ENABLED=0`（无外部 C 库依赖），最终运行镜像可压缩至 **20–25 MiB** 以内：

```dockerfile
# Stage 1: 前端极简资源构建（Web UI + MCP App 单文件）
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: 静态编译 Go 单二进制
FROM golang:1.23-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-builder /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o /out/devsite ./cmd/devsite

# Stage 3: 最小化无 Shell 非 root 运行时镜像
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /data
COPY --from=go-builder /out/devsite /usr/local/bin/devsite
ENV DEVSITE_LISTEN=:8080 \
    DEVSITE_DATA_DIR=/data
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/devsite", "serve"]
```

### 5.3 方案 C：`docker-compose.yml` + Caddy AutoTLS

借助 Caddy 自动签发并续期 Let's Encrypt HTTPS 证书，同时兼顾零配置单域名与通配符子域名隔离：

```yaml
services:
  devsite:
    image: ghcr.io/devsite/devsite:latest
    container_name: devsite
    restart: unless-stopped
    environment:
      DEVSITE_LISTEN: ":8080"
      DEVSITE_DATA_DIR: "/data"
      DEVSITE_PUBLIC_URL: "https://proto.example.com"
      # 启用子域名隔离时取消注释（并配置下方 Caddy DNS-01 通配符证书）
      # DEVSITE_PREVIEW_DOMAIN: "preview.example.com"
      DEVSITE_ADMIN_PASSWORD_HASH: "${DEVSITE_ADMIN_PASSWORD_HASH}"
    volumes:
      - ./data:/data
    networks:
      - devsite-net

  caddy:
    image: caddy:2-alpine
    container_name: devsite-caddy
    restart: unless-stopped
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - caddy_data:/data
      - caddy_config:/config
    depends_on:
      - devsite
    networks:
      - devsite-net

volumes:
  caddy_data:
  caddy_config:

networks:
  devsite-net:
```

**`Caddyfile` 配置要点**：

```caddyfile
# 1. 主站点（管理台 + API + 访客预览壳 + 默认单域名 /raw/ 沙箱）
proto.example.com {
    encode zstd gzip
    request_body {
        max_size 100MB
    }
    reverse_proxy devsite:8080 {
        header_up X-Forwarded-Host {host}
        header_up X-Forwarded-Proto {scheme}
    }
}

# 2. 可选：启用子域名隔离模式时的通配符预览域（需使用带 DNS 插件的 Caddy，如 caddy-dns/cloudflare）
# *.preview.example.com {
#     tls {
#         dns cloudflare {env.CF_API_TOKEN}
#     }
#     encode zstd gzip
#     reverse_proxy devsite:8080 {
#         header_up X-Forwarded-Host {host}
#         header_up X-Forwarded-Proto {scheme}
#     }
# }
```

> **部署安全提示**：
> - 开启子域名隔离时，强烈建议预览域（如 `*.preview.example.com` 或独立域名 `*.devsite-preview.net`）不与主站共享上级 Cookie 域，且在 DNS 中添加通配符 `A/AAAA` 记录指向 Caddy 节点。
> - `devsite serve` 通过校验 `Host` 头自动识别请求属于主站路由还是 `<slug>--v<ver>.<preview-domain>` 子域预览请求，对子域请求**严格只放行对应版本的静态只读资产**，拒绝一切 `/admin/` 与 `/api/v1/` 访问。

### 5.4 数据备份与恢复策略

- **在线一致性备份**：严禁直接 `cp devsite.db`（WAL 模式下可能拿到损坏切片）；统一调用内建命令或 SQLite `VACUUM INTO '/backup/devsite-YYYYMMDD.db'`，随后使用 `rsync` 增量同步 `blobs/` 目录（因 CAS 对象不可变，增量备份极快且天然幂等）。
- **灾难恢复**：将 `devsite.db` 与 `blobs/` 拷贝至新主机 `<data-dir>`，启动 `devsite serve` 即可秒级恢复全部历史版本与分享链接。

---

## 6. 无公网服务器时的隧道扩展接口设计

当个人用户暂无公网 VPS、仅需在评审会议期间临时分享本机原型时，可通过插件化隧道扩展将 `devsite local` 暴露为受控 HTTPS 临时公网链接。

### 6.1 架构设计原则

- **零重依赖集成**：不将 Cloudflare / Tailscale 重型 SDK 编译进 `devsite` 主二进制，而是通过 Go `TunnelProvider` 接口驱动用户本机已安装的官方 CLI 子进程（`cloudflared` / `tailscale`），保持主二进制精简可控。
- **最小暴露面路由隔离**：隧道绝不直接转发 `devsite local` 的主管理端口，而是由 `devsite local` 临时派生一个**专用只读预览监听端口**（仅挂载 `/s/<slug>/`、`/l/<token>` 与 `/raw/...` 只读沙箱路由），再由隧道指向该只读端口。

```mermaid
flowchart LR
    LocalAdmin["devsite local 管理端口 (127.0.0.1:4173, 仅本机可访问)"]
    LocalRO["临时只读预览端口 (127.0.0.1:随机端口, 仅 /s/ & /raw/)"]
    Provider["TunnelProvider 进程管理器 (cloudflared / tailscale funnel)"]
    Edge["公网边缘节点 (trycloudflare.com / ts.net HTTPS)"]
    Visitor["外部评审访客"]

    LocalAdmin -- "用户开启临时分享" --> LocalRO
    LocalRO --> Provider
    Provider -- "出站加密隧道 (无需公网 IP / 端口映射)" --> Edge
    Edge -- "HTTPS 临时链接" --> Visitor
```

### 6.2 `TunnelProvider` 核心扩展契约

具体的 Go 接口签名将在 [02-go-engineering-and-api.md](./02-go-engineering-and-api.md) 中给出，本节约定各适配器的运行行为：

| 适配器 | 底层命令 | 适用场景 | 生命周期与特点 |
| :--- | :--- | :--- | :--- |
| **`cloudflare` (Quick Tunnel)** | `cloudflared tunnel --no-autoupdate --url http://127.0.0.1:<roPort>` | 零账号注册、快速生成临时 `https://*.trycloudflare.com` 分享链接 | 监听 stderr 正则解析公网 URL；进程退出即自动销毁公网入口，无持久化风险 |
| **`cloudflare-named`** | `cloudflared tunnel run --token <env>` | 已有 Cloudflare 账号与固定域名，需要稳定域名的家庭服务器自托管 | 适合挂载 `devsite serve` 提供长期服务 |
| **`tailscale-funnel`** | `tailscale funnel --bg=false <roPort>` | 已使用 Tailscale 组网的个人用户，获得 `https://<node>.<tailnet>.ts.net` 自动 HTTPS | 支持切换仅限 Tailnet 内部 (`tailscale serve`) 或公网可见 (`tailscale funnel`) |

### 6.3 隧道模式安全硬性约束

1. **严格隔离管理面**：隧道转发目标端口绝不注册 `/admin/`、`/api/v1/local/`、`POST /api/v1/publish/*` 或任何写接口，即使临时 URL 泄露也无法操作本机文件或触发发布。
2. **默认防护与自动过期**：开启临时隧道时默认建议自动生成一个临时访问口令（或强制设置倒计时 TTL，如 2 小时后自动终止隧道子进程），并在终端及本机面板显著展示运行中的公网状态与一键关闭按钮。
3. **不留僵尸进程**：`devsite local` 通过 Go `context.Context` 与操作系统进程组/Job Object（Windows）托管隧道子进程，当主进程收到 `SIGINT`/`SIGTERM` 或异常退出时确保隧道子进程同步终止。
4. **单域名沙箱强制生效**：由于临时隧道仅提供单一主机名，隧道预览自动运行在单域名沙箱模式（`/raw/...` + 无 `allow-same-origin` iframe + 严格 CSP），保障访客与宿主机双方安全。
