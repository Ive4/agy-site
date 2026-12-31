package server

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/viewer"
	"github.com/devsite/devsite/internal/webhook"
)

type projectDTO struct {
	ID               string              `json:"id"`
	Slug             string              `json:"slug"`
	Name             string              `json:"name"`
	Description      string              `json:"description"`
	Folder           string              `json:"folder"`
	Tags             []string            `json:"tags"`
	DemandStatus     domain.DemandStatus `json:"demand_status"`
	SpecMarkdown     string              `json:"spec_markdown"`
	ActiveVersionID  *string             `json:"active_version_id,omitempty"`
	ActiveVersionNum int                 `json:"active_version_num,omitempty"`
	ActiveVersion    *domain.Version     `json:"active_version,omitempty"`
	ActiveShareCount *int                `json:"active_share_count,omitempty"`
	AccessMode       domain.AccessMode   `json:"access_mode"`
	ExpiresAt        *time.Time          `json:"expires_at,omitempty"`
	LatestURL        string              `json:"latest_url"`
	CreatedAt        time.Time           `json:"created_at"`
	UpdatedAt        time.Time           `json:"updated_at"`
}

func (s *Server) buildProjectDTO(ctx context.Context, p *domain.Project, includeDetails bool) projectDTO {
	tags := p.Tags
	if tags == nil {
		tags = []string{}
	}
	status := p.DemandStatus
	if status == "" {
		status = domain.DemandDraft
	}
	dto := projectDTO{
		ID:              p.ID,
		Slug:            p.Slug,
		Name:            p.Name,
		Description:     p.Description,
		Folder:          p.Folder,
		Tags:            tags,
		DemandStatus:    status,
		SpecMarkdown:    p.SpecMarkdown,
		ActiveVersionID: p.ActiveVersionID,
		AccessMode:      p.AccessMode,
		ExpiresAt:       p.ExpiresAt,
		LatestURL:       viewer.LatestURL(s.cfg.PublicURL, p.Slug),
		CreatedAt:       p.CreatedAt,
		UpdatedAt:       p.UpdatedAt,
	}
	if p.ActiveVersionID != nil && *p.ActiveVersionID != "" {
		if ver, err := s.store.GetVersionByID(ctx, *p.ActiveVersionID); err == nil {
			dto.ActiveVersionNum = ver.VersionNum
			if includeDetails {
				dto.ActiveVersion = ver
			}
		}
	}
	if includeDetails {
		if shares, err := s.store.ListShareLinks(ctx, p.ID); err == nil {
			now := s.nowFunc().UTC()
			cnt := 0
			for _, sh := range shares {
				if !sh.IsRevoked() && !sh.IsExpired(now) {
					cnt++
				}
			}
			dto.ActiveShareCount = &cnt
		}
	}
	return dto
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	q := strings.TrimSpace(qv.Get("query"))
	if q == "" {
		q = strings.TrimSpace(qv.Get("q"))
	}
	folder := strings.TrimSpace(qv.Get("folder"))
	tag := strings.TrimSpace(qv.Get("tag"))
	statusStr := strings.TrimSpace(qv.Get("status"))
	if statusStr == "" {
		statusStr = strings.TrimSpace(qv.Get("demand_status"))
	}
	var demandStatus domain.DemandStatus
	if statusStr != "" && statusStr != "all" {
		demandStatus = domain.DemandStatus(statusStr)
		if err := domain.ValidateDemandStatus(demandStatus); err != nil {
			writeError(w, r, err)
			return
		}
	}

	limit := parseIntQuery(r, "limit", 20, 1, 200)
	offset := parseIntQuery(r, "offset", 0, 0, 0)

	projects, total, err := s.store.ListProjects(r.Context(), store.ListProjectsFilter{
		Query:        q,
		Folder:       folder,
		Tag:          tag,
		DemandStatus: demandStatus,
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}

	folders, tags, err := s.store.ListProjectFacets(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}

	items := make([]projectDTO, 0, len(projects))
	for i := range projects {
		items = append(items, s.buildProjectDTO(r.Context(), &projects[i], false))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":   items,
		"total":   total,
		"limit":   limit,
		"offset":  offset,
		"folders": folders,
		"tags":    tags,
	})
}

type createProjectRequest struct {
	Slug         string              `json:"slug"`
	Name         string              `json:"name"`
	Description  string              `json:"description"`
	Folder       string              `json:"folder"`
	Tags         []string            `json:"tags"`
	DemandStatus domain.DemandStatus `json:"demand_status"`
	SpecMarkdown string              `json:"spec_markdown"`
	AccessMode   domain.AccessMode   `json:"access_mode"`
	Password     string              `json:"password"`
	TTL          string              `json:"ttl"`
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req createProjectRequest
	if err := decodeJSON(r, &req, 64*1024); err != nil {
		writeError(w, r, err)
		return
	}

	slug := strings.TrimSpace(req.Slug)
	if err := domain.ValidateSlug(slug); err != nil {
		writeError(w, r, err)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = slug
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
		if req.Password == "" {
			writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "password is required when access_mode is password"))
			return
		}
		var err error
		pwHash, err = auth.HashPassword(req.Password)
		if err != nil {
			writeError(w, r, err)
			return
		}
	}

	now := s.nowFunc().UTC()
	expiresAt, err := domain.ParseTTL(req.TTL, now)
	if err != nil {
		writeError(w, r, err)
		return
	}

	demandStatus := req.DemandStatus
	if demandStatus == "" {
		demandStatus = domain.DemandDraft
	}
	if err := domain.ValidateDemandStatus(demandStatus); err != nil {
		writeError(w, r, err)
		return
	}

	proj := &domain.Project{
		ID:           idgen.NewID("prj"),
		Slug:         slug,
		Name:         name,
		Description:  strings.TrimSpace(req.Description),
		Folder:       strings.TrimSpace(req.Folder),
		Tags:         domain.NormalizeTags(req.Tags),
		DemandStatus: demandStatus,
		SpecMarkdown: req.SpecMarkdown,
		AccessMode:   accessMode,
		PasswordHash: pwHash,
		ExpiresAt:    expiresAt,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := s.store.CreateProject(r.Context(), proj); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(r.Context())
	s.appendAudit(r.Context(), s.store, p.Actor, "project.create", "project", proj.ID, map[string]any{
		"slug":        proj.Slug,
		"access_mode": proj.AccessMode,
	})

	writeJSON(w, http.StatusCreated, s.buildProjectDTO(r.Context(), proj, true))
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request) {
	proj, err := s.resolveProject(r.Context(), r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.buildProjectDTO(r.Context(), proj, true))
}

type updateProjectRequest struct {
	Name         *string              `json:"name"`
	Description  *string              `json:"description"`
	Folder       *string              `json:"folder"`
	Tags         *[]string            `json:"tags"`
	DemandStatus *domain.DemandStatus `json:"demand_status"`
	SpecMarkdown *string              `json:"spec_markdown"`
	AccessMode   *domain.AccessMode   `json:"access_mode"`
	Password     *string              `json:"password"`
	TTL          *string              `json:"ttl"`
}

func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request) {
	proj, err := s.resolveProject(r.Context(), r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	prevStatus := proj.DemandStatus
	if prevStatus == "" {
		prevStatus = domain.DemandDraft
	}

	var req updateProjectRequest
	if err := decodeJSON(r, &req, 2*1024*1024); err != nil {
		writeError(w, r, err)
		return
	}

	if req.Name != nil {
		if n := strings.TrimSpace(*req.Name); n != "" {
			proj.Name = n
		}
	}
	if req.Description != nil {
		proj.Description = strings.TrimSpace(*req.Description)
	}
	if req.Folder != nil {
		proj.Folder = strings.TrimSpace(*req.Folder)
	}
	if req.Tags != nil {
		proj.Tags = domain.NormalizeTags(*req.Tags)
	}
	if req.DemandStatus != nil {
		if err := domain.ValidateDemandStatus(*req.DemandStatus); err != nil {
			writeError(w, r, err)
			return
		}
		proj.DemandStatus = *req.DemandStatus
	}
	if req.SpecMarkdown != nil {
		proj.SpecMarkdown = *req.SpecMarkdown
	}
	if req.AccessMode != nil {
		if err := domain.ValidateAccessMode(*req.AccessMode); err != nil {
			writeError(w, r, err)
			return
		}
		proj.AccessMode = *req.AccessMode
		if proj.AccessMode == domain.AccessPublic {
			proj.PasswordHash = ""
		}
	}
	if req.Password != nil {
		if *req.Password == "" {
			if proj.AccessMode == domain.AccessPublic {
				proj.PasswordHash = ""
			}
		} else {
			h, err := auth.HashPassword(*req.Password)
			if err != nil {
				writeError(w, r, err)
				return
			}
			proj.PasswordHash = h
		}
	}
	if proj.AccessMode == domain.AccessPassword && proj.PasswordHash == "" {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "password is required when access_mode is password"))
		return
	}
	if req.TTL != nil {
		exp, err := domain.ParseTTL(*req.TTL, s.nowFunc().UTC())
		if err != nil {
			writeError(w, r, err)
			return
		}
		proj.ExpiresAt = exp
	}

	if err := s.store.UpdateProject(r.Context(), proj); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(r.Context())
	s.appendAudit(r.Context(), s.store, p.Actor, "project.update", "project", proj.ID, map[string]any{
		"slug":          proj.Slug,
		"access_mode":   proj.AccessMode,
		"demand_status": proj.DemandStatus,
	})

	if proj.DemandStatus != prevStatus && s.webhooks != nil {
		s.webhooks.Dispatch(r.Context(), webhook.EventStatusChanged, webhook.EventPayload{
			ProjectSlug:  proj.Slug,
			ProjectName:  proj.Name,
			DemandStatus: string(proj.DemandStatus),
			PreviewURL:   viewer.LatestURL(s.cfg.PublicURL, proj.Slug),
			Actor:        p.Actor,
			Summary:      proj.Name + " status changed to " + string(proj.DemandStatus),
			Detail:       "Previous status: " + string(prevStatus),
			Timestamp:    s.nowFunc().UTC(),
		})
	}

	writeJSON(w, http.StatusOK, s.buildProjectDTO(r.Context(), proj, true))
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	proj, err := s.resolveProject(r.Context(), r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.store.DeleteProject(r.Context(), proj.ID); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(r.Context())
	s.appendAudit(r.Context(), s.store, p.Actor, "project.delete", "project", proj.ID, map[string]any{
		"slug": proj.Slug,
	})
	w.WriteHeader(http.StatusNoContent)
}
