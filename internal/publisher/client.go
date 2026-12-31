package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/redact"
	"github.com/devsite/devsite/internal/version"
)

const (
	defaultClientTimeout = 60 * time.Second
	defaultMaxRetries    = 4
	defaultBaseBackoff   = 500 * time.Millisecond
)

// Client is an HTTP client for DevSite's remote /api/v1/ endpoints.
type Client struct {
	BaseURL     string
	Token       string
	HTTPClient  *http.Client
	MaxRetries  int
	BaseBackoff time.Duration
	Sleep       func(ctx context.Context, d time.Duration) error
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithHTTPClient overrides the underlying *http.Client.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		if hc != nil {
			c.HTTPClient = hc
		}
	}
}

// WithRetryPolicy sets retry count and base exponential backoff duration.
func WithRetryPolicy(maxRetries int, baseBackoff time.Duration) ClientOption {
	return func(c *Client) {
		if maxRetries >= 0 {
			c.MaxRetries = maxRetries
		}
		if baseBackoff > 0 {
			c.BaseBackoff = baseBackoff
		}
	}
}

// WithSleepFunc overrides the sleep function used during retry backoff (useful for tests).
func WithSleepFunc(fn func(ctx context.Context, d time.Duration) error) ClientOption {
	return func(c *Client) {
		if fn != nil {
			c.Sleep = fn
		}
	}
}

// NewClient constructs a remote DevSite API client.
func NewClient(baseURL, token string, opts ...ClientOption) *Client {
	c := &Client{
		BaseURL:     strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Token:       strings.TrimSpace(token),
		HTTPClient:  &http.Client{Timeout: defaultClientTimeout},
		MaxRetries:  defaultMaxRetries,
		BaseBackoff: defaultBaseBackoff,
		Sleep:       sleepWithContext,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// --- API Request / Response DTOs ---

type HealthzResponse struct {
	Status        string         `json:"status"`
	Mode          string         `json:"mode,omitempty"`
	Version       string         `json:"version,omitempty"`
	UptimeSeconds int64          `json:"uptime_seconds,omitempty"`
	DB            map[string]any `json:"db,omitempty"`
	Storage       map[string]any `json:"storage,omitempty"`
}

type PlanFileEntry struct {
	RelPath     string `json:"rel_path"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
}

type PlanPublishRequest struct {
	ProjectSlug string            `json:"project_slug"`
	ProjectName string            `json:"project_name,omitempty"`
	AutoCreate  bool              `json:"auto_create"`
	SourceType  domain.SourceType `json:"source_type"`
	EntryPath   string            `json:"entry_path"`
	Files       []PlanFileEntry   `json:"files"`
}

type PublishLimits struct {
	MaxFileBytes    int64 `json:"max_file_bytes"`
	MaxVersionBytes int64 `json:"max_version_bytes"`
	MaxFiles        int   `json:"max_files"`
}

type PlanPublishResponse struct {
	UploadSessionID string        `json:"upload_session_id"`
	ExpiresAt       time.Time     `json:"expires_at"`
	ManifestSHA256  string        `json:"manifest_sha256"`
	MissingBlobs    []string      `json:"missing_blobs"`
	ReusedBlobs     int           `json:"reused_blobs"`
	TotalFiles      int           `json:"total_files"`
	TotalBytes      int64         `json:"total_bytes"`
	Limits          PublishLimits `json:"limits,omitempty"`
}

type UploadBlobResponse struct {
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	Existed   bool   `json:"existed"`
}

type CommitPublishRequest struct {
	UploadSessionID string            `json:"upload_session_id"`
	Label           string            `json:"label,omitempty"`
	Changelog       string            `json:"changelog,omitempty"`
	Activate        bool              `json:"activate"`
	AccessMode      domain.AccessMode `json:"access_mode,omitempty"`
	Password        string            `json:"password,omitempty"`
	TTL             string            `json:"ttl,omitempty"`
}

type PublishURLs struct {
	Latest  string `json:"latest"`
	Version string `json:"version"`
	Sandbox string `json:"sandbox"`
}

type CommitPublishResponse struct {
	ProjectID      string      `json:"project_id"`
	ProjectSlug    string      `json:"project_slug"`
	VersionID      string      `json:"version_id"`
	VersionNum     int         `json:"version_num"`
	Label          string      `json:"label,omitempty"`
	EntryPath      string      `json:"entry_path"`
	FileCount      int         `json:"file_count"`
	TotalBytes     int64       `json:"total_bytes"`
	ManifestSHA256 string      `json:"manifest_sha256"`
	URLs           PublishURLs `json:"urls"`
	AccessMode     string      `json:"access_mode"`
	ExpiresAt      *time.Time  `json:"expires_at,omitempty"`
	CreatedAt      time.Time   `json:"created_at"`
}

type ArchivePublishMeta struct {
	ProjectSlug string            `json:"project_slug"`
	ProjectName string            `json:"project_name,omitempty"`
	EntryPath   string            `json:"entry_path,omitempty"`
	Label       string            `json:"label,omitempty"`
	Changelog   string            `json:"changelog,omitempty"`
	AccessMode  domain.AccessMode `json:"access_mode,omitempty"`
	Password    string            `json:"password,omitempty"`
	TTL         string            `json:"ttl,omitempty"`
}

type ProjectItem struct {
	ID               string              `json:"id"`
	Slug             string              `json:"slug"`
	Name             string              `json:"name"`
	Description      string              `json:"description,omitempty"`
	Folder           string              `json:"folder,omitempty"`
	Tags             []string            `json:"tags,omitempty"`
	DemandStatus     domain.DemandStatus `json:"demand_status,omitempty"`
	SpecMarkdown     string              `json:"spec_markdown,omitempty"`
	ActiveVersionID  *string             `json:"active_version_id,omitempty"`
	ActiveVersionNum int                 `json:"active_version_num,omitempty"`
	AccessMode       domain.AccessMode   `json:"access_mode"`
	ExpiresAt        *time.Time          `json:"expires_at,omitempty"`
	LatestURL        string              `json:"latest_url,omitempty"`
	CreatedAt        time.Time           `json:"created_at"`
	UpdatedAt        time.Time           `json:"updated_at"`
}

type ProjectDetail struct {
	ProjectItem
	ActiveVersion    *domain.Version `json:"active_version,omitempty"`
	ActiveShareCount int             `json:"active_share_count,omitempty"`
}

type ListProjectsResponse struct {
	Items   []ProjectItem `json:"items"`
	Total   int           `json:"total"`
	Limit   int           `json:"limit"`
	Offset  int           `json:"offset"`
	Folders []string      `json:"folders,omitempty"`
	Tags    []string      `json:"tags,omitempty"`
}

type ListProjectsFilter struct {
	Query  string
	Folder string
	Tag    string
	Status string
	Limit  int
	Offset int
}

type CreateProjectRequest struct {
	Slug         string              `json:"slug"`
	Name         string              `json:"name"`
	Description  string              `json:"description,omitempty"`
	Folder       string              `json:"folder,omitempty"`
	Tags         []string            `json:"tags,omitempty"`
	DemandStatus domain.DemandStatus `json:"demand_status,omitempty"`
	SpecMarkdown string              `json:"spec_markdown,omitempty"`
	AccessMode   domain.AccessMode   `json:"access_mode,omitempty"`
	Password     string              `json:"password,omitempty"`
	TTL          string              `json:"ttl,omitempty"`
}

type UpdateProjectRequest struct {
	Name         *string              `json:"name,omitempty"`
	Description  *string              `json:"description,omitempty"`
	Folder       *string              `json:"folder,omitempty"`
	Tags         *[]string            `json:"tags,omitempty"`
	DemandStatus *domain.DemandStatus `json:"demand_status,omitempty"`
	SpecMarkdown *string              `json:"spec_markdown,omitempty"`
	AccessMode   *domain.AccessMode   `json:"access_mode,omitempty"`
	Password     *string              `json:"password,omitempty"`
	TTL          *string              `json:"ttl,omitempty"`
}

type VersionItem struct {
	domain.Version
	IsActive bool `json:"is_active"`
}

type ListVersionsResponse struct {
	Items []VersionItem `json:"items"`
	Total int           `json:"total,omitempty"`
}

type ListVersionFilesResponse struct {
	VersionID  string               `json:"version_id"`
	VersionNum int                  `json:"version_num"`
	EntryPath  string               `json:"entry_path"`
	Files      []domain.VersionFile `json:"files"`
}

type RollbackResponse struct {
	ProjectSlug        string `json:"project_slug"`
	PreviousVersionNum int    `json:"previous_version_num"`
	ActiveVersionNum   int    `json:"active_version_num"`
	ActiveVersionID    string `json:"active_version_id"`
	LatestURL          string `json:"latest_url"`
}

type ShareItem struct {
	ID         string            `json:"id"`
	ProjectID  string            `json:"project_id"`
	VersionID  *string           `json:"version_id,omitempty"`
	Token      string            `json:"token"`
	ShareURL   string            `json:"share_url,omitempty"`
	AccessMode domain.AccessMode `json:"access_mode"`
	ExpiresAt  *time.Time        `json:"expires_at,omitempty"`
	ViewCount  int64             `json:"view_count"`
	RevokedAt  *time.Time        `json:"revoked_at,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
}

type ListSharesResponse struct {
	Items []ShareItem `json:"items"`
	Total int         `json:"total,omitempty"`
}

type CreateShareRequest struct {
	VersionNum *int              `json:"version_num,omitempty"`
	AccessMode domain.AccessMode `json:"access_mode,omitempty"`
	Password   string            `json:"password,omitempty"`
	TTL        string            `json:"ttl,omitempty"`
}

type CommentItem struct {
	domain.Comment
	VersionNum int `json:"version_num,omitempty"`
}

type ListCommentsQuery struct {
	VersionNum       int
	PagePath         string
	Kind             string
	Category         string
	Status           string
	Resolved         *bool
	IncludeInherited *bool
	Limit            int
	Offset           int
}

type ListCommentsResponse struct {
	Items []CommentItem `json:"items"`
	Total int           `json:"total"`
}

type apiErrorEnvelope struct {
	RequestID string           `json:"request_id"`
	Error     *domain.AppError `json:"error"`
}

// --- Client API Methods ---

func (c *Client) Healthz(ctx context.Context) (*HealthzResponse, error) {
	var out HealthzResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/healthz", nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) PlanPublish(ctx context.Context, req PlanPublishRequest) (*PlanPublishResponse, error) {
	var out PlanPublishResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/publish/plan", req, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// UploadBlob streams a single content-addressed blob to PUT /api/v1/blobs/{sha256}.
// If body implements io.Seeker, retries automatically rewind to offset 0.
func (c *Client) UploadBlob(ctx context.Context, sha256Hex, uploadSessionID, contentType string, body io.Reader, size int64) (*UploadBlobResponse, error) {
	endpoint := c.BaseURL + "/api/v1/blobs/" + url.PathEscape(sha256Hex)
	seeker, canSeek := body.(io.Seeker)

	var out UploadBlobResponse
	attempts := c.MaxRetries + 1
	if attempts < 1 {
		attempts = 1
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if !canSeek {
				return nil, lastErr
			}
			if _, err := seeker.Seek(0, io.SeekStart); err != nil {
				return nil, domain.WrapError(domain.ErrInternal, "failed to rewind blob reader for retry", err)
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, io.NopCloser(body))
		if err != nil {
			return nil, domain.WrapError(domain.ErrInvalidRequest, "failed to build blob upload request", err)
		}
		c.applyCommonHeaders(req)
		req.Header.Set("Content-Type", "application/octet-stream")
		if uploadSessionID != "" {
			req.Header.Set("X-Upload-Session", uploadSessionID)
		}
		if contentType != "" {
			req.Header.Set("X-Blob-Content-Type", contentType)
		}
		if size >= 0 {
			req.ContentLength = size
		}

		resp, reqErr := c.HTTPClient.Do(req)
		if reqErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = domain.WrapError(domain.ErrInternal, redact.String(fmt.Sprintf("blob upload network error: %v", reqErr)), reqErr)
			if attempt < attempts-1 && canSeek {
				if err := c.backoff(ctx, attempt, 0); err != nil {
					return nil, err
				}
				continue
			}
			return nil, lastErr
		}

		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = domain.WrapError(domain.ErrInternal, redact.String(readErr.Error()), readErr)
			if attempt < attempts-1 && canSeek {
				if err := c.backoff(ctx, attempt, 0); err != nil {
					return nil, err
				}
				continue
			}
			return nil, lastErr
		}

		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated {
			if len(bytes.TrimSpace(respBody)) > 0 {
				if err := json.Unmarshal(respBody, &out); err != nil {
					return nil, domain.WrapError(domain.ErrInternal, "invalid upload blob response JSON", err)
				}
			}
			if out.SHA256 == "" {
				out.SHA256 = sha256Hex
			}
			if resp.StatusCode == http.StatusOK {
				out.Existed = true
			}
			return &out, nil
		}

		appErr := parseAPIError(resp.StatusCode, respBody)
		retryable := shouldRetryHTTPStatus(resp.StatusCode) || appErr.Code == domain.ErrBlobHashMismatch
		if retryable && attempt < attempts-1 && canSeek {
			lastErr = appErr
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
			if err := c.backoff(ctx, attempt, retryAfter); err != nil {
				return nil, err
			}
			continue
		}
		return nil, appErr
	}

	return nil, lastErr
}

func (c *Client) CommitPublish(ctx context.Context, req CommitPublishRequest) (*CommitPublishResponse, error) {
	var out CommitPublishResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/publish/commit", req, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// UploadArchive uploads a ZIP archive via POST /api/v1/publish/archive (multipart/form-data).
func (c *Client) UploadArchive(ctx context.Context, archiveReader io.Reader, filename string, meta ArchivePublishMeta) (*CommitPublishResponse, error) {
	if filename == "" {
		filename = "prototype.zip"
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidRequest, "failed to marshal archive meta", err)
	}

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	contentType := mw.FormDataContentType()

	go func() {
		var wErr error
		defer func() {
			if closeErr := mw.Close(); closeErr != nil && wErr == nil {
				wErr = closeErr
			}
			_ = pw.CloseWithError(wErr)
		}()

		if err := mw.WriteField("meta", string(metaBytes)); err != nil {
			wErr = err
			return
		}
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			wErr = err
			return
		}
		if _, err := io.Copy(fw, archiveReader); err != nil {
			wErr = err
			return
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/publish/archive", pr)
	if err != nil {
		_ = pr.Close()
		return nil, domain.WrapError(domain.ErrInvalidRequest, "failed to build archive upload request", err)
	}
	c.applyCommonHeaders(req)
	req.Header.Set("Content-Type", contentType)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, redact.String(fmt.Sprintf("archive upload failed: %v", err)), err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, redact.String(err.Error()), err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, parseAPIError(resp.StatusCode, respBody)
	}

	var out CommitPublishResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "invalid archive publish response JSON", err)
	}
	return &out, nil
}

func (c *Client) ListProjects(ctx context.Context, query string, limit, offset int) (*ListProjectsResponse, error) {
	return c.ListProjectsFiltered(ctx, ListProjectsFilter{
		Query:  query,
		Limit:  limit,
		Offset: offset,
	})
}

func (c *Client) ListProjectsFiltered(ctx context.Context, f ListProjectsFilter) (*ListProjectsResponse, error) {
	q := url.Values{}
	if s := strings.TrimSpace(f.Query); s != "" {
		// Send both q (legacy) and query (v2 contract) for full compatibility.
		q.Set("q", s)
		q.Set("query", s)
	}
	if s := strings.TrimSpace(f.Folder); s != "" {
		q.Set("folder", s)
	}
	if s := strings.TrimSpace(f.Tag); s != "" {
		q.Set("tag", s)
	}
	if s := strings.TrimSpace(f.Status); s != "" {
		q.Set("status", s)
	}
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	if f.Offset > 0 {
		q.Set("offset", strconv.Itoa(f.Offset))
	}
	path := "/api/v1/projects"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out ListProjectsResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetProject(ctx context.Context, projectRef string) (*ProjectDetail, error) {
	var out ProjectDetail
	path := "/api/v1/projects/" + url.PathEscape(projectRef)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateProject(ctx context.Context, req CreateProjectRequest) (*ProjectItem, error) {
	var out ProjectItem
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/projects", req, &out, false); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateProject(ctx context.Context, projectRef string, req UpdateProjectRequest) (*ProjectItem, error) {
	var out ProjectItem
	path := "/api/v1/projects/" + url.PathEscape(projectRef)
	if err := c.doJSON(ctx, http.MethodPatch, path, req, &out, false); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteProject(ctx context.Context, projectRef string) error {
	path := "/api/v1/projects/" + url.PathEscape(projectRef)
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, true)
}

func (c *Client) ListVersions(ctx context.Context, projectRef string) (*ListVersionsResponse, error) {
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/versions"
	raw, err := c.doRaw(ctx, http.MethodGet, path, nil, true)
	if err != nil {
		return nil, err
	}
	var out ListVersionsResponse
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		if err := json.Unmarshal(raw, &out.Items); err != nil {
			return nil, domain.WrapError(domain.ErrInternal, "invalid versions response JSON", err)
		}
		out.Total = len(out.Items)
		return &out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "invalid versions response JSON", err)
	}
	return &out, nil
}

func (c *Client) ListVersionFiles(ctx context.Context, projectRef string, versionNum int) (*ListVersionFilesResponse, error) {
	var out ListVersionFilesResponse
	path := fmt.Sprintf("/api/v1/projects/%s/versions/%d/files", url.PathEscape(projectRef), versionNum)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RollbackVersion(ctx context.Context, projectRef string, versionNum int) (*RollbackResponse, error) {
	var out RollbackResponse
	path := fmt.Sprintf("/api/v1/projects/%s/versions/%d/rollback", url.PathEscape(projectRef), versionNum)
	if err := c.doJSON(ctx, http.MethodPost, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteVersion(ctx context.Context, projectRef string, versionNum int, force bool) error {
	path := fmt.Sprintf("/api/v1/projects/%s/versions/%d", url.PathEscape(projectRef), versionNum)
	if force {
		path += "?force=true"
	}
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, true)
}

func (c *Client) ListShares(ctx context.Context, projectRef string) (*ListSharesResponse, error) {
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/shares"
	raw, err := c.doRaw(ctx, http.MethodGet, path, nil, true)
	if err != nil {
		return nil, err
	}
	var out ListSharesResponse
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		if err := json.Unmarshal(raw, &out.Items); err != nil {
			return nil, domain.WrapError(domain.ErrInternal, "invalid shares response JSON", err)
		}
		out.Total = len(out.Items)
		return &out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "invalid shares response JSON", err)
	}
	return &out, nil
}

func (c *Client) CreateShare(ctx context.Context, projectRef string, req CreateShareRequest) (*ShareItem, error) {
	var out ShareItem
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/shares"
	if err := c.doJSON(ctx, http.MethodPost, path, req, &out, false); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RevokeShare(ctx context.Context, projectRef, shareID string) error {
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/shares/" + url.PathEscape(shareID)
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, true)
}

func (c *Client) ListComments(ctx context.Context, projectRef string, q ListCommentsQuery) (*ListCommentsResponse, error) {
	vals := url.Values{}
	if q.VersionNum > 0 {
		vs := strconv.Itoa(q.VersionNum)
		vals.Set("version_num", vs)
		vals.Set("version", vs)
	}
	if q.PagePath != "" {
		vals.Set("page_path", q.PagePath)
	}
	if q.Kind != "" {
		vals.Set("kind", q.Kind)
	}
	if q.Category != "" {
		vals.Set("category", q.Category)
	}
	if q.Status != "" {
		vals.Set("status", q.Status)
	}
	if q.Resolved != nil {
		vals.Set("resolved", strconv.FormatBool(*q.Resolved))
	}
	if q.IncludeInherited != nil {
		vals.Set("include_inherited", strconv.FormatBool(*q.IncludeInherited))
	}
	if q.Limit > 0 {
		vals.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Offset > 0 {
		vals.Set("offset", strconv.Itoa(q.Offset))
	}
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/comments"
	if encoded := vals.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out ListCommentsResponse
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateComment(ctx context.Context, projectRef, commentID string, resolved bool) (*CommentItem, error) {
	var out CommentItem
	path := "/api/v1/projects/" + url.PathEscape(projectRef) + "/comments/" + url.PathEscape(commentID)
	payload := map[string]bool{"resolved": resolved}
	if err := c.doJSON(ctx, http.MethodPatch, path, payload, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// LoginAndMintToken authenticates with the server admin password using an in-memory cookie jar
// and immediately mints a dedicated API token (dsk_*). Neither the password nor the token is logged.
func (c *Client) LoginAndMintToken(ctx context.Context, adminPassword, tokenName string) (string, error) {
	if c.BaseURL == "" {
		return "", domain.NewError(domain.ErrInvalidRequest, "remote base URL is empty")
	}
	if strings.TrimSpace(adminPassword) == "" {
		return "", domain.NewError(domain.ErrInvalidRequest, "admin password is required")
	}
	name := strings.TrimSpace(tokenName)
	if name == "" {
		name = "agy-plugin"
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return "", domain.WrapError(domain.ErrInternal, "create cookie jar", err)
	}
	timeout := defaultClientTimeout
	var transport http.RoundTripper
	if c.HTTPClient != nil {
		if c.HTTPClient.Timeout > 0 {
			timeout = c.HTTPClient.Timeout
		}
		transport = c.HTTPClient.Transport
	}
	hc := &http.Client{
		Jar:       jar,
		Timeout:   timeout,
		Transport: transport,
	}

	// 1. Login via admin password to acquire HttpOnly session cookie.
	loginBody, err := json.Marshal(map[string]string{"password": adminPassword})
	if err != nil {
		return "", domain.WrapError(domain.ErrInternal, "marshal login request", err)
	}
	loginReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/auth/login", bytes.NewReader(loginBody))
	if err != nil {
		return "", domain.WrapError(domain.ErrInvalidRequest, "build login request", err)
	}
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("Accept", "application/json")
	loginReq.Header.Set("Origin", c.BaseURL)
	loginReq.Header.Set("User-Agent", "devsite-cli/"+version.Version)

	loginResp, err := hc.Do(loginReq)
	if err != nil {
		return "", domain.WrapError(domain.ErrInternal, redact.String(err.Error()), err)
	}
	loginBytes, _ := io.ReadAll(io.LimitReader(loginResp.Body, 1<<20))
	_ = loginResp.Body.Close()
	if loginResp.StatusCode < 200 || loginResp.StatusCode >= 300 {
		return "", parseAPIError(loginResp.StatusCode, loginBytes)
	}

	// 2. Mint a dedicated API token using the session cookie (Origin passes CSRF check).
	tokenBody, err := json.Marshal(map[string]any{
		"name":       name,
		"scopes":     []string{"read", "publish", "comment", "admin"},
		"expires_in": "never",
	})
	if err != nil {
		return "", domain.WrapError(domain.ErrInternal, "marshal token request", err)
	}
	tokenReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/v1/tokens", bytes.NewReader(tokenBody))
	if err != nil {
		return "", domain.WrapError(domain.ErrInvalidRequest, "build token request", err)
	}
	tokenReq.Header.Set("Content-Type", "application/json")
	tokenReq.Header.Set("Accept", "application/json")
	tokenReq.Header.Set("Origin", c.BaseURL)
	tokenReq.Header.Set("User-Agent", "devsite-cli/"+version.Version)

	tokenResp, err := hc.Do(tokenReq)
	if err != nil {
		return "", domain.WrapError(domain.ErrInternal, redact.String(err.Error()), err)
	}
	tokenBytes, _ := io.ReadAll(io.LimitReader(tokenResp.Body, 1<<20))
	_ = tokenResp.Body.Close()
	if tokenResp.StatusCode < 200 || tokenResp.StatusCode >= 300 {
		return "", parseAPIError(tokenResp.StatusCode, tokenBytes)
	}

	var out struct {
		PlainToken string `json:"plain_token"`
	}
	if err := json.Unmarshal(tokenBytes, &out); err != nil {
		return "", domain.WrapError(domain.ErrInternal, "decode minted token response", err)
	}
	plain := strings.TrimSpace(out.PlainToken)
	if plain == "" {
		return "", domain.NewError(domain.ErrInternal, "server did not return plain_token")
	}
	return plain, nil
}

// GetBlob downloads raw content-addressed blob bytes and its Content-Type header.
func (c *Client) GetBlob(ctx context.Context, sha256Hex string) ([]byte, string, error) {
	if c.BaseURL == "" {
		return nil, "", domain.NewError(domain.ErrInvalidRequest, "remote base URL is empty")
	}
	hash := strings.TrimSpace(strings.ToLower(sha256Hex))
	if hash == "" {
		return nil, "", domain.NewError(domain.ErrInvalidRequest, "blob sha256 is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/v1/blobs/"+url.PathEscape(hash), nil)
	if err != nil {
		return nil, "", domain.WrapError(domain.ErrInvalidRequest, "build get blob request", err)
	}
	c.applyCommonHeaders(req)

	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: defaultClientTimeout}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "", domain.WrapError(domain.ErrInternal, redact.String(err.Error()), err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024*1024))
	if err != nil {
		return nil, "", domain.WrapError(domain.ErrInternal, "read blob body", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", parseAPIError(resp.StatusCode, body)
	}
	return body, resp.Header.Get("Content-Type"), nil
}

// --- Internal HTTP / Retry Helpers ---

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, out any, retryOnTransient bool) error {
	raw, err := c.doRaw(ctx, method, path, reqBody, retryOnTransient)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return domain.WrapError(domain.ErrInternal, "failed to decode API response JSON", err)
	}
	return nil
}

func (c *Client) doRaw(ctx context.Context, method, path string, reqBody any, retryOnTransient bool) ([]byte, error) {
	if c.BaseURL == "" {
		return nil, domain.NewError(domain.ErrInvalidRequest, "remote base URL is empty")
	}
	var payload []byte
	if reqBody != nil {
		var err error
		payload, err = json.Marshal(reqBody)
		if err != nil {
			return nil, domain.WrapError(domain.ErrInvalidRequest, "failed to marshal request JSON", err)
		}
	}

	endpoint := c.BaseURL + path
	attempts := 1
	if retryOnTransient && c.MaxRetries > 0 {
		attempts = c.MaxRetries + 1
	}

	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		var bodyReader io.Reader
		if payload != nil {
			bodyReader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
		if err != nil {
			return nil, domain.WrapError(domain.ErrInvalidRequest, "failed to construct HTTP request", err)
		}
		c.applyCommonHeaders(req)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, reqErr := c.HTTPClient.Do(req)
		if reqErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = domain.WrapError(domain.ErrInternal, redact.String(fmt.Sprintf("HTTP request failed: %v", reqErr)), reqErr)
			if attempt < attempts-1 {
				if err := c.backoff(ctx, attempt, 0); err != nil {
					return nil, err
				}
				continue
			}
			return nil, lastErr
		}

		rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = domain.WrapError(domain.ErrInternal, redact.String(readErr.Error()), readErr)
			if attempt < attempts-1 {
				if err := c.backoff(ctx, attempt, 0); err != nil {
					return nil, err
				}
				continue
			}
			return nil, lastErr
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return rawBody, nil
		}

		appErr := parseAPIError(resp.StatusCode, rawBody)
		if shouldRetryHTTPStatus(resp.StatusCode) && attempt < attempts-1 {
			lastErr = appErr
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
			if err := c.backoff(ctx, attempt, retryAfter); err != nil {
				return nil, err
			}
			continue
		}
		return nil, appErr
	}

	if lastErr == nil {
		lastErr = domain.NewError(domain.ErrInternal, "request failed after retries")
	}
	return nil, lastErr
}

func (c *Client) applyCommonHeaders(req *http.Request) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "devsite/"+version.Version)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
}

func (c *Client) backoff(ctx context.Context, attempt int, retryAfter time.Duration) error {
	delay := retryAfter
	if delay <= 0 {
		base := c.BaseBackoff
		if base <= 0 {
			base = defaultBaseBackoff
		}
		delay = base << attempt
		// Apply ±25% jitter
		jitterFactor := 0.75 + rand.Float64()*0.5
		delay = time.Duration(float64(delay) * jitterFactor)
	}
	sleepFn := c.Sleep
	if sleepFn == nil {
		sleepFn = sleepWithContext
	}
	return sleepFn(ctx, delay)
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func shouldRetryHTTPStatus(status int) bool {
	return status == http.StatusRequestTimeout ||
		status == http.StatusTooManyRequests ||
		status == http.StatusInternalServerError ||
		status == http.StatusBadGateway ||
		status == http.StatusServiceUnavailable ||
		status == http.StatusGatewayTimeout
}

func parseRetryAfter(header string) time.Duration {
	h := strings.TrimSpace(header)
	if h == "" {
		return 0
	}
	if secs, err := strconv.Atoi(h); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if ts, err := http.ParseTime(h); err == nil {
		if d := time.Until(ts); d > 0 {
			return d
		}
	}
	return 0
}

func parseAPIError(statusCode int, body []byte) *domain.AppError {
	var env apiErrorEnvelope
	if len(bytes.TrimSpace(body)) > 0 && json.Unmarshal(body, &env) == nil && env.Error != nil && env.Error.Code != "" {
		appErr := env.Error
		appErr.HTTPStatus = statusCode
		appErr.Message = redact.String(appErr.Message)
		if appErr.Details != nil {
			appErr.Details = redactMap(appErr.Details)
		}
		if env.RequestID != "" {
			if appErr.Details == nil {
				appErr.Details = map[string]any{}
			}
			appErr.Details["request_id"] = env.RequestID
		}
		return appErr
	}

	code := mapHTTPStatusToCode(statusCode)
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 512 {
		snippet = snippet[:512] + "..."
	}
	snippet = redact.String(snippet)
	msg := fmt.Sprintf("HTTP %d", statusCode)
	if snippet != "" {
		msg = fmt.Sprintf("HTTP %d: %s", statusCode, snippet)
	}
	appErr := domain.NewError(code, msg)
	appErr.HTTPStatus = statusCode
	appErr.Retryable = shouldRetryHTTPStatus(statusCode)
	return appErr
}

func mapHTTPStatusToCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return domain.ErrInvalidRequest
	case http.StatusUnauthorized:
		return domain.ErrUnauthenticated
	case http.StatusForbidden:
		return domain.ErrForbidden
	case http.StatusNotFound:
		return domain.ErrProjectNotFound
	case http.StatusConflict:
		return domain.ErrSlugConflict
	case http.StatusGone:
		return domain.ErrProjectExpired
	case http.StatusRequestEntityTooLarge:
		return domain.ErrPayloadTooLarge
	case http.StatusUnprocessableEntity:
		return domain.ErrPreflightBlocked
	case http.StatusTooManyRequests:
		return domain.ErrRateLimited
	default:
		return domain.ErrInternal
	}
}

func redactMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if redact.IsSensitiveKey(k) {
			out[k] = redact.RedactedValue
			continue
		}
		switch val := v.(type) {
		case string:
			out[k] = redact.String(val)
		case map[string]any:
			out[k] = redactMap(val)
		default:
			out[k] = v
		}
	}
	return out
}

// IsRetryableError reports whether err is a transient error suitable for retrying.
func IsRetryableError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		return appErr.Retryable || shouldRetryHTTPStatus(appErr.HTTPStatus)
	}
	return true
}
