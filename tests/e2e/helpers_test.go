package e2e

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to resolve caller path")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("go.mod not found at %s: %v", root, err)
	}
	return root
}

func devsiteBinary(t *testing.T) string {
	t.Helper()
	name := "devsite"
	if runtime.GOOS == "windows" {
		name = "devsite.exe"
	}
	p := filepath.Join(repoRoot(t), "bin", name)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("devsite binary not found at %s: %v", p, err)
	}
	return p
}

func pluginBinary(t *testing.T) string {
	t.Helper()
	name := "devsite"
	if runtime.GOOS == "windows" {
		name = "devsite.exe"
	}
	p := filepath.Join(repoRoot(t), "plugins", "devsite", "bin", name)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("plugin devsite binary not found at %s: %v", p, err)
	}
	return p
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

type remoteServerHandle struct {
	BaseURL       string
	Addr          string
	DataDir       string
	DBPath        string
	AdminPassword string
	AdminToken    string
	AdminCookie   *http.Cookie
	cmd           *exec.Cmd
	logs          *lockedBuffer
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func startRemoteServer(t *testing.T, extraArgs ...string) *remoteServerHandle {
	t.Helper()
	bin := devsiteBinary(t)
	port := freePort(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	baseURL := "http://" + addr
	dataDir := t.TempDir()
	adminPass := "AdminPass-E2E-2026!"

	args := []string{
		"serve",
		"--listen", addr,
		"--data-dir", dataDir,
		"--admin-password", adminPass,
		"--public-url", baseURL,
		"--allow-insecure-cookie",
		"--log-level", "info",
	}
	args = append(args, extraArgs...)

	logs := &lockedBuffer{}
	cmd := exec.Command(bin, args...)
	cmd.Stdout = logs
	cmd.Stderr = logs
	cmd.Env = cleanDevSiteEnv()

	if err := cmd.Start(); err != nil {
		t.Fatalf("start devsite serve: %v", err)
	}

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- cmd.Wait()
	}()

	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-doneCh:
		case <-time.After(5 * time.Second):
		}
	})

	hc := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(10 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case err := <-doneCh:
			t.Fatalf("devsite serve exited prematurely (%v):\n%s", err, logs.String())
		default:
		}
		resp, err := hc.Get(baseURL + "/api/v1/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("timed out waiting for devsite serve at %s:\n%s", baseURL, logs.String())
	}

	h := &remoteServerHandle{
		BaseURL:       baseURL,
		Addr:          addr,
		DataDir:       dataDir,
		DBPath:        filepath.Join(dataDir, "devsite.db"),
		AdminPassword: adminPass,
		cmd:           cmd,
		logs:          logs,
	}

	// Authenticate as admin and mint an all-scope API token for CLI/API tests.
	loginBody, _ := json.Marshal(map[string]string{"password": adminPass})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/auth/login", bytes.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("admin login request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("admin login failed (%d): %s", resp.StatusCode, string(b))
	}
	for _, c := range resp.Cookies() {
		if c.Name == "devsite_session" {
			h.AdminCookie = c
			break
		}
	}
	if h.AdminCookie == nil {
		t.Fatal("admin login did not return devsite_session cookie")
	}

	tokReqBody, _ := json.Marshal(map[string]any{
		"name":   "e2e-admin-token",
		"scopes": []string{"read", "publish", "comment", "admin"},
	})
	tokReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/tokens", bytes.NewReader(tokReqBody))
	tokReq.Header.Set("Content-Type", "application/json")
	tokReq.Header.Set("Origin", baseURL)
	tokReq.AddCookie(h.AdminCookie)
	tokResp, err := hc.Do(tokReq)
	if err != nil {
		t.Fatalf("create api token failed: %v", err)
	}
	defer tokResp.Body.Close()
	if tokResp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(tokResp.Body)
		t.Fatalf("create api token failed (%d): %s", tokResp.StatusCode, string(b))
	}
	var tokOut struct {
		PlainToken string `json:"plain_token"`
	}
	if err := json.NewDecoder(tokResp.Body).Decode(&tokOut); err != nil || !strings.HasPrefix(tokOut.PlainToken, "dsk_") {
		t.Fatalf("invalid create token response: err=%v token=%q", err, tokOut.PlainToken)
	}
	h.AdminToken = tokOut.PlainToken
	return h
}

type localDaemonHandle struct {
	BaseURL    string
	Addr       string
	DevSiteDir string
	cmd        *exec.Cmd
	logs       *lockedBuffer
}

func startLocalDaemon(t *testing.T, devsiteDir string, extraArgs ...string) *localDaemonHandle {
	t.Helper()
	bin := devsiteBinary(t)
	port := freePort(t)
	if devsiteDir == "" {
		devsiteDir = t.TempDir()
	}

	args := []string{
		"local",
		"--port", fmt.Sprintf("%d", port),
		"--devsite-dir", devsiteDir,
	}
	args = append(args, extraArgs...)

	logs := &lockedBuffer{}
	cmd := exec.Command(bin, args...)
	cmd.Stdout = logs
	cmd.Stderr = logs
	cmd.Env = cleanDevSiteEnv()

	if err := cmd.Start(); err != nil {
		t.Fatalf("start devsite local: %v", err)
	}

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- cmd.Wait()
	}()

	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-doneCh:
		case <-time.After(5 * time.Second):
		}
	})

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	baseURL := "http://" + addr
	hc := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(10 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case err := <-doneCh:
			t.Fatalf("devsite local exited prematurely (%v):\n%s", err, logs.String())
		default:
		}
		resp, err := hc.Get(baseURL + "/api/v1/local/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("timed out waiting for devsite local at %s:\n%s", baseURL, logs.String())
	}

	return &localDaemonHandle{
		BaseURL:    baseURL,
		Addr:       addr,
		DevSiteDir: devsiteDir,
		cmd:        cmd,
		logs:       logs,
	}
}

func cleanDevSiteEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		upper := strings.ToUpper(kv)
		if strings.HasPrefix(upper, "DEVSITE_") || strings.HasPrefix(upper, "PLUGIN_ROOT=") || strings.HasPrefix(upper, "PLUGIN_DATA=") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

func runCLI(t *testing.T, workDir, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	bin := devsiteBinary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Env = cleanDevSiteEnv()
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func createSamplePrototype(t *testing.T, dir, heading string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "index.html"), []byte(fmt.Sprintf(
		"<!doctype html><html><head><title>Proto</title><link rel=\"stylesheet\" href=\"style.css\"></head><body><h1>%s</h1><script src=\"app.js\"></script></body></html>",
		heading,
	)))
	writeFile(t, filepath.Join(dir, "app.js"), []byte("console.log('devsite-e2e-app-loaded');\nwindow.__E2E_APP__ = true;\n"))
	writeFile(t, filepath.Join(dir, "style.css"), []byte("body { font-family: sans-serif; color: #111; }\n"))
}

func doAPIJSON(t *testing.T, hc *http.Client, method, url, bearerToken string, body any) (*http.Response, []byte) {
	t.Helper()
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("http %s %s failed: %v", method, url, err)
	}
	raw, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read response body %s %s: %v", method, url, err)
	}
	return resp, raw
}

var reViewerBootstrap = regexp.MustCompile(`<meta\s+name="devsite-viewer"\s+content="([^"]+)"`)

type viewerBootstrapDTO struct {
	Slug            string `json:"slug"`
	ProjectName     string `json:"projectName"`
	Version         int    `json:"version"`
	VersionID       string `json:"versionId"`
	IframeSrc       string `json:"iframeSrc"`
	SandboxAttr     string `json:"sandboxAttr"`
	AccessMode      string `json:"accessMode"`
	IsShareLink     bool   `json:"isShareLink"`
	ShareToken      string `json:"shareToken"`
	Locked          bool   `json:"locked"`
	Expired         bool   `json:"expired"`
	NotFound        bool   `json:"notFound"`
	CommentsEnabled bool   `json:"commentsEnabled"`
	IsolationMode   string `json:"isolationMode"`
}

func parseViewerBootstrap(t *testing.T, htmlBody string) viewerBootstrapDTO {
	t.Helper()
	m := reViewerBootstrap.FindStringSubmatch(htmlBody)
	if len(m) < 2 {
		t.Fatalf("viewer bootstrap meta tag not found in HTML (len=%d)", len(htmlBody))
	}
	unescaped := html.UnescapeString(m[1])
	var dto viewerBootstrapDTO
	if err := json.Unmarshal([]byte(unescaped), &dto); err != nil {
		t.Fatalf("unmarshal viewer bootstrap JSON %q: %v", unescaped, err)
	}
	return dto
}

func buildZipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %q: %v", name, err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatalf("zip write %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// mcpStdioClient drives a real `devsite.exe mcp` child process over stdin/stdout JSON-RPC 2.0.
type mcpStdioClient struct {
	t           *testing.T
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stderr      *lockedBuffer
	respCh      chan mcpRPCFrame
	errCh       chan error
	doneCh      chan error
	mu          sync.Mutex
	nextID      int
	invalidLine string
}

type mcpRPCFrame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Raw string `json:"-"`
}

func startMCPClient(t *testing.T, binPath, dataDir, devsiteDir, workspaceDir string) *mcpStdioClient {
	t.Helper()
	args := []string{"mcp", "--data-dir", dataDir}
	if devsiteDir != "" {
		args = append(args, "--devsite-dir", devsiteDir)
	}
	if workspaceDir != "" {
		args = append(args, "--workspace", workspaceDir)
	}

	stderr := &lockedBuffer{}
	cmd := exec.Command(binPath, args...)
	cmd.Env = append(cleanDevSiteEnv(), "PLUGIN_DATA="+dataDir, "DEVSITE_LOG_LEVEL=debug")
	cmd.Stderr = stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("mcp stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("mcp stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start mcp server: %v", err)
	}

	c := &mcpStdioClient{
		t:      t,
		cmd:    cmd,
		stdin:  stdin,
		stderr: stderr,
		respCh: make(chan mcpRPCFrame, 64),
		errCh:  make(chan error, 1),
		doneCh: make(chan error, 1),
	}

	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if strings.TrimSpace(line) == "" {
				continue
			}
			var frame mcpRPCFrame
			if err := json.Unmarshal([]byte(line), &frame); err != nil || frame.JSONRPC != "2.0" {
				c.mu.Lock()
				c.invalidLine = line
				c.mu.Unlock()
				c.errCh <- fmt.Errorf("non-JSON-RPC noise on stdout: %q (err=%v)", line, err)
				return
			}
			frame.Raw = line
			c.respCh <- frame
		}
		if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
			c.errCh <- err
		}
	}()

	go func() {
		c.doneCh <- cmd.Wait()
	}()

	t.Cleanup(func() {
		c.Close()
	})
	return c
}

func (c *mcpStdioClient) Close() {
	c.mu.Lock()
	stdin := c.stdin
	c.stdin = nil
	c.mu.Unlock()

	if stdin != nil {
		_ = stdin.Close()
	}
	select {
	case <-c.doneCh:
	case <-time.After(3 * time.Second):
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		select {
		case <-c.doneCh:
		case <-time.After(3 * time.Second):
		}
	}
}

func (c *mcpStdioClient) Notify(method string, params any) {
	c.t.Helper()
	req := map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
	}
	if params != nil {
		req["params"] = params
	}
	b, err := json.Marshal(req)
	if err != nil {
		c.t.Fatalf("marshal notify %s: %v", method, err)
	}
	b = append(b, '\n')
	if _, err := c.stdin.Write(b); err != nil {
		c.t.Fatalf("write notify %s: %v", method, err)
	}
}

func (c *mcpStdioClient) Call(method string, params any) mcpRPCFrame {
	c.t.Helper()
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.mu.Unlock()

	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
	}
	if params != nil {
		req["params"] = params
	}
	b, err := json.Marshal(req)
	if err != nil {
		c.t.Fatalf("marshal rpc %s: %v", method, err)
	}
	b = append(b, '\n')
	if _, err := c.stdin.Write(b); err != nil {
		c.t.Fatalf("write rpc %s: %v", method, err)
	}

	select {
	case err := <-c.errCh:
		c.t.Fatalf("mcp stdout violation during %s: %v (stderr=%s)", method, err, c.stderr.String())
	case frame := <-c.respCh:
		return frame
	case <-time.After(20 * time.Second):
		c.t.Fatalf("timed out waiting for MCP response to %s (stderr=%s)", method, c.stderr.String())
	}
	return mcpRPCFrame{}
}

type mcpToolCallResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent map[string]any `json:"structuredContent"`
	IsError           bool           `json:"isError"`
	RawFrame          string         `json:"-"`
}

func (c *mcpStdioClient) CallTool(name string, args map[string]any) mcpToolCallResult {
	c.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	frame := c.Call("tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if frame.Error != nil {
		c.t.Fatalf("tools/call %s returned JSON-RPC error (%d): %s", name, frame.Error.Code, frame.Error.Message)
	}
	var res mcpToolCallResult
	if err := json.Unmarshal(frame.Result, &res); err != nil {
		c.t.Fatalf("unmarshal tools/call %s result %s: %v", name, string(frame.Result), err)
	}
	res.RawFrame = frame.Raw
	return res
}
