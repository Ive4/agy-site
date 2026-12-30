# 05 - DevSite 分阶段实施路线图、测试验证与发布流水线

> 本文档规划 `devsite`（Go 单二进制 + SQLite + CAS 静态存储 + AGY 原生插件）从 MVP 到 V2 的分阶段实施路线图、全栈测试与安全验证矩阵，以及基于 GoReleaser 的跨平台构建与插件打包发布流水线。

---

## 1. 分阶段实施路线图

遵循「先跑通核心发布闭环、再完善体验与 AGY 交互看板、最后按需扩展高级隔离与协作」的演进原则，整体划分为 **Phase 1 (MVP)**、**Phase 2 (V1)**、**Phase 3 (V2)** 三个阶段。

### 1.1 模块依赖与阶段演进流程图

```mermaid
flowchart LR
    subgraph P1["Phase 1: MVP (1-2 周)"]
        P1A["SQLite 8表 Schema + 迁移"]
        P1B["CAS 内容寻址存储 + 嗅探器"]
        P1C["devsite serve + /api/v1/ 两阶段发布"]
        P1D["极简 Viewer Shell + /raw 沙箱"]
        P1E["CLI: login / remote / publish"]
        P1F["AGY 插件基础版 (3 Eager + Skill + Rules)"]
        P1A --> P1C
        P1B --> P1C
        P1C --> P1D
        P1C --> P1E
        P1E --> P1F
    end

    subgraph P2["Phase 2: V1 (2-3 周)"]
        P2A["访问控制 (口令/短链/TTL) + Audit"]
        P2B["内嵌 Admin Dashboard (/admin/)"]
        P2C["devsite local 热重载守护进程"]
        P2D["AGY 完整 11 工具 + MCP App 看板"]
        P2E["AGY 根目录 hooks.json 防泄密守卫"]
        P2A --> P2B
        P2A --> P2D
        P2C --> P2D
        P2D --> P2E
    end

    subgraph P3["Phase 3: V2 (按需扩展)"]
        P3A["定点批注评论系统 (comments)"]
        P3B["子域名隔离 + AutoTLS"]
        P3C["零公网隧道 (Cloudflare / Tailscale)"]
        P3D["多用户 RBAC + S3/R2 CAS 后端"]
    end

    P1D --> P2A
    P1F --> P2D
    P2B --> P3A
    P2A --> P3B
    P2C --> P3C
    P2B --> P3D
```

### 1.2 阶段里程碑与交付清单

| 阶段 | 建议周期 | 核心交付物 | 验收退出标准 (Exit Criteria) |
| --- | --- | --- | --- |
| **Phase 1 (MVP)** | 1–2 周 | 1. `devsite serve` 核心：SQLite (`projects`, `versions`, `blobs`, `version_files`, `share_links`, `comments`, `api_tokens`, `audit_logs` 基础表迁移)、CAS 存储引擎、`/api/v1/` Token 鉴权与两阶段差量发布 API。<br>2. 极简访客预览壳：`/s/<slug>/`、`/s/<slug>/v/<ver>/` 与单域名安全沙箱 `/raw/<slug>/v/<ver>/...`（iframe 无 `allow-same-origin` + 严格 CSP）。<br>3. CLI 基础命令：`devsite login`、`devsite remote`、`devsite publish [dir]`（解析 `.devsite.json`、敏感文件硬拦截、哈希增量上传）。<br>4. AGY 插件基础版：`plugin.json`、`mcp_config.json`、`devsite mcp`（先落地 3 个 Eager 核心工具：`devsite_publish`、`devsite_list`、`devsite_get_info`）、`skills/devsite-publish/SKILL.md`、`rules/AGENTS.md`。 | - 单机 `devsite serve` 启动后，30 秒内可通过 CLI 或 AGY 对话完成本地原型发布并打开在线链接；<br>- 重复发布同一目录命中 CAS 去重（上传字节为 0）；<br>- 恶意内嵌脚本无法通过沙箱读取主域 Cookie 或调用 `/api/v1/`；<br>- Go 单元与 `httptest` 集成测试全绿（`-race` 无竞态）。 |
| **Phase 2 (V1)** | 2–3 周 | 1. 访问控制闭环：`public` / `password` / `token` 完整策略、口令校验与 HttpOnly Cookie 签发、TTL 过期失效、独立分享短链 `/l/<shareToken>`、操作审计 `audit_logs`。<br>2. 内嵌管理工作台：`/admin/` 极简 Web UI（项目列表、版本切换/回滚、删除与后台 CAS GC、Token 管理）。<br>3. 本机守护进程：`devsite local`（本地热重载预览服务器、本地 `~/.devsite/local.db` 原型索引、发布状态追踪）。<br>4. AGY 插件完整版：补齐全部 11 个工具（4 Eager + 5 Lazy + 2 App-only）、SEP-1865 MCP App `ui://devsite/panel.html`（`aux_pane` + `global` 双入口、`browserView`/`fileView` 联动与降级）、根目录 `hooks.json`（`session-start` + `pre-publish-guard`）。 | - AGY 侧边栏可通过 "+" 菜单与全局侧栏零参数打开 DevSite 面板，完成发布、改权限、回滚并在 `browserView` 中直接预览；<br>- 含 `.env` 的目录在 `PreToolUse` Hook 与 CLI 双层均被精准阻断；<br>- GoReleaser 输出四平台二进制与对应插件 Bundle 并通过 `agy plugin validate`。 |
| **Phase 3 (V2)** | 按需迭代 | 1. 定点批注评论系统：预览壳浮层打点评论、写入 `comments` 表、AGY `devsite_list_comments` 与 MCP App 联动一键转交 Agent 修复原型。<br>2. 子域名严格同源隔离：`https://<slug>--v<ver>.<preview-domain>/...` 路由 + AutoTLS（ACME DNS-01 泛域名证书）。<br>3. 无公网服务器隧道扩展：抽象 Tunnel Provider，支持一键拉起 Cloudflare Tunnel (`cloudflared`) 或 Tailscale Funnel 将本机原型临时暴露给外部评审。<br>4. 团队与大规模扩展：多用户/OIDC 鉴权、项目成员权限、S3 / Cloudflare R2 外部对象存储 CAS 适配。 | - 评审者在浏览器批注后，AGY 面板可直接拉取未解决批注并触发修复；<br>- 子域名隔离模式下源站与管理后台完全跨源隔离；<br>- 外部对象存储后端通过同一套 CAS 契约测试集。 |

### 1.3 关键技术风险与降级预案

| 风险项 | 影响 | 缓解与降级预案 |
| --- | --- | --- |
| 单域名模式下的原型脚本越权风险 | 恶意原型 JS 窃取 `/admin/` 会话或越权调接口 | 强制单域名模式走 `/raw/...` + iframe `sandbox="allow-scripts allow-forms allow-downloads"`（严格禁 `allow-same-origin`）+ 独立严格 CSP；生产推荐直接启用 Phase 3 子域名隔离。 |
| 纯 Go SQLite 驱动写入并发锁争用 | 高并发发布或 GC 时报 `SQLITE_BUSY` | 全局启用 `WAL` 模式、`busy_timeout=5000`、写连接池 `SetMaxOpenConns(1)` 与读写连接分离；批注/审计写入短事务化。 |
| 跨平台 `hooks.json` 命令兼容差异 | Windows `cmd /c` 与 Unix `sh -c` 路径分隔符和参数转义不一致 | GoReleaser 按平台生成专属插件压缩包（分别写入 `./bin/devsite` 与 `.\bin\devsite.exe`），Go 内部读取 `PLUGIN_DATA` 环境变量，彻底避开 shell 变量展开差异。 |

---

## 2. 详细验证与测试策略

### 2.1 分层测试架构

```mermaid
flowchart TD
    L1["Layer 1: Go 单元测试 (CAS / 嗅探 / Glob / 脱敏 / Hook Protojson)"]
    L2["Layer 2: httptest API 集成测试 + SQLite WAL 并发/恢复测试"]
    L3["Layer 3: 安全专项测试矩阵 (XSS沙箱 / 穿越 / Zip炸弹 / CSRF)"]
    L4["Layer 4: AGY 插件合规 + MCP Inspector + MCP App UI 验证"]
    L5["Layer 5: 端到端原型发布与回滚验收用例 (E2E)"]

    L1 --> L2 --> L3 --> L4 --> L5
```

---

### 2.2 Go 单元测试（`go test -race ./...`）

核心模块覆盖率目标 **≥ 85%**，重点覆盖以下确定性逻辑：

1. **CAS 内容寻址与 GC 引擎（`internal/storage/cas`）**：
   - 相同字节流生成一致 SHA-256，二次写入跳过落盘并递增引用计数。
   - 写入采用「临时文件 → `fsync` → 原子 `os.Rename`」机制，模拟进程中途退出验证不残留损坏 Blob。
   - 并发 GC 安全性：在持续有两阶段发布（`plan` → `put blob` → `commit`）进行中触发 GC，验证宽限期（生产默认 `24h`、最低 `1h`，单元测试中可缩短配置为 `15 分钟` 或模拟时钟推进）内尚未提交的孤儿 Blob 绝不被误删。
2. **文件类型嗅探与安全头映射（`internal/mime`）**：
   - 正确识别 `.html`、`.js`/`.mjs`、`.css`、`.svg`、`.wasm`、`.json`、`.png`/`.webp`。
   - 对伪装扩展名（例如 `.png` 内部为 `<script>` HTML 内容）验证始终附加 `X-Content-Type-Options: nosniff`，杜绝浏览器 MIME Sniffing 触发 XSS。
3. **Glob 忽略规则与硬黑名单（`internal/scanner`）**：
   - 合并规则优先级：不可覆盖安全硬黑名单（`.env`、`.env.*`、`.git/**`、`*.pem`、`*.key`、`id_rsa*`、`credentials.json`） > `.devsite.json` `ignore` > 默认忽略（`node_modules/**`、`.DS_Store`）。
   - 验证即便用户在 `.devsite.json` 中尝试用否定模式 `!.env` 放行，硬黑名单仍拒绝打包并返回 `ERR_FORBIDDEN_FILE`。
4. **错误码与日志脱敏（`internal/redact`）**：
   - 针对 `dsk_live_xxx`、`Authorization: Bearer dsk_xxx`、口令字段执行正则掩码断言，确保日志输出与 MCP `CallToolResult` 零明文泄漏。

---

### 2.3 `httptest` API 集成测试（`internal/server`）

使用内存或临时目录 SQLite + `net/http/httptest.NewServer` 全栈拉起路由，验证完整 HTTP 语义：

1. **两阶段差量发布流程**：
   - `POST /api/v1/publish/plan` 提交 `project_slug` 与文件清单哈希 → 返回 `upload_session_id` 及缺失 `missing_blobs`；
   - 并发 `PUT /api/v1/blobs/:sha256` 上传缺失块（验证服务端重算 SHA-256，篡改内容返回 `400 Bad Request`）；
   - `POST /api/v1/publish/commit` 凭 `upload_session_id` 提交版本并激活；
   - 再次提交相同清单验证 `missing_blobs` 为空且内容哈希幂等。
2. **并发引用计数与竞态测试**：
   - 启动 20 个并发 goroutine 对同一/不同项目执行发布、回滚与删除，使用 `go test -race` 校验 `blobs.ref_count` 最终与 `version_files` 实际引用数 100% 吻合。
3. **口令访问与独立短链鉴权**：
   - 访问口令保护项目 `/s/<slug>/` 未携带 Cookie 时返回口令解锁页（`401` 或解锁表单，不泄露静态资源）；
   - 错误口令连续尝试触发速率限制（`429 Too Many Requests`）；
   - 正确口令经 `POST /api/v1/public/verify` 签发受保护原型访问 Cookie `devsite_access_<projectId>`（`Path=/; HttpOnly; Secure; SameSite=Lax`，通过 HMAC 载荷密码学绑定 `project_id`/`share_id` 作用域，服务端仅在预览与评论路由校验，绝不用于 `/admin/`；同时验证 `X-DevSite-Access-Token` 请求头模式）；
   - 模拟系统时钟推进超过 `expires_at`，校验 `/s/<slug>/` 与 `/l/<shareToken>` 立即拒绝访问（`410 Gone` / `403 Forbidden`）。
4. **版本回滚与删除边界**：
   - 回滚至历史版本后 `/s/<slug>/` 返回旧版内容，`/s/<slug>/v/<latest>/` 仍可独立访问；
   - 尝试删除当前活跃版本返回 `409 Conflict`（`ERR_VERSION_ACTIVE_CONFLICT`）。

---

### 2.4 安全专项测试矩阵

| 攻击面 | 恶意测试载荷 / 复现手法 | 预期防御行为 | 自动化校验方式 |
| --- | --- | --- | --- |
| **XSS 沙箱逃逸与管理后台 Cookie 窃取** | 发布含 `<script>fetch('/api/v1/projects'); window.parent.postMessage(...); document.cookie</script>` 的原型 HTML | 1. 单域名模式 `/s/<slug>/` 渲染的 iframe 严格设置 `sandbox="allow-scripts allow-forms allow-downloads"`（**绝不包含 `allow-same-origin`**）；<br>2. `/raw/...` 响应头包含严格 CSP 与 `X-Content-Type-Options: nosniff`；<br>3. 子域名模式管理 Cookie 仅限主管理域，原型源不可读。 | `httptest` 响应头断言 + Headless 浏览器（Playwright）执行探测脚本断言 `document.cookie === ""` 且 `/api/v1/` 请求被同源/CSP 拦截。 |
| **路径穿越（Path Traversal）与软链接逃逸** | 1. 请求 `/raw/demo/v/1/../../etc/passwd`、`%2e%2e%2f`、`..\secret.txt`；<br>2. 本地原型目录放置 `ln -s ~/.ssh/id_rsa leak.txt` 并尝试发布。 | 1. 路由层 `path.Clean` + 禁止 `..` 与绝对路径，直接返回 `400`/`404`；<br>2. 扫描器使用 `os.Lstat` 拒绝指向工作区外的符号链接并报错 `ERR_SYMLINK_ESCAPE`。 | 单元 + `httptest` 参数化 fuzz 测试表。 |
| **Zip-Slip 归档注入** | 上传（如批量导入/归档接口）含 `../../../evil.html` 或 `C:\Windows\evil.html` 条目的压缩流 | 校验所有归档路径标准化后必须位于目标前缀内且非绝对路径，命中立即中止解压返回 `400`。 | 构造恶意字节流单元测试。 |
| **ZIP 炸弹与资源耗尽（DoS）** | 1. 构造 10 KiB 高压缩比流展开超 1 GiB；<br>2. 单版本上传 > 10,000 个微小文件。 | 服务端强制 `io.LimitReader` 限制单文件大小（默认 50 MiB）、单版本总大小（默认 200 MiB）与文件数上限（默认 5,000），超限立即断开返回 `413 Payload Too Large`。 | 压力单元测试验证内存峰值稳定且请求秒级拒绝。 |
| **敏感文件与凭据泄密** | 在原型目录及子目录放置 `.env`、`.env.production`、`.git/config`、`server.key` | 三层独立阻断：AGY `PreToolUse` Hook 返回 `decision: "deny"`、CLI/MCP 扫描器返回 `ERR_FORBIDDEN_FILE`、服务端黑名单文件名二次拦截。 | 跨三层独立集成测试断言均不可上传。 |
| **CSRF 与 DNS Rebinding（针对 `devsite local`）** | 恶意页面伪造 `Host: evil.attacker.com` 指向 `127.0.0.1:<port>`，或跨站发送 `Origin: https://evil.com` 写请求 | `devsite local` 仅监听 `127.0.0.1`，严格白名单校验 `Host` 仅允许 `127.0.0.1` / `localhost`；非安全方法强制校验 `Origin` 与 CSRF Token，非法一律 `403`。 | `httptest` 构造伪造 `Host`/`Origin` 请求断言 `403`。 |
| **Clickjacking 与内容类型混淆** | 将 `/admin/` 嵌入第三方 iframe；上传 HTML 命名为 `avatar.jpg` | `/admin/` 响应 `Content-Security-Policy: frame-ancestors 'none'` 与 `X-Frame-Options: DENY`；静态资源响应 `X-Content-Type-Options: nosniff`。 | `httptest` 安全头全量快照断言。 |

---

### 2.5 SQLite 并发与故障恢复测试

- **WAL 并发读写压力**：在 `PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;` 配置下，并发执行 50 读协程（查询项目/版本/静态文件映射）+ 10 写协程（连续发布与写入 `audit_logs`），验证 0 例 `SQLITE_BUSY` 错误且 P99 写延迟 < 50ms。
- **迁移幂等性**：从空白库执行全量迁移 → 重复执行迁移 → 校验版本表与全部 8 张核心表及索引完整；模拟旧版本升级至新版本验证历史数据无损。
- **异常中断与自愈**：模拟发布事务中途失败回滚后，执行 `PRAGMA integrity_check` 返回 `ok`，且通过 `devsite doctor` / GC 任务验证可安全回收悬挂 Blob。

---

### 2.6 AGY 插件专项验证清单

| 检查类别 | 验证项与执行命令/工具 | 通过标准 |
| --- | --- | --- |
| **静态清单与结构合规** | 运行 `agy plugin validate ~/.gemini/config/plugins/devsite` + CI 静态脚本检查 | 1. `plugin.json` 仅含白名单顶层键，`suggestedPrompts` ≤ 3 条；<br>2. `hooks.json` 位于插件根目录且 `SessionStart` 为平铺、`PreToolUse` 为分组；<br>3. `rules/AGENTS.md` 无 frontmatter 且体积 < 24,000 字节；<br>4. `skills/devsite-publish/SKILL.md` 含合法 `name`/`description` frontmatter。 |
| **MCP 协议与工具检视** | 使用 `npx @modelcontextprotocol/inspector ./bin/devsite mcp --data-dir /tmp/devsite-test` | 1. `tools/list` 精确返回 11 个工具，Schema 合法；<br>2. `devsite_app_state` 与 `devsite_app_action` 正确携带 `_meta.ui.visibility: ["app"]`；<br>3. `resources/read ui://devsite/panel.html` 返回 MIME `text/html;profile=mcp-app`，体积 < 10 MiB（目标 < 150 KiB）；<br>4. 全程 `stdout` 无非 JSON-RPC 杂音。 |
| **MCP App 视图与降级** | 在 Antigravity 侧边栏（`aux_pane`）与左栏（`global`）中实际加载并交互 | 1. 以空参 `{}` 启动能正常展示默认视图；<br>2. 无 CSP 控制台报错，不发起外部 `fetch`；<br>3. 切换宿主明暗主题时背景与文字色实时跟随 `styles.variables`；<br>4. `global` 视图自动隐藏依赖 `message`/`updateModelContext` 的按钮；<br>5. 侧栏点击预览触发 `toggle-aux-pane` (`browserView`)，在 `global` 视图触发 `isError` 时平滑降级 `app.openLink()`；<br>6. 切换偏好后直接关闭重开面板，上次状态仍保持（即时持久化有效）。 |
| **Hook Protojson 严格解析** | Go 单测通过 `protojson.UnmarshalOptions{DiscardUnknown: false}` 解析 `devsite hook session-start` 与 `pre-publish-guard` 的 stdout | 1. 所有输入输出键均为严格 camelCase；<br>2. `deny` 场景退出码为 `0` 且输出合法 `decision`/`reason`；<br>3. 正常与拦截路径单次执行耗时均 < 500ms（冷启动 < 100ms）。 |

### 2.7 端到端（E2E）验收用例

| 用例编号 | 场景名称 | 操作步骤 | 预期结果 |
| --- | --- | --- | --- |
| **E2E-01** | 首次一键发布原型 | 在含 `index.html` + `app.js` 的工作区触发 `devsite-publish` 提示词 | 自动生成/校验 `.devsite.json`，调用 `devsite_publish`，输出含 `/s/<slug>/` 与 `/s/<slug>/v/1/` 的交付卡片，页面可正常访问。 |
| **E2E-02** | 敏感文件防误发布 | 在原型目录新增 `.env.local`，再次要求发布 | `PreToolUse` Hook 拦截并返回 `deny`，提示先移除或加入 `ignore`；修正后再次发布成功。 |
| **E2E-03** | 增量更新与去重 | 仅修改 `index.html` 中一行文案并发布 v2；随后无改动再次发布 | v2 仅上传 1 个新 Blob，复用其余块；第三次发布触发幂等去重，不递增版本号。 |
| **E2E-04** | 口令保护与短链过期 | 在 MCP App 侧边栏将项目切换为 `password` 并设置 `ttl=1h`，生成 `/l/<shareToken>` | 匿名访问提示输入口令，输入正确后放行；在面板吊销短链后旧短链立即失效。 |
| **E2E-05** | 侧栏预览与版本回滚 | 在 DevSite 面板点击 v1 的「预览」与「回滚」 | `browserView` 侧栏直接渲染 v1；回滚后 `/s/<slug>/` 切回 v1，且写入 `audit_logs`。 |
| **E2E-06** | 离线/未登录优雅引导 | 清空 `~/.devsite/credentials.json` 后打开 DevSite 面板 | 面板不崩溃、不报红，展示清晰的 `devsite login` 配置指引；登录后点击刷新即恢复列表。 |

---

## 3. GoReleaser 跨平台构建与插件打包发布流水线

### 3.1 CI/CD 端到端发布流水线

```mermaid
flowchart LR
    Tag["Git Tag (vX.Y.Z)"] --> Test["CI: Go Unit + -race + Security + Hook Protojson"]
    Test --> BuildUI["Build MCP App (Vite Singlefile -> dist/panel.html)"]
    BuildUI --> GoRel["GoReleaser (CGO_ENABLED=0 矩阵构建)"]
    GoRel --> Bundle["Plugin Bundle 脚本 (渲染平台 mcp_config/hooks + 打包 zip/tar.gz)"]
    Bundle --> Validate["插件清单校验 + SHA-256 Checksums"]
    Validate --> Release["GitHub Release 发布 (CLI 二进制 + AGY 插件包)"]
```

### 3.2 `CGO_ENABLED=0` 跨平台构建矩阵与 `.goreleaser.yaml` 关键设计

为保证跨平台单二进制零外部依赖，SQLite 驱动采用纯 Go 实现（如 `modernc.org/sqlite`），全程设置 `CGO_ENABLED=0`：

| OS | Arch | 产物二进制 | 压缩格式 | 目标人群 |
| --- | --- | --- | --- | --- |
| `darwin` | `arm64` | `devsite` | `.tar.gz` | Apple Silicon macOS |
| `darwin` | `amd64` | `devsite` | `.tar.gz` | Intel macOS |
| `linux` | `amd64` | `devsite` | `.tar.gz` | Linux 桌面与轻量云主机 (`devsite serve`) |
| `linux` | `arm64` | `devsite` | `.tar.gz` | ARM64 云主机 / 容器 |
| `windows` | `amd64` | `devsite.exe` | `.zip` | Windows 桌面开发与 AGY 插件 |

**`.goreleaser.yaml` 核心片段示意**：

```yaml
version: 2

project_name: devsite

before:
  hooks:
    - go mod tidy
    # 先构建单文件 MCP App HTML 与 Admin Web UI，由 web/embed.go 直接 //go:embed 嵌入
    - npm --prefix web/mcp-app ci
    - npm --prefix web/mcp-app run build

builds:
  - id: devsite
    main: ./cmd/devsite
    binary: devsite
    env:
      - CGO_ENABLED=0
    goos:
      - linux
      - darwin
      - windows
    goarch:
      - amd64
      - arm64
    ignore:
      - goos: windows
        goarch: arm64
    ldflags:
      - -s -w
      - -X github.com/devsite/devsite/internal/version.Version={{.Version}}
      - -X github.com/devsite/devsite/internal/version.Commit={{.ShortCommit}}
      - -X github.com/devsite/devsite/internal/version.Date={{.Date}}

archives:
  - id: cli
    ids: [devsite]
    format_overrides:
      - goos: windows
        formats: [zip]
    name_template: "devsite_{{ .Version }}_{{ .Os }}_{{ .Arch }}"

checksum:
  name_template: "checksums.txt"
  algorithm: sha256
```

### 3.3 AGY 插件 Bundle 打包脚本思路（`scripts/package-agy-plugin.sh`）

在 GoReleaser 产出各平台二进制后，由发布脚本自动装配平台专属 AGY 插件压缩包并附加至同一 GitHub Release：

1. **输入**：GoReleaser 构建目录 `dist/devsite_<os>_<arch>/devsite(.exe)` + 静态资产 `plugin-template/`（含 `plugin.json`、`assets/logo.svg`、`rules/AGENTS.md`、`skills/devsite-publish/SKILL.md`）。
2. **版本同步**：使用 `jq` 将 `plugin.json` 的 `version` 自动更新为当前 Release Tag（去除前缀 `v`），同时校验顶层键严格属于白名单集合，若含非法键立即 `exit 1` 阻断发布。
3. **平台配置模板渲染**：
   - 针对 `windows`：生成 `bin/devsite.exe`，渲染 `mcp_config.json`（`${PLUGIN_ROOT}/bin/devsite.exe`）与 `hooks.json`（`.\bin\devsite.exe hook ...`），打包为 `devsite-agy-plugin_<ver>_windows_amd64.zip`。
   - 针对 `darwin` / `linux`：复制 `bin/devsite` 并执行 `chmod 0755`，渲染 `mcp_config.json`（`${PLUGIN_ROOT}/bin/devsite`）与 `hooks.json`（`./bin/devsite hook ...`），打包为 `devsite-agy-plugin_<ver>_<os>_<arch>.tar.gz`。
4. **校验和整合**：将所有插件 Bundle 的 SHA-256 哈希追加至 `checksums.txt`，供安装器（`devsite plugin install`）校验完整性。

### 3.4 升级、兼容与回滚策略

1. **协议与版本兼容**：
   - 远端 API 保持 `/api/v1/` 向后兼容（仅新增可选字段，不破坏已有字段）；响应头携带 `X-DevSite-Server-Version`，客户端检测到主版本不兼容时给出明确升级提示。
2. **服务端安全升级与回滚**：
   - `devsite serve` 启动执行 SQLite Schema 迁移前，自动调用 SQLite 在线备份 API 将当前数据库快照为 `<data-dir>/backups/devsite-pre-v<new>-<timestamp>.db`。
   - 若新版本运行异常，停止服务、恢复旧版本二进制与对应备份库文件即可分钟级回滚（CAS Blob 文件为不可变内容寻址文件，无需回滚）。
3. **AGY 插件平滑升级与回滚**：
   - 执行 `devsite plugin install` 升级时，仅替换 `${PLUGIN_ROOT}` 下的只读文件与二进制，**完全保留** `~/.devsite/credentials.json` 与 `${PLUGIN_DATA}` 中的状态缓存。
   - 若新版本插件存在问题，解压上一版本 Release Bundle 覆盖 `~/.gemini/config/plugins/devsite/`，并在 Antigravity 中点击刷新 MCP Server（或调用 `RefreshMcpServers` 重载 `devsite_devsite`）即可立即恢复。
