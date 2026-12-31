# DevSite 原型预览与发布规范

当用户涉及产品原型预览、发布、分享链接、版本回滚或批注处理时，必须严格遵守以下规则：

## 1. 工具优先原则
- 所有原型预览、发布、查询、权限修改、版本回滚、删除与批注拉取操作，必须优先使用 `devsite_*` MCP 工具（如 `devsite_open_panel`、`devsite_publish`、`devsite_list`、`devsite_get_info`）。
- 禁止通过 `run_command` 手动拼接 `curl`、PowerShell `Invoke-RestMethod` 或自定义脚本直连 DevSite `/api/v1/` 接口。
- 首次连接 DevSite 服务端时，直接引导用户在 DevSite 插件面板内输入服务端地址与管理员密码完成绑定（无需让用户打开终端运行 CLI 登录命令）。

## 2. 零凭据泄密红线
- `.devsite.json` 与 `${PLUGIN_DATA}/state.json` 严禁写入任何 API Token、口令或私钥。
- 严禁读取、打印、记录或向用户回显 `~/.devsite/credentials.json` 的内容或任何以 `dsk_` 开头的明文 Token。
- 发布原型时严禁将 `.env`、`.env.*`、`.git/`、`node_modules/`、`*.pem`、`*.key`、`id_rsa*` 或本地数据库文件纳入打包范围。

## 3. 发布前强校验
- 发布前确认目标原型包含合法入口 HTML（默认 `index.html` 或独立 `.html` 原型文件），并自动避免上传敏感文件或超大无关资产。

## 4. 高危变更二次确认
- 执行以下操作前，必须先获得用户明确确认：
  1. 删除历史版本或下线删除整个站点；
  2. 将已有站点的访问权限从 `password` / `token` 降级为 `public`；
  3. 回滚覆盖当前线上活跃版本。
