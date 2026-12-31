package viewer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/storage/cas"
	"github.com/devsite/devsite/internal/store/sqlite"
	"github.com/devsite/devsite/internal/viewer"
)

type viewerTestEnv struct {
	store   *sqlite.ServerStore
	cas     *cas.Storage
	access  *auth.AccessSigner
	session *auth.SessionManager
	viewer  *viewer.Viewer
	mux     *http.ServeMux
	cfg     config.ServerConfig
}

func newViewerTestEnv(t *testing.T, previewDomain string) *viewerTestEnv {
	t.Helper()
	dir := t.TempDir()

	st, err := sqlite.OpenServerDB(filepath.Join(dir, "devsite.db"))
	if err != nil {
		t.Fatalf("open server db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bs, err := cas.New(dir, st)
	if err != nil {
		t.Fatalf("init cas: %v", err)
	}

	secret := []byte("0123456789abcdef0123456789abcdef")
	access := auth.NewAccessSigner(secret)
	sessions := auth.NewSessionManager(secret)

	cfg := *config.DefaultServerConfig()
	cfg.DataDir = dir
	cfg.PublicURL = "https://proto.example.com"
	cfg.PreviewDomain = previewDomain
	cfg.Finalize()

	vw, err := viewer.New(cfg, st, bs, access, sessions)
	if err != nil {
		t.Fatalf("viewer.New: %v", err)
	}

	mux := http.NewServeMux()
	vw.RegisterRoutes(mux)

	return &viewerTestEnv{
		store:   st,
		cas:     bs,
		access:  access,
		session: sessions,
		viewer:  vw,
		mux:     mux,
		cfg:     cfg,
	}
}

func (e *viewerTestEnv) seedProjectWithFiles(
	t *testing.T,
	slug string,
	accessMode domain.AccessMode,
	password string,
	expiresAt *time.Time,
	files map[string]string,
) (*domain.Project, *domain.Version) {
	t.Helper()
	ctx := context.Background()

	var pwHash string
	if password != "" {
		var err error
		pwHash, err = auth.HashPassword(password)
		if err != nil {
			t.Fatalf("hash password: %v", err)
		}
	}

	proj := &domain.Project{
		ID:           idgen.NewID("prj"),
		Slug:         slug,
		Name:         "Project " + slug,
		AccessMode:   accessMode,
		PasswordHash: pwHash,
		ExpiresAt:    expiresAt,
	}
	if err := e.store.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}

	verID := idgen.NewID("ver")
	var verFiles []domain.VersionFile
	var manifestEntries []domain.ManifestEntry
	var totalBytes int64

	for relPath, content := range files {
		meta, err := e.cas.Put(ctx, bytes.NewBufferString(content), "", 50*1024*1024)
		if err != nil {
			t.Fatalf("cas put %s: %v", relPath, err)
		}
		ct := mimeutil.DetectContentType(relPath)
		if err := e.store.UpsertBlob(ctx, &domain.Blob{
			SHA256:      meta.SHA256,
			SizeBytes:   meta.SizeBytes,
			ContentType: ct,
			StorageKey:  meta.StorageKey,
		}); err != nil {
			t.Fatalf("upsert blob %s: %v", relPath, err)
		}
		verFiles = append(verFiles, domain.VersionFile{
			VersionID:   verID,
			RelPath:     relPath,
			SHA256:      meta.SHA256,
			SizeBytes:   meta.SizeBytes,
			ContentType: ct,
		})
		manifestEntries = append(manifestEntries, domain.ManifestEntry{
			RelPath:   relPath,
			SHA256:    meta.SHA256,
			SizeBytes: meta.SizeBytes,
		})
		totalBytes += meta.SizeBytes
	}

	manifestSHA, err := domain.ComputeManifestSHA256(manifestEntries)
	if err != nil {
		t.Fatalf("compute manifest: %v", err)
	}

	ver := &domain.Version{
		ID:             verID,
		ProjectID:      proj.ID,
		VersionNum:     1,
		EntryPath:      "index.html",
		FileCount:      len(verFiles),
		TotalBytes:     totalBytes,
		ManifestSHA256: manifestSHA,
		SourceType:     domain.SourceStaticDir,
	}
	if err := e.store.CreateVersionWithFiles(ctx, ver, verFiles); err != nil {
		t.Fatalf("create version: %v", err)
	}
	if err := e.store.SetActiveVersion(ctx, proj.ID, ver.ID); err != nil {
		t.Fatalf("set active version: %v", err)
	}
	proj.ActiveVersionID = &ver.ID
	return proj, ver
}

var metaViewerRe = regexp.MustCompile(`<meta name="devsite-viewer" content="([^"]+)">`)

func extractViewerBootstrap(t *testing.T, body string) viewer.BootstrapConfig {
	t.Helper()
	m := metaViewerRe.FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatalf("missing <meta name=\"devsite-viewer\"> in shell HTML")
	}
	rawJSON := html.UnescapeString(m[1])
	var cfg viewer.BootstrapConfig
	if err := json.Unmarshal([]byte(rawJSON), &cfg); err != nil {
		t.Fatalf("unmarshal bootstrap JSON: %v (raw=%s)", err, rawJSON)
	}
	return cfg
}

func TestViewer_PublicShellAndRawSecurityHeaders(t *testing.T) {
	env := newViewerTestEnv(t, "")
	origHTML := "<!doctype html><html><body><h1>Clean Prototype</h1></body></html>"
	_, _ = env.seedProjectWithFiles(t, "demo-app", domain.AccessPublic, "", nil, map[string]string{
		"index.html":    origHTML,
		"assets/app.js": "console.log('hi');",
	})

	// 1. Viewer shell /s/demo-app/
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "https://proto.example.com/s/demo-app/", nil)
	env.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on shell, got %d", rec.Code)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("shell X-Frame-Options = %q, want DENY", got)
	}
	boot := extractViewerBootstrap(t, rec.Body.String())
	if boot.Slug != "demo-app" || boot.Version != 1 || boot.Locked {
		t.Fatalf("unexpected bootstrap config: %+v", boot)
	}
	if boot.SandboxAttr != viewer.SandboxAttrSingle {
		t.Fatalf("sandboxAttr = %q, want %q", boot.SandboxAttr, viewer.SandboxAttrSingle)
	}
	if strings.Contains(boot.SandboxAttr, "allow-same-origin") {
		t.Fatalf("single-domain sandboxAttr MUST NOT contain allow-same-origin: %q", boot.SandboxAttr)
	}
	if boot.IframeSrc != "/raw/demo-app/v/1/index.html" {
		t.Errorf("iframeSrc = %q, want /raw/demo-app/v/1/index.html", boot.IframeSrc)
	}

	// 2. Raw prototype HTML must be verbatim (no injected scripts!) with strict headers and caching.
	recRaw := httptest.NewRecorder()
	reqRaw := httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/demo-app/v/1/index.html", nil)
	env.mux.ServeHTTP(recRaw, reqRaw)
	if recRaw.Code != http.StatusOK {
		t.Fatalf("expected 200 on /raw/, got %d", recRaw.Code)
	}
	if recRaw.Body.String() != origHTML {
		t.Fatalf("prototype HTML was modified! got %q, want verbatim %q", recRaw.Body.String(), origHTML)
	}
	if strings.Contains(recRaw.Body.String(), "EventSource") || strings.Contains(recRaw.Body.String(), "/api/v1/local/events") {
		t.Fatalf("prototype HTML must never contain hot-reload script")
	}
	if got := recRaw.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := recRaw.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
	csp := recRaw.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "object-src 'none'") || !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Errorf("unexpected CSP header: %q", csp)
	}
	if got := recRaw.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q, want immutable", got)
	}
	etag := recRaw.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag header on /raw/")
	}

	// 3. Conditional ETag returns 304 Not Modified.
	rec304 := httptest.NewRecorder()
	req304 := httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/demo-app/v/1/index.html", nil)
	req304.Header.Set("If-None-Match", etag)
	env.mux.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec304.Code)
	}

	// 4. Exact MIME type on JS asset.
	recJS := httptest.NewRecorder()
	reqJS := httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/demo-app/v/1/assets/app.js", nil)
	env.mux.ServeHTTP(recJS, reqJS)
	if recJS.Code != http.StatusOK {
		t.Fatalf("expected 200 on app.js, got %d", recJS.Code)
	}
	if got := recJS.Header().Get("Content-Type"); got != "application/javascript; charset=utf-8" {
		t.Errorf("JS Content-Type = %q", got)
	}

	// 5. SPA fallback works ONLY for extensionless routes, not missing assets with extensions.
	recSPA := httptest.NewRecorder()
	env.mux.ServeHTTP(recSPA, httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/demo-app/v/1/checkout/step-2", nil))
	if recSPA.Code != http.StatusOK || recSPA.Body.String() != origHTML {
		t.Fatalf("expected SPA fallback 200 with index.html, got %d body=%q", recSPA.Code, recSPA.Body.String())
	}

	recMissing := httptest.NewRecorder()
	env.mux.ServeHTTP(recMissing, httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/demo-app/v/1/assets/missing.js", nil))
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing .js asset, got %d", recMissing.Code)
	}
}

func TestViewer_PathTraversalBlocked(t *testing.T) {
	env := newViewerTestEnv(t, "")
	_, _ = env.seedProjectWithFiles(t, "safe-app", domain.AccessPublic, "", nil, map[string]string{
		"index.html": "<h1>ok</h1>",
	})

	cases := []string{
		"https://proto.example.com/raw/safe-app/v/1/%2e%2e%2fetc%2fpasswd",
		"https://proto.example.com/raw/safe-app/v/1/a%5cb.txt",
		"https://proto.example.com/raw/safe-app/v/1/C:/windows/win.ini",
	}
	for _, rawURL := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, rawURL, nil)
		env.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
			t.Errorf("URL %s: expected 400 or 404, got %d", rawURL, rec.Code)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("URL %s: expected nosniff header, got %q", rawURL, got)
		}
	}
}

func TestViewer_AccessGatePasswordExpiredRevoked(t *testing.T) {
	env := newViewerTestEnv(t, "")
	secretHTML := "<h1>Top Secret Prototype</h1>"
	proj, ver := env.seedProjectWithFiles(t, "secret-app", domain.AccessPassword, "pass123", nil, map[string]string{
		"index.html": secretHTML,
	})

	// 1. Locked project: shell shows locked=true without leaking iframeSrc.
	recShell := httptest.NewRecorder()
	env.mux.ServeHTTP(recShell, httptest.NewRequest(http.MethodGet, "https://proto.example.com/s/secret-app/", nil))
	if recShell.Code != http.StatusOK {
		t.Fatalf("expected 200 for locked shell, got %d", recShell.Code)
	}
	boot := extractViewerBootstrap(t, recShell.Body.String())
	if !boot.Locked || boot.IframeSrc != "" || len(boot.Versions) != 0 {
		t.Fatalf("locked shell leaked data: %+v", boot)
	}

	// 2. Locked /api/v1/public/meta returns locked=true and omits versions/iframe_src.
	recMeta := httptest.NewRecorder()
	env.mux.ServeHTTP(recMeta, httptest.NewRequest(http.MethodGet, "https://proto.example.com/api/v1/public/meta?slug=secret-app", nil))
	if recMeta.Code != http.StatusOK {
		t.Fatalf("expected 200 for locked meta, got %d", recMeta.Code)
	}
	var meta viewer.PublicMetaResponse
	if err := json.Unmarshal(recMeta.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	if !meta.Locked || meta.IframeSrc != "" || len(meta.Versions) != 0 {
		t.Fatalf("locked public meta leaked data: %+v", meta)
	}

	// 3. Locked /raw/ MUST return 401 and never leak prototype HTML (even if Admin cookie is attached!).
	adminTok, adminExp, _ := env.session.Issue("admin", time.Hour)
	recRawBlocked := httptest.NewRecorder()
	reqRawBlocked := httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/secret-app/v/1/index.html", nil)
	reqRawBlocked.AddCookie(auth.BuildAdminSessionCookie(adminTok, adminExp, false))
	env.mux.ServeHTTP(recRawBlocked, reqRawBlocked)
	if recRawBlocked.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on locked /raw/ even with admin cookie, got %d", recRawBlocked.Code)
	}
	if strings.Contains(recRawBlocked.Body.String(), "Top Secret") {
		t.Fatalf("locked /raw/ leaked prototype content!")
	}

	// 4. Unlocked via AccessSigner Cookie -> 200 OK with private Cache-Control.
	accessTok, accessExp, err := env.access.Sign(proj.ID, "", time.Hour, nil)
	if err != nil {
		t.Fatalf("sign access token: %v", err)
	}
	recUnlocked := httptest.NewRecorder()
	reqUnlocked := httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/secret-app/v/1/index.html", nil)
	reqUnlocked.AddCookie(auth.BuildAccessCookie(proj.ID, accessTok, accessExp, false))
	env.mux.ServeHTTP(recUnlocked, reqUnlocked)
	if recUnlocked.Code != http.StatusOK || recUnlocked.Body.String() != secretHTML {
		t.Fatalf("expected 200 unlocked /raw/, got %d", recUnlocked.Code)
	}
	if got := recUnlocked.Header().Get("Cache-Control"); got != "private, max-age=3600" {
		t.Errorf("protected Cache-Control = %q, want private, max-age=3600", got)
	}

	// 5. Unlocked via X-DevSite-Access-Token header -> 200 OK.
	recHdr := httptest.NewRecorder()
	reqHdr := httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/secret-app/v/1/index.html", nil)
	reqHdr.Header.Set(auth.AccessHeaderName, accessTok)
	env.mux.ServeHTTP(recHdr, reqHdr)
	if recHdr.Code != http.StatusOK {
		t.Fatalf("expected 200 via X-DevSite-Access-Token, got %d", recHdr.Code)
	}

	// 6. Expired project returns 410 Gone.
	past := time.Now().UTC().Add(-time.Hour)
	_, _ = env.seedProjectWithFiles(t, "expired-app", domain.AccessPublic, "", &past, map[string]string{
		"index.html": "<h1>expired</h1>",
	})
	recExp := httptest.NewRecorder()
	env.mux.ServeHTTP(recExp, httptest.NewRequest(http.MethodGet, "https://proto.example.com/raw/expired-app/v/1/index.html", nil))
	if recExp.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone for expired project /raw/, got %d", recExp.Code)
	}
	recExpShell := httptest.NewRecorder()
	env.mux.ServeHTTP(recExpShell, httptest.NewRequest(http.MethodGet, "https://proto.example.com/s/expired-app/", nil))
	if recExpShell.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone for expired project shell, got %d", recExpShell.Code)
	}

	// 7. Share links: active public share link works, revoked returns 404, expired returns 410.
	ctx := context.Background()
	activeShare := &domain.ShareLink{
		ID:         idgen.NewID("shr"),
		ProjectID:  proj.ID,
		VersionID:  &ver.ID,
		Token:      "activeShareTok123",
		AccessMode: domain.AccessPublic,
	}
	if err := env.store.CreateShareLink(ctx, activeShare); err != nil {
		t.Fatalf("create active share: %v", err)
	}
	recShare := httptest.NewRecorder()
	env.mux.ServeHTTP(recShare, httptest.NewRequest(http.MethodGet, "https://proto.example.com/l/activeShareTok123", nil))
	if recShare.Code != http.StatusOK {
		t.Fatalf("expected 200 for active share link, got %d", recShare.Code)
	}
	shareBoot := extractViewerBootstrap(t, recShare.Body.String())
	if shareBoot.Locked || !shareBoot.IsShareLink || !strings.Contains(shareBoot.IframeSrc, "share_token=activeShareTok123") {
		t.Fatalf("unexpected share bootstrap: %+v", shareBoot)
	}

	// Revoke share link -> 404.
	if err := env.store.RevokeShareLink(ctx, activeShare.ID, time.Now().UTC()); err != nil {
		t.Fatalf("revoke share: %v", err)
	}
	recRevoked := httptest.NewRecorder()
	env.mux.ServeHTTP(recRevoked, httptest.NewRequest(http.MethodGet, "https://proto.example.com/l/activeShareTok123", nil))
	if recRevoked.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for revoked share link, got %d", recRevoked.Code)
	}

	// Expired share link -> 410.
	expShare := &domain.ShareLink{
		ID:         idgen.NewID("shr"),
		ProjectID:  proj.ID,
		Token:      "expiredShareTok456",
		AccessMode: domain.AccessPublic,
		ExpiresAt:  &past,
	}
	if err := env.store.CreateShareLink(ctx, expShare); err != nil {
		t.Fatalf("create expired share: %v", err)
	}
	recExpShare := httptest.NewRecorder()
	env.mux.ServeHTTP(recExpShare, httptest.NewRequest(http.MethodGet, "https://proto.example.com/l/expiredShareTok456", nil))
	if recExpShare.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone for expired share link, got %d", recExpShare.Code)
	}
}

func TestViewer_SubdomainIsolationMode(t *testing.T) {
	env := newViewerTestEnv(t, "preview.example.com")
	htmlBody := "<h1>Subdomain Prototype</h1>"
	_, _ = env.seedProjectWithFiles(t, "sub-demo", domain.AccessPublic, "", nil, map[string]string{
		"index.html": htmlBody,
	})

	// Shell should advertise subdomain isolation mode and subdomain iframeSrc.
	recShell := httptest.NewRecorder()
	env.mux.ServeHTTP(recShell, httptest.NewRequest(http.MethodGet, "https://proto.example.com/s/sub-demo/", nil))
	if recShell.Code != http.StatusOK {
		t.Fatalf("expected 200 on shell, got %d", recShell.Code)
	}
	boot := extractViewerBootstrap(t, recShell.Body.String())
	if boot.IsolationMode != viewer.IsolationModeSubdomain {
		t.Errorf("isolationMode = %q, want subdomain", boot.IsolationMode)
	}
	if boot.IframeSrc != "https://sub-demo--v1.preview.example.com/index.html" {
		t.Errorf("iframeSrc = %q", boot.IframeSrc)
	}

	// Subdomain request serves asset with frame-ancestors set to main origin.
	recSub := httptest.NewRecorder()
	reqSub := httptest.NewRequest(http.MethodGet, "https://sub-demo--v1.preview.example.com/", nil)
	reqSub.Host = "sub-demo--v1.preview.example.com"
	if !env.viewer.ServeSubdomain(recSub, reqSub) {
		t.Fatalf("expected ServeSubdomain to handle preview host")
	}
	if recSub.Code != http.StatusOK || recSub.Body.String() != htmlBody {
		t.Fatalf("expected 200 with htmlBody on subdomain, got %d body=%q", recSub.Code, recSub.Body.String())
	}
	csp := recSub.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-ancestors https://proto.example.com") {
		t.Errorf("subdomain CSP = %q, expected frame-ancestors https://proto.example.com", csp)
	}

	// Subdomain MUST block /admin/, /api/, and /mcp routes.
	for _, forbidden := range []string{"/admin/", "/api/v1/projects", "/mcp", "/mcp/sse"} {
		recBlock := httptest.NewRecorder()
		reqBlock := httptest.NewRequest(http.MethodGet, "https://sub-demo--v1.preview.example.com"+forbidden, nil)
		reqBlock.Host = "sub-demo--v1.preview.example.com"
		if !env.viewer.ServeSubdomain(recBlock, reqBlock) {
			t.Fatalf("expected ServeSubdomain to intercept %s", forbidden)
		}
		if recBlock.Code != http.StatusNotFound {
			t.Errorf("subdomain %s expected 404, got %d", forbidden, recBlock.Code)
		}
	}
}

func TestViewer_PublicMetaEnrichedAndCanEditSpecs(t *testing.T) {
	env := newViewerTestEnv(t, "")
	ctx := context.Background()

	proj, _ := env.seedProjectWithFiles(t, "meta-v2", domain.AccessPublic, "", nil, map[string]string{
		"index.html":      `<html><head><title>Home</title></head><body><h1>Welcome</h1></body></html>`,
		"app.css":         `:root { --accent: #0ea5e9; }`,
		"README.md":       "# Spec Doc\nDetails.",
		"assets/logo.svg": `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
	})
	proj.DemandStatus = domain.DemandReview
	proj.Folder = "Core"
	proj.Tags = []string{"v2", "web"}
	proj.SpecMarkdown = "# PRD\nEnriched meta test."
	if err := env.store.UpdateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}

	// Anonymous caller: sees enriched read-only metadata, can_edit_specs=false.
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://proto.example.com/api/v1/public/meta?slug=meta-v2", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("public meta status = %d body=%s", rec.Code, rec.Body.String())
	}
	var meta viewer.PublicMetaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.DemandStatus != "review" || meta.Folder != "Core" || len(meta.Tags) != 2 || meta.SpecMarkdown == "" {
		t.Fatalf("missing project collab metadata: %+v", meta)
	}
	if len(meta.Pages) != 1 || len(meta.Docs) != 1 || len(meta.Assets) != 1 || meta.DesignTokens == nil || len(meta.DesignTokens.Variables) == 0 {
		t.Fatalf("missing sitemap/design tokens in public meta: %+v", meta)
	}
	if meta.CanEditSpecs || meta.IsAdmin {
		t.Fatalf("anonymous caller should not have can_edit_specs=true")
	}

	// Admin cookie caller: can_edit_specs=true.
	tok, exp, err := env.session.Issue("admin", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	reqAdmin := httptest.NewRequest(http.MethodGet, "https://proto.example.com/api/v1/public/meta?slug=meta-v2", nil)
	reqAdmin.AddCookie(auth.BuildAdminSessionCookie(tok, exp, false))
	recAdmin := httptest.NewRecorder()
	env.mux.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("admin meta status = %d", recAdmin.Code)
	}
	var adminMeta viewer.PublicMetaResponse
	if err := json.Unmarshal(recAdmin.Body.Bytes(), &adminMeta); err != nil {
		t.Fatal(err)
	}
	if !adminMeta.CanEditSpecs || !adminMeta.IsAdmin {
		t.Fatalf("admin caller expected can_edit_specs=true, got %+v", adminMeta)
	}
}
