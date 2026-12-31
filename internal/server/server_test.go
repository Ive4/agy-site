package server_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/server"
	"github.com/devsite/devsite/internal/storage/cas"
	"github.com/devsite/devsite/internal/store/sqlite"
)

type testHarness struct {
	srv    *server.Server
	ts     *httptest.Server
	store  *sqlite.ServerStore
	cas    *cas.Storage
	client *http.Client
}

func newTestHarness(t *testing.T, adminPwd string) *testHarness {
	t.Helper()
	dir := t.TempDir()

	st, err := sqlite.OpenServerDB(filepath.Join(dir, "devsite.db"))
	if err != nil {
		t.Fatalf("open server sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bs, err := cas.New(dir, st)
	if err != nil {
		t.Fatalf("init cas: %v", err)
	}

	cfg := *config.DefaultServerConfig()
	cfg.DataDir = dir
	cfg.PublicURL = "http://127.0.0.1:8080"
	cfg.AdminPassword = adminPwd
	cfg.SessionSecret = "test-secret-0123456789abcdef0123456789"
	cfg.CookieSecure = false
	cfg.CookieSecureSet = true

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := server.New(cfg, st, bs, logger)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	return &testHarness{
		srv:    srv,
		ts:     ts,
		store:  st,
		cas:    bs,
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (h *testHarness) doJSON(t *testing.T, method, path string, body any, headers map[string]string, cookies []*http.Cookie) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.ts.URL+path, r)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp, data
}

func (h *testHarness) loginAdmin(t *testing.T, password string) *http.Cookie {
	t.Helper()
	resp, data := h.doJSON(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"password": password}, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin login failed: status=%d body=%s", resp.StatusCode, string(data))
	}
	for _, c := range resp.Cookies() {
		if c.Name == auth.AdminSessionCookieName {
			return c
		}
	}
	t.Fatalf("missing %s cookie in login response", auth.AdminSessionCookieName)
	return nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestServer_AuthTokensCSRFAndAdminUI(t *testing.T) {
	h := newTestHarness(t, "super-secret-admin")

	// 1. Healthz reports ok and WAL mode.
	resp, body := h.doJSON(t, http.MethodGet, "/api/v1/healthz", nil, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d body=%s", resp.StatusCode, string(body))
	}
	var hz struct {
		Status string `json:"status"`
		DB     struct {
			JournalMode string `json:"journal_mode"`
		} `json:"db"`
	}
	_ = json.Unmarshal(body, &hz)
	if hz.Status != "ok" || hz.DB.JournalMode != "wal" {
		t.Fatalf("unexpected healthz: %s", string(body))
	}

	// 2. Root redirects unauthenticated user to /admin/login; Admin SPA serves with mode meta & security headers.
	resp, _ = h.doJSON(t, http.MethodGet, "/", nil, nil, nil)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/admin/login" {
		t.Fatalf("expected 302 -> /admin/login, got %d loc=%q", resp.StatusCode, resp.Header.Get("Location"))
	}

	resp, adminBody := h.doJSON(t, http.MethodGet, "/admin/projects/demo-app", nil, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on Admin SPA route, got %d", resp.StatusCode)
	}
	if !strings.Contains(string(adminBody), `<meta name="devsite-mode" content="server">`) {
		t.Errorf("Admin HTML missing devsite-mode=server meta tag")
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" ||
		resp.Header.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Errorf("Admin security headers missing: XFO=%q XCTO=%q CSP=%q",
			resp.Header.Get("X-Frame-Options"), resp.Header.Get("X-Content-Type-Options"), resp.Header.Get("Content-Security-Policy"))
	}

	// 3. Wrong login returns 401; valid login issues HttpOnly SameSite=Lax host-only cookie.
	resp, _ = h.doJSON(t, http.MethodPost, "/api/v1/auth/login", map[string]string{"password": "wrong"}, nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong admin password, got %d", resp.StatusCode)
	}
	sessionCookie := h.loginAdmin(t, "super-secret-admin")
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Domain != "" {
		t.Fatalf("invalid admin cookie attributes: %+v", sessionCookie)
	}

	// 4. Both /api/v1/auth/me and /api/v1/auth/session report authenticated=true.
	for _, ep := range []string{"/api/v1/auth/me", "/api/v1/auth/session"} {
		resp, body = h.doJSON(t, http.MethodGet, ep, nil, nil, []*http.Cookie{sessionCookie})
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"authenticated":true`) {
			t.Fatalf("%s failed: %d %s", ep, resp.StatusCode, string(body))
		}
	}

	// 5. CSRF defense blocks cross-origin cookie write requests.
	resp, _ = h.doJSON(t, http.MethodPost, "/api/v1/tokens",
		map[string]any{"name": "evil", "scopes": []string{"read"}},
		map[string]string{"Origin": "https://evil.example.com"},
		[]*http.Cookie{sessionCookie},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 CSRF block for cross-origin cookie POST, got %d", resp.StatusCode)
	}

	// 6. Create read-only API token (plaintext returned only once).
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/tokens",
		map[string]any{"name": "CI Reader", "scopes": []string{"read"}, "expires_in": "30d"},
		nil, []*http.Cookie{sessionCookie},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create token failed: %d %s", resp.StatusCode, string(body))
	}
	var tokResp struct {
		ID         string `json:"id"`
		PlainToken string `json:"plain_token"`
	}
	_ = json.Unmarshal(body, &tokResp)
	if !strings.HasPrefix(tokResp.PlainToken, "dsk_") {
		t.Fatalf("expected dsk_ plain_token, got %q", tokResp.PlainToken)
	}

	// List tokens MUST NOT leak plaintext token or hash.
	resp, body = h.doJSON(t, http.MethodGet, "/api/v1/tokens", nil, nil, []*http.Cookie{sessionCookie})
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), tokResp.PlainToken) {
		t.Fatalf("list tokens leaked plain_token or failed: %d", resp.StatusCode)
	}

	// Scope check: read token can GET /projects, cannot POST /projects.
	authHdr := map[string]string{"Authorization": "Bearer " + tokResp.PlainToken}
	resp, _ = h.doJSON(t, http.MethodGet, "/api/v1/projects", nil, authHdr, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read token GET /projects expected 200, got %d", resp.StatusCode)
	}
	resp, _ = h.doJSON(t, http.MethodPost, "/api/v1/projects", map[string]string{"slug": "blocked-proj"}, authHdr, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read token POST /projects expected 403, got %d", resp.StatusCode)
	}

	// Revoke token -> subsequent call returns 401 ERR_TOKEN_REVOKED.
	resp, _ = h.doJSON(t, http.MethodDelete, "/api/v1/tokens/"+tokResp.ID, nil, nil, []*http.Cookie{sessionCookie})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke token expected 204, got %d", resp.StatusCode)
	}
	resp, body = h.doJSON(t, http.MethodGet, "/api/v1/projects", nil, authHdr, nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), domain.ErrTokenRevoked) {
		t.Fatalf("revoked token expected 401 ERR_TOKEN_REVOKED, got %d %s", resp.StatusCode, string(body))
	}

	// Logout revokes admin session.
	resp, _ = h.doJSON(t, http.MethodPost, "/api/v1/auth/logout", nil, nil, []*http.Cookie{sessionCookie})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout expected 204, got %d", resp.StatusCode)
	}
	resp, _ = h.doJSON(t, http.MethodGet, "/api/v1/projects", nil, nil, []*http.Cookie{sessionCookie})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("logged-out session expected 401, got %d", resp.StatusCode)
	}
}

func TestServer_TwoPhasePublishDedupRollbackDeleteAndGC(t *testing.T) {
	h := newTestHarness(t, "admin-pwd")
	cookie := h.loginAdmin(t, "admin-pwd")
	cookies := []*http.Cookie{cookie}

	// 1. Sensitive file .env blocked by /publish/plan with ERR_FORBIDDEN_FILE.
	envBytes := []byte("SECRET=123")
	resp, body := h.doJSON(t, http.MethodPost, "/api/v1/publish/plan", map[string]any{
		"project_slug": "checkout-demo",
		"entry_path":   "index.html",
		"files": []map[string]any{
			{"rel_path": "index.html", "sha256": sha256Hex([]byte("<h1>hi</h1>")), "size_bytes": 11},
			{"rel_path": ".env", "sha256": sha256Hex(envBytes), "size_bytes": len(envBytes)},
		},
	}, nil, cookies)
	if !strings.Contains(string(body), domain.ErrForbiddenFile) {
		t.Fatalf("expected ERR_FORBIDDEN_FILE for .env, got status=%d body=%s", resp.StatusCode, string(body))
	}

	// 2. Illegal path blocked by /publish/plan with ERR_INVALID_PATH.
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/publish/plan", map[string]any{
		"project_slug": "checkout-demo",
		"entry_path":   "index.html",
		"files": []map[string]any{
			{"rel_path": "../secret.html", "sha256": sha256Hex([]byte("x")), "size_bytes": 1},
		},
	}, nil, cookies)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), domain.ErrInvalidPath) {
		t.Fatalf("expected 400 ERR_INVALID_PATH, got %d %s", resp.StatusCode, string(body))
	}

	// 3. Plan v1 with index.html and style.css.
	htmlV1 := []byte("<!doctype html><html><body>v1</body></html>")
	cssCommon := []byte("body { color: #111; }")
	shaHTMLV1 := sha256Hex(htmlV1)
	shaCSS := sha256Hex(cssCommon)

	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/publish/plan", map[string]any{
		"project_slug": "checkout-demo",
		"project_name": "Checkout Demo",
		"entry_path":   "index.html",
		"files": []map[string]any{
			{"rel_path": "index.html", "sha256": shaHTMLV1, "size_bytes": len(htmlV1)},
			{"rel_path": "style.css", "sha256": shaCSS, "size_bytes": len(cssCommon)},
		},
	}, nil, cookies)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plan v1 failed: %d %s", resp.StatusCode, string(body))
	}
	var plan1 struct {
		UploadSessionID string   `json:"upload_session_id"`
		ManifestSHA256  string   `json:"manifest_sha256"`
		MissingBlobs    []string `json:"missing_blobs"`
		ReusedBlobs     int      `json:"reused_blobs"`
	}
	_ = json.Unmarshal(body, &plan1)
	if len(plan1.MissingBlobs) != 2 || plan1.ReusedBlobs != 0 {
		t.Fatalf("unexpected plan1: %+v", plan1)
	}

	// 4. Commit before uploading blobs -> 409 ERR_MISSING_BLOBS_INCOMPLETE.
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/publish/commit", map[string]any{
		"upload_session_id": plan1.UploadSessionID,
	}, nil, cookies)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), domain.ErrMissingBlobsIncomplete) {
		t.Fatalf("expected 409 ERR_MISSING_BLOBS_INCOMPLETE, got %d %s", resp.StatusCode, string(body))
	}

	// 5. Upload blob with mismatched hash -> rejected with ERR_BLOB_HASH_MISMATCH.
	putMismatchReq, _ := http.NewRequest(http.MethodPut, h.ts.URL+"/api/v1/blobs/"+shaHTMLV1, bytes.NewReader([]byte("tampered")))
	putMismatchReq.AddCookie(cookie)
	putMismatchResp, err := h.client.Do(putMismatchReq)
	if err != nil {
		t.Fatalf("put mismatch: %v", err)
	}
	mismatchBody, _ := io.ReadAll(putMismatchResp.Body)
	_ = putMismatchResp.Body.Close()
	if !strings.Contains(string(mismatchBody), domain.ErrBlobHashMismatch) {
		t.Fatalf("expected ERR_BLOB_HASH_MISMATCH, got %d %s", putMismatchResp.StatusCode, string(mismatchBody))
	}

	// 6. Upload both blobs properly.
	uploadBlob := func(sha string, data []byte, ct string) {
		req, _ := http.NewRequest(http.MethodPut, h.ts.URL+"/api/v1/blobs/"+sha, bytes.NewReader(data))
		req.Header.Set("X-Blob-Content-Type", ct)
		req.AddCookie(cookie)
		r, err := h.client.Do(req)
		if err != nil {
			t.Fatalf("put blob: %v", err)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusCreated && r.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(r.Body)
			t.Fatalf("put blob %s failed: %d %s", sha, r.StatusCode, string(b))
		}
	}
	uploadBlob(shaHTMLV1, htmlV1, "text/html; charset=utf-8")
	uploadBlob(shaCSS, cssCommon, "text/css; charset=utf-8")

	// 7. Commit v1 -> 201 Created.
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/publish/commit", map[string]any{
		"upload_session_id": plan1.UploadSessionID,
		"manifest_sha256":   plan1.ManifestSHA256,
		"label":             "v1-initial",
		"changelog":         "Initial version",
	}, nil, cookies)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("commit v1 failed: %d %s", resp.StatusCode, string(body))
	}
	var commit1 struct {
		ProjectID    string `json:"project_id"`
		VersionNum   int    `json:"version_num"`
		Deduplicated bool   `json:"deduplicated"`
	}
	_ = json.Unmarshal(body, &commit1)
	if commit1.VersionNum != 1 || commit1.Deduplicated {
		t.Fatalf("unexpected commit1: %+v", commit1)
	}

	// 8. Re-publish identical manifest -> deduplicated=true, version stays 1!
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/publish/plan", map[string]any{
		"project_slug": "checkout-demo",
		"entry_path":   "index.html",
		"files": []map[string]any{
			{"rel_path": "index.html", "sha256": shaHTMLV1, "size_bytes": len(htmlV1)},
			{"rel_path": "style.css", "sha256": shaCSS, "size_bytes": len(cssCommon)},
		},
	}, nil, cookies)
	var planDup struct {
		UploadSessionID string   `json:"upload_session_id"`
		MissingBlobs    []string `json:"missing_blobs"`
		ReusedBlobs     int      `json:"reused_blobs"`
	}
	_ = json.Unmarshal(body, &planDup)
	if len(planDup.MissingBlobs) != 0 || planDup.ReusedBlobs != 2 {
		t.Fatalf("expected 0 missing / 2 reused on dedup plan, got %+v", planDup)
	}

	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/publish/commit", map[string]any{
		"upload_session_id": planDup.UploadSessionID,
	}, nil, cookies)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dedup commit expected 200, got %d %s", resp.StatusCode, string(body))
	}
	var commitDup struct {
		VersionNum   int  `json:"version_num"`
		Deduplicated bool `json:"deduplicated"`
	}
	_ = json.Unmarshal(body, &commitDup)
	if !commitDup.Deduplicated || commitDup.VersionNum != 1 {
		t.Fatalf("expected deduplicated=true version_num=1, got %+v", commitDup)
	}

	// 9. Incremental v2 (reuses style.css, only uploads new index.html).
	htmlV2 := []byte("<!doctype html><html><body>v2-updated</body></html>")
	shaHTMLV2 := sha256Hex(htmlV2)
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/publish/plan", map[string]any{
		"project_slug": "checkout-demo",
		"entry_path":   "index.html",
		"files": []map[string]any{
			{"rel_path": "index.html", "sha256": shaHTMLV2, "size_bytes": len(htmlV2)},
			{"rel_path": "style.css", "sha256": shaCSS, "size_bytes": len(cssCommon)},
		},
	}, nil, cookies)
	var plan2 struct {
		UploadSessionID string   `json:"upload_session_id"`
		MissingBlobs    []string `json:"missing_blobs"`
		ReusedBlobs     int      `json:"reused_blobs"`
	}
	_ = json.Unmarshal(body, &plan2)
	if len(plan2.MissingBlobs) != 1 || plan2.ReusedBlobs != 1 {
		t.Fatalf("expected 1 missing & 1 reused on v2, got %+v", plan2)
	}
	uploadBlob(shaHTMLV2, htmlV2, "text/html; charset=utf-8")
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/publish/commit", map[string]any{
		"upload_session_id": plan2.UploadSessionID,
		"changelog":         "v2 update",
	}, nil, cookies)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("commit v2 failed: %d %s", resp.StatusCode, string(body))
	}

	// 10. Resolve project by both slug and ID.
	for _, ref := range []string{"checkout-demo", commit1.ProjectID} {
		resp, _ = h.doJSON(t, http.MethodGet, "/api/v1/projects/"+ref, nil, nil, cookies)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /projects/%s expected 200, got %d", ref, resp.StatusCode)
		}
	}

	// 11. GET /api/v1/blobs/{sha} returns strict sandbox headers and downgrades HTML to text/plain.
	resp, body = h.doJSON(t, http.MethodGet, "/api/v1/blobs/"+shaHTMLV2, nil, nil, cookies)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET blob failed: %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" ||
		resp.Header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" ||
		resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("unsafe GET /blobs headers: XCTO=%q CSP=%q CT=%q",
			resp.Header.Get("X-Content-Type-Options"), resp.Header.Get("Content-Security-Policy"), resp.Header.Get("Content-Type"))
	}

	// 12. Deleting active version v2 without force=true -> 409 ERR_VERSION_ACTIVE_CONFLICT.
	resp, body = h.doJSON(t, http.MethodDelete, "/api/v1/projects/checkout-demo/versions/2", nil, nil, cookies)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), domain.ErrVersionActiveConflict) {
		t.Fatalf("expected 409 ERR_VERSION_ACTIVE_CONFLICT, got %d %s", resp.StatusCode, string(body))
	}

	// 13. Rollback to v1 -> 200 OK, and audit log recorded.
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/projects/checkout-demo/versions/1/rollback", nil, nil, cookies)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"active_version_num":1`) {
		t.Fatalf("rollback to v1 failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = h.doJSON(t, http.MethodGet, "/api/v1/admin/audit-logs?target_type=project", nil, nil, cookies)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "project.rollback") {
		t.Fatalf("audit logs missing project.rollback: %d %s", resp.StatusCode, string(body))
	}

	// 14. Force-delete active v1 and then v2, then run GC with grace_seconds=0.
	resp, _ = h.doJSON(t, http.MethodDelete, "/api/v1/projects/checkout-demo/versions/1?force=true", nil, nil, cookies)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("force delete v1 expected 204, got %d", resp.StatusCode)
	}
	resp, _ = h.doJSON(t, http.MethodDelete, "/api/v1/projects/checkout-demo/versions/2?force=true", nil, nil, cookies)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("force delete v2 expected 204, got %d", resp.StatusCode)
	}

	// Backdate unreferenced blobs by 2h so grace_seconds=86400 preserves them while grace_seconds=3600 reclaims them.
	if err := h.store.TouchBlobs(t.Context(), []string{shaHTMLV1, shaHTMLV2, shaCSS}, time.Now().UTC().Add(-2*time.Hour)); err != nil {
		t.Fatalf("touch blobs: %v", err)
	}

	// Default 86400s grace period keeps 2h-old unreferenced blobs safe.
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/admin/gc", map[string]any{
		"dry_run": true,
	}, nil, cookies)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"deleted_blobs":0`) {
		t.Fatalf("default grace GC dry_run should preserve 2h-old blobs: %d %s", resp.StatusCode, string(body))
	}

	// 3600s grace period dry-run reports 3 reclaimable blobs without deleting them.
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/admin/gc", map[string]any{
		"dry_run":       true,
		"grace_seconds": 3600,
	}, nil, cookies)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"deleted_blobs":3`) {
		t.Fatalf("GC dry_run expected 3 candidates, got %d %s", resp.StatusCode, string(body))
	}

	// Real GC run deletes all 3 unreferenced blobs.
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/admin/gc", map[string]any{
		"dry_run":       false,
		"grace_seconds": 3600,
	}, nil, cookies)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GC run failed: %d %s", resp.StatusCode, string(body))
	}
	var gcReport struct {
		DeletedBlobs int `json:"deleted_blobs"`
	}
	_ = json.Unmarshal(body, &gcReport)
	if gcReport.DeletedBlobs < 3 {
		t.Fatalf("expected >= 3 deleted blobs after GC, got %+v (%s)", gcReport, string(body))
	}

	// Verify versions list, files list, and project CRUD (create, patch, search, delete).
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/projects", map[string]any{
		"slug":        "crud-demo",
		"name":        "CRUD Demo",
		"description": "initial desc",
		"access_mode": "public",
		"ttl":         "30d",
	}, nil, cookies)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = h.doJSON(t, http.MethodPatch, "/api/v1/projects/crud-demo", map[string]any{
		"name":        "CRUD Demo Updated",
		"access_mode": "password",
		"password":    "pw123",
	}, nil, cookies)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "CRUD Demo Updated") {
		t.Fatalf("patch project failed: %d %s", resp.StatusCode, string(body))
	}
	resp, body = h.doJSON(t, http.MethodGet, "/api/v1/projects?q=crud-demo", nil, nil, cookies)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "crud-demo") {
		t.Fatalf("search projects failed: %d %s", resp.StatusCode, string(body))
	}
	resp, _ = h.doJSON(t, http.MethodDelete, "/api/v1/projects/crud-demo", nil, nil, cookies)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete project failed: %d", resp.StatusCode)
	}
}

func makeZipBytes(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func (h *testHarness) postArchive(t *testing.T, cookie *http.Cookie, zipBytes []byte, meta map[string]any) (*http.Response, []byte) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	metaBytes, _ := json.Marshal(meta)
	_ = mw.WriteField("meta", string(metaBytes))

	part, err := mw.CreateFormFile("file", "prototype.zip")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = part.Write(zipBytes)
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/v1/publish/archive", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(cookie)
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatalf("post archive: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestServer_ArchivePublishSecurityLimits(t *testing.T) {
	h := newTestHarness(t, "admin-pwd")
	cookie := h.loginAdmin(t, "admin-pwd")

	// 1. Valid ZIP with single wrapper directory strips prefix cleanly.
	validZip := makeZipBytes(t, map[string][]byte{
		"export-v1/index.html": []byte("<h1>From Zip</h1>"),
		"export-v1/app.css":    []byte("h1{color:blue}"),
	})
	resp, body := h.postArchive(t, cookie, validZip, map[string]any{
		"project_slug": "zip-demo",
		"project_name": "Zip Demo",
		"changelog":    "Uploaded via ZIP",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("valid archive publish failed: %d %s", resp.StatusCode, string(body))
	}

	// Verify served cleanly via /raw/zip-demo/v/1/index.html.
	rawResp, rawBody := h.doJSON(t, http.MethodGet, "/raw/zip-demo/v/1/index.html", nil, nil, nil)
	if rawResp.StatusCode != http.StatusOK || string(rawBody) != "<h1>From Zip</h1>" {
		t.Fatalf("expected stripped archive index.html, got %d %q", rawResp.StatusCode, string(rawBody))
	}

	// 2. Zip-Slip attack rejected with ERR_ARCHIVE_UNSAFE.
	slipZip := makeZipBytes(t, map[string][]byte{
		"../../etc/evil.txt": []byte("pwned"),
		"index.html":         []byte("<h1>hi</h1>"),
	})
	resp, body = h.postArchive(t, cookie, slipZip, map[string]any{"project_slug": "slip-demo"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), domain.ErrArchiveUnsafe) {
		t.Fatalf("expected 422 ERR_ARCHIVE_UNSAFE for Zip-Slip, got %d %s", resp.StatusCode, string(body))
	}

	// 3. Forbidden .env inside ZIP rejected with ERR_FORBIDDEN_FILE.
	envZip := makeZipBytes(t, map[string][]byte{
		"index.html": []byte("<h1>hi</h1>"),
		".env":       []byte("API_KEY=secret"),
	})
	resp, body = h.postArchive(t, cookie, envZip, map[string]any{"project_slug": "env-demo"})
	if !strings.Contains(string(body), domain.ErrForbiddenFile) {
		t.Fatalf("expected ERR_FORBIDDEN_FILE for .env in ZIP, got %d %s", resp.StatusCode, string(body))
	}

	// 4. Zip Bomb (highly compressible 12 MiB of zeros -> ratio >> 100:1) rejected with ERR_ARCHIVE_UNSAFE.
	bombZip := makeZipBytes(t, map[string][]byte{
		"index.html": []byte("<h1>hi</h1>"),
		"bomb.txt":   bytes.Repeat([]byte("A"), 12*1024*1024),
	})
	resp, body = h.postArchive(t, cookie, bombZip, map[string]any{"project_slug": "bomb-demo"})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), domain.ErrArchiveUnsafe) {
		t.Fatalf("expected 422 ERR_ARCHIVE_UNSAFE for Zip Bomb, got %d %s", resp.StatusCode, string(body))
	}
}

func TestServer_PasswordVerifyRateLimitSharesAndComments(t *testing.T) {
	h := newTestHarness(t, "admin-pwd")
	cookie := h.loginAdmin(t, "admin-pwd")
	cookies := []*http.Cookie{cookie}

	// Publish a password-protected prototype via ZIP.
	z := makeZipBytes(t, map[string][]byte{
		"index.html": []byte("<h1>Protected</h1>"),
	})
	resp, body := h.postArchive(t, cookie, z, map[string]any{
		"project_slug": "gated-app",
		"access_mode":  "password",
		"password":     "open-sesame",
		"ttl":          "7d",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("publish gated-app failed: %d %s", resp.StatusCode, string(body))
	}
	var pub struct {
		ProjectID string `json:"project_id"`
		VersionID string `json:"version_id"`
	}
	_ = json.Unmarshal(body, &pub)

	// Before verify: /raw/ returns 401 and comments GET returns 401.
	resp, _ = h.doJSON(t, http.MethodGet, "/raw/gated-app/v/1/index.html", nil, nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("locked /raw/ expected 401, got %d", resp.StatusCode)
	}
	resp, _ = h.doJSON(t, http.MethodGet, "/api/v1/projects/gated-app/comments", nil, nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("locked comments GET expected 401, got %d", resp.StatusCode)
	}

	// Trigger rate limit (10 failed attempts from same IP -> 11th returns 429).
	bruteHdr := map[string]string{"X-Forwarded-For": "203.0.113.99"}
	for i := 0; i < 10; i++ {
		r, _ := h.doJSON(t, http.MethodPost, "/api/v1/public/verify", map[string]string{
			"slug":     "gated-app",
			"password": "wrong-password",
		}, bruteHdr, nil)
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, r.StatusCode)
		}
	}
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/public/verify", map[string]string{
		"slug":     "gated-app",
		"password": "open-sesame",
	}, bruteHdr, nil)
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After after 10 failures, got %d retry=%q body=%s",
			resp.StatusCode, resp.Header.Get("Retry-After"), string(body))
	}

	// Valid password from a clean IP unlocks and issues devsite_access_<projectId> cookie + access_token.
	cleanHdr := map[string]string{"X-Forwarded-For": "198.51.100.7"}
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/public/verify", map[string]string{
		"slug":     "gated-app",
		"password": "open-sesame",
	}, cleanHdr, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verify expected 200, got %d %s", resp.StatusCode, string(body))
	}
	var verifyResp struct {
		Verified    bool   `json:"verified"`
		AccessToken string `json:"access_token"`
		ExpiresAt   string `json:"expires_at"`
	}
	_ = json.Unmarshal(body, &verifyResp)
	if !verifyResp.Verified || !strings.HasPrefix(verifyResp.AccessToken, auth.AccessTokenPrefix) {
		t.Fatalf("unexpected verify response: %s", string(body))
	}
	var accessCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == auth.AccessCookieName(pub.ProjectID) {
			accessCookie = c
		}
	}
	if accessCookie == nil || !accessCookie.HttpOnly || accessCookie.SameSite != http.SameSiteLaxMode || accessCookie.Path != "/" {
		t.Fatalf("invalid access cookie: %+v", accessCookie)
	}

	// With access cookie, /raw/ unlocks!
	resp, rawBody := h.doJSON(t, http.MethodGet, "/raw/gated-app/v/1/index.html", nil, nil, []*http.Cookie{accessCookie})
	if resp.StatusCode != http.StatusOK || string(rawBody) != "<h1>Protected</h1>" {
		t.Fatalf("unlocked /raw/ expected 200, got %d", resp.StatusCode)
	}

	// Comments: unauthenticated visitor (only accessCookie) CANNOT post comments -> 401.
	resp, _ = h.doJSON(t, http.MethodPost, "/api/v1/projects/gated-app/comments", map[string]any{
		"author_name": "Anon Visitor",
		"body":        "Should be rejected",
		"page_path":   "index.html",
	}, nil, []*http.Cookie{accessCookie})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated comment post expected 401, got %d", resp.StatusCode)
	}

	// Comments (authenticated Admin): invalid anchor_x rejected; valid comment created & resolved.
	axBad := 1.5
	resp, _ = h.doJSON(t, http.MethodPost, "/api/v1/projects/gated-app/comments", map[string]any{
		"author_name": "Alice",
		"body":        "Out of bounds",
		"anchor_x":    axBad,
	}, nil, cookies)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid anchor_x expected 400, got %d", resp.StatusCode)
	}

	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/projects/gated-app/comments", map[string]any{
		"author_name": "Alice",
		"body":        "Move CTA button higher",
		"page_path":   "index.html",
		"anchor_x":    0.45,
		"anchor_y":    0.62,
	}, nil, cookies)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create comment failed: %d %s", resp.StatusCode, string(body))
	}
	var createdCmt struct {
		ID       string `json:"id"`
		Resolved bool   `json:"resolved"`
	}
	_ = json.Unmarshal(body, &createdCmt)

	// Filter comments by resolved=false.
	resp, body = h.doJSON(t, http.MethodGet, "/api/v1/projects/gated-app/comments?resolved=false", nil, nil, []*http.Cookie{accessCookie})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), createdCmt.ID) {
		t.Fatalf("list unresolved comments failed: %d %s", resp.StatusCode, string(body))
	}

	// Admin resolves comment via PATCH.
	resp, body = h.doJSON(t, http.MethodPatch, "/api/v1/projects/gated-app/comments/"+createdCmt.ID,
		map[string]any{"resolved": true}, nil, cookies)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"resolved":true`) {
		t.Fatalf("patch comment failed: %d %s", resp.StatusCode, string(body))
	}

	// Shares: create share link, access /l/{token}, revoke -> 404.
	resp, body = h.doJSON(t, http.MethodPost, "/api/v1/projects/gated-app/shares", map[string]any{
		"access_mode": "public",
		"ttl":         "24h",
	}, nil, cookies)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create share failed: %d %s", resp.StatusCode, string(body))
	}
	var sh struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	_ = json.Unmarshal(body, &sh)

	resp, _ = h.doJSON(t, http.MethodGet, "/l/"+sh.Token, nil, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /l/%s expected 200, got %d", sh.Token, resp.StatusCode)
	}
	resp, _ = h.doJSON(t, http.MethodDelete, "/api/v1/projects/gated-app/shares/"+sh.ID, nil, nil, cookies)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke share expected 204, got %d", resp.StatusCode)
	}
	resp, _ = h.doJSON(t, http.MethodGet, "/l/"+sh.Token, nil, nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("revoked /l/%s expected 404, got %d", sh.Token, resp.StatusCode)
	}

	// Path traversal on /raw/ through full server middleware stack -> 400 Bad Request (not 301!).
	reqTrav, _ := http.NewRequest(http.MethodGet, h.ts.URL+"/raw/gated-app/v/1/../../etc/passwd", nil)
	respTrav, err := h.client.Do(reqTrav)
	if err != nil {
		t.Fatalf("traversal req: %v", err)
	}
	_ = respTrav.Body.Close()
	if respTrav.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for raw path traversal, got %d", respTrav.StatusCode)
	}
}
