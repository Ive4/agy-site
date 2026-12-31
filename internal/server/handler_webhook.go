package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
)

type webhookDTO struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	URL       string                 `json:"url"`
	Provider  domain.WebhookProvider `json:"provider"`
	Events    []string               `json:"events"`
	HasSecret bool                   `json:"has_secret"`
	Enabled   bool                   `json:"enabled"`
	CreatedAt time.Time              `json:"created_at"`
	UpdatedAt time.Time              `json:"updated_at"`
}

func toWebhookDTO(w domain.Webhook) webhookDTO {
	events := w.Events
	if events == nil {
		events = []string{}
	}
	return webhookDTO{
		ID:        w.ID,
		Name:      w.Name,
		URL:       w.URL,
		Provider:  w.Provider,
		Events:    events,
		HasSecret: w.Secret != "",
		Enabled:   w.Enabled,
		CreatedAt: w.CreatedAt,
		UpdatedAt: w.UpdatedAt,
	}
}

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListWebhooks(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	dtos := make([]webhookDTO, 0, len(items))
	for _, wh := range items {
		dtos = append(dtos, toWebhookDTO(wh))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": dtos,
	})
}

type createWebhookRequest struct {
	Name     string                 `json:"name"`
	URL      string                 `json:"url"`
	Provider domain.WebhookProvider `json:"provider"`
	Events   []string               `json:"events"`
	Secret   string                 `json:"secret"`
	Enabled  *bool                  `json:"enabled"`
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	var req createWebhookRequest
	if err := decodeJSON(r, &req, 64*1024); err != nil {
		writeError(w, r, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "webhook name is required"))
		return
	}
	provider := req.Provider
	if provider == "" {
		provider = domain.WebhookGeneric
	}
	if err := domain.ValidateWebhookProvider(provider); err != nil {
		writeError(w, r, err)
		return
	}
	if err := domain.ValidateWebhookURL(req.URL); err != nil {
		writeError(w, r, err)
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	now := s.nowFunc().UTC()
	wh := &domain.Webhook{
		ID:        idgen.NewID("whk"),
		Name:      name,
		URL:       strings.TrimSpace(req.URL),
		Provider:  provider,
		Events:    req.Events,
		Secret:    req.Secret,
		Enabled:   enabled,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.CreateWebhook(r.Context(), wh); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(r.Context())
	s.appendAudit(r.Context(), s.store, p.Actor, "webhook.create", "webhook", wh.ID, map[string]any{
		"name":     wh.Name,
		"provider": wh.Provider,
		"enabled":  wh.Enabled,
	})
	writeJSON(w, http.StatusCreated, toWebhookDTO(*wh))
}

type updateWebhookRequest struct {
	Name     *string                 `json:"name"`
	URL      *string                 `json:"url"`
	Provider *domain.WebhookProvider `json:"provider"`
	Events   *[]string               `json:"events"`
	Secret   *string                 `json:"secret"`
	Enabled  *bool                   `json:"enabled"`
}

func (s *Server) handleUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	wh, err := s.store.GetWebhookByID(ctx, id)
	if err != nil {
		writeError(w, r, err)
		return
	}

	var req updateWebhookRequest
	if err := decodeJSON(r, &req, 64*1024); err != nil {
		writeError(w, r, err)
		return
	}
	if req.Name != nil {
		if n := strings.TrimSpace(*req.Name); n != "" {
			wh.Name = n
		}
	}
	if req.URL != nil {
		u := strings.TrimSpace(*req.URL)
		if err := domain.ValidateWebhookURL(u); err != nil {
			writeError(w, r, err)
			return
		}
		wh.URL = u
	}
	if req.Provider != nil {
		if err := domain.ValidateWebhookProvider(*req.Provider); err != nil {
			writeError(w, r, err)
			return
		}
		wh.Provider = *req.Provider
	}
	if req.Events != nil {
		wh.Events = *req.Events
	}
	if req.Secret != nil {
		wh.Secret = *req.Secret
	}
	if req.Enabled != nil {
		wh.Enabled = *req.Enabled
	}

	if err := s.store.UpdateWebhook(ctx, wh); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "webhook.update", "webhook", wh.ID, map[string]any{
		"name":     wh.Name,
		"provider": wh.Provider,
		"enabled":  wh.Enabled,
	})
	writeJSON(w, http.StatusOK, toWebhookDTO(*wh))
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.store.DeleteWebhook(ctx, id); err != nil {
		writeError(w, r, err)
		return
	}
	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "webhook.delete", "webhook", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestWebhook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := strings.TrimSpace(r.PathValue("id"))
	wh, err := s.store.GetWebhookByID(ctx, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if s.webhooks == nil {
		writeError(w, r, domain.NewError(domain.ErrInternal, "webhook dispatcher is unavailable"))
		return
	}
	if err := s.webhooks.SendTest(ctx, *wh); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
	})
}
