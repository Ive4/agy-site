package e2e

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/pkg/safepath"
)

func TestSecurity_01_XSSSandboxAndCookieIsolation(t *testing.T) {
	// 1. Single-domain mode server
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	protoDir := filepath.Join(t.TempDir(), "xss-probe")
	maliciousHTML := `<!doctype html><html><body><h1>XSS Probe</h1><script>fetch('/api/v1/projects');document.cookie='pwn=1';</script></body></html>`
	writeFile(t, filepath.Join(protoDir, "index.html"), []byte(maliciousHTML))

	if out, errOut, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("publish xss-probe failed: %v\n%s\n%s", err, out, errOut)
	}

	hc := &http.Client{Timeout: 10 * time.Second}

	// Verify /s/<slug>/ sandboxAttr strictly equals "allow-scripts allow-forms allow-downloads" (NO allow-same-origin)
	shellResp, err := hc.Get(srv.BaseURL + "/s/xss-probe/")
	if err != nil {
		t.Fatalf("GET /s/xss-probe/: %v", err)
	}
	shellBody, _ := io.ReadAll(shellResp.Body)
	_ = shellResp.Body.Close()
	boot := parseViewerBootstrap(t, string(shellBody))
	const wantSandbox = "allow-scripts allow-forms allow-downloads"
	if boot.SandboxAttr != wantSandbox {
		t.Fatalf("sandboxAttr mismatch: got %q want %q", boot.SandboxAttr, wantSandbox)
	}
	if strings.Contains(boot.SandboxAttr, "allow-same-origin") || strings.Contains(boot.SandboxAttr, "allow-top-navigation") {
		t.Fatalf("forbidden sandbox directive present: %q", boot.SandboxAttr)
	}

	// Verify /raw/... security headers
	rawResp, err := hc.Get(srv.BaseURL + "/raw/xss-probe/v/1/index.html")
	if err != nil {
		t.Fatalf("GET /raw/xss-probe/v/1/index.html: %v", err)
	}
	_ = rawResp.Body.Close()
	if rawResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /raw/, got %d", rawResp.StatusCode)
	}
	if got := rawResp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options=nosniff, got %q", got)
	}
	if got := rawResp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("expected Referrer-Policy=no-referrer, got %q", got)
	}
	csp := rawResp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "object-src 'none'") || !strings.Contains(csp, "base-uri 'self'") {
		t.Fatalf("expected strict CSP with object-src 'none' and base-uri 'self', got %q", csp)
	}

	// Switch project to password mode -> Admin Session Cookie MUST NOT bypass /raw/... visitor gate!
	updResp, updBody := doAPIJSON(t, hc, http.MethodPatch, srv.BaseURL+"/api/v1/projects/xss-probe", srv.AdminToken, map[string]any{
		"access_mode": "password",
		"password":    "GateSecret99!",
	})
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("update access failed (%d): %s", updResp.StatusCode, string(updBody))
	}

	adminRawReq, _ := http.NewRequest(http.MethodGet, srv.BaseURL+"/raw/xss-probe/v/1/index.html", nil)
	adminRawReq.AddCookie(srv.AdminCookie)
	adminRawResp, err := hc.Do(adminRawReq)
	if err != nil {
		t.Fatalf("GET /raw with admin cookie: %v", err)
	}
	_ = adminRawResp.Body.Close()
	if adminRawResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("SECURITY VIOLATION: Admin Session Cookie bypassed /raw/ visitor gate (status=%d)", adminRawResp.StatusCode)
	}

	// 2. Subdomain isolation server (--preview-domain preview.local)
	subSrv := startRemoteServer(t, "--preview-domain", "preview.local")
	subDevDir := t.TempDir()
	if _, _, err := runCLI(t, "", subSrv.AdminToken+"\n", "login", "--remote", subSrv.BaseURL, "--token-stdin", "--devsite-dir", subDevDir); err != nil {
		t.Fatalf("login subSrv failed: %v", err)
	}
	subProtoDir := filepath.Join(t.TempDir(), "sub-demo")
	createSamplePrototype(t, subProtoDir, "Subdomain Isolated Prototype")
	if out, errOut, err := runCLI(t, subProtoDir, "", "publish", subProtoDir, "--devsite-dir", subDevDir); err != nil {
		t.Fatalf("publish sub-demo failed: %v\n%s\n%s", err, out, errOut)
	}

	// Preview subdomain host serves prototype HTML
	subReq, _ := http.NewRequest(http.MethodGet, subSrv.BaseURL+"/index.html", nil)
	subReq.Host = "sub-demo--v1.preview.local"
	subResp, err := hc.Do(subReq)
	if err != nil {
		t.Fatalf("GET subdomain /index.html: %v", err)
	}
	subBody, _ := io.ReadAll(subResp.Body)
	_ = subResp.Body.Close()
	if subResp.StatusCode != http.StatusOK || !strings.Contains(string(subBody), "Subdomain Isolated Prototype") {
		t.Fatalf("expected 200 prototype HTML on preview subdomain, got %d body=%s", subResp.StatusCode, string(subBody))
	}

	// Preview subdomain host MUST reject /admin/ and /api/
	for _, forbiddenPath := range []string{"/admin/", "/api/v1/projects", "/api/v1/healthz"} {
		badReq, _ := http.NewRequest(http.MethodGet, subSrv.BaseURL+forbiddenPath, nil)
		badReq.Host = "sub-demo--v1.preview.local"
		badReq.Header.Set("Authorization", "Bearer "+subSrv.AdminToken)
		badResp, err := hc.Do(badReq)
		if err != nil {
			t.Fatalf("GET subdomain %s: %v", forbiddenPath, err)
		}
		_ = badResp.Body.Close()
		if badResp.StatusCode != http.StatusNotFound && badResp.StatusCode != http.StatusForbidden {
			t.Fatalf("SECURITY VIOLATION: preview subdomain exposed %s (status=%d)", forbiddenPath, badResp.StatusCode)
		}
	}
}

func TestSecurity_02_PathTraversalAndSymlinkEscape(t *testing.T) {
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	protoDir := filepath.Join(t.TempDir(), "trav-demo")
	createSamplePrototype(t, protoDir, "Traversal Target")
	if out, errOut, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("publish trav-demo failed: %v\n%s\n%s", err, out, errOut)
	}

	// Send raw HTTP request lines directly over TCP so client URL normalization doesn't mask traversal payloads.
	traversalTargets := []string{
		"/raw/trav-demo/v/1/../../etc/passwd",
		"/raw/trav-demo/v/1/%2e%2e%2fsecret.txt",
		`/raw/trav-demo/v/1/..\secret.txt`,
		"/raw/trav-demo/v/1/..%5csecret.txt",
	}
	for _, target := range traversalTargets {
		status := sendRawHTTPGet(t, srv.Addr, target)
		if status != http.StatusBadRequest && status != http.StatusNotFound {
			t.Fatalf("traversal payload %q expected 400 or 404, got %d", target, status)
		}
	}

	// Symlink escape test
	outsideDir := t.TempDir()
	outsideSecret := filepath.Join(outsideDir, "id_rsa_fake.txt")
	writeFile(t, outsideSecret, []byte("OUTSIDE-SECRET-DATA"))

	symProtoDir := filepath.Join(t.TempDir(), "sym-demo")
	createSamplePrototype(t, symProtoDir, "Symlink Test")

	linkPath := filepath.Join(symProtoDir, "leak.txt")
	linkCreated := false
	if err := os.Symlink(outsideSecret, linkPath); err == nil {
		linkCreated = true
	} else if runtime.GOOS == "windows" {
		// Unprivileged Windows users can create directory junctions (`mklink /J`), which Go's os.Lstat marks as symlink/reparse!
		juncPath := filepath.Join(symProtoDir, "escaped-dir")
		cmd := exec.Command("cmd", "/c", "mklink", "/J", juncPath, outsideDir)
		if out, jErr := cmd.CombinedOutput(); jErr == nil {
			linkPath = juncPath
			linkCreated = true
		} else {
			t.Logf("symlink and junction creation unavailable on this Windows host (%v / %s); verifying safepath directly", err, strings.TrimSpace(string(out)))
		}
	}

	if linkCreated {
		stdout, stderr, err := runCLI(t, symProtoDir, "", "publish", symProtoDir, "--devsite-dir", devsiteDir)
		if err == nil {
			t.Fatalf("expected publish with escaping symlink/junction to fail, but succeeded:\n%s\n%s", stdout, stderr)
		}
		if !strings.Contains(stdout+stderr, "ERR_SYMLINK_ESCAPE") {
			t.Fatalf("expected ERR_SYMLINK_ESCAPE, got:\nstdout=%s\nstderr=%s", stdout, stderr)
		}
	} else {
		// Direct safepath defense check as fallback if OS denies both symlink and junction
		if _, err := safepath.ResolveUnderRoot(symProtoDir, "../outside.txt"); err == nil {
			t.Fatal("safepath.ResolveUnderRoot failed to reject parent traversal")
		}
	}
}

func sendRawHTTPGet(t *testing.T, addr, rawTarget string) int {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	rawReq := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", rawTarget, addr)
	if _, err := conn.Write([]byte(rawReq)); err != nil {
		t.Fatalf("write raw request %q: %v", rawTarget, err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read raw response for %q: %v", rawTarget, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestSecurity_03_ZipSlip(t *testing.T) {
	srv := startRemoteServer(t)
	hc := &http.Client{Timeout: 15 * time.Second}

	cases := []struct {
		name     string
		badEntry string
	}{
		{"dotdot_traversal", "../../../evil.html"},
		{"windows_abs_path", `C:\Windows\evil.html`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			zipData := buildZipBytes(t, map[string][]byte{
				"index.html": []byte("<html><body>ok</body></html>"),
				tc.badEntry:  []byte("<script>alert('zipslip')</script>"),
			})
			status, body := uploadArchive(t, hc, srv.BaseURL, srv.AdminToken, "zipslip-test", zipData)
			if (status != http.StatusBadRequest && status != http.StatusUnprocessableEntity) || !strings.Contains(body, "ERR_ARCHIVE_UNSAFE") {
				t.Fatalf("zip-slip %q expected 400/422 ERR_ARCHIVE_UNSAFE, got %d body=%s", tc.badEntry, status, body)
			}
		})
	}
}

func TestSecurity_04_ZipBombAndDoSLimits(t *testing.T) {
	srv := startRemoteServer(t)
	hc := &http.Client{Timeout: 30 * time.Second}

	// 1. High-compression-ratio single-file ZIP bomb (> 50 MiB uncompressed, ~55 KiB compressed)
	t.Run("single_file_zip_bomb_over_50MiB", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		fw1, _ := zw.Create("index.html")
		_, _ = fw1.Write([]byte("<html><body>bomb</body></html>"))

		fw2, _ := zw.Create("bomb.bin")
		zeros := make([]byte, 1024*1024) // 1 MiB zero chunk
		for i := 0; i < 55; i++ {        // 55 MiB uncompressed (> 50 MiB MaxFileBytes)
			if _, err := fw2.Write(zeros); err != nil {
				t.Fatalf("write bomb chunk: %v", err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatalf("close bomb zip: %v", err)
		}

		status, body := uploadArchive(t, hc, srv.BaseURL, srv.AdminToken, "zipbomb-test", buf.Bytes())
		if status != http.StatusRequestEntityTooLarge && status != http.StatusBadRequest {
			t.Fatalf("expected 413 or 400 for >50MiB zip bomb, got %d body=%s", status, body)
		}
	})

	// 2. Excess file count (> 5,000 files)
	t.Run("file_count_over_5000", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		fwIdx, _ := zw.Create("index.html")
		_, _ = fwIdx.Write([]byte("<html><body>many files</body></html>"))
		for i := 0; i < 5005; i++ {
			fw, err := zw.Create(fmt.Sprintf("assets/f%05d.txt", i))
			if err != nil {
				t.Fatalf("create zip entry %d: %v", i, err)
			}
			_, _ = fw.Write([]byte("x"))
		}
		if err := zw.Close(); err != nil {
			t.Fatalf("close many-files zip: %v", err)
		}

		status, body := uploadArchive(t, hc, srv.BaseURL, srv.AdminToken, "manyfiles-test", buf.Bytes())
		if (status != http.StatusRequestEntityTooLarge && status != http.StatusBadRequest && status != http.StatusUnprocessableEntity) || !strings.Contains(body, "ERR_FILE_COUNT_EXCEEDED") {
			t.Fatalf("expected 413/400/422 ERR_FILE_COUNT_EXCEEDED for >5000 files zip, got %d body=%s", status, body)
		}
	})
}

func TestSecurity_05_ThreeLayerSensitiveFileBlocking(t *testing.T) {
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	sensitiveNames := []string{".env", ".env.production", "server.key"}
	pBin := pluginBinary(t)
	hc := &http.Client{Timeout: 10 * time.Second}

	for _, sName := range sensitiveNames {
		t.Run(sName, func(t *testing.T) {
			protoDir := filepath.Join(t.TempDir(), "sens-"+strings.ReplaceAll(strings.TrimPrefix(sName, "."), ".", "-"))
			createSamplePrototype(t, protoDir, "Sensitive File Test")
			writeFile(t, filepath.Join(protoDir, sName), []byte("SECRET_KEY=topsecret\n"))
			// Attempt negation bypass in .devsite.json
			writeFile(t, filepath.Join(protoDir, ".devsite.json"), []byte(fmt.Sprintf(
				`{"projectSlug":"sens-bypass","entry":"index.html","ignore":["!%s","!.env"]}`, sName,
			)))

			// Layer 1: AGY Hook (`pre-publish-guard`) -> exit 0, decision: "deny"
			hookIn, _ := json.Marshal(map[string]any{
				"hookEventName":  "PreToolUse",
				"cwd":            protoDir,
				"workspacePaths": []string{protoDir},
				"toolCall": map[string]any{
					"id":   "tc-1",
					"name": "devsite_publish",
					"args": map[string]any{"dir": protoDir},
				},
			})
			hookCmd := exec.Command(pBin, "hook", "pre-publish-guard")
			hookCmd.Stdin = bytes.NewReader(hookIn)
			hookCmd.Env = cleanDevSiteEnv()
			var hOut, hErr bytes.Buffer
			hookCmd.Stdout = &hOut
			hookCmd.Stderr = &hErr
			if err := hookCmd.Run(); err != nil {
				t.Fatalf("hook pre-publish-guard exited non-zero (%v): stdout=%s stderr=%s", err, hOut.String(), hErr.String())
			}
			var hookResp struct {
				Decision string `json:"decision"`
				Reason   string `json:"reason"`
			}
			if err := json.Unmarshal(hOut.Bytes(), &hookResp); err != nil {
				t.Fatalf("unmarshal hook output %q: %v", hOut.String(), err)
			}
			if hookResp.Decision != "deny" || hookResp.Reason == "" {
				t.Fatalf("Layer 1 (Hook) expected decision=deny for %s, got %+v", sName, hookResp)
			}

			// Layer 2: CLI / Scanner -> fails with ERR_FORBIDDEN_FILE even with `!.env` negation
			cliOut, cliErr, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir)
			if err == nil || !strings.Contains(cliOut+cliErr, "ERR_FORBIDDEN_FILE") {
				t.Fatalf("Layer 2 (CLI) expected ERR_FORBIDDEN_FILE for %s, err=%v out=%s errOut=%s", sName, err, cliOut, cliErr)
			}

			// Layer 3a: Server /api/v1/publish/plan -> 400 ERR_FORBIDDEN_FILE
			idxSum := sha256.Sum256([]byte("<html></html>"))
			secSum := sha256.Sum256([]byte("SECRET"))
			planResp, planBody := doAPIJSON(t, hc, http.MethodPost, srv.BaseURL+"/api/v1/publish/plan", srv.AdminToken, map[string]any{
				"project_slug": "sens-server-plan",
				"entry_path":   "index.html",
				"files": []map[string]any{
					{"rel_path": "index.html", "sha256": hex.EncodeToString(idxSum[:]), "size_bytes": 13},
					{"rel_path": sName, "sha256": hex.EncodeToString(secSum[:]), "size_bytes": 6},
				},
			})
			if (planResp.StatusCode != http.StatusBadRequest && planResp.StatusCode != http.StatusUnprocessableEntity) || !strings.Contains(string(planBody), "ERR_FORBIDDEN_FILE") {
				t.Fatalf("Layer 3a (Server plan) expected 400/422 ERR_FORBIDDEN_FILE for %s, got %d body=%s", sName, planResp.StatusCode, string(planBody))
			}

			// Layer 3b: Server /api/v1/publish/archive -> 400/422 ERR_FORBIDDEN_FILE
			zipData := buildZipBytes(t, map[string][]byte{
				"index.html": []byte("<html><body>ok</body></html>"),
				sName:        []byte("SECRET=1"),
			})
			arcStatus, arcBody := uploadArchive(t, hc, srv.BaseURL, srv.AdminToken, "sens-server-arc", zipData)
			if (arcStatus != http.StatusBadRequest && arcStatus != http.StatusUnprocessableEntity) || (!strings.Contains(arcBody, "ERR_FORBIDDEN_FILE") && !strings.Contains(arcBody, "ERR_ARCHIVE_UNSAFE")) {
				t.Fatalf("Layer 3b (Server archive) expected 400/422 ERR_FORBIDDEN_FILE for %s, got %d body=%s", sName, arcStatus, arcBody)
			}
		})
	}
}

func TestSecurity_06_LocaldDNSRebindingAndCSRF(t *testing.T) {
	local := startLocalDaemon(t, t.TempDir())
	hc := &http.Client{Timeout: 5 * time.Second}

	// 1. DNS Rebinding: Host: evil.attacker.com -> 403
	rebindingReq, _ := http.NewRequest(http.MethodGet, local.BaseURL+"/api/v1/local/healthz", nil)
	rebindingReq.Host = "evil.attacker.com"
	rebindingResp, err := hc.Do(rebindingReq)
	if err != nil {
		t.Fatalf("DNS rebinding request failed: %v", err)
	}
	_ = rebindingResp.Body.Close()
	if rebindingResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on Host: evil.attacker.com, got %d", rebindingResp.StatusCode)
	}

	// 2. CSRF: write request with Origin: https://evil.com -> 403
	csrfReq, _ := http.NewRequest(http.MethodPost, local.BaseURL+"/api/v1/local/projects", strings.NewReader(`{"dir_path":"C:\\tmp"}`))
	csrfReq.Header.Set("Content-Type", "application/json")
	csrfReq.Header.Set("Origin", "https://evil.com")
	csrfResp, err := hc.Do(csrfReq)
	if err != nil {
		t.Fatalf("CSRF request failed: %v", err)
	}
	_ = csrfResp.Body.Close()
	if csrfResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on Origin: https://evil.com write request, got %d", csrfResp.StatusCode)
	}
}

func TestSecurity_07_ClickjackingAndMIMESniffing(t *testing.T) {
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	hc := &http.Client{Timeout: 10 * time.Second}

	// 1. /admin/ anti-clickjacking headers
	adminResp, err := hc.Get(srv.BaseURL + "/admin/")
	if err != nil {
		t.Fatalf("GET /admin/: %v", err)
	}
	_ = adminResp.Body.Close()
	if adminResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /admin/, got %d", adminResp.StatusCode)
	}
	if !strings.Contains(adminResp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("expected frame-ancestors 'none' in /admin/ CSP, got %q", adminResp.Header.Get("Content-Security-Policy"))
	}
	if got := adminResp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("expected X-Frame-Options=DENY on /admin/, got %q", got)
	}

	// 2. Upload avatar.jpg whose content is <script>alert(1)</script> -> X-Content-Type-Options: nosniff
	protoDir := filepath.Join(t.TempDir(), "mime-sniff-demo")
	writeFile(t, filepath.Join(protoDir, "index.html"), []byte("<html><body><img src='avatar.jpg'></body></html>"))
	writeFile(t, filepath.Join(protoDir, "avatar.jpg"), []byte("<script>alert(1)</script>"))
	if out, errOut, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("publish mime-sniff-demo failed: %v\n%s\n%s", err, out, errOut)
	}

	imgResp, err := hc.Get(srv.BaseURL + "/raw/mime-sniff-demo/v/1/avatar.jpg")
	if err != nil {
		t.Fatalf("GET avatar.jpg: %v", err)
	}
	_ = imgResp.Body.Close()
	if imgResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for avatar.jpg, got %d", imgResp.StatusCode)
	}
	if got := imgResp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options=nosniff on avatar.jpg, got %q", got)
	}
	if strings.Contains(strings.ToLower(imgResp.Header.Get("Content-Type")), "text/html") {
		t.Fatalf("avatar.jpg must NOT be served as text/html, got %q", imgResp.Header.Get("Content-Type"))
	}
}

func uploadArchive(t *testing.T, hc *http.Client, baseURL, token, slug string, zipData []byte) (int, string) {
	t.Helper()
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("meta", fmt.Sprintf(`{"project_slug":%q}`, slug))
	fw, err := mw.CreateFormFile("file", "payload.zip")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write(zipData)
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/v1/publish/archive", &mpBuf)
	if err != nil {
		t.Fatalf("new archive request: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("archive upload failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, string(body)
}
