package main

import (
	"bytes"
	"context"
	"encoding/json"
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
	"github.com/devsite/devsite/internal/server"
	"github.com/devsite/devsite/internal/storage/cas"
	"github.com/devsite/devsite/internal/store/sqlite"
)

func execCLI(t *testing.T, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newRootCmd()
	var outBuf, errBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err = cmd.Execute()
	return outBuf.String(), errBuf.String(), err
}

func TestVersionCLI(t *testing.T) {
	out, _, err := execCLI(t, "", "version", "--json")
	if err != nil {
		t.Fatalf("version --json failed: %v", err)
	}
	var info map[string]any
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatalf("invalid version json: %v (%s)", err, out)
	}
	if _, ok := info["version"]; !ok {
		t.Fatalf("missing version field: %+v", info)
	}
}

func TestLoginRemoteAndPublishCLI(t *testing.T) {
	t.Setenv(config.EnvDevSiteRemote, "")
	t.Setenv(config.EnvDevSiteToken, "")

	tmp := t.TempDir()
	srvData := filepath.Join(tmp, "srv")
	devsiteDir := filepath.Join(tmp, "home")
	protoDir := filepath.Join(tmp, "proto")
	_ = os.MkdirAll(protoDir, 0o755)
	_ = os.WriteFile(filepath.Join(protoDir, "index.html"), []byte("<!doctype html><h1>CLI Test</h1>"), 0o644)

	st, err := sqlite.OpenServerDB(filepath.Join(srvData, "devsite.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	bs, err := cas.New(srvData, st)
	if err != nil {
		t.Fatal(err)
	}

	rawToken, prefix := idgen.NewAPIToken()
	if err := st.CreateAPIToken(context.Background(), &domain.APIToken{
		ID:          idgen.NewID("tok"),
		Name:        "cli-test",
		TokenPrefix: prefix,
		TokenHash:   auth.HashAPIToken(rawToken),
		Scopes:      []domain.TokenScope{domain.ScopeRead, domain.ScopePublish, domain.ScopeAdmin},
		CreatedAt:   time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultServerConfig()
	cfg.DataDir = srvData
	cfg.AdminPassword = "admin-cli-password-123"
	cfg.CookieSecure = false
	cfg.CookieSecureSet = true
	srv, err := server.New(*cfg, st, bs, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. devsite login --token-stdin
	out, errOut, err := execCLI(t, rawToken+"\n", "login", "--remote", ts.URL, "--token-stdin", "--name", "prod", "--devsite-dir", devsiteDir)
	if err != nil {
		t.Fatalf("login failed: %v (stderr=%s)", err, errOut)
	}
	if strings.Contains(out, rawToken) || strings.Contains(errOut, rawToken) {
		t.Fatalf("SECURITY VIOLATION: login echoed raw token")
	}

	// 2. Add a second remote without verify, then remote list / set-default / remove
	_, _, err = execCLI(t, "", "login", "--remote", "https://staging.example.com", "--token", "dsk_fake000000000000", "--name", "staging", "--no-verify", "--devsite-dir", devsiteDir)
	if err != nil {
		t.Fatalf("second login failed: %v", err)
	}
	listOut, _, err := execCLI(t, "", "remote", "list", "--json", "--devsite-dir", devsiteDir)
	if err != nil {
		t.Fatalf("remote list failed: %v", err)
	}
	if strings.Contains(listOut, rawToken) {
		t.Fatalf("SECURITY VIOLATION: remote list leaked raw token")
	}
	if _, _, err := execCLI(t, "", "remote", "set-default", "prod", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("set-default failed: %v", err)
	}
	if _, _, err := execCLI(t, "", "remote", "remove", "staging", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("remote remove failed: %v", err)
	}

	// 3. devsite publish --dry-run --json
	dryOut, errOut, err := execCLI(t, "", "publish", protoDir, "--slug", "cli-proto", "--dry-run", "--json", "--devsite-dir", devsiteDir)
	if err != nil {
		t.Fatalf("publish --dry-run failed: %v (stderr=%s)", err, errOut)
	}
	if !strings.Contains(dryOut, `"project_slug": "cli-proto"`) {
		t.Fatalf("unexpected dry-run output: %s", dryOut)
	}

	// 4. devsite publish --json
	pubOut, errOut, err := execCLI(t, "", "publish", protoDir, "--slug", "cli-proto", "--changelog", "from cli", "--json", "--devsite-dir", devsiteDir)
	if err != nil {
		t.Fatalf("publish failed: %v (stderr=%s)", err, errOut)
	}
	if !strings.Contains(pubOut, `"version_num": 1`) {
		t.Fatalf("unexpected publish output: %s", pubOut)
	}
}

func TestHookSessionStartStrictCamelCase(t *testing.T) {
	// Case 1: directory without .devsite.json -> {}
	emptyDir := t.TempDir()
	inEmpty, _ := json.Marshal(map[string]any{
		"conversationId": "conv-1",
		"workspacePaths": []string{emptyDir},
		"hookEventName":  "SessionStart",
		"cwd":            emptyDir,
	})
	out, _, err := execCLI(t, string(inEmpty), "hook", "session-start")
	if err != nil {
		t.Fatalf("hook session-start empty failed: %v", err)
	}
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("expected '{}', got %q", out)
	}

	// Case 2: directory WITH .devsite.json -> strict protojson injectSteps
	wsDir := t.TempDir()
	_ = config.SaveWorkspaceConfig(wsDir, &config.WorkspaceConfig{
		ProjectSlug:   "checkout-redesign",
		Remote:        "https://proto.example.com",
		Entry:         "index.html",
		DefaultAccess: domain.AccessPassword,
	})
	inWS, _ := json.Marshal(map[string]any{
		"conversationId": "conv-2",
		"workspacePaths": []string{wsDir},
		"hookEventName":  "SessionStart",
		"cwd":            wsDir,
	})
	out, _, err = execCLI(t, string(inWS), "hook", "session-start")
	if err != nil {
		t.Fatalf("hook session-start ws failed: %v", err)
	}

	// Strict decode with DisallowUnknownFields (simulating protojson DiscardUnknown: false).
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	var parsed hookSessionStartOutput
	if err := dec.Decode(&parsed); err != nil {
		t.Fatalf("strict protojson decode failed: %v (raw=%s)", err, out)
	}
	if len(parsed.InjectSteps) != 1 || parsed.InjectSteps[0].SystemMessage == nil {
		t.Fatalf("expected 1 injectSteps.systemMessage, got %+v", parsed)
	}
	if !strings.Contains(parsed.InjectSteps[0].SystemMessage.SystemMessage, "checkout-redesign") {
		t.Fatalf("unexpected injected message: %q", parsed.InjectSteps[0].SystemMessage.SystemMessage)
	}
}

func TestHookPrePublishGuardStrictCamelCaseAndPerf(t *testing.T) {
	strictParse := func(t *testing.T, raw string) hookPreToolUseOutput {
		t.Helper()
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		var out hookPreToolUseOutput
		if err := dec.Decode(&out); err != nil {
			t.Fatalf("strict protojson decode failed: %v (raw=%s)", err, raw)
		}
		return out
	}

	// 1. Clean directory -> allow
	cleanDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(cleanDir, "index.html"), []byte("<h1>ok</h1>"), 0o644)
	inClean, _ := json.Marshal(map[string]any{
		"conversationId": "c1",
		"workspacePaths": []string{cleanDir},
		"hookEventName":  "PreToolUse",
		"cwd":            cleanDir,
		"toolCall": map[string]any{
			"id":   "t1",
			"name": "devsite_publish",
			"args": map[string]any{"dir": cleanDir},
		},
	})
	start := time.Now()
	out, _, err := execCLI(t, string(inClean), "hook", "pre-publish-guard")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("pre-publish-guard clean failed: %v", err)
	}
	if elapsed > 200*time.Millisecond {
		t.Logf("warning: hook took %v", elapsed)
	}
	if res := strictParse(t, out); res.Decision != "allow" {
		t.Fatalf("expected allow for clean dir, got %+v", res)
	}

	// 2. Directory with .env -> deny (exit 0!)
	envDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(envDir, "index.html"), []byte("<h1>ok</h1>"), 0o644)
	_ = os.WriteFile(filepath.Join(envDir, ".env.local"), []byte("API_KEY=secret"), 0o644)
	inEnv, _ := json.Marshal(map[string]any{
		"hookEventName": "PreToolUse",
		"cwd":           envDir,
		"toolCall": map[string]any{
			"id":   "t2",
			"name": "mcp_devsite_devsite_publish",
			"args": map[string]any{"dir": envDir},
		},
	})
	out, _, err = execCLI(t, string(inEnv), "hook", "pre-publish-guard")
	if err != nil {
		t.Fatalf("deny hook MUST exit 0, got error: %v", err)
	}
	if res := strictParse(t, out); res.Decision != "deny" || !strings.Contains(res.Reason, ".env.local") {
		t.Fatalf("expected deny mentioning .env.local, got %+v", res)
	}

	// 3. run_command invoking `devsite publish` on dir with *.pem -> deny (exit 0!)
	pemDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(pemDir, "index.html"), []byte("<h1>ok</h1>"), 0o644)
	_ = os.WriteFile(filepath.Join(pemDir, "private.pem"), []byte("KEY"), 0o644)
	inCmd, _ := json.Marshal(map[string]any{
		"hookEventName": "PreToolUse",
		"cwd":           pemDir,
		"toolCall": map[string]any{
			"id":   "t3",
			"name": "run_command",
			"args": map[string]any{"CommandLine": "devsite publish . --slug demo"},
		},
	})
	out, _, err = execCLI(t, string(inCmd), "hook", "pre-publish-guard")
	if err != nil {
		t.Fatalf("run_command deny hook MUST exit 0, got: %v", err)
	}
	if res := strictParse(t, out); res.Decision != "deny" || !strings.Contains(res.Reason, "private.pem") {
		t.Fatalf("expected deny mentioning private.pem, got %+v", res)
	}

	// 4. run_command attempting to read credentials.json -> deny
	inLeak, _ := json.Marshal(map[string]any{
		"hookEventName": "PreToolUse",
		"toolCall": map[string]any{
			"id":   "t4",
			"name": "run_command",
			"args": map[string]any{"CommandLine": "cat ~/.devsite/credentials.json"},
		},
	})
	out, _, err = execCLI(t, string(inLeak), "hook", "pre-publish-guard")
	if err != nil {
		t.Fatal(err)
	}
	if res := strictParse(t, out); res.Decision != "deny" {
		t.Fatalf("expected deny for credentials.json read, got %+v", res)
	}

	// 5. devsite_publish with access=public -> ask
	inPub, _ := json.Marshal(map[string]any{
		"hookEventName": "PreToolUse",
		"cwd":           cleanDir,
		"toolCall": map[string]any{
			"id":   "t5",
			"name": "devsite_publish",
			"args": map[string]any{"dir": cleanDir, "access": "public"},
		},
	})
	out, _, err = execCLI(t, string(inPub), "hook", "pre-publish-guard")
	if err != nil {
		t.Fatal(err)
	}
	if res := strictParse(t, out); res.Decision != "ask" {
		t.Fatalf("expected ask for public publish, got %+v", res)
	}

	// 6. devsite_delete -> force_ask
	inDel, _ := json.Marshal(map[string]any{
		"hookEventName": "PreToolUse",
		"toolCall": map[string]any{
			"id":   "t6",
			"name": "devsite_delete",
			"args": map[string]any{"projectSlug": "demo"},
		},
	})
	out, _, err = execCLI(t, string(inDel), "hook", "pre-publish-guard")
	if err != nil {
		t.Fatal(err)
	}
	if res := strictParse(t, out); res.Decision != "force_ask" {
		t.Fatalf("expected force_ask for devsite_delete, got %+v", res)
	}
}

func TestPluginInstallAndValidateCLI(t *testing.T) {
	target := filepath.Join(t.TempDir(), "devsite-plugin")
	if _, errOut, err := execCLI(t, "", "plugin", "install", "--target", target); err != nil {
		t.Fatalf("plugin install failed: %v (stderr=%s)", err, errOut)
	}
	if _, errOut, err := execCLI(t, "", "plugin", "validate", target); err != nil {
		t.Fatalf("plugin validate failed: %v (stderr=%s)", err, errOut)
	}
}

func TestMCPSubcommandStdioPurity(t *testing.T) {
	req := `{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n"
	out, _, err := execCLI(t, req, "mcp", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatalf("devsite mcp failed: %v", err)
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &resp); err != nil {
		t.Fatalf("stdout must be pure JSON-RPC, got: %q (%v)", out, err)
	}
	if resp["jsonrpc"] != "2.0" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}
