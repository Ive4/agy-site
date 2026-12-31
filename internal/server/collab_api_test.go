package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/storage/cas"
	"github.com/devsite/devsite/internal/store/sqlite"
)

func newCollabTestServer(t *testing.T, previewDomain string) (*Server, *httptest.Server, string, string) {
	t.Helper()
	tmpDir := t.TempDir()
	st, err := sqlite.OpenServerDB(filepath.Join(tmpDir, "devsite.db"))
	if err != nil {
		t.Fatalf("OpenServerDB failed: %v", err)
	}
	bs, err := cas.New(tmpDir, st)
	if err != nil {
		t.Fatalf("cas.New failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := config.ServerConfig{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       tmpDir,
		PublicURL:     "http://127.0.0.1:8080",
		PreviewDomain: previewDomain,
		AdminPassword: "test-admin-password",
		SessionSecret: "0123456789abcdef0123456789abcdef",
	}
	srv, err := New(cfg, st, bs, nil)
	if err != nil {
		t.Fatalf("server.New failed: %v", err)
	}
	t.Cleanup(func() { srv.Close() })

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	// Create an admin token and a read-only token directly in store.
	adminRaw, adminPrefix, adminHash := auth.GenerateAPIToken()
	if err := st.CreateAPIToken(context.Background(), &domain.APIToken{
		ID: "tok_admin_test", Name: "Admin", TokenPrefix: adminPrefix, TokenHash: adminHash,
		Scopes: []domain.TokenScope{domain.ScopeAdmin},
	}); err != nil {
		t.Fatal(err)
	}

	readRaw, readPrefix, readHash := auth.GenerateAPIToken()
	if err := st.CreateAPIToken(context.Background(), &domain.APIToken{
		ID: "tok_read_test", Name: "Reader", TokenPrefix: readPrefix, TokenHash: readHash,
		Scopes: []domain.TokenScope{domain.ScopeRead},
	}); err != nil {
		t.Fatal(err)
	}
	return srv, ts, adminRaw, readRaw
}

func doAPIJSON(t *testing.T, ts *httptest.Server, method, path, token string, body any) *http.Response {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	return resp
}

func buildZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func publishZip(t *testing.T, ts *httptest.Server, token, slug, name, changelog string, files map[string]string) map[string]any {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("project_slug", slug)
	_ = mw.WriteField("project_name", name)
	_ = mw.WriteField("changelog", changelog)
	fw, err := mw.CreateFormFile("file", slug+".zip")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(buildZipBytes(t, files))
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/publish/archive", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("publishZip status %d: %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCollabProjectsSpecsDiffBriefAssetsAndWebhooks(t *testing.T) {
	srv, ts, adminTok, readTok := newCollabTestServer(t, "preview.example.com")

	// Start mock webhook receiver.
	var mu sync.Mutex
	var events []string
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		events = append(events, r.Header.Get("X-DevSite-Event"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	// 1. Webhook CRUD (admin only)
	resp := doAPIJSON(t, ts, http.MethodGet, "/api/v1/webhooks", readTok, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read token GET /webhooks = %d, want 403", resp.StatusCode)
	}

	resp = doAPIJSON(t, ts, http.MethodPost, "/api/v1/webhooks", adminTok, map[string]any{
		"name":     "CI Hook",
		"url":      whSrv.URL + "/hook",
		"provider": "generic",
		"secret":   "super-secret-wh",
		"events":   []string{"version.published", "project.status_changed", "comment.created"},
		"enabled":  true,
	})
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create webhook = %d: %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "super-secret-wh") {
		t.Fatalf("webhook response leaked secret: %s", raw)
	}
	var whDTO webhookDTO
	_ = json.Unmarshal(raw, &whDTO)
	if !whDTO.HasSecret || whDTO.ID == "" {
		t.Fatalf("unexpected webhook DTO: %+v", whDTO)
	}

	// PATCH without secret keeps has_secret=true.
	resp = doAPIJSON(t, ts, http.MethodPatch, "/api/v1/webhooks/"+whDTO.ID, adminTok, map[string]any{
		"name": "CI Hook Updated",
	})
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch webhook = %d: %s", resp.StatusCode, raw)
	}
	_ = json.Unmarshal(raw, &whDTO)
	if !whDTO.HasSecret || whDTO.Name != "CI Hook Updated" {
		t.Fatalf("expected secret preserved on patch: %+v", whDTO)
	}

	// POST /webhooks/{id}/test
	resp = doAPIJSON(t, ts, http.MethodPost, "/api/v1/webhooks/"+whDTO.ID+"/test", adminTok, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("test webhook = %d, want 200", resp.StatusCode)
	}

	// 2. Publish v1 & update project collab fields.
	publishZip(t, ts, adminTok, "checkout-v2", "Checkout V2", "Initial v1", map[string]string{
		"index.html":       `<html><head><title>Checkout</title></head><body><h1>Pay</h1><link rel="stylesheet" href="app.css"><button>Submit</button></body></html>`,
		"pages/done.html":  `<html><head><title>Done</title></head><body><h1>Complete</h1></body></html>`,
		"app.css":          `:root { --brand: #2563eb; } body { font-family: Inter; color: #111; }`,
		"README.md":        "# Checkout PRD\nMain purchase flow.",
		"assets/logo.svg":  `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"></svg>`,
		"assets/icon.png":  "\x89PNG\r\n\x1a\n",
	})

	resp = doAPIJSON(t, ts, http.MethodPatch, "/api/v1/projects/checkout-v2", adminTok, map[string]any{
		"folder":        "Commerce",
		"tags":          []string{"p0", "checkout"},
		"demand_status": "review",
		"spec_markdown": "# Project PRD\nSupport coupons.",
	})
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch project = %d: %s", resp.StatusCode, raw)
	}

	// Verify list filters & facets.
	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects?folder=Commerce&tag=p0&status=review", readTok, nil)
	var listResp struct {
		Items   []projectDTO `json:"items"`
		Total   int          `json:"total"`
		Folders []string     `json:"folders"`
		Tags    []string     `json:"tags"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listResp)
	resp.Body.Close()
	if listResp.Total != 1 || listResp.Items[0].DemandStatus != domain.DemandReview || len(listResp.Folders) != 1 || len(listResp.Tags) != 2 {
		t.Fatalf("unexpected project list response: %+v", listResp)
	}

	// 3. v1 empty diff (from omitted & to<=1)
	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/diff", readTok, nil)
	var v1Diff struct {
		FromVersion int `json:"from_version"`
		ToVersion   int `json:"to_version"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&v1Diff)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || v1Diff.FromVersion != 0 || v1Diff.ToVersion != 1 {
		t.Fatalf("v1 diff = %d %+v", resp.StatusCode, v1Diff)
	}

	// 4. Pages, page spec upsert, inspect, file read, spec-brief, assets.zip
	resp = doAPIJSON(t, ts, http.MethodPut, "/api/v1/projects/checkout-v2/pages/spec", readTok, map[string]any{
		"page_path": "index.html", "title": "Main", "spec_markdown": "Lock button on submit.",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read token PUT page spec = %d, want 403", resp.StatusCode)
	}

	resp = doAPIJSON(t, ts, http.MethodPut, "/api/v1/projects/checkout-v2/pages/spec", adminTok, map[string]any{
		"page_path": "index.html", "title": "Main", "spec_markdown": "Lock button on submit.",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin PUT page spec = %d, want 200", resp.StatusCode)
	}

	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/pages", "", nil)
	var pagesResp map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&pagesResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || pagesResp["demand_status"] != "review" {
		t.Fatalf("GET /pages = %d %+v", resp.StatusCode, pagesResp)
	}

	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/page-inspect?path=index.html&include_source=false", "", nil)
	var inspResp map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&inspResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || inspResp["title"] != "Checkout" {
		t.Fatalf("page-inspect = %d %+v", resp.StatusCode, inspResp)
	}
	if s, _ := inspResp["source_snippet"].(string); s != "" {
		t.Fatalf("expected empty source_snippet when include_source=false")
	}

	// File read: text OK, traversal 400, binary 400.
	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/file?path=README.md", "", nil)
	var fileResp map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&fileResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(fileResp["content"].(string), "Checkout PRD") {
		t.Fatalf("file read README.md = %d %+v", resp.StatusCode, fileResp)
	}
	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/file?path=../secret.txt", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal file read = %d, want 400", resp.StatusCode)
	}
	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/file?path=assets/icon.png", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("binary file read = %d, want 400", resp.StatusCode)
	}

	// 5. Dual-track comments: ALL comment writes require authentication.
	// Anonymous POST fails with 401 for both spec and review.
	resp = doAPIJSON(t, ts, http.MethodPost, "/api/v1/projects/checkout-v2/comments", "", map[string]any{
		"author_name": "Anon", "body": "Sneaky spec", "kind": "spec",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous spec comment = %d, want 401", resp.StatusCode)
	}

	resp = doAPIJSON(t, ts, http.MethodPost, "/api/v1/projects/checkout-v2/comments", "", map[string]any{
		"author_name": "Visitor", "body": "Nice layout", "kind": "review",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous review comment = %d, want 401", resp.StatusCode)
	}

	// Read-only token fails with 403.
	resp = doAPIJSON(t, ts, http.MethodPost, "/api/v1/projects/checkout-v2/comments", readTok, map[string]any{
		"author_name": "Reader", "body": "No write scope", "kind": "review",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read-only token review comment = %d, want 403", resp.StatusCode)
	}

	// Comment-scoped token can create review comments.
	commentTok, cmtPrefix, cmtHash := auth.GenerateAPIToken()
	if err := srv.store.CreateAPIToken(context.Background(), &domain.APIToken{
		ID: "tok_comment_test", Name: "Reviewer", TokenPrefix: cmtPrefix, TokenHash: cmtHash,
		Scopes: []domain.TokenScope{domain.ScopeRead, domain.ScopeComment},
	}); err != nil {
		t.Fatal(err)
	}
	resp = doAPIJSON(t, ts, http.MethodPost, "/api/v1/projects/checkout-v2/comments", commentTok, map[string]any{
		"author_name": "Reviewer", "body": "Nice layout", "kind": "review",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("comment-scoped token review comment = %d, want 201", resp.StatusCode)
	}

	resp = doAPIJSON(t, ts, http.MethodPost, "/api/v1/projects/checkout-v2/comments", adminTok, map[string]any{
		"author_name": "PM", "body": "Apply tax after discount", "kind": "spec",
		"category": "business_rule", "anchor_label": "Total Row",
		"anchor_x": 0.2, "anchor_y": 0.4, "anchor_w": 0.5, "anchor_h": 0.1,
	})
	var specCmt commentDTO
	_ = json.NewDecoder(resp.Body).Decode(&specCmt)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || !specCmt.Persistent || specCmt.PinNumber == 0 {
		t.Fatalf("admin spec comment = %d %+v", resp.StatusCode, specCmt)
	}

	// Partial PATCH comment update (body + resolved).
	resp = doAPIJSON(t, ts, http.MethodPatch, "/api/v1/projects/checkout-v2/comments/"+specCmt.ID, adminTok, map[string]any{
		"resolved": true,
	})
	var patched commentDTO
	_ = json.NewDecoder(resp.Body).Decode(&patched)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !patched.Resolved || patched.AnchorLabel != "Total Row" {
		t.Fatalf("patched comment = %d %+v", resp.StatusCode, patched)
	}

	// Publish v2 and verify spec inheritance + diff + spec-brief markdown + assets.zip.
	publishZip(t, ts, adminTok, "checkout-v2", "Checkout V2", "Updated button", map[string]string{
		"index.html":      `<html><head><title>Checkout v2</title></head><body><h1>Pay Now</h1><button>Confirm</button></body></html>`,
		"pages/done.html": `<html><head><title>Done</title></head><body><h1>Complete</h1></body></html>`,
		"app.css":         `:root { --brand: #1d4ed8; }`,
		"README.md":       "# Checkout PRD\nUpdated purchase flow.",
		"assets/logo.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"></svg>`,
	})

	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/comments?version=2&include_inherited=true", readTok, nil)
	var v2Cmts struct {
		Items []commentDTO `json:"items"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&v2Cmts)
	resp.Body.Close()
	if len(v2Cmts.Items) != 1 || v2Cmts.Items[0].ID != specCmt.ID {
		t.Fatalf("expected inherited persistent spec on v2, got %+v", v2Cmts.Items)
	}

	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/diff?from=1&to=2", readTok, nil)
	var diffResp struct {
		FromVersion int `json:"from_version"`
		ToVersion   int `json:"to_version"`
		Summary     struct {
			Modified int `json:"modified"`
		} `json:"summary"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&diffResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || diffResp.FromVersion != 1 || diffResp.ToVersion != 2 || diffResp.Summary.Modified < 2 {
		t.Fatalf("v1->v2 diff = %d %+v", resp.StatusCode, diffResp)
	}

	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/spec-brief?format=markdown", "", nil)
	mdBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Disposition"), "checkout-v2-specs.md") || !strings.Contains(string(mdBytes), "Apply tax after discount") {
		t.Fatalf("spec-brief markdown unexpected: status=%d cd=%q body=%s", resp.StatusCode, resp.Header.Get("Content-Disposition"), mdBytes)
	}

	resp = doAPIJSON(t, ts, http.MethodGet, "/api/v1/projects/checkout-v2/assets.zip?version=1", "", nil)
	zipBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("assets.zip status=%d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid assets.zip: %v", err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("expected 2 static assets in zip, got %d", len(zr.File))
	}

	// Drain webhooks and verify expected events fired.
	srv.Close()
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(events, ",")
	for _, want := range []string{"webhook.test", "version.published", "project.status_changed", "comment.created"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected webhook event %q in %v", want, events)
		}
	}
}

func TestRemoteMCPHTTPAndSubdomainBlock(t *testing.T) {
	_, ts, adminTok, readTok := newCollabTestServer(t, "preview.example.com")

	publishZip(t, ts, adminTok, "mcp-demo", "MCP Demo", "v1", map[string]string{
		"index.html": `<html><head><title>MCP Page</title></head><body><h1>Hello MCP</h1></body></html>`,
	})

	// Unauthenticated /mcp rejected.
	resp := doAPIJSON(t, ts, http.MethodPost, "/mcp", "", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "ping",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth POST /mcp = %d, want 401", resp.StatusCode)
	}

	// GET /mcp returns 405.
	resp = doAPIJSON(t, ts, http.MethodGet, "/mcp", readTok, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp = %d, want 405", resp.StatusCode)
	}

	// Preview subdomain rejects /mcp.
	subReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	subReq.Host = "mcp-demo--v1.preview.example.com"
	subReq.Header.Set("Authorization", "Bearer "+adminTok)
	subResp, err := http.DefaultClient.Do(subReq)
	if err != nil {
		t.Fatal(err)
	}
	subResp.Body.Close()
	if subResp.StatusCode == http.StatusOK {
		t.Fatalf("preview subdomain should reject /mcp, got 200")
	}

	// initialize, notifications/initialized, tools/list
	resp = doAPIJSON(t, ts, http.MethodPost, "/mcp", readTok, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-03-26"},
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("initialize = %d", resp.StatusCode)
	}

	resp = doAPIJSON(t, ts, http.MethodPost, "/mcp", readTok, map[string]any{
		"jsonrpc": "2.0", "method": "notifications/initialized",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("notifications/initialized = %d, want 202", resp.StatusCode)
	}

	resp = doAPIJSON(t, ts, http.MethodPost, "/mcp", readTok, map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/list",
	})
	var toolsList struct {
		Result struct {
			Tools []mcpToolDef `json:"tools"`
		} `json:"result"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&toolsList)
	resp.Body.Close()
	if len(toolsList.Result.Tools) != 8 {
		t.Fatalf("expected 8 remote MCP tools, got %d", len(toolsList.Result.Tools))
	}

	// Read-only token can call read tools, blocked on mutating tools.
	callTool := func(tok, name string, args map[string]any) (string, bool) {
		r := doAPIJSON(t, ts, http.MethodPost, "/mcp", tok, map[string]any{
			"jsonrpc": "2.0", "id": 9, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args},
		})
		defer r.Body.Close()
		var out struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		_ = json.NewDecoder(r.Body).Decode(&out)
		if len(out.Result.Content) == 0 {
			return "", out.Result.IsError
		}
		return out.Result.Content[0].Text, out.Result.IsError
	}

	txt, isErr := callTool(readTok, "devsite_read_page", map[string]any{"project": "mcp-demo"})
	if isErr || !strings.Contains(txt, "MCP Page") {
		t.Fatalf("devsite_read_page failed: isErr=%v txt=%s", isErr, txt)
	}
	_, isErr = callTool(readTok, "devsite_update_demand_status", map[string]any{"project": "mcp-demo", "demand_status": "approved"})
	if !isErr {
		t.Fatalf("expected read token blocked on devsite_update_demand_status")
	}
	_, isErr = callTool(readTok, "devsite_annotate", map[string]any{"project": "mcp-demo", "body": "blocked"})
	if !isErr {
		t.Fatalf("expected read token blocked on devsite_annotate")
	}

	// Admin token succeeds on mutating tools & spec brief.
	txt, isErr = callTool(adminTok, "devsite_update_demand_status", map[string]any{"project": "mcp-demo", "demand_status": "approved"})
	if isErr || !strings.Contains(txt, "approved") {
		t.Fatalf("devsite_update_demand_status failed: isErr=%v txt=%s", isErr, txt)
	}
	txt, isErr = callTool(adminTok, "devsite_annotate", map[string]any{"project": "mcp-demo", "kind": "spec", "body": "AI spec rule"})
	if isErr || !strings.Contains(txt, "AI spec rule") {
		t.Fatalf("devsite_annotate failed: isErr=%v txt=%s", isErr, txt)
	}
	txt, isErr = callTool(readTok, "devsite_get_spec", map[string]any{"project": "mcp-demo", "format": "markdown"})
	if isErr || !strings.Contains(txt, "AI spec rule") || !strings.Contains(txt, "approved") {
		t.Fatalf("devsite_get_spec failed: isErr=%v txt=%s", isErr, txt)
	}
	txt, isErr = callTool(readTok, "devsite_list_comments", map[string]any{"project": "mcp-demo", "kind": "spec"})
	if isErr || !strings.Contains(txt, "AI spec rule") {
		t.Fatalf("devsite_list_comments failed: isErr=%v txt=%s", isErr, txt)
	}
	_, isErr = callTool(readTok, "devsite_diff_versions", map[string]any{"project": "mcp-demo"})
	if isErr {
		t.Fatalf("devsite_diff_versions failed")
	}
}
