package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

func (l *LocalStore) UpsertLocalProject(ctx context.Context, p *domain.LocalProject) error {
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.EntryPath == "" {
		p.EntryPath = "index.html"
	}
	if p.SourceType == "" {
		p.SourceType = domain.SourceStaticDir
	}

	_, err := l.wdb.ExecContext(ctx, `
		INSERT INTO local_projects (
			id, name, dir_path, project_slug, remote_url, entry_path, source_type,
			last_published_version, last_published_url, watching,
			last_opened_at, last_published_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(dir_path) DO UPDATE SET
			name                   = excluded.name,
			project_slug           = excluded.project_slug,
			remote_url             = excluded.remote_url,
			entry_path             = excluded.entry_path,
			source_type            = excluded.source_type,
			last_published_version = excluded.last_published_version,
			last_published_url     = excluded.last_published_url,
			watching               = excluded.watching,
			last_opened_at         = excluded.last_opened_at,
			last_published_at      = excluded.last_published_at
	`,
		p.ID, p.Name, p.DirPath, p.ProjectSlug, p.RemoteURL, p.EntryPath, string(p.SourceType),
		p.LastPublishedVersion, p.LastPublishedURL, boolToInt(p.Watching),
		formatNullTimeUTC(p.LastOpenedAt), formatNullTimeUTC(p.LastPublishedAt),
		formatTimeUTC(p.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("upsert local_project: %w", err)
	}
	return nil
}

func (l *LocalStore) GetLocalProjectByID(ctx context.Context, id string) (*domain.LocalProject, error) {
	return l.getLocalProjectWhere(ctx, "id = ?", id)
}

func (l *LocalStore) GetLocalProjectByDir(ctx context.Context, dirPath string) (*domain.LocalProject, error) {
	return l.getLocalProjectWhere(ctx, "dir_path = ?", dirPath)
}

func (l *LocalStore) getLocalProjectWhere(ctx context.Context, where string, arg any) (*domain.LocalProject, error) {
	row := l.rdb.QueryRowContext(ctx, `
		SELECT id, name, dir_path, project_slug, remote_url, entry_path, source_type,
		       last_published_version, last_published_url, watching,
		       last_opened_at, last_published_at, created_at
		FROM local_projects WHERE `+where, arg)

	p, err := scanLocalProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrProjectNotFound, "local project not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get local_project: %w", err)
	}
	return p, nil
}

func (l *LocalStore) ListLocalProjects(ctx context.Context) ([]domain.LocalProject, error) {
	rows, err := l.rdb.QueryContext(ctx, `
		SELECT id, name, dir_path, project_slug, remote_url, entry_path, source_type,
		       last_published_version, last_published_url, watching,
		       last_opened_at, last_published_at, created_at
		FROM local_projects
		ORDER BY COALESCE(last_opened_at, created_at) DESC, id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list local_projects: %w", err)
	}
	defer rows.Close()

	out := make([]domain.LocalProject, 0)
	for rows.Next() {
		p, err := scanLocalProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (l *LocalStore) DeleteLocalProject(ctx context.Context, id string) error {
	res, err := l.wdb.ExecContext(ctx, `DELETE FROM local_projects WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete local_project: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrProjectNotFound, "local project not found")
	}
	return nil
}

func (l *LocalStore) AppendLocalPublishHistory(ctx context.Context, h *domain.LocalPublishHistory) error {
	if h.CreatedAt.IsZero() {
		h.CreatedAt = time.Now().UTC()
	}
	if h.Status == "" {
		h.Status = "succeeded"
	}
	_, err := l.wdb.ExecContext(ctx, `
		INSERT INTO local_publish_history (
			id, local_project_id, remote_url, project_slug, version_num,
			preview_url, manifest_sha256, status, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		h.ID, h.LocalProjectID, h.RemoteURL, h.ProjectSlug, h.VersionNum,
		h.PreviewURL, h.ManifestSHA256, h.Status, formatTimeUTC(h.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert local_publish_history: %w", err)
	}
	return nil
}

func (l *LocalStore) ListLocalPublishHistory(ctx context.Context, localProjectID string, limit int) ([]domain.LocalPublishHistory, error) {
	if limit <= 0 {
		limit = 20
	}
	var rows *sql.Rows
	var err error
	if localProjectID != "" {
		rows, err = l.rdb.QueryContext(ctx, `
			SELECT id, local_project_id, remote_url, project_slug, version_num,
			       preview_url, manifest_sha256, status, created_at
			FROM local_publish_history
			WHERE local_project_id = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		`, localProjectID, limit)
	} else {
		rows, err = l.rdb.QueryContext(ctx, `
			SELECT id, local_project_id, remote_url, project_slug, version_num,
			       preview_url, manifest_sha256, status, created_at
			FROM local_publish_history
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list local_publish_history: %w", err)
	}
	defer rows.Close()

	out := make([]domain.LocalPublishHistory, 0)
	for rows.Next() {
		var h domain.LocalPublishHistory
		var createdAt string
		if err := rows.Scan(
			&h.ID, &h.LocalProjectID, &h.RemoteURL, &h.ProjectSlug, &h.VersionNum,
			&h.PreviewURL, &h.ManifestSHA256, &h.Status, &createdAt,
		); err != nil {
			return nil, err
		}
		if h.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func scanLocalProject(r rowScanner) (*domain.LocalProject, error) {
	var p domain.LocalProject
	var sourceType, createdAt string
	var watchingInt int
	var lastOpenedAt, lastPublishedAt sql.NullString

	if err := r.Scan(
		&p.ID, &p.Name, &p.DirPath, &p.ProjectSlug, &p.RemoteURL, &p.EntryPath, &sourceType,
		&p.LastPublishedVersion, &p.LastPublishedURL, &watchingInt,
		&lastOpenedAt, &lastPublishedAt, &createdAt,
	); err != nil {
		return nil, err
	}
	p.SourceType = domain.SourceType(sourceType)
	p.Watching = watchingInt != 0
	var err error
	if p.LastOpenedAt, err = parseNullTimeUTC(lastOpenedAt); err != nil {
		return nil, err
	}
	if p.LastPublishedAt, err = parseNullTimeUTC(lastPublishedAt); err != nil {
		return nil, err
	}
	if p.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	return &p, nil
}
