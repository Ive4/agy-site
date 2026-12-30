package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/viewer"
)

type ctxKey int

const (
	ctxKeyRequestID ctxKey = iota + 1
	ctxKeyPrincipal
)

// principal represents the authenticated caller attached to request context.
type principal struct {
	Kind           string // "admin_session" | "api_token"
	Actor          string // e.g., "admin:session" or "token:dsk_a1b2c3"
	TokenID        string
	Scopes         []domain.TokenScope
	IsAdminSession bool
}

func requestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID).(string); ok {
		return v
	}
	return ""
}

func principalFromContext(ctx context.Context) *principal {
	if v, ok := ctx.Value(ctxKeyPrincipal).(*principal); ok {
		return v
	}
	return nil
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Error("http handler panic recovered",
					slog.String("request_id", requestIDFromContext(r.Context())),
					slog.String("method", r.Method),
					slog.String("path", r.URL.Path),
					slog.Any("panic", rec),
					slog.String("stack", string(debug.Stack())),
				)
				writeError(w, r, domain.NewError(domain.ErrInternal, "internal server error"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := idgen.NewID("req")
		w.Header().Set("X-Request-ID", reqID)
		ctx := context.WithValue(r.Context(), ctxKeyRequestID, reqID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (sr *statusRecorder) WriteHeader(code int) {
	if sr.status == 0 {
		sr.status = code
	}
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(p []byte) (int, error) {
	if sr.status == 0 {
		sr.status = http.StatusOK
	}
	n, err := sr.ResponseWriter.Write(p)
	sr.bytes += n
	return n, err
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		s.logger.Info("http request",
			slog.String("request_id", requestIDFromContext(r.Context())),
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", status),
			slog.Int("bytes", rec.bytes),
			slog.Duration("duration", time.Since(start)),
			slog.String("remote_ip", clientIP(r)),
		)
	})
}

// rawTraversalGuardMiddleware intercepts path traversal attempts on /raw/... BEFORE http.ServeMux
// collapses ".." segments into a cleaned path or 301 redirect.
func (s *Server) rawTraversalGuardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawCheck := strings.HasPrefix(r.URL.Path, "/raw/") ||
			strings.HasPrefix(r.URL.RawPath, "/raw/") ||
			strings.HasPrefix(r.RequestURI, "/raw/")
		if rawCheck && viewer.HasRawPathTraversal(r) {
			viewer.ApplyRawSecurityHeaders(w, viewer.SandboxHeaderConfig{PublicOrigin: s.cfg.PublicURL, AllowFrameEmbed: s.cfg.AllowFrameEmbed})
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) subdomainMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.PreviewDomain != "" && s.viewer.ServeSubdomain(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authenticate checks Authorization: Bearer dsk_* first, then falls back to Admin Session Cookie.
func (s *Server) authenticate(r *http.Request) (*principal, error) {
	if authHdr := strings.TrimSpace(r.Header.Get("Authorization")); authHdr != "" {
		rawTok, ok := auth.ExtractBearerToken(authHdr)
		if !ok {
			return nil, domain.NewError(domain.ErrUnauthenticated, "invalid authorization header format")
		}
		hash := auth.HashAPIToken(rawTok)
		tok, err := s.store.GetAPITokenByHash(r.Context(), hash)
		if err != nil {
			if domain.IsCode(err, domain.ErrTokenNotFound) {
				return nil, domain.NewError(domain.ErrUnauthenticated, "invalid api token")
			}
			return nil, err
		}
		now := s.nowFunc().UTC()
		if tok.IsRevoked() {
			return nil, domain.NewError(domain.ErrTokenRevoked, "api token has been revoked")
		}
		if tok.IsExpired(now) {
			return nil, domain.NewError(domain.ErrTokenExpired, "api token has expired")
		}
		_ = s.store.TouchAPITokenLastUsed(r.Context(), tok.ID, now)
		return &principal{
			Kind:    "api_token",
			Actor:   "token:" + tok.TokenPrefix,
			TokenID: tok.ID,
			Scopes:  tok.Scopes,
		}, nil
	}

	claims, err := s.sessions.VerifyRequest(r)
	if err != nil {
		return nil, err
	}
	return &principal{
		Kind:           "admin_session",
		Actor:          claims.Actor + ":session",
		Scopes:         []domain.TokenScope{domain.ScopeAdmin},
		IsAdminSession: true,
	}, nil
}

// requireAuth enforces dual-mode authentication (Admin Session Cookie or Bearer dsk_* API Token),
// CSRF Origin/Sec-Fetch-Site protection on mutating Cookie requests, and required token scopes.
func (s *Server) requireAuth(requiredScopes ...domain.TokenScope) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := s.authenticate(r)
			if err != nil {
				writeError(w, r, err)
				return
			}
			if p.IsAdminSession && isMutatingMethod(r.Method) {
				if csrfErr := s.verifyCSRF(r); csrfErr != nil {
					writeError(w, r, csrfErr)
					return
				}
			}
			if len(requiredScopes) > 0 && !auth.HasAnyScope(p.Scopes, requiredScopes...) {
				writeError(w, r, domain.NewError(domain.ErrForbidden, "insufficient token scope"))
				return
			}
			ctx := context.WithValue(r.Context(), ctxKeyPrincipal, p)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func (s *Server) verifyCSRF(r *http.Request) error {
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
		if sfs != "same-origin" && sfs != "none" {
			return domain.NewError(domain.ErrForbidden, "cross-site request blocked by CSRF protection")
		}
	}

	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		if !s.isAllowedOrigin(r, origin) {
			return domain.NewError(domain.ErrForbidden, "origin mismatch blocked by CSRF protection")
		}
		return nil
	}

	if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		if !s.isAllowedOrigin(r, ref) {
			return domain.NewError(domain.ErrForbidden, "referer mismatch blocked by CSRF protection")
		}
	}
	return nil
}

func (s *Server) isAllowedOrigin(r *http.Request, candidate string) bool {
	u, err := url.Parse(candidate)
	if err != nil || u.Host == "" {
		return false
	}
	candHost := strings.ToLower(u.Host)
	reqHost := strings.ToLower(strings.TrimSpace(r.Host))
	if reqHost != "" && candHost == reqHost {
		return true
	}
	if pubU, err := url.Parse(s.cfg.PublicURL); err == nil && pubU.Host != "" {
		if candHost == strings.ToLower(pubU.Host) {
			return true
		}
	}
	return false
}

func clientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if idx := strings.IndexByte(xff, ','); idx > 0 {
			xff = xff[:idx]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// rateLimiter implements a thread-safe per-key sliding-window limiter.
type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string][]time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		limit:   limit,
		window:  window,
		entries: make(map[string][]time.Time),
	}
}

func (rl *rateLimiter) pruneLocked(key string, now time.Time) []time.Time {
	cutoff := now.Add(-rl.window)
	list := rl.entries[key]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(rl.entries, key)
		return nil
	}
	rl.entries[key] = kept
	return kept
}

// Check reports whether key is currently allowed without recording an event.
func (rl *rateLimiter) Check(key string, now time.Time) (allowed bool, retryAfterSec int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	kept := rl.pruneLocked(key, now)
	if len(kept) >= rl.limit {
		wait := int(kept[0].Add(rl.window).Sub(now).Seconds()) + 1
		if wait < 1 {
			wait = 1
		}
		return false, wait
	}
	return true, 0
}

// Record records a counted event (e.g. a failed login/password attempt) for key.
func (rl *rateLimiter) Record(key string, now time.Time) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	kept := rl.pruneLocked(key, now)
	rl.entries[key] = append(kept, now)
	// Opportunistic map bound cleanup.
	if len(rl.entries) > 4096 {
		for k := range rl.entries {
			rl.pruneLocked(k, now)
		}
	}
}

// Allow checks and immediately consumes one token if allowed.
func (rl *rateLimiter) Allow(key string, now time.Time) (allowed bool, retryAfterSec int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	kept := rl.pruneLocked(key, now)
	if len(kept) >= rl.limit {
		wait := int(kept[0].Add(rl.window).Sub(now).Seconds()) + 1
		if wait < 1 {
			wait = 1
		}
		return false, wait
	}
	rl.entries[key] = append(kept, now)
	return true, 0
}

// Reset clears recorded failures for key (e.g. after successful authentication).
func (rl *rateLimiter) Reset(key string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.entries, key)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := domain.AsAppError(err)
	msg := appErr.Message
	var details map[string]any
	if appErr.HTTPStatus >= 500 {
		msg = "internal server error"
	} else {
		details = appErr.Details
	}

	writeJSON(w, appErr.HTTPStatus, map[string]any{
		"request_id": requestIDFromContext(r.Context()),
		"error": map[string]any{
			"code":      appErr.Code,
			"message":   msg,
			"details":   details,
			"retryable": appErr.Retryable,
		},
	})
}

func writeRateLimited(w http.ResponseWriter, r *http.Request, retryAfterSec int) {
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
	writeError(w, r, domain.NewError(domain.ErrRateLimited, "too many attempts, please retry later").
		WithDetail("retry_after_seconds", retryAfterSec))
}

func decodeJSON(r *http.Request, dst any, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = 2 * 1024 * 1024 // 2 MiB default for JSON API requests
	}
	if r.Body == nil {
		return domain.NewError(domain.ErrInvalidRequest, "request body is empty")
	}
	lr := io.LimitReader(r.Body, maxBytes+1)
	raw, err := io.ReadAll(lr)
	if err != nil {
		return domain.WrapError(domain.ErrInvalidRequest, "failed to read request body", err)
	}
	if int64(len(raw)) > maxBytes {
		return domain.NewError(domain.ErrPayloadTooLarge, "request body exceeds maximum allowed size")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return domain.NewError(domain.ErrInvalidRequest, "request body is empty")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return domain.WrapError(domain.ErrInvalidRequest, "invalid JSON payload", err)
	}
	return nil
}

func (s *Server) resolveProject(ctx context.Context, ref string) (*domain.Project, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, domain.NewError(domain.ErrProjectNotFound, "project reference is empty")
	}
	if strings.HasPrefix(ref, "prj_") {
		p, err := s.store.GetProjectByID(ctx, ref)
		if err == nil {
			return p, nil
		}
		if !domain.IsCode(err, domain.ErrProjectNotFound) {
			return nil, err
		}
		return s.store.GetProjectBySlug(ctx, ref)
	}
	p, err := s.store.GetProjectBySlug(ctx, ref)
	if err == nil {
		return p, nil
	}
	if !domain.IsCode(err, domain.ErrProjectNotFound) {
		return nil, err
	}
	return s.store.GetProjectByID(ctx, ref)
}

func (s *Server) appendAudit(ctx context.Context, st store.Store, actor, action, targetType, targetID string, detail any) {
	if st == nil {
		st = s.store
	}
	detailJSON := "{}"
	if detail != nil {
		if b, err := json.Marshal(detail); err == nil {
			detailJSON = string(b)
		}
	}
	_ = st.AppendAuditLog(ctx, &domain.AuditLog{
		ID:         idgen.NewID("aud"),
		Action:     action,
		Actor:      actor,
		TargetType: targetType,
		TargetID:   targetID,
		DetailJSON: detailJSON,
		CreatedAt:  s.nowFunc().UTC(),
	})
}

func parseIntQuery(r *http.Request, name string, def, minVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if v < minVal {
		return minVal
	}
	if maxVal > 0 && v > maxVal {
		return maxVal
	}
	return v
}

func parsePositivePathInt(r *http.Request, name string) (int, error) {
	raw := strings.TrimSpace(r.PathValue(name))
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return 0, domain.NewError(domain.ErrInvalidRequest, name+" must be a positive integer")
	}
	return v, nil
}

func parseBoolQuery(r *http.Request, name string) (*bool, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return nil, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, name+" must be a boolean")
	}
	return &b, nil
}

// isErrNotFound checks whether err is a domain 404 error.
func isErrNotFound(err error) bool {
	var appErr *domain.AppError
	return errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusNotFound
}
