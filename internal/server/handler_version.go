package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/viewer"
)

type versionDTO struct {
	domain.Version
	IsActive bool `json:"is_active"`
}

func (s *Server) handleListVersions(w http.ResponseWriter, r *http.Request) {
	proj, err := s.resolveProject(r.Context(), r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	versions, err := s.store.ListVersions(r.Context(), proj.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}

	items := make([]versionDTO, 0, len(versions))
	for _, v := range versions {
		items = append(items, versionDTO{
			Version:  v,
			IsActive: proj.ActiveVersionID != nil && *proj.ActiveVersionID == v.ID,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	proj, err := s.resolveProject(r.Context(), r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	verNum, err := parsePositivePathInt(r, "num")
	if err != nil {
		writeError(w, r, err)
		return
	}

	ver, err := s.store.GetVersionByNum(r.Context(), proj.ID, verNum)
	if err != nil {
		writeError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, versionDTO{
		Version:  *ver,
		IsActive: proj.ActiveVersionID != nil && *proj.ActiveVersionID == ver.ID,
	})
}

func (s *Server) handleListVersionFiles(w http.ResponseWriter, r *http.Request) {
	proj, err := s.resolveProject(r.Context(), r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	verNum, err := parsePositivePathInt(r, "num")
	if err != nil {
		writeError(w, r, err)
		return
	}

	ver, err := s.store.GetVersionByNum(r.Context(), proj.ID, verNum)
	if err != nil {
		writeError(w, r, err)
		return
	}

	files, err := s.store.ListVersionFiles(r.Context(), ver.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"version_id":  ver.ID,
		"version_num": ver.VersionNum,
		"entry_path":  ver.EntryPath,
		"files":       files,
	})
}

func (s *Server) handleRollbackVersion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	targetNum, err := parsePositivePathInt(r, "num")
	if err != nil {
		writeError(w, r, err)
		return
	}

	targetVer, err := s.store.GetVersionByNum(ctx, proj.ID, targetNum)
	if err != nil {
		writeError(w, r, err)
		return
	}

	prevNum := 0
	if proj.ActiveVersionID != nil && *proj.ActiveVersionID != "" {
		if prev, err := s.store.GetVersionByID(ctx, *proj.ActiveVersionID); err == nil {
			prevNum = prev.VersionNum
		}
	}

	p := principalFromContext(ctx)
	if err := s.store.Tx(ctx, func(tx store.Store) error {
		if err := tx.SetActiveVersion(ctx, proj.ID, targetVer.ID); err != nil {
			return err
		}
		s.appendAudit(ctx, tx, p.Actor, "project.rollback", "project", proj.ID, map[string]any{
			"slug":                 proj.Slug,
			"previous_version_num": prevNum,
			"active_version_num":   targetVer.VersionNum,
			"active_version_id":    targetVer.ID,
		})
		return nil
	}); err != nil {
		writeError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"project_slug":         proj.Slug,
		"previous_version_num": prevNum,
		"active_version_num":   targetVer.VersionNum,
		"active_version_id":    targetVer.ID,
		"latest_url":           viewer.LatestURL(s.cfg.PublicURL, proj.Slug),
	})
}

func (s *Server) handleDeleteVersion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	verNum, err := parsePositivePathInt(r, "num")
	if err != nil {
		writeError(w, r, err)
		return
	}

	ver, err := s.store.GetVersionByNum(ctx, proj.ID, verNum)
	if err != nil {
		writeError(w, r, err)
		return
	}

	force := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("force")), "true")
	var released []string
	if force {
		released, err = s.store.DeleteVersionForce(ctx, ver.ID)
	} else {
		released, err = s.store.DeleteVersion(ctx, ver.ID)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "version.delete", "version", ver.ID, map[string]any{
		"project_id":        proj.ID,
		"slug":              proj.Slug,
		"version_num":       ver.VersionNum,
		"force":             force,
		"released_blobs_ct": len(released),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetBlob(w http.ResponseWriter, r *http.Request) {
	sha := strings.ToLower(strings.TrimSpace(r.PathValue("sha256")))
	if err := domain.ValidateSHA256(sha); err != nil {
		writeError(w, r, err)
		return
	}

	ctx := r.Context()
	rc, _, err := s.blobs.Open(ctx, sha)
	if err != nil {
		writeError(w, r, err)
		return
	}
	defer rc.Close()

	ct := "application/octet-stream"
	if meta, err := s.store.GetBlob(ctx, sha); err == nil && meta.ContentType != "" {
		ct = meta.ContentType
	}

	// Never execute HTML/SVG/JS inline on the Admin origin: downgrade to text/plain or attachment.
	if mimeutil.IsBrowserExecutable(ct) {
		ct = "text/plain; charset=utf-8"
	}

	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, immutable")
	h.Set("ETag", `"`+sha+`"`)
	h.Set("Content-Type", ct)
	if ct == "application/octet-stream" {
		h.Set("Content-Disposition", "attachment")
	}

	http.ServeContent(w, r, sha, time.Time{}, rc)
}
