package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestOptionAEndToEndFlow(t *testing.T) {
	// Start unconnected against real httptest DevSite server with admin password.
	env := setupTestEnv(t, false)
	adminPwd := "admin-pass-123"
	// setupTestEnv uses config.ServerConfig with empty password? Check by probing and also testing token connect.
	_ = adminPwd

	// 1. Unconnected bootstrap MUST still discover local prototypes for instant preview.
	bootRes := env.callTool("devsite_app_state", map[string]any{"section": "bootstrap"})
	if bootRes.IsError {
		t.Fatalf("bootstrap failed: %+v", bootRes)
	}
	boot := bootRes.StructuredContent.(map[string]any)
	if boot["connected"] != false {
		t.Fatalf("expected connected=false, got %+v", boot["connected"])
	}
	protos, _ := boot["prototypes"].([]any)
	if len(protos) == 0 {
		t.Fatalf("expected discovered local prototypes even while unconnected")
	}
	firstProto := protos[0].(map[string]any)
	protoID := firstProto["id"].(string)
	if firstProto["published"] != false || firstProto["status"] != "draft" {
		t.Fatalf("expected draft status before publish, got %+v", firstProto)
	}

	// 2. probe_server succeeds against live server.
	probeRes := env.callTool("devsite_app_action", map[string]any{
		"action":  "probe_server",
		"payload": map[string]any{"url": env.httpSrv.URL},
	})
	if probeRes.IsError {
		t.Fatalf("probe_server failed: %+v", probeRes)
	}
	probeSC := probeRes.StructuredContent.(map[string]any)
	if probeSC["ok"] != true {
		t.Fatalf("expected probe ok=true, got %+v", probeSC)
	}

	// 3. connect_server via token mode (secret must NOT leak in response).
	connRes := env.callTool("devsite_app_action", map[string]any{
		"action": "connect_server",
		"payload": map[string]any{
			"url":   env.httpSrv.URL,
			"mode":  "token",
			"token": env.rawToken,
		},
	})
	if connRes.IsError {
		t.Fatalf("connect_server failed: %+v", connRes)
	}
	connJSON, _ := json.Marshal(connRes)
	if strings.Contains(string(connJSON), env.rawToken) {
		t.Fatalf("raw API token leaked in connect_server response!")
	}
	connSC := connRes.StructuredContent.(map[string]any)
	if connSC["connected"] != true {
		t.Fatalf("expected connected=true after connect_server")
	}

	// 4. First publish_prototype assigns an 8-char random collision-free slug & persists binding.
	pub1 := env.callTool("devsite_app_action", map[string]any{
		"action":  "publish_prototype",
		"payload": map[string]any{"protoId": protoID},
	})
	if pub1.IsError {
		t.Fatalf("first publish_prototype failed: %+v", pub1)
	}
	pr1 := pub1.StructuredContent.(map[string]any)["publishResult"].(map[string]any)
	slug1 := pr1["projectSlug"].(string)
	if !regexp.MustCompile(`^[a-z0-9]{8}$`).MatchString(slug1) {
		t.Fatalf("expected 8-char random slug, got %q", slug1)
	}
	if pr1["isFirstPublish"] != true || int(pr1["version"].(float64)) != 1 {
		t.Fatalf("unexpected first publish receipt: %+v", pr1)
	}

	// 5. Modify local prototype and re-publish -> updates SAME random slug to v2.
	time.Sleep(15 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(env.workspaceDir, "index.html"), []byte("<!doctype html><h1>Hello v2</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	pub2 := env.callTool("devsite_app_action", map[string]any{
		"action":  "publish_prototype",
		"payload": map[string]any{"protoId": protoID, "note": "updated heading"},
	})
	if pub2.IsError {
		t.Fatalf("second publish_prototype failed: %+v", pub2)
	}
	pr2 := pub2.StructuredContent.(map[string]any)["publishResult"].(map[string]any)
	if pr2["projectSlug"] != slug1 {
		t.Fatalf("expected update to reuse slug %q, got %q", slug1, pr2["projectSlug"])
	}
	if pr2["isFirstPublish"] != false || int(pr2["version"].(float64)) != 2 {
		t.Fatalf("expected version 2 update, got %+v", pr2)
	}

	// 6. unpublish_prototype deletes remote site and clears binding.
	unpub := env.callTool("devsite_app_action", map[string]any{
		"action":  "unpublish_prototype",
		"payload": map[string]any{"protoId": protoID},
	})
	if unpub.IsError {
		t.Fatalf("unpublish_prototype failed: %+v", unpub)
	}
	unpubActive := unpub.StructuredContent.(map[string]any)["activeProto"].(map[string]any)
	if unpubActive["published"] != false {
		t.Fatalf("expected prototype reverted to unpublished draft, got %+v", unpubActive)
	}

	// 7. disconnect_server clears active remote cleanly.
	disc := env.callTool("devsite_app_action", map[string]any{"action": "disconnect_server"})
	if disc.IsError {
		t.Fatalf("disconnect_server failed: %+v", disc)
	}
	if disc.StructuredContent.(map[string]any)["connected"] != false {
		t.Fatalf("expected connected=false after disconnect_server")
	}
}
