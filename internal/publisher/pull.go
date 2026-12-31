package publisher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/devsite/devsite/internal/analyzer"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/redact"
	"github.com/devsite/devsite/internal/pkg/safepath"
)

// PagesResponse mirrors GET /api/v1/projects/{ref}/pages.
type PagesResponse struct {
	analyzer.SiteMap
	VersionNum   int                 `json:"version_num,omitempty"`
	ProjectSlug  string              `json:"project_slug,omitempty"`
	DemandStatus domain.DemandStatus `json:"demand_status,omitempty"`
	SpecMarkdown string              `json:"spec_markdown,omitempty"`
}

// UpsertPageSpecRequest mirrors PUT /api/v1/projects/{ref}/pages/spec.
type UpsertPageSpecRequest struct {
	PagePath     string `json:"page_path"`
	Title        string `json:"title,omitempty"`
	SpecMarkdown string `json:"spec_markdown"`
}

// FileContentResponse mirrors GET /api/v1/projects/{ref}/file.
type FileContentResponse struct {
	RelPath     string `json:"rel_path"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Content     string `json:"content"`
	Truncated   bool   `json:"truncated"`
}

// CreateCommentRequest mirrors POST /api/v1/projects/{ref}/comments.
type CreateCommentRequest struct {
	VersionNum  *int                   `json:"version_num,omitempty"`
	PagePath    string                 `json:"page_path"`
	AuthorName  string                 `json:"author_name"`
	AuthorRole  domain.AuthorRole      `json:"author_role,omitempty"`
	Body        string                 `json:"body"`
	Kind        domain.CommentKind     `json:"kind,omitempty"`
	Category    domain.CommentCategory `json:"category,omitempty"`
	ParentID    *string                `json:"parent_id,omitempty"`
	AnchorX     *float64               `json:"anchor_x,omitempty"`
	AnchorY     *float64               `json:"anchor_y,omitempty"`
	AnchorW     *float64               `json:"anchor_w,omitempty"`
	AnchorH     *float64               `json:"anchor_h,omitempty"`
	AnchorLabel string                 `json:"anchor_label,omitempty"`
	Persistent  *bool                  `json:"persistent,omitempty"`
}

// UpdateCommentRequest mirrors PATCH /api/v1/projects/{ref}/comments/{id}.
type UpdateCommentRequest struct {
	Resolved    *bool                   `json:"resolved,omitempty"`
	Body        *string                 `json:"body,omitempty"`
	Category    *domain.CommentCategory `json:"category,omitempty"`
	AnchorLabel *string                 `json:"anchor_label,omitempty"`
	AnchorX     *float64                `json:"anchor_x,omitempty"`
	AnchorY     *float64                `json:"anchor_y,omitempty"`
	AnchorW     *float64                `json:"anchor_w,omitempty"`
	AnchorH     *float64                `json:"anchor_h,omitempty"`
	Persistent  *bool                   `json:"persistent,omitempty"`
}

// PullResult summarizes a local version pull.
type PullResult struct {
	ProjectSlug  string   `json:"project_slug"`
	VersionNum   int      `json:"version_num"`
	OutDir       string   `json:"out_dir"`
	FilesWritten int      `json:"files_written"`
	TotalBytes   int64    `json:"total_bytes"`
	SpecFile     string   `json:"spec_file,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
}

// UpdateProjectMeta updates project collaboration metadata (folder, tags, demand_status, spec_markdown).
func (c *Client) UpdateProjectMeta(ctx context.Context, projectRef string, req UpdateProjectRequest) (*ProjectItem, error) {
	return c.UpdateProject(ctx, projectRef, req)
}

// GetPages fetches the analyzed sitemap and project-level spec metadata for a version.
func (c *Client) GetPages(ctx context.Context, projectRef string, versionNum int) (*PagesResponse, error) {
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/pages"
	if versionNum > 0 {
		path += "?version=" + strconv.Itoa(versionNum)
	}
	var out PagesResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpsertPageSpec creates or updates an online per-page PRD specification.
func (c *Client) UpsertPageSpec(ctx context.Context, projectRef string, req UpsertPageSpecRequest) (*domain.PageSpec, error) {
	var out domain.PageSpec
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/pages/spec"
	if err := c.doJSON(ctx, http.MethodPut, path, req, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSpecBrief fetches the compiled requirement brief in structured JSON format.
func (c *Client) GetSpecBrief(ctx context.Context, projectRef string, versionNum int) (*analyzer.SpecBrief, error) {
	vals := url.Values{}
	vals.Set("format", "json")
	if versionNum > 0 {
		vals.Set("version", strconv.Itoa(versionNum))
	}
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/spec-brief?" + vals.Encode()
	var out analyzer.SpecBrief
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSpecBriefMarkdown fetches the compiled requirement brief as raw Markdown (for SPECS.md).
func (c *Client) GetSpecBriefMarkdown(ctx context.Context, projectRef string, versionNum int) (string, error) {
	if c.BaseURL == "" {
		return "", domain.NewError(domain.ErrInvalidRequest, "remote base URL is empty")
	}
	vals := url.Values{}
	vals.Set("format", "markdown")
	if versionNum > 0 {
		vals.Set("version", strconv.Itoa(versionNum))
	}
	endpoint := c.BaseURL + "/api/v1/projects/" + url.PathEscape(projectRef) + "/spec-brief?" + vals.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", domain.WrapError(domain.ErrInvalidRequest, "build spec-brief markdown request", err)
	}
	c.applyCommonHeaders(req)
	req.Header.Set("Accept", "text/markdown, text/plain;q=0.9, application/json;q=0.5")

	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: defaultClientTimeout}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", domain.WrapError(domain.ErrInternal, redact.String(err.Error()), err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return "", domain.WrapError(domain.ErrInternal, "read spec-brief markdown response", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", parseAPIError(resp.StatusCode, body)
	}
	return string(body), nil
}

// InspectPage fetches the structured HTML/CSS outline (and optional bounded source) of a page.
func (c *Client) InspectPage(ctx context.Context, projectRef, relPath string, versionNum int, includeSource bool) (*analyzer.PageInspection, error) {
	vals := url.Values{}
	vals.Set("path", relPath)
	vals.Set("include_source", strconv.FormatBool(includeSource))
	if versionNum > 0 {
		vals.Set("version", strconv.Itoa(versionNum))
	}
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/page-inspect?" + vals.Encode()
	var out analyzer.PageInspection
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetFileContent fetches bounded UTF-8 text content of a single file inside a prototype version.
func (c *Client) GetFileContent(ctx context.Context, projectRef, relPath string, versionNum int) (*FileContentResponse, error) {
	vals := url.Values{}
	vals.Set("path", relPath)
	if versionNum > 0 {
		vals.Set("version", strconv.Itoa(versionNum))
	}
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/file?" + vals.Encode()
	var out FileContentResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// DiffVersions computes file and annotation diffs between two versions of a project.
func (c *Client) DiffVersions(ctx context.Context, projectRef string, fromVer, toVer int) (*analyzer.VersionDiff, error) {
	vals := url.Values{}
	if fromVer > 0 {
		vals.Set("from", strconv.Itoa(fromVer))
	}
	if toVer > 0 {
		vals.Set("to", strconv.Itoa(toVer))
	}
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/diff"
	if encoded := vals.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out analyzer.VersionDiff
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateComment posts a new spec annotation, review comment, or threaded reply.
func (c *Client) CreateComment(ctx context.Context, projectRef string, req CreateCommentRequest) (*CommentItem, error) {
	var out CommentItem
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/comments"
	if err := c.doJSON(ctx, http.MethodPost, path, req, &out, false); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateCommentFields partially updates a comment or spec annotation.
func (c *Client) UpdateCommentFields(ctx context.Context, projectRef, commentID string, req UpdateCommentRequest) (*CommentItem, error) {
	var out CommentItem
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/comments/" + url.PathEscape(commentID)
	if err := c.doJSON(ctx, http.MethodPatch, path, req, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadBlob is an alias for GetBlob for clarity alongside ListVersionFiles.
func (c *Client) DownloadBlob(ctx context.Context, sha256Hex string) ([]byte, string, error) {
	return c.GetBlob(ctx, sha256Hex)
}

// ParseDevSiteURL extracts the remote base URL, project slug, and optional version number from
// a DevSite link (e.g. https://host/s/k8m2x9q4, https://host/s/k8m2x9q4/v/2/, /raw/<slug>/v/<n>/,
// /admin/projects/<slug>) or returns plain slug with isURL=false.
func ParseDevSiteURL(input string) (remoteURL, slug string, versionNum int, isURL bool) {
	raw := strings.TrimSpace(input)
	if raw == "" {
		return "", "", 0, false
	}
	if !strings.Contains(raw, "://") {
		return "", strings.Trim(raw, "/"), 0, false
	}

	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", strings.Trim(raw, "/"), 0, false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", strings.Trim(raw, "/"), 0, false
	}

	remoteURL = scheme + "://" + u.Host
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) >= 2 && (parts[0] == "s" || parts[0] == "raw") {
		slug = parts[1]
		if len(parts) >= 4 && parts[2] == "v" {
			if vn, err := strconv.Atoi(parts[3]); err == nil && vn > 0 {
				versionNum = vn
			}
		}
		return remoteURL, slug, versionNum, true
	}
	if len(parts) >= 3 && parts[0] == "admin" && parts[1] == "projects" {
		slug = parts[2]
		return remoteURL, slug, 0, true
	}
	return remoteURL, "", 0, true
}

// PullVersion downloads all files of a prototype version into outDir (with strict safepath
// traversal protection) and writes the compiled SPECS.md requirement brief alongside them.
func PullVersion(ctx context.Context, client *Client, slug string, versionNum int, outDir string) (*PullResult, error) {
	if client == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "publisher client is required")
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, domain.NewError(domain.ErrInvalidRequest, "project slug is required")
	}
	outDir = strings.TrimSpace(outDir)
	if outDir == "" {
		return nil, domain.NewError(domain.ErrInvalidRequest, "output directory is required")
	}

	if versionNum <= 0 {
		detail, err := client.GetProject(ctx, slug)
		if err != nil {
			return nil, err
		}
		versionNum = detail.ActiveVersionNum
		if versionNum <= 0 {
			return nil, domain.NewError(domain.ErrVersionNotFound, fmt.Sprintf("project %q has no active version to pull", slug))
		}
	}

	manifest, err := client.ListVersionFiles(ctx, slug, versionNum)
	if err != nil {
		return nil, err
	}

	absOutDir, err := filepath.Abs(outDir)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, "resolve output directory", err)
	}
	if err := os.MkdirAll(absOutDir, 0o755); err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "create output directory", err)
	}

	res := &PullResult{
		ProjectSlug: slug,
		VersionNum:  versionNum,
		OutDir:      absOutDir,
	}

	// Pre-validate all file paths before writing anything.
	type plannedFile struct {
		vf   domain.VersionFile
		dest string
	}
	planned := make([]plannedFile, 0, len(manifest.Files))
	for _, f := range manifest.Files {
		if safepath.IsHardForbidden(f.RelPath) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("skipped forbidden file path: %s", f.RelPath))
			continue
		}
		dest, err := safepath.ResolveUnderRoot(absOutDir, f.RelPath)
		if err != nil {
			return nil, domain.WrapError(domain.ErrInvalidPath, fmt.Sprintf("unsafe file path in manifest %q", f.RelPath), err)
		}
		planned = append(planned, plannedFile{vf: f, dest: dest})
	}

	for _, pf := range planned {
		data, _, err := client.DownloadBlob(ctx, pf.vf.SHA256)
		if err != nil {
			return nil, err
		}
		if domain.ValidateSHA256(strings.ToLower(strings.TrimSpace(pf.vf.SHA256))) == nil {
			sum := sha256.Sum256(data)
			got := hex.EncodeToString(sum[:])
			if got != strings.ToLower(strings.TrimSpace(pf.vf.SHA256)) {
				return nil, domain.NewError(domain.ErrBlobHashMismatch, fmt.Sprintf("downloaded blob hash mismatch for %s", pf.vf.RelPath))
			}
		}
		if err := os.MkdirAll(filepath.Dir(pf.dest), 0o755); err != nil {
			return nil, domain.WrapError(domain.ErrInternal, "create parent directory for pulled file", err)
		}
		if err := os.WriteFile(pf.dest, data, 0o644); err != nil {
			return nil, domain.WrapError(domain.ErrInternal, "write pulled file", err)
		}
		res.FilesWritten++
		res.TotalBytes += int64(len(data))
	}

	// Fetch and write SPECS.md (non-fatal if an older server does not expose spec-brief).
	specMD, err := client.GetSpecBriefMarkdown(ctx, slug, versionNum)
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("failed to fetch SPECS.md: %s", redact.String(err.Error())))
	} else if strings.TrimSpace(specMD) != "" {
		specDest, pathErr := safepath.ResolveUnderRoot(absOutDir, "SPECS.md")
		if pathErr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("unsafe SPECS.md target path: %v", pathErr))
		} else if wErr := os.WriteFile(specDest, []byte(specMD), 0o644); wErr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("failed to write SPECS.md: %v", wErr))
		} else {
			res.SpecFile = specDest
		}
	}

	return res, nil
}
