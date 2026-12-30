package server

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
)

type loginRequest struct {
	Password string `json:"password"`
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	now := s.nowFunc().UTC()
	ip := clientIP(r)
	if allowed, retryAfter := s.loginLimiter.Check(ip, now); !allowed {
		writeRateLimited(w, r, retryAfter)
		return
	}

	var req loginRequest
	if err := decodeJSON(r, &req, 16*1024); err != nil {
		writeError(w, r, err)
		return
	}
	if req.Password == "" || s.adminPasswordHash == "" {
		s.loginLimiter.Record(ip, now)
		writeError(w, r, domain.NewError(domain.ErrUnauthenticated, "invalid admin password"))
		return
	}

	ok, err := auth.VerifyPassword(req.Password, s.adminPasswordHash)
	if err != nil || !ok {
		s.loginLimiter.Record(ip, now)
		writeError(w, r, domain.NewError(domain.ErrUnauthenticated, "invalid admin password"))
		return
	}

	s.loginLimiter.Reset(ip)
	tok, exp, err := s.sessions.Issue("admin", s.cfg.SessionTTL)
	if err != nil {
		writeError(w, r, err)
		return
	}

	http.SetCookie(w, auth.BuildAdminSessionCookie(tok, exp, s.cfg.CookieSecure))
	s.appendAudit(r.Context(), s.store, "admin:session", "admin.login", "system", "admin", map[string]any{
		"remote_ip": ip,
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"actor":         "admin",
		"expires_at":    exp.UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.AdminSessionCookieName); err == nil && c.Value != "" {
		if csrfErr := s.verifyCSRF(r); csrfErr != nil {
			writeError(w, r, csrfErr)
			return
		}
		s.sessions.Revoke(c.Value)
		s.appendAudit(r.Context(), s.store, "admin:session", "admin.logout", "system", "admin", nil)
	}
	http.SetCookie(w, auth.BuildClearAdminSessionCookie(s.cfg.CookieSecure))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAuthSession(w http.ResponseWriter, r *http.Request) {
	p, err := s.authenticate(r)
	resp := map[string]any{
		"authenticated":  err == nil && p != nil,
		"mode":           "serve",
		"sandbox_mode":   s.cfg.SandboxMode(),
		"preview_domain": s.cfg.PreviewDomain,
	}
	if err == nil && p != nil {
		resp["actor"] = p.Actor
		resp["kind"] = p.Kind
		resp["scopes"] = p.Scopes
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.store.ListAPITokens(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": tokens,
	})
}

type createTokenRequest struct {
	Name      string              `json:"name"`
	Scopes    []domain.TokenScope `json:"scopes"`
	ExpiresIn string              `json:"expires_in"`
	TTL       string              `json:"ttl"`
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var req createTokenRequest
	if err := decodeJSON(r, &req, 32*1024); err != nil {
		writeError(w, r, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "token name must be 1-100 characters"))
		return
	}

	scopes := req.Scopes
	if len(scopes) == 0 {
		scopes = []domain.TokenScope{domain.ScopeRead, domain.ScopePublish, domain.ScopeComment}
	}
	if err := domain.ValidateTokenScopes(scopes); err != nil {
		writeError(w, r, err)
		return
	}

	ttlExpr := strings.TrimSpace(req.ExpiresIn)
	if ttlExpr == "" {
		ttlExpr = strings.TrimSpace(req.TTL)
	}
	now := s.nowFunc().UTC()
	expiresAt, err := domain.ParseTTL(ttlExpr, now)
	if err != nil {
		writeError(w, r, err)
		return
	}

	rawToken, prefix, tokenHash := auth.GenerateAPIToken()
	tok := &domain.APIToken{
		ID:          idgen.NewID("tok"),
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   tokenHash,
		Scopes:      scopes,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
	}
	if err := s.store.CreateAPIToken(r.Context(), tok); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(r.Context())
	s.appendAudit(r.Context(), s.store, p.Actor, "token.create", "api_token", tok.ID, map[string]any{
		"name":         tok.Name,
		"token_prefix": tok.TokenPrefix,
		"scopes":       tok.Scopes,
	})

	resp := map[string]any{
		"id":           tok.ID,
		"name":         tok.Name,
		"token_prefix": tok.TokenPrefix,
		"plain_token":  rawToken,
		"scopes":       tok.Scopes,
		"created_at":   tok.CreatedAt,
	}
	if tok.ExpiresAt != nil {
		resp["expires_at"] = tok.ExpiresAt
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, r, domain.NewError(domain.ErrTokenNotFound, "token id is required"))
		return
	}
	if err := s.store.RevokeAPIToken(r.Context(), id, s.nowFunc().UTC()); err != nil {
		writeError(w, r, err)
		return
	}
	p := principalFromContext(r.Context())
	s.appendAudit(r.Context(), s.store, p.Actor, "token.revoke", "api_token", id, nil)
	w.WriteHeader(http.StatusNoContent)
}
