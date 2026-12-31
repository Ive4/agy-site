package mcpserver

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddedPreviewServerAndDynamicFrameDomains(t *testing.T) {
	env := setupTestEnv(t, true)
	origin := env.mcpSrv.previewOrigin()
	if !strings.HasPrefix(origin, "http://127.0.0.1:") {
		t.Fatalf("expected loopback preview origin, got %q", origin)
	}

	// Verify resources/read declares dynamic frameDomains containing loopback origin.
	resp := env.callRPC("resources/read", 1, map[string]any{"uri": PanelResourceURI})
	raw, _ := json.Marshal(resp.Result)
	var rr ReadResourceResult
	if err := json.Unmarshal(raw, &rr); err != nil {
		t.Fatal(err)
	}
	uiMeta, _ := rr.Contents[0].Meta["ui"].(map[string]any)
	csp, _ := uiMeta["csp"].(map[string]any)
	frames, _ := csp["frameDomains"].([]any)
	if len(frames) != 1 || frames[0] != origin {
		t.Fatalf("expected frameDomains=[%q], got %+v", origin, csp)
	}

	// Populate a forbidden .env file inside workspace to confirm it is blocked.
	_ = os.WriteFile(filepath.Join(env.workspaceDir, ".env"), []byte("SECRET=123"), 0o644)

	protos := env.mcpSrv.discoverPrototypes()
	if len(protos) == 0 {
		t.Fatalf("expected workspace prototype to be discovered")
	}
	pid := protos[0].ID

	// 1. Serves HTML with injected watch script and no X-Frame-Options deny.
	r1, err := http.Get(origin + "/local-preview/" + pid + "/")
	if err != nil {
		t.Fatalf("GET local preview failed: %v", err)
	}
	body1, _ := io.ReadAll(r1.Body)
	_ = r1.Body.Close()
	if r1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", r1.StatusCode, string(body1))
	}
	if !strings.Contains(string(body1), "Hello v1") || !strings.Contains(string(body1), "data-devsite-mcp-watch") {
		t.Fatalf("unexpected preview HTML: %s", string(body1))
	}
	if r1.Header.Get("X-Frame-Options") != "" {
		t.Fatalf("X-Frame-Options must be empty for iframe embedding, got %q", r1.Header.Get("X-Frame-Options"))
	}

	// 2. Blocks forbidden file (.env) and path traversal.
	for _, bad := range []string{".env", "../workspace/index.html", "..%2fworkspace%2findex.html"} {
		rb, err := http.Get(origin + "/local-preview/" + pid + "/" + bad)
		if err != nil {
			t.Fatalf("GET %s failed: %v", bad, err)
		}
		_ = rb.Body.Close()
		if rb.StatusCode != http.StatusForbidden && rb.StatusCode != http.StatusBadRequest && rb.StatusCode != http.StatusNotFound {
			t.Fatalf("expected forbidden/bad/notfound for %s, got %d", bad, rb.StatusCode)
		}
	}

	// 3. Remove the test .env file, publish prototype, and verify remote historical version proxy serves v1 bytes.
	_ = os.Remove(filepath.Join(env.workspaceDir, ".env"))
	pubRes := env.callTool("devsite_app_action", map[string]any{
		"action":  "publish_prototype",
		"payload": map[string]any{"protoId": pid},
	})
	if pubRes.IsError {
		t.Fatalf("publish_prototype failed: %+v", pubRes)
	}
	sc := pubRes.StructuredContent.(map[string]any)
	pr := sc["publishResult"].(map[string]any)
	slug := pr["projectSlug"].(string)

	rvResp, err := http.Get(origin + "/remote-version/" + slug + "/1/")
	if err != nil {
		t.Fatalf("GET remote-version failed: %v", err)
	}
	rvBody, _ := io.ReadAll(rvResp.Body)
	_ = rvResp.Body.Close()
	if rvResp.StatusCode != http.StatusOK || !strings.Contains(string(rvBody), "Hello v1") {
		t.Fatalf("expected 200 and Hello v1 from remote version proxy, got %d: %s", rvResp.StatusCode, string(rvBody))
	}
}
