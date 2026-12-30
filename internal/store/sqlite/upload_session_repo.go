package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

func (s *ServerStore) CreateUploadSession(ctx context.Context, u *domain.UploadSession) error {
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	if u.SourceType == "" {
		u.SourceType = domain.SourceStaticDir
	}
	if u.EntryPath == "" {
		u.EntryPath = "index.html"
	}
	filesJSON, err := json.Marshal(u.Files)
	if err != nil {
		return fmt.Errorf("marshal upload session files: %w", err)
	}

	_, err = s.writeExec().ExecContext(ctx, `
		INSERT INTO upload_sessions (
			id, project_slug, project_name, auto_create, source_type,
			entry_path, manifest_sha256, files_json, total_bytes, expires_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		u.ID, u.ProjectSlug, u.ProjectName, boolToInt(u.AutoCreate), string(u.SourceType),
		u.EntryPath, u.ManifestSHA256, string(filesJSON), u.TotalBytes,
		formatTimeUTC(u.ExpiresAt), formatTimeUTC(u.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert upload_session: %w", err)
	}
	return nil
}

func (s *ServerStore) GetUploadSession(ctx context.Context, id string) (*domain.UploadSession, error) {
	var u domain.UploadSession
	var autoCreateInt int
	var sourceType, filesJSON, expiresAt, createdAt string

	err := s.readExec().QueryRowContext(ctx, `
		SELECT id, project_slug, project_name, auto_create, source_type,
		       entry_path, manifest_sha256, files_json, total_bytes, expires_at, created_at
		FROM upload_sessions WHERE id = ?
	`, id).Scan(
		&u.ID, &u.ProjectSlug, &u.ProjectName, &autoCreateInt, &sourceType,
		&u.EntryPath, &u.ManifestSHA256, &filesJSON, &u.TotalBytes, &expiresAt, &createdAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrPublishSessionExpired, "upload session not found or expired")
	}
	if err != nil {
		return nil, fmt.Errorf("get upload_session: %w", err)
	}

	u.AutoCreate = autoCreateInt != 0
	u.SourceType = domain.SourceType(sourceType)
	if err := json.Unmarshal([]byte(filesJSON), &u.Files); err != nil {
		return nil, fmt.Errorf("unmarshal upload_session files: %w", err)
	}
	if u.ExpiresAt, err = parseTimeUTC(expiresAt); err != nil {
		return nil, err
	}
	if u.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *ServerStore) DeleteUploadSession(ctx context.Context, id string) error {
	_, err := s.writeExec().ExecContext(ctx, `DELETE FROM upload_sessions WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete upload_session: %w", err)
	}
	return nil
}

func (s *ServerStore) DeleteExpiredUploadSessions(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.writeExec().ExecContext(ctx, `
		DELETE FROM upload_sessions WHERE expires_at <= ?
	`, formatTimeUTC(now))
	if err != nil {
		return 0, fmt.Errorf("delete expired upload_sessions: %w", err)
	}
	return res.RowsAffected()
}

// ListActiveSessionBlobs returns the set of all blob SHA-256 hashes referenced by non-expired upload sessions,
// ensuring GC never reclaims blobs belonging to in-flight two-phase publishes.
func (s *ServerStore) ListActiveSessionBlobs(ctx context.Context, now time.Time) (map[string]struct{}, error) {
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT files_json FROM upload_sessions WHERE expires_at > ?
	`, formatTimeUTC(now))
	if err != nil {
		return nil, fmt.Errorf("list active upload_sessions: %w", err)
	}
	defer rows.Close()

	active := make(map[string]struct{})
	for rows.Next() {
		var filesJSON string
		if err := rows.Scan(&filesJSON); err != nil {
			return nil, err
		}
		var files []domain.UploadSessionFile
		if err := json.Unmarshal([]byte(filesJSON), &files); err != nil {
			return nil, fmt.Errorf("decode active upload session files: %w", err)
		}
		for _, f := range files {
			if f.SHA256 != "" {
				active[f.SHA256] = struct{}{}
			}
		}
	}
	return active, rows.Err()
}
