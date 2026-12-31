---
name: devsite-publish
description: >-
  Use this skill when the user asks to publish, deploy, share, or update a
  local HTML/frontend product prototype to DevSite, generate a shareable preview
  link, or check prototype publish readiness.
---

# DevSite 原型预览与发布工作流

DevSite 插件将侧边栏包装为实时原型预览器，自动发现工作区 HTML 原型，支持在插件内一键发布为随机访问站点或原地更新。

## 推荐路径：打开侧边栏直接预览并发布

当用户想看原型、自己点发布或管理分享口令/版本/批注时，优先调用 `devsite_open_panel`（可传入 `dir` 自动聚焦刚生成或修改的原型）：
- 插件会自动扫描工作区 HTML 原型并实时预览（即使尚未连接远端服务端）。
- 若未连接服务端，点击「发布为站点」时在面板内输入服务端地址与管理员密码即可自动完成连接并继续发布。
- 首次发布自动分配无冲突随机短码链接（如 `/s/k8m2x9q4`），后续修改原地点击「更新站点」。

## 对话侧发布路径（当用户明确要求由 AI 直接发布时）

1. 确认目标原型目录或 HTML 文件真实存在，且不包含 `.env`、`.git/`、`node_modules/`、`*.pem`、`*.key`、`credentials.json`。
2. 调用 `devsite_publish` 先做 `dryRun: true` 预扫描，确认无 `ERR_FORBIDDEN_FILE` 且文件数合理。
3. 未指定访问策略时向用户确认是否需要口令保护；提炼一句简明中文 `note`。
4. 调用 `devsite_publish`（`dryRun: false`）；若返回 `ERR_AUTH_REQUIRED`，调用 `devsite_open_panel` 并提示用户在面板内输入服务端地址与管理员密码完成连接，不要要求用户使用终端 CLI。
5. 发布成功后输出精简交付卡片（项目/版本、在线预览链接、锁定版本链接、访问策略与有效期），并提示可通过 `devsite_open_panel` 打开侧边栏扫码分享或查看批注。
