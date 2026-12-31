package e2e

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAGYPlugin_ValidateAndManifestCompliance(t *testing.T) {
	pluginDir := filepath.Join(repoRoot(t), "plugins", "devsite")

	// 1. Run real `agy plugin validate <pluginDir> --strict --json`
	agyPath, err := exec.LookPath("agy")
	if err != nil {
		t.Fatalf("agy CLI not found in PATH: %v", err)
	}
	cmd := exec.Command(agyPath, "plugin", "validate", pluginDir, "--strict", "--json")
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("agy plugin validate failed: %v\nstdout=%s\nstderr=%s", err, outBuf.String(), errBuf.String())
	}

	var valRes struct {
		Name     string `json:"name"`
		Findings []any  `json:"findings"`
	}
	if err := json.Unmarshal(outBuf.Bytes(), &valRes); err != nil {
		t.Fatalf("parse agy plugin validate JSON %q: %v", outBuf.String(), err)
	}
	if valRes.Name != "devsite" {
		t.Fatalf("expected plugin name=devsite, got %q", valRes.Name)
	}
	if len(valRes.Findings) != 0 {
		t.Fatalf("expected 0 errors & 0 warnings in strict validate, got findings: %+v", valRes.Findings)
	}

	// 2. Validate plugin.json whitelist keys & suggestedPrompts <= 3
	pjRaw, err := os.ReadFile(filepath.Join(pluginDir, "plugin.json"))
	if err != nil {
		t.Fatalf("read plugin.json: %v", err)
	}
	var pjMap map[string]any
	if err := json.Unmarshal(pjRaw, &pjMap); err != nil {
		t.Fatalf("unmarshal plugin.json: %v", err)
	}
	allowedKeys := map[string]bool{
		"name": true, "displayName": true, "version": true, "description": true,
		"logo": true, "author": true, "homepage": true, "repository": true,
		"license": true, "keywords": true, "suggestedPrompts": true, "disabled": true,
	}
	for k := range pjMap {
		if !allowedKeys[k] {
			t.Fatalf("plugin.json contains non-whitelist key %q", k)
		}
	}
	prompts, ok := pjMap["suggestedPrompts"].([]any)
	if !ok || len(prompts) == 0 || len(prompts) > 3 {
		t.Fatalf("suggestedPrompts must have 1..3 items, got %v", pjMap["suggestedPrompts"])
	}

	// 3. Validate rules/AGENTS.md has NO YAML frontmatter and < 24000 bytes
	agentsRaw, err := os.ReadFile(filepath.Join(pluginDir, "rules", "AGENTS.md"))
	if err != nil {
		t.Fatalf("read rules/AGENTS.md: %v", err)
	}
	if strings.HasPrefix(strings.TrimSpace(string(agentsRaw)), "---") {
		t.Fatalf("rules/AGENTS.md must NOT have YAML frontmatter")
	}
	if len(agentsRaw) >= 24000 {
		t.Fatalf("rules/AGENTS.md size %d >= 24000 bytes", len(agentsRaw))
	}

	// 4. Validate skills/devsite-publish/SKILL.md has valid frontmatter with name & description
	skillRaw, err := os.ReadFile(filepath.Join(pluginDir, "skills", "devsite-publish", "SKILL.md"))
	if err != nil {
		t.Fatalf("read skills/devsite-publish/SKILL.md: %v", err)
	}
	skillStr := strings.ReplaceAll(string(skillRaw), "\r\n", "\n")
	if !strings.HasPrefix(skillStr, "---\n") {
		t.Fatalf("SKILL.md must start with YAML frontmatter ---")
	}
	parts := strings.SplitN(skillStr[4:], "\n---", 2)
	if len(parts) < 2 {
		t.Fatalf("SKILL.md missing closing frontmatter delimiter ---")
	}
	fm := parts[0]
	if !strings.Contains(fm, "name:") || !strings.Contains(fm, "description:") {
		t.Fatalf("SKILL.md frontmatter missing name or description:\n%s", fm)
	}

	// 5. Validate hooks.json is located at plugin root and has valid structure
	hooksRaw, err := os.ReadFile(filepath.Join(pluginDir, "hooks.json"))
	if err != nil {
		t.Fatalf("hooks.json must be at plugin root: %v", err)
	}
	var hooksMap map[string]any
	if err := json.Unmarshal(hooksRaw, &hooksMap); err != nil {
		t.Fatalf("hooks.json invalid JSON: %v", err)
	}
	if len(hooksMap) == 0 {
		t.Fatalf("hooks.json is empty")
	}
}

func TestAGYPlugin_MCPServer_Full11ToolsAndSecurity(t *testing.T) {
	srv := startRemoteServer(t)
	pBin := pluginBinary(t)
	protoDir := filepath.Join(t.TempDir(), "mcp-e2e-proto")
	createSamplePrototype(t, protoDir, "MCP E2E V1")

	// =========================================================================
	// Phase A: Unauthenticated MCP Session (initialize, tools/list, resources, unauth behavior)
	// =========================================================================
	unauthDataDir := t.TempDir()
	unauthDevSiteDir := t.TempDir()
	mcUnauth := startMCPClient(t, pBin, unauthDataDir, unauthDevSiteDir, protoDir)

	// 1. initialize
	initFrame := mcUnauth.Call("initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "e2e-test", "version": "1.0.0"},
	})
	if initFrame.Error != nil {
		t.Fatalf("initialize error: %+v", initFrame.Error)
	}
	var initRes struct {
		Capabilities struct {
			Tools     map[string]any `json:"tools"`
			Resources map[string]any `json:"resources"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(initFrame.Result, &initRes); err != nil {
		t.Fatalf("unmarshal initialize: %v", err)
	}
	if initRes.Capabilities.Tools == nil || initRes.Capabilities.Resources == nil {
		t.Fatalf("initialize missing tools or resources capability: %s", string(initFrame.Result))
	}
	mcUnauth.Notify("notifications/initialized", nil)

	// 2. tools/list -> exact 16 tools + SEP-1865 metadata
	listFrame := mcUnauth.Call("tools/list", nil)
	if listFrame.Error != nil {
		t.Fatalf("tools/list error: %+v", listFrame.Error)
	}
	var toolsRes struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Meta        map[string]any `json:"_meta"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(listFrame.Result, &toolsRes); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(toolsRes.Tools) != 16 {
		t.Fatalf("expected exactly 16 MCP tools, got %d", len(toolsRes.Tools))
	}
	toolByName := map[string]map[string]any{}
	for _, tl := range toolsRes.Tools {
		if tl.InputSchema == nil || tl.InputSchema["type"] != "object" {
			t.Fatalf("tool %q has invalid inputSchema: %+v", tl.Name, tl.InputSchema)
		}
		toolByName[tl.Name] = tl.Meta
	}
	for _, newTool := range []string{
		"devsite_get_spec",
		"devsite_read_page",
		"devsite_diff_versions",
		"devsite_pull",
		"devsite_annotate",
	} {
		if _, ok := toolByName[newTool]; !ok {
			t.Fatalf("tools/list missing Wave 2 tool %q", newTool)
		}
	}

	// Verify devsite_open_panel _meta
	panelMeta := toolByName["devsite_open_panel"]
	if panelMeta == nil {
		t.Fatal("devsite_open_panel missing _meta")
	}
	uiMeta, _ := panelMeta["ui"].(map[string]any)
	if uiMeta["resourceUri"] != "ui://devsite/panel.html" {
		t.Fatalf("expected devsite_open_panel _meta.ui.resourceUri=ui://devsite/panel.html, got %v", uiMeta["resourceUri"])
	}
	agyUI, _ := panelMeta["com.google.antigravity/ui"].(map[string]any)
	eps, _ := agyUI["entrypoints"].([]any)
	seenEP := map[string]bool{}
	for _, ep := range eps {
		if m, ok := ep.(map[string]any); ok {
			if tp, ok := m["type"].(string); ok {
				seenEP[tp] = true
			}
		}
	}
	if !seenEP["aux_pane"] || !seenEP["global"] {
		t.Fatalf("devsite_open_panel entrypoints must include aux_pane and global, got %v", eps)
	}

	// Verify devsite_app_state and devsite_app_action visibility == ["app"]
	for _, appTool := range []string{"devsite_app_state", "devsite_app_action"} {
		m := toolByName[appTool]
		ui, _ := m["ui"].(map[string]any)
		vis, _ := ui["visibility"].([]any)
		if len(vis) != 1 || vis[0] != "app" {
			t.Fatalf("tool %q must have _meta.ui.visibility=[\"app\"], got %v", appTool, ui)
		}
	}

	// 3. resources/list & resources/read ui://devsite/panel.html
	resListFrame := mcUnauth.Call("resources/list", nil)
	if resListFrame.Error != nil {
		t.Fatalf("resources/list error: %+v", resListFrame.Error)
	}
	if !strings.Contains(string(resListFrame.Result), "ui://devsite/panel.html") {
		t.Fatalf("resources/list missing ui://devsite/panel.html: %s", string(resListFrame.Result))
	}

	resReadFrame := mcUnauth.Call("resources/read", map[string]any{"uri": "ui://devsite/panel.html"})
	if resReadFrame.Error != nil {
		t.Fatalf("resources/read error: %+v", resReadFrame.Error)
	}
	var readRes struct {
		Contents []struct {
			URI      string         `json:"uri"`
			MimeType string         `json:"mimeType"`
			Text     string         `json:"text"`
			Meta     map[string]any `json:"_meta"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(resReadFrame.Result, &readRes); err != nil || len(readRes.Contents) != 1 {
		t.Fatalf("unmarshal resources/read: err=%v body=%s", err, string(resReadFrame.Result))
	}
	panelContent := readRes.Contents[0]
	if panelContent.MimeType != "text/html;profile=mcp-app" {
		t.Fatalf("expected mimeType=text/html;profile=mcp-app, got %q", panelContent.MimeType)
	}
	if len(panelContent.Text) == 0 || len(panelContent.Text) >= 1024*1024 {
		t.Fatalf("panel HTML size out of bounds (0 < size < 1 MiB): %d", len(panelContent.Text))
	}
	for _, cdn := range []string{"fonts.googleapis.com", "cdn.jsdelivr.net", "unpkg.com"} {
		if strings.Contains(panelContent.Text, cdn) {
			t.Fatalf("panel HTML must not reference external CDN %q", cdn)
		}
	}
	if !strings.Contains(panelContent.Text, "preview-iframe") || !strings.Contains(panelContent.Text, "openLink") {
		t.Fatalf("panel HTML must include Option A preview-iframe and openLink logic")
	}
	resUI, _ := panelContent.Meta["ui"].(map[string]any)
	resCSP, _ := resUI["csp"].(map[string]any)
	frameDomains, _ := resCSP["frameDomains"].([]any)
	if len(frameDomains) != 1 {
		t.Fatalf("expected 1 dynamic loopback frameDomain, got %+v", resCSP)
	}
	fdStr, _ := frameDomains[0].(string)
	if !strings.HasPrefix(fdStr, "http://127.0.0.1:") {
		t.Fatalf("expected loopback frameDomain http://127.0.0.1:<port>, got %q", fdStr)
	}

	// 4. Unauthenticated tool calls: open_panel & app_state return authenticated=false; list returns ERR_AUTH_REQUIRED
	rOpenUnauth := mcUnauth.CallTool("devsite_open_panel", map[string]any{})
	if rOpenUnauth.IsError {
		t.Fatalf("unauthenticated devsite_open_panel should not error: %+v", rOpenUnauth)
	}
	if authed, _ := rOpenUnauth.StructuredContent["authenticated"].(bool); authed {
		t.Fatalf("expected authenticated=false on unauth devsite_open_panel, got %+v", rOpenUnauth.StructuredContent)
	}

	rStateUnauth := mcUnauth.CallTool("devsite_app_state", map[string]any{})
	if rStateUnauth.IsError {
		t.Fatalf("unauthenticated devsite_app_state should not error: %+v", rStateUnauth)
	}
	if authed, _ := rStateUnauth.StructuredContent["authenticated"].(bool); authed {
		t.Fatalf("expected authenticated=false on unauth devsite_app_state, got %+v", rStateUnauth.StructuredContent)
	}

	rListUnauth := mcUnauth.CallTool("devsite_list", map[string]any{})
	if !rListUnauth.IsError || rListUnauth.StructuredContent["errorCode"] != "ERR_AUTH_REQUIRED" {
		t.Fatalf("expected unauth devsite_list to return ERR_AUTH_REQUIRED, got %+v", rListUnauth)
	}
	mcUnauth.Close()

	// =========================================================================
	// Phase B: Authenticated MCP Session testing ALL 11 tools + zero token leak
	// =========================================================================
	authDataDir := t.TempDir()
	authDevSiteDir := t.TempDir()
	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", authDevSiteDir); err != nil {
		t.Fatalf("login for MCP session failed: %v", err)
	}

	mc := startMCPClient(t, pBin, authDataDir, authDevSiteDir, protoDir)
	_ = mc.Call("initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "e2e-auth", "version": "1.0.0"},
	})
	mc.Notify("notifications/initialized", nil)

	var allToolFrames []string
	callAndTrack := func(tool string, args map[string]any) mcpToolCallResult {
		t.Helper()
		res := mc.CallTool(tool, args)
		allToolFrames = append(allToolFrames, res.RawFrame)
		return res
	}

	// Tool 1: devsite_publish (v1)
	rPub1 := callAndTrack("devsite_publish", map[string]any{
		"dir":         protoDir,
		"projectSlug": "mcp-e2e-proto",
		"note":        "initial mcp publish",
	})
	if rPub1.IsError {
		t.Fatalf("devsite_publish v1 failed: %+v", rPub1)
	}
	if v, _ := rPub1.StructuredContent["version"].(float64); int(v) != 1 {
		t.Fatalf("expected version=1, got %+v", rPub1.StructuredContent)
	}

	// Tool 2: devsite_list
	rList := callAndTrack("devsite_list", map[string]any{"query": "mcp-e2e"})
	if rList.IsError {
		t.Fatalf("devsite_list failed: %+v", rList)
	}
	if items, _ := rList.StructuredContent["items"].([]any); len(items) == 0 {
		t.Fatalf("expected mcp-e2e-proto in devsite_list, got %+v", rList.StructuredContent)
	}

	// Tool 3: devsite_get_info
	rInfo := callAndTrack("devsite_get_info", map[string]any{"projectSlug": "mcp-e2e-proto"})
	if rInfo.IsError || rInfo.StructuredContent["project"] == nil {
		t.Fatalf("devsite_get_info failed: %+v", rInfo)
	}

	// Tool 4: devsite_open_panel (authenticated)
	rPanel := callAndTrack("devsite_open_panel", map[string]any{"projectSlug": "mcp-e2e-proto"})
	if rPanel.IsError {
		t.Fatalf("devsite_open_panel failed: %+v", rPanel)
	}
	if authed, _ := rPanel.StructuredContent["authenticated"].(bool); !authed {
		t.Fatalf("expected authenticated=true on devsite_open_panel, got %+v", rPanel.StructuredContent)
	}

	// Tool 5: devsite_update_access (password + share link)
	rAccess := callAndTrack("devsite_update_access", map[string]any{
		"projectSlug":     "mcp-e2e-proto",
		"access":          "password",
		"password":        "McpSecret99!",
		"ttl":             "7d",
		"createShareLink": true,
	})
	if rAccess.IsError {
		t.Fatalf("devsite_update_access failed: %+v", rAccess)
	}
	if rAccess.StructuredContent["access"] != "password" || rAccess.StructuredContent["shareLink"] == nil {
		t.Fatalf("expected password access & shareLink, got %+v", rAccess.StructuredContent)
	}

	// Seed a comment on remote server, then test Tool 6: devsite_list_comments
	cResp, cBody := doAPIJSON(t, nil, http.MethodPost, srv.BaseURL+"/api/v1/projects/mcp-e2e-proto/comments", srv.AdminToken, map[string]any{
		"version_num": 1,
		"page_path":   "index.html",
		"author_name": "Reviewer Bob",
		"body":        "Align header icon",
		"anchor_x":    0.25,
		"anchor_y":    0.5,
	})
	if cResp.StatusCode != http.StatusCreated {
		t.Fatalf("seed comment failed (%d): %s", cResp.StatusCode, string(cBody))
	}
	rComments := callAndTrack("devsite_list_comments", map[string]any{
		"projectSlug": "mcp-e2e-proto",
		"status":      "all",
	})
	if rComments.IsError {
		t.Fatalf("devsite_list_comments failed: %+v", rComments)
	}
	if cmts, _ := rComments.StructuredContent["comments"].([]any); len(cmts) != 1 {
		t.Fatalf("expected 1 comment, got %+v", rComments.StructuredContent)
	}

	// Modify index.html -> Tool 1 again: devsite_publish (v2)
	writeFile(t, filepath.Join(protoDir, "index.html"), []byte("<!doctype html><html><body><h1>MCP E2E V2</h1></body></html>"))
	rPub2 := callAndTrack("devsite_publish", map[string]any{
		"dir":         protoDir,
		"projectSlug": "mcp-e2e-proto",
		"note":        "mcp publish v2",
	})
	if rPub2.IsError {
		t.Fatalf("devsite_publish v2 failed: %+v", rPub2)
	}
	if v, _ := rPub2.StructuredContent["version"].(float64); int(v) != 2 {
		t.Fatalf("expected version=2, got %+v", rPub2.StructuredContent)
	}

	// Tool 7: devsite_rollback to v1
	rRollback := callAndTrack("devsite_rollback", map[string]any{
		"projectSlug":   "mcp-e2e-proto",
		"targetVersion": 1,
		"reason":        "rollback verification",
	})
	if rRollback.IsError {
		t.Fatalf("devsite_rollback failed: %+v", rRollback)
	}
	if av, _ := rRollback.StructuredContent["activeVersion"].(float64); int(av) != 1 {
		t.Fatalf("expected activeVersion=1 after rollback, got %+v", rRollback.StructuredContent)
	}

	// Tool 8: devsite_local_preview (start -> status -> stop)
	lpPort := freePort(t)
	rLPStart := callAndTrack("devsite_local_preview", map[string]any{
		"action": "start",
		"dir":    protoDir,
		"port":   lpPort,
	})
	if rLPStart.IsError {
		t.Fatalf("devsite_local_preview start failed: %+v", rLPStart)
	}
	if running, _ := rLPStart.StructuredContent["running"].(bool); !running {
		t.Fatalf("expected running=true after start, got %+v", rLPStart.StructuredContent)
	}

	rLPStatus := callAndTrack("devsite_local_preview", map[string]any{
		"action": "status",
		"dir":    protoDir,
	})
	if rLPStatus.IsError {
		t.Fatalf("devsite_local_preview status failed: %+v", rLPStatus)
	}
	if running, _ := rLPStatus.StructuredContent["running"].(bool); !running {
		t.Fatalf("expected running=true on status, got %+v", rLPStatus.StructuredContent)
	}

	rLPStop := callAndTrack("devsite_local_preview", map[string]any{
		"action": "stop",
	})
	if rLPStop.IsError {
		t.Fatalf("devsite_local_preview stop failed: %+v", rLPStop)
	}
	if running, _ := rLPStop.StructuredContent["running"].(bool); running {
		t.Fatalf("expected running=false after stop, got %+v", rLPStop.StructuredContent)
	}

	// Tool 9: devsite_app_state
	rAppState := callAndTrack("devsite_app_state", map[string]any{"section": "bootstrap"})
	if rAppState.IsError {
		t.Fatalf("devsite_app_state failed: %+v", rAppState)
	}
	if authed, _ := rAppState.StructuredContent["authenticated"].(bool); !authed {
		t.Fatalf("expected authenticated=true in devsite_app_state, got %+v", rAppState.StructuredContent)
	}

	// Tool 10: devsite_app_action (save_ui_prefs -> verify persistence on re-read!)
	rAppAction := callAndTrack("devsite_app_action", map[string]any{
		"action": "save_ui_prefs",
		"payload": map[string]any{
			"activeTab":       "comments",
			"lastProjectSlug": "mcp-e2e-proto",
		},
	})
	if rAppAction.IsError {
		t.Fatalf("devsite_app_action save_ui_prefs failed: %+v", rAppAction)
	}
	rStateReload := callAndTrack("devsite_app_state", map[string]any{"section": "local_workspace"})
	if rStateReload.IsError {
		t.Fatalf("devsite_app_state reload failed: %+v", rStateReload)
	}
	uiPrefs, _ := rStateReload.StructuredContent["uiPrefs"].(map[string]any)
	if uiPrefs["activeTab"] != "comments" || uiPrefs["lastProjectSlug"] != "mcp-e2e-proto" {
		t.Fatalf("expected persisted uiPrefs activeTab=comments lastProjectSlug=mcp-e2e-proto, got %+v", uiPrefs)
	}

	// Tool 11: devsite_delete (entire project)
	rDelete := callAndTrack("devsite_delete", map[string]any{
		"projectSlug": "mcp-e2e-proto",
		"confirmSlug": "mcp-e2e-proto",
	})
	if rDelete.IsError {
		t.Fatalf("devsite_delete failed: %+v", rDelete)
	}
	if rDelete.StructuredContent["deletedScope"] != "project" {
		t.Fatalf("expected deletedScope=project, got %+v", rDelete.StructuredContent)
	}

	mc.Close()

	// Security Assertion: Scan ALL 11 tool responses AND ${PLUGIN_DATA}/logs/mcp.log for plaintext dsk_ token!
	for i, raw := range allToolFrames {
		if strings.Contains(raw, srv.AdminToken) {
			t.Fatalf("SECURITY VIOLATION: tool response #%d leaked plaintext API token!", i)
		}
	}
	logPath := filepath.Join(authDataDir, "logs", "mcp.log")
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("expected mcp.log at %s: %v", logPath, err)
	}
	if strings.Contains(string(logBytes), srv.AdminToken) {
		t.Fatalf("SECURITY VIOLATION: mcp.log leaked plaintext API token!")
	}
}

func TestAGYPlugin_HooksExecutionFromHooksJSON(t *testing.T) {
	pluginDir := filepath.Join(repoRoot(t), "plugins", "devsite")
	hooksRaw, err := os.ReadFile(filepath.Join(pluginDir, "hooks.json"))
	if err != nil {
		t.Fatalf("read hooks.json: %v", err)
	}

	var parsed struct {
		DevSiteContext struct {
			SessionStart []struct {
				Command string `json:"command"`
			} `json:"SessionStart"`
		} `json:"devsite-context"`
		DevSiteGuard struct {
			PreToolUse []struct {
				Matcher string `json:"matcher"`
				Hooks   []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"PreToolUse"`
		} `json:"devsite-publish-guard"`
	}
	if err := json.Unmarshal(hooksRaw, &parsed); err != nil {
		t.Fatalf("parse hooks.json: %v", err)
	}
	if len(parsed.DevSiteContext.SessionStart) == 0 || len(parsed.DevSiteGuard.PreToolUse) == 0 || len(parsed.DevSiteGuard.PreToolUse[0].Hooks) == 0 {
		t.Fatalf("hooks.json missing expected SessionStart or PreToolUse commands")
	}
	sessionStartCmd := parsed.DevSiteContext.SessionStart[0].Command
	preToolUseCmd := parsed.DevSiteGuard.PreToolUse[0].Hooks[0].Command

	pluginData := t.TempDir()
	runHookCmd := func(rawCmd string, stdinPayload any) (string, time.Duration, error) {
		t.Helper()
		b, _ := json.Marshal(stdinPayload)
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.Command("cmd", "/c", rawCmd)
		} else {
			cmd = exec.Command("sh", "-c", rawCmd)
		}
		cmd.Dir = pluginDir
		cmd.Env = append(cleanDevSiteEnv(),
			"PLUGIN_ROOT="+pluginDir,
			"PLUGIN_DATA="+pluginData,
		)
		cmd.Stdin = bytes.NewReader(b)
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		start := time.Now()
		err := cmd.Run()
		elapsed := time.Since(start)
		if err != nil {
			t.Logf("hook stderr: %s", errBuf.String())
		}
		return outBuf.String(), elapsed, err
	}

	// Warm up OS binary cache once (e.g. Windows Defender scan on fresh exe) before strict <500ms checks
	_, _, _ = runHookCmd(sessionStartCmd, map[string]any{"cwd": t.TempDir()})

	// Strict camelCase protojson structs (DisallowUnknownFields)
	type strictSystemMsg struct {
		SystemMessage string `json:"systemMessage"`
	}
	type strictInjectStep struct {
		SystemMessage *strictSystemMsg `json:"systemMessage"`
	}
	type strictSessionStartOut struct {
		InjectSteps []strictInjectStep `json:"injectSteps"`
	}
	type strictPreToolUseOut struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}

	// Case 1: SessionStart WITH .devsite.json
	wsWithCfg := t.TempDir()
	writeFile(t, filepath.Join(wsWithCfg, ".devsite.json"), []byte(`{"projectSlug":"hook-demo","remote":"default","entry":"index.html","defaultAccess":"password"}`))
	out1, dur1, err := runHookCmd(sessionStartCmd, map[string]any{
		"conversationId": "conv-1",
		"hookEventName":  "SessionStart",
		"cwd":            wsWithCfg,
		"workspacePaths": []string{wsWithCfg},
	})
	if err != nil {
		t.Fatalf("SessionStart (with config) failed: %v", err)
	}
	if dur1 >= 500*time.Millisecond {
		t.Fatalf("SessionStart took %v (>= 500ms)", dur1)
	}
	dec1 := json.NewDecoder(strings.NewReader(out1))
	dec1.DisallowUnknownFields()
	var ssOut strictSessionStartOut
	if err := dec1.Decode(&ssOut); err != nil {
		t.Fatalf("strict camelCase decode SessionStart failed (%v): raw=%q", err, out1)
	}
	if len(ssOut.InjectSteps) == 0 || ssOut.InjectSteps[0].SystemMessage == nil || strings.TrimSpace(ssOut.InjectSteps[0].SystemMessage.SystemMessage) == "" {
		t.Fatalf("expected non-empty injectSteps[0].systemMessage.systemMessage, got %q", out1)
	}

	// Case 2: SessionStart WITHOUT .devsite.json -> {}
	wsNoCfg := t.TempDir()
	out2, dur2, err := runHookCmd(sessionStartCmd, map[string]any{
		"conversationId": "conv-2",
		"hookEventName":  "SessionStart",
		"cwd":            wsNoCfg,
		"workspacePaths": []string{wsNoCfg},
	})
	if err != nil {
		t.Fatalf("SessionStart (no config) failed: %v", err)
	}
	if dur2 >= 500*time.Millisecond {
		t.Fatalf("SessionStart (no config) took %v (>= 500ms)", dur2)
	}
	if strings.TrimSpace(out2) != "{}" {
		t.Fatalf("expected {} when no .devsite.json, got %q", out2)
	}

	// Case 3: PreToolUse on clean directory -> {"decision":"allow"}
	cleanDir := t.TempDir()
	createSamplePrototype(t, cleanDir, "Clean Hook Dir")
	out3, dur3, err := runHookCmd(preToolUseCmd, map[string]any{
		"conversationId": "conv-3",
		"hookEventName":  "PreToolUse",
		"cwd":            cleanDir,
		"workspacePaths": []string{cleanDir},
		"toolCall": map[string]any{
			"id":   "tc-clean",
			"name": "devsite_publish",
			"args": map[string]any{"dir": cleanDir, "access": "password"},
		},
	})
	if err != nil {
		t.Fatalf("PreToolUse (clean dir) failed: %v", err)
	}
	if dur3 >= 500*time.Millisecond {
		t.Fatalf("PreToolUse (clean dir) took %v (>= 500ms)", dur3)
	}
	dec3 := json.NewDecoder(strings.NewReader(out3))
	dec3.DisallowUnknownFields()
	var preAllow strictPreToolUseOut
	if err := dec3.Decode(&preAllow); err != nil {
		t.Fatalf("strict camelCase decode PreToolUse allow failed (%v): raw=%q", err, out3)
	}
	if preAllow.Decision != "allow" {
		t.Fatalf("expected decision=allow, got %+v", preAllow)
	}

	// Case 4: PreToolUse with .env and server.key -> exit 0 & {"decision":"deny","reason":...}
	for _, badFile := range []string{".env", "server.key"} {
		badDir := t.TempDir()
		createSamplePrototype(t, badDir, "Dirty Hook Dir")
		writeFile(t, filepath.Join(badDir, badFile), []byte("SECRET_KEY=leak\n"))
		out4, dur4, err := runHookCmd(preToolUseCmd, map[string]any{
			"conversationId": "conv-4",
			"hookEventName":  "PreToolUse",
			"cwd":            badDir,
			"workspacePaths": []string{badDir},
			"toolCall": map[string]any{
				"id":   "tc-dirty",
				"name": "devsite_publish",
				"args": map[string]any{"dir": badDir},
			},
		})
		if err != nil {
			t.Fatalf("PreToolUse (%s) MUST exit 0 even on deny, got err=%v out=%q", badFile, err, out4)
		}
		if dur4 >= 500*time.Millisecond {
			t.Fatalf("PreToolUse (%s) took %v (>= 500ms)", badFile, dur4)
		}
		dec4 := json.NewDecoder(strings.NewReader(out4))
		dec4.DisallowUnknownFields()
		var preDeny strictPreToolUseOut
		if err := dec4.Decode(&preDeny); err != nil {
			t.Fatalf("strict camelCase decode PreToolUse deny (%s) failed (%v): raw=%q", badFile, err, out4)
		}
		if preDeny.Decision != "deny" || strings.TrimSpace(preDeny.Reason) == "" {
			t.Fatalf("expected decision=deny with non-empty reason for %s, got %+v", badFile, preDeny)
		}
	}
}

func TestAGYPlugin_OptionA_PreviewConnectRandomPublishE2E(t *testing.T) {
	srv := startRemoteServer(t)
	pBin := pluginBinary(t)

	wsDir := filepath.Join(t.TempDir(), "option-a-ws")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(wsDir, "index.html")
	writeFile(t, indexPath, []byte("<!doctype html><html><head><title>E2E 结账原型</title></head><body><h1>Checkout V1</h1></body></html>"))

	dataDir := t.TempDir()
	devsiteDir := t.TempDir()
	mc := startMCPClient(t, pBin, dataDir, devsiteDir, wsDir)
	defer mc.Close()

	_ = mc.Call("initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "option-a-e2e", "version": "1.0.0"},
	})
	mc.Notify("notifications/initialized", nil)

	// 1. Unconnected bootstrap still auto-discovers prototype & serves live preview over loopback.
	boot := mc.CallTool("devsite_app_state", map[string]any{"section": "bootstrap"})
	if boot.IsError {
		t.Fatalf("unconnected bootstrap failed: %+v", boot)
	}
	if connected, _ := boot.StructuredContent["connected"].(bool); connected {
		t.Fatalf("expected connected=false initially")
	}
	protos, _ := boot.StructuredContent["prototypes"].([]any)
	if len(protos) != 1 {
		t.Fatalf("expected 1 discovered prototype, got %d: %+v", len(protos), protos)
	}
	proto0 := protos[0].(map[string]any)
	protoID := proto0["id"].(string)
	if proto0["title"] != "E2E 结账原型" || proto0["status"] != "draft" {
		t.Fatalf("unexpected prototype metadata: %+v", proto0)
	}
	previewURL := proto0["previewUrl"].(string)
	if !strings.HasPrefix(previewURL, "http://127.0.0.1:") {
		t.Fatalf("expected loopback previewUrl, got %q", previewURL)
	}

	httpClient := &http.Client{Timeout: 5 * time.Second}
	pvResp, err := httpClient.Get(previewURL)
	if err != nil {
		t.Fatalf("GET local preview %s failed: %v", previewURL, err)
	}
	pvBuf := new(bytes.Buffer)
	_, _ = pvBuf.ReadFrom(pvResp.Body)
	_ = pvResp.Body.Close()
	if pvResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from local preview, got %d", pvResp.StatusCode)
	}
	if pvResp.Header.Get("X-Frame-Options") != "" {
		t.Fatalf("X-Frame-Options must be empty for iframe embedding, got %q", pvResp.Header.Get("X-Frame-Options"))
	}
	if !strings.Contains(pvBuf.String(), "Checkout V1") || !strings.Contains(pvBuf.String(), "data-devsite-mcp-watch") {
		t.Fatalf("unexpected local preview HTML: %s", pvBuf.String())
	}

	// 2. probe_server succeeds.
	probeRes := mc.CallTool("devsite_app_action", map[string]any{
		"action":  "probe_server",
		"payload": map[string]any{"url": srv.BaseURL},
	})
	if probeRes.IsError || probeRes.StructuredContent["ok"] != true {
		t.Fatalf("probe_server failed: %+v", probeRes)
	}

	// 3. connect_server via admin password mints a token silently with zero secret leak.
	connRes := mc.CallTool("devsite_app_action", map[string]any{
		"action": "connect_server",
		"payload": map[string]any{
			"url":      srv.BaseURL,
			"mode":     "password",
			"password": srv.AdminPassword,
		},
	})
	if connRes.IsError {
		t.Fatalf("connect_server(password) failed: %+v", connRes)
	}
	if strings.Contains(connRes.RawFrame, srv.AdminPassword) || strings.Contains(connRes.RawFrame, "dsk_") {
		t.Fatalf("SECURITY VIOLATION: connect_server leaked password or dsk_ token: %s", connRes.RawFrame)
	}
	if connected, _ := connRes.StructuredContent["connected"].(bool); !connected {
		t.Fatalf("expected connected=true after connect_server")
	}

	// 4. First publish_prototype creates an 8-char random collision-free slug (v1).
	pub1 := mc.CallTool("devsite_app_action", map[string]any{
		"action":  "publish_prototype",
		"payload": map[string]any{"protoId": protoID},
	})
	if pub1.IsError {
		t.Fatalf("first publish_prototype failed: %+v", pub1)
	}
	pr1 := pub1.StructuredContent["publishResult"].(map[string]any)
	slug := pr1["projectSlug"].(string)
	if !regexp.MustCompile(`^[a-z0-9]{8}$`).MatchString(slug) {
		t.Fatalf("expected 8-char random slug, got %q", slug)
	}
	if pr1["isFirstPublish"] != true || int(pr1["version"].(float64)) != 1 {
		t.Fatalf("unexpected v1 publishResult: %+v", pr1)
	}
	siteURL := pr1["siteUrl"].(string)
	if !strings.Contains(siteURL, "/s/"+slug+"/") {
		t.Fatalf("unexpected random siteUrl: %q", siteURL)
	}

	// 5. Modify local prototype and re-publish -> reuses SAME slug at v2.
	time.Sleep(20 * time.Millisecond)
	writeFile(t, indexPath, []byte("<!doctype html><html><head><title>E2E 结账原型</title></head><body><h1>Checkout V2</h1></body></html>"))
	pub2 := mc.CallTool("devsite_app_action", map[string]any{
		"action":  "publish_prototype",
		"payload": map[string]any{"protoId": protoID, "note": "v2 update"},
	})
	if pub2.IsError {
		t.Fatalf("second publish_prototype failed: %+v", pub2)
	}
	pr2 := pub2.StructuredContent["publishResult"].(map[string]any)
	if pr2["projectSlug"] != slug || pr2["isFirstPublish"] != false || int(pr2["version"].(float64)) != 2 {
		t.Fatalf("expected same slug %q at v2, got %+v", slug, pr2)
	}

	// Verify loopback historical version proxy serves v1 bytes.
	previewOrigin := pub2.StructuredContent["previewOrigin"].(string)
	rvResp, err := httpClient.Get(previewOrigin + "/remote-version/" + slug + "/1/")
	if err != nil {
		t.Fatalf("GET remote-version v1 failed: %v", err)
	}
	rvBuf := new(bytes.Buffer)
	_, _ = rvBuf.ReadFrom(rvResp.Body)
	_ = rvResp.Body.Close()
	if rvResp.StatusCode != http.StatusOK || !strings.Contains(rvBuf.String(), "Checkout V1") {
		t.Fatalf("expected v1 HTML from remote-version proxy, got %d: %s", rvResp.StatusCode, rvBuf.String())
	}

	// Verify live remote /raw/<slug>/v/2/ serves v2 bytes.
	liveRawResp, err := httpClient.Get(srv.BaseURL + "/raw/" + slug + "/v/2/index.html")
	if err != nil {
		t.Fatalf("GET live raw v2 failed: %v", err)
	}
	liveRawBuf := new(bytes.Buffer)
	_, _ = liveRawBuf.ReadFrom(liveRawResp.Body)
	_ = liveRawResp.Body.Close()
	if liveRawResp.StatusCode != http.StatusOK || !strings.Contains(liveRawBuf.String(), "Checkout V2") {
		t.Fatalf("expected v2 HTML from live /raw/, got %d: %s", liveRawResp.StatusCode, liveRawBuf.String())
	}

	// 6. unpublish_prototype & disconnect_server.
	unpub := mc.CallTool("devsite_app_action", map[string]any{
		"action":  "unpublish_prototype",
		"payload": map[string]any{"protoId": protoID},
	})
	if unpub.IsError {
		t.Fatalf("unpublish_prototype failed: %+v", unpub)
	}
	if active := unpub.StructuredContent["activeProto"].(map[string]any); active["published"] != false {
		t.Fatalf("expected published=false after unpublish, got %+v", active)
	}

	disc := mc.CallTool("devsite_app_action", map[string]any{"action": "disconnect_server"})
	if disc.IsError {
		t.Fatalf("disconnect_server failed: %+v", disc)
	}
	if connected, _ := disc.StructuredContent["connected"].(bool); connected {
		t.Fatalf("expected connected=false after disconnect_server")
	}

	// 7. Verify mcp.log contains neither admin password nor plaintext dsk_ token.
	logBytes, err := os.ReadFile(filepath.Join(dataDir, "logs", "mcp.log"))
	if err != nil {
		t.Fatalf("read mcp.log: %v", err)
	}
	if strings.Contains(string(logBytes), srv.AdminPassword) {
		t.Fatalf("SECURITY VIOLATION: mcp.log leaked admin password!")
	}
	if regexp.MustCompile(`dsk_[A-Za-z0-9_-]{8,}`).Match(logBytes) {
		t.Fatalf("SECURITY VIOLATION: mcp.log leaked plaintext dsk_ token!")
	}
}
