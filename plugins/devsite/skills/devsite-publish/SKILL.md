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
