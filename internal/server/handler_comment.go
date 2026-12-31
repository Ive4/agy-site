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
	"github.com/devsite/devsite/internal/viewer"
	"github.com/devsite/devsite/internal/webhook"
)

type commentDTO struct {
	domain.Comment
	VersionNum int `json:"version_num,omitempty"`
}

func (s *Server) authorizeCommentAccess(r *http.Request, proj *domain.Project, requiredTokenScope domain.TokenScope, checkCSRF bool) (*principal, error) {
	return s.authorizeViewerOrToken(r, proj, checkCSRF, requiredTokenScope)
}

func (s *Server) authorizeViewerOrToken(r *http.Request, proj *domain.Project, checkCSRF bool, requiredTokenScopes ...domain.TokenScope) (*principal, error) {
	// 1. Admin session or API token with required scope always succeeds (with CSRF check on mutating cookie requests).
	if p, err := s.authenticate(r); err == nil && p != nil {
		if checkCSRF && p.IsAdminSession {
			if csrfErr := s.verifyCSRF(r); csrfErr != nil {
				return nil, csrfErr
			}
		}
		if len(requiredTokenScopes) == 0 || auth.HasAnyScope(p.Scopes, requiredTokenScopes...) {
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
		verNumStr := strings.TrimSpace(q.Get("version"))
		if verNumStr == "" {
			verNumStr = strings.TrimSpace(q.Get("version_num"))
		}
		if verNumStr != "" {
			verNum, convErr := strconv.Atoi(verNumStr)
			if convErr != nil || verNum <= 0 {
				writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "version must be a positive integer"))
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
	if resolved == nil {
		switch strings.ToLower(strings.TrimSpace(q.Get("status"))) {
		case "open":
			b := false
			resolved = &b
		case "resolved":
			b := true
			resolved = &b
		case "", "all":
		default:
			writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "status must be open, resolved, or all"))
			return
		}
	}

	var kind domain.CommentKind
	if k := strings.ToLower(strings.TrimSpace(q.Get("kind"))); k != "" && k != "all" {
		kind = domain.CommentKind(k)
		if err := domain.ValidateCommentKind(kind); err != nil {
			writeError(w, r, err)
			return
		}
	}

	var category domain.CommentCategory
	if c := strings.ToLower(strings.TrimSpace(q.Get("category"))); c != "" && c != "all" {
		category = domain.CommentCategory(c)
		if err := domain.ValidateCommentCategory(category); err != nil {
			writeError(w, r, err)
			return
		}
	}

	includeInherited := true
	if incPtr, err := parseBoolQuery(r, "include_inherited"); err != nil {
		writeError(w, r, err)
		return
	} else if incPtr != nil {
		includeInherited = *incPtr
	}

	limit := parseIntQuery(r, "limit", 100, 1, 500)
	offset := parseIntQuery(r, "offset", 0, 0, 0)

	comments, total, err := s.store.ListComments(ctx, proj.ID, store.ListCommentsFilter{
		VersionID:        versionID,
		PagePath:         strings.TrimSpace(q.Get("page_path")),
		Kind:             kind,
		Category:         category,
		IncludeInherited: includeInherited,
		Resolved:         resolved,
		Limit:            limit,
		Offset:           offset,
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
	VersionID   string                 `json:"version_id"`
	VersionNum  *int                   `json:"version_num"`
	PagePath    string                 `json:"page_path"`
	Kind        domain.CommentKind     `json:"kind"`
	Category    domain.CommentCategory `json:"category"`
	ParentID    *string                `json:"parent_id"`
	AuthorName  string                 `json:"author_name"`
	AuthorRole  domain.AuthorRole      `json:"author_role"`
	Body        string                 `json:"body"`
	AnchorX     *float64               `json:"anchor_x"`
	AnchorY     *float64               `json:"anchor_y"`
	AnchorW     *float64               `json:"anchor_w"`
	AnchorH     *float64               `json:"anchor_h"`
	AnchorLabel string                 `json:"anchor_label"`
	Persistent  *bool                  `json:"persistent"`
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

	p := principalFromContext(ctx)
	if p == nil {
		writeError(w, r, domain.NewError(domain.ErrUnauthenticated, "authentication required"))
		return
	}

	var req createCommentRequest
	if err := decodeJSON(r, &req, 64*1024); err != nil {
		writeError(w, r, err)
		return
	}

	kind := req.Kind
	if kind == "" {
		kind = domain.CommentKindReview
	}
	if err := domain.ValidateCommentKind(kind); err != nil {
		writeError(w, r, err)
		return
	}

	// Creating spec annotations requires an authenticated Admin session or API token with publish/admin/comment scope.
	if kind == domain.CommentKindSpec {
		if p == nil || (!p.IsAdminSession && !auth.HasAnyScope(p.Scopes, domain.ScopePublish, domain.ScopeAdmin, domain.ScopeComment)) {
			writeError(w, r, domain.NewError(domain.ErrForbidden, "creating spec annotations requires authentication"))
			return
		}
	}

	category := req.Category
	if category == "" {
		category = domain.CommentCategoryGeneral
	}
	if err := domain.ValidateCommentCategory(category); err != nil {
		writeError(w, r, err)
		return
	}

	authorRole := req.AuthorRole
	if authorRole == "" {
		if p != nil && p.IsAdminSession && kind == domain.CommentKindSpec {
			authorRole = domain.AuthorRolePM
		} else {
			authorRole = domain.AuthorRoleReviewer
		}
	}
	if err := domain.ValidateAuthorRole(authorRole); err != nil {
		writeError(w, r, err)
		return
	}

	if err := domain.ValidateComment(req.AuthorName, req.Body, req.AnchorX, req.AnchorY); err != nil {
		writeError(w, r, err)
		return
	}
	if err := domain.ValidateCommentBox(req.AnchorX, req.AnchorY, req.AnchorW, req.AnchorH); err != nil {
		writeError(w, r, err)
		return
	}

	var parentID *string
	var parentComment *domain.Comment
	if req.ParentID != nil && strings.TrimSpace(*req.ParentID) != "" {
		pid := strings.TrimSpace(*req.ParentID)
		pc, err := s.store.GetCommentByID(ctx, pid)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if pc.ProjectID != proj.ID {
			writeError(w, r, domain.NewError(domain.ErrCommentNotFound, "parent comment not found for this project"))
			return
		}
		parentID = &pid
		parentComment = pc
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
	case parentComment != nil:
		v, err := s.store.GetVersionByID(ctx, parentComment.VersionID)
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
	if pagePath == "" && parentComment != nil {
		pagePath = parentComment.PagePath
	}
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

	persistent := kind == domain.CommentKindSpec
	if req.Persistent != nil {
		persistent = *req.Persistent
	}

	cmt := &domain.Comment{
		ID:          idgen.NewID("cmt"),
		ProjectID:   proj.ID,
		VersionID:   targetVer.ID,
		PagePath:    pagePath,
		Kind:        kind,
		Category:    category,
		ParentID:    parentID,
		AuthorName:  strings.TrimSpace(req.AuthorName),
		AuthorRole:  authorRole,
		Body:        strings.TrimSpace(req.Body),
		AnchorX:     req.AnchorX,
		AnchorY:     req.AnchorY,
		AnchorW:     req.AnchorW,
		AnchorH:     req.AnchorH,
		AnchorLabel: strings.TrimSpace(req.AnchorLabel),
		Persistent:  persistent,
		Resolved:    false,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.CreateComment(ctx, cmt); err != nil {
		writeError(w, r, err)
		return
	}

	s.appendAudit(ctx, s.store, p.Actor, "comment.create", "comment", cmt.ID, map[string]any{
		"project_id": proj.ID,
		"kind":       cmt.Kind,
		"page_path":  cmt.PagePath,
	})

	if s.webhooks != nil {
		actor := cmt.AuthorName
		if p != nil && p.Actor != "" {
			actor = p.Actor
		}
		s.webhooks.Dispatch(ctx, webhook.EventCommentCreated, webhook.EventPayload{
			ProjectSlug:  proj.Slug,
			ProjectName:  proj.Name,
			DemandStatus: string(proj.DemandStatus),
			VersionNum:   targetVer.VersionNum,
			PreviewURL:   viewer.LatestURL(s.cfg.PublicURL, proj.Slug),
			Actor:        actor,
			Summary:      proj.Name + ": new " + string(cmt.Kind) + " comment by " + cmt.AuthorName,
			Detail:       cmt.Body,
			Timestamp:    now,
		})
	}

	writeJSON(w, http.StatusCreated, commentDTO{
		Comment:    *cmt,
		VersionNum: targetVer.VersionNum,
	})
}

type updateCommentRequest struct {
	Resolved    *bool                   `json:"resolved"`
	Body        *string                 `json:"body"`
	Category    *domain.CommentCategory `json:"category"`
	AnchorLabel *string                 `json:"anchor_label"`
	AnchorX     *float64                `json:"anchor_x"`
	AnchorY     *float64                `json:"anchor_y"`
	AnchorW     *float64                `json:"anchor_w"`
	AnchorH     *float64                `json:"anchor_h"`
	Persistent  *bool                   `json:"persistent"`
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
	if err := decodeJSON(r, &req, 64*1024); err != nil {
		writeError(w, r, err)
		return
	}
	hasAny := req.Resolved != nil || req.Body != nil || req.Category != nil ||
		req.AnchorLabel != nil || req.AnchorX != nil || req.AnchorY != nil ||
		req.AnchorW != nil || req.AnchorH != nil || req.Persistent != nil
	if !hasAny {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "at least one field must be provided"))
		return
	}

	if req.Resolved != nil {
		cmt.Resolved = *req.Resolved
	}
	if req.Body != nil {
		trimmed := strings.TrimSpace(*req.Body)
		if err := domain.ValidateComment(cmt.AuthorName, trimmed, cmt.AnchorX, cmt.AnchorY); err != nil {
			writeError(w, r, err)
			return
		}
		cmt.Body = trimmed
	}
	if req.Category != nil {
		if err := domain.ValidateCommentCategory(*req.Category); err != nil {
			writeError(w, r, err)
			return
		}
		cmt.Category = *req.Category
	}
	if req.AnchorLabel != nil {
		cmt.AnchorLabel = strings.TrimSpace(*req.AnchorLabel)
	}
	if req.AnchorX != nil {
		cmt.AnchorX = req.AnchorX
	}
	if req.AnchorY != nil {
		cmt.AnchorY = req.AnchorY
	}
	if req.AnchorW != nil {
		cmt.AnchorW = req.AnchorW
	}
	if req.AnchorH != nil {
		cmt.AnchorH = req.AnchorH
	}
	if req.Persistent != nil {
		cmt.Persistent = *req.Persistent
	}
	if err := domain.ValidateCommentBox(cmt.AnchorX, cmt.AnchorY, cmt.AnchorW, cmt.AnchorH); err != nil {
		writeError(w, r, err)
		return
	}

	if err := s.store.UpdateComment(ctx, cmt); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "comment.update", "comment", cmt.ID, map[string]any{
		"project_id": proj.ID,
		"resolved":   cmt.Resolved,
		"category":   cmt.Category,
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
