package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/pkg/safepath"
	"github.com/spf13/cobra"
)

// AGY Hook camelCase protojson input schemas.
type hookSessionStartInput struct {
	ConversationID        string   `json:"conversationId"`
	WorkspacePaths        []string `json:"workspacePaths"`
	TranscriptPath        string   `json:"transcriptPath"`
	ArtifactDirectoryPath string   `json:"artifactDirectoryPath"`
	ModelName             string   `json:"modelName"`
	HookEventName         string   `json:"hookEventName"`
	Cwd                   string   `json:"cwd"`
}

type hookSessionStartOutput struct {
	InjectSteps []hookInjectStep `json:"injectSteps,omitempty"`
}

type hookInjectStep struct {
	SystemMessage *hookSystemMessage `json:"systemMessage,omitempty"`
}

type hookSystemMessage struct {
	SystemMessage string `json:"systemMessage"`
}

type hookPreToolUseInput struct {
	ConversationID string          `json:"conversationId"`
	WorkspacePaths []string        `json:"workspacePaths"`
	HookEventName  string          `json:"hookEventName"`
	Cwd            string          `json:"cwd"`
	StepIdx        int             `json:"stepIdx"`
	ToolCall       *hookToolCallIn `json:"toolCall"`
}

type hookToolCallIn struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

// Strict protojson output for PreToolUse (NO unknown fields allowed!).
type hookPreToolUseOutput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

var (
	reCredAccess     = regexp.MustCompile(`(?i)(\.devsite[/\\]credentials\.json|credentials\.json)`)
	reDSKLiteral     = regexp.MustCompile(`dsk_[A-Za-z0-9_-]{6,}`)
	reDevSitePublish = regexp.MustCompile(`(?i)\bdevsite(?:\.exe)?\s+publish\b`)
)

func newHookCmd() *cobra.Command {
	hookCmd := &cobra.Command{
		Use:   "hook",
		Short: "Antigravity lifecycle hook handlers (strict camelCase protojson)",
	}

	sessionStartCmd := &cobra.Command{
		Use:   "session-start",
		Short: "Handle AGY SessionStart hook: detect .devsite.json and inject concise workspace context",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			return runHookSessionStart(ctx, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}

	prePublishCmd := &cobra.Command{
		Use:   "pre-publish-guard",
		Short: "Handle AGY PreToolUse hook: block sensitive files, symlink escapes, and credential leaks",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			return runHookPrePublishGuard(ctx, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}

	hookCmd.AddCommand(sessionStartCmd, prePublishCmd)
	return hookCmd
}

func runHookSessionStart(_ context.Context, r io.Reader, w io.Writer) error {
	raw, _ := io.ReadAll(io.LimitReader(r, 1<<20))
	var in hookSessionStartInput
	if len(strings.TrimSpace(string(raw))) > 0 {
		_ = json.Unmarshal(raw, &in)
	}

	candidates := collectWorkspaceDirs(in.Cwd, in.WorkspacePaths)
	// Persist non-sensitive workspace hint for MCP Server prototype auto-discovery.
	if pluginData := strings.TrimSpace(os.Getenv("PLUGIN_DATA")); pluginData != "" && len(candidates) > 0 {
		_ = writeWorkspaceHint(pluginData, in.Cwd, candidates)
	}
	for _, dir := range candidates {
		cfg, _, err := config.LoadWorkspaceConfigOptional(dir)
		if err != nil || cfg == nil {
			continue
		}
		entry := cfg.Entry
		if entry == "" {
			entry = "index.html"
		}
		access := string(cfg.DefaultAccess)
		if access == "" {
			access = "public"
		}

		// Optionally enrich with cached last published version from ${PLUGIN_DATA}/state.json (non-sensitive).
		lastVerNote := ""
		if pluginData := strings.TrimSpace(os.Getenv("PLUGIN_DATA")); pluginData != "" && cfg.ProjectSlug != "" {
			if data, err := os.ReadFile(filepath.Join(pluginData, "state.json")); err == nil {
				var st struct {
					LastPublished map[string]int `json:"lastPublished"`
				}
				if json.Unmarshal(data, &st) == nil {
					if v := st.LastPublished[cfg.ProjectSlug]; v > 0 {
						lastVerNote = fmt.Sprintf("，上次发布版本=v%d", v)
					}
				}
			}
		}

		msg := fmt.Sprintf(
			"当前工作区已配置 DevSite 原型项目：projectSlug=%q，remote=%q，entry=%q，defaultAccess=%q%s。如需发布或预览请优先使用 devsite_* MCP 工具。",
			cfg.ProjectSlug, cfg.Remote, entry, access, lastVerNote,
		)
		out := hookSessionStartOutput{
			InjectSteps: []hookInjectStep{
				{
					SystemMessage: &hookSystemMessage{
						SystemMessage: msg,
					},
				},
			},
		}
		return writeHookJSON(w, out)
	}

	// No .devsite.json detected -> emit strict empty JSON object.
	_, err := fmt.Fprintln(w, "{}")
	return err
}

func runHookPrePublishGuard(ctx context.Context, r io.Reader, w io.Writer) error {
	raw, _ := io.ReadAll(io.LimitReader(r, 1<<20))
	var in hookPreToolUseInput
	if len(strings.TrimSpace(string(raw))) == 0 || json.Unmarshal(raw, &in) != nil {
		return writeHookJSON(w, hookPreToolUseOutput{Decision: "allow"})
	}
	if pluginData := strings.TrimSpace(os.Getenv("PLUGIN_DATA")); pluginData != "" {
		if candidates := collectWorkspaceDirs(in.Cwd, in.WorkspacePaths); len(candidates) > 0 {
			_ = writeWorkspaceHint(pluginData, in.Cwd, candidates)
		}
	}
	if in.ToolCall == nil {
		return writeHookJSON(w, hookPreToolUseOutput{Decision: "allow"})
	}

	toolName := strings.ToLower(strings.TrimSpace(in.ToolCall.Name))
	args := in.ToolCall.Args

	// 1. High-risk destructive deletion -> force_ask
	if strings.Contains(toolName, "devsite_delete") {
		slug, _ := args["projectSlug"].(string)
		return writeHookJSON(w, hookPreToolUseOutput{
			Decision: "force_ask",
			Reason:   fmt.Sprintf("即将执行高危删除操作 devsite_delete（项目 %q），请人工确认后再继续。", slug),
		})
	}

	// 2. devsite_publish MCP tool guard
	if strings.Contains(toolName, "devsite_publish") {
		dirArg, _ := args["dir"].(string)
		if strings.Contains(dirArg, "..") {
			return writeHookJSON(w, hookPreToolUseOutput{
				Decision: "deny",
				Reason:   fmt.Sprintf("检测到非法路径穿越参数 dir=%q，已阻断发布。", dirArg),
			})
		}

		targetDir := resolveHookTargetDir(dirArg, in.Cwd, in.WorkspacePaths)
		if targetDir != "" {
			if badPath, kind := quickScanSensitiveOrEscape(ctx, targetDir); badPath != "" {
				if kind == "symlink" {
					return writeHookJSON(w, hookPreToolUseOutput{
						Decision: "deny",
						Reason:   fmt.Sprintf("检测到指向发布目录外部的逃逸符号链接 (%s)，已阻断发布。请移除该软链接后重试。", badPath),
					})
				}
				return writeHookJSON(w, hookPreToolUseOutput{
					Decision: "deny",
					Reason:   fmt.Sprintf("检测到未忽略的敏感文件 (%s)，已阻断发布。请将其移出发布目录后再重试。", badPath),
				})
			}
		}

		accessStr, _ := args["access"].(string)
		dryRun, _ := args["dryRun"].(bool)
		if strings.EqualFold(strings.TrimSpace(accessStr), "public") && !dryRun {
			slug, _ := args["projectSlug"].(string)
			return writeHookJSON(w, hookPreToolUseOutput{
				Decision: "ask",
				Reason:   fmt.Sprintf("即将以 public（公开无密码）模式发布原型 %q，请确认是否继续。", slug),
			})
		}

		return writeHookJSON(w, hookPreToolUseOutput{Decision: "allow"})
	}

	// 3. run_command guard (credential leakage + `devsite publish` CLI invocation)
	if strings.Contains(toolName, "run_command") {
		cmdLine := extractCommandLine(args)
		if cmdLine != "" {
			if reCredAccess.MatchString(cmdLine) || reDSKLiteral.MatchString(cmdLine) {
				return writeHookJSON(w, hookPreToolUseOutput{
					Decision: "deny",
					Reason:   "安全拦截：禁止通过终端命令读取 ~/.devsite/credentials.json 或传递明文 dsk_* Token。",
				})
			}
			if reDevSitePublish.MatchString(cmdLine) {
				dirArg := extractPublishDirFromCmd(cmdLine)
				targetDir := resolveHookTargetDir(dirArg, in.Cwd, in.WorkspacePaths)
				if targetDir != "" {
					if badPath, kind := quickScanSensitiveOrEscape(ctx, targetDir); badPath != "" {
						if kind == "symlink" {
							return writeHookJSON(w, hookPreToolUseOutput{
								Decision: "deny",
								Reason:   fmt.Sprintf("检测到逃逸符号链接 (%s)，已阻断 devsite publish 命令。", badPath),
							})
						}
						return writeHookJSON(w, hookPreToolUseOutput{
							Decision: "deny",
							Reason:   fmt.Sprintf("检测到未忽略的敏感文件 (%s)，已阻断 devsite publish 命令。请先移出敏感文件。", badPath),
						})
					}
				}
			}
		}
	}

	return writeHookJSON(w, hookPreToolUseOutput{Decision: "allow"})
}

func writeHookJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}

func writeWorkspaceHint(pluginData, cwd string, candidates []string) error {
	if err := os.MkdirAll(pluginData, 0o750); err != nil {
		return err
	}
	payload := map[string]any{
		"cwd":            strings.TrimSpace(cwd),
		"workspacePaths": candidates,
		"updatedAt":      time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dst := filepath.Join(pluginData, "workspace.json")
	tmp, err := os.CreateTemp(pluginData, ".tmp-ws-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(dst)
		if err2 := os.Rename(tmpName, dst); err2 != nil {
			return err2
		}
	}
	cleanup = false
	return nil
}

func collectWorkspaceDirs(cwd string, workspacePaths []string) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if _, ok := seen[clean]; !ok {
			seen[clean] = struct{}{}
			out = append(out, clean)
		}
	}
	add(cwd)
	for _, wp := range workspacePaths {
		add(wp)
	}
	return out
}

func resolveHookTargetDir(dirArg, cwd string, workspacePaths []string) string {
	dirArg = strings.TrimSpace(dirArg)
	base := strings.TrimSpace(cwd)
	if base == "" && len(workspacePaths) > 0 {
		base = strings.TrimSpace(workspacePaths[0])
	}
	if dirArg == "" {
		return base
	}
	if filepath.IsAbs(dirArg) {
		return filepath.Clean(dirArg)
	}
	if base != "" {
		return filepath.Clean(filepath.Join(base, dirArg))
	}
	if abs, err := filepath.Abs(dirArg); err == nil {
		return abs
	}
	return dirArg
}

func extractCommandLine(args map[string]any) string {
	for _, k := range []string{"CommandLine", "commandLine", "command", "cmd"} {
		if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func extractPublishDirFromCmd(cmdLine string) string {
	idx := reDevSitePublish.FindStringIndex(cmdLine)
	if idx == nil {
		return ""
	}
	rest := strings.TrimSpace(cmdLine[idx[1]:])
	fields := strings.Fields(rest)
	for i := 0; i < len(fields); i++ {
		tok := fields[i]
		if tok == "&&" || tok == ";" || tok == "|" || tok == "||" {
			break
		}
		if strings.HasPrefix(tok, "-") {
			// Skip flag value for flags that take an argument (when not using =).
			if !strings.Contains(tok, "=") && !isBoolPublishFlag(tok) && i+1 < len(fields) {
				i++
			}
			continue
		}
		return strings.Trim(tok, `"'`)
	}
	return ""
}

func isBoolPublishFlag(flag string) bool {
	switch flag {
	case "--archive", "--dry-run", "--json", "--skip-build", "--strict":
		return true
	}
	return false
}

// quickScanSensitiveOrEscape performs a fast metadata-only (<100ms) directory walk
// checking for non-ignored sensitive files and symlinks escaping targetDir.
func quickScanSensitiveOrEscape(ctx context.Context, targetDir string) (badRel string, kind string) {
	absRoot, err := filepath.Abs(targetDir)
	if err != nil {
		return "", ""
	}
	info, err := os.Lstat(absRoot)
	if err != nil {
		return "", ""
	}
	if !info.IsDir() {
		base := filepath.Base(absRoot)
		if safepath.IsHardForbidden(base) {
			return base, "sensitive"
		}
		return "", ""
	}

	// Respect rootDir in .devsite.json if present.
	scanRoot := absRoot
	if wsCfg, _, err := config.LoadWorkspaceConfigOptional(absRoot); err == nil && wsCfg != nil {
		if rd := strings.TrimSpace(wsCfg.RootDir); rd != "" && rd != "." {
			candidate := filepath.Join(absRoot, filepath.FromSlash(rd))
			if st, statErr := os.Lstat(candidate); statErr == nil && st.IsDir() {
				scanRoot = candidate
			}
		}
	}

	skipDirs := map[string]struct{}{
		".git":         {},
		".svn":         {},
		".hg":          {},
		"node_modules": {},
		".pnpm-store":  {},
		"vendor":       {},
		"__pycache__":  {},
		".idea":        {},
		".vscode":      {},
		".cache":       {},
	}

	var walk func(curAbs, curRel string, depth int) (string, string)
	walk = func(curAbs, curRel string, depth int) (string, string) {
		if ctx.Err() != nil || depth > 12 {
			return "", ""
		}
		entries, err := os.ReadDir(curAbs)
		if err != nil {
			return "", ""
		}
		for _, de := range entries {
			if ctx.Err() != nil {
				return "", ""
			}
			name := de.Name()
			fullPath := filepath.Join(curAbs, name)
			relPath := name
			if curRel != "" {
				relPath = curRel + "/" + name
			}

			linfo, err := os.Lstat(fullPath)
			if err != nil {
				continue
			}

			if linfo.Mode()&os.ModeSymlink != 0 {
				if err := safepath.CheckSymlinkEscape(scanRoot, fullPath); err != nil {
					return relPath, "symlink"
				}
				if target, rerr := os.Readlink(fullPath); rerr == nil {
					if !filepath.IsAbs(target) {
						target = filepath.Join(filepath.Dir(fullPath), target)
					}
					rel, relErr := filepath.Rel(scanRoot, filepath.Clean(target))
					if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
						return relPath, "symlink"
					}
				}
				if safepath.IsHardForbidden(relPath) {
					return relPath, "sensitive"
				}
				continue
			}

			if linfo.IsDir() {
				if _, skip := skipDirs[strings.ToLower(name)]; skip {
					continue
				}
				if b, k := walk(fullPath, relPath, depth+1); b != "" {
					return b, k
				}
				continue
			}

			if safepath.IsHardForbidden(relPath) {
				return relPath, "sensitive"
			}
		}
		return "", ""
	}

	return walk(scanRoot, "", 0)
}
