---
name: devsite-publish
description: >-
  Use this skill when the user asks to publish, deploy, share, or update a
  local HTML/frontend product prototype to DevSite, inspect a pasted DevSite
  link's requirements/PRDs, diff prototype versions, pull prototype files
  locally, or create/reply to spec and review annotations.
---

# DevSite 原型预览、发布与需求协作工作流

DevSite 插件同时支持 **产品侧（本地原型实时预览与一键发布）** 与 **研发侧（需求简报解析、版本对比、源码拉取与双向批注）**。

## 1. 推荐路径：打开侧边栏直接预览、发布或查需求

当用户想看原型、自己点发布、浏览远端需求或管理分享口令/版本/批注时，优先调用 `devsite_open_panel`（可传入 `dir` 自动聚焦刚生成或修改的原型）：
- 插件会自动扫描工作区 HTML 原型并实时预览（即使尚未连接远端服务端）。
- 若未连接服务端，点击「发布为站点」或连接远端需求库时，在面板内输入服务端地址与管理员密码即可自动完成连接。
- 首次发布自动分配无冲突随机短码链接（如 `/s/k8m2x9q4`），后续修改原地点击「更新站点」。

## 2. 对话侧发布路径（当用户明确要求由 AI 直接发布时）

1. 确认目标原型目录或 HTML 文件真实存在，且不包含 `.env`、`.git/`、`node_modules/`、`*.pem`、`*.key`、`credentials.json`。
2. 调用 `devsite_publish` 先做 `dryRun: true` 预扫描，确认无 `ERR_FORBIDDEN_FILE` 且文件数合理。
3. 未指定访问策略时向用户确认是否需要口令保护；提炼一句简明中文 `note`。
4. 调用 `devsite_publish`（`dryRun: false`）；若返回 `ERR_AUTH_REQUIRED`，调用 `devsite_open_panel` 并提示用户在面板内输入服务端地址与管理员密码完成连接，不要要求用户使用终端 CLI。
5. 发布成功后输出精简交付卡片（项目/版本、在线预览链接、锁定版本链接、访问策略与有效期），并提示可通过 `devsite_open_panel` 打开侧边栏扫码分享或查看批注。

## 3. 需求分析与研发交接路径（收到 DevSite 链接或 Slug 时）

1. 调用 `devsite_get_spec`（直接传 `url` 或 `projectSlug`）读取完整 AI 需求简报（状态、分组、页面树、项目/页面 PRD、持久化 `spec` 规格批注、待处理 `review` 讨论）。
2. 如需单页详细结构、表单控件、按钮文案或 CSS 设计令牌，调用 `devsite_read_page`。
3. 如需查看版本演进与批注变更，调用 `devsite_diff_versions`（可指定 `fromVersion` / `toVersion`）。
4. 如需本地完整阅读原型源码与 `SPECS.md`，调用 `devsite_pull`（默认落盘 `<workspace>/.devsite-ref/<slug>`，严防路径穿越）。

## 4. 双向批注与需求状态协作

使用 `devsite_annotate` 完成产品与研发双向反馈：
- **补充规格批注（PM/AI）**：`action: "create"`, `kind: "spec"`, `category: "business_rule|interaction|api|edge_case|design"`, `anchorLabel`, `body`。
- **提交评审疑问或回复线程（Dev/AI）**：`action: "create"`（`kind: "review"`）或 `action: "reply"`（传入 `parentId`）。
- **更新批注或标记已解决**：`action: "update"`（传入 `commentId`, `resolved`, `body` 等）。
- **编写/更新页面级 PRD**：`action: "upsert_page_spec"`（传入 `pagePath`, `title`, `specMarkdown`）。
- **变更需求状态**：`action: "set_status"`（传入 `demandStatus`: `draft|review|approved|archived`）。
