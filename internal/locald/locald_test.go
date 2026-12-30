package locald

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/devsite/devsite/internal/store/sqlite"
)

func openTestLocalStore(t *testing.T) *sqlite.LocalStore {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "local.db")
	st, err := sqlite.OpenLocalDB(dbPath)
	if err != nil {
		t.Fatalf("OpenLocalDB: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

type mockPublisher struct {
	mu      sync.Mutex
	delay   time.Duration
	blockCh chan struct{}
	err     error
	calls   int
}

func (m *mockPublisher) Publish(ctx context.Context, opts publisher.PublishOptions) (*publisher.PublishReceipt, error) {
	m.mu.Lock()
	m.calls++
	callNum := m.calls
	blockCh := m.blockCh
	delay := m.delay
	retErr := m.err
	m.mu.Unlock()

	if opts.OnProgress != nil {
		opts.OnProgress(publisher.PublishProgress{
			Stage:     "upload",
			Completed: 1,
			Total:     2,
		})
	}
	if blockCh != nil {
		select {
		case <-blockCh:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if delay > 0 {
		time.Sleep(delay)
	}
	if retErr != nil {
		return nil, retErr
	}
	slug := opts.ProjectSlug
	if slug == "" {
		slug = "demo-proto"
	}
	return &publisher.PublishReceipt{
		ProjectID:      "prj_1",
		ProjectSlug:    slug,
		VersionID:      "ver_1",
		VersionNum:     callNum,
		LatestURL:      "https://proto.example.com/s/" + slug + "/",
		VersionURL:     "https://proto.example.com/s/" + slug + "/v/1/",
		ManifestSHA256: strings.Repeat("a", 64),
		UploadedBlobs:  2,
		TotalBytes:     512,
	}, nil
}

func TestSecurityMiddlewareDNSRebindingAndCSRF(t *testing.T) {
	okHandler := SecurityMiddleware(SecurityOptions{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	// 1. Allowed loopback Hosts (with and without ports).
	for _, host := range []string{"127.0.0.1", "127.0.0.1:4173", "localhost", "localhost:4173", "[::1]", "[::1]:4173"} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4173/api/v1/local/healthz", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		okHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for valid Host %q, got %d", host, rec.Code)
		}
		if rec.Header().Get("Access-Control-Allow-Origin") == "*" {
			t.Fatalf("must never emit wildcard Access-Control-Allow-Origin")
		}
	}

	// 2. DNS Rebinding / illegal Hosts MUST return 403 Forbidden.
	for _, badHost := range []string{"evil.com", "evil.com:4173", "127.0.0.1.evil.com", "localhost.attacker.io:4173", "0.0.0.0:4173", ""} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4173/api/v1/local/projects", nil)
		req.Host = badHost
		rec := httptest.NewRecorder()
		okHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for DNS Rebinding Host %q, got %d", badHost, rec.Code)
		}
	}

	// 3. Unsafe methods with non-loopback or null Origin MUST return 403 Forbidden.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		for _, badOrigin := range []string{"http://evil.com", "https://attacker.example", "null", "http://127.0.0.1.evil.com"} {
			req := httptest.NewRequest(method, "http://127.0.0.1:4173/api/v1/local/publish", nil)
			req.Host = "127.0.0.1:4173"
			req.Header.Set("Origin", badOrigin)
			rec := httptest.NewRecorder()
			okHandler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("expected 403 for %s with Origin %q, got %d", method, badOrigin, rec.Code)
			}
		}

		// Valid loopback Origin allowed.
		req := httptest.NewRequest(method, "http://127.0.0.1:4173/api/v1/local/publish", nil)
		req.Host = "127.0.0.1:4173"
		req.Header.Set("Origin", "http://localhost:4173")
		rec := httptest.NewRecorder()
		okHandler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s with loopback Origin, got %d", method, rec.Code)
		}
	}

	// 4. Sec-Fetch-Site: cross-site on POST blocked.
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4173/api/v1/local/publish", nil)
	req.Host = "127.0.0.1:4173"
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	okHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site POST, got %d", rec.Code)
	}
}

func TestPreviewLiveReloadInjectionAndTraversal(t *testing.T) {
	ctx := context.Background()
	st := openTestLocalStore(t)
	devsiteDir := t.TempDir()

	protoDir := t.TempDir()
	writeFile(t, filepath.Join(protoDir, "index.html"), "<!doctype html><html><body><h1>Live Preview</h1></body></html>")
	writeFile(t, filepath.Join(protoDir, "app.js"), "console.log('plain js');")

	d, err := NewDaemon(&config.LocalConfig{
		ListenHost:        "127.0.0.1",
		Port:              4173,
		DevSiteDir:        devsiteDir,
		DebounceDuration:  50 * time.Millisecond,
		HeartbeatInterval: 2 * time.Second,
	}, st)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Shutdown(context.Background()) }()

	proj, err := d.Register(ctx, protoDir)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	// 1. HTML preview gets live-reload SSE script injected before </body>.
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4173/preview/"+proj.ID+"/", nil)
	req.Host = "127.0.0.1:4173"
	rec := httptest.NewRecorder()
	d.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview HTML status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "data-devsite-livereload") || !strings.Contains(body, "/api/v1/local/events?project_id=") {
		t.Fatalf("expected live-reload script injected into HTML, got: %s", body)
	}
	if !strings.HasSuffix(strings.TrimSpace(body), "</html>") {
		t.Fatalf("expected script injected before </body>, got: %s", body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", rec.Header().Get("Cache-Control"))
	}

	// 2. Non-HTML assets MUST NOT be modified.
	reqJS := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4173/preview/"+proj.ID+"/app.js", nil)
	reqJS.Host = "127.0.0.1:4173"
	recJS := httptest.NewRecorder()
	d.Handler().ServeHTTP(recJS, reqJS)
	if recJS.Code != http.StatusOK || recJS.Body.String() != "console.log('plain js');" {
		t.Fatalf("unexpected JS response: code=%d body=%q", recJS.Code, recJS.Body.String())
	}

	// 3. Directory traversal rejected.
	reqTrav := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4173/preview/"+proj.ID+"/..%2Fsecret.txt", nil)
	reqTrav.Host = "127.0.0.1:4173"
	recTrav := httptest.NewRecorder()
	d.Handler().ServeHTTP(recTrav, reqTrav)
	if recTrav.Code == http.StatusOK {
		t.Fatalf("expected traversal to be blocked, got 200")
	}
}

func TestWatcherDebounceAndSSEStream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	st := openTestLocalStore(t)
	devsiteDir := t.TempDir()
	protoDir := t.TempDir()
	writeFile(t, filepath.Join(protoDir, "index.html"), "<html><body>v1</body></html>")
	writeFile(t, filepath.Join(protoDir, "styles.css"), "body{color:black}")

	d, err := NewDaemon(&config.LocalConfig{
		ListenHost:        "127.0.0.1",
		Port:              0,
		DevSiteDir:        devsiteDir,
		DebounceDuration:  120 * time.Millisecond,
		HeartbeatInterval: 200 * time.Millisecond,
	}, st)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	if err := d.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		_ = d.Shutdown(shutCtx)
	}()

	proj, err := d.Register(ctx, protoDir)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	// Connect to live SSE stream.
	sseCtx, sseCancel := context.WithTimeout(ctx, 5*time.Second)
	defer sseCancel()

	req, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, d.BaseURL()+"/api/v1/local/events?project_id="+proj.ID, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE connect: %v", err)
	}
	defer resp.Body.Close()

	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected SSE Content-Type: %s", resp.Header.Get("Content-Type"))
	}

	eventsCh := make(chan struct {
		event string
		data  string
	}, 16)
	heartbeatCh := make(chan struct{}, 4)

	go func() {
		sc := bufio.NewScanner(resp.Body)
		var curEvent, curData string
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, ": heartbeat") {
				select {
				case heartbeatCh <- struct{}{}:
				default:
				}
				continue
			}
			if strings.HasPrefix(line, "event: ") {
				curEvent = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				curData = strings.TrimPrefix(line, "data: ")
			} else if line == "" && curEvent != "" {
				eventsCh <- struct {
					event string
					data  string
				}{curEvent, curData}
				curEvent, curData = "", ""
			}
		}
	}()

	// Wait for connected handshake.
	select {
	case ev := <-eventsCh:
		if ev.event != "connected" {
			t.Fatalf("expected connected event first, got %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE connected event")
	}

	// Burst of CSS writes within the 120ms debounce window -> merged into reload with css_only=true!
	writeFile(t, filepath.Join(protoDir, "styles.css"), "body{color:red}")
	time.Sleep(25 * time.Millisecond)
	writeFile(t, filepath.Join(protoDir, "styles.css"), "body{color:blue}")
	// Also write an ignored temp file that should NOT flip css_only to false.
	writeFile(t, filepath.Join(protoDir, "editor.tmp"), "temp")

	select {
	case ev := <-eventsCh:
		if ev.event != "reload" {
			t.Fatalf("expected reload event, got %+v", ev)
		}
		var payload struct {
			ProjectID    string   `json:"project_id"`
			ChangedFiles []string `json:"changed_files"`
			CSSOnly      bool     `json:"css_only"`
		}
		if err := json.Unmarshal([]byte(ev.data), &payload); err != nil {
			t.Fatalf("parse reload data: %v", err)
		}
		if payload.ProjectID != proj.ID || !payload.CSSOnly || len(payload.ChangedFiles) != 1 || payload.ChangedFiles[0] != "styles.css" {
			t.Fatalf("unexpected debounced reload payload: %+v", payload)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for debounced reload event")
	}

	// Verify heartbeat arrives.
	select {
	case <-heartbeatCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE heartbeat")
	}

	// Verify slow-consumer non-blocking protection: publishing 100 events to an unread subscriber must not block.
	_, unsub := d.broker.Subscribe(proj.ID, "")
	defer unsub()
	for i := 0; i < 100; i++ {
		d.broker.Publish(LocalEvent{Type: "reload", ProjectID: proj.ID, Payload: map[string]any{"i": i}})
	}
}

func TestPublishQueueMutexAndHistory(t *testing.T) {
	ctx := context.Background()
	st := openTestLocalStore(t)
	devsiteDir := t.TempDir()
	protoDir := t.TempDir()
	writeFile(t, filepath.Join(protoDir, "index.html"), "<html><body>Publish Me</body></html>")

	releaseCh := make(chan struct{})
	mp := &mockPublisher{blockCh: releaseCh}

	d, err := NewDaemon(&config.LocalConfig{
		ListenHost: "127.0.0.1",
		Port:       4173,
		DevSiteDir: devsiteDir,
	}, st, WithPublisher(mp))
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Shutdown(context.Background()) }()

	// Register via HTTP API.
	regBody, _ := json.Marshal(map[string]any{"dir_path": protoDir, "watch": false})
	regReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4173/api/v1/local/projects", bytes.NewReader(regBody))
	regReq.Host = "127.0.0.1:4173"
	regRec := httptest.NewRecorder()
	d.Handler().ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/local/projects failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var proj LocalProjectView
	_ = json.Unmarshal(regRec.Body.Bytes(), &proj)

	// Start async publish #1.
	pubBody, _ := json.Marshal(map[string]any{"local_id": proj.ID, "project_slug": "my-demo"})
	pubReq1 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4173/api/v1/local/publish", bytes.NewReader(pubBody))
	pubReq1.Host = "127.0.0.1:4173"
	pubRec1 := httptest.NewRecorder()
	d.Handler().ServeHTTP(pubRec1, pubReq1)
	if pubRec1.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d %s", pubRec1.Code, pubRec1.Body.String())
	}
	var jobResp struct {
		JobID  string `json:"job_id"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(pubRec1.Body.Bytes(), &jobResp)
	if jobResp.JobID == "" {
		t.Fatalf("expected non-empty job_id")
	}

	// Concurrent publish #2 on same project MUST fail with 409 ERR_LOCAL_PUBLISH_BUSY.
	pubReq2 := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:4173/api/v1/local/publish", bytes.NewReader(pubBody))
	pubReq2.Host = "127.0.0.1:4173"
	pubRec2 := httptest.NewRecorder()
	d.Handler().ServeHTTP(pubRec2, pubReq2)
	if pubRec2.Code != http.StatusConflict || !strings.Contains(pubRec2.Body.String(), domain.ErrLocalPublishBusy) {
		t.Fatalf("expected 409 ERR_LOCAL_PUBLISH_BUSY, got %d %s", pubRec2.Code, pubRec2.Body.String())
	}

	// Unblock publish #1 and poll job status until succeeded.
	close(releaseCh)
	deadline := time.Now().Add(3 * time.Second)
	var finalJob PublishJob
	for time.Now().Before(deadline) {
		jobReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:4173/api/v1/local/jobs/"+jobResp.JobID, nil)
		jobReq.Host = "127.0.0.1:4173"
		jobRec := httptest.NewRecorder()
		d.Handler().ServeHTTP(jobRec, jobReq)
		_ = json.Unmarshal(jobRec.Body.Bytes(), &finalJob)
		if finalJob.Status == JobStatusSucceeded || finalJob.Status == JobStatusFailed {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if finalJob.Status != JobStatusSucceeded || finalJob.Receipt == nil || finalJob.Receipt.ProjectSlug != "my-demo" {
		t.Fatalf("expected succeeded publish job, got %+v", finalJob)
	}

	// Verify local_publish_history written to SQLite LocalStore.
	history, err := st.ListLocalPublishHistory(ctx, proj.ID, 10)
	if err != nil || len(history) != 1 || history[0].Status != JobStatusSucceeded || history[0].ProjectSlug != "my-demo" {
		t.Fatalf("unexpected local_publish_history: %+v err=%v", history, err)
	}

	// Test DELETE /api/v1/local/projects/{id}.
	delReq := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:4173/api/v1/local/projects/"+proj.ID, nil)
	delReq.Host = "127.0.0.1:4173"
	delRec := httptest.NewRecorder()
	d.Handler().ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content on delete, got %d", delRec.Code)
	}
}

func TestDaemonPortFallbackLockDiscoveryAndAdminUI(t *testing.T) {
	ctx := context.Background()
	st := openTestLocalStore(t)
	devsiteDir := t.TempDir()

	// Occupy a random loopback port to force port fallback.
	occupier, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen occupier: %v", err)
	}
	defer occupier.Close()
	occupiedPort := occupier.Addr().(*net.TCPAddr).Port

	d, err := NewDaemon(&config.LocalConfig{
		ListenHost: "127.0.0.1",
		Port:       occupiedPort,
		PortRange:  5,
		DevSiteDir: devsiteDir,
	}, st)
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	if err := d.Start(ctx); err != nil {
		t.Fatalf("Daemon.Start: %v", err)
	}

	// Verify fallback picked a different port on 127.0.0.1.
	if d.Addr() == occupier.Addr().String() {
		t.Fatalf("expected port fallback away from occupied port %d", occupiedPort)
	}
	if !strings.HasPrefix(d.Addr(), "127.0.0.1:") {
		t.Fatalf("expected strict 127.0.0.1 binding, got %s", d.Addr())
	}

	// Verify DiscoverRunning detects the live daemon via locald.lock + /api/v1/local/healthz.
	lockInfo, alive := DiscoverRunning(ctx, devsiteDir, nil)
	if !alive || lockInfo == nil || lockInfo.BaseURL != d.BaseURL() || lockInfo.PID != os.Getpid() {
		t.Fatalf("DiscoverRunning failed: alive=%v info=%+v", alive, lockInfo)
	}

	// Verify `/` and `/admin/` serve web.AdminDistFS() with `<meta name="devsite-mode" content="local" />`.
	for _, route := range []string{"/", "/admin/"} {
		resp, err := http.Get(d.BaseURL() + route)
		if err != nil {
			t.Fatalf("GET %s: %v", route, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", route, resp.StatusCode)
		}
		if !strings.Contains(string(raw), `<meta name="devsite-mode" content="local"`) {
			t.Fatalf("expected devsite-mode=local meta tag on %s", route)
		}
	}

	// Graceful shutdown cleans up locald.lock.
	shutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := d.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, err := os.Stat(config.LocalLockPath(devsiteDir)); !os.IsNotExist(err) {
		t.Fatalf("expected locald.lock to be removed after shutdown, err=%v", err)
	}
	if _, alive := DiscoverRunning(ctx, devsiteDir, nil); alive {
		t.Fatalf("expected DiscoverRunning=false after shutdown")
	}
}
