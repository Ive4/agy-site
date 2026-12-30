package publisher

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/safezip"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func sha256Of(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestDetectPrototype(t *testing.T) {
	t.Run("single_html file", func(t *testing.T) {
		dir := t.TempDir()
		f := filepath.Join(dir, "demo.html")
		writeTestFile(t, f, "<html><body>Hello</body></html>")

		res, err := DetectPrototype(f, nil, "")
		if err != nil {
			t.Fatalf("DetectPrototype: %v", err)
		}
		if res.SourceType != domain.SourceSingleHTML || res.EntryPath != "demo.html" || res.SingleFile == "" {
			t.Fatalf("unexpected detect result: %+v", res)
		}
	})

	t.Run("single_html directory", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "landing.html"), "<html><body>Hi</body></html>")
		writeTestFile(t, filepath.Join(dir, "style.css"), "body{color:red}")

		res, err := DetectPrototype(dir, nil, "")
		if err != nil {
			t.Fatalf("DetectPrototype: %v", err)
		}
		if res.SourceType != domain.SourceSingleHTML || res.EntryPath != "landing.html" {
			t.Fatalf("unexpected detect result: %+v", res)
		}
	})

	t.Run("axure directory", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "start.html"), "<html><body>Axure</body></html>")
		writeTestFile(t, filepath.Join(dir, "data", "document.js"), "var doc={};")

		res, err := DetectPrototype(dir, nil, "")
		if err != nil {
			t.Fatalf("DetectPrototype: %v", err)
		}
		if res.SourceType != domain.SourceAxure || res.EntryPath != "start.html" {
			t.Fatalf("unexpected detect result: %+v", res)
		}
	})

	t.Run("spa_static vite project", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "package.json"), `{"name":"app","devDependencies":{"vite":"^6.0.0"}}`)
		writeTestFile(t, filepath.Join(dir, "dist", "index.html"), "<html><body>SPA</body></html>")

		res, err := DetectPrototype(dir, nil, "")
		if err != nil {
			t.Fatalf("DetectPrototype: %v", err)
		}
		if res.SourceType != domain.SourceSPAStatic || res.EntryPath != "index.html" || filepath.Base(res.RootDir) != "dist" {
			t.Fatalf("unexpected detect result: %+v", res)
		}
	})

	t.Run("static_dir multi html", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "index.html"), "<html><body>Index</body></html>")
		writeTestFile(t, filepath.Join(dir, "about.html"), "<html><body>About</body></html>")

		res, err := DetectPrototype(dir, nil, "")
		if err != nil {
			t.Fatalf("DetectPrototype: %v", err)
		}
		if res.SourceType != domain.SourceStaticDir || res.EntryPath != "index.html" {
			t.Fatalf("unexpected detect result: %+v", res)
		}
	})

	t.Run("no html blocks preflight", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "readme.txt"), "nothing here")

		_, err := DetectPrototype(dir, nil, "")
		if !domain.IsCode(err, domain.ErrPreflightBlocked) {
			t.Fatalf("expected ERR_PREFLIGHT_BLOCKED, got %v", err)
		}
	})

	t.Run("forbidden entry rejected", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "index.html"), "<html></html>")
		_, err := DetectPrototype(dir, nil, ".env")
		if !domain.IsCode(err, domain.ErrForbiddenFile) {
			t.Fatalf("expected ERR_FORBIDDEN_FILE, got %v", err)
		}
	})
}

func TestScannerHardBlacklistAndNegation(t *testing.T) {
	ctx := context.Background()

	// 1. Clean directory with .git/**, node_modules/**, .DS_Store, Thumbs.db, .env.example should succeed.
	t.Run("default ignores and git skipped cleanly", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "index.html"), "<h1>OK</h1>")
		writeTestFile(t, filepath.Join(dir, "assets", "app.js"), "console.log('ok');")
		writeTestFile(t, filepath.Join(dir, ".env.example"), "API_URL=https://example.com")
		writeTestFile(t, filepath.Join(dir, ".git", "config"), "[core]")
		writeTestFile(t, filepath.Join(dir, "node_modules", "pkg", "index.js"), "module.exports={}")
		writeTestFile(t, filepath.Join(dir, ".DS_Store"), "junk")
		writeTestFile(t, filepath.Join(dir, "Thumbs.db"), "junk")
		writeTestFile(t, filepath.Join(dir, "notes", "draft.md"), "ignore me")

		res, err := Scan(ctx, ScanOptions{
			RootDir:        dir,
			IgnorePatterns: []string{"notes/**"},
		})
		if err != nil {
			t.Fatalf("Scan failed: %v", err)
		}
		if len(res.Files) != 3 {
			t.Fatalf("expected 3 files (.env.example, assets/app.js, index.html), got %d: %+v", len(res.Files), res.Files)
		}
		if res.SkippedSensitive < 1 {
			t.Fatalf("expected .git to be counted in SkippedSensitive, got %d", res.SkippedSensitive)
		}
		if res.ManifestSHA256 == "" {
			t.Fatal("expected non-empty ManifestSHA256")
		}
		for _, f := range res.Files {
			if f.RelPath == "index.html" {
				if f.SHA256 != sha256Of("<h1>OK</h1>") {
					t.Fatalf("wrong sha256 for index.html: %s", f.SHA256)
				}
				if !strings.HasPrefix(f.ContentType, "text/html") {
					t.Fatalf("wrong content type for index.html: %s", f.ContentType)
				}
			}
		}
	})

	// 2. Hard-forbidden files MUST hard-block with ERR_FORBIDDEN_FILE even with negation rules like "!.env".
	forbiddenFiles := []string{
		".env",
		".env.production",
		"certs/server.pem",
		"private.key",
		"id_rsa",
		"credentials.json",
		".devsite.local.json",
	}
	for _, rel := range forbiddenFiles {
		t.Run("hard blocks "+rel, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFile(t, filepath.Join(dir, "index.html"), "<h1>OK</h1>")
			writeTestFile(t, filepath.Join(dir, filepath.FromSlash(rel)), "SECRET=1")

			// Without ignore
			_, err := Scan(ctx, ScanOptions{RootDir: dir})
			if !domain.IsCode(err, domain.ErrForbiddenFile) {
				t.Fatalf("expected ERR_FORBIDDEN_FILE for %s, got %v", rel, err)
			}

			// With negation attempt ("!.env" etc.)
			_, err = Scan(ctx, ScanOptions{
				RootDir:        dir,
				IgnorePatterns: []string{rel, "!" + rel},
			})
			if !domain.IsCode(err, domain.ErrForbiddenFile) {
				t.Fatalf("expected ERR_FORBIDDEN_FILE with negation for %s, got %v", rel, err)
			}
		})
	}

	// 3. Attempting to force-include .git via negation must also hard-block.
	t.Run("negation targeting .git hard blocks", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "index.html"), "<h1>OK</h1>")
		writeTestFile(t, filepath.Join(dir, ".git", "config"), "[core]")

		_, err := Scan(ctx, ScanOptions{
			RootDir:        dir,
			IgnorePatterns: []string{"!.git/**"},
		})
		if !domain.IsCode(err, domain.ErrForbiddenFile) {
			t.Fatalf("expected ERR_FORBIDDEN_FILE when negating .git, got %v", err)
		}
	})
}

func TestScannerSymlinkEscape(t *testing.T) {
	ctx := context.Background()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	writeTestFile(t, outsideFile, "top-secret")

	rootDir := t.TempDir()
	writeTestFile(t, filepath.Join(rootDir, "index.html"), "<h1>Hello</h1>")

	linkPath := filepath.Join(rootDir, "escape.txt")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		// On some restricted Windows environments without Developer Mode, os.Symlink may require privilege.
		// Verify our escape detector helper directly and skip OS symlink creation only if privilege is denied.
		t.Logf("os.Symlink unavailable in this environment (%v); verifying escape check directly", err)
		if checkErr := checkSymlinkTargetUnderRoot(rootDir, linkPath); !domain.IsCode(checkErr, domain.ErrSymlinkEscape) {
			t.Fatalf("expected ErrSymlinkEscape, got %v", checkErr)
		}
		return
	}

	_, err := Scan(ctx, ScanOptions{RootDir: rootDir})
	if !domain.IsCode(err, domain.ErrSymlinkEscape) {
		t.Fatalf("expected ERR_SYMLINK_ESCAPE for escaping symlink, got %v", err)
	}

	// Also test dangling symlink pointing outside rootDir.
	_ = os.Remove(linkPath)
	danglingOutside := filepath.Join(outsideDir, "does-not-exist.txt")
	if err := os.Symlink(danglingOutside, linkPath); err == nil {
		_, err = Scan(ctx, ScanOptions{RootDir: rootDir})
		if !domain.IsCode(err, domain.ErrSymlinkEscape) {
			t.Fatalf("expected ERR_SYMLINK_ESCAPE for dangling escape symlink, got %v", err)
		}
	}
}

func TestPreflightChecks(t *testing.T) {
	ctx := context.Background()

	t.Run("absolute paths and hardcoded secret warnings", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "index.html"), `<!doctype html><html><body><script src="/assets/app.js"></script></body></html>`)
		writeTestFile(t, filepath.Join(dir, "assets", "app.js"), `const awsKey = "AKIAIOSFODNN7EXAMPLE"; console.log(awsKey);`)

		scan, err := Scan(ctx, ScanOptions{RootDir: dir})
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}

		res, err := RunPreflight(ctx, scan, PreflightOptions{EntryPath: "index.html"})
		if err != nil {
			t.Fatalf("expected warnings without blocking, got error: %v", err)
		}

		var gotAbs, gotSecret bool
		for _, w := range res.Warnings {
			if w.Code == "WARN_ABS_ASSET_PATH" {
				gotAbs = true
			}
			if w.Code == "WARN_HARDCODED_SECRET" {
				gotSecret = true
				if strings.Contains(w.Message, "AKIAIOSFODNN7EXAMPLE") {
					t.Fatalf("warning message must not echo raw secret: %s", w.Message)
				}
			}
		}
		if !gotAbs || !gotSecret {
			t.Fatalf("expected both WARN_ABS_ASSET_PATH and WARN_HARDCODED_SECRET, got: %+v", res.Warnings)
		}

		// With BlockOnSecrets=true it blocks.
		_, err = RunPreflight(ctx, scan, PreflightOptions{EntryPath: "index.html", BlockOnSecrets: true})
		if !domain.IsCode(err, domain.ErrPreflightBlocked) {
			t.Fatalf("expected ERR_PREFLIGHT_BLOCKED with BlockOnSecrets, got %v", err)
		}
	})

	t.Run("missing entry and size/count limits", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "index.html"), strings.Repeat("a", 200))
		writeTestFile(t, filepath.Join(dir, "a.js"), "1")
		writeTestFile(t, filepath.Join(dir, "b.js"), "2")

		scan, err := Scan(ctx, ScanOptions{RootDir: dir})
		if err != nil {
			t.Fatalf("Scan: %v", err)
		}

		if _, err := RunPreflight(ctx, scan, PreflightOptions{EntryPath: "missing.html"}); !domain.IsCode(err, domain.ErrPreflightBlocked) {
			t.Fatalf("expected ERR_PREFLIGHT_BLOCKED for missing entry, got %v", err)
		}
		if _, err := RunPreflight(ctx, scan, PreflightOptions{EntryPath: "index.html", MaxFileBytes: 100}); !domain.IsCode(err, domain.ErrPayloadTooLarge) {
			t.Fatalf("expected ERR_PAYLOAD_TOO_LARGE for file limit, got %v", err)
		}
		if _, err := RunPreflight(ctx, scan, PreflightOptions{EntryPath: "index.html", MaxTotalBytes: 201}); !domain.IsCode(err, domain.ErrPayloadTooLarge) {
			t.Fatalf("expected ERR_PAYLOAD_TOO_LARGE for total limit, got %v", err)
		}
		if _, err := RunPreflight(ctx, scan, PreflightOptions{EntryPath: "index.html", MaxFiles: 2}); !domain.IsCode(err, domain.ErrFileCountExceeded) {
			t.Fatalf("expected ERR_FILE_COUNT_EXCEEDED for file count limit, got %v", err)
		}
	})
}

func TestClientRetryRedactionAndAllEndpoints(t *testing.T) {
	ctx := context.Background()
	const secretToken = "dsk_0123456789abcdef0123456789abcdef01234567"

	var healthAttempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/healthz" && r.Header.Get("Authorization") != "Bearer "+secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"request_id":"req_1","error":{"code":"ERR_UNAUTHENTICATED","message":"bad token ` + secretToken + `"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/healthz":
			n := healthAttempts.Add(1)
			if n == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"code":"ERR_RATE_LIMITED","message":"slow down","retryable":true}}`))
				return
			}
			if n == 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`service unavailable`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"ok","mode":"serve","version":"0.1.0"}`))

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects":
			_, _ = w.Write([]byte(`{"items":[{"id":"prj_1","slug":"demo","name":"Demo","access_mode":"public"}],"total":1,"limit":20,"offset":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo":
			_, _ = w.Write([]byte(`{"id":"prj_1","slug":"demo","name":"Demo","access_mode":"public","active_share_count":1}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"prj_2","slug":"new-demo","name":"New Demo","access_mode":"public"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/projects/demo":
			_, _ = w.Write([]byte(`{"id":"prj_1","slug":"demo","name":"Updated","access_mode":"password"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/projects/demo":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo/versions":
			_, _ = w.Write([]byte(`{"items":[{"id":"ver_1","version_num":1,"is_active":true}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo/versions/1/files":
			_, _ = w.Write([]byte(`{"version_id":"ver_1","version_num":1,"entry_path":"index.html","files":[{"rel_path":"index.html"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects/demo/versions/1/rollback":
			_, _ = w.Write([]byte(`{"project_slug":"demo","previous_version_num":2,"active_version_num":1,"active_version_id":"ver_1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/projects/demo/versions/2":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo/shares":
			_, _ = w.Write([]byte(`{"items":[{"id":"shr_1","token":"abc123","access_mode":"public"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects/demo/shares":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"shr_2","token":"xyz789","share_url":"https://proto.example.com/l/xyz789","access_mode":"password"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/projects/demo/shares/shr_1":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo/comments":
			_, _ = w.Write([]byte(`{"items":[{"id":"cmt_1","author_name":"Alice","body":"Looks great"}],"total":1}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/projects/demo/comments/cmt_1":
			_, _ = w.Write([]byte(`{"id":"cmt_1","resolved":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	noSleep := func(ctx context.Context, d time.Duration) error { return nil }
	c := NewClient(srv.URL, secretToken, WithRetryPolicy(3, time.Millisecond), WithSleepFunc(noSleep))

	hz, err := c.Healthz(ctx)
	if err != nil || hz.Status != "ok" || healthAttempts.Load() != 3 {
		t.Fatalf("expected Healthz retry to succeed on attempt 3, got hz=%+v err=%v attempts=%d", hz, err, healthAttempts.Load())
	}

	if lp, err := c.ListProjects(ctx, "demo", 20, 0); err != nil || lp.Total != 1 {
		t.Fatalf("ListProjects: %+v %v", lp, err)
	}
	if gp, err := c.GetProject(ctx, "demo"); err != nil || gp.Slug != "demo" {
		t.Fatalf("GetProject: %+v %v", gp, err)
	}
	if cp, err := c.CreateProject(ctx, CreateProjectRequest{Slug: "new-demo", Name: "New Demo"}); err != nil || cp.ID != "prj_2" {
		t.Fatalf("CreateProject: %+v %v", cp, err)
	}
	newName := "Updated"
	if up, err := c.UpdateProject(ctx, "demo", UpdateProjectRequest{Name: &newName}); err != nil || up.Name != "Updated" {
		t.Fatalf("UpdateProject: %+v %v", up, err)
	}
	if err := c.DeleteProject(ctx, "demo"); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if lv, err := c.ListVersions(ctx, "demo"); err != nil || len(lv.Items) != 1 {
		t.Fatalf("ListVersions: %+v %v", lv, err)
	}
	if lvf, err := c.ListVersionFiles(ctx, "demo", 1); err != nil || len(lvf.Files) != 1 {
		t.Fatalf("ListVersionFiles: %+v %v", lvf, err)
	}
	if rb, err := c.RollbackVersion(ctx, "demo", 1); err != nil || rb.ActiveVersionNum != 1 {
		t.Fatalf("RollbackVersion: %+v %v", rb, err)
	}
	if err := c.DeleteVersion(ctx, "demo", 2, true); err != nil {
		t.Fatalf("DeleteVersion: %v", err)
	}
	if ls, err := c.ListShares(ctx, "demo"); err != nil || len(ls.Items) != 1 {
		t.Fatalf("ListShares: %+v %v", ls, err)
	}
	if cs, err := c.CreateShare(ctx, "demo", CreateShareRequest{AccessMode: domain.AccessPassword, Password: "123"}); err != nil || cs.ID != "shr_2" {
		t.Fatalf("CreateShare: %+v %v", cs, err)
	}
	if err := c.RevokeShare(ctx, "demo", "shr_1"); err != nil {
		t.Fatalf("RevokeShare: %v", err)
	}
	if lc, err := c.ListComments(ctx, "demo", ListCommentsQuery{VersionNum: 1}); err != nil || lc.Total != 1 {
		t.Fatalf("ListComments: %+v %v", lc, err)
	}
	if uc, err := c.UpdateComment(ctx, "demo", "cmt_1", true); err != nil || !uc.Resolved {
		t.Fatalf("UpdateComment: %+v %v", uc, err)
	}

	// Verify token redaction in parsed AppError.
	badClient := NewClient(srv.URL, "dsk_wrongtoken", WithRetryPolicy(0, time.Millisecond))
	_, err = badClient.GetProject(ctx, "demo")
	if !domain.IsCode(err, domain.ErrUnauthenticated) {
		t.Fatalf("expected ERR_UNAUTHENTICATED, got %v", err)
	}
	if strings.Contains(err.Error(), secretToken) {
		t.Fatalf("error message leaked secret token: %s", err.Error())
	}
}

func TestUploaderConcurrencyAndRetry(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	for i := 0; i < 8; i++ {
		name := filepath.Join(dir, "file"+string(rune('a'+i))+".txt")
		writeTestFile(t, name, strings.Repeat("content-"+string(rune('a'+i)), 100))
	}
	writeTestFile(t, filepath.Join(dir, "index.html"), "<html><body>main</body></html>")

	scan, err := Scan(ctx, ScanOptions{RootDir: dir})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}

	var (
		mu             sync.Mutex
		attemptsByHash = map[string]int{}
		uploaded       = map[string][]byte{}
		inFlight       atomic.Int32
		maxInFlight    atomic.Int32
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)

		hash := strings.TrimPrefix(r.URL.Path, "/api/v1/blobs/")
		body, _ := io.ReadAll(r.Body)

		mu.Lock()
		attemptsByHash[hash]++
		attempt := attemptsByHash[hash]
		mu.Unlock()

		// Simulate transient 503 on first attempt for every blob to prove seek-and-retry works!
		if attempt == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"ERR_INTERNAL","message":"transient","retryable":true}}`))
			return
		}

		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != hash {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":{"code":"ERR_BLOB_HASH_MISMATCH","message":"hash mismatch","retryable":true}}`))
			return
		}

		mu.Lock()
		uploaded[hash] = body
		mu.Unlock()

		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(UploadBlobResponse{SHA256: hash, SizeBytes: int64(len(body)), Existed: false})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "dsk_test", WithRetryPolicy(3, time.Millisecond), WithSleepFunc(func(ctx context.Context, d time.Duration) error { return nil }))
	missing := make([]string, len(scan.Files))
	for i, f := range scan.Files {
		missing[i] = f.SHA256
	}

	var progressCalls atomic.Int32
	stats, err := UploadMissingBlobs(ctx, client, "ups_123", missing, scan.Files, UploadOptions{
		Concurrency: 4,
		OnProgress: func(p PublishProgress) {
			progressCalls.Add(1)
		},
	})
	if err != nil {
		t.Fatalf("UploadMissingBlobs failed: %v", err)
	}
	if stats.UploadedCount != len(scan.Files) {
		t.Fatalf("expected %d uploaded blobs, got %d", len(scan.Files), stats.UploadedCount)
	}
	if progressCalls.Load() < int32(len(scan.Files)) {
		t.Fatalf("expected progress callbacks, got %d", progressCalls.Load())
	}
	mu.Lock()
	if len(uploaded) != len(scan.Files) {
		t.Fatalf("server received %d blobs, expected %d", len(uploaded), len(scan.Files))
	}
	mu.Unlock()
}

func TestPublisherStateMachineTwoPhaseSessionRecoveryAndArchive(t *testing.T) {
	ctx := context.Background()

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "index.html"), "<!doctype html><html><body><h1>Prototype</h1></body></html>")
	writeTestFile(t, filepath.Join(dir, "styles.css"), "body { font-family: sans-serif; }")

	var (
		mu              sync.Mutex
		blobs           = map[string][]byte{}
		versionSeq      = 0
		expireNextOnce  = false
		archiveReceived []byte
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/publish/plan":
			var req PlanPublishRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			var missing []string
			reused := 0
			var totalBytes int64
			for _, f := range req.Files {
				totalBytes += f.SizeBytes
				if _, ok := blobs[f.SHA256]; ok {
					reused++
				} else {
					missing = append(missing, f.SHA256)
				}
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(PlanPublishResponse{
				UploadSessionID: "ups_test",
				ExpiresAt:       time.Now().Add(30 * time.Minute),
				MissingBlobs:    missing,
				ReusedBlobs:     reused,
				TotalFiles:      len(req.Files),
				TotalBytes:      totalBytes,
			})

		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/blobs/"):
			hash := strings.TrimPrefix(r.URL.Path, "/api/v1/blobs/")
			data, _ := io.ReadAll(r.Body)
			mu.Lock()
			blobs[hash] = data
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(UploadBlobResponse{SHA256: hash, SizeBytes: int64(len(data))})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/publish/commit":
			mu.Lock()
			if expireNextOnce {
				expireNextOnce = false
				mu.Unlock()
				w.WriteHeader(http.StatusGone)
				_, _ = w.Write([]byte(`{"error":{"code":"ERR_PUBLISH_SESSION_EXPIRED","message":"session expired","retryable":true}}`))
				return
			}
			versionSeq++
			vNum := versionSeq
			mu.Unlock()

			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(CommitPublishResponse{
				ProjectID:   "prj_demo",
				ProjectSlug: "demo-app",
				VersionID:   "ver_demo",
				VersionNum:  vNum,
				EntryPath:   "index.html",
				FileCount:   2,
				URLs: PublishURLs{
					Latest:  "https://proto.example.com/s/demo-app/",
					Version: "https://proto.example.com/s/demo-app/v/1/",
					Sandbox: "https://demo-app--v1.preview.example.com/index.html",
				},
				AccessMode: "public",
				CreatedAt:  time.Now().UTC(),
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/publish/archive":
			if err := r.ParseMultipartForm(10 << 20); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			file, _, err := r.FormFile("file")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			data, _ := io.ReadAll(file)
			_ = file.Close()
			mu.Lock()
			archiveReceived = data
			versionSeq++
			vNum := versionSeq
			mu.Unlock()

			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(CommitPublishResponse{
				ProjectID:   "prj_demo",
				ProjectSlug: "demo-app",
				VersionID:   "ver_arch",
				VersionNum:  vNum,
				EntryPath:   "index.html",
				URLs: PublishURLs{
					Latest: "https://proto.example.com/s/demo-app/",
				},
				AccessMode: "public",
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "dsk_secret_token_never_written", WithSleepFunc(func(ctx context.Context, d time.Duration) error { return nil }))
	eng := NewEngine(WithClient(client))

	// 1. First publish: uploads both blobs and writes .devsite.json without token.
	var stages []string
	receipt1, err := eng.Publish(ctx, PublishOptions{
		TargetDir:   dir,
		ProjectSlug: "demo-app",
		AccessMode:  domain.AccessPublic,
		OnProgress: func(p PublishProgress) {
			stages = append(stages, p.Stage)
		},
	})
	if err != nil {
		t.Fatalf("Publish #1 failed: %v", err)
	}
	if receipt1.VersionNum != 1 || receipt1.UploadedBlobs != 2 || receipt1.ReusedBlobs != 0 {
		t.Fatalf("unexpected receipt #1: %+v", receipt1)
	}

	// Verify .devsite.json written with slug and NO secret token.
	rawCfg, err := os.ReadFile(config.WorkspacePath(dir))
	if err != nil {
		t.Fatalf("expected .devsite.json to be written: %v", err)
	}
	if strings.Contains(string(rawCfg), "dsk_secret_token") || strings.Contains(string(rawCfg), "token") {
		t.Fatalf(".devsite.json MUST NOT contain token: %s", string(rawCfg))
	}
	wsCfg, warnings, err := config.LoadWorkspaceConfig(dir)
	if err != nil || len(warnings) > 0 || wsCfg.ProjectSlug != "demo-app" {
		t.Fatalf("unexpected .devsite.json load: cfg=%+v warnings=%v err=%v", wsCfg, warnings, err)
	}

	// 2. Second publish (idempotent dedup): 0 uploads, 2 reused, plus 410 session expiry auto-recovery!
	mu.Lock()
	expireNextOnce = true
	mu.Unlock()
	receipt2, err := eng.Publish(ctx, PublishOptions{
		TargetDir: dir, // picks up projectSlug from .devsite.json
	})
	if err != nil {
		t.Fatalf("Publish #2 with 410 recovery failed: %v", err)
	}
	if receipt2.VersionNum != 2 || receipt2.UploadedBlobs != 0 || receipt2.ReusedBlobs != 2 {
		t.Fatalf("unexpected receipt #2: %+v", receipt2)
	}

	// 3. Archive fallback mode.
	receipt3, err := eng.Publish(ctx, PublishOptions{
		TargetDir:    dir,
		ForceArchive: true,
	})
	if err != nil {
		t.Fatalf("Publish #3 (archive) failed: %v", err)
	}
	if receipt3.VersionNum != 3 {
		t.Fatalf("expected version 3, got %+v", receipt3)
	}

	mu.Lock()
	arch := archiveReceived
	mu.Unlock()
	if len(arch) == 0 {
		t.Fatal("expected ZIP archive bytes on server")
	}
	// Verify the built ZIP archive passes safezip.Extract cleanly!
	zr, err := zip.NewReader(bytes.NewReader(arch), int64(len(arch)))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("invalid zip archive: err=%v files=%d", err, len(zr.File))
	}
	stats, err := safezip.Extract(bytes.NewReader(arch), int64(len(arch)), safezip.DefaultOptions(), nil)
	if err != nil || stats.FileCount != 2 {
		t.Fatalf("safezip.Extract failed on client-built archive: stats=%+v err=%v", stats, err)
	}
}
