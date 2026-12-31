package store

import (
	"context"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

// ListProjectsFilter controls project listing search and pagination.
type ListProjectsFilter struct {
	Query        string
	Folder       string
	Tag          string
	DemandStatus domain.DemandStatus
	Limit        int
	Offset       int
}

// ListCommentsFilter controls comment listing filters and pagination.
type ListCommentsFilter struct {
	VersionID        string
	PagePath         string
	Kind             domain.CommentKind
	Category         domain.CommentCategory
	IncludeInherited bool
	Resolved         *bool
	Limit            int
	Offset           int
}

// ListAuditLogsFilter controls audit log listing filters and pagination.
type ListAuditLogsFilter struct {
	TargetType string
	TargetID   string
	Limit      int
	Offset     int
}

// Store aggregates all persistence repositories required by `devsite serve`
// with transactional execution support.
type Store interface {
	// Tx executes fn within a single SQLite BEGIN IMMEDIATE transaction.
	// If fn returns a non-nil error, the transaction is rolled back.
	Tx(ctx context.Context, fn func(tx Store) error) error
	Ping(ctx context.Context) error
	JournalMode(ctx context.Context) (string, error)
	Close() error

	// Projects
	CreateProject(ctx context.Context, p *domain.Project) error
	GetProjectByID(ctx context.Context, id string) (*domain.Project, error)
	GetProjectBySlug(ctx context.Context, slug string) (*domain.Project, error)
	ListProjects(ctx context.Context, f ListProjectsFilter) ([]domain.Project, int, error)
	ListProjectFacets(ctx context.Context) (folders []string, tags []string, err error)
	UpdateProject(ctx context.Context, p *domain.Project) error
	SetActiveVersion(ctx context.Context, projectID, versionID string) error
	DeleteProject(ctx context.Context, projectID string) error

	// Versions & Files
	NextVersionNum(ctx context.Context, projectID string) (int, error)
	CreateVersionWithFiles(ctx context.Context, v *domain.Version, files []domain.VersionFile) error
	GetVersionByID(ctx context.Context, id string) (*domain.Version, error)
	GetVersionByNum(ctx context.Context, projectID string, versionNum int) (*domain.Version, error)
	ListVersions(ctx context.Context, projectID string) ([]domain.Version, error)
	ListVersionFiles(ctx context.Context, versionID string) ([]domain.VersionFile, error)
	GetVersionFile(ctx context.Context, versionID, relPath string) (*domain.VersionFile, error)
	// DeleteVersion deletes a non-active version and decrements blob ref_counts.
	// Returns domain.ErrVersionActiveConflict if versionID is the project's active version.
	DeleteVersion(ctx context.Context, versionID string) (releasedBlobs []string, err error)
	// DeleteVersionForce deletes a version even if active (switching active_version_id to next newest or NULL).
	DeleteVersionForce(ctx context.Context, versionID string) (releasedBlobs []string, err error)

	// Blobs (metadata & reference counts)
	FindExistingBlobs(ctx context.Context, sha256List []string) (map[string]domain.Blob, error)
	GetBlob(ctx context.Context, sha256 string) (*domain.Blob, error)
	HasBlob(ctx context.Context, sha256 string) (bool, error)
	UpsertBlob(ctx context.Context, b *domain.Blob) error
	TouchBlobs(ctx context.Context, sha256List []string, at time.Time) error
	AdjustBlobRefCounts(ctx context.Context, deltas map[string]int) error
	ReconcileBlobRefCounts(ctx context.Context) (int64, error)
	ListUnreferencedBlobs(ctx context.Context, createdBefore time.Time, limit int) ([]domain.Blob, error)
	DeleteBlobRecord(ctx context.Context, sha256 string) error
	// DeleteUnreferencedBlobRecord atomically deletes a blob only if ref_count=0 and created_at < createdBefore.
	DeleteUnreferencedBlobRecord(ctx context.Context, sha256 string, createdBefore time.Time) (bool, error)

	// UploadSessions (two-phase CAS publish)
	CreateUploadSession(ctx context.Context, s *domain.UploadSession) error
	GetUploadSession(ctx context.Context, id string) (*domain.UploadSession, error)
	DeleteUploadSession(ctx context.Context, id string) error
	DeleteExpiredUploadSessions(ctx context.Context, now time.Time) (int64, error)
	ListActiveSessionBlobs(ctx context.Context, now time.Time) (map[string]struct{}, error)

	// ShareLinks
	CreateShareLink(ctx context.Context, s *domain.ShareLink) error
	GetShareLinkByToken(ctx context.Context, token string) (*domain.ShareLink, error)
	GetShareLinkByID(ctx context.Context, id string) (*domain.ShareLink, error)
	ListShareLinks(ctx context.Context, projectID string) ([]domain.ShareLink, error)
	IncrementShareLinkView(ctx context.Context, id string) error
	RevokeShareLink(ctx context.Context, id string, revokedAt time.Time) error

	// Comments
	CreateComment(ctx context.Context, c *domain.Comment) error
	GetCommentByID(ctx context.Context, id string) (*domain.Comment, error)
	ListComments(ctx context.Context, projectID string, f ListCommentsFilter) ([]domain.Comment, int, error)
	UpdateComment(ctx context.Context, c *domain.Comment) error
	UpdateCommentResolved(ctx context.Context, id string, resolved bool) error
	DeleteComment(ctx context.Context, id string) error

	// PageSpecs
	UpsertPageSpec(ctx context.Context, ps *domain.PageSpec) error
	GetPageSpec(ctx context.Context, projectID, pagePath string) (*domain.PageSpec, error)
	ListPageSpecs(ctx context.Context, projectID string) ([]domain.PageSpec, error)
	DeletePageSpec(ctx context.Context, projectID, pagePath string) error

	// Webhooks
	CreateWebhook(ctx context.Context, w *domain.Webhook) error
	GetWebhookByID(ctx context.Context, id string) (*domain.Webhook, error)
	ListWebhooks(ctx context.Context) ([]domain.Webhook, error)
	UpdateWebhook(ctx context.Context, w *domain.Webhook) error
	DeleteWebhook(ctx context.Context, id string) error
	ListEnabledWebhooksForEvent(ctx context.Context, event string) ([]domain.Webhook, error)

	// APITokens
	CreateAPIToken(ctx context.Context, t *domain.APIToken) error
	GetAPITokenByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error)
	GetAPITokenByID(ctx context.Context, id string) (*domain.APIToken, error)
	ListAPITokens(ctx context.Context) ([]domain.APIToken, error)
	TouchAPITokenLastUsed(ctx context.Context, id string, usedAt time.Time) error
	RevokeAPIToken(ctx context.Context, id string, revokedAt time.Time) error

	// AuditLogs
	AppendAuditLog(ctx context.Context, log *domain.AuditLog) error
	ListAuditLogs(ctx context.Context, f ListAuditLogsFilter) ([]domain.AuditLog, int, error)
}

// LocalStore defines persistence for the local prototype daemon (`~/.devsite/local.db`).
type LocalStore interface {
	Ping(ctx context.Context) error
	Close() error

	UpsertLocalProject(ctx context.Context, p *domain.LocalProject) error
	GetLocalProjectByID(ctx context.Context, id string) (*domain.LocalProject, error)
	GetLocalProjectByDir(ctx context.Context, dirPath string) (*domain.LocalProject, error)
	ListLocalProjects(ctx context.Context) ([]domain.LocalProject, error)
	DeleteLocalProject(ctx context.Context, id string) error

	AppendLocalPublishHistory(ctx context.Context, h *domain.LocalPublishHistory) error
	ListLocalPublishHistory(ctx context.Context, localProjectID string, limit int) ([]domain.LocalPublishHistory, error)
}
