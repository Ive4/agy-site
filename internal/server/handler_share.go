package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/viewer"
)

type shareDTO struct {
	domain.ShareLink
	ShareURL string `json:"share_url"`
}

func (s *Server) buildShareDTO(sl domain.ShareLink) shareDTO {
	return shareDTO{
		ShareLink: sl,
		ShareURL:  viewer.ShareURL(s.cfg.PublicURL, sl.Token),
	}
}

func (s *Server) handleListShares(w http.ResponseWriter, r *http.Request) {
	proj, err := s.resolveProject(r.Context(), r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	shares, err := s.store.ListShareLinks(r.Context(), proj.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}

	items := make([]shareDTO, 0, len(shares))
	for _, sl := range shares {
		items = append(items, s.buildShareDTO(sl))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

type createShareRequest struct {
	VersionNum *int              `json:"version_num"`
	AccessMode domain.AccessMode `json:"access_mode"`
	Password   string            `json:"password"`
	TTL        string            `json:"ttl"`
}

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	var req createShareRequest
	if err := decodeJSON(r, &req, 32*1024); err != nil {
		writeError(w, r, err)
		return
	}

	var versionID *string
	if req.VersionNum != nil && *req.VersionNum > 0 {
		ver, err := s.store.GetVersionByNum(ctx, proj.ID, *req.VersionNum)
		if err != nil {
			writeError(w, r, err)
			return
		}
		vID := ver.ID
		versionID = &vID
	}

	accessMode := req.AccessMode
	if accessMode == "" {
		accessMode = domain.AccessPublic
	}
	if err := domain.ValidateAccessMode(accessMode); err != nil {
		writeError(w, r, err)
		return
	}

	var pwHash string
	if accessMode == domain.AccessPassword {
		if req.Password != "" {
			h, err := auth.HashPassword(req.Password)
			if err != nil {
				writeError(w, r, err)
				return
			}
			pwHash = h
		} else if proj.PasswordHash != "" {
			pwHash = proj.PasswordHash
		} else {
			writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "password is required when share access_mode is password"))
			return
		}
	}

	now := s.nowFunc().UTC()
	expiresAt, err := domain.ParseTTL(req.TTL, now)
	if err != nil {
		writeError(w, r, err)
		return
	}

	sl := &domain.ShareLink{
		ID:           idgen.NewID("shr"),
		ProjectID:    proj.ID,
		VersionID:    versionID,
		Token:        idgen.NewShareToken(),
		AccessMode:   accessMode,
		PasswordHash: pwHash,
		ExpiresAt:    expiresAt,
		CreatedAt:    now,
	}
	if err := s.store.CreateShareLink(ctx, sl); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "share.create", "share_link", sl.ID, map[string]any{
		"project_id":  proj.ID,
		"slug":        proj.Slug,
		"access_mode": sl.AccessMode,
		"version_id":  sl.VersionID,
	})

	writeJSON(w, http.StatusCreated, s.buildShareDTO(*sl))
}

func (s *Server) handleRevokeShare(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	shareID := strings.TrimSpace(r.PathValue("id"))
	if shareID == "" {
		writeError(w, r, domain.NewError(domain.ErrShareNotFound, "share id is required"))
		return
	}

	sl, err := s.store.GetShareLinkByID(ctx, shareID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if sl.ProjectID != proj.ID {
		writeError(w, r, domain.NewError(domain.ErrShareNotFound, "share link not found for this project"))
		return
	}

	if err := s.store.RevokeShareLink(ctx, sl.ID, s.nowFunc().UTC()); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "share.revoke", "share_link", sl.ID, map[string]any{
		"project_id": proj.ID,
		"slug":       proj.Slug,
	})
	w.WriteHeader(http.StatusNoContent)
}

type publicVerifyRequest struct {
	Slug       string `json:"slug"`
	ShareToken string `json:"share_token"`
	Password   string `json:"password"`
}

func (s *Server) handlePublicVerify(w http.ResponseWriter, r *http.Request) {
	var req publicVerifyRequest
	if err := decodeJSON(r, &req, 16*1024); err != nil {
		writeError(w, r, err)
		return
	}

	slug := strings.TrimSpace(req.Slug)
	shareToken := strings.TrimSpace(req.ShareToken)
	if slug == "" && shareToken == "" {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "either slug or share_token is required"))
		return
	}
	if req.Password == "" {
		writeError(w, r, domain.NewError(domain.ErrAccessPasswordInvalid, "password is required"))
		return
	}

	now := s.nowFunc().UTC()
	targetKey := "slug:" + slug
	if shareToken != "" {
		targetKey = "share:" + shareToken
	}
	rlKey := clientIP(r) + "|" + targetKey
	if allowed, retryAfter := s.verifyLimiter.Check(rlKey, now); !allowed {
		writeRateLimited(w, r, retryAfter)
		return
	}

	ctx := r.Context()
	var (
		proj        *domain.Project
		shareID     string
		pwHash      string
		maxExpiry   *time.Time
		redirectURL string
	)

	if shareToken != "" {
		sl, err := s.store.GetShareLinkByToken(ctx, shareToken)
		if err != nil {
			s.verifyLimiter.Record(rlKey, now)
			writeError(w, r, err)
			return
		}
		if sl.IsRevoked() {
			writeError(w, r, domain.NewError(domain.ErrShareNotFound, "share link has been revoked"))
			return
		}
		if sl.IsExpired(now) {
			writeError(w, r, domain.NewError(domain.ErrProjectExpired, "share link has expired"))
			return
		}
		p, err := s.store.GetProjectByID(ctx, sl.ProjectID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if p.IsExpired(now) {
			writeError(w, r, domain.NewError(domain.ErrProjectExpired, "project has expired"))
			return
		}
		proj = p
		shareID = sl.ID
		pwHash = sl.PasswordHash
		if pwHash == "" {
			pwHash = p.PasswordHash
		}
		maxExpiry = earliestTime(sl.ExpiresAt, p.ExpiresAt)
		redirectURL = viewer.ShareURL(s.cfg.PublicURL, sl.Token)
	} else {
		p, err := s.store.GetProjectBySlug(ctx, slug)
		if err != nil {
			s.verifyLimiter.Record(rlKey, now)
			writeError(w, r, err)
			return
		}
		if p.IsExpired(now) {
			writeError(w, r, domain.NewError(domain.ErrProjectExpired, "project has expired"))
			return
		}
		proj = p
		pwHash = p.PasswordHash
		maxExpiry = p.ExpiresAt
		redirectURL = viewer.LatestURL(s.cfg.PublicURL, p.Slug)
	}

	if pwHash == "" {
		s.verifyLimiter.Record(rlKey, now)
		writeError(w, r, domain.NewError(domain.ErrAccessPasswordInvalid, "password verification not enabled for this resource"))
		return
	}

	ok, err := auth.VerifyPassword(req.Password, pwHash)
	if err != nil || !ok {
		s.verifyLimiter.Record(rlKey, now)
		writeError(w, r, domain.NewError(domain.ErrAccessPasswordInvalid, "invalid access password"))
		return
	}

	s.verifyLimiter.Reset(rlKey)
	accessToken, exp, err := s.access.Sign(proj.ID, shareID, s.cfg.AccessTokenTTL, maxExpiry)
	if err != nil {
		writeError(w, r, err)
		return
	}

	http.SetCookie(w, auth.BuildAccessCookie(proj.ID, accessToken, exp, s.cfg.CookieSecure))

	writeJSON(w, http.StatusOK, map[string]any{
		"verified":     true,
		"access_token": accessToken,
		"expires_at":   exp.UTC().Format(time.RFC3339),
		"redirect_url": redirectURL,
	})
}

func earliestTime(a, b *time.Time) *time.Time {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.Before(*b) {
		return a
	}
	return b
}
