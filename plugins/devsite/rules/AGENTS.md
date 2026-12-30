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
