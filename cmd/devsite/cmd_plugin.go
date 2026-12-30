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
			if err := copyFile(exePath, dstBin, 0o755); err != nil {
				return fmt.Errorf("copy devsite binary: %w", err)
			}
		}
	}

	ver := strings.TrimPrefix(version.Version, "v")
	if ver == "" || strings.Contains(ver, "dev") {
		ver = "1.0.0"
	}

	pluginJSON := map[string]any{
		"name":        "devsite",
		"displayName": "DevSite Prototype Publisher",
		"version":     ver,
		"description": "一键将本地产品原型发布到 DevSite 远端站点，支持版本历史管理、访问控制、侧边栏即时预览与批注同步。",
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
			"检查当前目录原型并一键发布到 DevSite，生成可分享链接",
			"打开 DevSite 面板查看已发布原型的版本历史与访问策略",
			"将当前原型的访问权限修改为口令保护并设置 7 天有效期",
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
					"matcher": ".*devsite_publish.*|.*devsite_delete.*|run_command",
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

const defaultPluginAgentsMD = `# DevSite 原型发布与安全规范

当工作区存在 ` + "`.devsite.json`" + ` 或用户涉及产品原型发布、预览链接分享、版本管理时，必须严格遵守以下规则：

## 1. 工具优先原则
- 所有原型发布、项目查询、权限修改、版本回滚、删除与批注拉取操作，必须优先使用 ` + "`devsite_*`" + ` MCP 工具（如 ` + "`devsite_publish`" + `、` + "`devsite_list`" + `、` + "`devsite_get_info`" + `、` + "`devsite_open_panel`" + `）。
- 禁止通过 ` + "`run_command`" + ` 手动拼接 ` + "`curl`" + `、PowerShell ` + "`Invoke-RestMethod`" + ` 或自定义脚本直连 DevSite ` + "`/api/v1/`" + ` 接口。

## 2. 零凭据泄密红线
- ` + "`.devsite.json`" + ` 是可提交至 Git 的工作区配置文件，严禁向其中写入任何 API Token、口令或私钥。
- 严禁读取、打印、记录或向用户回显 ` + "`~/.devsite/credentials.json`" + ` 的内容或任何以 ` + "`dsk_`" + ` 开头的明文 Token。
- 发布原型时严禁将 ` + "`.env`" + `、` + "`.env.*`" + `、` + "`.git/`" + `、` + "`node_modules/`" + `、` + "`*.pem`" + `、` + "`*.key`" + `、` + "`id_rsa*`" + ` 或本地数据库文件纳入打包范围。

## 3. 发布前强校验
- 调用 ` + "`devsite_publish`" + ` 前，必须确认目标目录下存在合法的入口 HTML 文件（默认为 ` + "`index.html`" + `），且已检查 ` + "`.devsite.json`" + ` 的 ` + "`rootDir`" + ` 与 ` + "`ignore`" + ` 配置。
- 若发现目标目录包含未忽略的敏感文件或超大无关资产，必须先修正后再执行发布。

## 4. 高危变更二次确认
- 执行以下操作前，必须先获得用户明确确认：
  1. 调用 ` + "`devsite_delete`" + ` 删除版本或整个项目；
  2. 将已有项目的访问权限从 ` + "`password`" + ` / ` + "`token`" + ` 降级为 ` + "`public`" + `；
  3. 调用 ` + "`devsite_rollback`" + ` 覆盖当前线上活跃预览版本。
`

const defaultPluginSkillMD = `---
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
2. 检查根目录是否存在 ` + "`.devsite.json`" + `：
   - 若存在，读取 ` + "`projectSlug`" + `、` + "`rootDir`" + `、` + "`entry`" + `（默认 ` + "`index.html`" + `）、` + "`buildCmd`" + `、` + "`ignore`" + `、` + "`defaultAccess`" + `、` + "`defaultTTL`" + `。
   - 若不存在，结合目录名建议一个合法的小写连字符 ` + "`projectSlug`" + `，先向用户确认或生成不含任何密钥的 ` + "`.devsite.json`" + `。
3. 核实入口文件（默认 ` + "`<rootDir>/index.html`" + `）真实存在。

## 步骤 2：敏感文件与打包边界检查

1. 在正式发布前，先调用 ` + "`devsite_publish`" + ` 并设置 ` + "`dryRun: true`" + ` 进行预扫描。
2. 重点核查预扫描结果：
   - 确认 ` + "`.env`" + `、` + "`.env.*`" + `、` + "`.git/`" + `、` + "`node_modules/`" + `、` + "`*.pem`" + `、` + "`*.key`" + `、` + "`credentials.json`" + ` 未被包含。
   - 若命中 ` + "`ERR_FORBIDDEN_FILE`" + `，立即停止发布，提示用户将其移出目录后重试。

## 步骤 3：确认访问策略与版本说明

1. 若用户未明确指定访问级别，优先遵循 ` + "`.devsite.json`" + ` 的 ` + "`defaultAccess`" + ` 与 ` + "`defaultTTL`" + `；若即将以 ` + "`public`" + ` 首次对外发布，向用户确认是否需要改为 ` + "`password`" + ` 或 ` + "`token`" + `。
2. 根据改动自动提炼一句简明中文 ` + "`note`" + `（版本更新说明）。

## 步骤 4：执行发布

调用 MCP 工具 ` + "`devsite_publish`" + `（严禁使用 ` + "`curl`" + ` 手动拼装远端 API）：
- 传入 ` + "`dir`" + `、` + "`projectSlug`" + `、` + "`entry`" + `、` + "`note`" + `、` + "`access`" + `、` + "`ttl`" + `、` + "`runBuild`" + `（按需）与 ` + "`dryRun: false`" + `。
- 若返回 ` + "`ERR_AUTH_REQUIRED`" + `，提示用户在终端执行 ` + "`devsite login`" + ` 后重试。

## 步骤 5：输出标准交付卡片

发布成功后向用户输出包含项目与版本、在线预览链接、锁定版本链接、访问策略与有效期的交付卡片，并提示可调用 ` + "`devsite_open_panel`" + ` 打开侧边栏面板进行预览或管理历史版本。
`
