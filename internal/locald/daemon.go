package locald

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/version"
)

// PreviewEngine defines the core local prototype preview & hot-reload contract (docs/02 §3.2).
type PreviewEngine interface {
	Register(ctx context.Context, dirPath string) (*LocalProjectView, error)
	Unregister(ctx context.Context, localID string) error
	List(ctx context.Context) ([]LocalProjectView, error)
	DetectPrototype(dirPath string) (sourceType domain.SourceType, entryPath string, err error)
	ServePreview(w http.ResponseWriter, r *http.Request, localID string)
	Subscribe(projectID string) (ch <-chan LocalEvent, cancel func())
}

// Daemon is the local DevSite preview & async publishing daemon (`devsite local`).
type Daemon struct {
	cfg     *config.LocalConfig
	store   store.LocalStore
	pub     publisher.Publisher
	broker  *SSEBroker
	watcher *WatcherManager
	queue   *PublishQueue
	handler http.Handler

	mu        sync.RWMutex
	listener  net.Listener
	server    *http.Server
	addr      string
	baseURL   string
	startedAt time.Time
	lifecycle context.Context
	cancel    context.CancelFunc
	lockOwned bool
	serveDone chan struct{}
}

// DaemonOption customizes Daemon construction.
type DaemonOption func(*Daemon)

// WithPublisher injects a custom Publisher (useful for tests).
func WithPublisher(p publisher.Publisher) DaemonOption {
	return func(d *Daemon) {
		if p != nil {
			d.pub = p
		}
	}
}

// NewDaemon initializes a locald Daemon backed by the provided store.LocalStore.
// Call Start(ctx) or Run(ctx) to bind a loopback port, write locald.lock, and serve requests.
func NewDaemon(cfg *config.LocalConfig, st store.LocalStore, opts ...DaemonOption) (*Daemon, error) {
	if cfg == nil {
		var err error
		cfg, err = config.DefaultLocalConfig()
		if err != nil {
			return nil, err
		}
	}
	if cfg.ListenHost == "" {
		cfg.ListenHost = config.DefaultLocalHost
	}
	if cfg.Port <= 0 {
		cfg.Port = config.DefaultLocalPort
	}
	if cfg.PortRange <= 0 {
		cfg.PortRange = config.DefaultLocalPortRange
	}
	if cfg.DebounceDuration <= 0 {
		cfg.DebounceDuration = defaultDebounceDuration
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = defaultHeartbeatInterval
	}
	if st == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "local store is required")
	}

	d := &Daemon{
		cfg:       cfg,
		store:     st,
		pub:       publisher.NewEngine(publisher.WithDevSiteDir(cfg.DevSiteDir)),
		broker:    NewSSEBroker(cfg.HeartbeatInterval),
		startedAt: time.Now().UTC(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(d)
		}
	}

	wm, err := NewWatcherManager(cfg.DebounceDuration, func(projectID string, changedFiles []string, cssOnly bool) {
		d.broker.Publish(LocalEvent{
			Type:      "reload",
			ProjectID: projectID,
			Payload: map[string]any{
				"project_id":    projectID,
				"changed_files": changedFiles,
				"css_only":      cssOnly,
			},
		})
	})
	if err != nil {
		return nil, fmt.Errorf("init watcher manager: %w", err)
	}
	d.watcher = wm
	d.queue = NewPublishQueue(d.pub, d.store, d.broker)
	d.handler = d.buildHandler()
	return d, nil
}

// Compile-time check that *Daemon implements PreviewEngine.
var _ PreviewEngine = (*Daemon)(nil)

// Handler returns the HTTP handler (including SecurityMiddleware) for testing with httptest.
func (d *Daemon) Handler() http.Handler {
	return d.handler
}

// Addr returns the bound TCP address (e.g. "127.0.0.1:4173").
func (d *Daemon) Addr() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.addr != "" {
		return d.addr
	}
	return d.cfg.ListenAddr()
}

// BaseURL returns the bound base URL (e.g. "http://127.0.0.1:4173").
func (d *Daemon) BaseURL() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.baseURL != "" {
		return d.baseURL
	}
	return "http://" + d.cfg.ListenAddr()
}

// Start binds the loopback TCP listener (with port-conflict fallback), writes ~/.devsite/locald.lock,
// restores watchers for existing local projects, and starts serving HTTP in the background.
func (d *Daemon) Start(ctx context.Context) error {
	ln, err := bindLoopbackWithFallback(d.cfg)
	if err != nil {
		return err
	}

	actualAddr := ln.Addr().String()
	baseURL := "http://" + actualAddr
	startedAt := time.Now().UTC()

	lifeCtx, cancel := context.WithCancel(ctx)

	srv := &http.Server{
		Addr:              actualAddr,
		Handler:           d.handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	d.mu.Lock()
	d.listener = ln
	d.server = srv
	d.addr = actualAddr
	d.baseURL = baseURL
	d.startedAt = startedAt
	d.lifecycle = lifeCtx
	d.cancel = cancel
	d.serveDone = make(chan struct{})
	d.mu.Unlock()

	if d.cfg.DevSiteDir != "" {
		lockInfo := &config.LocalLockInfo{
			PID:       os.Getpid(),
			Addr:      actualAddr,
			BaseURL:   baseURL,
			Version:   version.Version,
			StartedAt: startedAt,
		}
		if err := config.WriteLocalLock(d.cfg.DevSiteDir, lockInfo); err != nil {
			_ = ln.Close()
			cancel()
			return fmt.Errorf("write locald.lock: %w", err)
		}
		d.mu.Lock()
		d.lockOwned = true
		d.mu.Unlock()
	}

	// Restore watchers for previously registered projects.
	if projects, err := d.store.ListLocalProjects(ctx); err == nil {
		for _, p := range projects {
			if p.Watching {
				_ = d.watcher.WatchProject(p.ID, p.DirPath)
			}
		}
	}

	go func() {
		defer close(d.serveDone)
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			// Server terminated unexpectedly; cancel lifecycle context.
			cancel()
		}
	}()

	return nil
}

// Run starts the daemon and blocks until ctx is cancelled, then gracefully shuts down.
func (d *Daemon) Run(ctx context.Context) error {
	if err := d.Start(ctx); err != nil {
		return err
	}
	<-ctx.Done()
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return d.Shutdown(shutCtx)
}

// Shutdown gracefully stops the HTTP server, closes SSE streams, stops file watchers,
// waits for in-flight publish jobs, removes locald.lock, and closes the listener.
func (d *Daemon) Shutdown(ctx context.Context) error {
	d.mu.Lock()
	srv := d.server
	cancel := d.cancel
	lockOwned := d.lockOwned
	myAddr := d.addr
	serveDone := d.serveDone
	d.lockOwned = false
	d.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	// Clean up lock file only if it still points to this daemon instance.
	if lockOwned && d.cfg.DevSiteDir != "" {
		if cur, err := config.ReadLocalLock(d.cfg.DevSiteDir); err == nil {
			if cur.PID == os.Getpid() && cur.Addr == myAddr {
				_ = config.RemoveLocalLock(d.cfg.DevSiteDir)
			}
		} else {
			_ = config.RemoveLocalLock(d.cfg.DevSiteDir)
		}
	}

	// Close SSE broker first so long-lived SSE requests unblock immediately.
	if d.broker != nil {
		d.broker.Close()
	}

	var firstErr error
	if srv != nil {
		if err := srv.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
		if serveDone != nil {
			select {
			case <-serveDone:
			case <-ctx.Done():
			}
		}
	}

	if d.watcher != nil {
		if err := d.watcher.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if d.queue != nil {
		_ = d.queue.Wait(ctx)
	}

	return firstErr
}

// --- PreviewEngine Implementation ---

func (d *Daemon) Register(ctx context.Context, dirPath string) (*LocalProjectView, error) {
	return d.registerWithOptions(ctx, dirPath, "", true)
}

func (d *Daemon) registerWithOptions(ctx context.Context, dirPath, nameOverride string, watch bool) (*LocalProjectView, error) {
	absDir, err := filepath.Abs(strings.TrimSpace(dirPath))
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, "failed to resolve directory path", err)
	}
	absDir = filepath.Clean(absDir)

	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		return nil, domain.NewError(domain.ErrInvalidPath, fmt.Sprintf("directory does not exist: %s", dirPath))
	}

	wsCfg, _, _ := config.LoadWorkspaceConfigOptional(absDir)
	sourceType, entryPath, err := d.DetectPrototype(absDir)
	if err != nil {
		return nil, err
	}

	// Check if already registered to preserve its stable ID and publish metadata.
	now := time.Now().UTC()
	var proj domain.LocalProject
	existing, err := d.store.GetLocalProjectByDir(ctx, absDir)
	if err == nil && existing != nil {
		proj = *existing
	} else {
		proj = domain.LocalProject{
			ID:        idgen.NewID("loc"),
			DirPath:   absDir,
			CreatedAt: now,
		}
	}

	if strings.TrimSpace(nameOverride) != "" {
		proj.Name = strings.TrimSpace(nameOverride)
	} else if proj.Name == "" {
		proj.Name = filepath.Base(absDir)
	}
	if wsCfg != nil && wsCfg.ProjectSlug != "" && proj.ProjectSlug == "" {
		proj.ProjectSlug = wsCfg.ProjectSlug
	}
	proj.EntryPath = entryPath
	proj.SourceType = sourceType
	proj.Watching = watch
	proj.LastOpenedAt = &now

	if err := d.store.UpsertLocalProject(ctx, &proj); err != nil {
		return nil, err
	}

	if watch && d.watcher != nil {
		_ = d.watcher.WatchProject(proj.ID, proj.DirPath)
	} else if !watch && d.watcher != nil {
		d.watcher.UnwatchProject(proj.ID)
	}

	view := d.toProjectView(&proj)
	return &view, nil
}

func (d *Daemon) Unregister(ctx context.Context, localID string) error {
	if d.watcher != nil {
		d.watcher.UnwatchProject(localID)
	}
	return d.store.DeleteLocalProject(ctx, localID)
}

func (d *Daemon) List(ctx context.Context) ([]LocalProjectView, error) {
	projects, err := d.store.ListLocalProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LocalProjectView, len(projects))
	for i := range projects {
		out[i] = d.toProjectView(&projects[i])
	}
	return out, nil
}

func (d *Daemon) DetectPrototype(dirPath string) (domain.SourceType, string, error) {
	wsCfg, _, _ := config.LoadWorkspaceConfigOptional(dirPath)
	res, err := publisher.DetectPrototype(dirPath, wsCfg, "")
	if err != nil {
		return "", "", err
	}
	entry := res.EntryPath
	if res.RootDir != "" && res.RootDir != dirPath {
		if rel, relErr := filepath.Rel(dirPath, filepath.Join(res.RootDir, filepath.FromSlash(res.EntryPath))); relErr == nil {
			entry = filepath.ToSlash(rel)
		}
	}
	return res.SourceType, entry, nil
}

func (d *Daemon) Subscribe(projectID string) (<-chan LocalEvent, func()) {
	return d.broker.Subscribe(projectID, "")
}

func (d *Daemon) toProjectView(p *domain.LocalProject) LocalProjectView {
	return LocalProjectView{
		ID:                   p.ID,
		Name:                 p.Name,
		DirPath:              p.DirPath,
		EntryPath:            p.EntryPath,
		SourceType:           p.SourceType,
		PreviewURL:           fmt.Sprintf("%s/preview/%s/", d.BaseURL(), p.ID),
		ProjectSlug:          p.ProjectSlug,
		LastRemoteURL:        p.LastPublishedURL,
		LastPublishedVersion: p.LastPublishedVersion,
		LastPublishedAt:      p.LastPublishedAt,
		Watching:             p.Watching,
	}
}

func (d *Daemon) baseCtx() context.Context {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.lifecycle != nil {
		return d.lifecycle
	}
	return context.Background()
}

func bindLoopbackWithFallback(cfg *config.LocalConfig) (net.Listener, error) {
	host := cfg.ListenHost
	if host == "" {
		host = config.DefaultLocalHost
	}
	// Never bind 0.0.0.0 unless AllowLAN is explicitly enabled.
	if !cfg.AllowLAN && (host == "0.0.0.0" || host == "::") {
		host = config.DefaultLocalHost
	}

	startPort := cfg.Port
	if startPort <= 0 {
		startPort = config.DefaultLocalPort
	}
	span := cfg.PortRange
	if span <= 0 {
		span = 1
	}

	var lastErr error
	for offset := 0; offset < span; offset++ {
		addr := fmt.Sprintf("%s:%d", host, startPort+offset)
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln, nil
		}
		lastErr = err
	}

	// Final fallback: OS-assigned ephemeral port on the same host.
	ln, err := net.Listen("tcp", fmt.Sprintf("%s:0", host))
	if err == nil {
		return ln, nil
	}
	return nil, fmt.Errorf("failed to bind locald port starting at %s:%d (last error: %v, ephemeral error: %w)", host, startPort, lastErr, err)
}

// DiscoverRunning checks ~/.devsite/locald.lock and probes /api/v1/local/healthz to determine
// whether a healthy locald daemon is already running and can be reused.
func DiscoverRunning(ctx context.Context, devsiteDir string, hc *http.Client) (*config.LocalLockInfo, bool) {
	info, err := config.ReadLocalLock(devsiteDir)
	if err != nil || info == nil || info.BaseURL == "" {
		return nil, false
	}

	if hc == nil {
		hc = &http.Client{Timeout: 1500 * time.Millisecond}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(info.BaseURL, "/")+"/api/v1/local/healthz", nil)
	if err != nil {
		return nil, false
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var payload struct {
		Status string `json:"status"`
		Mode   string `json:"mode"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, false
	}
	if payload.Status != "ok" || payload.Mode != "local" {
		return nil, false
	}
	return info, true
}
