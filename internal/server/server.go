package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/redact"
	"github.com/devsite/devsite/internal/storage"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/viewer"
	"github.com/devsite/devsite/internal/webhook"
	"github.com/devsite/devsite/web"
)

// Server hosts DevSite's remote HTTP API (/api/v1/), Admin UI (/admin/),
// Visitor Preview Shell (/s/, /l/), and sandboxed prototype delivery (/raw/ and preview subdomains).
// It strictly NEVER imports internal/locald and NEVER injects scripts into prototype HTML.
type Server struct {
	cfg               config.ServerConfig
	store             store.Store
	blobs             storage.BlobStorage
	logger            *slog.Logger
	sessions          *auth.SessionManager
	access            *auth.AccessSigner
	viewer            *viewer.Viewer
	webhooks          *webhook.Dispatcher
	adminFS           fs.FS
	adminHTML         []byte
	adminPasswordHash string

	loginLimiter   *rateLimiter
	verifyLimiter  *rateLimiter
	commentLimiter *rateLimiter

	startedAt  time.Time
	nowFunc    func() time.Time
	handler    http.Handler
	httpServer *http.Server
}

// New constructs and wires a ready-to-serve DevSite remote HTTP Server.
func New(cfg config.ServerConfig, st store.Store, bs storage.BlobStorage, logger *slog.Logger) (*Server, error) {
	if st == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "server requires non-nil store")
	}
	if bs == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "server requires non-nil blob storage")
	}

	applyConfigDefaults(&cfg)
	cfg.Finalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	if logger == nil {
		logger = slog.Default()
	}
	logger = slog.New(redact.NewHandler(logger.Handler()))

	secret := []byte(strings.TrimSpace(cfg.SessionSecret))
	if len(secret) == 0 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, fmt.Errorf("generate session secret: %w", err)
		}
	}

	adminHash := strings.TrimSpace(cfg.AdminPasswordHash)
	if adminHash == "" && cfg.AdminPassword != "" {
		h, err := auth.HashPassword(cfg.AdminPassword)
		if err != nil {
			return nil, fmt.Errorf("hash admin password: %w", err)
		}
		adminHash = h
	}

	sessions := auth.NewSessionManager(secret)
	access := auth.NewAccessSigner(secret)

	vw, err := viewer.New(cfg, st, bs, access, sessions)
	if err != nil {
		return nil, fmt.Errorf("initialize viewer: %w", err)
	}

	adminFS, err := web.AdminDistFS()
	if err != nil {
		return nil, fmt.Errorf("load embedded admin dist fs: %w", err)
	}
	rawAdminHTML, err := fs.ReadFile(adminFS, "index.html")
	if err != nil {
		return nil, fmt.Errorf("read embedded admin index.html: %w", err)
	}
	adminHTML := injectAdminModeMeta(rawAdminHTML, "server")

	s := &Server{
		cfg:               cfg,
		store:             st,
		blobs:             bs,
		logger:            logger,
		sessions:          sessions,
		access:            access,
		viewer:            vw,
		webhooks:          webhook.NewDispatcher(st, webhook.WithLogger(logger)),
		adminFS:           adminFS,
		adminHTML:         adminHTML,
		adminPasswordHash: adminHash,
		loginLimiter:      newRateLimiter(10, time.Minute),
		verifyLimiter:     newRateLimiter(10, time.Minute),
		commentLimiter:    newRateLimiter(30, time.Minute),
		startedAt:         time.Now().UTC(),
		nowFunc:           func() time.Time { return time.Now().UTC() },
	}

	s.handler = s.buildHandler()
	return s, nil
}

func applyConfigDefaults(cfg *config.ServerConfig) {
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		cfg.ListenAddr = config.DefaultServerListenAddr
	}
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = config.DefaultServerDataDir
	}
	if strings.TrimSpace(cfg.PublicURL) == "" {
		cfg.PublicURL = config.DefaultServerPublicURL
	}
	if cfg.GCGracePeriod == 0 {
		cfg.GCGracePeriod = config.DefaultGCGracePeriod
	}
	if cfg.MaxFileBytes == 0 {
		cfg.MaxFileBytes = config.DefaultMaxFileBytes
	}
	if cfg.MaxVersionBytes == 0 {
		cfg.MaxVersionBytes = config.DefaultMaxVersionBytes
	}
	if cfg.MaxArchiveBytes == 0 {
		cfg.MaxArchiveBytes = config.DefaultMaxArchiveBytes
	}
	if cfg.MaxFiles == 0 {
		cfg.MaxFiles = config.DefaultMaxFiles
	}
	if cfg.UploadSessionTTL == 0 {
		cfg.UploadSessionTTL = config.DefaultUploadSessionTTL
	}
	if cfg.SessionTTL == 0 {
		cfg.SessionTTL = config.DefaultSessionTTL
	}
	if cfg.AccessTokenTTL == 0 {
		cfg.AccessTokenTTL = config.DefaultAccessTokenTTL
	}
}

// Handler returns the root http.Handler suitable for http.Server or httptest.NewServer.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// Close releases background resources owned by the Server (e.g., async webhook workers).
func (s *Server) Close() {
	if s.webhooks != nil {
		s.webhooks.Close()
	}
}

// ListenAndServe starts the HTTP server on cfg.ListenAddr and shuts down gracefully when ctx is cancelled.
// When cfg.ListenAddr uses host "localhost", it binds both 127.0.0.1 and [::1] (best-effort) so
// Windows/browser clients resolving localhost to IPv6 loopback connect reliably.
func (s *Server) ListenAndServe(ctx context.Context) error {
	listeners, err := openListeners(s.cfg.ListenAddr)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	s.httpServer = srv

	errCh := make(chan error, len(listeners))
	for _, ln := range listeners {
		l := ln
		go func() {
			s.logger.Info("devsite server listening",
				slog.String("addr", l.Addr().String()),
				slog.String("public_url", s.cfg.PublicURL),
				slog.String("sandbox_mode", s.cfg.SandboxMode()),
				slog.Bool("allow_frame_embed", s.cfg.AllowFrameEmbed),
			)
			if serveErr := srv.Serve(l); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				errCh <- serveErr
				return
			}
			errCh <- nil
		}()
	}

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			s.Close()
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		var firstErr error
		for range listeners {
			if e := <-errCh; e != nil && firstErr == nil {
				firstErr = e
			}
		}
		s.Close()
		return firstErr
	case err := <-errCh:
		s.Close()
		return err
	}
}

func openListeners(listenAddr string) ([]net.Listener, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listenAddr))
	if err == nil && strings.EqualFold(host, "localhost") {
		var listeners []net.Listener
		ln4, err4 := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
		if err4 == nil {
			listeners = append(listeners, ln4)
		}
		ln6, err6 := net.Listen("tcp6", net.JoinHostPort("::1", port))
		if err6 == nil {
			listeners = append(listeners, ln6)
		}
		if len(listeners) > 0 {
			return listeners, nil
		}
		if err4 != nil {
			return nil, fmt.Errorf("listen %s: %w", listenAddr, err4)
		}
		return nil, fmt.Errorf("listen %s: %w", listenAddr, err6)
	}

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", listenAddr, err)
	}
	return []net.Listener{ln}, nil
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()

	// Auth & API Tokens
	mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("GET /api/v1/auth/session", s.handleAuthSession)
	mux.HandleFunc("GET /api/v1/auth/me", s.handleAuthSession)

	mux.Handle("GET /api/v1/tokens", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleListTokens)))
	mux.Handle("POST /api/v1/tokens", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleCreateToken)))
	mux.Handle("DELETE /api/v1/tokens/{id}", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleRevokeToken)))

	// Projects CRUD
	mux.Handle("GET /api/v1/projects", s.requireAuth(domain.ScopeRead)(http.HandlerFunc(s.handleListProjects)))
	mux.Handle("POST /api/v1/projects", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handleCreateProject)))
	mux.Handle("GET /api/v1/projects/{ref}", s.requireAuth(domain.ScopeRead)(http.HandlerFunc(s.handleGetProject)))
	mux.Handle("PATCH /api/v1/projects/{ref}", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handleUpdateProject)))
	mux.Handle("DELETE /api/v1/projects/{ref}", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleDeleteProject)))

	// Two-phase CAS Publish & Single-file ZIP Archive Publish
	mux.Handle("POST /api/v1/publish/plan", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handlePublishPlan)))
	mux.Handle("PUT /api/v1/blobs/{sha256}", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handleUploadBlob)))
	mux.Handle("POST /api/v1/publish/commit", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handlePublishCommit)))
	mux.Handle("POST /api/v1/publish/archive", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handlePublishArchive)))

	// Versions & Read-only Blob inspection
	mux.Handle("GET /api/v1/projects/{ref}/versions", s.requireAuth(domain.ScopeRead)(http.HandlerFunc(s.handleListVersions)))
	mux.Handle("GET /api/v1/projects/{ref}/versions/{num}", s.requireAuth(domain.ScopeRead)(http.HandlerFunc(s.handleGetVersion)))
	mux.Handle("GET /api/v1/projects/{ref}/versions/{num}/files", s.requireAuth(domain.ScopeRead)(http.HandlerFunc(s.handleListVersionFiles)))
	mux.Handle("POST /api/v1/projects/{ref}/versions/{num}/rollback", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handleRollbackVersion)))
	mux.Handle("DELETE /api/v1/projects/{ref}/versions/{num}", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleDeleteVersion)))
	mux.Handle("GET /api/v1/blobs/{sha256}", s.requireAuth(domain.ScopeRead)(http.HandlerFunc(s.handleGetBlob)))
	mux.Handle("HEAD /api/v1/blobs/{sha256}", s.requireAuth(domain.ScopeRead)(http.HandlerFunc(s.handleGetBlob)))

	// Share Links & Public Password Verification
	mux.Handle("GET /api/v1/projects/{ref}/shares", s.requireAuth(domain.ScopeRead)(http.HandlerFunc(s.handleListShares)))
	mux.Handle("POST /api/v1/projects/{ref}/shares", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handleCreateShare)))
	mux.Handle("DELETE /api/v1/projects/{ref}/shares/{id}", s.requireAuth(domain.ScopePublish)(http.HandlerFunc(s.handleRevokeShare)))
	mux.HandleFunc("POST /api/v1/public/verify", s.handlePublicVerify)

	// Comments (read supports Viewer access or Admin/API Token; all writes require authentication)
	mux.HandleFunc("GET /api/v1/projects/{ref}/comments", s.handleListComments)
	mux.Handle("POST /api/v1/projects/{ref}/comments", s.requireAuth(domain.ScopeComment, domain.ScopePublish, domain.ScopeAdmin)(http.HandlerFunc(s.handleCreateComment)))
	mux.Handle("PATCH /api/v1/projects/{ref}/comments/{id}", s.requireAuth(domain.ScopeComment, domain.ScopePublish)(http.HandlerFunc(s.handleUpdateComment)))
	mux.Handle("DELETE /api/v1/projects/{ref}/comments/{id}", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleDeleteComment)))

	// Pages, Page Specs, Inspection, Diff, Spec Brief & Assets ZIP
	mux.HandleFunc("GET /api/v1/projects/{ref}/pages", s.handleGetPages)
	mux.Handle("PUT /api/v1/projects/{ref}/pages/spec", s.requireAuth(domain.ScopePublish, domain.ScopeAdmin)(http.HandlerFunc(s.handleUpsertPageSpec)))
	mux.HandleFunc("GET /api/v1/projects/{ref}/page-inspect", s.handleInspectPage)
	mux.HandleFunc("GET /api/v1/projects/{ref}/file", s.handleReadTextFile)
	mux.HandleFunc("GET /api/v1/projects/{ref}/spec-brief", s.handleSpecBrief)
	mux.HandleFunc("GET /api/v1/projects/{ref}/diff", s.handleDiffVersions)
	mux.HandleFunc("GET /api/v1/projects/{ref}/assets.zip", s.handleAssetsZip)

	// Webhooks (Admin only)
	mux.Handle("GET /api/v1/webhooks", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleListWebhooks)))
	mux.Handle("POST /api/v1/webhooks", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleCreateWebhook)))
	mux.Handle("PATCH /api/v1/webhooks/{id}", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleUpdateWebhook)))
	mux.Handle("DELETE /api/v1/webhooks/{id}", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleDeleteWebhook)))
	mux.Handle("POST /api/v1/webhooks/{id}/test", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleTestWebhook)))

	// Remote Streamable HTTP MCP endpoint (not exposed on preview subdomains)
	mux.HandleFunc("POST /mcp", s.handleMCPHTTP)
	mux.HandleFunc("GET /mcp", s.handleMCPHTTPGet)

	// System Health, GC & Audit Logs
	mux.HandleFunc("GET /api/v1/healthz", s.handleHealthz)
	mux.Handle("POST /api/v1/admin/gc", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleAdminGC)))
	mux.Handle("GET /api/v1/admin/audit-logs", s.requireAuth(domain.ScopeAdmin)(http.HandlerFunc(s.handleAdminAuditLogs)))

	// Visitor Preview Shell (/s/, /l/), Sandboxed Raw Assets (/raw/), and /api/v1/public/meta
	s.viewer.RegisterRoutes(mux)

	// Admin UI (/ and /admin/*)
	s.registerAdminRoutes(mux)

	// Middleware stack (outermost first):
	// Recover -> RequestID -> Logging -> RawTraversalGuard -> SubdomainDispatch -> ServeMux
	var h http.Handler = mux
	h = s.subdomainMiddleware(h)
	h = s.rawTraversalGuardMiddleware(h)
	h = s.loggingMiddleware(h)
	h = s.requestIDMiddleware(h)
	h = s.recoverMiddleware(h)
	return h
}
