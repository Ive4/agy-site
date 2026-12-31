package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/devsite/devsite/internal/version"
	"github.com/spf13/cobra"
)

func newPluginCmd() *cobra.Command {
	pluginCmd := &cobra.Command{
		Use:   "plugin",
		Short: "Install or validate the Antigravity (AGY) native DevSite plugin bundle",
	}

	var targetDir string
	installCmd := &cobra.Command{
		Use:   "install",
		Short: "Install the DevSite native plugin bundle into ~/.gemini/config/plugins/devsite",
		RunE: func(cmd *cobra.Command, _ []string) error {
			dst := strings.TrimSpace(targetDir)
			if dst == "" {
				home, err := os.UserHomeDir()
				if err != nil {
					return fmt.Errorf("resolve user home dir: %w", err)
				}
				dst = filepath.Join(home, ".gemini", "config", "plugins", "devsite")
			}
			if err := installPluginBundle(dst, runtime.GOOS); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Installed DevSite AGY plugin to %s\n", dst)
			return nil
		},
	}
	installCmd.Flags().StringVar(&targetDir, "target", "", "Override plugin installation directory (default: ~/.gemini/config/plugins/devsite)")

	validateCmd := &cobra.Command{
		Use:   "validate [dir]",
		Short: "Validate an AGY plugin bundle directory for strict manifest, hooks, rules, and skill compliance",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "plugins/devsite"
			if len(args) == 1 && strings.TrimSpace(args[0]) != "" {
				dir = args[0]
			}
			issues := validatePluginDir(dir)
			if len(issues) > 0 {
				for _, iss := range issues {
					fmt.Fprintf(cmd.ErrOrStderr(), "FAIL: %s\n", iss)
				}
				return fmt.Errorf("plugin validation failed with %d issue(s)", len(issues))
			}
			fmt.Fprintf(cmd.OutOrStdout(), "OK: plugin bundle %s passed strict validation.\n", dir)
			return nil
		},
	}

	pluginCmd.AddCommand(installCmd, validateCmd)
	return pluginCmd
}

func installPluginBundle(targetDir, goos string) error {
	isWin := goos == "windows"
	binName := "devsite"
	mcpCmd := "./bin/devsite"
	hookSessionCmd := "./bin/devsite hook session-start"
	hookGuardCmd := "./bin/devsite hook pre-publish-guard"
	if isWin {
		binName = "devsite.exe"
		mcpCmd = "./bin/devsite.exe"
		hookSessionCmd = `.\bin\devsite.exe hook session-start`
		hookGuardCmd = `.\bin\devsite.exe hook pre-publish-guard`
	}

	for _, sub := range []string{"assets", "bin", "rules", filepath.Join("skills", "devsite-publish")} {
		if err := os.MkdirAll(filepath.Join(targetDir, sub), 0o755); err != nil {
			return err
		}
	}

	// Copy current executable into bin/devsite(.exe) unless source == destination.
	if exePath, err := os.Executable(); err == nil && exePath != "" {
		dstBin := filepath.Join(targetDir, "bin", binName)
		if !sameCleanPath(exePath, dstBin) {
			if err := copyBinarySafe(exePath, dstBin, 0o755, isWin); err != nil {
				return fmt.Errorf("copy devsite binary: %w", err)
			}
		}
	}

	ver := strings.TrimPrefix(version.Version, "v")
	if ver == "" || strings.Contains(ver, "dev") {
		ver = "2.0.0"
	}

	pluginJSON := map[string]any{
		"name":        "devsite",
		"displayName": "DevSite Prototype Preview & Publisher",
		"version":     ver,
		"description": "面向产品与研发的 AI 原生原型协作与交付插件：侧边栏实时预览并一键发布本地原型、维护双轨需求批注与 PRD，同时支持研发通过 MCP 一键读取需求简报、对比版本变更、拉取原型源码并双向回写批注。",
		"logo":        "assets/logo.svg",
		"author": map[string]any{
			"name": "DevSite Team",
			"url":  "https://github.com/devsite/devsite",
		},
		"homepage": "https://github.com/devsite/devsite",
		"repository": map[string]any{
			"type": "git",
			"url":  "https://github.com/devsite/devsite.git",
		},
		"suggestedPrompts": []string{
			"打开 DevSite 预览面板，预览发布原型或查看远端需求",
			"分析这个 DevSite 原型链接的需求简报、页面 PRD 与规格批注",
			"查看当前原型的双轨批注，按反馈修改或回写技术疑问",
		},
		"disabled": false,
	}
	if err := writePrettyJSON(filepath.Join(targetDir, "plugin.json"), pluginJSON); err != nil {
		return err
	}

	mcpConfig := map[string]any{
		"mcpServers": map[string]any{
			"devsite": map[string]any{
				"command": mcpCmd,
				"args":    []string{"mcp", "--data-dir", "${PLUGIN_DATA}"},
				"cwd":     "${PLUGIN_ROOT}",
				"env": map[string]any{
					"DEVSITE_LOG_LEVEL": "info",
				},
			},
		},
	}
	if err := writePrettyJSON(filepath.Join(targetDir, "mcp_config.json"), mcpConfig); err != nil {
		return err
	}

	hooksJSON := map[string]any{
		"devsite-context": map[string]any{
			"enabled": true,
			"SessionStart": []map[string]any{
				{
					"type":    "command",
					"command": hookSessionCmd,
					"timeout": 5,
				},
			},
		},
		"devsite-publish-guard": map[string]any{
			"enabled": true,
			"PreToolUse": []map[string]any{
				{
					"matcher": ".*devsite_.*|run_command",
					"hooks": []map[string]any{
						{
							"type":    "command",
							"command": hookGuardCmd,
							"timeout": 10,
						},
					},
				},
			},
		},
	}
	if err := writePrettyJSON(filepath.Join(targetDir, "hooks.json"), hooksJSON); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(targetDir, "assets", "logo.svg"), []byte(defaultPluginLogoSVG), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(targetDir, "rules", "AGENTS.md"), []byte(defaultPluginAgentsMD), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(targetDir, "skills", "devsite-publish", "SKILL.md"), []byte(defaultPluginSkillMD), 0o644); err != nil {
		return err
	}
	return nil
}

func validatePluginDir(dir string) []string {
	var issues []string

	// 1. plugin.json whitelist validation
	pjPath := filepath.Join(dir, "plugin.json")
	pjBytes, err := os.ReadFile(pjPath)
	if err != nil {
		issues = append(issues, "missing plugin.json: "+err.Error())
	} else {
		var raw map[string]any
		if err := json.Unmarshal(pjBytes, &raw); err != nil {
			issues = append(issues, "invalid plugin.json: "+err.Error())
		} else {
			allowed := map[string]bool{
				"name": true, "displayName": true, "version": true, "description": true,
				"logo": true, "author": true, "homepage": true, "repository": true,
				"suggestedPrompts": true, "disabled": true,
			}
			for k := range raw {
				if !allowed[k] {
					issues = append(issues, fmt.Sprintf("plugin.json contains non-whitelisted top-level key %q", k))
				}
			}
			if raw["name"] != "devsite" {
				issues = append(issues, fmt.Sprintf("plugin.json name must be 'devsite', got %v", raw["name"]))
			}
			if sp, ok := raw["suggestedPrompts"].([]any); ok && len(sp) > 3 {
				issues = append(issues, fmt.Sprintf("plugin.json suggestedPrompts exceeds max 3 (got %d)", len(sp)))
			}
			if logo, ok := raw["logo"].(string); ok && logo != "" {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(logo))); err != nil {
					issues = append(issues, "logo file missing: "+logo)
				}
			}
		}
	}

	// 2. mcp_config.json
	mcPath := filepath.Join(dir, "mcp_config.json")
	mcBytes, err := os.ReadFile(mcPath)
	if err != nil {
		issues = append(issues, "missing mcp_config.json: "+err.Error())
	} else {
		var mc struct {
			MCPServers map[string]struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal(mcBytes, &mc); err != nil {
			issues = append(issues, "invalid mcp_config.json: "+err.Error())
		} else if srv, ok := mc.MCPServers["devsite"]; !ok || srv.Command == "" {
			issues = append(issues, "mcp_config.json must define mcpServers.devsite with non-empty command")
		}
	}

	// 3. hooks.json MUST live directly at plugin root
	hooksPath := filepath.Join(dir, "hooks.json")
	hBytes, err := os.ReadFile(hooksPath)
	if err != nil {
		issues = append(issues, "missing root hooks.json: "+err.Error())
	} else {
		var hooks map[string]map[string]any
		if err := json.Unmarshal(hBytes, &hooks); err != nil {
			issues = append(issues, "invalid hooks.json: "+err.Error())
		} else {
			foundSession := false
			foundPreTool := false
			for _, grp := range hooks {
				if ss, ok := grp["SessionStart"].([]any); ok && len(ss) > 0 {
					foundSession = true
					if first, ok := ss[0].(map[string]any); ok {
						if _, hasHooks := first["hooks"]; hasHooks {
							issues = append(issues, "hooks.json SessionStart must be a flat handler array, not grouped")
						}
					}
				}
				if pt, ok := grp["PreToolUse"].([]any); ok && len(pt) > 0 {
					foundPreTool = true
					if first, ok := pt[0].(map[string]any); ok {
						if _, hasHooks := first["hooks"]; !hasHooks {
							issues = append(issues, "hooks.json PreToolUse must be a grouped matcher/hooks array")
						}
					}
				}
			}
			if !foundSession {
				issues = append(issues, "hooks.json missing SessionStart hook")
			}
			if !foundPreTool {
				issues = append(issues, "hooks.json missing PreToolUse hook")
			}
		}
	}

	// 4. rules/AGENTS.md (no YAML frontmatter, < 24,000 bytes)
	agentsPath := filepath.Join(dir, "rules", "AGENTS.md")
	aBytes, err := os.ReadFile(agentsPath)
	if err != nil {
		issues = append(issues, "missing rules/AGENTS.md: "+err.Error())
	} else {
		trimmed := strings.TrimSpace(string(aBytes))
		if strings.HasPrefix(trimmed, "---") {
			issues = append(issues, "rules/AGENTS.md must NOT contain YAML frontmatter")
		}
		if len(aBytes) >= 24000 {
			issues = append(issues, fmt.Sprintf("rules/AGENTS.md exceeds 24,000 bytes (%d)", len(aBytes)))
		}
	}

	// 5. skills/devsite-publish/SKILL.md (must start with YAML frontmatter containing name & description)
	skillPath := filepath.Join(dir, "skills", "devsite-publish", "SKILL.md")
	sBytes, err := os.ReadFile(skillPath)
	if err != nil {
		issues = append(issues, "missing skills/devsite-publish/SKILL.md: "+err.Error())
	} else {
		s := string(sBytes)
		if !strings.HasPrefix(s, "---\n") && !strings.HasPrefix(s, "---\r\n") {
			issues = append(issues, "skills/devsite-publish/SKILL.md must start with YAML frontmatter")
		}
		if !strings.Contains(s, "name: devsite-publish") || !strings.Contains(s, "description:") {
			issues = append(issues, "skills/devsite-publish/SKILL.md frontmatter must declare name and description")
		}
	}

	return issues
}

func writePrettyJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// copyBinarySafe writes to dst+".tmp" first and swaps it into place safely on Windows
// even when dst is currently locked by a running MCP server process.
func copyBinarySafe(src, dst string, mode os.FileMode, isWin bool) error {
	tmp := dst + ".tmp"
	if err := copyFile(src, tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err == nil {
		return nil
	} else if !isWin {
		_ = os.Remove(tmp)
		return err
	}

	old := dst + ".old"
	_ = os.Remove(old)
	if _, statErr := os.Stat(dst); statErr == nil {
		if err := os.Rename(dst, old); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("replace in-use binary (rename to .old failed): %w", err)
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		if _, oldErr := os.Stat(old); oldErr == nil {
			_ = os.Rename(old, dst)
		}
		_ = os.Remove(tmp)
		return fmt.Errorf("replace in-use binary (rename .tmp failed): %w", err)
	}
	// Best-effort cleanup of previous binary; it may remain locked until host restarts.
	_ = os.Remove(old)
	return nil
}

func sameCleanPath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}

const defaultPluginLogoSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128" width="128" height="128" role="img" aria-label="DevSite">
  <defs>
    <linearGradient id="devsite-bg" x1="14" y1="14" x2="114" y2="114" gradientUnits="userSpaceOnUse">
      <stop offset="0%" stop-color="#2563EB"/>
      <stop offset="100%" stop-color="#0EA5E9"/>
    </linearGradient>
  </defs>
  <rect x="12" y="12" width="104" height="104" rx="24" fill="url(#devsite-bg)"/>
  <path d="M64 28L34 45.3V80L64 97.3L94 80V45.3L64 28Z" fill="none" stroke="#FFFFFF" stroke-width="6.5" stroke-linejoin="round"/>
  <path d="M34 45.3L64 62.7L94 45.3M64 62.7V97.3" fill="none" stroke="#FFFFFF" stroke-width="6.5" stroke-linecap="round" stroke-linejoin="round"/>
  <circle cx="64" cy="62.7" r="5" fill="#FFFFFF"/>
</svg>
`

const defaultPluginAgentsMD = `# DevSite 原型预览、发布与需求交付规范

当用户涉及产品原型预览、发布、分享链接、需求分析、版本对比、源码拉取或批注协作时，必须严格遵守以下规则：

## 1. 工具优先原则
- 所有原型预览、发布、查询、权限修改、版本回滚、删除、需求读取、版本对比、源码拉取与批注协作操作，必须优先使用 ` + "`devsite_*`" + ` MCP 工具。
- 禁止通过 ` + "`run_command`" + ` 手动拼接 ` + "`curl`" + `、PowerShell ` + "`Invoke-RestMethod`" + ` 或自定义脚本直连 DevSite ` + "`/api/v1/`" + ` 接口。
- 首次连接 DevSite 服务端时，直接引导用户在 DevSite 插件面板内输入服务端地址与管理员密码完成绑定（无需让用户打开终端运行 CLI 登录命令）。

## 2. 需求分析与研发交接流程（收到 DevSite 链接或 Slug 时）
当用户粘贴 DevSite 链接（如 ` + "`https://host/s/<slug>`" + ` 或 ` + "`https://host/s/<slug>/v/<n>/`" + `）或要求基于原型理解/实现需求时：
1. 优先调用 ` + "`devsite_get_spec`" + `（直接传入 ` + "`url`" + ` 或 ` + "`projectSlug`" + `）获取完整 AI 需求简报：需求状态、分组目录、页面树、项目/页面级 PRD、全部持久化 ` + "`spec`" + ` 规格批注（含 ` + "`pin#`" + ` 与 ` + "`anchorLabel`" + `）以及待处理 ` + "`review`" + ` 讨论线程。
2. 如需深入了解某个页面的交互结构、表单字段、按钮文案或设计令牌，调用 ` + "`devsite_read_page`" + `（可按需开启 ` + "`includeSource`" + `）。
3. 当用户询问“相比上一版改了什么”或进行增量开发时，调用 ` + "`devsite_diff_versions`" + ` 获取变更文件、文本 Diff 与批注增删变化。
4. 当需要直接阅读或检索整套原型 HTML/CSS/JS/Markdown 文件时，调用 ` + "`devsite_pull`" + ` 拉取原型文件与编译好的 ` + "`SPECS.md`" + ` 到 ` + "`<workspace>/.devsite-ref/<slug>`" + `。
5. 当 PM 需要补充规格说明/页面 PRD 或研发需要提交技术疑问、回复批注、推进需求状态时，调用 ` + "`devsite_annotate`" + `（` + "`create`" + ` / ` + "`reply`" + ` / ` + "`update`" + ` / ` + "`upsert_page_spec`" + ` / ` + "`set_status`" + `）。

## 3. 零凭据泄密红线
- ` + "`.devsite.json`" + ` 与 ` + "`${PLUGIN_DATA}/state.json`" + ` 严禁写入任何 API Token、口令或私钥。
- 严禁读取、打印、记录或向用户回显 ` + "`~/.devsite/credentials.json`" + ` 的内容或任何以 ` + "`dsk_`" + ` 开头的明文 Token。
- 发布原型时严禁将 ` + "`.env`" + `、` + "`.env.*`" + `、` + "`.git/`" + `、` + "`node_modules/`" + `、` + "`*.pem`" + `、` + "`*.key`" + `、` + "`id_rsa*`" + ` 或本地数据库文件纳入打包范围。

## 4. 发布前强校验
- 发布前确认目标原型包含合法入口 HTML（默认 ` + "`index.html`" + ` 或独立 ` + "`.html`" + ` 原型文件），并自动避免上传敏感文件或超大无关资产。

## 5. 高危变更二次确认
- 执行以下操作前，必须先获得用户明确确认：
  1. 删除历史版本或下线删除整个站点；
  2. 将已有站点的访问权限从 ` + "`password`" + ` / ` + "`token`" + ` 降级为 ` + "`public`" + `；
  3. 回滚覆盖当前线上活跃版本。
`

const defaultPluginSkillMD = `---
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

当用户想看原型、自己点发布、浏览远端需求或管理分享口令/版本/批注时，优先调用 ` + "`devsite_open_panel`" + `（可传入 ` + "`dir`" + ` 自动聚焦刚生成或修改的原型）：
- 插件会自动扫描工作区 HTML 原型并实时预览（即使尚未连接远端服务端）。
- 若未连接服务端，点击「发布为站点」或连接远端需求库时，在面板内输入服务端地址与管理员密码即可自动完成连接。
- 首次发布自动分配无冲突随机短码链接（如 ` + "`/s/k8m2x9q4`" + `），后续修改原地点击「更新站点」。

## 2. 对话侧发布路径（当用户明确要求由 AI 直接发布时）

1. 确认目标原型目录或 HTML 文件真实存在，且不包含 ` + "`.env`" + `、` + "`.git/`" + `、` + "`node_modules/`" + `、` + "`*.pem`" + `、` + "`*.key`" + `、` + "`credentials.json`" + `。
2. 调用 ` + "`devsite_publish`" + ` 先做 ` + "`dryRun: true`" + ` 预扫描，确认无 ` + "`ERR_FORBIDDEN_FILE`" + ` 且文件数合理。
3. 未指定访问策略时向用户确认是否需要口令保护；提炼一句简明中文 ` + "`note`" + `。
4. 调用 ` + "`devsite_publish`" + `（` + "`dryRun: false`" + `）；若返回 ` + "`ERR_AUTH_REQUIRED`" + `，调用 ` + "`devsite_open_panel`" + ` 并提示用户在面板内输入服务端地址与管理员密码完成连接，不要要求用户使用终端 CLI。
5. 发布成功后输出精简交付卡片（项目/版本、在线预览链接、锁定版本链接、访问策略与有效期），并提示可通过 ` + "`devsite_open_panel`" + ` 打开侧边栏扫码分享或查看批注。

## 3. 需求分析与研发交接路径（收到 DevSite 链接或 Slug 时）

1. 调用 ` + "`devsite_get_spec`" + `（直接传 ` + "`url`" + ` 或 ` + "`projectSlug`" + `）读取完整 AI 需求简报（状态、分组、页面树、项目/页面 PRD、持久化 ` + "`spec`" + ` 规格批注、待处理 ` + "`review`" + ` 讨论）。
2. 如需单页详细结构、表单控件、按钮文案或 CSS 设计令牌，调用 ` + "`devsite_read_page`" + `。
3. 如需查看版本演进与批注变更，调用 ` + "`devsite_diff_versions`" + `（可指定 ` + "`fromVersion`" + ` / ` + "`toVersion`" + `）。
4. 如需本地完整阅读原型源码与 ` + "`SPECS.md`" + `，调用 ` + "`devsite_pull`" + `（默认落盘 ` + "`<workspace>/.devsite-ref/<slug>`" + `，严防路径穿越）。

## 4. 双向批注与需求状态协作

使用 ` + "`devsite_annotate`" + ` 完成产品与研发双向反馈：
- **补充规格批注（PM/AI）**：` + "`action: \"create\"`" + `, ` + "`kind: \"spec\"`" + `, ` + "`category: \"business_rule|interaction|api|edge_case|design\"`" + `, ` + "`anchorLabel`" + `, ` + "`body`" + `。
- **提交评审疑问或回复线程（Dev/AI）**：` + "`action: \"create\"`" + `（` + "`kind: \"review\"`" + `）或 ` + "`action: \"reply\"`" + `（传入 ` + "`parentId`" + `）。
- **更新批注或标记已解决**：` + "`action: \"update\"`" + `（传入 ` + "`commentId`" + `, ` + "`resolved`" + `, ` + "`body`" + ` 等）。
- **编写/更新页面级 PRD**：` + "`action: \"upsert_page_spec\"`" + `（传入 ` + "`pagePath`" + `, ` + "`title`" + `, ` + "`specMarkdown`" + `）。
- **变更需求状态**：` + "`action: \"set_status\"`" + `（传入 ` + "`demandStatus`" + `: ` + "`draft|review|approved|archived`" + `）。
`
