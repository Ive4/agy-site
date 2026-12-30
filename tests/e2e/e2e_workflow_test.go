package e2e

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestE2E_01_FirstOneClickPublish(t *testing.T) {
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	protoDir := filepath.Join(t.TempDir(), "checkout-demo")
	createSamplePrototype(t, protoDir, "Hello DevSite E2E-01")

	// 1. Real CLI `devsite.exe login` via --token-stdin
	stdout, stderr, err := runCLI(t, "", srv.AdminToken+"\n",
		"login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir,
	)
	if err != nil {
		t.Fatalf("devsite login failed: %v\nstdout=%s\nstderr=%s", err, stdout, stderr)
	}
	if strings.Contains(stdout+stderr, srv.AdminToken) {
		t.Fatalf("devsite login leaked raw token to stdout/stderr")
	}

	credPath := filepath.Join(devsiteDir, "credentials.json")
	credInfo, err := os.Stat(credPath)
	if err != nil {
		t.Fatalf("credentials.json not created: %v", err)
	}
	if runtime.GOOS != "windows" && credInfo.Mode().Perm()&0o077 != 0 {
		t.Fatalf("credentials.json permissions too broad: %o", credInfo.Mode().Perm())
	}

	// 2. Real CLI `devsite.exe publish`
	pubOut, pubErr, err := runCLI(t, protoDir, "",
		"publish", protoDir, "--devsite-dir", devsiteDir, "--json",
	)
	if err != nil {
		t.Fatalf("devsite publish failed: %v\nstdout=%s\nstderr=%s", err, pubOut, pubErr)
	}
	var receipt struct {
		ProjectSlug   string `json:"project_slug"`
		VersionNum    int    `json:"version_num"`
		LatestURL     string `json:"latest_url"`
		VersionURL    string `json:"version_url"`
		UploadedBlobs int    `json:"uploaded_blobs"`
	}
	if err := json.Unmarshal([]byte(pubOut), &receipt); err != nil {
		t.Fatalf("unmarshal publish JSON %q: %v", pubOut, err)
	}
	if receipt.ProjectSlug != "checkout-demo" || receipt.VersionNum != 1 {
		t.Fatalf("unexpected publish receipt: %+v", receipt)
	}
	if receipt.UploadedBlobs != 3 {
		t.Fatalf("expected 3 uploaded blobs (index.html, app.js, style.css), got %d", receipt.UploadedBlobs)
	}

	// 3. Verify .devsite.json auto-generated and contains NO token/password
	wsBytes, err := os.ReadFile(filepath.Join(protoDir, ".devsite.json"))
	if err != nil {
		t.Fatalf(".devsite.json was not auto-generated: %v", err)
	}
	wsStr := string(wsBytes)
	if strings.Contains(wsStr, "dsk_") || strings.Contains(strings.ToLower(wsStr), "token") || strings.Contains(strings.ToLower(wsStr), "password") {
		t.Fatalf(".devsite.json must never contain tokens or passwords: %s", wsStr)
	}
	var wsObj map[string]any
	if err := json.Unmarshal(wsBytes, &wsObj); err != nil {
		t.Fatalf(".devsite.json invalid JSON: %v", err)
	}
	if wsObj["projectSlug"] != "checkout-demo" {
		t.Fatalf("expected projectSlug=checkout-demo in .devsite.json, got %v", wsObj["projectSlug"])
	}

	// 4. Verify /s/<slug>/, /s/<slug>/v/1/, /raw/<slug>/v/1/index.html, /raw/<slug>/v/1/app.js
	hc := &http.Client{Timeout: 10 * time.Second}
	for _, u := range []string{
		srv.BaseURL + "/s/checkout-demo/",
		srv.BaseURL + "/s/checkout-demo/v/1/",
	} {
		resp, err := hc.Get(u)
		if err != nil {
			t.Fatalf("GET %s failed: %v", u, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", u, resp.StatusCode, string(body))
		}
		boot := parseViewerBootstrap(t, string(body))
		if boot.Locked || boot.Slug != "checkout-demo" || boot.Version != 1 {
			t.Fatalf("unexpected viewer bootstrap on %s: %+v", u, boot)
		}
	}

	rawHTMLResp, err := hc.Get(srv.BaseURL + "/raw/checkout-demo/v/1/index.html")
	if err != nil {
		t.Fatalf("GET /raw index.html: %v", err)
	}
	rawHTML, _ := io.ReadAll(rawHTMLResp.Body)
	_ = rawHTMLResp.Body.Close()
	if rawHTMLResp.StatusCode != http.StatusOK || !strings.Contains(string(rawHTML), "Hello DevSite E2E-01") {
		t.Fatalf("unexpected /raw index.html: status=%d body=%s", rawHTMLResp.StatusCode, string(rawHTML))
	}

	rawJSResp, err := hc.Get(srv.BaseURL + "/raw/checkout-demo/v/1/app.js")
	if err != nil {
		t.Fatalf("GET /raw app.js: %v", err)
	}
	rawJS, _ := io.ReadAll(rawJSResp.Body)
	_ = rawJSResp.Body.Close()
	if rawJSResp.StatusCode != http.StatusOK || !strings.Contains(string(rawJS), "devsite-e2e-app-loaded") {
		t.Fatalf("unexpected /raw app.js: status=%d body=%s", rawJSResp.StatusCode, string(rawJS))
	}

	// 5. Verify /admin/ and / return real embedded Admin UI with devsite-mode=server
	for _, path := range []string{"/admin/", "/"} {
		resp, err := hc.Get(srv.BaseURL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s expected 200 OK (after redirect if /), got %d", path, resp.StatusCode)
		}
		htmlStr := string(body)
		if !strings.Contains(htmlStr, `name="devsite-mode"`) || !strings.Contains(htmlStr, `content="server"`) {
			t.Fatalf("GET %s missing devsite-mode=server meta tag", path)
		}
	}
}

func TestE2E_02_SensitiveFileBlocked(t *testing.T) {
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	protoDir := filepath.Join(t.TempDir(), "secret-guard-demo")
	createSamplePrototype(t, protoDir, "Secret Guard")

	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	envLocalPath := filepath.Join(protoDir, ".env.local")
	writeFile(t, envLocalPath, []byte("DATABASE_PASSWORD=supersecret\n"))

	stdout, stderr, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir)
	if err == nil {
		t.Fatalf("expected publish with .env.local to fail, but succeeded:\nstdout=%s\nstderr=%s", stdout, stderr)
	}
	if !strings.Contains(stdout+stderr, "ERR_FORBIDDEN_FILE") {
		t.Fatalf("expected ERR_FORBIDDEN_FILE in output, got:\nstdout=%s\nstderr=%s", stdout, stderr)
	}

	// Remove .env.local and retry publish -> must succeed.
	if err := os.Remove(envLocalPath); err != nil {
		t.Fatalf("remove .env.local: %v", err)
	}
	stdout, stderr, err = runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir, "--json")
	if err != nil {
		t.Fatalf("publish after removing .env.local failed: %v\nstdout=%s\nstderr=%s", err, stdout, stderr)
	}
}

func TestE2E_03_IncrementalUpdateAndIdempotentDedup(t *testing.T) {
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	protoDir := filepath.Join(t.TempDir(), "delta-demo")
	createSamplePrototype(t, protoDir, "Delta Version 1")

	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	type receiptDTO struct {
		ProjectSlug   string `json:"project_slug"`
		VersionID     string `json:"version_id"`
		VersionNum    int    `json:"version_num"`
		UploadedBlobs int    `json:"uploaded_blobs"`
		ReusedBlobs   int    `json:"reused_blobs"`
	}

	// Publish v1
	out1, errOut1, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir, "--json")
	if err != nil {
		t.Fatalf("publish v1 failed: %v\n%s\n%s", err, out1, errOut1)
	}
	var r1 receiptDTO
	if err := json.Unmarshal([]byte(out1), &r1); err != nil {
		t.Fatalf("unmarshal v1: %v", err)
	}
	if r1.VersionNum != 1 || r1.UploadedBlobs != 3 || r1.ReusedBlobs != 0 {
		t.Fatalf("unexpected v1 stats: %+v", r1)
	}

	// Modify 1 line in index.html -> publish v2 -> only 1 blob uploaded, 2 reused.
	writeFile(t, filepath.Join(protoDir, "index.html"), []byte(
		"<!doctype html><html><head><title>Proto</title><link rel=\"stylesheet\" href=\"style.css\"></head><body><h1>Delta Version 2</h1><script src=\"app.js\"></script></body></html>",
	))
	out2, errOut2, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir, "--json")
	if err != nil {
		t.Fatalf("publish v2 failed: %v\n%s\n%s", err, out2, errOut2)
	}
	var r2 receiptDTO
	if err := json.Unmarshal([]byte(out2), &r2); err != nil {
		t.Fatalf("unmarshal v2: %v", err)
	}
	if r2.VersionNum != 2 || r2.UploadedBlobs != 1 || r2.ReusedBlobs != 2 {
		t.Fatalf("expected v2 uploaded_blobs=1 reused_blobs=2, got %+v", r2)
	}

	// Publish 3rd time without changes -> version stays v2, 0 blobs uploaded, 3 reused.
	out3, errOut3, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir, "--json")
	if err != nil {
		t.Fatalf("publish v3 (unchanged) failed: %v\n%s\n%s", err, out3, errOut3)
	}
	var r3 receiptDTO
	if err := json.Unmarshal([]byte(out3), &r3); err != nil {
		t.Fatalf("unmarshal v3: %v", err)
	}
	if r3.VersionNum != 2 || r3.VersionID != r2.VersionID || r3.UploadedBlobs != 0 || r3.ReusedBlobs != 3 {
		t.Fatalf("expected idempotent dedup at v2 (same version_id, 0 uploaded, 3 reused), got %+v vs v2=%+v", r3, r2)
	}

	// Also verify direct API commit explicitly returns deduplicated: true & version_num: 2.
	filesReq := make([]map[string]any, 0, 3)
	for _, rel := range []string{"index.html", "app.js", "style.css"} {
		data, err := os.ReadFile(filepath.Join(protoDir, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		sum := sha256.Sum256(data)
		filesReq = append(filesReq, map[string]any{
			"rel_path":   rel,
			"sha256":     hex.EncodeToString(sum[:]),
			"size_bytes": len(data),
		})
	}
	planResp, planBody := doAPIJSON(t, nil, http.MethodPost, srv.BaseURL+"/api/v1/publish/plan", srv.AdminToken, map[string]any{
		"project_slug": "delta-demo",
		"entry_path":   "index.html",
		"files":        filesReq,
	})
	if planResp.StatusCode != http.StatusOK {
		t.Fatalf("publish/plan status=%d body=%s", planResp.StatusCode, string(planBody))
	}
	var planOut struct {
		UploadSessionID string   `json:"upload_session_id"`
		MissingBlobs    []string `json:"missing_blobs"`
		ReusedBlobs     int      `json:"reused_blobs"`
	}
	_ = json.Unmarshal(planBody, &planOut)
	if len(planOut.MissingBlobs) != 0 || planOut.ReusedBlobs != 3 {
		t.Fatalf("expected 0 missing blobs and 3 reused, got %+v", planOut)
	}

	commitResp, commitBody := doAPIJSON(t, nil, http.MethodPost, srv.BaseURL+"/api/v1/publish/commit", srv.AdminToken, map[string]any{
		"upload_session_id": planOut.UploadSessionID,
		"activate":          true,
	})
	if commitResp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200 on deduplicated commit, got %d body=%s", commitResp.StatusCode, string(commitBody))
	}
	var commitOut struct {
		VersionNum   int  `json:"version_num"`
		Deduplicated bool `json:"deduplicated"`
	}
	_ = json.Unmarshal(commitBody, &commitOut)
	if !commitOut.Deduplicated || commitOut.VersionNum != 2 {
		t.Fatalf("expected deduplicated=true and version_num=2, got %+v (body=%s)", commitOut, string(commitBody))
	}
}

func TestE2E_04_PasswordProtectionRateLimitTTLExpiryShareRevoke(t *testing.T) {
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	// Publish Project A (for rate limit test) & Project B (for valid unlock, share link, TTL expiry).
	dirA := filepath.Join(t.TempDir(), "locked-rate")
	createSamplePrototype(t, dirA, "CONFIDENTIAL-PROTOTYPE-A")
	if out, errOut, err := runCLI(t, dirA, "", "publish", dirA, "--slug", "locked-rate", "--access", "password", "--password", "RightPassA1!", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("publish A failed: %v\n%s\n%s", err, out, errOut)
	}

	dirB := filepath.Join(t.TempDir(), "locked-access")
	createSamplePrototype(t, dirB, "CONFIDENTIAL-PROTOTYPE-B")
	pubOutB, pubErrB, err := runCLI(t, dirB, "", "publish", dirB, "--slug", "locked-access", "--access", "password", "--password", "RightPassB2!", "--devsite-dir", devsiteDir, "--json")
	if err != nil {
		t.Fatalf("publish B failed: %v\n%s\n%s", err, pubOutB, pubErrB)
	}
	var recB struct {
		ProjectID string `json:"project_id"`
	}
	_ = json.Unmarshal([]byte(pubOutB), &recB)
	if recB.ProjectID == "" {
		t.Fatalf("missing project_id in receipt: %s", pubOutB)
	}

	hc := &http.Client{Timeout: 10 * time.Second}

	// 1. Anonymous request to /s/locked-rate/ -> locked=true; /raw/... -> 401 and no content leak
	shellResp, err := hc.Get(srv.BaseURL + "/s/locked-rate/")
	if err != nil {
		t.Fatalf("GET locked shell: %v", err)
	}
	shellBody, _ := io.ReadAll(shellResp.Body)
	_ = shellResp.Body.Close()
	boot := parseViewerBootstrap(t, string(shellBody))
	if !boot.Locked || boot.IframeSrc != "" {
		t.Fatalf("expected locked=true and empty iframeSrc, got %+v", boot)
	}

	rawResp, err := hc.Get(srv.BaseURL + "/raw/locked-rate/v/1/index.html")
	if err != nil {
		t.Fatalf("GET locked raw: %v", err)
	}
	rawBody, _ := io.ReadAll(rawResp.Body)
	_ = rawResp.Body.Close()
	if rawResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous /raw/ on password project, got %d", rawResp.StatusCode)
	}
	if strings.Contains(string(rawBody), "CONFIDENTIAL-PROTOTYPE-A") {
		t.Fatalf("secret prototype content leaked in 401 response!")
	}

	// 2. Repeated wrong passwords trigger 429 Too Many Requests
	got429 := false
	for i := 0; i < 15; i++ {
		vResp, _ := doAPIJSON(t, hc, http.MethodPost, srv.BaseURL+"/api/v1/public/verify", "", map[string]string{
			"slug":     "locked-rate",
			"password": fmt.Sprintf("wrong-pass-%d", i),
		})
		if vResp.StatusCode == http.StatusTooManyRequests {
			got429 = true
			if vResp.Header.Get("Retry-After") == "" {
				t.Fatalf("expected Retry-After header on 429")
			}
			break
		}
		if vResp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401 or 429, got %d", i, vResp.StatusCode)
		}
	}
	if !got429 {
		t.Fatalf("expected 429 rate limit after repeated wrong passwords on /api/v1/public/verify")
	}

	// 3. Correct password on Project B issues devsite_access_<projectId> cookie + access_token
	okResp, okBody := doAPIJSON(t, hc, http.MethodPost, srv.BaseURL+"/api/v1/public/verify", "", map[string]string{
		"slug":     "locked-access",
		"password": "RightPassB2!",
	})
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on correct password, got %d: %s", okResp.StatusCode, string(okBody))
	}
	var verifyOut struct {
		Verified    bool   `json:"verified"`
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(okBody, &verifyOut)
	if !verifyOut.Verified || !strings.HasPrefix(verifyOut.AccessToken, "dsa_") {
		t.Fatalf("unexpected verify response: %s", string(okBody))
	}

	expectedCookieName := "devsite_access_" + recB.ProjectID
	var accessCookie *http.Cookie
	for _, c := range okResp.Cookies() {
		if c.Name == expectedCookieName {
			accessCookie = c
			break
		}
	}
	if accessCookie == nil {
		t.Fatalf("expected cookie %q in Set-Cookie, got %+v", expectedCookieName, okResp.Cookies())
	}
	if !accessCookie.HttpOnly {
		t.Fatalf("expected access cookie HttpOnly=true")
	}

	// Verify /raw/... works with Cookie alone
	reqCookie, _ := http.NewRequest(http.MethodGet, srv.BaseURL+"/raw/locked-access/v/1/index.html", nil)
	reqCookie.AddCookie(accessCookie)
	respCookie, err := hc.Do(reqCookie)
	if err != nil {
		t.Fatalf("GET /raw with access cookie: %v", err)
	}
	bodyCookie, _ := io.ReadAll(respCookie.Body)
	_ = respCookie.Body.Close()
	if respCookie.StatusCode != http.StatusOK || !strings.Contains(string(bodyCookie), "CONFIDENTIAL-PROTOTYPE-B") {
		t.Fatalf("expected 200 with access cookie, got %d body=%s", respCookie.StatusCode, string(bodyCookie))
	}

	// Verify /raw/... works with X-DevSite-Access-Token header alone
	reqHdr, _ := http.NewRequest(http.MethodGet, srv.BaseURL+"/raw/locked-access/v/1/index.html", nil)
	reqHdr.Header.Set("X-DevSite-Access-Token", verifyOut.AccessToken)
	respHdr, err := hc.Do(reqHdr)
	if err != nil {
		t.Fatalf("GET /raw with access token header: %v", err)
	}
	bodyHdr, _ := io.ReadAll(respHdr.Body)
	_ = respHdr.Body.Close()
	if respHdr.StatusCode != http.StatusOK || !strings.Contains(string(bodyHdr), "CONFIDENTIAL-PROTOTYPE-B") {
		t.Fatalf("expected 200 with X-DevSite-Access-Token, got %d body=%s", respHdr.StatusCode, string(bodyHdr))
	}

	// 4. Create share link /l/<shareToken>, verify access, then revoke and verify rejection
	shareResp, shareBody := doAPIJSON(t, hc, http.MethodPost, srv.BaseURL+"/api/v1/projects/locked-access/shares", srv.AdminToken, map[string]any{
		"access_mode": "public",
		"ttl":         "24h",
	})
	if shareResp.StatusCode != http.StatusCreated {
		t.Fatalf("create share failed (%d): %s", shareResp.StatusCode, string(shareBody))
	}
	var shareOut struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(shareBody, &shareOut)
	if shareOut.ID == "" || shareOut.Token == "" {
		t.Fatalf("invalid share response: %s", string(shareBody))
	}

	lResp, err := hc.Get(srv.BaseURL + "/l/" + shareOut.Token)
	if err != nil {
		t.Fatalf("GET /l/%s: %v", shareOut.Token, err)
	}
	lBody, _ := io.ReadAll(lResp.Body)
	_ = lResp.Body.Close()
	if lResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on active share link, got %d", lResp.StatusCode)
	}
	lBoot := parseViewerBootstrap(t, string(lBody))
	if lBoot.Locked || !lBoot.IsShareLink || lBoot.ShareToken != shareOut.Token {
		t.Fatalf("unexpected share bootstrap: %+v", lBoot)
	}

	rawShareResp, err := hc.Get(srv.BaseURL + "/raw/locked-access/v/1/index.html?share_token=" + shareOut.Token)
	if err != nil {
		t.Fatalf("GET /raw with share_token: %v", err)
	}
	rawShareBody, _ := io.ReadAll(rawShareResp.Body)
	_ = rawShareResp.Body.Close()
	if rawShareResp.StatusCode != http.StatusOK || !strings.Contains(string(rawShareBody), "CONFIDENTIAL-PROTOTYPE-B") {
		t.Fatalf("expected 200 on /raw with active share_token, got %d", rawShareResp.StatusCode)
	}

	// Revoke share link
	revResp, revBody := doAPIJSON(t, hc, http.MethodDelete, srv.BaseURL+"/api/v1/projects/locked-access/shares/"+shareOut.ID, srv.AdminToken, nil)
	if revResp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke share failed (%d): %s", revResp.StatusCode, string(revBody))
	}
	lRevResp, _ := hc.Get(srv.BaseURL + "/l/" + shareOut.Token)
	_ = lRevResp.Body.Close()
	if lRevResp.StatusCode == http.StatusOK {
		t.Fatalf("revoked share link should not return 200 OK")
	}
	rawRevResp, _ := hc.Get(srv.BaseURL + "/raw/locked-access/v/1/index.html?share_token=" + shareOut.Token)
	_ = rawRevResp.Body.Close()
	if rawRevResp.StatusCode == http.StatusOK {
		t.Fatalf("revoked share_token on /raw/ must be rejected")
	}

	// 5. Simulate TTL expiration by setting expires_at in temp SQLite DB to past timestamp -> 410 Gone
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(srv.DBPath)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open server sqlite db: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE projects SET expires_at = '2020-01-01T00:00:00Z' WHERE slug = ?`, "locked-access"); err != nil {
		t.Fatalf("update project expires_at: %v", err)
	}

	expShellResp, err := hc.Get(srv.BaseURL + "/s/locked-access/")
	if err != nil {
		t.Fatalf("GET expired /s/: %v", err)
	}
	expShellBody, _ := io.ReadAll(expShellResp.Body)
	_ = expShellResp.Body.Close()
	if expShellResp.StatusCode != http.StatusGone && expShellResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 410/403 on expired project shell, got %d", expShellResp.StatusCode)
	}
	expBoot := parseViewerBootstrap(t, string(expShellBody))
	if !expBoot.Expired {
		t.Fatalf("expected expired=true in bootstrap, got %+v", expBoot)
	}

	expRawReq, _ := http.NewRequest(http.MethodGet, srv.BaseURL+"/raw/locked-access/v/1/index.html", nil)
	expRawReq.Header.Set("X-DevSite-Access-Token", verifyOut.AccessToken)
	expRawResp, err := hc.Do(expRawReq)
	if err != nil {
		t.Fatalf("GET expired /raw/: %v", err)
	}
	_ = expRawResp.Body.Close()
	if expRawResp.StatusCode != http.StatusGone && expRawResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 410/403 on expired /raw/, got %d", expRawResp.StatusCode)
	}
}

func TestE2E_05_RollbackActiveConflictCommentsAuditArchive(t *testing.T) {
	srv := startRemoteServer(t)
	devsiteDir := t.TempDir()
	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}

	protoDir := filepath.Join(t.TempDir(), "lifecycle-demo")
	createSamplePrototype(t, protoDir, "Lifecycle V1")
	if out, errOut, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("publish v1 failed: %v\n%s\n%s", err, out, errOut)
	}

	writeFile(t, filepath.Join(protoDir, "index.html"), []byte("<!doctype html><html><body><h1>Lifecycle V2</h1></body></html>"))
	if out, errOut, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", devsiteDir); err != nil {
		t.Fatalf("publish v2 failed: %v\n%s\n%s", err, out, errOut)
	}

	hc := &http.Client{Timeout: 10 * time.Second}

	// 1. Rollback to v1
	rbResp, rbBody := doAPIJSON(t, hc, http.MethodPost, srv.BaseURL+"/api/v1/projects/lifecycle-demo/versions/1/rollback", srv.AdminToken, nil)
	if rbResp.StatusCode != http.StatusOK {
		t.Fatalf("rollback failed (%d): %s", rbResp.StatusCode, string(rbBody))
	}

	// /s/lifecycle-demo/ shows v1, while /s/lifecycle-demo/v/2/ remains accessible as v2
	latestResp, _ := hc.Get(srv.BaseURL + "/s/lifecycle-demo/")
	latestBody, _ := io.ReadAll(latestResp.Body)
	_ = latestResp.Body.Close()
	if boot := parseViewerBootstrap(t, string(latestBody)); boot.Version != 1 {
		t.Fatalf("expected /s/lifecycle-demo/ active version 1 after rollback, got %d", boot.Version)
	}

	v2ShellResp, _ := hc.Get(srv.BaseURL + "/s/lifecycle-demo/v/2/")
	v2ShellBody, _ := io.ReadAll(v2ShellResp.Body)
	_ = v2ShellResp.Body.Close()
	if boot := parseViewerBootstrap(t, string(v2ShellBody)); boot.Version != 2 {
		t.Fatalf("expected /s/lifecycle-demo/v/2/ to still serve v2, got %d", boot.Version)
	}
	v2RawResp, _ := hc.Get(srv.BaseURL + "/raw/lifecycle-demo/v/2/index.html")
	v2RawBody, _ := io.ReadAll(v2RawResp.Body)
	_ = v2RawResp.Body.Close()
	if v2RawResp.StatusCode != http.StatusOK || !strings.Contains(string(v2RawBody), "Lifecycle V2") {
		t.Fatalf("expected /raw/lifecycle-demo/v/2/index.html to still have Lifecycle V2, got %d %s", v2RawResp.StatusCode, string(v2RawBody))
	}

	// 2. Attempt to delete active v1 -> 409 ERR_VERSION_ACTIVE_CONFLICT
	delResp, delBody := doAPIJSON(t, hc, http.MethodDelete, srv.BaseURL+"/api/v1/projects/lifecycle-demo/versions/1", srv.AdminToken, nil)
	if delResp.StatusCode != http.StatusConflict || !strings.Contains(string(delBody), "ERR_VERSION_ACTIVE_CONFLICT") {
		t.Fatalf("expected 409 ERR_VERSION_ACTIVE_CONFLICT, got %d body=%s", delResp.StatusCode, string(delBody))
	}

	// 3. Comments: POST -> GET -> PATCH resolved -> GET
	ax, ay := 0.35, 0.72
	cPostResp, cPostBody := doAPIJSON(t, hc, http.MethodPost, srv.BaseURL+"/api/v1/projects/lifecycle-demo/comments", srv.AdminToken, map[string]any{
		"version_num": 1,
		"page_path":   "index.html",
		"author_name": "PM Alice",
		"body":        "Button contrast should be stronger",
		"anchor_x":    ax,
		"anchor_y":    ay,
	})
	if cPostResp.StatusCode != http.StatusCreated {
		t.Fatalf("create comment failed (%d): %s", cPostResp.StatusCode, string(cPostBody))
	}
	var createdComment struct {
		ID       string `json:"id"`
		Resolved bool   `json:"resolved"`
	}
	_ = json.Unmarshal(cPostBody, &createdComment)
	if createdComment.ID == "" || createdComment.Resolved {
		t.Fatalf("unexpected created comment: %s", string(cPostBody))
	}

	cGetResp, cGetBody := doAPIJSON(t, hc, http.MethodGet, srv.BaseURL+"/api/v1/projects/lifecycle-demo/comments", srv.AdminToken, nil)
	if cGetResp.StatusCode != http.StatusOK || !strings.Contains(string(cGetBody), "Button contrast should be stronger") {
		t.Fatalf("list comments failed (%d): %s", cGetResp.StatusCode, string(cGetBody))
	}

	cPatchResp, cPatchBody := doAPIJSON(t, hc, http.MethodPatch, srv.BaseURL+"/api/v1/projects/lifecycle-demo/comments/"+createdComment.ID, srv.AdminToken, map[string]any{
		"resolved": true,
	})
	if cPatchResp.StatusCode != http.StatusOK {
		t.Fatalf("resolve comment failed (%d): %s", cPatchResp.StatusCode, string(cPatchBody))
	}
	var updatedComment struct {
		Resolved bool `json:"resolved"`
	}
	_ = json.Unmarshal(cPatchBody, &updatedComment)
	if !updatedComment.Resolved {
		t.Fatalf("expected comment resolved=true, got %s", string(cPatchBody))
	}

	// Trigger project access update & share create so audit log covers publish/rollback/access/share
	updResp, updBody := doAPIJSON(t, hc, http.MethodPatch, srv.BaseURL+"/api/v1/projects/lifecycle-demo", srv.AdminToken, map[string]any{
		"description": "updated for audit",
	})
	if updResp.StatusCode != http.StatusOK {
		t.Fatalf("update project failed (%d): %s", updResp.StatusCode, string(updBody))
	}
	shResp, shBody := doAPIJSON(t, hc, http.MethodPost, srv.BaseURL+"/api/v1/projects/lifecycle-demo/shares", srv.AdminToken, map[string]any{
		"access_mode": "public",
	})
	if shResp.StatusCode != http.StatusCreated {
		t.Fatalf("create share failed (%d): %s", shResp.StatusCode, string(shBody))
	}

	// 4. Verify GET /api/v1/admin/audit-logs recorded publish, rollback, project update, share create
	audResp, audBody := doAPIJSON(t, hc, http.MethodGet, srv.BaseURL+"/api/v1/admin/audit-logs?limit=100", srv.AdminToken, nil)
	if audResp.StatusCode != http.StatusOK {
		t.Fatalf("audit-logs failed (%d): %s", audResp.StatusCode, string(audBody))
	}
	var audOut struct {
		Items []struct {
			Action string `json:"action"`
		} `json:"items"`
	}
	_ = json.Unmarshal(audBody, &audOut)
	seenActions := map[string]bool{}
	for _, it := range audOut.Items {
		seenActions[it.Action] = true
	}
	for _, required := range []string{"version.publish", "project.rollback", "project.update", "share.create"} {
		if !seenActions[required] {
			t.Fatalf("expected audit action %q in audit-logs, got actions=%v", required, seenActions)
		}
	}

	// 5. Upload valid ZIP archive via POST /api/v1/publish/archive -> v3 previewable
	zipData := buildZipBytes(t, map[string][]byte{
		"bundle/index.html": []byte("<!doctype html><html><body><h1>ZIP Archive V3</h1></body></html>"),
		"bundle/note.txt":   []byte("uploaded via archive endpoint"),
	})
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("meta", `{"project_slug":"lifecycle-demo","changelog":"zip upload v3"}`)
	fw, _ := mw.CreateFormFile("file", "proto.zip")
	_, _ = fw.Write(zipData)
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.BaseURL+"/api/v1/publish/archive", &mpBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+srv.AdminToken)
	arcResp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("POST /api/v1/publish/archive failed: %v", err)
	}
	arcBody, _ := io.ReadAll(arcResp.Body)
	_ = arcResp.Body.Close()
	if arcResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on archive publish, got %d body=%s", arcResp.StatusCode, string(arcBody))
	}
	var arcOut struct {
		VersionNum int `json:"version_num"`
	}
	_ = json.Unmarshal(arcBody, &arcOut)
	if arcOut.VersionNum != 3 {
		t.Fatalf("expected archive publish version_num=3, got %d", arcOut.VersionNum)
	}

	v3Resp, _ := hc.Get(srv.BaseURL + "/raw/lifecycle-demo/v/3/index.html")
	v3Body, _ := io.ReadAll(v3Resp.Body)
	_ = v3Resp.Body.Close()
	if v3Resp.StatusCode != http.StatusOK || !strings.Contains(string(v3Body), "ZIP Archive V3") {
		t.Fatalf("expected v3 ZIP content at /raw/, got %d %s", v3Resp.StatusCode, string(v3Body))
	}
}

func TestE2E_06_UnauthGuidanceLocalHotReloadAndRemoteZeroInjection(t *testing.T) {
	// 1. Unauthenticated CLI publish returns clear error without crashing
	emptyDevSiteDir := t.TempDir()
	protoDir := filepath.Join(t.TempDir(), "hot-reload-demo")
	createSamplePrototype(t, protoDir, "Initial Local HTML")

	stdout, stderr, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", emptyDevSiteDir)
	if err == nil {
		t.Fatalf("expected unauthenticated publish to fail, stdout=%s", stdout)
	}
	combined := strings.ToLower(stdout + stderr)
	if strings.Contains(combined, "panic:") || strings.Contains(combined, "runtime error:") {
		t.Fatalf("unauthenticated publish panicked: %s", stdout+stderr)
	}
	if !strings.Contains(combined, "login") && !strings.Contains(combined, "credential") && !strings.Contains(combined, "remote") {
		t.Fatalf("expected clear login/credential guidance, got: %s", stdout+stderr)
	}

	// 2. Start real `devsite.exe local`
	local := startLocalDaemon(t, t.TempDir())
	hc := &http.Client{Timeout: 10 * time.Second}

	// Check Local UI has devsite-mode=local
	adminResp, err := hc.Get(local.BaseURL + "/admin/")
	if err != nil {
		t.Fatalf("GET local /admin/: %v", err)
	}
	adminHTML, _ := io.ReadAll(adminResp.Body)
	_ = adminResp.Body.Close()
	if adminResp.StatusCode != http.StatusOK || !strings.Contains(string(adminHTML), `name="devsite-mode"`) || !strings.Contains(string(adminHTML), `content="local"`) {
		t.Fatalf("expected local /admin/ to return 200 with devsite-mode=local, status=%d", adminResp.StatusCode)
	}

	// Register local prototype directory
	regBody, _ := json.Marshal(map[string]any{"dir_path": protoDir, "watch": true})
	regReq, _ := http.NewRequest(http.MethodPost, local.BaseURL+"/api/v1/local/projects", bytes.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regReq.Header.Set("Origin", local.BaseURL)
	regResp, err := hc.Do(regReq)
	if err != nil {
		t.Fatalf("register local project: %v", err)
	}
	regRaw, _ := io.ReadAll(regResp.Body)
	_ = regResp.Body.Close()
	if regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register local project status=%d body=%s", regResp.StatusCode, string(regRaw))
	}
	var regOut struct {
		ID         string `json:"id"`
		PreviewURL string `json:"preview_url"`
	}
	_ = json.Unmarshal(regRaw, &regOut)
	if regOut.ID == "" || regOut.PreviewURL == "" {
		t.Fatalf("invalid local register response: %s", string(regRaw))
	}

	// Verify local preview HTML contains live-reload script
	prevResp, err := hc.Get(regOut.PreviewURL)
	if err != nil {
		t.Fatalf("GET local preview: %v", err)
	}
	prevBody, _ := io.ReadAll(prevResp.Body)
	_ = prevResp.Body.Close()
	if prevResp.StatusCode != http.StatusOK || !strings.Contains(string(prevBody), "data-devsite-livereload") {
		t.Fatalf("expected local preview HTML to contain live-reload script, status=%d body=%s", prevResp.StatusCode, string(prevBody))
	}

	// 3. Subscribe to /api/v1/local/events SSE and modify index.html -> receive reload event
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, local.BaseURL+"/api/v1/local/events?project_id="+regOut.ID, nil)
	sseClient := &http.Client{}
	sseResp, err := sseClient.Do(sseReq)
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status=%d", sseResp.StatusCode)
	}

	connectedCh := make(chan struct{}, 1)
	reloadCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		var curEvent string
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "event:") {
				curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if curEvent == "connected" {
					select {
					case connectedCh <- struct{}{}:
					default:
					}
				} else if curEvent == "reload" {
					select {
					case reloadCh <- data:
					default:
					}
					return
				}
			}
		}
	}()

	select {
	case <-connectedCh:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for SSE connected event")
	}

	// Modify index.html to trigger fsnotify reload
	updatedHTML := "<!doctype html><html><body><h1>Hot Reloaded HTML</h1></body></html>"
	writeFile(t, filepath.Join(protoDir, "index.html"), []byte(updatedHTML))

	select {
	case reloadData := <-reloadCh:
		if !strings.Contains(reloadData, "index.html") {
			t.Fatalf("expected reload event to reference index.html, got %s", reloadData)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SSE reload event after modifying index.html")
	}

	// 4. Publish the same prototype to remote `devsite.exe serve` and verify ZERO live-reload injection!
	srv := startRemoteServer(t)
	authDevSiteDir := t.TempDir()
	if _, _, err := runCLI(t, "", srv.AdminToken+"\n", "login", "--remote", srv.BaseURL, "--token-stdin", "--devsite-dir", authDevSiteDir); err != nil {
		t.Fatalf("login failed: %v", err)
	}
	if out, errOut, err := runCLI(t, protoDir, "", "publish", protoDir, "--devsite-dir", authDevSiteDir); err != nil {
		t.Fatalf("remote publish failed: %v\n%s\n%s", err, out, errOut)
	}

	remoteRawResp, err := hc.Get(srv.BaseURL + "/raw/hot-reload-demo/v/1/index.html")
	if err != nil {
		t.Fatalf("GET remote /raw/ index.html: %v", err)
	}
	remoteRawBody, _ := io.ReadAll(remoteRawResp.Body)
	_ = remoteRawResp.Body.Close()
	if remoteRawResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on remote /raw/, got %d", remoteRawResp.StatusCode)
	}
	remoteHTML := string(remoteRawBody)
	if remoteHTML != updatedHTML {
		t.Fatalf("remote /raw/ index.html was modified!\nwant: %q\ngot:  %q", updatedHTML, remoteHTML)
	}
	if strings.Contains(remoteHTML, "data-devsite-livereload") || strings.Contains(remoteHTML, "EventSource") || strings.Contains(remoteHTML, "/api/v1/local/events") {
		t.Fatalf("SECURITY VIOLATION: remote /raw/ HTML contains live-reload script injection!")
	}
}
