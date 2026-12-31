package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"
)

// AccessMode defines visibility / authentication requirements for a project or share link.
type AccessMode string

const (
	AccessPublic   AccessMode = "public"
	AccessPassword AccessMode = "password"
	AccessToken    AccessMode = "token"
)

// SourceType identifies how a prototype version was detected / packaged.
type SourceType string

const (
	SourceSingleHTML SourceType = "single_html"
	SourceStaticDir  SourceType = "static_dir"
	SourceAxure      SourceType = "axure"
	SourceSPAStatic  SourceType = "spa_static"
	SourceZipArchive SourceType = "zip_archive"
)

// TokenScope defines API Token permission scopes.
type TokenScope string

const (
	ScopeRead    TokenScope = "read"
	ScopePublish TokenScope = "publish"
	ScopeComment TokenScope = "comment"
	ScopeAdmin   TokenScope = "admin"
)

// DemandStatus defines the lifecycle status of a product demand/prototype project.
type DemandStatus string

const (
	DemandDraft    DemandStatus = "draft"
	DemandReview   DemandStatus = "review"
	DemandApproved DemandStatus = "approved"
	DemandArchived DemandStatus = "archived"
)

// CommentKind distinguishes product requirement specs from review/dev discussion comments.
type CommentKind string

const (
	CommentKindSpec   CommentKind = "spec"
	CommentKindReview CommentKind = "review"
)

// CommentCategory classifies the topic of a spec annotation or review comment.
type CommentCategory string

const (
	CommentCategoryGeneral      CommentCategory = "general"
	CommentCategoryBusinessRule CommentCategory = "business_rule"
	CommentCategoryInteraction  CommentCategory = "interaction"
	CommentCategoryAPI          CommentCategory = "api"
	CommentCategoryEdgeCase     CommentCategory = "edge_case"
	CommentCategoryDesign       CommentCategory = "design"
	CommentCategoryQuestion     CommentCategory = "question"
)

// AuthorRole identifies who created a comment or spec annotation.
type AuthorRole string

const (
	AuthorRolePM       AuthorRole = "pm"
	AuthorRoleDev      AuthorRole = "dev"
	AuthorRoleReviewer AuthorRole = "reviewer"
	AuthorRoleAI       AuthorRole = "ai"
)

// WebhookProvider identifies the payload formatter used when dispatching a webhook.
type WebhookProvider string

const (
	WebhookGeneric  WebhookProvider = "generic"
	WebhookFeishu   WebhookProvider = "feishu"
	WebhookWeCom    WebhookProvider = "wecom"
	WebhookDingTalk WebhookProvider = "dingtalk"
)

// Project corresponds to the canonical SQLite table `projects`.
type Project struct {
	ID              string       `json:"id"`
	Slug            string       `json:"slug"`
	Name            string       `json:"name"`
	Description     string       `json:"description"`
	Folder          string       `json:"folder"`
	Tags            []string     `json:"tags"`
	DemandStatus    DemandStatus `json:"demand_status"`
	SpecMarkdown    string       `json:"spec_markdown"`
	ActiveVersionID *string      `json:"active_version_id,omitempty"`
	AccessMode      AccessMode   `json:"access_mode"`
	PasswordHash    string       `json:"-"` // Never serialize to API responses.
	ExpiresAt       *time.Time   `json:"expires_at,omitempty"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
}

// IsExpired reports whether the project has an expiration timestamp in the past.
func (p *Project) IsExpired(now time.Time) bool {
	return p != nil && p.ExpiresAt != nil && !now.Before(*p.ExpiresAt)
}

// Version corresponds to the canonical SQLite table `versions`.
type Version struct {
	ID             string     `json:"id"`
	ProjectID      string     `json:"project_id"`
	VersionNum     int        `json:"version_num"`
	Label          string     `json:"label,omitempty"`
	EntryPath      string     `json:"entry_path"`
	FileCount      int        `json:"file_count"`
	TotalBytes     int64      `json:"total_bytes"`
	ManifestSHA256 string     `json:"manifest_sha256"`
	SourceType     SourceType `json:"source_type"`
	Changelog      string     `json:"changelog,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Blob corresponds to the canonical SQLite table `blobs`.
type Blob struct {
	SHA256      string    `json:"sha256"`
	SizeBytes   int64     `json:"size_bytes"`
	ContentType string    `json:"content_type"`
	StorageKey  string    `json:"storage_key"`
	RefCount    int       `json:"ref_count"`
	CreatedAt   time.Time `json:"created_at"`
}

// VersionFile corresponds to the canonical SQLite table `version_files`.
type VersionFile struct {
	VersionID   string `json:"version_id"`
	RelPath     string `json:"rel_path"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
}

// ShareLink corresponds to the canonical SQLite table `share_links`.
type ShareLink struct {
	ID           string     `json:"id"`
	ProjectID    string     `json:"project_id"`
	VersionID    *string    `json:"version_id,omitempty"` // nil follows project's active_version_id
	Token        string     `json:"token"`
	AccessMode   AccessMode `json:"access_mode"`
	PasswordHash string     `json:"-"` // Never serialize to API responses.
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	ViewCount    int64      `json:"view_count"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// IsRevoked reports whether the share link has been revoked.
func (s *ShareLink) IsRevoked() bool {
	return s != nil && s.RevokedAt != nil
}

// IsExpired reports whether the share link has expired.
func (s *ShareLink) IsExpired(now time.Time) bool {
	return s != nil && s.ExpiresAt != nil && !now.Before(*s.ExpiresAt)
}

// Comment corresponds to the canonical SQLite table `comments`.
type Comment struct {
	ID          string          `json:"id"`
	ProjectID   string          `json:"project_id"`
	VersionID   string          `json:"version_id"`
	PagePath    string          `json:"page_path"`
	Kind        CommentKind     `json:"kind"`
	Category    CommentCategory `json:"category"`
	ParentID    *string         `json:"parent_id,omitempty"`
	AuthorName  string          `json:"author_name"`
	AuthorRole  AuthorRole      `json:"author_role"`
	Body        string          `json:"body"`
	AnchorX     *float64        `json:"anchor_x,omitempty"` // Normalized [0, 1]
	AnchorY     *float64        `json:"anchor_y,omitempty"` // Normalized [0, 1]
	AnchorW     *float64        `json:"anchor_w,omitempty"` // Normalized [0, 1]
	AnchorH     *float64        `json:"anchor_h,omitempty"` // Normalized [0, 1]
	AnchorLabel string          `json:"anchor_label,omitempty"`
	Persistent  bool            `json:"persistent"`
	PinNumber   int             `json:"pin_number"`
	Resolved    bool            `json:"resolved"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// PageSpec corresponds to the SQLite table `page_specs` storing online per-page PRD specs.
type PageSpec struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	PagePath     string    `json:"page_path"`
	Title        string    `json:"title"`
	SpecMarkdown string    `json:"spec_markdown"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Webhook corresponds to the SQLite table `webhooks` storing outbound notification targets.
type Webhook struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	URL       string          `json:"url"`
	Provider  WebhookProvider `json:"provider"`
	Events    []string        `json:"events"`
	Secret    string          `json:"-"` // Never serialize secret to API responses.
	Enabled   bool            `json:"enabled"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// APIToken corresponds to the canonical SQLite table `api_tokens`.
type APIToken struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	TokenPrefix string       `json:"token_prefix"`
	TokenHash   string       `json:"-"` // SHA-256 hex, never returned to clients.
	Scopes      []TokenScope `json:"scopes"`
	LastUsedAt  *time.Time   `json:"last_used_at,omitempty"`
	ExpiresAt   *time.Time   `json:"expires_at,omitempty"`
	RevokedAt   *time.Time   `json:"revoked_at,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
}

// IsRevoked reports whether the API token has been revoked.
func (t *APIToken) IsRevoked() bool {
	return t != nil && t.RevokedAt != nil
}

// IsExpired reports whether the API token has expired.
func (t *APIToken) IsExpired(now time.Time) bool {
	return t != nil && t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

// AuditLog corresponds to the canonical SQLite table `audit_logs`.
type AuditLog struct {
	ID         string    `json:"id"`
	Action     string    `json:"action"`
	Actor      string    `json:"actor"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	DetailJSON string    `json:"detail_json"`
	CreatedAt  time.Time `json:"created_at"`
}

// UploadSessionFile describes one planned file inside a two-phase upload session.
type UploadSessionFile struct {
	RelPath     string `json:"rel_path"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
}

// UploadSession corresponds to the SQLite table `upload_sessions`.
type UploadSession struct {
	ID             string              `json:"id"`
	ProjectSlug    string              `json:"project_slug"`
	ProjectName    string              `json:"project_name"`
	AutoCreate     bool                `json:"auto_create"`
	SourceType     SourceType          `json:"source_type"`
	EntryPath      string              `json:"entry_path"`
	ManifestSHA256 string              `json:"manifest_sha256"`
	Files          []UploadSessionFile `json:"files"`
	TotalBytes     int64               `json:"total_bytes"`
	ExpiresAt      time.Time           `json:"expires_at"`
	CreatedAt      time.Time           `json:"created_at"`
}

// IsExpired reports whether the upload session has expired.
func (u *UploadSession) IsExpired(now time.Time) bool {
	return u != nil && !now.Before(u.ExpiresAt)
}

// LocalProject corresponds to `local_projects` in `~/.devsite/local.db`.
type LocalProject struct {
	ID                   string     `json:"id"`
	Name                 string     `json:"name"`
	DirPath              string     `json:"dir_path"`
	ProjectSlug          string     `json:"project_slug,omitempty"`
	RemoteURL            string     `json:"remote_url,omitempty"`
	EntryPath            string     `json:"entry_path"`
	SourceType           SourceType `json:"source_type"`
	LastPublishedVersion int        `json:"last_published_version,omitempty"`
	LastPublishedURL     string     `json:"last_published_url,omitempty"`
	Watching             bool       `json:"watching"`
	LastOpenedAt         *time.Time `json:"last_opened_at,omitempty"`
	LastPublishedAt      *time.Time `json:"last_published_at,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
}

// LocalPublishHistory corresponds to `local_publish_history` in `~/.devsite/local.db`.
type LocalPublishHistory struct {
	ID             string    `json:"id"`
	LocalProjectID string    `json:"local_project_id"`
	RemoteURL      string    `json:"remote_url"`
	ProjectSlug    string    `json:"project_slug"`
	VersionNum     int       `json:"version_num"`
	PreviewURL     string    `json:"preview_url"`
	ManifestSHA256 string    `json:"manifest_sha256"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
}

// ManifestEntry is a minimal file record used to compute the canonical manifest SHA-256.
type ManifestEntry struct {
	RelPath   string
	SHA256    string
	SizeBytes int64
}

// ComputeManifestSHA256 calculates the canonical cross-platform manifest SHA-256 per docs/01 §2.3:
// entries sorted by UTF-8 raw byte order of rel_path, formatted as "<rel_path>\t<sha256>\t<size>\n".
func ComputeManifestSHA256(entries []ManifestEntry) (string, error) {
	normalized := make([]ManifestEntry, len(entries))
	for i, e := range entries {
		if err := ValidateRelPath(e.RelPath); err != nil {
			return "", err
		}
		sha := strings.ToLower(strings.TrimSpace(e.SHA256))
		if err := ValidateSHA256(sha); err != nil {
			return "", err
		}
		if e.SizeBytes < 0 {
			return "", NewError(ErrInvalidRequest, "file size_bytes must be non-negative")
		}
		normalized[i] = ManifestEntry{
			RelPath:   e.RelPath,
			SHA256:    sha,
			SizeBytes: e.SizeBytes,
		}
	}

	slices.SortFunc(normalized, func(a, b ManifestEntry) int {
		return strings.Compare(a.RelPath, b.RelPath)
	})

	// Reject duplicate rel_path entries.
	for i := 1; i < len(normalized); i++ {
		if normalized[i].RelPath == normalized[i-1].RelPath {
			return "", NewError(ErrInvalidRequest, "duplicate rel_path in manifest: "+normalized[i].RelPath)
		}
	}

	h := sha256.New()
	for _, e := range normalized {
		h.Write([]byte(e.RelPath))
		h.Write([]byte{'\t'})
		h.Write([]byte(e.SHA256))
		h.Write([]byte{'\t'})
		h.Write([]byte(strconv.FormatInt(e.SizeBytes, 10)))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
