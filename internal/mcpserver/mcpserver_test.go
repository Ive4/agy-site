package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/devsite/devsite/internal/server"
	"github.com/devsite/devsite/internal/storage/cas"
	"github.com/devsite/devsite/internal/store/sqlite"
)

type fakeLocalPreview struct {
	running bool
	url     string
	dir     string
	pid     int
}

func (f *fakeLocalPreview) Status(_ context.Context, dir string) (*LocalPreviewStatus, error) {
	return &LocalPreviewStatus{
		Running:    f.running,
		URL:        f.url,
		BaseURL:    f.url,
		PID:        f.pid,
		Dir:        dir,
		LiveReload: f.running,
	}, nil
}

func (f *fakeLocalPreview) Start(_ context.Context, dir string, port int) (*LocalPreviewStatus, error) {
	if port == 0 {
		port = 4173
	}
	f.running = true
	f.dir = dir
	f.pid = 42424
	f.url = "http://127.0.0.1:4173/preview/loc_demo/"
	return &LocalPreviewStatus{
		Running:    true,
		URL:        f.url,
		BaseURL:    "http://127.0.0.1:4173",
		PID:        f.pid,
		Dir:        dir,
		LiveReload: true,
	}, nil
}

func (f *fakeLocalPreview) Stop(_ context.Context) (*LocalPreviewStatus, error) {
	f.running = false
	f.url = ""
	f.pid = 0
	return &LocalPreviewStatus{Running: false, LiveReload: false}, nil
}

type testEnv struct {
	t            *testing.T
	httpSrv      *httptest.Server
	store        *sqlite.ServerStore
	mcpSrv       *Server
	devsiteDir   string
	pluginData   string
	workspaceDir string
	rawToken     string
	fakeLocal    *fakeLocalPreview
}

func setupTestEnv(t *testing.T, withAuth bool) *testEnv {
	t.Helper()
	t.Setenv(config.EnvDevSiteRemote, "")
	t.Setenv(config.EnvDevSiteToken, "")
	t.Setenv("DEVSITE_APP_HTML", "")

	tmp := t.TempDir()
	serverData := filepath.Join(tmp, "server-data")
	devsiteDir := filepath.Join(tmp, "devsite-home")
	pluginData := filepath.Join(tmp, "plugin-data")
	wsDir := filepath.Join(tmp, "workspace")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "index.html"), []byte("<!doctype html><h1>Hello v1</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "app.js"), []byte("console.log('v1');"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := sqlite.OpenServerDB(filepath.Join(serverData, "devsite.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bs, err := cas.New(serverData, st)
	if err != nil {
		t.Fatalf("init cas: %v", err)
	}

	rawToken, prefix := idgen.NewAPIToken()
	tok := &domain.APIToken{
		ID:          idgen.NewID("tok"),
		Name:        "mcp-test",
		TokenPrefix: prefix,
		TokenHash:   auth.HashAPIToken(rawToken),
		Scopes:      []domain.TokenScope{domain.ScopeRead, domain.ScopePublish, domain.ScopeComment, domain.ScopeAdmin},
		CreatedAt:   time.Now().UTC(),
	}
	if err := st.CreateAPIToken(context.Background(), tok); err != nil {
		t.Fatalf("create api token: %v", err)
	}

	cfg := config.DefaultServerConfig()
	cfg.DataDir = serverData
	cfg.AdminPassword = "admin-test-password-123"
	cfg.PublicURL = "http://127.0.0.1:8080"
	cfg.CookieSecure = false
	cfg.CookieSecureSet = true

	var ts *httptest.Server
	httpApp, err := server.New(*cfg, st, bs, nil)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts = httptest.NewServer(httpApp.Handler())
	t.Cleanup(ts.Close)

	if withAuth {
		cf := &config.CredentialsFile{}
		cf.SetRemote("default", ts.URL, rawToken, true)
		if err := config.SaveCredentials(devsiteDir, cf); err != nil {
			t.Fatalf("save credentials: %v", err)
		}
	}

	fl := &fakeLocalPreview{}
	mcpSrv, err := New(Options{
		DataDir:      pluginData,
		DevSiteDir:   devsiteDir,
		WorkspaceDir: wsDir,
		LocalPreview: fl,
		ClientFactory: func(baseURL, token string) *publisher.Client {
			return publisher.NewClient(baseURL, token, publisher.WithHTTPClient(ts.Client()))
		},
	})
	if err != nil {
		t.Fatalf("new mcp server: %v", err)
	}
	t.Cleanup(func() { _ = mcpSrv.Close() })

	return &testEnv{
		t:            t,
		httpSrv:      ts,
		store:        st,
		mcpSrv:       mcpSrv,
		devsiteDir:   devsiteDir,
		pluginData:   pluginData,
		workspaceDir: wsDir,
		rawToken:     rawToken,
		fakeLocal:    fl,
	}
}

func (e *testEnv) callRPC(method string, id any, params any) RPCResponse {
	e.t.Helper()
	reqObj := map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
	}
	if id != nil {
		reqObj["id"] = id
	}
	if params != nil {
		reqObj["params"] = params
	}
	raw, err := json.Marshal(reqObj)
	if err != nil {
		e.t.Fatalf("marshal rpc request: %v", err)
	}
	respBytes, hasResp := e.mcpSrv.HandleMessage(context.Background(), raw)
	if !hasResp {
		e.t.Fatalf("expected response for %s", method)
	}
	// Security invariant: raw API token MUST NEVER appear in any RPC output.
	if e.rawToken != "" && bytes.Contains(respBytes, []byte(e.rawToken)) {
		e.t.Fatalf("SECURITY VIOLATION: raw API token leaked in RPC response for %s", method)
	}
	var resp RPCResponse
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		e.t.Fatalf("unmarshal rpc response: %v (raw=%s)", err, string(respBytes))
	}
	return resp
}

func (e *testEnv) callTool(name string, args map[string]any) CallToolResult {
	e.t.Helper()
	resp := e.callRPC("tools/call", 1, map[string]any{
		"name":      name,
		"arguments": args,
	})
	if resp.Error != nil {
		e.t.Fatalf("unexpected RPC error calling %s: %+v", name, resp.Error)
	}
	raw, _ := json.Marshal(resp.Result)
	var out CallToolResult
	if err := json.Unmarshal(raw, &out); err != nil {
		e.t.Fatalf("unmarshal CallToolResult: %v", err)
	}
	return out
}

func TestProtocolHandshakeToolsResourcesAndStdoutPurity(t *testing.T) {
	env := setupTestEnv(t, false)

	// 1. Run full stdio loop and verify every line on stdout is strictly valid JSON-RPC 2.0.
	frames := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"test"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":"ui://devsite/panel.html"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"unknown/method"}`,
		`{not-valid-json`,
	}
	var stdout bytes.Buffer
	err := env.mcpSrv.Run(context.Background(), strings.NewReader(strings.Join(frames, "\n")+"\n"), &stdout)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	sc := bufio.NewScanner(&stdout)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var responses []RPCResponse
	for sc.Scan() {
		line := sc.Bytes()
		var r RPCResponse
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("stdout contained non-JSON-RPC line: %q (%v)", string(line), err)
		}
		if r.JSONRPC != "2.0" {
			t.Fatalf("unexpected jsonrpc version: %q", r.JSONRPC)
		}
		responses = append(responses, r)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan stdout: %v", err)
	}
	// 8 input frames minus 1 notification = 7 responses.
	if len(responses) != 7 {
		t.Fatalf("expected 7 responses, got %d", len(responses))
	}

	// Verify initialize result.
	initRaw, _ := json.Marshal(responses[0].Result)
	var initRes InitializeResult
	_ = json.Unmarshal(initRaw, &initRes)
	if initRes.ProtocolVersion != "2025-03-26" {
		t.Fatalf("expected protocolVersion 2025-03-26, got %q", initRes.ProtocolVersion)
	}
	if initRes.Capabilities.Tools == nil || initRes.Capabilities.Resources == nil {
		t.Fatalf("expected tools & resources capabilities, got %+v", initRes.Capabilities)
	}

	// Verify tools/list has exact 16 tools and required _meta.
	toolsRaw, _ := json.Marshal(responses[2].Result)
	var toolsRes ToolsListResult
	_ = json.Unmarshal(toolsRaw, &toolsRes)
	if len(toolsRes.Tools) != 16 {
		t.Fatalf("expected 16 tools, got %d", len(toolsRes.Tools))
	}
	toolMap := map[string]ToolDefinition{}
	for _, td := range toolsRes.Tools {
		toolMap[td.Name] = td
	}

	expectedNames := []string{
		"devsite_publish", "devsite_list", "devsite_get_info", "devsite_open_panel",
		"devsite_update_access", "devsite_rollback", "devsite_delete", "devsite_local_preview", "devsite_list_comments",
		"devsite_get_spec", "devsite_read_page", "devsite_diff_versions", "devsite_pull", "devsite_annotate",
		"devsite_app_state", "devsite_app_action",
	}
	for _, name := range expectedNames {
		if _, ok := toolMap[name]; !ok {
			t.Fatalf("missing required tool %q", name)
		}
	}

	// Check devsite_open_panel _meta and optional args.
	openPanel := toolMap["devsite_open_panel"]
	if req, hasReq := openPanel.InputSchema["required"]; hasReq && req != nil {
		t.Fatalf("devsite_open_panel must have no required fields, got %v", req)
	}
	uiMeta, _ := openPanel.Meta["ui"].(map[string]any)
	if uiMeta["resourceUri"] != PanelResourceURI {
		t.Fatalf("devsite_open_panel missing _meta.ui.resourceUri, got %+v", openPanel.Meta)
	}
	agyMeta, _ := openPanel.Meta["com.google.antigravity/ui"].(map[string]any)
	entrypoints, _ := agyMeta["entrypoints"].([]any)
	if len(entrypoints) != 2 {
		t.Fatalf("expected 2 entrypoints (aux_pane + global), got %+v", agyMeta)
	}

	// Check App-only visibility on devsite_app_state and devsite_app_action.
	for _, appTool := range []string{"devsite_app_state", "devsite_app_action"} {
		td := toolMap[appTool]
		um, _ := td.Meta["ui"].(map[string]any)
		vis, _ := um["visibility"].([]any)
		if len(vis) != 1 || vis[0] != "app" {
			t.Fatalf("%s must declare _meta.ui.visibility=['app'], got %+v", appTool, td.Meta)
		}
	}

	// Verify resources/list & resources/read MIME, _meta.ui.prefersBorder, and size < 10 MiB.
	resReadRaw, _ := json.Marshal(responses[4].Result)
	var readRes ReadResourceResult
	_ = json.Unmarshal(resReadRaw, &readRes)
	if len(readRes.Contents) != 1 {
		t.Fatalf("expected 1 resource content, got %d", len(readRes.Contents))
	}
	c := readRes.Contents[0]
	if c.URI != PanelResourceURI || c.MimeType != MCPAppMIMEType {
		t.Fatalf("unexpected resource metadata: uri=%q mime=%q", c.URI, c.MimeType)
	}
	if len(c.Text) == 0 || len(c.Text) >= MaxResourceBytes {
		t.Fatalf("unexpected panel HTML length: %d", len(c.Text))
	}
	resUI, _ := c.Meta["ui"].(map[string]any)
	if pb, ok := resUI["prefersBorder"].(bool); !ok || pb {
		t.Fatalf("expected _meta.ui.prefersBorder=false, got %+v", c.Meta)
	}

	// Verify DEVSITE_APP_HTML override.
	customHTML := filepath.Join(t.TempDir(), "custom-panel.html")
	_ = os.WriteFile(customHTML, []byte("<html><body>CUSTOM-HOT-RELOAD</body></html>"), 0o644)
	t.Setenv("DEVSITE_APP_HTML", customHTML)
	overrideResp := env.callRPC("resources/read", 99, map[string]any{"uri": PanelResourceURI})
	overrideRaw, _ := json.Marshal(overrideResp.Result)
	if !strings.Contains(string(overrideRaw), "CUSTOM-HOT-RELOAD") {
		t.Fatalf("expected DEVSITE_APP_HTML override to be served, got %s", string(overrideRaw))
	}

	// Verify unknown method & parse error codes.
	if responses[5].Error == nil || responses[5].Error.Code != RPCErrMethodNotFound {
		t.Fatalf("expected -32601 for unknown method, got %+v", responses[5].Error)
	}
	if responses[6].Error == nil || responses[6].Error.Code != RPCErrParseError {
		t.Fatalf("expected -32700 for parse error, got %+v", responses[6].Error)
	}
}

func TestUnauthenticatedGracefulHandling(t *testing.T) {
	env := setupTestEnv(t, false)

	// 1. devsite_list returns structured ERR_AUTH_REQUIRED with isError=true.
	listRes := env.callTool("devsite_list", map[string]any{})
	if !listRes.IsError {
		t.Fatalf("expected isError=true for unauthenticated devsite_list")
	}
	sc, _ := listRes.StructuredContent.(map[string]any)
	if sc["errorCode"] != "ERR_AUTH_REQUIRED" {
		t.Fatalf("expected ERR_AUTH_REQUIRED, got %+v", sc)
	}

	// 2. devsite_open_panel({}) MUST NOT error; returns authenticated: false + authStatus: unauthenticated.
	panelRes := env.callTool("devsite_open_panel", map[string]any{})
	if panelRes.IsError {
		t.Fatalf("devsite_open_panel({}) must not fail when unauthenticated: %+v", panelRes)
	}
	psc, _ := panelRes.StructuredContent.(map[string]any)
	if psc["authenticated"] != false || psc["authStatus"] != "unauthenticated" {
		t.Fatalf("expected authenticated=false & authStatus=unauthenticated, got %+v", psc)
	}

	// 3. devsite_app_state bootstrap MUST NOT error when unauthenticated.
	appRes := env.callTool("devsite_app_state", map[string]any{"section": "bootstrap"})
	if appRes.IsError {
		t.Fatalf("devsite_app_state(bootstrap) must not fail when unauthenticated")
	}
	asc, _ := appRes.StructuredContent.(map[string]any)
	if asc["authenticated"] != false || asc["authStatus"] != "unauthenticated" {
		t.Fatalf("expected authenticated=false in app_state, got %+v", asc)
	}
}

func TestAllElevenToolsEndToEnd(t *testing.T) {
	env := setupTestEnv(t, true)

	// 1. devsite_publish (dryRun=true)
	dryRes := env.callTool("devsite_publish", map[string]any{
		"dir":         env.workspaceDir,
		"projectSlug": "checkout-demo",
		"dryRun":      true,
	})
	if dryRes.IsError {
		t.Fatalf("dry-run publish failed: %+v", dryRes)
	}

	// 2. devsite_publish (v1)
	pub1 := env.callTool("devsite_publish", map[string]any{
		"dir":         env.workspaceDir,
		"projectSlug": "checkout-demo",
		"note":        "initial release",
		"access":      "public",
	})
	if pub1.IsError {
		t.Fatalf("publish v1 failed: %+v", pub1)
	}
	p1sc, _ := pub1.StructuredContent.(map[string]any)
	if p1sc["version"] != float64(1) || p1sc["projectSlug"] != "checkout-demo" {
		t.Fatalf("unexpected v1 publish result: %+v", p1sc)
	}

	// 3. devsite_publish (v2 after modifying file)
	_ = os.WriteFile(filepath.Join(env.workspaceDir, "index.html"), []byte("<!doctype html><h1>Hello v2</h1>"), 0o644)
	pub2 := env.callTool("devsite_publish", map[string]any{
		"dir":         env.workspaceDir,
		"projectSlug": "checkout-demo",
		"note":        "v2 update",
	})
	if pub2.IsError {
		t.Fatalf("publish v2 failed: %+v", pub2)
	}
	p2sc, _ := pub2.StructuredContent.(map[string]any)
	if p2sc["version"] != float64(2) {
		t.Fatalf("expected version 2, got %+v", p2sc)
	}

	// 4. Forbidden sensitive file (.env) -> ERR_FORBIDDEN_FILE
	badDir := filepath.Join(t.TempDir(), "bad-proto")
	_ = os.MkdirAll(badDir, 0o755)
	_ = os.WriteFile(filepath.Join(badDir, "index.html"), []byte("<h1>hi</h1>"), 0o644)
	_ = os.WriteFile(filepath.Join(badDir, ".env"), []byte("SECRET=123"), 0o644)
	badRes := env.callTool("devsite_publish", map[string]any{
		"dir":         badDir,
		"projectSlug": "bad-proto",
	})
	if !badRes.IsError {
		t.Fatalf("expected ERR_FORBIDDEN_FILE for .env directory")
	}
	badSC, _ := badRes.StructuredContent.(map[string]any)
	if badSC["errorCode"] != domain.ErrForbiddenFile {
		t.Fatalf("expected ERR_FORBIDDEN_FILE, got %+v", badSC)
	}

	// 5. devsite_list
	listRes := env.callTool("devsite_list", map[string]any{"query": "checkout", "limit": 10})
	if listRes.IsError {
		t.Fatalf("devsite_list failed: %+v", listRes)
	}
	lsc, _ := listRes.StructuredContent.(map[string]any)
	if lsc["total"] != float64(1) {
		t.Fatalf("expected total=1, got %+v", lsc)
	}

	// 6. devsite_get_info
	infoRes := env.callTool("devsite_get_info", map[string]any{"projectSlug": "checkout-demo"})
	if infoRes.IsError {
		t.Fatalf("devsite_get_info failed: %+v", infoRes)
	}
	isc, _ := infoRes.StructuredContent.(map[string]any)
	vers, _ := isc["versions"].([]any)
	if len(vers) != 2 {
		t.Fatalf("expected 2 versions, got %d", len(vers))
	}

	// 7. devsite_open_panel (empty args {} while authenticated)
	openRes := env.callTool("devsite_open_panel", map[string]any{})
	if openRes.IsError {
		t.Fatalf("devsite_open_panel failed: %+v", openRes)
	}
	osc, _ := openRes.StructuredContent.(map[string]any)
	if osc["authenticated"] != true {
		t.Fatalf("expected authenticated=true, got %+v", osc)
	}

	// 8. devsite_update_access (change to password + create share link + revoke)
	updRes := env.callTool("devsite_update_access", map[string]any{
		"projectSlug":     "checkout-demo",
		"access":          "password",
		"password":        "secret1234",
		"ttl":             "7d",
		"createShareLink": true,
	})
	if updRes.IsError {
		t.Fatalf("devsite_update_access failed: %+v", updRes)
	}
	usc, _ := updRes.StructuredContent.(map[string]any)
	shareLink, _ := usc["shareLink"].(map[string]any)
	shareID, _ := shareLink["id"].(string)
	if shareID == "" {
		t.Fatalf("expected created share link ID, got %+v", usc)
	}
	revRes := env.callTool("devsite_update_access", map[string]any{
		"projectSlug":       "checkout-demo",
		"revokeShareLinkId": shareID,
	})
	if revRes.IsError {
		t.Fatalf("revoke share link failed: %+v", revRes)
	}

	// 9. devsite_rollback to v1
	rbRes := env.callTool("devsite_rollback", map[string]any{
		"projectSlug":   "checkout-demo",
		"targetVersion": 1,
		"reason":        "verify v1",
	})
	if rbRes.IsError {
		t.Fatalf("devsite_rollback failed: %+v", rbRes)
	}
	rbsc, _ := rbRes.StructuredContent.(map[string]any)
	if rbsc["activeVersion"] != float64(1) {
		t.Fatalf("expected activeVersion=1 after rollback, got %+v", rbsc)
	}

	// 10. Comments via server API -> devsite_list_comments & devsite_app_action(resolve_comment)
	ax, ay := 0.42, 0.73
	createCommentBody, _ := json.Marshal(map[string]any{
		"page_path":   "index.html",
		"author_name": "Alice",
		"body":        "Button needs more contrast",
		"anchor_x":    ax,
		"anchor_y":    ay,
	})
	req, _ := http.NewRequest(http.MethodPost, env.httpSrv.URL+"/api/v1/projects/checkout-demo/comments", bytes.NewReader(createCommentBody))
	req.Header.Set("Authorization", "Bearer "+env.rawToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := env.httpSrv.Client().Do(req)
	if err != nil {
		t.Fatalf("create comment: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for comment creation, got %d: %s", resp.StatusCode, string(bodyBytes))
	}

	cList := env.callTool("devsite_list_comments", map[string]any{
		"projectSlug": "checkout-demo",
		"status":      "open",
	})
	if cList.IsError {
		t.Fatalf("devsite_list_comments failed: %+v", cList)
	}
	csc, _ := cList.StructuredContent.(map[string]any)
	comments, _ := csc["comments"].([]any)
	if len(comments) != 1 {
		t.Fatalf("expected 1 open comment, got %+v", csc)
	}
	firstComment, _ := comments[0].(map[string]any)
	if firstComment["resolved"] != false || firstComment["anchorX"] != 0.42 || firstComment["anchorY"] != 0.73 {
		t.Fatalf("unexpected comment payload: %+v", firstComment)
	}
	commentID, _ := firstComment["id"].(string)

	// 11. devsite_app_action: save_ui_prefs, resolve_comment, toggle_local_preview
	prefRes := env.callTool("devsite_app_action", map[string]any{
		"action": "save_ui_prefs",
		"payload": map[string]any{
			"lastProjectSlug": "checkout-demo",
			"activeTab":       "comments",
		},
	})
	if prefRes.IsError {
		t.Fatalf("save_ui_prefs failed: %+v", prefRes)
	}
	stateRaw, err := os.ReadFile(filepath.Join(env.pluginData, "state.json"))
	if err != nil || !strings.Contains(string(stateRaw), `"activeTab": "comments"`) {
		t.Fatalf("expected persisted state.json with activeTab=comments, err=%v raw=%s", err, string(stateRaw))
	}

	resComment := env.callTool("devsite_app_action", map[string]any{
		"action": "resolve_comment",
		"payload": map[string]any{
			"projectSlug": "checkout-demo",
			"commentId":   commentID,
			"resolved":    true,
		},
	})
	if resComment.IsError {
		t.Fatalf("resolve_comment failed: %+v", resComment)
	}

	// Verify open comments now empty and resolved comments has 1.
	cResolved := env.callTool("devsite_list_comments", map[string]any{
		"projectSlug": "checkout-demo",
		"status":      "resolved",
	})
	crsc, _ := cResolved.StructuredContent.(map[string]any)
	resolvedItems, _ := crsc["comments"].([]any)
	if len(resolvedItems) != 1 {
		t.Fatalf("expected 1 resolved comment, got %+v", crsc)
	}

	// 12. devsite_local_preview: start -> status -> stop
	lpStart := env.callTool("devsite_local_preview", map[string]any{"action": "start", "dir": env.workspaceDir})
	if lpStart.IsError {
		t.Fatalf("local_preview start failed: %+v", lpStart)
	}
	lpStatus := env.callTool("devsite_local_preview", map[string]any{"action": "status"})
	if lpStatus.IsError {
		t.Fatalf("local_preview status failed: %+v", lpStatus)
	}
	lpsc, _ := lpStatus.StructuredContent.(map[string]any)
	if lpsc["running"] != true {
		t.Fatalf("expected running=true, got %+v", lpsc)
	}
	lpStop := env.callTool("devsite_local_preview", map[string]any{"action": "stop"})
	if lpStop.IsError {
		t.Fatalf("local_preview stop failed: %+v", lpStop)
	}

	// 13. devsite_delete: mismatch confirmSlug -> error; active version (v1) -> ERR_VERSION_ACTIVE_CONFLICT; inactive version (v2) -> ok; project -> ok
	delMismatch := env.callTool("devsite_delete", map[string]any{
		"projectSlug": "checkout-demo",
		"confirmSlug": "wrong-slug",
	})
	if !delMismatch.IsError {
		t.Fatalf("expected mismatch error")
	}

	delActive := env.callTool("devsite_delete", map[string]any{
		"projectSlug": "checkout-demo",
		"version":     1,
		"confirmSlug": "checkout-demo",
	})
	if !delActive.IsError {
		t.Fatalf("expected ERR_VERSION_ACTIVE_CONFLICT deleting active v1")
	}
	dasc, _ := delActive.StructuredContent.(map[string]any)
	if dasc["errorCode"] != domain.ErrVersionActiveConflict {
		t.Fatalf("expected ERR_VERSION_ACTIVE_CONFLICT, got %+v", dasc)
	}

	delV2 := env.callTool("devsite_delete", map[string]any{
		"projectSlug": "checkout-demo",
		"version":     2,
		"confirmSlug": "checkout-demo",
	})
	if delV2.IsError {
		t.Fatalf("deleting inactive v2 failed: %+v", delV2)
	}

	delProj := env.callTool("devsite_delete", map[string]any{
		"projectSlug": "checkout-demo",
		"confirmSlug": "checkout-demo",
	})
	if delProj.IsError {
		t.Fatalf("deleting project failed: %+v", delProj)
	}

	// 14. Verify log file contains NO raw token.
	_ = env.mcpSrv.Close()
	if logData, err := os.ReadFile(filepath.Join(env.pluginData, "logs", "mcp.log")); err == nil {
		if strings.Contains(string(logData), env.rawToken) {
			t.Fatalf("SECURITY VIOLATION: raw token found in mcp.log")
		}
	}
}
