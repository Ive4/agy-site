package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/store"
)

type commentDTO struct {
	domain.Comment
	VersionNum int `json:"version_num,omitempty"`
}

func (s *Server) authorizeCommentAccess(r *http.Request, proj *domain.Project, requiredTokenScope domain.TokenScope, checkCSRF bool) (*principal, error) {
	// 1. Admin session or API token with required scope always succeeds (with CSRF check on mutating cookie requests).
	if p, err := s.authenticate(r); err == nil && p != nil {
		if checkCSRF && p.IsAdminSession {
			if csrfErr := s.verifyCSRF(r); csrfErr != nil {
				return nil, csrfErr
			}
		}
		if auth.HasScope(p.Scopes, requiredTokenScope) {
			return p, nil
		}
		return nil, domain.NewError(domain.ErrForbidden, "insufficient token scope")
	}

	// 2. Visitor access path: check project expiry first.
	now := s.nowFunc().UTC()
	if proj.IsExpired(now) {
		return nil, domain.NewError(domain.ErrProjectExpired, "project has expired")
	}

	if proj.AccessMode == domain.AccessPublic {
		return nil, nil
	}

	// Check scoped visitor access cookie/header.
	if _, err := s.access.VerifyRequest(r, proj.ID, ""); err == nil {
		return nil, nil
	}

	// Allow visitors holding a valid public share_token for this project.
	if shareToken := strings.TrimSpace(r.URL.Query().Get("share_token")); shareToken != "" {
		if sl, err := s.store.GetShareLinkByToken(r.Context(), shareToken); err == nil &&
			sl.ProjectID == proj.ID && !sl.IsRevoked() && !sl.IsExpired(now) {
			if sl.AccessMode == domain.AccessPublic {
				return nil, nil
			}
			if _, err := s.access.VerifyRequest(r, proj.ID, sl.ID); err == nil {
				return nil, nil
			}
		}
	}

	return nil, domain.NewError(domain.ErrAccessPasswordRequired, "access verification required")
}

func (s *Server) handleListComments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	if _, err := s.authorizeCommentAccess(r, proj, domain.ScopeRead, false); err != nil {
		writeError(w, r, err)
		return
	}

	q := r.URL.Query()
	versionID := strings.TrimSpace(q.Get("version_id"))
	if versionID == "" {
		if verNumStr := strings.TrimSpace(q.Get("version_num")); verNumStr != "" {
			verNum, convErr := strconv.Atoi(verNumStr)
			if convErr != nil || verNum <= 0 {
				writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "version_num must be a positive integer"))
				return
			}
			ver, err := s.store.GetVersionByNum(ctx, proj.ID, verNum)
			if err != nil {
				writeError(w, r, err)
				return
			}
			versionID = ver.ID
		}
	}

	resolved, err := parseBoolQuery(r, "resolved")
	if err != nil {
		writeError(w, r, err)
		return
	}

	limit := parseIntQuery(r, "limit", 100, 1, 500)
	offset := parseIntQuery(r, "offset", 0, 0, 0)

	comments, total, err := s.store.ListComments(ctx, proj.ID, store.ListCommentsFilter{
		VersionID: versionID,
		PagePath:  strings.TrimSpace(q.Get("page_path")),
		Resolved:  resolved,
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}

	verNumByID := s.versionNumMap(ctx, proj.ID)
	items := make([]commentDTO, 0, len(comments))
	for _, c := range comments {
		items = append(items, commentDTO{
			Comment:    c,
			VersionNum: verNumByID[c.VersionID],
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
	})
}

type createCommentRequest struct {
	VersionID  string   `json:"version_id"`
	VersionNum *int     `json:"version_num"`
	PagePath   string   `json:"page_path"`
	AuthorName string   `json:"author_name"`
	Body       string   `json:"body"`
	AnchorX    *float64 `json:"anchor_x"`
	AnchorY    *float64 `json:"anchor_y"`
}

func (s *Server) handleCreateComment(w http.ResponseWriter, r *http.Request) {
	now := s.nowFunc().UTC()
	ip := clientIP(r)
	if allowed, retryAfter := s.commentLimiter.Allow(ip, now); !allowed {
		writeRateLimited(w, r, retryAfter)
		return
	}

	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	if _, err := s.authorizeCommentAccess(r, proj, domain.ScopeComment, true); err != nil {
		writeError(w, r, err)
		return
	}

	var req createCommentRequest
	if err := decodeJSON(r, &req, 64*1024); err != nil {
		writeError(w, r, err)
		return
	}

	if err := domain.ValidateComment(req.AuthorName, req.Body, req.AnchorX, req.AnchorY); err != nil {
		writeError(w, r, err)
		return
	}

	var targetVer *domain.Version
	switch {
	case strings.TrimSpace(req.VersionID) != "":
		v, err := s.store.GetVersionByID(ctx, strings.TrimSpace(req.VersionID))
		if err != nil {
			writeError(w, r, err)
			return
		}
		if v.ProjectID != proj.ID {
			writeError(w, r, domain.NewError(domain.ErrVersionNotFound, "version does not belong to project"))
			return
		}
		targetVer = v
	case req.VersionNum != nil && *req.VersionNum > 0:
		v, err := s.store.GetVersionByNum(ctx, proj.ID, *req.VersionNum)
		if err != nil {
			writeError(w, r, err)
			return
		}
		targetVer = v
	case proj.ActiveVersionID != nil && *proj.ActiveVersionID != "":
		v, err := s.store.GetVersionByID(ctx, *proj.ActiveVersionID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		targetVer = v
	default:
		writeError(w, r, domain.NewError(domain.ErrVersionNotFound, "project has no active version to attach comment"))
		return
	}

	pagePath := strings.TrimSpace(req.PagePath)
	if pagePath == "" {
		pagePath = targetVer.EntryPath
		if pagePath == "" {
			pagePath = "/"
		}
	}
	if utf8.RuneCountInString(pagePath) > 256 {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "page_path is too long"))
		return
	}

	cmt := &domain.Comment{
		ID:         idgen.NewID("cmt"),
		ProjectID:  proj.ID,
		VersionID:  targetVer.ID,
		PagePath:   pagePath,
		AuthorName: strings.TrimSpace(req.AuthorName),
		Body:       strings.TrimSpace(req.Body),
		AnchorX:    req.AnchorX,
		AnchorY:    req.AnchorY,
		Resolved:   false,
		CreatedAt:  now,
	}
	if err := s.store.CreateComment(ctx, cmt); err != nil {
		writeError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, commentDTO{
		Comment:    *cmt,
		VersionNum: targetVer.VersionNum,
	})
}

type updateCommentRequest struct {
	Resolved *bool `json:"resolved"`
}

func (s *Server) handleUpdateComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	cmtID := strings.TrimSpace(r.PathValue("id"))
	cmt, err := s.store.GetCommentByID(ctx, cmtID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if cmt.ProjectID != proj.ID {
		writeError(w, r, domain.NewError(domain.ErrCommentNotFound, "comment not found for this project"))
		return
	}

	var req updateCommentRequest
	if err := decodeJSON(r, &req, 16*1024); err != nil {
		writeError(w, r, err)
		return
	}
	if req.Resolved == nil {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "resolved field is required"))
		return
	}

	if err := s.store.UpdateCommentResolved(ctx, cmt.ID, *req.Resolved); err != nil {
		writeError(w, r, err)
		return
	}
	cmt.Resolved = *req.Resolved

	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "comment.update", "comment", cmt.ID, map[string]any{
		"project_id": proj.ID,
		"resolved":   cmt.Resolved,
	})

	verNum := 0
	if ver, err := s.store.GetVersionByID(ctx, cmt.VersionID); err == nil {
		verNum = ver.VersionNum
	}
	writeJSON(w, http.StatusOK, commentDTO{
		Comment:    *cmt,
		VersionNum: verNum,
	})
}

func (s *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	cmtID := strings.TrimSpace(r.PathValue("id"))
	cmt, err := s.store.GetCommentByID(ctx, cmtID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if cmt.ProjectID != proj.ID {
		writeError(w, r, domain.NewError(domain.ErrCommentNotFound, "comment not found for this project"))
		return
	}

	if err := s.store.DeleteComment(ctx, cmt.ID); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "comment.delete", "comment", cmt.ID, map[string]any{
		"project_id": proj.ID,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) versionNumMap(ctx context.Context, projectID string) map[string]int {
	versions, err := s.store.ListVersions(ctx, projectID)
	if err != nil {
		return nil
	}
	m := make(map[string]int, len(versions))
	for _, v := range versions {
		m[v.ID] = v.VersionNum
	}
	return m
}
