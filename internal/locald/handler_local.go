package locald

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/devsite/devsite/internal/version"
	"github.com/devsite/devsite/web"
)

// LocalProjectView is the API DTO returned for locald-managed prototype projects.
type LocalProjectView struct {
	ID                   string            `json:"id"`
	Name                 string            `json:"name"`
	DirPath              string            `json:"dir_path"`
	EntryPath            string            `json:"entry_path"`
	SourceType           domain.SourceType `json:"source_type"`
	PreviewURL           string            `json:"preview_url"`
	ProjectSlug          string            `json:"project_slug,omitempty"`
	LastRemoteURL        string            `json:"last_remote_url,omitempty"`
	LastPublishedVersion int               `json:"last_published_version,omitempty"`
	LastPublishedAt      *time.Time        `json:"last_published_at,omitempty"`
	Watching             bool              `json:"watching"`
}

func (d *Daemon) buildHandler() http.Handler {
	mux := http.NewServeMux()

	// Health checks
	mux.HandleFunc("GET /api/v1/local/healthz", d.handleHealthz)
	mux.HandleFunc("GET /api/v1/healthz", d.handleHealthz)

	// Local projects CRUD
	mux.HandleFunc("GET /api/v1/local/projects", d.handleListProjects)
	mux.HandleFunc("POST /api/v1/local/projects", d.handleCreateProject)
	mux.HandleFunc("DELETE /api/v1/local/projects/{id}", d.handleDeleteProject)

	// Local publish & job inspection
	mux.HandleFunc("POST /api/v1/local/publish", d.handlePublish)
	mux.HandleFunc("GET /api/v1/local/jobs/{id}", d.handleGetJob)

	// SSE event stream
	mux.Handle("GET /api/v1/local/events", d.broker)

	// Local static preview with live-reload HTML injection
	mux.HandleFunc("GET /preview/{id}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/preview/"+r.PathValue("id")+"/", http.StatusFound)
	})
	mux.HandleFunc("GET /preview/{id}/{path...}", func(w http.ResponseWriter, r *http.Request) {
		d.ServePreview(w, r, r.PathValue("id"))
	})
	mux.HandleFunc("HEAD /preview/{id}/{path...}", func(w http.ResponseWriter, r *http.Request) {
		d.ServePreview(w, r, r.PathValue("id"))
	})

	// Embedded Admin UI with <meta name="devsite-mode" content="local">
	adminHandler := d.buildAdminUIHandler()
	mux.Handle("/admin/", adminHandler)
	mux.HandleFunc("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusFound)
	})
	mux.Handle("/", adminHandler)

	return SecurityMiddleware(SecurityOptions{AllowLAN: d.cfg.AllowLAN}, mux)
}

func (d *Daemon) handleHealthz(w http.ResponseWriter, r *http.Request) {
	dbStatus := "ok"
	statusCode := http.StatusOK
	if d.store != nil {
		if err := d.store.Ping(r.Context()); err != nil {
			dbStatus = "error"
			statusCode = http.StatusServiceUnavailable
		}
	}
	writeLocalJSON(w, statusCode, map[string]any{
		"status":         map[bool]string{true: "ok", false: "degraded"}[statusCode == http.StatusOK],
		"mode":           "local",
		"version":        version.Version,
		"pid":            os.Getpid(),
		"addr":           d.Addr(),
		"base_url":       d.BaseURL(),
		"uptime_seconds": int64(time.Since(d.startedAt).Seconds()),
		"db": map[string]any{
			"status": dbStatus,
		},
	})
}

func (d *Daemon) handleListProjects(w http.ResponseWriter, r *http.Request) {
	items, err := d.List(r.Context())
	if err != nil {
		writeLocalError(w, err)
		return
	}
	writeLocalJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

type registerProjectRequest struct {
	DirPath string `json:"dir_path"`
	Name    string `json:"name,omitempty"`
	Watch   *bool  `json:"watch,omitempty"`
}

func (d *Daemon) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var req registerProjectRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeLocalError(w, domain.WrapError(domain.ErrInvalidRequest, "invalid JSON body", err))
		return
	}
	if strings.TrimSpace(req.DirPath) == "" {
		writeLocalError(w, domain.NewError(domain.ErrInvalidRequest, "dir_path is required"))
		return
	}

	watch := true
	if req.Watch != nil {
		watch = *req.Watch
	}

	proj, err := d.registerWithOptions(r.Context(), req.DirPath, req.Name, watch)
	if err != nil {
		writeLocalError(w, err)
		return
	}
	writeLocalJSON(w, http.StatusCreated, proj)
}

func (d *Daemon) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeLocalError(w, domain.NewError(domain.ErrInvalidRequest, "project id is required"))
		return
	}
	if err := d.Unregister(r.Context(), id); err != nil {
		writeLocalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type localPublishRequest struct {
	LocalID      string            `json:"local_id"`
	ProjectSlug  string            `json:"project_slug,omitempty"`
	ProjectName  string            `json:"project_name,omitempty"`
	Remote       string            `json:"remote,omitempty"`
	Entry        string            `json:"entry,omitempty"`
	Label        string            `json:"label,omitempty"`
	Changelog    string            `json:"changelog,omitempty"`
	AccessMode   domain.AccessMode `json:"access_mode,omitempty"`
	Password     string            `json:"password,omitempty"`
	TTL          string            `json:"ttl,omitempty"`
	SkipBuild    bool              `json:"skip_build,omitempty"`
	ForceArchive bool              `json:"force_archive,omitempty"`
	Sync         bool              `json:"sync,omitempty"`
}

func (d *Daemon) handlePublish(w http.ResponseWriter, r *http.Request) {
	var req localPublishRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeLocalError(w, domain.WrapError(domain.ErrInvalidRequest, "invalid JSON body", err))
		return
	}
	if strings.TrimSpace(req.LocalID) == "" {
		writeLocalError(w, domain.NewError(domain.ErrInvalidRequest, "local_id is required"))
		return
	}

	proj, err := d.store.GetLocalProjectByID(r.Context(), req.LocalID)
	if err != nil {
		writeLocalError(w, err)
		return
	}

	pubOpts := publisher.PublishOptions{
		TargetDir:    proj.DirPath,
		ProjectSlug:  req.ProjectSlug,
		ProjectName:  req.ProjectName,
		Remote:       req.Remote,
		Entry:        req.Entry,
		Label:        req.Label,
		Changelog:    req.Changelog,
		AccessMode:   req.AccessMode,
		Password:     req.Password,
		TTL:          req.TTL,
		SkipBuild:    req.SkipBuild,
		ForceArchive: req.ForceArchive,
	}

	if req.Sync {
		job, err := d.queue.PublishSync(r.Context(), proj, pubOpts)
		if err != nil {
			writeLocalError(w, err)
			return
		}
		writeLocalJSON(w, http.StatusOK, job)
		return
	}

	job, err := d.queue.Enqueue(d.baseCtx(), proj, pubOpts)
	if err != nil {
		writeLocalError(w, err)
		return
	}
	baseURL := d.BaseURL()
	eventsURL := fmt.Sprintf("%s/api/v1/local/events?job_id=%s", baseURL, job.ID)
	writeLocalJSON(w, http.StatusAccepted, map[string]any{
		"job_id":     job.ID,
		"status":     job.Status,
		"events_url": eventsURL,
	})
}

func (d *Daemon) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	job, ok := d.queue.GetJob(id)
	if !ok {
		writeLocalError(w, domain.NewError(domain.ErrProjectNotFound, "publish job not found"))
		return
	}
	writeLocalJSON(w, http.StatusOK, job)
}

func (d *Daemon) buildAdminUIHandler() http.Handler {
	adminFS, err := web.AdminDistFS()
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "admin UI assets unavailable", http.StatusInternalServerError)
		})
	}

	rawIndex, _ := fs.ReadFile(adminFS, "index.html")
	injectedIndex := injectLocalModeMeta(rawIndex)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		reqPath := strings.TrimPrefix(r.URL.Path, "/admin")
		reqPath = strings.TrimPrefix(reqPath, "/")
		if reqPath == "" || reqPath == "index.html" {
			serveAdminIndex(w, r, injectedIndex)
			return
		}

		clean := path.Clean(reqPath)
		if strings.HasPrefix(clean, "..") {
			http.NotFound(w, r)
			return
		}

		data, err := fs.ReadFile(adminFS, clean)
		if err != nil {
			// SPA fallback to index.html for client-side routes under / or /admin/.
			serveAdminIndex(w, r, injectedIndex)
			return
		}

		ct := mimeutil.DetectContentType(clean)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	})
}

func serveAdminIndex(w http.ResponseWriter, r *http.Request, html []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Length", strconv.Itoa(len(html)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(html)
	}
}

func injectLocalModeMeta(html []byte) []byte {
	const metaTag = `<meta name="devsite-mode" content="local" />`
	lower := bytes.ToLower(html)
	headStart := bytes.Index(lower, []byte("<head>"))
	headEnd := bytes.Index(lower, []byte("</head>"))
	if headStart >= 0 && headEnd > headStart {
		headSection := lower[headStart:headEnd]
		if bytes.Contains(headSection, []byte(`<meta name="devsite-mode"`)) {
			return html
		}
		insertAt := headStart + len("<head>")
		out := make([]byte, 0, len(html)+len(metaTag)+2)
		out = append(out, html[:insertAt]...)
		out = append(out, '\n')
		out = append(out, []byte(metaTag)...)
		out = append(out, html[insertAt:]...)
		return out
	}
	if headEnd >= 0 {
		out := make([]byte, 0, len(html)+len(metaTag)+2)
		out = append(out, html[:headEnd]...)
		out = append(out, []byte(metaTag)...)
		out = append(out, '\n')
		out = append(out, html[headEnd:]...)
		return out
	}
	return append([]byte(metaTag+"\n"), html...)
}
