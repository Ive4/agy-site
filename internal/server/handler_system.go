package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/version"
)

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uptime := int64(s.nowFunc().UTC().Sub(s.startedAt).Seconds())
	if uptime < 0 {
		uptime = 0
	}

	if err := s.store.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status":         "degraded",
			"mode":           "serve",
			"version":        version.Version,
			"uptime_seconds": uptime,
			"db": map[string]any{
				"status": "error",
			},
		})
		return
	}

	journalMode, err := s.store.JournalMode(ctx)
	if err != nil || journalMode == "" {
		journalMode = "unknown"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"mode":           "serve",
		"version":        version.Version,
		"uptime_seconds": uptime,
		"db": map[string]any{
			"status":       "ok",
			"journal_mode": strings.ToLower(journalMode),
		},
	})
}

type adminGCRequest struct {
	DryRun             bool   `json:"dry_run"`
	GracePeriodSeconds *int64 `json:"grace_period_seconds"`
	GraceSeconds       *int64 `json:"grace_seconds"`
}

func (s *Server) handleAdminGC(w http.ResponseWriter, r *http.Request) {
	var req adminGCRequest
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &req, 16*1024); err != nil {
			writeError(w, r, err)
			return
		}
	}

	grace := s.cfg.GCGracePeriod
	if grace <= 0 {
		grace = 24 * time.Hour
	}
	if req.GracePeriodSeconds != nil {
		if *req.GracePeriodSeconds < 0 {
			writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "grace_period_seconds must be non-negative"))
			return
		}
		grace = time.Duration(*req.GracePeriodSeconds) * time.Second
	} else if req.GraceSeconds != nil {
		if *req.GraceSeconds < 0 {
			writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "grace_seconds must be non-negative"))
			return
		}
		grace = time.Duration(*req.GraceSeconds) * time.Second
	}

	report, err := s.blobs.GC(r.Context(), req.DryRun, grace)
	if err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(r.Context())
	s.appendAudit(r.Context(), s.store, p.Actor, "gc.run", "system", "cas", map[string]any{
		"dry_run":         report.DryRun,
		"grace_seconds":   int64(grace.Seconds()),
		"scanned_blobs":   report.ScannedBlobs,
		"deleted_blobs":   report.DeletedBlobs,
		"reclaimed_bytes": report.ReclaimedBytes,
		"orphan_files":    report.OrphanFiles,
	})

	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleAdminAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := parseIntQuery(r, "limit", 50, 1, 500)
	offset := parseIntQuery(r, "offset", 0, 0, 0)

	items, total, err := s.store.ListAuditLogs(r.Context(), store.ListAuditLogsFilter{
		TargetType: strings.TrimSpace(q.Get("target_type")),
		TargetID:   strings.TrimSpace(q.Get("target_id")),
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}
