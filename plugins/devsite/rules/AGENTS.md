# DevSite 原型预览、发布与需求交付规范

当用户涉及产品原型预览、发布、分享链接、需求分析、版本对比、源码拉取或批注协作时，必须严格遵守以下规则：

## 1. 工具优先原则
- 所有原型预览、发布、查询、权限修改、版本回滚、删除、需求读取、版本对比、源码拉取与批注协作操作，必须优先使用 `devsite_*` MCP 工具。
- 禁止通过 `run_command` 手动拼接 `curl`、PowerShell `Invoke-RestMethod` 或自定义脚本直连 DevSite `/api/v1/` 接口。
- 首次连接 DevSite 服务端时，直接引导用户在 DevSite 插件面板内输入服务端地址与管理员密码完成绑定（无需让用户打开终端运行 CLI 登录命令）。

## 2. 需求分析与研发交接流程（收到 DevSite 链接或 Slug 时）
当用户粘贴 DevSite 链接（如 `https://host/s/<slug>` 或 `https://host/s/<slug>/v/<n>/`）或要求基于原型理解/实现需求时：
1. 优先调用 `devsite_get_spec`（直接传入 `url` 或 `projectSlug`）获取完整 AI 需求简报：需求状态、分组目录、页面树、项目/页面级 PRD、全部持久化 `spec` 规格批注（含 `pin#` 与 `anchorLabel`）以及待处理 `review` 讨论线程。
2. 如需深入了解某个页面的交互结构、表单字段、按钮文案或设计令牌，调用 `devsite_read_page`（可按需开启 `includeSource`）。
3. 当用户询问“相比上一版改了什么”或进行增量开发时，调用 `devsite_diff_versions` 获取变更文件、文本 Diff 与批注增删变化。
4. 当需要直接阅读或检索整套原型 HTML/CSS/JS/Markdown 文件时，调用 `devsite_pull` 拉取原型文件与编译好的 `SPECS.md` 到 `<workspace>/.devsite-ref/<slug>`。
5. 当 PM 需要补充规格说明/页面 PRD 或研发需要提交技术疑问、回复批注、推进需求状态时，调用 `devsite_annotate`（`create` / `reply` / `update` / `upsert_page_spec` / `set_status`）。

## 3. 零凭据泄密红线
- `.devsite.json` 与 `${PLUGIN_DATA}/state.json` 严禁写入任何 API Token、口令或私钥。
- 严禁读取、打印、记录或向用户回显 `~/.devsite/credentials.json` 的内容或任何以 `dsk_` 开头的明文 Token。
- 发布原型时严禁将 `.env`、`.env.*`、`.git/`、`node_modules/`、`*.pem`、`*.key`、`id_rsa*` 或本地数据库文件纳入打包范围。

## 4. 发布前强校验
- 发布前确认目标原型包含合法入口 HTML（默认 `index.html` 或独立 `.html` 原型文件），并自动避免上传敏感文件或超大无关资产。

## 5. 高危变更二次确认
- 执行以下操作前，必须先获得用户明确确认：
  1. 删除历史版本或下线删除整个站点；
  2. 将已有站点的访问权限从 `password` / `token` 降级为 `public`；
  3. 回滚覆盖当前线上活跃版本。
