package viewer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/analyzer"
	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/storage"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/web"
)

// VersionSummary is a safe, non-sensitive version item exposed to the Viewer Shell.
type VersionSummary struct {
	VersionNum int       `json:"version_num"`
	Label      string    `json:"label,omitempty"`
	IsActive   bool      `json:"is_active"`
	CreatedAt  time.Time `json:"created_at"`
}

// BootstrapConfig is serialized into `<meta name="devsite-viewer">` inside the Viewer Shell HTML.
type BootstrapConfig struct {
	Slug            string           `json:"slug,omitempty"`
	ProjectName     string           `json:"projectName,omitempty"`
	Version         int              `json:"version,omitempty"`
	VersionID       string           `json:"versionId,omitempty"`
	Versions        []VersionSummary `json:"versions,omitempty"`
	IframeSrc       string           `json:"iframeSrc,omitempty"`
	SandboxAttr     string           `json:"sandboxAttr,omitempty"`
	AccessMode      string           `json:"accessMode,omitempty"`
	IsShareLink     bool             `json:"isShareLink,omitempty"`
	ShareToken      string           `json:"shareToken,omitempty"`
	Locked          bool             `json:"locked,omitempty"`
	Expired         bool             `json:"expired,omitempty"`
	NotFound        bool             `json:"notFound,omitempty"`
	CommentsEnabled bool             `json:"commentsEnabled"`
	IsolationMode   string           `json:"isolationMode,omitempty"`
	IsAdmin         bool             `json:"isAdmin,omitempty"`
}

// PublicMetaResponse is the JSON payload returned by `GET /api/v1/public/meta`.
type PublicMetaResponse struct {
	Slug            string                 `json:"slug,omitempty"`
	ProjectName     string                 `json:"project_name,omitempty"`
	DemandStatus    string                 `json:"demand_status,omitempty"`
	Folder          string                 `json:"folder,omitempty"`
	Tags            []string               `json:"tags,omitempty"`
	SpecMarkdown    string                 `json:"spec_markdown,omitempty"`
	VersionNum      int                    `json:"version_num,omitempty"`
	VersionID       string                 `json:"version_id,omitempty"`
	Versions        []VersionSummary       `json:"versions,omitempty"`
	Pages           []analyzer.PageEntry   `json:"pages,omitempty"`
	Docs            []analyzer.DocEntry    `json:"docs,omitempty"`
	Assets          []analyzer.AssetEntry  `json:"assets,omitempty"`
	DesignTokens    *analyzer.DesignTokens `json:"design_tokens,omitempty"`
	IframeSrc       string                 `json:"iframe_src,omitempty"`
	SandboxURL      string                 `json:"sandbox_url,omitempty"`
	SandboxAttr     string                 `json:"sandbox_attr,omitempty"`
	AccessMode      string                 `json:"access_mode,omitempty"`
	IsShareLink     bool                   `json:"is_share_link,omitempty"`
	ShareToken      string                 `json:"share_token,omitempty"`
	Locked          bool                   `json:"locked"`
	Expired         bool                   `json:"expired"`
	CommentsEnabled bool                   `json:"comments_enabled"`
	CommentCount    int                    `json:"comment_count,omitempty"`
	IsolationMode   string                 `json:"isolation_mode"`
	IsAdmin         bool                   `json:"is_admin,omitempty"`
	CanEditSpecs    bool                   `json:"can_edit_specs,omitempty"`
}

// Viewer serves the visitor preview shell (/s/, /l/), sandboxed prototype assets (/raw/ and preview subdomains),
// and the public metadata endpoint (/api/v1/public/meta).
type Viewer struct {
	cfg          config.ServerConfig
	store        store.Store
	blobs        storage.BlobStorage
	accessSigner *auth.AccessSigner
	sessionMgr   *auth.SessionManager
	viewerHTML   []byte
	nowFunc      func() time.Time
}

// New initializes a Viewer with embedded viewer shell HTML.
func New(
	cfg config.ServerConfig,
	st store.Store,
	bs storage.BlobStorage,
	accessSigner *auth.AccessSigner,
	sessionMgr *auth.SessionManager,
) (*Viewer, error) {
	if st == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "viewer requires non-nil store")
	}
	if bs == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "viewer requires non-nil blob storage")
	}

	distFS, err := web.ViewerDistFS()
	if err != nil {
		return nil, fmt.Errorf("load viewer dist fs: %w", err)
	}
	indexBytes, err := fs.ReadFile(distFS, "index.html")
	if err != nil {
		return nil, fmt.Errorf("read embedded viewer index.html: %w", err)
	}

	return &Viewer{
		cfg:          cfg,
		store:        st,
		blobs:        bs,
		accessSigner: accessSigner,
		sessionMgr:   sessionMgr,
		viewerHTML:   indexBytes,
		nowFunc:      func() time.Time { return time.Now().UTC() },
	}, nil
}

// SetNowFunc overrides the clock (intended for unit tests).
func (v *Viewer) SetNowFunc(fn func() time.Time) {
	if fn != nil {
		v.nowFunc = fn
	}
}

// RegisterRoutes mounts all viewer and raw sandbox routes onto mux.
func (v *Viewer) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /s/{slug}", v.handleSlugRedirect)
	mux.HandleFunc("GET /s/{slug}/", v.handleProjectShell)
	mux.HandleFunc("GET /s/{slug}/v/{version}", v.handleVersionRedirect)
	mux.HandleFunc("GET /s/{slug}/v/{version}/", v.handleVersionShell)
	mux.HandleFunc("GET /l/{shareToken}", v.handleShareShell)

	mux.HandleFunc("GET /raw/{slug}/v/{version}", v.handleRaw)
	mux.HandleFunc("GET /raw/{slug}/v/{version}/{path...}", v.handleRaw)
	mux.HandleFunc("HEAD /raw/{slug}/v/{version}", v.handleRaw)
	mux.HandleFunc("HEAD /raw/{slug}/v/{version}/{path...}", v.handleRaw)

	mux.HandleFunc("GET /api/v1/public/meta", v.handlePublicMeta)
}

// ServeSubdomain handles requests whose Host matches `<slug>--v<ver>.<previewDomain>`.
// Returns true if the request targeted a preview subdomain and was handled; false otherwise.
// Subdomain requests ONLY serve static read-only prototype assets and reject /admin/ and /api/.
func (v *Viewer) ServeSubdomain(w http.ResponseWriter, r *http.Request) bool {
	slug, verNum, ok := ParsePreviewHost(r.Host, v.cfg.PreviewDomain)
	if !ok {
		return false
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		ApplyRawSecurityHeaders(w, SandboxHeaderConfig{
			SubdomainMode:   true,
			PublicOrigin:    v.cfg.PublicURL,
			AllowFrameEmbed: v.cfg.AllowFrameEmbed,
		})
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return true
	}

	if HasRawPathTraversal(r) {
		ApplyRawSecurityHeaders(w, SandboxHeaderConfig{
			SubdomainMode:   true,
			PublicOrigin:    v.cfg.PublicURL,
			AllowFrameEmbed: v.cfg.AllowFrameEmbed,
		})
		http.Error(w, "invalid path", http.StatusBadRequest)
		return true
	}

	// Defense-in-depth: never expose admin, API, or MCP paths on preview subdomains.
	reqPath := r.URL.Path
	if strings.HasPrefix(reqPath, "/admin/") || reqPath == "/admin" || strings.HasPrefix(reqPath, "/api/") || reqPath == "/mcp" || strings.HasPrefix(reqPath, "/mcp/") {
		ApplyRawSecurityHeaders(w, SandboxHeaderConfig{
			SubdomainMode:   true,
			PublicOrigin:    v.cfg.PublicURL,
			AllowFrameEmbed: v.cfg.AllowFrameEmbed,
		})
		http.Error(w, "not found", http.StatusNotFound)
		return true
	}

	shareToken := strings.TrimSpace(r.URL.Query().Get("share_token"))
	outcome, err := v.EvaluateProjectAccess(r.Context(), r, slug, verNum, shareToken)
	if err != nil {
		ApplyRawSecurityHeaders(w, SandboxHeaderConfig{
			SubdomainMode:   true,
			PublicOrigin:    v.cfg.PublicURL,
			AllowFrameEmbed: v.cfg.AllowFrameEmbed,
		})
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return true
	}

	relPath := strings.TrimPrefix(reqPath, "/")
	v.serveRawContent(w, r, outcome, relPath, true)
	return true
}

func (v *Viewer) handleSlugRedirect(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	target := "/s/" + slug + "/"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (v *Viewer) handleVersionRedirect(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	ver := r.PathValue("version")
	target := "/s/" + slug + "/v/" + ver + "/"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (v *Viewer) handleProjectShell(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	outcome, err := v.EvaluateProjectAccess(r.Context(), r, slug, 0, "")
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	v.renderShellOutcome(w, r, outcome, false, "")
}

func (v *Viewer) handleVersionShell(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	verNum, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || verNum <= 0 {
		v.renderShell(w, http.StatusNotFound, BootstrapConfig{
			NotFound:      true,
			IsolationMode: IsolationModeName(v.cfg.PreviewDomain),
		})
		return
	}
	outcome, err := v.EvaluateProjectAccess(r.Context(), r, slug, verNum, "")
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	v.renderShellOutcome(w, r, outcome, false, "")
}

func (v *Viewer) handleShareShell(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("shareToken")
	outcome, err := v.EvaluateShareAccess(r.Context(), r, token)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if outcome.Allowed && outcome.ShareLink != nil {
		_ = v.store.IncrementShareLinkView(r.Context(), outcome.ShareLink.ID)
	}
	v.renderShellOutcome(w, r, outcome, true, token)
}

func (v *Viewer) handleRaw(w http.ResponseWriter, r *http.Request) {
	if HasRawPathTraversal(r) {
		ApplyRawSecurityHeaders(w, SandboxHeaderConfig{PublicOrigin: v.cfg.PublicURL, AllowFrameEmbed: v.cfg.AllowFrameEmbed})
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}

	slug := r.PathValue("slug")
	verNum, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || verNum <= 0 {
		ApplyRawSecurityHeaders(w, SandboxHeaderConfig{PublicOrigin: v.cfg.PublicURL, AllowFrameEmbed: v.cfg.AllowFrameEmbed})
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	shareToken := strings.TrimSpace(r.URL.Query().Get("share_token"))
	outcome, err := v.EvaluateProjectAccess(r.Context(), r, slug, verNum, shareToken)
	if err != nil {
		ApplyRawSecurityHeaders(w, SandboxHeaderConfig{PublicOrigin: v.cfg.PublicURL, AllowFrameEmbed: v.cfg.AllowFrameEmbed})
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	rawPath := r.PathValue("path")
	v.serveRawContent(w, r, outcome, rawPath, false)
}

func (v *Viewer) renderShellOutcome(w http.ResponseWriter, r *http.Request, outcome *GateOutcome, isShare bool, shareToken string) {
	isoMode := IsolationModeName(v.cfg.PreviewDomain)
	isAdmin := v.isAdminSession(r)

	if outcome.Expired {
		cfg := BootstrapConfig{
			Expired:       true,
			IsShareLink:   isShare,
			ShareToken:    shareToken,
			IsolationMode: isoMode,
			IsAdmin:       isAdmin,
		}
		if outcome.Project != nil {
			cfg.Slug = outcome.Project.Slug
			cfg.ProjectName = outcome.Project.Name
		}
		v.renderShell(w, http.StatusGone, cfg)
		return
	}

	if outcome.Revoked || outcome.NotFound || outcome.Project == nil || outcome.Version == nil {
		v.renderShell(w, http.StatusNotFound, BootstrapConfig{
			NotFound:      true,
			IsShareLink:   isShare,
			ShareToken:    shareToken,
			IsolationMode: isoMode,
			IsAdmin:       isAdmin,
		})
		return
	}

	if outcome.Locked || !outcome.Allowed {
		v.renderShell(w, http.StatusOK, BootstrapConfig{
			Slug:            outcome.Project.Slug,
			ProjectName:     outcome.Project.Name,
			AccessMode:      string(outcome.AccessMode),
			IsShareLink:     isShare,
			ShareToken:      shareToken,
			Locked:          true,
			CommentsEnabled: false,
			IsolationMode:   isoMode,
			IsAdmin:         isAdmin,
		})
		return
	}

	versions := v.loadVersionSummaries(r.Context(), outcome.Project, isShare)
	iframeSrc := IframeSrc(
		v.cfg.PublicURL,
		v.cfg.PreviewDomain,
		outcome.Project.Slug,
		outcome.Version.VersionNum,
		outcome.Version.EntryPath,
		shareToken,
		outcome.AccessToken,
	)

	v.renderShell(w, http.StatusOK, BootstrapConfig{
		Slug:            outcome.Project.Slug,
		ProjectName:     outcome.Project.Name,
		Version:         outcome.Version.VersionNum,
		VersionID:       outcome.Version.ID,
		Versions:        versions,
		IframeSrc:       iframeSrc,
		SandboxAttr:     SandboxAttrForMode(v.cfg.PreviewDomain),
		AccessMode:      string(outcome.AccessMode),
		IsShareLink:     isShare,
		ShareToken:      shareToken,
		Locked:          false,
		CommentsEnabled: true,
		IsolationMode:   isoMode,
		IsAdmin:         isAdmin,
	})
}

func (v *Viewer) renderShell(w http.ResponseWriter, statusCode int, cfg BootstrapConfig) {
	ApplyShellSecurityHeaders(w, v.cfg.AllowFrameEmbed)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	injected := injectViewerBootstrap(v.viewerHTML, cfg)
	w.WriteHeader(statusCode)
	_, _ = w.Write(injected)
}

func (v *Viewer) handlePublicMeta(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	shareToken := strings.TrimSpace(q.Get("share_token"))
	slug := strings.TrimSpace(q.Get("slug"))
	verStr := strings.TrimSpace(q.Get("version"))

	if shareToken == "" && slug == "" {
		writeViewerError(w, domain.NewError(domain.ErrInvalidRequest, "either slug or share_token is required"))
		return
	}

	var (
		outcome *GateOutcome
		err     error
		isShare bool
	)

	if shareToken != "" {
		isShare = true
		outcome, err = v.EvaluateShareAccess(r.Context(), r, shareToken)
	} else {
		verNum := 0
		if verStr != "" {
			verNum, err = strconv.Atoi(verStr)
			if err != nil || verNum <= 0 {
				writeViewerError(w, domain.NewError(domain.ErrInvalidRequest, "version must be a positive integer"))
				return
			}
		}
		outcome, err = v.EvaluateProjectAccess(r.Context(), r, slug, verNum, "")
	}
	if err != nil {
		writeViewerError(w, err)
		return
	}

	if outcome.Expired {
		writeViewerError(w, domain.NewError(domain.ErrProjectExpired, "project or share link has expired"))
		return
	}
	if outcome.Revoked {
		writeViewerError(w, domain.NewError(domain.ErrShareNotFound, "share link has been revoked"))
		return
	}
	if outcome.NotFound || outcome.Project == nil || outcome.Version == nil {
		if isShare {
			writeViewerError(w, domain.NewError(domain.ErrShareNotFound, "share link not found"))
		} else {
			writeViewerError(w, domain.NewError(domain.ErrProjectNotFound, "project or version not found"))
		}
		return
	}

	isoMode := IsolationModeName(v.cfg.PreviewDomain)
	isAdmin := v.isAdminSession(r)

	// When locked, return ONLY minimal non-sensitive gate metadata (never leak versions, iframeSrc, or comments).
	if outcome.Locked || !outcome.Allowed {
		writeViewerJSON(w, http.StatusOK, PublicMetaResponse{
			Slug:            outcome.Project.Slug,
			ProjectName:     outcome.Project.Name,
			AccessMode:      string(outcome.AccessMode),
			IsShareLink:     isShare,
			ShareToken:      shareToken,
			Locked:          true,
			Expired:         false,
			CommentsEnabled: false,
			IsolationMode:   isoMode,
			IsAdmin:         isAdmin,
		})
		return
	}

	versions := v.loadVersionSummaries(r.Context(), outcome.Project, isShare)
	_, commentCount, _ := v.store.ListComments(r.Context(), outcome.Project.ID, store.ListCommentsFilter{
		VersionID:        outcome.Version.ID,
		IncludeInherited: true,
		Limit:            1,
	})

	var sm *analyzer.SiteMap
	if files, err := v.store.ListVersionFiles(r.Context(), outcome.Version.ID); err == nil {
		pageSpecs, _ := v.store.ListPageSpecs(r.Context(), outcome.Project.ID)
		sm, _ = analyzer.BuildSiteMap(r.Context(), files, func(ctx context.Context, sha string) ([]byte, error) {
			rc, _, openErr := v.blobs.Open(ctx, sha)
			if openErr != nil {
				return nil, openErr
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 2<<20))
		}, outcome.Version.EntryPath, pageSpecs)
	}

	iframeSrc := IframeSrc(
		v.cfg.PublicURL,
		v.cfg.PreviewDomain,
		outcome.Project.Slug,
		outcome.Version.VersionNum,
		outcome.Version.EntryPath,
		shareToken,
		outcome.AccessToken,
	)
	sandboxURL := SandboxURL(
		v.cfg.PublicURL,
		v.cfg.PreviewDomain,
		outcome.Project.Slug,
		outcome.Version.VersionNum,
		outcome.Version.EntryPath,
	)

	resp := PublicMetaResponse{
		Slug:            outcome.Project.Slug,
		ProjectName:     outcome.Project.Name,
		DemandStatus:    string(outcome.Project.DemandStatus),
		Folder:          outcome.Project.Folder,
		Tags:            outcome.Project.Tags,
		SpecMarkdown:    outcome.Project.SpecMarkdown,
		VersionNum:      outcome.Version.VersionNum,
		VersionID:       outcome.Version.ID,
		Versions:        versions,
		IframeSrc:       iframeSrc,
		SandboxURL:      sandboxURL,
		SandboxAttr:     SandboxAttrForMode(v.cfg.PreviewDomain),
		AccessMode:      string(outcome.AccessMode),
		IsShareLink:     isShare,
		ShareToken:      shareToken,
		Locked:          false,
		Expired:         false,
		CommentsEnabled: true,
		CommentCount:    commentCount,
		IsolationMode:   isoMode,
		IsAdmin:         isAdmin,
		CanEditSpecs:    isAdmin,
	}
	if sm != nil {
		resp.Pages = sm.Pages
		resp.Docs = sm.Docs
		resp.Assets = sm.Assets
		dt := sm.DesignTokens
		resp.DesignTokens = &dt
	}

	writeViewerJSON(w, http.StatusOK, resp)
}

func (v *Viewer) loadVersionSummaries(ctx context.Context, proj *domain.Project, isShare bool) []VersionSummary {
	if isShare || proj == nil {
		return nil
	}
	list, err := v.store.ListVersions(ctx, proj.ID)
	if err != nil {
		return nil
	}
	out := make([]VersionSummary, 0, len(list))
	for _, ver := range list {
		isActive := proj.ActiveVersionID != nil && *proj.ActiveVersionID == ver.ID
		out = append(out, VersionSummary{
			VersionNum: ver.VersionNum,
			Label:      ver.Label,
			IsActive:   isActive,
			CreatedAt:  ver.CreatedAt,
		})
	}
	return out
}

// injectViewerBootstrap injects a safely HTML-escaped `<meta name="devsite-viewer">` tag
// into DevSite's own Viewer Shell HTML. Prototype HTML under /raw/ is NEVER touched.
func injectViewerBootstrap(shellHTML []byte, cfg BootstrapConfig) []byte {
	rawJSON, err := json.Marshal(cfg)
	if err != nil {
		return shellHTML
	}
	// Replace Unicode line separators to stay strictly safe inside any HTML/JS context.
	safeJSON := strings.ReplaceAll(string(rawJSON), "\u2028", `\u2028`)
	safeJSON = strings.ReplaceAll(safeJSON, "\u2029", `\u2029`)

	metaTag := []byte(`<meta name="devsite-viewer" content="` + html.EscapeString(safeJSON) + `">`)

	if idx := bytes.Index(bytes.ToLower(shellHTML), []byte("</head>")); idx >= 0 {
		out := make([]byte, 0, len(shellHTML)+len(metaTag)+1)
		out = append(out, shellHTML[:idx]...)
		out = append(out, metaTag...)
		out = append(out, '\n')
		out = append(out, shellHTML[idx:]...)
		return out
	}
	return append(append([]byte{}, metaTag...), shellHTML...)
}

func writeViewerJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeViewerError(w http.ResponseWriter, err error) {
	appErr := domain.AsAppError(err)
	msg := appErr.Message
	if appErr.HTTPStatus >= 500 {
		msg = "internal server error"
	}
	writeViewerJSON(w, appErr.HTTPStatus, map[string]any{
		"error": map[string]any{
			"code":      appErr.Code,
			"message":   msg,
			"retryable": appErr.Retryable,
		},
	})
}
