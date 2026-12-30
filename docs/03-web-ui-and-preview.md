# DevSite 嵌入式 Web UI 与访客预览壳交互设计

> 本文档定义 `devsite` 嵌入式 Web UI 的前端架构、视觉 Token、访客预览壳（Viewer Shell）、个人工作台（Admin Dashboard）、本机守护进程面板（Local Mode UI）以及关键交互与安全规范。所有设计严格遵循“轻量本机优先、零外网 CDN 依赖、Go 单二进制离线可运行”原则。

---

## 1. 极简嵌入式前端架构

### 1.1 技术栈选型与构建产物

DevSite 的 Web UI 由 `devsite serve`（远端托管）与 `devsite local`（本机守护进程）共同提供，所有静态资源在构建期编译并经由 Go `//go:embed` 嵌入单一 `devsite` 二进制，运行时**零外网 CDN 请求、零外部字体、零外部图标库、完全离线可用**。

| 层级 | 选型建议 | 理由 |
| --- | --- | --- |
| 视图层 | Preact 10 + TypeScript + `@preact/signals` | 压缩后运行时仅 ~4 KB，兼容 React 心智模型，足以支撑工作台与批注层交互且避免重型框架体积 |
| 构建工具 | Vite（多入口 MPA + 哈希文件名） | 将 Viewer Shell、Admin Dashboard、Local UI 拆分为独立入口，访客打开分享链接时**绝不下载**管理后台代码 |
| 样式方案 | 原生 CSS + CSS Custom Properties + CSS Modules | 零运行时样式库开销，天然支持暗亮主题切换与局部作用域隔离 |
| 图标方案 | 内联精简 SVG Sprite（Lucide 风格 24×24 stroke） | 仅打包实际用到的 ~35 个图标（< 3 KB gzipped），无字体闪烁 |
| 二维码生成 | 内置纯前端 SVG QR 编码器（如 `qrcode-svg` 精简实现） | **严禁**调用第三方二维码 API，防止原型分享 URL 泄露到外网 |
| Go 嵌入方式 | `web/embed.go` 使用 `//go:embed dist/*` | 结合 `html/template` 输出 Server Shell，注入首屏元数据 JSON（严禁注入明文 Token；避免跨上级目录非法 embed 路径） |

推荐目录结构：

```text
web/
  src/
    shared/
      tokens.css          # 暗亮双主题 Design Token（与 AGY 插件 MCP App 复用）
      base.css            # 轻量 reset 与工具类
      icons.ts            # 内联 SVG 图标集
      api.ts              # /api/v1/ fetch 封装与错误码处理
      qr.ts               # 纯前端 SVG 二维码生成器
      escape.ts           # HTML/URL 安全校验工具
    entries/
      viewer/             # 访客预览壳入口（/s/*, /l/*）
      gate/               # 访问保护与异常页极简入口（口令/过期/404）
      admin/              # 个人工作台入口（/admin/*）
      local/              # 本机守护进程面板入口（devsite local）
  vite.config.ts
  embed.go                # //go:embed dist/* 与 Cache-Control / ETag 控制
  templates/              # Go html/template 壳模板（注入 nonce 与 bootstrap JSON）
```

> **设计 Token 复用**：`web/src/shared/tokens.css` 同时作为 Antigravity 插件 MCP App（`ui://devsite/panel.html`，`text/html;profile=mcp-app`）的基础主题样式来源，确保侧边栏看板与 Web 工作台视觉一致。

### 1.2 体积预算（Gzipped 目标）

为保证弱网访客秒开原型预览链接、同时控制 Go 二进制增量，设定硬性体积预算并在 CI 中检查：

| 入口 Bundle | JS (gzip) | CSS (gzip) | 资源说明 | 合计上限 |
| --- | --- | --- | --- | --- |
| Gate / Error 壳（口令页、404、过期） | ≤ 4 KB | ≤ 3 KB | 极简表单与状态插图，可纯服务端渲染 + 极少增强 JS | **≤ 7 KB** |
| Viewer Shell（访客预览壳） | ≤ 28 KB | ≤ 6 KB | 工具栏 + 视口切换 + 二维码 + 批注层（批注抽屉按需懒加载 ≤ 12 KB） | **≤ 46 KB** |
| Admin Dashboard（个人工作台） | ≤ 55 KB | ≤ 10 KB | 项目列表、版本时间线、文件浏览器、拖拽上传、设置页 | **≤ 65 KB** |
| Local Mode UI（本机守护进程面板） | ≤ 24 KB | ≤ 6 KB | 本地列表、SSE 热重载指示、推送日志流 | **≤ 30 KB** |
| 静态资源总量（含 SVG 图标与 `index.html`） | — | — | 全量嵌入 `devsite` 二进制后未压缩增量约 450–650 KB | **≤ 150 KB gzip** |

缓存策略：
- 带内容哈希的静态资源（`/assets/*.[hash].js|css`）：`Cache-Control: public, max-age=31536000, immutable`。
- HTML Shell（`/`, `/s/*`, `/l/*`, `/admin/*`）：`Cache-Control: no-store`（确保版本回滚、权限变更与 CSRF nonce 实时生效）。

### 1.3 路由策略：Server Shell + 轻前端路由

采用 **Server Shell + 轻前端路由** 混合模式，兼顾零白屏首屏与流畅交互：

1. **服务端匹配入口并返回对应 HTML Shell**：
   - `GET /`：未登录返回极简落地页/登录页；已登录返回 `302 /admin/`。
   - `GET /s/<slug>/` 与 `GET /s/<slug>/v/<version>/`：服务端先校验项目存在性、撤回状态与访问权限。未通过验证直接返回 **Gate 壳**（HTTP `401`/`403`/`404`/`410`），不泄露原型文件清单与版本历史；通过后返回 **Viewer Shell** 并在 `<script type="application/json" id="devsite-bootstrap">` 注入当前项目元数据、可选版本列表、沙箱模式与当前用户是否拥有管理员权限。
   - `GET /l/<shareToken>`：服务端解析 `share_links` 表，校验是否过期/吊销；有效则按该链接绑定的版本与权限返回 Gate 壳或 Viewer Shell（不暴露项目其他未授权版本）。
   - `GET /admin/` 与 `GET /admin/*`：服务端校验 Admin HttpOnly Session Cookie；未登录 `302` 至 `/`；已登录返回 **Admin Shell**。
   - `devsite local` 根路径 `GET /`：仅绑定 `127.0.0.1` 回环地址，直接返回 **Local Mode Shell**。
2. **前端轻量路由（History API）**：
   - Admin 内部子路由：`/admin/projects`、`/admin/projects/:slug`（子 Tab：`versions` / `files` / `links` / `comments`）、`/admin/upload`、`/admin/settings`（子 Tab：`tokens` / `system` / `storage` / `audit`）。
   - Viewer Shell 默认不篡改地址栏，仅在用户主动切换版本时通过 `history.pushState` 更新 `/s/<slug>/v/<version>/`；切换视口预设与批注开关不强制写 URL，避免污染分享链接（可选支持 `?vp=mobile` 初始视口参数）。

### 1.4 暗亮双主题 CSS 设计 Token

默认跟随系统 `prefers-color-scheme`，支持右上角或设置页手动切换（`system` / `light` / `dark`），持久化于 `localStorage.getItem("devsite:theme")`。在 `<head>` 顶部通过一段 ≤ 200 字节的同步脚本写入 `document.documentElement.dataset.theme`，彻底避免首屏白闪（FOUC）。

> **视觉克制原则**：预览壳与工作台本身保持低饱和中性色（Slate/Zinc 色系），把视觉焦点完全让给用户设计的原型内容。

```css
/* web/src/shared/tokens.css */
:root {
  /* 字体与排版（纯系统字体栈，零外网请求） */
  --ds-font-sans: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC",
    "Hiragino Sans GB", "Microsoft YaHei", system-ui, sans-serif;
  --ds-font-mono: ui-monospace, SFMono-Regular, "JetBrains Mono", Menlo,
    Consolas, monospace;

  --ds-text-xs: 11px;
  --ds-text-sm: 12px;
  --ds-text-base: 14px;
  --ds-text-lg: 16px;
  --ds-text-xl: 20px;
  --ds-leading-tight: 1.3;
  --ds-leading-normal: 1.5;

  /* 间距与尺寸 */
  --ds-space-1: 4px;
  --ds-space-2: 8px;
  --ds-space-3: 12px;
  --ds-space-4: 16px;
  --ds-space-5: 20px;
  --ds-space-6: 24px;
  --ds-space-8: 32px;
  --ds-toolbar-h: 44px;

  /* 圆角 */
  --ds-radius-xs: 4px;
  --ds-radius-sm: 6px;
  --ds-radius-md: 10px;
  --ds-radius-lg: 14px;
  --ds-radius-pill: 9999px;

  /* 过渡动效（配合 prefers-reduced-motion 降级） */
  --ds-ease: cubic-bezier(0.2, 0.8, 0.2, 1);
  --ds-dur-fast: 120ms;
  --ds-dur-base: 180ms;
  --ds-dur-slow: 260ms;

  /* 层级 */
  --ds-z-canvas: 10;
  --ds-z-annot: 20;
  --ds-z-toolbar: 40;
  --ds-z-drawer: 50;
  --ds-z-modal: 70;
  --ds-z-toast: 90;
}

/* 亮色主题（默认） */
:root,
:root[data-theme="light"] {
  --ds-bg-app: #f6f7f9;
  --ds-bg-canvas: #eceff3;
  --ds-bg-surface: #ffffff;
  --ds-bg-surface-hover: #f2f4f7;
  --ds-bg-glass: rgba(255, 255, 255, 0.86);
  --ds-bg-backdrop: rgba(15, 23, 42, 0.36);

  --ds-border: #e2e6ec;
  --ds-border-strong: #cbd2dc;
  --ds-border-glass: rgba(15, 23, 42, 0.1);

  --ds-text-primary: #0f172a;
  --ds-text-secondary: #475569;
  --ds-text-muted: #64748b;
  --ds-text-on-accent: #ffffff;

  --ds-accent: #2563eb;
  --ds-accent-hover: #1d4ed8;
  --ds-accent-soft: #eff6ff;

  --ds-success: #15803d;
  --ds-success-soft: #f0fdf4;
  --ds-warning: #b45309;
  --ds-warning-soft: #fffbeb;
  --ds-danger: #b91c1c;
  --ds-danger-soft: #fef2f2;

  --ds-shadow-sm: 0 1px 2px rgba(15, 23, 42, 0.06);
  --ds-shadow-float: 0 8px 28px rgba(15, 23, 42, 0.12),
    0 2px 6px rgba(15, 23, 42, 0.06);
  --ds-shadow-device: 0 18px 48px rgba(15, 23, 42, 0.14);
}

/* 暗色主题 */
:root[data-theme="dark"] {
  --ds-bg-app: #0c0e12;
  --ds-bg-canvas: #11141a;
  --ds-bg-surface: #171b22;
  --ds-bg-surface-hover: #1f252f;
  --ds-bg-glass: rgba(23, 27, 34, 0.84);
  --ds-bg-backdrop: rgba(0, 0, 0, 0.58);

  --ds-border: #262c36;
  --ds-border-strong: #37404e;
  --ds-border-glass: rgba(255, 255, 255, 0.1);

  --ds-text-primary: #f1f5f9;
  --ds-text-secondary: #cbd5e1;
  --ds-text-muted: #94a3b8;
  --ds-text-on-accent: #ffffff;

  --ds-accent: #3b82f6;
  --ds-accent-hover: #60a5fa;
  --ds-accent-soft: rgba(59, 130, 246, 0.16);

  --ds-success: #4ade80;
  --ds-success-soft: rgba(74, 222, 128, 0.12);
  --ds-warning: #fbbf24;
  --ds-warning-soft: rgba(251, 191, 36, 0.12);
  --ds-danger: #f87171;
  --ds-danger-soft: rgba(248, 113, 113, 0.12);

  --ds-shadow-sm: 0 1px 2px rgba(0, 0, 0, 0.35);
  --ds-shadow-float: 0 10px 32px rgba(0, 0, 0, 0.48),
    0 2px 8px rgba(0, 0, 0, 0.3);
  --ds-shadow-device: 0 20px 56px rgba(0, 0, 0, 0.55);
}

@media (prefers-color-scheme: dark) {
  :root[data-theme="system"] {
    /* 同步映射上述暗色变量（构建时由脚本自动生成避免重复维护） */
  }
}

@media (prefers-reduced-motion: reduce) {
  :root {
    --ds-dur-fast: 0ms;
    --ds-dur-base: 0ms;
    --ds-dur-slow: 0ms;
  }
}
```

---

## 2. 信息架构与导航图

```mermaid
flowchart TD
  Root["/ (根入口)"] -->|"未登录"| Login["登录与极简说明页"]
  Root -->|"已登录"| Admin["/admin/ (个人工作台)"]
  Login -->|"Session Cookie"| Admin

  subgraph AdminArea["个人工作台 (Admin Dashboard)"]
    Admin --> Projects["项目列表 (卡片 / 列表视图)"]
    Admin --> Upload["Web 拖拽上传 (ZIP / 文件夹)"]
    Admin --> Settings["系统设置"]
    Projects --> Detail["项目详情 (/admin/projects/:slug)"]
    Detail --> TabVer["版本时间线与一键回滚"]
    Detail --> TabFiles["文件清单浏览器 (只读)"]
    Detail --> TabLinks["独立分享链接与有效期"]
    Detail --> TabComments["批注评论管理"]
    Settings --> SetTokens["API Token 管理 (dsk_*)"]
    Settings --> SetSystem["域名与沙箱隔离状态"]
    Settings --> SetStorage["CAS 占用与手动 GC"]
    Settings --> SetAudit["审计日志 (audit_logs)"]
  end

  subgraph ViewerArea["访客预览壳 (Viewer Shell)"]
    ShareLatest["/s/:slug/ (最新版)"] --> AuthCheck{"权限与状态校验"}
    ShareVer["/s/:slug/v/:ver/ (指定版本)"] --> AuthCheck
    ShareShort["/l/:shareToken (独立短链)"] --> AuthCheck
    AuthCheck -->|"需要口令"| GatePwd["口令验证页 (Gate)"]
    AuthCheck -->|"已过期或撤回"| GateErr["过期 / 404 友好态"]
    GatePwd -->|"签发短期 Signed Cookie"| Shell["Viewer Shell 主框架"]
    AuthCheck -->|"放行"| Shell
    Shell --> Toolbar["可收起悬浮胶囊工具栏"]
    Shell --> Sandbox["iframe 沙箱渲染区"]
    Shell --> Annot["透明覆盖层定点批注与抽屉"]
    Shell --> QRModal["纯前端二维码与复制弹窗"]
    Sandbox -->|"子域名隔离模式"| SubOrigin["slug--vN.preview-domain"]
    Sandbox -->|"单域名轻量模式"| RawRoute["/raw/:slug/v/:ver/... (无 same-origin)"]
  end

  subgraph LocalArea["本机守护进程面板 (devsite local)"]
    LocalHome["127.0.0.1:port/ (本地原型列表)"] --> LocalPreview["热重载本地预览 (SSE)"]
    LocalHome --> LocalPush["一键推送到远端与实时日志"]
    LocalHome --> LocalCfg[".devsite.json 状态校验"]
  end

  TabVer -->|"打开线上预览"| ShareLatest
  TabLinks -->|"复制分享链接"| ShareShort
  LocalPush -->|"POST /api/v1/local/publish"| Admin
```

---

## 3. 模块 1：访客原型预览壳（Viewer Shell）

覆盖路由：`/s/<slug>/`、`/s/<slug>/v/<version>/`、`/l/<shareToken>`。

### 3.1 顶部可收起悬浮胶囊工具栏与线框布局

默认采用居中悬浮的玻璃态胶囊工具栏（高度 `44px`，距顶部 `12px`），不遮挡宽屏原型主体，并支持一键收起为顶部中央微手柄（高度 `6px` 展开热区或 `24px` 迷你标签），最大化沉浸预览面积。

**展开态线框图（Desktop 默认）：**

```text
+----------------------------------------------------------------------------------+
|                                                                                  |
|     +----------------------------------------------------------------------+     |
|     | [=] 项目名称  [v3 (当前) v] | [桌][平][手][适应][全屏] | [链][码][评][↓] [^] |     |
|     +----------------------------------------------------------------------+     |
|                                                                                  |
|            +--------------------------------------------------------+            |
|            |                                                        |            |
|            |                  iframe 沙箱原型渲染区                  |            |
|            |                                                        |            |
|            |          (1)  <-- 透明批注覆盖层圆点 (按需开启)         |            |
|            |                                                        |            |
|            |                                                        |            |
|            +--------------------------------------------------------+            |
|                                                                      +---------+ |
|                                                                      | 批注抽屉| |
|                                                                      | (收起态)| |
|                                                                      +---------+ |
+----------------------------------------------------------------------------------+
```

**收起态线框图（沉浸预览）：**

```text
+----------------------------------------------------------------------------------+
|                                    [ v 展开 ]                                    |
|  +----------------------------------------------------------------------------+  |
|  |                                                                            |  |
|  |                           100% 视口原型渲染区                               |  |
|  |                                                                            |  |
|  +----------------------------------------------------------------------------+  |
+----------------------------------------------------------------------------------+
```

工具栏元素与行为规范：

| 控件 | 图标/文案 | 交互说明 |
| --- | --- | --- |
| 项目标识 | 返回图标（仅管理员可见）+ 项目名 | 访客点击无管理入口；若已登录管理员，显示返回 `/admin/projects/:slug` 入口 |
| 版本切换下拉 | `v3 (当前)` / `v2` / `v1` | 列出版本编号、发布时间与简短 changelog；通过独立短链 `/l/<shareToken>` 访问时，若链接锁定版本则仅展示当前版本徽章（禁止越权翻看历史） |
| 视口切换组 | `Desktop 1440` / `Tablet 768` / `Mobile 390` / `自适应` / `全屏` | 切换时平滑过渡 iframe 容器宽度并显示当前像素标尺（如 `390 × 844`），全屏调用 Fullscreen API；移动端隐藏 `1440` 固定框 |
| 复制分享链接 | 链接图标 | 一键复制当前 URL 或固定版本链接（下拉可选“最新版链接 / 当前版本链接”）并弹出轻量 Toast |
| 二维码弹窗 | 二维码图标 | 纯前端 SVG 渲染，方便手机扫码真机预览；提供“下载 PNG/SVG”与“复制链接” |
| 评论批注开关 | 气泡图标 + 未解决数字徽章 | 默认关闭以免干扰点击原型；开启后激活透明批注层（打点模式 / 浏览模式切换）与右侧抽屉 |
| 源码下载开关 | 下载图标 | （Phase 2/3 可选扩展）仅当项目或分享链接开启 `allow_download` 扩展字段时显示，触发 `GET /api/v1/share/.../download` 返回带 `Content-Disposition: attachment` 的 ZIP 包 |
| 收起/展开按钮 | `^` / `v` | 折叠工具栏至顶部边缘，亦支持快捷键 `H` 切换；鼠标悬停顶部 12px 感应区微显提示 |

> 工具栏在**桌面端**若水平空间不足（如窗口宽度 < 960px），自动将次要操作（二维码、下载、版本说明）收纳进 `...` 更多菜单。

### 3.2 iframe 隔离渲染机制

原型属于用户上传的不可信 HTML/JS/CSS 集合，**绝不可与管理后台 `/admin/` 同源执行**，否则任意原型脚本均可读取管理 Cookie 或伪造 `/api/v1/` 请求。系统支持两种沙箱渲染模式：

| 维度 | 子域名隔离模式（生产推荐） | 单域名轻量模式（零 DNS 默认回退） |
| --- | --- | --- |
| 原型加载源 | `https://<slug>--v<ver>.<preview-domain>/<entry>` | `https://<host>/raw/<slug>/v/<ver>/<entry>` |
| 源隔离强度 | 独立 Origin（不同站点/子域），浏览器级同源策略隔离 | 同主域路径隔离 + iframe `sandbox` **禁止 `allow-same-origin`**（赋予 opaque `null` origin） |
| iframe `sandbox` 属性 | `allow-scripts allow-forms allow-downloads allow-popups allow-modals allow-same-origin`（可安全启用同源 `localStorage`/Fetch） | `allow-scripts allow-forms allow-downloads`（**严禁**添加 `allow-same-origin`，严禁同时放开 `allow-top-navigation`） |
| 管理后台 Cookie 防护 | Cookie 绑定主域（无泛域名），子域无法访问 | `null` origin 无法读取 `document.cookie`、无法携带 SameSite Cookie 发起 `/api/v1/` 写请求 |
| CSP 响应头 | 允许原型自身静态资源与按需白名单脚本；`frame-ancestors 'self' https://<host>` | `default-src 'self' 'unsafe-inline' 'unsafe-eval' data: blob:; connect-src 'none'; object-src 'none'; base-uri 'self'; frame-ancestors 'self'`（可根据项目策略放宽外部图片，默认锁死回源 API） |
| 原型内 `localStorage` / Cookie | 正常可用（限定在独立子域内） | 浏览器会阻断（抛 `SecurityError`），需在文档中提示 |
| 推荐场景 | 公网部署、支持泛域名 DNS 与 AutoTLS | 本机预览、内网单 IP、临时分享、无泛域名配置 |

**无 `allow-same-origin` 时的兼容性策略：**

1. **缩放与视口居中**：视口切换完全在宿主 Viewer Shell 的外层容器（`div.ds-viewport-frame`）控制 `width` / `height` 与 `transform: scale(...)`，不依赖读取或修改 iframe 内部 `body` 尺寸。当选择 `Desktop 1440` 且用户浏览器窗口仅 `1200px` 宽时，容器按 `scale = availableWidth / 1440` 等比缩放并保持居中。
2. **多页 HTML / Axure 原型与 SPA 路由兼容**：
   - **静态多页 / Axure**：原型文件通常通过相对路径（`page2.html`、`./resources/css/...`）跳转。服务端 `/raw/<slug>/v/<ver>/` 路由必须以**尾斜杠目录**作为根路径（缺失尾斜杠时 `301` 补全），确保浏览器正确解析相对路径。Axure 内部依赖同源 `location.hash` / `iframe` 通信，若发现被 opaque origin 阻断，在项目详情页与上传提示中引导切换“子域名隔离模式”。
   - **SPA（React/Vue/Hash 或 History 路由）**：推荐构建时使用 Hash 路由或相对 `base: "./"`。对于 History 路由，服务端在 `/raw/<slug>/v/<ver>/<unknown-path>` 未命中真实文件且请求 `Accept` 含 `text/html`、扩展名非静态资源时，回退返回该版本的 `entry`（默认 `index.html`）；静态资源缺失则严格返回 `404`（防止返回 HTML 导致 `MIME type` 报错）。
3. **可选 `postMessage` 协议**：宿主不主动侵入原型 DOM。若开发者希望向预览壳同步当前子页面标题/路径，可自愿在原型内发送 `window.parent.postMessage({ type: "devsite:route", path, title }, "*")`，宿主严格校验消息来源 `event.source === iframe.contentWindow` 与 JSON 字段白名单/长度后更新展示（绝不作为权限依据）。

### 3.3 访问保护与异常状态页（Gate & Error States）

所有异常与受保护态均采用极简居中卡片布局，风格与主站暗亮主题一致，**不暴露系统堆栈、文件系统路径或内部 ID**：

```text
+--------------------------------------------------+
|                                                  |
|                    [ 锁图标 ]                     |
|                受保护的产品原型                   |
|             "移动端改版 v3" 需要口令              |
|                                                  |
|        +--------------------------------+        |
|        | 请输入访问口令             [👁] |        |
|        +--------------------------------+        |
|        [          验证并查看            ]        |
|                                                  |
|         提示：错误次数过多将暂时冷却 60 秒        |
+--------------------------------------------------+
```

| 状态场景 | HTTP 状态 | 页面文案与交互要点 |
| --- | --- | --- |
| 口令保护门禁 | `401` | 展示项目标题（若允许公开）或仅显示“受保护原型”、口令输入框（显隐切换）、错误提示与限流倒计时；验证成功后 `POST /api/v1/public/verify` 下发 HMAC 绑定作用域的短期 `HttpOnly; SameSite=Lax` Signed Cookie（`devsite_access_<projectId>`，`Path=/`，服务端仅在预览/评论路由校验）并原地刷新加载 Viewer Shell |
| 链接已过期 | `410` | 友好提示“该分享链接已于 YYYY-MM-DD HH:mm 过期，请联系发布者获取新链接”，隐藏一切原型元数据与历史版本 |
| 404 / 已撤回 / 私有未授权 | `404` | 统一显示“未找到该原型或链接已撤回”，不区分“不存在”与“无权访问”，避免枚举项目 slug |
| 加载骨架态 | `200` | iframe `load` 触发前展示与当前视口尺寸一致的柔和骨架屏（shimmer，遵循 `prefers-reduced-motion`），避免白屏跳闪；超过 8s 未触发 `load` 时提示“加载较慢，点击重试或在新窗口打开” |
| 入口文件缺失 / 沙箱错误 | `200` (前端兜底) | 捕获 `error` / 服务端校验 `entry` 缺失时，在画布内显示明确错误卡片（如“未找到入口文件 `index.html`，请检查 `.devsite.json` 的 `entry` 配置”） |

### 3.4 轻量级定点批注与评论交互

为保证原型 100% 原始保真，批注系统**严禁侵入、注入或修改原型 DOM**。全部打点均绘制在位于 iframe 之上的独立透明覆盖层（`div.ds-annot-overlay`）内。

**双模式交互：**
- **浏览模式（默认）**：覆盖层 `pointer-events: none`，所有点击、滚动、拖拽直接穿透给原型 iframe。已存在的批注圆点（pin）仅保留节点自身 `pointer-events: auto`，悬浮显示摘要气泡，点击打开右侧抽屉并高亮对应条目。
- **打点模式（工具栏开启“批注”）**：覆盖层 `pointer-events: auto`、光标变为十字准星（顶部显示轻提示“点击画面添加批注，按 Esc 退出”）。点击任意位置后记录归一化相对坐标并弹出内联输入卡片：
  - `anchor_x = clamp((clientX - iframeRect.left) / iframeRect.width, 0, 1)`（保留 4 位小数）
  - `anchor_y = clamp((clientY - iframeRect.top) / iframeRect.height, 0, 1)`（保留 4 位小数）

**与 `comments` 表的数据映射（对齐 v1 规范 DDL）：**

| 字段 | 含义 | 说明 |
| --- | --- | --- |
| `id` | 评论主键 | 服务端生成 |
| `project_id` / `version_id` | 所属项目与版本 | 绑定具体版本，避免新版本改版后旧图钉错位 |
| `page_path` | 关联页面标签 | 子域名模式或 `postMessage` 可用时自动填入，否则由用户可选填（如“首页 / 登录弹窗”；v1 可选附带视口提示如 `?vp=mobile`） |
| `anchor_x` / `anchor_y` | 归一化相对坐标 | 范围 `0.0000`–`1.0000`，保证不同分辨率屏幕缩放后图钉相对位置一致 |
| `author_name` | 昵称 | 访客免登录评论时本地记住昵称（`localStorage`）；作者本人标记徽章 |
| `body` | 评论正文 | 纯文本渲染，**严禁 `innerHTML` / 任意 HTML 解析** |
| `resolved` | 解决状态 | SQLite 布尔整型 `0`（待处理）/ `1`（已解决）；作者与 Admin 可一键切换 |
| `created_at` | 创建时间戳 | ISO 8601 UTC，前端格式化为相对时间 |

> **可选扩展字段（Phase 2/3）**：v1 规范表不含独立的 `viewport_preset` 与 `resolved_at` 列；如后续支持严格按视口回放与解决时间审计，可在迁移脚本中按需新增。

**右侧批注抽屉能力：**
- 筛选标签：`全部` / `待处理 (resolved=false)` / `已解决 (resolved=true)`。
- 按图钉序号双向联动：点击抽屉卡片高亮对应画布圆点；若 `page_path` 附带视口提示，可快捷切换至对应视口查看。
- 访客评论需经过服务端速率限制与基础长度校验（如 ≤ 1000 字符）；管理员可随时关闭单项目的评论功能或删除垃圾评论。

> **单域名沙箱模式优雅降级**：在未启用子域名隔离、iframe 无 `allow-same-origin` 的模式下，浏览器同源策略禁止宿主读取 iframe 内部 `scrollTop`、`scrollHeight` 以及跳转后的子路由 URL。此时做如下透明降级：
> 1. `anchor_x` / `anchor_y` 始终相对于**当前可见 iframe 视口框**定位（而非整页长滚动坐标）；
> 2. 新建批注气泡内提供轻量可选输入框“页面/位置备注（如：订单确认页下拉）”，替代自动读取 `location.pathname`；
> 3. 若用户启用了可选的 `devsite:route` `postMessage` 上报，则自动填充页面标签并按路由分组筛选；
> 4. UI 在打点模式提示栏用一句话说明“当前为单域名隔离模式，批注坐标锚定当前可视区域”。

---

## 4. 模块 2：个人工作台（Admin Dashboard）

覆盖路由：`/admin/`（需有效的 HttpOnly + `SameSite=Lax` Admin Session Cookie）。

### 4.1 原型项目卡片 / 列表视图

工作台以“快速找到原型、一眼看清状态、一步复制链接”为核心设计目标：

```text
+----------------------------------------------------------------------------------+
| DevSite   [项目] [上传发布] [设置]                   [🔍 搜索项目...]  [☾] [退出] |
+----------------------------------------------------------------------------------+
|                                                                                  |
|  全部原型 (8)    [公开 v] [排序: 最近更新 v]          [▦ 卡片 | ☰ 列表]  [+ 上传] |
|                                                                                  |
|  +---------------------------+  +---------------------------+  +---------------+ |
|  | [缩略/首字母色块]   v3 ●   |  | [缩略/首字母色块]   v7 ●   |  |               | |
|  | 移动端改版原型             |  | 计费中心后台              |  |   拖拽 ZIP    | |
|  | mobile-redesign           |  | billing-console           |  |   或文件夹    | |
|  | 🔒 口令保护 · 128 浏览     |  | 🌐 公开 · 42 浏览          |  |   快速发布    | |
|  | 2 小时前 · 2 条待处理批注  |  | 昨天 · 无待处理批注        |  |               | |
|  | [预览] [复制] [发布] [•••] |  | [预览] [复制] [发布] [•••] |  |               | |
|  +---------------------------+  +---------------------------+  +---------------+ |
|                                                                                  |
+----------------------------------------------------------------------------------+
```

- **视图切换**：卡片视图（默认，适合快速辨识视觉原型）与紧凑列表视图（适合项目超过 20 个时批量检索），偏好持久化至 `localStorage`。
- **状态徽章**：
  - 线上状态：`已发布`（绿点）/ `草稿/未发布`（灰点）/ `已撤回`（红框）。
  - 访问模式：`公开 (public)` / `口令保护 (password)` / `Token/短链 (token)`。
  - 待处理批注角标：当 `resolved=0` 的待处理评论 > 0 时显示计数，点击直达批注 Tab。
- **实时搜索与筛选**：按项目名、`projectSlug`、备注防抖过滤；支持按访问模式、是否有未解决批注、最近更新/总浏览量排序。
- **快捷操作栏**：`打开预览`（新标签打开 `/s/<slug>/`）、`复制链接`、`发布新版本`（跳转上传或唤起弹窗）、`设置口令`（快捷弹窗，无需进详情页）、`•••`（查看详情、撤回、删除）。

### 4.2 项目详情与版本时间线

点击任意项目进入 `/admin/projects/:slug`，顶部展示项目标题、当前线上版本号、实时分享地址复制条与访问策略快捷开关，下方分为 4 个 Tab：

1. **版本时间线（Versions）**：
   - 倒序展示 `versions` 列表：版本号（如 `v3`）、线上徽章（`LIVE`）、发布来源标签（`CLI` / `AGY 插件` / `Web 上传`）、发布时间、`file_count`、`total_bytes`、`changelog`（纯文本渲染）。
   - 单行操作：`预览此版本`（`/s/<slug>/v/<ver>/`）、`设为线上版 / 回滚`（弹出轻量二次确认，明确提示切换影响范围，原子更新 `projects.active_version_id`）、`下载 ZIP`、`查看文件`、`删除旧版本`（当前线上版不可直接删除，防止断链）。
2. **文件清单浏览器（Files）**：
   - 基于 `version_files` 与 `blobs` 元数据渲染只读树形/平铺清单（支持路径搜索）。
   - 展示字段：相对路径、MIME 类型、大小、SHA-256 短哈希（标示是否命中 CAS 去重复用）。
   - 右侧只读预览区：文本/JSON/CSS/JS/SVG 等以纯文本 `<pre>`（带安全转义）或独立沙箱展示；图片直接通过 `GET /api/v1/blobs/:hash`（含 `X-Content-Type-Options: nosniff`）预览；HTML 文件**绝不在 Admin 同源内联渲染**，提供“在沙箱预览壳中打开”链接。
3. **独立分享链接（Share Links）**：
   - 管理 `share_links` 表：创建面向特定评审对象的独立短链 `/l/<shareToken>`。
   - v1 核心可配置项：绑定模式（跟随最新版 / 锁定某历史版本）、有效期（`24h` / `7d` / `30d` / 自定义 / `永久`）、吊销状态；列表展示访问次数、状态（有效/已过期/已吊销）及一键复制二维码、一键吊销按钮。
   - Phase 2/3 可选扩展项：备注标签（如“给客户张总”）、独立口令、是否允许源码下载（`allow_download`）、是否允许评论、最后访问时间（需同步扩展 `share_links` 表列）。
4. **批注评论管理（Comments）**：
   - 跨版本汇总该项目评论，支持按版本、解决状态（`resolved=false` / `resolved=true`）过滤；支持标记已解决、重新打开、跳转对应版本预览并定位到该图钉。

### 4.3 Web 端拖拽上传原型

作为 `devsite publish` CLI 与 AGY 插件（`devsite_publish`）的零安装补充，提交目标为 `POST /api/v1/publish/archive`（`multipart/form-data`）。

- **输入方式**：
  - 拖拽或选择 `.zip` 压缩包；
  - 拖拽或选择整个本地文件夹（通过 `webkitdirectory` / `DataTransferItem.webkitGetAsEntry()` 递归读取后在客户端按相对路径提交，或提示压缩为 ZIP；大目录优先引导使用 `devsite publish` 享受 CAS 增量去重）。
- **上传前客户端校验（Preflight Checklist）**：
  1. **体积与文件数预检**：校验 ZIP 体积与文件数上限（读取服务端 bootstrap 配置，默认压缩包 `100 MiB` / 解压总量 `200 MiB` / 单文件 `50 MiB` / `5,000` 文件），超限即时拦截。
  2. **敏感与冗余文件自动剔除/告警**：扫描并默认忽略或警告 `.env*`、`.git/`、`node_modules/`、`*.pem`、`*.key`、`.DS_Store`、`credentials.json`；若检测到疑似私钥/环境变量文件，阻断勾选并提示原因。
  3. **入口文件检查**：确认根目录或指定 `entry`（默认 `index.html`）存在；若缺失则标黄告警，提示是否选择子目录作为 `rootDir`（如 `dist/`）。
  4. **ZIP 魔数校验**：仅校验前 4 字节为 `PK\x03\x04` 等合法 ZIP 签名，防止误传其他格式（服务端仍严格执行 Zip-Slip 与解压炸弹防御）。
- **上传表单与进度反馈**：
  - 目标项目（新建填写 `projectSlug` / 已有项目下拉选择，新建时实时校验 slug 规则 `^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`）；
  - 版本说明（`changelog`，可选）；
  - 初始访问模式（沿用项目默认或覆盖：`public` / `password` / `token`）；
  - **进度条**：使用 `XMLHttpRequest.upload.onprogress` 展示实时上传百分比、速率与阶段文案（`校验文件 -> 上传压缩包 -> 服务端解包与 CAS 入库 -> 切换线上版本`）；
  - 成功后弹出简洁交付卡片：线上 URL、版本编号、本次新增/复用的 `blobs` 数量、`复制链接` / `查看二维码` / `立即预览`。

### 4.4 设置页（Settings）

分为四个清晰的设置分区：

| 分区 | 核心内容与交互 |
| --- | --- |
| **API Token 管理**（`api_tokens`） | 用于 `devsite login` 与 AGY 插件 `devsite mcp` 鉴权。支持填写名称、可选有效期（30d / 90d / 1y / 永久）、生成 `dsk_<token>`。**明文 Token 仅在创建成功弹窗内展示一次**，附一键复制与安全提示（关闭弹窗后服务端仅保留哈希与前缀如 `dsk_a1b2...`，不可再次查看）。列表支持查看创建时间、最近使用时间、一键吊销。 |
| **域名与沙箱状态**（只读诊断） | 显示当前站点访问 URL、预览沙箱运行模式徽章（`子域名隔离模式` 绿 / `单域名轻量回退` 琥珀色）、预览域名配置、HTTPS/TLS 状态及简要配置指引。不在此处在线修改底层网络监听配置，避免误操作失联。 |
| **CAS 存储与手动 GC** | 展示 `blobs` 对象总数、逻辑总大小（去重前）、物理磁盘占用（去重后）、去重节省比例及当前可回收孤儿对象预估（`dry-run`）。提供“执行垃圾回收 (GC)”按钮（二次确认后异步触发，展示回收文件数与释放字节数）。 |
| **审计日志**（`audit_logs`） | 只读分页表格，支持按操作类型（`publish` / `rollback` / `token.create` / `token.revoke` / `share.create` / `share.revoke` / `access.update` / `auth.fail` / `gc.run`）、项目 slug、时间范围筛选；展示操作者来源（Admin UI / CLI / MCP / Visitor）、IP 脱敏记录与摘要（**严禁记录口令与 Token 明文**）。 |

---

## 5. 模块 3：本机守护进程面板（Local Mode UI）

由 `devsite local` 启动，默认仅监听 `127.0.0.1` 随机或配置端口（如 `http://127.0.0.1:4173/`），服务于**本地设计与发布前验证**，主打极简、即时反馈。

```text
+----------------------------------------------------------------------------------+
| devsite local   ● 热重载已连接 (SSE)                        [+ 添加目录] [☾]     |
+----------------------------------------------------------------------------------+
|                                                                                  |
|  mobile-redesign   [本地预览 ↗]  [一键推送到远端]                                 |
|  ~/prototypes/mobile-redesign  ·  入口: index.html  ·  远端: dev.example.com     |
|  .devsite.json: ✓ 有效   默认策略: 口令 (7d)   状态: 本地有 3 处未推送变更        |
|                                                                                  |
|  billing-console   [本地预览 ↗]  [已同步 · 再次推送]                              |
|  ~/prototypes/billing-console  ·  入口: dist/index.html  ·  buildCmd: npm run build |
|  .devsite.json: ⚠ 未配置 remote（点击引导配置）                                  |
|                                                                                  |
|  --- 实时推送日志 (mobile-redesign) -------------------------------------------- |
|  [16:40:01] 扫描 42 个文件，忽略 2 项 (.env, .DS_Store)                          |
|  [16:40:01] 计算 SHA-256 完成，远端已命中 38 个 Blob，需上传 4 个 (112 KB)       |
|  [16:40:02] ✓ 发布成功 v4 -> https://dev.example.com/s/mobile-redesign/ [复制]   |
+----------------------------------------------------------------------------------+
```

核心交互设计：

1. **本地原型列表与 `.devsite.json` 状态**：
   - 展示守护进程管理的本地目录、`projectSlug`、`remote`、`rootDir`、`entry`、`buildCmd`、`ignore`、`defaultAccess`、`defaultTTL` 解析结果（严格标注 `.devsite.json` 不保存密钥/Token）。
   - 校验异常时以醒目但克制的徽章提示（如 `缺少 index.html`、`JSON 格式错误`、`未绑定远端`、`本机未登录 CLI Token`），提供修复指引。
2. **实时热重载 SSE 状态指示**：
   - 订阅本机 `GET /api/v1/local/events`（Server-Sent Events）。
   - 状态指示灯：`● 已连接`（绿）/ `◌ 重连中`（琥珀呼吸，遵循 reduced-motion）/ `○ 已暂停`（灰）。
   - 当被监控目录内非忽略文件发生变化时，自动推送变更计数（如 `本地有 3 处未推送变更`）并向已打开的**本地预览页**广播 `reload` 信号实现秒级刷新。
   - 远端托管站点与生产访客预览壳**不会**注入任何 SSE 热重载脚本。
3. **一键推送与实时日志流**：
   - 点击 `一键推送到远端` 弹出轻量确认框：填写 `changelog`、可选覆盖本次访问模式（`public` / `password` / `token`）与 `TTL`、若配置了 `buildCmd` 则显示“推送前执行构建命令”开关。
   - 推送期间底部展开终端风等宽日志流（通过 SSE/ReadableStream 接收步骤事件：`[build]` -> `[scan & ignore]` -> `[hash]` -> `[negotiate CAS]` -> `[upload missing]` -> `[commit]`），完成后高亮显示可分享链接与二维码入口，并支持一键打开。

---

## 6. 核心交互时序图

### 6.1 访客访问受口令保护的原型

```mermaid
sequenceDiagram
  actor Visitor as 访客浏览器
  participant Server as devsite serve
  participant DB as SQLite (projects/share_links)
  participant Sandbox as iframe 沙箱源

  Visitor->>Server: GET /s/mobile-redesign/
  Server->>DB: 查询项目状态与访问模式
  DB-->>Server: access_mode=password, active_version=v3
  Server-->>Visitor: 401 Gate Shell (口令验证页，不含文件清单)

  Visitor->>Visitor: 输入访问口令
  Visitor->>Server: POST /api/v1/public/verify (slug, password)
  Server->>DB: 限流检查并校验口令哈希
  DB-->>Server: 校验通过
  Server-->>Visitor: 200 OK + Set-Cookie (devsite_access_<projectId>, Path=/, HMAC 绑定作用域)

  Visitor->>Server: GET /s/mobile-redesign/ (携带 Signed Cookie)
  Server-->>Visitor: 200 Viewer Shell (bootstrap JSON + 工具栏)
  Visitor->>Sandbox: 加载原型 iframe (子域名源 或 /raw/ 无 same-origin)
  Sandbox->>Server: 请求入口与静态资源
  Server-->>Sandbox: 返回 CAS 文件 + 严格 CSP 响应头
  Sandbox-->>Visitor: 渲染完成，隐藏骨架屏
```

### 6.2 访客提交定点评论与作者查看 / 解决

```mermaid
sequenceDiagram
  actor Visitor as 访客 (Viewer Shell)
  participant Overlay as 透明批注覆盖层
  participant API as devsite serve (/api/v1)
  participant DB as SQLite (comments)
  actor Author as 作者 (Admin / Viewer)

  Visitor->>Overlay: 开启批注模式并点击画布坐标
  Overlay->>Overlay: 计算归一化 anchor_x / anchor_y
  Visitor->>Overlay: 填写评论正文 (body) 与昵称 (可选填 page_path)
  Overlay->>API: POST /api/v1/projects/:slug/comments
  API->>DB: 速率校验并写入 comments (resolved=0)
  DB-->>API: 返回新评论记录
  API-->>Overlay: 201 Created
  Overlay-->>Visitor: 画布新增编号图钉并更新抽屉计数

  Author->>API: GET /api/v1/projects/:slug/comments?resolved=false
  API->>DB: 查询待处理评论
  DB-->>API: 返回评论列表
  API-->>Author: 展示列表与对应版本/页面标记
  Author->>API: PATCH /api/v1/projects/:slug/comments/:id ({"resolved": true})
  API->>DB: 更新 resolved=1
  DB-->>API: 更新成功
  API-->>Author: 200 OK，图钉切换为已解决样式
```

### 6.3 管理员在 Web 端上传新版本与一键回滚

```mermaid
sequenceDiagram
  actor Admin as 管理员 (Admin UI)
  participant Browser as 客户端预检与上传
  participant API as devsite serve (/api/v1)
  participant CAS as CAS 存储 (blobs)
  participant DB as SQLite (versions/audit_logs)

  Admin->>Browser: 拖拽 ZIP 包或文件夹
  Browser->>Browser: 体积/魔数/敏感文件(.env/.git)/entry 校验
  Browser->>API: POST /api/v1/publish/archive (携带 Session Cookie + CSRF)
  API->>API: 防 Zip-Slip 与解压炸弹限制，流式计算 SHA-256
  API->>CAS: 仅落盘缺失的 Blob 对象
  CAS-->>API: Blob 持久化完成
  API->>DB: 事务写入 versions / version_files / 更新 active_version / audit_logs
  DB-->>API: 返回新版本 v4
  API-->>Browser: 201 Created (v4 元数据与分享 URL)
  Browser-->>Admin: 展示交付卡片 (URL/二维码/去重统计)

  Admin->>API: POST /api/v1/projects/:slug/versions/3/rollback
  API->>DB: 原子切换 active_version_id=v3 并写入 audit_logs
  DB-->>API: 切换成功
  API-->>Admin: 200 OK，时间线更新 LIVE 徽章
```

---

## 7. 可访问性、移动端适配与前端安全清单

### 7.1 键盘快捷键

所有全局快捷键在焦点位于 `<input>`、`<textarea>`、`<select>` 或 `[contenteditable]` 内时自动禁用，避免干扰输入。

| 作用域 | 快捷键 | 动作 |
| --- | --- | --- |
| Viewer Shell | `H` | 收起 / 展开悬浮工具栏 |
| Viewer Shell | `1` / `2` / `3` / `4` | 切换视口：Desktop 1440 / Tablet 768 / Mobile 390 / 自适应 |
| Viewer Shell | `F` | 切换全屏模式 |
| Viewer Shell | `C` | 开启 / 关闭批注抽屉 |
| Viewer Shell | `Q` | 打开 / 关闭二维码弹窗 |
| Viewer Shell | `Esc` | 依次退出：关闭弹窗 -> 退出打点模式 -> 收起批注抽屉 |
| Admin Dashboard | `/` 或 `Cmd/Ctrl + K` | 聚焦项目搜索框 |
| Admin Dashboard | `Esc` | 关闭当前弹窗/抽屉 |

> 注意：当用户点击进入 iframe 内部后，键盘事件归属子文档，跨域/沙箱隔离下宿主无法捕获 iframe 内按键。用户点击工具栏或覆盖层即可恢复宿主快捷键。

### 7.2 可访问性与视觉对比度

- **对比度**：亮暗双主题下正文与主背景对比度均 ≥ `4.5:1`，次要辅助文案 ≥ `4.5:1`，按钮边框/图标与聚焦环 ≥ `3:1`（WCAG 2.1 AA）。
- **语义与 ARIA**：工具栏使用 `<header role="toolbar">`、抽屉使用 `role="dialog" aria-modal="false"`、弹窗使用 `aria-modal="true"` 并锁定 Tab 焦点循环；所有纯图标按钮必须提供中文 `aria-label` 与悬浮 `title`。
- **状态不仅依赖颜色**：访问模式、热重载连接状态、批注状态均同时使用**图标/文字 + 颜色**表达（如 `● 已解决` 而非仅绿点）。
- **焦点可见与动效尊重**：全局保留 `:focus-visible` 2px `--ds-accent` 外轮廓；`prefers-reduced-motion: reduce` 时将所有过渡时长归零并禁用呼吸动画。

### 7.3 移动端适配规则

- **触控热区**：移动端（`< 768px`）所有工具栏图标、图钉触控包裹层与列表操作按钮最小点击区域 ≥ `44 × 44 px`（视觉图标可维持 18px）。
- **Viewer Shell 窄屏策略**：
  - 视口 `< 640px` 时自动默认进入 `自适应`（100% 宽度）模式，隐藏无意义的 `Desktop 1440` 预设（仍保留在“更多”菜单供横屏查看）；
  - 悬浮工具栏精简为：项目短名 + 版本号 + 复制 + 更多（收纳二维码、批注、下载）；
  - 批注抽屉与二维码弹窗自动切换为**底部抽屉（Bottom Sheet）**，支持拖拽关闭与安全区适配（`padding-bottom: env(safe-area-inset-bottom)`）。
- **Admin Dashboard 窄屏策略**：顶部导航折叠为简洁标签栏，表格（版本、日志、Token）横向可滚动或降级为紧凑卡片。

### 7.4 前端安全清单

| 风险项 | 强制防御措施 |
| --- | --- |
| **原型脚本窃取后台 Cookie（XSS 逃逸）** | 单域名模式严禁给 iframe 添加 `allow-same-origin`；禁止 `allow-top-navigation`；推荐生产开启子域名隔离；Admin Session Cookie 设置 `HttpOnly; SameSite=Lax; Secure`（HTTPS 下）。 |
| **Admin / Viewer 宿主 XSS** | 项目名、文件名、`changelog`、评论正文、`audit_logs` 一律作为纯文本节点渲染；严禁使用 `dangerouslySetInnerHTML` / `innerHTML` 拼接用户数据；模板注入 bootstrap JSON 时使用 Go `encoding/json` 并转义 `<`、`>`、`&`（或 `html/template` 安全上下文）。 |
| **纯前端二维码与离线隐私** | 二维码完全在客户端生成 SVG/Canvas，**零第三方二维码 API 调用**，防止私密分享 URL 外泄；页面零外网字体/分析脚本。 |
| **CSRF 与 DNS Rebinding** | 所有 Admin 写请求（`POST`/`PATCH`/`DELETE`）强制校验自定义 Header（如 `X-DevSite-CSRF`）及 `Origin` / `Sec-Fetch-Site` 同源策略；`devsite local` 仅绑 `127.0.0.1` 并严格校验 `Host` 与 `Origin` 白名单，防止恶意网页攻击本机守护进程。 |
| **SVG / 静态文件下载嗅探** | 文件浏览器中 SVG、HTML 等不可信文件禁止直接同源内联渲染；`/api/v1/blobs/:hash` 预览响应携带 `X-Content-Type-Options: nosniff`，下载接口携带 `Content-Disposition: attachment` 与 `sandbox` CSP。 |
| **`postMessage` 伪造** | 宿主仅接收来自当前预览 iframe（`event.source === iframe.contentWindow`）的 `devsite:route` 消息，严格校验字段类型、长度与路径格式（禁止 `javascript:` URI）。 |
| **凭据卫生与 `localStorage`** | `localStorage` 仅允许存储非敏感 UI 偏好（主题、列表/卡片视图、评论昵称、工具栏折叠态）；**严禁**将 `dsk_<token>`、管理员口令或访问口令写入 `localStorage` / `sessionStorage` / URL 查询参数。 |
| **URL 协议白名单** | 所有外链与跳转渲染前校验协议仅允许 `https:`、`http:` 或相对路径，阻断 `javascript:` / `data:` 注入。 |
| **敏感文件上传前拦截** | Web 拖拽上传在客户端与服务端双重过滤 `.env*`、`.git/`、`node_modules/`、`*.pem`、`*.key` 与符号链接；`.devsite.json` 规范严禁保存任何密钥。 |
