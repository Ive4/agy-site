# 04 - DevSite AGY 原生插件详细设计

> 本文档定义 `devsite` 与 Antigravity (AGY) 深度集成的原生插件完整技术方案，涵盖插件目录规范、跨平台二进制分发与启动包装、严格合规的清单与 MCP 配置、11 个 Go MCP 工具契约、SEP-1865 MCP App 交互看板、Skills / Rules / Hooks 全栈设计，以及本地开发热刷新与凭据安全架构。

---

## 1. 插件总体架构与目录结构

DevSite AGY 插件作为 Antigravity 原生插件分发，默认安装于 `~/.gemini/config/plugins/devsite/`（Antigravity 自动发现并加载，无需额外手动注册）。插件复用统一的 Go 单二进制 `devsite`（Go module：`github.com/devsite/devsite`），通过不同子命令分别承担 **Stdio MCP Server (`devsite mcp`)** 与 **Lifecycle Hooks (`devsite hook ...`)** 职责。

```mermaid
flowchart LR
    subgraph AGY["Antigravity Host"]
        Agent["Agent / Model"]
        Panel["MCP App Iframe (aux_pane / global)"]
        HookRunner["Lifecycle Hook Runner"]
        AuxBrowser["Aux Pane (browserView / fileView)"]
    end

    subgraph Plugin["Plugin Dir (~/.gemini/config/plugins/devsite)"]
        Manifest["plugin.json + mcp_config.json + hooks.json"]
        PromptAssets["skills/devsite-publish + rules/AGENTS.md"]
        GoBin["bin/devsite (Go Single Binary)"]
        AppHTML["Embedded ui://devsite/panel.html"]
    end

    subgraph LocalState["Local Data & Credentials"]
        PluginData["${PLUGIN_DATA} (UI State / Cache / Logs)"]
        UserCreds["~/.devsite/ (credentials.json 0600 + local.db)"]
    end

    subgraph Remote["Remote DevSite Server"]
        API["HTTPS /api/v1/ (Bearer dsk_*)"]
        Preview["/s/{slug}/ & Preview Sandbox"]
    end

    Agent -->|"JSON-RPC stdio (Eager/Lazy Tools)"| GoBin
    Panel -->|"postMessage -> callServerTool (App-only)"| GoBin
    Panel -->|"toggle-aux-pane / openLink"| AuxBrowser
    HookRunner -->|"stdin/stdout camelCase protojson"| GoBin
    GoBin --> AppHTML
    GoBin --> PluginData
    GoBin --> UserCreds
    GoBin -->|"HTTPS API"| API
    AuxBrowser --> Preview
```

### 1.1 标准插件目录树

```text
~/.gemini/config/plugins/devsite/
├── plugin.json                        # 插件清单（严格白名单字段，name 必须为 "devsite"）
├── mcp_config.json                    # Stdio MCP Server 配置（server key 为 "devsite"）
├── hooks.json                         # 生命周期钩子（必须直接位于插件根目录！）
├── assets/
│   └── logo.svg                       # 插件图标（轻量单色/双色矢量 SVG，适配明暗主题）
├── bin/
│   ├── devsite                        # Unix 平台 Go 二进制（macOS/Linux 分发包）
│   └── devsite.exe                    # Windows 平台 Go 二进制（Windows 分发包）
├── rules/
│   └── AGENTS.md                      # 强制安全与工作流规则（无 YAML frontmatter）
└── skills/
    └── devsite-publish/
        └── SKILL.md                   # 原型发布标准作业 Skill（含 YAML frontmatter）
```

> [!IMPORTANT]
> **路径与数据目录边界**
> - `${PLUGIN_ROOT}`：指向 `~/.gemini/config/plugins/devsite/`，存放插件只读资产与可执行文件；插件升级时可能整体覆盖，**禁止写入运行时状态**。
> - `${PLUGIN_DATA}`：Antigravity 分配给 `devsite` 插件的持久化数据目录，用于存放非敏感 UI 偏好、上次选中的项目 Slug、发布状态缓存及脱敏运行日志（`${PLUGIN_DATA}/state.json`、`${PLUGIN_DATA}/logs/mcp.log`）。
> - `~/.devsite/`：CLI 与本机守护进程共享目录，存放 `credentials.json`（严格 `0600` 权限）、`local.db` 与构建缓存。`devsite mcp` 优先通过安全文件句柄直接读取 `~/.devsite/credentials.json` 或环境变量 `DEVSITE_TOKEN`，**绝不将明文 Token 复制到 `${PLUGIN_DATA}` 或回传至宿主轨迹**。
> - `hooks.json` **必须直接位于插件根目录**（`<plugin_dir>/hooks.json`）。原生插件不会触发 `hooks/hooks.json` 迁移流程，放错位置将被静默忽略。

---

## 2. 跨平台 Go 二进制分发与启动包装策略

DevSite 支持四大主流平台：`windows/amd64`、`darwin/arm64`、`darwin/amd64`、`linux/amd64`（可选扩展 `linux/arm64`）。由于 Antigravity 在 `mcp_config.json` 中直接 `exec` 启动命令，而在 `hooks.json` 中于 Unix 使用 `sh -c`、在 Windows 使用 `cmd /c` 执行且**不会**对 `hooks.json` 的 `command` 字符串做 `${PLUGIN_ROOT}` 变量展开（仅注入 `PLUGIN_ROOT` 和 `PLUGIN_DATA` 环境变量并将 CWD 设为插件根目录），跨平台启动需要特别设计。

### 2.1 主推方案：按平台打包插件 Bundle（零运行时依赖）

由 GoReleaser 与打包脚本为每个目标平台生成独立压缩包：
- `devsite-agy-plugin-darwin-arm64.tar.gz`
- `devsite-agy-plugin-darwin-amd64.tar.gz`
- `devsite-agy-plugin-linux-amd64.tar.gz`
- `devsite-agy-plugin-windows-amd64.zip`

每个压缩包仅包含当前平台对应的单一可执行文件（约 12–18 MB），并由打包流水线从模板渲染出该平台专属的 `mcp_config.json` 与 `hooks.json`：

| 平台 | `bin/` 内文件 | `mcp_config.json` `command` | `hooks.json` `command` |
| --- | --- | --- | --- |
| macOS / Linux | `bin/devsite` (`chmod 0755`) | `${PLUGIN_ROOT}/bin/devsite` | `./bin/devsite hook session-start` |
| Windows | `bin/devsite.exe` | `${PLUGIN_ROOT}/bin/devsite.exe` | `.\bin\devsite.exe hook session-start` |

**优势**：
1. 零外部依赖（不要求本机安装 Node.js、Python 或 Git Bash）。
2. 冷启动极快（Go 二进制直接拉起，Hook 耗时稳定 < 30ms，不阻塞 Agent 循环）。
3. 包体积最小（单包不含其他架构冗余二进制）。

### 2.2 备选方案：通用多平台单包（Universal Bundle）与零改配置 Launcher

在团队仓库（例如 `.agents/plugins/devsite/` 提交至 Git）需要一份配置同时兼容 Windows / macOS / Linux 时，可采用多架构目录 + 启动包装器方案：

```text
bin/
├── devsite-launcher.cmd    # 双栖 Polyglot 启动器（同时合法为 Windows Batch 与 POSIX sh）
├── darwin-arm64/devsite
├── darwin-amd64/devsite
├── linux-amd64/devsite
└── windows-amd64/devsite.exe
```

#### 双栖 Polyglot 启动器设计（`bin/devsite-launcher.cmd`）

利用 `: << 'BATCH_END'` 在 POSIX `sh` 中为空操作 heredoc、在 Windows `cmd.exe` 中为标签行的特性，实现单文件免改配置跨平台路由：

```bat
: << 'BATCH_END'
@echo off
"%~dp0windows-amd64\devsite.exe" %*
exit /b %ERRORLEVEL%
BATCH_END
#!/bin/sh
set -eu
DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "unsupported arch: $ARCH" >&2; exit 1 ;;
esac
exec "$DIR/${OS}-${ARCH}/devsite" "$@"
```

- 在 `hooks.json` 中，Unix (`sh -c`) 与 Windows (`cmd /c`) 均可直接调用 `./bin/devsite-launcher.cmd hook pre-publish-guard`（Unix 需赋予 `+x` 权限）。
- 在 `mcp_config.json` 中，Windows 直接执行 `.cmd` 需注意 `cmd /c` 行为；因此推荐用户在通过 `devsite plugin install` 安装到 `~/.gemini/config/plugins/devsite/` 时，由 CLI 自动探测 `runtime.GOOS`/`runtime.GOARCH` 并生成**主推方案（直连原生二进制）**的配置，兼顾团队分发与单机最佳性能。

---

## 3. 插件清单与 MCP 配置文件

### 3.1 `plugin.json`（严格白名单合规）

Antigravity 插件加载器对 `plugin.json` 执行严格顶层字段白名单校验，**任何未列出的顶层字段都会导致整个清单被静默丢弃**。允许的顶层字段仅限：`name`、`displayName`、`version`、`description`、`logo`、`author`、`homepage`、`repository`、`suggestedPrompts`（最多 3 条）、`disabled`。

```json
{
  "name": "devsite",
  "displayName": "DevSite Prototype Publisher",
  "version": "1.0.0",
  "description": "一键将本地产品原型发布到 DevSite 远端站点，支持版本历史管理、访问控制、侧边栏即时预览与批注同步。",
  "logo": "assets/logo.svg",
  "author": {
    "name": "DevSite Team",
    "url": "https://github.com/devsite/devsite"
  },
  "homepage": "https://github.com/devsite/devsite",
  "repository": {
    "type": "git",
    "url": "https://github.com/devsite/devsite.git"
  },
  "suggestedPrompts": [
    "检查当前目录原型并一键发布到 DevSite，生成可分享链接",
    "打开 DevSite 面板查看已发布原型的版本历史与访问策略",
    "将当前原型的访问权限修改为口令保护并设置 7 天有效期"
  ],
  "disabled": false
}
```

### 3.2 `mcp_config.json`（Stdio 模式）

Server key 固定为 `"devsite"`。Antigravity 加载插件后自动命名空间化为 **`devsite_devsite`**（刷新服务与排查日志均使用此名称）。

**Unix（macOS / Linux）分发包示例：**

```json
{
  "mcpServers": {
    "devsite": {
      "command": "${PLUGIN_ROOT}/bin/devsite",
      "args": [
        "mcp",
        "--data-dir",
        "${PLUGIN_DATA}"
      ],
      "env": {
        "DEVSITE_LOG_LEVEL": "info"
      }
    }
  }
}
```

**Windows 分发包示例：**

```json
{
  "mcpServers": {
    "devsite": {
      "command": "${PLUGIN_ROOT}/bin/devsite.exe",
      "args": [
        "mcp",
        "--data-dir",
        "${PLUGIN_DATA}"
      ],
      "env": {
        "DEVSITE_LOG_LEVEL": "info"
      }
    }
  }
}
```

> [!NOTE]
> **工具分层策略说明（4 Eager / 5 Lazy / 2 App-only）**
> `mcp_config.json` 本身严格遵循标准 `command` / `args` / `env` 结构，不塞入非标准扩展键。11 个工具的可见性与上下文分层通过以下两层机制协同完成：
> 1. **App-only（2 个）**：在 MCP `tools/list` 响应中通过 `_meta.ui.visibility: ["app"]` 声明，宿主将其从模型工具列表中彻底隐藏，仅允许 `ui://devsite/panel.html` 内通过 `app.callServerTool()` 调用。
> 2. **Eager（4 个）vs Lazy（5 个）**：在服务端通过 `annotations` 与精简工具描述分级；其中 4 个高频主链路工具（`devsite_publish`、`devsite_list`、`devsite_get_info`、`devsite_open_panel`）保持完整高显著度描述供模型默认热路径使用；5 个管理/辅助工具（`devsite_update_access`、`devsite_rollback`、`devsite_delete`、`devsite_local_preview`、`devsite_list_comments`）采用紧凑 Schema 与按需触发描述（并支持在宿主启用 MCP 工具延迟检索时自动归入按需加载集），最大化节约上下文 Token 预算。

---

## 4. Go MCP Server 工具全量设计（11 个工具）

### 4.1 协议与运行时约束

- **传输层**：Stdio JSON-RPC 2.0（`stdin` 收请求，`stdout` 仅输出合法 JSON-RPC 帧；严禁任何 `fmt.Println` 污染 `stdout`，日志统一写入 `${PLUGIN_DATA}/logs/mcp.log` 或 `stderr`）。
- **Server Capabilities**：同时声明 `tools`（支持 `listChanged: false`）与 `resources`（托管 `ui://devsite/panel.html`）。
- **结果体积上限**：Antigravity 将轨迹上的 `CallToolResult` 限制在 **1 MiB** 以内（超限时 App 仅收到输入参数而收不到结果）。因此所有面向模型的工具均执行严格分页与摘要裁剪（单次 `structuredContent` 控制在 `< 256 KiB`），大列表或完整文件清单通过 App-only 工具 `devsite_app_state` 按页拉取。
- **统一错误结构**：业务失败时返回 MCP `CallToolResult{IsError: true}`，`content` 给出人类与模型可读的排查建议，`structuredContent` 附带标准错误对象：
  ```json
  {
    "errorCode": "ERR_AUTH_REQUIRED",
    "message": "未检测到有效的 DevSite 远端凭据，请在终端执行 `devsite login` 完成配置。",
    "retryable": false,
    "hint": "运行 devsite login --remote https://proto.example.com"
  }
  ```

### 4.2 工具清单总览

| # | 工具名 | 分层 | `_meta.ui.visibility` | 绑定 UI | 写操作 | 核心职责 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `devsite_publish` | **Eager** | `["model", "app"]` (默认) | 无（可配合调用 panel） | 是 | 扫描本地原型并增量发布至远端 |
| 2 | `devsite_list` | **Eager** | `["model", "app"]` | 无 | 否 | 查询远端原型项目列表与最新状态 |
| 3 | `devsite_get_info` | **Eager** | `["model", "app"]` | 无 | 否 | 获取单个项目的详情、版本历史与分享链 |
| 4 | `devsite_open_panel` | **Eager** | `["model", "app"]` | `ui://devsite/panel.html` (`aux_pane` + `global`) | 否 | 打开或更新 DevSite 交互式侧边栏/全局看板 |
| 5 | `devsite_update_access` | **Lazy** | `["model", "app"]` | 无 | 是 | 修改访问策略（公开/口令/短链）与有效期 |
| 6 | `devsite_rollback` | **Lazy** | `["model", "app"]` | 无 | 是 | 将项目当前活跃版本回滚至指定历史版本 |
| 7 | `devsite_delete` | **Lazy** | `["model", "app"]` | 无 | 是 | 删除指定版本或整个原型项目 |
| 8 | `devsite_local_preview` | **Lazy** | `["model", "app"]` | 无 | 是 | 启动/查询/停止 `devsite local` 本地热重载预览 |
| 9 | `devsite_list_comments` | **Lazy** | `["model", "app"]` | 无 | 否 | 拉取指定原型版本的访客批注与未解决反馈 |
| 10 | `devsite_app_state` | **App-only** | `["app"]` | 无 | 否 | 专供 MCP App 拉取完整看板状态、分页历史与本地工作区状态 |
| 11 | `devsite_app_action` | **App-only** | `["app"]` | 无 | 是 | 专供 MCP App 执行表单提交、即时持久化偏好、生成短链与操作触发 |

---

### 4.3 逐个工具详细契约

#### 1. `devsite_publish`（Eager）

将本地原型目录打包、按内容寻址哈希（CAS）增量上传至远端并生成新版本与在线分享链接。

- **`_meta`**：无特殊 UI 限制（默认 `model` 与 `app` 均可见）。
- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "properties": {
      "dir": {
        "type": "string",
        "description": "原型根目录绝对或相对路径；省略时默认当前工作区根目录。"
      },
      "projectSlug": {
        "type": "string",
        "pattern": "^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$",
        "description": "项目唯一标识；省略时优先读取 .devsite.json 的 projectSlug。"
      },
      "entry": {
        "type": "string",
        "default": "index.html",
        "description": "入口 HTML 相对路径。"
      },
      "note": {
        "type": "string",
        "maxLength": 500,
        "description": "本次发布版本说明（changelog）。"
      },
      "access": {
        "type": "string",
        "enum": ["public", "password", "token"],
        "description": "访问策略；省略时沿用 .devsite.json 的 defaultAccess。"
      },
      "password": {
        "type": "string",
        "minLength": 4,
        "maxLength": 64,
        "description": "当 access 为 password 时可选指定口令；省略则由服务端/本地生成一次性随机口令。"
      },
      "ttl": {
        "type": "string",
        "description": "分享链接有效期，如 \"24h\"、\"7d\"、\"30d\"、\"never\"。"
      },
      "runBuild": {
        "type": "boolean",
        "default": false,
        "description": "是否先执行 .devsite.json 中定义的 buildCmd。"
      },
      "dryRun": {
        "type": "boolean",
        "default": false,
        "description": "仅执行扫描、黑名单校验与差量预估，不实际上传。"
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：
  - `content`：简明 Markdown 文本，包含项目名、版本号、在线预览链接、指定版本链接、访问策略、有效期及上传统计（复用块数/新传字节数）。**若生成了随机口令，仅在此处一次性展示并提醒用户保存；严禁回显 API Token**。
  - `structuredContent`：
    ```json
    {
      "projectSlug": "checkout-redesign",
      "version": 4,
      "manifestHash": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
      "deduplicated": false,
      "previewUrl": "https://proto.example.com/s/checkout-redesign/",
      "versionUrl": "https://proto.example.com/s/checkout-redesign/v/4/",
      "shareUrl": "https://proto.example.com/l/shr_9a8b7c",
      "access": "password",
      "expiresAt": "2027-01-06T08:30:00Z",
      "stats": {
        "totalFiles": 42,
        "uploadedBlobs": 5,
        "reusedBlobs": 37,
        "uploadedBytes": 84210
      }
    }
    ```
- **幂等性与错误码**：
  - **内容哈希幂等**：若本次扫描计算的 `manifestHash` 与当前线上最新版本完全一致且无 `access`/`ttl` 变更，服务端直接返回已有版本并标记 `"deduplicated": true`，不产生冗余版本号。
  - 错误码：`ERR_ENTRY_NOT_FOUND`、`ERR_FORBIDDEN_FILE`（命中 `.env`/密钥等硬黑名单）、`ERR_AUTH_REQUIRED`、`ERR_BUILD_FAILED`、`ERR_PAYLOAD_TOO_LARGE`、`ERR_REMOTE_UNREACHABLE`。

---

#### 2. `devsite_list`（Eager）

列出远端已托管的原型项目，支持关键词搜索与分页。

- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "properties": {
      "query": {
        "type": "string",
        "description": "按 projectSlug 或标题模糊过滤。"
      },
      "limit": {
        "type": "integer",
        "minimum": 1,
        "maximum": 50,
        "default": 20
      },
      "cursor": {
        "type": "string",
        "description": "分页游标。"
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：
  - `content`：项目列表摘要表格（slug、最新版本号、访问模式、更新时间、最新预览 URL）。
  - `structuredContent`：
    ```json
    {
      "items": [
        {
          "projectSlug": "checkout-redesign",
          "title": "Checkout Redesign",
          "activeVersion": 4,
          "access": "password",
          "previewUrl": "https://proto.example.com/s/checkout-redesign/",
          "updatedAt": "2026-12-30T08:30:00Z",
          "unresolvedComments": 2
        }
      ],
      "nextCursor": "",
      "total": 1
    }
    ```
- **幂等性与错误码**：纯只读幂等；错误码 `ERR_AUTH_REQUIRED`、`ERR_REMOTE_UNREACHABLE`。

---

#### 3. `devsite_get_info`（Eager）

获取单个原型项目的详细信息、最近版本历史及有效分享链接列表。

- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "properties": {
      "projectSlug": {
        "type": "string",
        "description": "项目标识；省略时自动从当前工作区 .devsite.json 推导。"
      },
      "versionLimit": {
        "type": "integer",
        "minimum": 1,
        "maximum": 30,
        "default": 10
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：
  - `content`：项目概览、当前活跃版本、最近版本记录与分享链状态。
  - `structuredContent`：
    ```json
    {
      "project": {
        "projectSlug": "checkout-redesign",
        "title": "Checkout Redesign",
        "activeVersion": 4,
        "defaultAccess": "password",
        "previewUrl": "https://proto.example.com/s/checkout-redesign/",
        "adminUrl": "https://proto.example.com/admin/projects/checkout-redesign"
      },
      "versions": [
        {
          "version": 4,
          "note": "调整支付按钮层级",
          "fileCount": 42,
          "totalBytes": 412000,
          "createdAt": "2026-12-30T08:30:00Z",
          "versionUrl": "https://proto.example.com/s/checkout-redesign/v/4/"
        }
      ],
      "shareLinks": [
        {
          "id": "lnk_01",
          "shareUrl": "https://proto.example.com/l/shr_9a8b7c",
          "access": "token",
          "expiresAt": "2027-01-06T08:30:00Z",
          "revoked": false
        }
      ]
    }
    ```
- **幂等性与错误码**：纯只读幂等；错误码 `ERR_PROJECT_NOT_FOUND`、`ERR_CONFIG_MISSING`、`ERR_AUTH_REQUIRED`。

---

#### 4. `devsite_open_panel`（Eager，MCP App 入口工具）

在侧边栏（`aux_pane`）或全局视图（`global`）中打开 DevSite 交互式控制台，或刷新已打开的面板聚焦至指定项目/标签页。

- **`_meta` 声明**（严格遵循 SEP-1865 与 Antigravity 扩展）：
  ```json
  {
    "ui": {
      "resourceUri": "ui://devsite/panel.html"
    },
    "com.google.antigravity/ui": {
      "entrypoints": [
        {
          "type": "aux_pane",
          "title": "DevSite"
        },
        {
          "type": "global",
          "title": "DevSite"
        }
      ]
    }
  }
  ```
- **输入 JSON Schema**（**所有字段必须可选**，确保侧边栏 "+" 与全局导航以 `{}` 空参数启动时能返回完整默认视图）：
  ```json
  {
    "type": "object",
    "properties": {
      "projectSlug": {
        "type": "string",
        "description": "可选，打开面板后默认聚焦的项目 Slug；省略时自动选择当前工作区 .devsite.json 项目或最近访问项目。"
      },
      "tab": {
        "type": "string",
        "enum": ["overview", "versions", "access", "comments"],
        "default": "overview",
        "description": "初始激活的面板标签页。"
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：
  - `content`：简短提示文本（例如 `"已打开 DevSite 面板（当前项目：checkout-redesign，v4）。"`）。
  - `structuredContent`：包含面板首屏渲染所需的轻量快照（当前工作区探测结果、远端连接状态、聚焦项目摘要与初始 tab），确保体积 `< 64 KiB`；更深层分页数据由前端按需调用 `devsite_app_state`。
- **幂等性与错误码**：完全幂等，重复调用仅更新已打开面板的视图上下文。即使尚未登录远端，也**不返回 `isError: true`**，而是返回 `"authStatus": "unauthenticated"`，让前端渲染友好的引导配置界面。

---

#### 5. `devsite_update_access`（Lazy）

修改原型项目的默认访问策略、重置口令，或创建/吊销独立分享短链（`/l/<shareToken>`）。

- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "required": ["projectSlug"],
    "properties": {
      "projectSlug": { "type": "string" },
      "access": {
        "type": "string",
        "enum": ["public", "password", "token"]
      },
      "password": {
        "type": "string",
        "minLength": 4,
        "maxLength": 64
      },
      "ttl": {
        "type": "string",
        "description": "如 \"24h\"、\"7d\"、\"never\"。"
      },
      "createShareLink": {
        "type": "boolean",
        "default": false,
        "description": "是否额外签发一条独立短链 /l/<shareToken>。"
      },
      "revokeShareLinkId": {
        "type": "string",
        "description": "需要立即吊销的分享链 ID。"
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：`content` 汇报最新访问策略与新签发/已吊销的链接；`structuredContent` 返回更新后的 `access`、`expiresAt`、`shareLink` 对象。
- **幂等性与错误码**：设置相同 `access`/`ttl` 与重复吊销同一 `revokeShareLinkId` 均为幂等成功；错误码 `ERR_PROJECT_NOT_FOUND`、`ERR_VALIDATION`、`ERR_AUTH_REQUIRED`。

---

#### 6. `devsite_rollback`（Lazy）

将项目的活跃预览版本（`/s/<slug>/`）切换回指定的历史版本（非破坏性操作，历史版本均保留）。

- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "required": ["projectSlug", "targetVersion"],
    "properties": {
      "projectSlug": { "type": "string" },
      "targetVersion": {
        "type": "integer",
        "minimum": 1
      },
      "reason": {
        "type": "string",
        "maxLength": 300
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：`content` 确认回滚前后版本号及 `/s/<slug>/` 链接；`structuredContent` 返回 `previousVersion`、`activeVersion`、`previewUrl`、`auditLogId`。
- **幂等性与错误码**：若 `activeVersion == targetVersion`，直接返回成功且标记 `"noop": true`；错误码 `ERR_PROJECT_NOT_FOUND`、`ERR_VERSION_NOT_FOUND`、`ERR_AUTH_REQUIRED`。

---

#### 7. `devsite_delete`（Lazy）

删除单个历史版本或整个原型项目（并触发后台 CAS 引用计数清理）。

- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "required": ["projectSlug", "confirmSlug"],
    "properties": {
      "projectSlug": { "type": "string" },
      "version": {
        "type": "integer",
        "minimum": 1,
        "description": "指定时仅删除该历史版本；省略时删除整个项目。"
      },
      "confirmSlug": {
        "type": "string",
        "description": "防误删二次确认字段，必须与 projectSlug 完全一致。"
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：`content` 报告删除范围；`structuredContent` 返回 `deletedScope` (`"version"` | `"project"`)、`reclaimedCandidateBlobs`。
- **幂等性与错误码**：若 `confirmSlug != projectSlug` 返回 `ERR_CONFIRMATION_MISMATCH`；禁止删除当前唯一活跃版本而不先回滚（返回 `ERR_VERSION_ACTIVE_CONFLICT`）。

---

#### 8. `devsite_local_preview`（Lazy）

控制或查询本机 `devsite local` 轻量热重载守护进程状态，便于在发布前先于本机预览原型。

- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "required": ["action"],
    "properties": {
      "action": {
        "type": "string",
        "enum": ["start", "stop", "status"]
      },
      "dir": {
        "type": "string",
        "description": "action=start 时的原型根目录，默认当前工作区。"
      },
      "port": {
        "type": "integer",
        "minimum": 1024,
        "maximum": 65535,
        "description": "可选监听端口，默认自动挑选空闲 127.0.0.1 端口。"
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：`content` 返回本机预览 URL（`http://127.0.0.1:<port>/`）与运行状态；`structuredContent` 返回 `running`、`url`、`pid`、`dir`、`liveReload`。
- **幂等性与错误码**：同目录重复 `start` 直接复用已有实例；`stop` 无实例时返回幂等成功；错误码 `ERR_PORT_IN_USE`、`ERR_ENTRY_NOT_FOUND`。

---

#### 9. `devsite_list_comments`（Lazy）

查询指定原型项目/版本的访客定点批注评论，方便 Agent 根据评审意见直接修改本地原型代码。

- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "required": ["projectSlug"],
    "properties": {
      "projectSlug": { "type": "string" },
      "version": {
        "type": "integer",
        "minimum": 1,
        "description": "省略时默认拉取当前活跃版本的评论。"
      },
      "status": {
        "type": "string",
        "enum": ["open", "resolved", "all"],
        "default": "open"
      },
      "limit": {
        "type": "integer",
        "minimum": 1,
        "maximum": 100,
        "default": 30
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：`content` 按页面路径与透明覆盖层归一化坐标（`anchorX`/`anchorY`，范围 `[0, 1]`，严禁侵入原型 DOM）汇总未解决批注；`structuredContent` 返回 `comments` 数组（含 `id`, `author`, `pagePath`, `anchorX`, `anchorY`, `body`, `resolved` (`boolean`), `createdAt`；注：`status` 仅作查询过滤入参）。
- **幂等性与错误码**：纯只读幂等；错误码 `ERR_PROJECT_NOT_FOUND`、`ERR_AUTH_REQUIRED`。

---

#### 10. `devsite_app_state`（App-only）

专供 MCP App 前端拉取完整看板视图数据、版本分页列表、本地 `.devsite.json` 探测结果与持久化 UI 偏好。模型不可见。

- **`_meta`**：`{"ui": {"visibility": ["app"]}}`
- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "properties": {
      "section": {
        "type": "string",
        "enum": ["bootstrap", "projects", "project_detail", "comments", "local_workspace"],
        "default": "bootstrap"
      },
      "projectSlug": { "type": "string" },
      "cursor": { "type": "string" },
      "query": { "type": "string" }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：`structuredContent` 返回对应分区的完整 JSON 视图模型（含 `remoteHost`、`authStatus`、`uiPrefs`、`localWorkspace`、`projects`、`activeProject` 等，严格不包含任何明文 Token）。

---

#### 11. `devsite_app_action`（App-only）

专供 MCP App 前端执行交互写操作与即时状态持久化（应对无 `ui/resource-teardown` 约束）。模型不可见。

- **`_meta`**：`{"ui": {"visibility": ["app"]}}`
- **输入 JSON Schema**：
  ```json
  {
    "type": "object",
    "required": ["action"],
    "properties": {
      "action": {
        "type": "string",
        "enum": [
          "save_ui_prefs",
          "publish_workspace",
          "update_access",
          "create_share_link",
          "revoke_share_link",
          "rollback_version",
          "resolve_comment",
          "toggle_local_preview"
        ]
      },
      "payload": {
        "type": "object",
        "description": "随 action 变化的强校验载荷，如 {lastProjectSlug, activeTab} 或发布/权限修改参数。"
      }
    },
    "additionalProperties": false
  }
  ```
- **返回结构**：`structuredContent` 返回操作结果与最新局部状态切片，前端直接更新内存视图；对 `save_ui_prefs` 等持久化动作立即原子写入 `${PLUGIN_DATA}/state.json`。

---

## 5. MCP App (`ui://devsite/panel.html`) 完整设计

### 5.1 资源声明与安全 CSP

Go MCP Server 注册静态 UI 资源：
- **URI**：`ui://devsite/panel.html`
- **MIME Type**：`text/html;profile=mcp-app`
- **体积约束**：单文件 HTML 上限 10 MiB，工程目标控制在 **< 150 KiB**（gzip 前）。
- **资源 `_meta`**：
  ```json
  {
    "ui": {
      "prefersBorder": false,
      "csp": {
        "connectDomains": [],
        "resourceDomains": [],
        "frameDomains": [],
        "baseUriDomains": []
      }
    }
  }
  ```
- **严格零直连原则**：不开放 `connectDomains`，禁止前端代码直接 `fetch()` 访问远端 DevSite API。所有读写均通过 `app.callServerTool("devsite_app_state" | "devsite_app_action")` 经由 Go MCP Server 代理执行，确保：
  1. 凭据始终留在 Go 进程内存中，永不进入 iframe 沙箱；
  2. 所有操作统一受 MCP 审计、限流与脱敏保护。

### 5.2 前端单文件构建方案

前端源码位于仓库 `web/mcp-app/`，采用轻量技术栈（TypeScript + Preact 或 React + `@modelcontextprotocol/ext-apps` + `zod`）：
- **主选构建器**：**Vite + `vite-plugin-singlefile`**，将全部 JS、CSS 与内联 SVG 图标打包为单一自包含 `dist/panel.html`。
- **备选方案**：`esbuild --bundle --minify --format=esm` 打包后通过脚本内联进 `template.html`。
- **Go 嵌入**：在 `web/embed.go` 中直接通过 `//go:embed mcp-app/dist/panel.html` 将 `web/mcp-app/dist/panel.html` 编译进 `devsite` 单二进制；若检测到环境变量 `DEVSITE_APP_HTML` 指向有效本地文件，则每次 `resources/read` 动态从磁盘读取以支持前端免编译热调试。

### 5.3 前后端交互时序

```mermaid
sequenceDiagram
    participant User as 用户
    participant Host as Antigravity Host
    participant Iframe as MCP App (ui://devsite/panel.html)
    participant Server as Go MCP Server (devsite mcp)
    participant Remote as DevSite Server

    User->>Host: 点击侧边栏 DevSite 或 Agent 调用 devsite_open_panel
    Host->>Server: tools/call devsite_open_panel({})
    Server-->>Host: CallToolResult (content + structuredContent)
    Host->>Server: resources/read ui://devsite/panel.html
    Server-->>Host: 单文件 HTML (text/html;profile=mcp-app)
    Host->>Iframe: 加载隔离 iframe
    Note over Iframe: 先注册 ontoolinput / ontoolresult / onhostcontextchanged
    Iframe->>Host: app.connect() (ui/initialize -> initialized)
    Host-->>Iframe: hostCapabilities + hostContext (theme, styles.variables)
    Host-->>Iframe: ontoolresult (首屏快照)

    User->>Iframe: 点击"一键发布当前工作区"
    Iframe->>Host: app.callServerTool("devsite_app_action", {action: "publish_workspace"})
    Host->>Server: tools/call devsite_app_action
    Server->>Remote: HTTPS /api/v1/ 两阶段增量发布 (Bearer dsk_*)
    Remote-->>Server: 返回 version=5 & previewUrl
    Server-->>Host: structuredContent (新版本摘要)
    Host-->>Iframe: 返回结果并更新面板

    User->>Iframe: 点击"在侧栏预览"
    Iframe->>Host: request("com.google.antigravity/toggle-aux-pane", {tabType: "browserView", uri})
    alt 宿主支持侧栏浏览器预览
        Host-->>Iframe: {isError: false} 并打开 browserView 标签页
    else 返回 -32601 或 isError=true (例如 global 视图)
        Iframe->>Host: app.openLink({url: previewUrl})
    end
```

### 5.4 面板界面布局线框

```text
+-------------------------------------------------------------------+
| [Logo] DevSite   [项目下拉: checkout-redesign v]   [● 已连远端]    |
+-------------------------------------------------------------------+
| [概览]   [版本历史 (4)]   [访问与分享]   [批注 (2)]                |
+-------------------------------------------------------------------+
| 当前工作区: d:\Projects\checkout-proto  (entry: index.html)        |
| [ 立即发布新版本 ]   [ 打开 .devsite.json ]   [ 本地预览: 关 ]      |
+-------------------------------------------------------------------+
| 线上活跃版本: v4  ·  口令保护  ·  7天后过期                         |
| 预览地址: https://proto.example.com/s/checkout-redesign/          |
| [ 侧栏预览 ]   [ 浏览器打开 ]   [ 复制链接 ]                        |
+-------------------------------------------------------------------+
| 最近版本                                                           |
|  ● v4 (当前)  调整支付按钮层级             2分钟前   [预览]        |
|  ○ v3         新增移动端底部结算条         昨天      [预览] [回滚] |
|  ○ v2         初版交互原型                 3天前     [预览] [回滚] |
+-------------------------------------------------------------------+
| (仅当支持 message/updateModelContext 时显示)                       |
| [ 发送选中批注给 Agent 修复 ]  [ 附加当前版本上下文到下条消息 ]     |
+-------------------------------------------------------------------+
```

> [!TIP]
> 若后续在面板底部加入固定操作栏且处于最大化侧边栏模式，可在 `aux_pane` entrypoint 中追加 `"hideFloatingComposer": true`，避免宿主浮动输入框遮挡底部按钮。

### 5.5 主题适配、能力探测与侧栏降级实现示意

```ts
import {
  App,
  applyDocumentTheme,
  applyHostStyleVariables,
} from '@modelcontextprotocol/ext-apps';
import { z } from 'zod';

const ToggleAuxPaneResult = z.object({ isError: z.boolean().optional() }).passthrough();

export const app = new App({ name: 'DevSite', version: '1.0.0' }, {});

export interface SurfaceCaps {
  canMessage: boolean;
  canUpdateContext: boolean;
  canOpenLinks: boolean;
}

export async function initDevSiteApp(
  onSnapshot: (data: unknown) => void,
  onCaps: (caps: SurfaceCaps) => void,
) {
  // 1. 必须在 connect() 之前注册所有事件回调，避免丢失首帧数据
  app.ontoolinput = () => renderLoadingState();
  app.ontoolresult = (result) => {
    if (result.structuredContent) onSnapshot(result.structuredContent);
  };
  app.onhostcontextchanged = (ctx) => {
    if (ctx.theme) applyDocumentTheme(ctx.theme);
    if (ctx.styles?.variables) applyHostStyleVariables(ctx.styles.variables);
  };

  await app.connect();

  // 2. 应用初始宿主主题与 CSS 变量
  const ctx = app.getHostContext();
  if (ctx?.theme) applyDocumentTheme(ctx.theme);
  if (ctx?.styles?.variables) applyHostStyleVariables(ctx.styles.variables);

  // 3. 能力探测：global 视图无对话上下文，自动隐藏依赖 message/updateModelContext 的按钮
  const hostCaps = app.getHostCapabilities();
  onCaps({
    canMessage: Boolean(hostCaps?.message),
    canUpdateContext: Boolean(hostCaps?.updateModelContext),
    canOpenLinks: Boolean(hostCaps?.openLinks),
  });
}

// 4. 在侧栏打开远端原型预览 (browserView)，失败或宿主不支持 (-32601) 时降级至 app.openLink
export async function openPrototypePreview(previewUrl: string) {
  try {
    const res = await app.request(
      {
        method: 'com.google.antigravity/toggle-aux-pane',
        params: { tabType: 'browserView', uri: previewUrl },
      },
      ToggleAuxPaneResult,
    );
    if (!res.isError) return;
  } catch (err: unknown) {
    // 非 Antigravity 宿主或方法不可用时返回 -32601，静默走降级分支
    const code = (err as { code?: number })?.code;
    if (code !== -32601) console.warn('toggle-aux-pane failed, falling back:', err);
  }
  await app.openLink({ url: previewUrl });
}

// 5. 在侧栏打开本地工作区文件 (fileView)，如 .devsite.json 或 index.html
export async function openWorkspaceFile(fileUri: string) {
  try {
    await app.request(
      {
        method: 'com.google.antigravity/toggle-aux-pane',
        params: { tabType: 'fileView', uri: fileUri },
      },
      ToggleAuxPaneResult,
    );
  } catch {
    // global 视图无侧栏时安全忽略并展示路径复制提示
  }
}

// 6. 无 ui/resource-teardown：用户切换项目或 tab 时立即持久化至 ${PLUGIN_DATA}/state.json
export async function persistUiPrefs(lastProjectSlug: string, activeTab: string) {
  await app.callServerTool({
    name: 'devsite_app_action',
    arguments: {
      action: 'save_ui_prefs',
      payload: { lastProjectSlug, activeTab },
    },
  });
}
```

**CSS 主题变量适配（带完整 Fallback）**：

```css
:root {
  color-scheme: light dark;
}
body {
  margin: 0;
  background: var(--color-background-primary, #ffffff);
  color: var(--color-text-primary, #1f1f1f);
  font-family: var(--font-sans, system-ui, -apple-system, sans-serif);
}
.card {
  background: var(--color-background-secondary, #f6f8fa);
  border: 1px solid var(--color-border-primary, #d0d7de);
  border-radius: 8px;
}
.badge-warn {
  background: var(--color-background-warning, #fff8c5);
  color: var(--color-text-warning, #9a6700);
}
```

---

## 6. Skill 设计（`skills/devsite-publish/SKILL.md`）

以下为完整的 `skills/devsite-publish/SKILL.md` 草案内容：

```markdown
---
name: devsite-publish
description: >-
  Use this skill when the user asks to publish, deploy, share, or update a
  local HTML/frontend product prototype to DevSite, generate a shareable preview
  link, or check prototype publish readiness.
---

# DevSite 原型一键发布工作流

按照以下步骤安全、规范地将本地产品原型发布到 DevSite 远端站点。

## 步骤 1：定位原型目录与配置校验

1. 确认目标原型根目录（用户指定目录或当前工作区根目录）。
2. 检查根目录是否存在 `.devsite.json`：
   - 若存在，读取 `projectSlug`、`rootDir`、`entry`（默认 `index.html`）、`buildCmd`、`ignore`、`defaultAccess`、`defaultTTL`。
   - 若不存在，结合目录名建议一个合法的小写连字符 `projectSlug`，先向用户确认或生成不含任何密钥的 `.devsite.json`。
3. 核实入口文件（默认 `<rootDir>/index.html`）真实存在。
4. 若 `.devsite.json` 定义了 `buildCmd` 且产物目录尚未生成或代码刚有改动，先确认是否需要执行构建（可通过 `devsite_publish` 的 `runBuild: true` 触发）。

## 步骤 2：敏感文件与打包边界检查

1. 在正式发布前，先调用 `devsite_publish` 并设置 `dryRun: true` 进行预扫描。
2. 重点核查预扫描结果：
   - 确认 `.env`、`.env.*`、`.git/`、`node_modules/`、`*.pem`、`*.key`、`credentials.json` 未被包含。
   - 若命中 `ERR_FORBIDDEN_FILE`，立即停止发布，提示用户将其移出目录或补充到 `.devsite.json` 的 `ignore` 列表后重试。
   - 检查总文件数与总字节数是否异常（例如误打包大型视频、构建缓存或依赖目录）。

## 步骤 3：确认访问策略与版本说明

1. 若用户未明确指定访问级别，优先遵循 `.devsite.json` 的 `defaultAccess` 与 `defaultTTL`；若即将以 `public`（公开无密码）方式首次对外发布，务必向用户明确确认是否需要改为 `password` 或 `token`。
2. 根据本次对话改动自动提炼一句简明中文 `note`（版本更新说明）。

## 步骤 4：执行发布

调用 MCP 工具 `devsite_publish`（严禁使用 `curl` 或脚本手动拼装远端 HTTP API）：
- 传入 `dir`、`projectSlug`、`entry`、`note`、`access`、`ttl`、`runBuild`（按需）与 `dryRun: false`。
- 若返回 `ERR_AUTH_REQUIRED`，提示用户在终端执行 `devsite login` 配置远端地址与 Token 后重试。

## 步骤 5：输出标准交付卡片

发布成功后，必须向用户输出包含以下信息的精简交付卡片：

- **项目与版本**：`<projectSlug>` · `v<version>`（若 `deduplicated: true`，明确说明内容无变化已复用版本）
- **在线预览链接**：`<previewUrl>`（最新版固定入口）
- **锁定版本链接**：`<versionUrl>`（永久指向当前版本）
- **独立分享短链**：`<shareUrl>`（若生成）
- **访问策略与有效期**：`<access>` · `<expiresAt / 永不过期>`（若生成了新口令，单独提醒妥善保管）
- **下一步动作**：询问用户是否调用 `devsite_open_panel` 打开 DevSite 侧边栏面板进行即时预览或管理历史版本。
```

---

## 7. Rules 设计（`rules/AGENTS.md`）

`rules/AGENTS.md` 随插件启用自动合并生效，**严禁编写 YAML frontmatter**，且保持高信息密度以节省全局 20,000-token 规则预算（目标 < 3 KB）。以下为完整内容草案：

```markdown
# DevSite 原型发布与安全规范

当工作区存在 `.devsite.json` 或用户涉及产品原型发布、预览链接分享、版本管理时，必须严格遵守以下规则：

## 1. 工具优先原则
- 所有原型发布、项目查询、权限修改、版本回滚、删除与批注拉取操作，必须优先使用 `devsite_*` MCP 工具（如 `devsite_publish`、`devsite_list`、`devsite_get_info`、`devsite_open_panel`）。
- 禁止通过 `run_command` 手动拼接 `curl`、PowerShell `Invoke-RestMethod` 或自定义脚本直连 DevSite `/api/v1/` 接口。

## 2. 零凭据泄密红线
- `.devsite.json` 是可提交至 Git 的工作区配置文件，严禁向其中写入任何 API Token、口令或私钥。
- 严禁读取、打印、记录或向用户回显 `~/.devsite/credentials.json` 的内容或任何以 `dsk_` 开头的明文 Token。
- 发布原型时严禁将 `.env`、`.env.*`、`.git/`、`node_modules/`、`*.pem`、`*.key`、`id_rsa*` 或本地数据库文件纳入打包范围。

## 3. 发布前强校验
- 调用 `devsite_publish` 前，必须确认目标目录下存在合法的入口 HTML 文件（默认为 `index.html`），且已检查 `.devsite.json` 的 `rootDir` 与 `ignore` 配置。
- 若发现目标目录包含未忽略的敏感文件或超大无关资产，必须先修正后再执行发布。

## 4. 高危变更二次确认
- 执行以下操作前，必须先获得用户明确确认：
  1. 调用 `devsite_delete` 删除版本或整个项目；
  2. 将已有项目的访问权限从 `password` / `token` 降级为 `public`；
  3. 调用 `devsite_rollback` 覆盖当前线上活跃预览版本。
```

---

## 8. Lifecycle Hooks 设计（`hooks.json` 与 `devsite hook`）

### 8.1 根目录 `hooks.json` 配置

> [!IMPORTANT]
> - `hooks.json` 必须位于 `~/.gemini/config/plugins/devsite/hooks.json`。
> - `SessionStart` 为 **Flat 数组**（直接放 handler 对象）；`PreToolUse` 为 **Grouped 数组**（必须包裹在 `{ "matcher": "...", "hooks": [...] }` 内）。
> - 所有 stdin/stdout 字段严格遵守 **camelCase protojson**，超时设置为紧凑的 `5` 秒以防拖慢 Agent 主循环。

**Unix（macOS / Linux）版本 `hooks.json`：**

```json
{
  "devsite-context": {
    "enabled": true,
    "SessionStart": [
      {
        "type": "command",
        "command": "./bin/devsite hook session-start",
        "timeout": 5
      }
    ]
  },
  "devsite-publish-guard": {
    "enabled": true,
    "PreToolUse": [
      {
        "matcher": ".*devsite_publish|.*devsite_delete|run_command",
        "hooks": [
          {
            "type": "command",
            "command": "./bin/devsite hook pre-publish-guard",
            "timeout": 5
          }
        ]
      }
    ]
  }
}
```

> Windows 分发包仅将 `"./bin/devsite ..."` 替换为 `".\\bin\\devsite.exe ..."`，其余结构完全一致。Go 程序内部通过 `os.Getenv("PLUGIN_ROOT")` 和 `os.Getenv("PLUGIN_DATA")` 读取插件路径与数据目录，不依赖 shell 展开。

### 8.2 `devsite hook session-start` 契约

- **触发时机**：新会话启动时执行一次。
- **核心逻辑**：检查 `stdin` 中的 `cwd` 和 `workspacePaths` 是否包含 `.devsite.json`；若不存在则直接输出 `{}` 并以状态码 `0` 退出（< 10ms）。若存在，解析非敏感字段（`projectSlug`、`remote`、`entry`、`defaultAccess`）并结合 `${PLUGIN_DATA}/state.json` 缓存的最近版本号，向会话注入一条精简系统上下文。
- **输入示例（stdin，camelCase）**：
  ```json
  {
    "conversationId": "0b1f9277-02a8-4cd9-a852-42ab8dae2a67",
    "workspacePaths": ["d:/Projects/checkout-proto"],
    "transcriptPath": "C:/Users/L/.gemini/antigravity/transcript.jsonl",
    "artifactDirectoryPath": "C:/Users/L/.gemini/antigravity/artifacts",
    "modelName": "auto",
    "hookEventName": "SessionStart",
    "cwd": "d:/Projects/checkout-proto"
  }
  ```
- **输出示例（stdout，严格 protojson）**：
  ```json
  {
    "injectSteps": [
      {
        "systemMessage": {
          "systemMessage": "当前工作区已配置 DevSite 原型项目：projectSlug=\"checkout-redesign\"，remote=\"https://proto.example.com\"，entry=\"index.html\"，defaultAccess=\"password\"。如需发布或预览请使用 devsite_* 工具。"
        }
      }
    ]
  }
  ```

### 8.3 `devsite hook pre-publish-guard` 契约

- **触发时机**：匹配 `devsite_publish`、`devsite_delete` 或 `run_command` 调用前同步执行。
- **校验规则矩阵**：

| 拦截场景 | 检测条件 | 输出 `decision` | 说明 |
| --- | --- | --- | --- |
| `devsite_publish` 敏感文件硬拦截 | 目标目录（未命中 `ignore`）发现 `.env`、`.env.*`、`*.pem`、`*.key`、`credentials.json` 或路径穿越 `..` | `"deny"` | 退出码 `0`，阻断发布并列出冲突文件 |
| `devsite_publish` 公开策略提示 | 参数显式指定 `"access": "public"` 且非 `dryRun` | `"ask"` | 弹出确认提示，防止内部原型误公开 |
| `devsite_delete` 高危删除 | 任意调用 `devsite_delete` | `"force_ask"` | 强制要求用户人工确认（忽略缓存授权） |
| `run_command` 凭据防泄露 | `CommandLine` 试图读取 `~/.devsite/credentials.json` 或包含明文 `dsk_` Token | `"deny"` | 阻断凭据打印或通过 shell 绕过 MCP |
| 其他合法调用 | 未命中上述风险 | `"allow"` | 立即放行 |

- **输入示例（stdin，camelCase）**：
  ```json
  {
    "conversationId": "0b1f9277-02a8-4cd9-a852-42ab8dae2a67",
    "workspacePaths": ["d:/Projects/checkout-proto"],
    "hookEventName": "PreToolUse",
    "cwd": "d:/Projects/checkout-proto",
    "stepIdx": 12,
    "toolCall": {
      "id": "toolu_01abc",
      "name": "devsite_publish",
      "args": {
        "dir": "d:/Projects/checkout-proto",
        "access": "public"
      }
    }
  }
  ```
- **输出示例（stdout，严格 protojson）**：
  - 阻断敏感文件：
    ```json
    {
      "decision": "deny",
      "reason": "检测到未忽略的敏感文件 (.env.local)，已阻断发布。请将其移出发布目录或加入 .devsite.json 的 ignore 列表。"
    }
    ```
  - 要求人工确认：
    ```json
    {
      "decision": "ask",
      "reason": "即将以 public（公开无密码）模式发布原型 checkout-redesign，请确认是否继续。"
    }
    ```

> [!CAUTION]
> **Fail-Open / Deny 语义规范**
> 在 Antigravity 中，用户/工作区级 `hooks.json` 的执行异常（非零退出码、超时、非法 JSON 或包含未知顶层字段）会被记录日志并 **fail-open**（放行）。因此：
> 1. 需要拦截工具调用时，Go Hook 进程**必须以退出码 `0` 正常退出**，并在 `stdout` 仅输出合法的 `{"decision": "deny", "reason": "..."}`；
> 2. Hook 内部统一设置 3 秒 `context.WithTimeout` 保护，避免磁盘 IO 卡顿触发宿主 5 秒强杀；
> 3. 禁止在 Hook 输出中添加任何未定义字段（如 `extra`、`debug`），防止严格 protojson 解析失败导致拦截失效。

---

## 9. 安装、开发热刷新与安全架构

### 9.1 插件安装与凭据初始化

1. **自动安装命令（推荐）**：
   ```bash
   # 1) 登录并配置远端 DevSite 地址（凭据写入 ~/.devsite/credentials.json，0600 权限）
   devsite login --remote https://proto.example.com

   # 2) 将当前二进制与插件资产安装至 ~/.gemini/config/plugins/devsite/
   devsite plugin install
   ```
   `devsite plugin install` 会自动写入对应操作系统的 `plugin.json`、`mcp_config.json`、`hooks.json`、`assets/logo.svg`、`rules/AGENTS.md`、`skills/devsite-publish/SKILL.md` 及 `bin/devsite(.exe)`，完成后 Antigravity 立即发现并加载插件，无需重启。
2. **手动解压安装**：从 GitHub Releases 下载对应平台的 `devsite-agy-plugin-<os>-<arch>.zip/.tar.gz`，解压至 `~/.gemini/config/plugins/devsite/` 即可。

### 9.2 本地开发热刷新技巧

#### 1) 重载 Go MCP Server（无需重启 Antigravity）

重新编译替换 `bin/devsite(.exe)` 后，在 Antigravity 内置终端调用 `RefreshMcpServers` RPC 精准重启 `devsite_devsite` 服务（也可在 **MCP Servers** 设置页点击刷新）：

```bash
curl -sf -H "Content-Type: application/json" \
  -H "x-codeium-csrf-token: ${ANTIGRAVITY_CSRF_TOKEN}" \
  -d '{"serverName": "devsite_devsite"}' \
  "http://${ANTIGRAVITY_LS_ADDRESS:-localhost:5387}/exa.language_server_pb.LanguageServerService/RefreshMcpServers"
```

#### 2) 热调试 MCP App 前端（免重新编译 Go 二进制）

在开发态的 `mcp_config.json` 中注入环境变量 `DEVSITE_APP_HTML`：

```json
{
  "mcpServers": {
    "devsite": {
      "command": "${PLUGIN_ROOT}/bin/devsite",
      "args": ["mcp", "--data-dir", "${PLUGIN_DATA}"],
      "env": {
        "DEVSITE_APP_HTML": "d:/Projects/dev-site/web/mcp-app/dist/panel.html",
        "DEVSITE_LOG_LEVEL": "debug"
      }
    }
  }
}
```

配合终端运行 `npm --prefix web/mcp-app run build -- --watch`，每次保存前端代码后只需重新打开或刷新 DevSite 侧边栏面板，Go 服务端即实时读取磁盘上的最新单文件 HTML。

### 9.3 凭据与全链路安全架构

| 防护层面 | 具体措施 |
| --- | --- |
| **存储隔离** | API Token (`dsk_*`) 仅存于 `~/.devsite/credentials.json`（POSIX `0600` / Windows 当前用户 ACL）或进程环境变量 `DEVSITE_TOKEN`；`.devsite.json` 与 `${PLUGIN_DATA}` 严禁出现明文密钥。 |
| **MCP 工具入参/出参隔离** | 全部 11 个工具的输入参数均不接受 API Token；任何 `content`、`structuredContent` 与错误信息在序列化前经过脱敏过滤器，将 `dsk_[A-Za-z0-9_-]+` 与 `Authorization: Bearer ...` 统一替换为 `dsk_***`。 |
| **MCP App 沙箱隔离** | 默认最严 CSP（`connectDomains: []`），前端零凭据接触，所有远端请求经由 Go MCP Server 代发并记录审计日志。 |
| **三层防误发布防线** | ① `rules/AGENTS.md` 与 `skills/devsite-publish` 提示层约束；② `hooks.json` `pre-publish-guard` 同步硬拦截；③ Go `devsite publish` 扫描器内置不可覆盖的安全黑名单（`.env*`、`.git/`、`*.pem`、`*.key`、符号链接逃逸阻断）。 |
| **日志脱敏与静默** | MCP 进程日志统一写 `${PLUGIN_DATA}/logs/mcp.log`（按 5MB 轮转，保留 3 份），禁止打印请求头 `Authorization` 与口令明文。 |
