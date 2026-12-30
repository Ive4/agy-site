package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

func (s *ServerStore) CreateShareLink(ctx context.Context, sl *domain.ShareLink) error {
	if sl.CreatedAt.IsZero() {
		sl.CreatedAt = time.Now().UTC()
	}
	if sl.AccessMode == "" {
		sl.AccessMode = domain.AccessPublic
	}
	var pwHash sql.NullString
	if sl.PasswordHash != "" {
		pwHash = sql.NullString{String: sl.PasswordHash, Valid: true}
	}

	_, err := s.writeExec().ExecContext(ctx, `
		INSERT INTO share_links (
			id, project_id, version_id, token, access_mode,
			password_hash, expires_at, view_count, revoked_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		sl.ID, sl.ProjectID, ptrToNullString(sl.VersionID), sl.Token, string(sl.AccessMode),
		pwHash, formatNullTimeUTC(sl.ExpiresAt), sl.ViewCount, formatNullTimeUTC(sl.RevokedAt),
		formatTimeUTC(sl.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert share_link: %w", err)
	}
	return nil
}

func (s *ServerStore) GetShareLinkByToken(ctx context.Context, token string) (*domain.ShareLink, error) {
	return s.getShareLinkWhere(ctx, "token = ?", token)
}

func (s *ServerStore) GetShareLinkByID(ctx context.Context, id string) (*domain.ShareLink, error) {
	return s.getShareLinkWhere(ctx, "id = ?", id)
}

func (s *ServerStore) getShareLinkWhere(ctx context.Context, where string, arg any) (*domain.ShareLink, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT id, project_id, version_id, token, access_mode,
		       password_hash, expires_at, view_count, revoked_at, created_at
		FROM share_links WHERE `+where, arg)

	sl, err := scanShareLink(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrShareNotFound, "share link not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get share_link: %w", err)
	}
	return sl, nil
}

func (s *ServerStore) ListShareLinks(ctx context.Context, projectID string) ([]domain.ShareLink, error) {
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT id, project_id, version_id, token, access_mode,
		       password_hash, expires_at, view_count, revoked_at, created_at
		FROM share_links
		WHERE project_id = ?
		ORDER BY created_at DESC, id DESC
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list share_links: %w", err)
	}
	defer rows.Close()

	out := make([]domain.ShareLink, 0)
	for rows.Next() {
		sl, err := scanShareLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sl)
	}
	return out, rows.Err()
}

func (s *ServerStore) IncrementShareLinkView(ctx context.Context, id string) error {
	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE share_links SET view_count = view_count + 1 WHERE id = ?
	`, id)
	if err != nil {
		return fmt.Errorf("increment share_link view: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrShareNotFound, "share link not found")
	}
	return nil
}

func (s *ServerStore) RevokeShareLink(ctx context.Context, id string, revokedAt time.Time) error {
	if revokedAt.IsZero() {
		revokedAt = time.Now().UTC()
	}
	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE share_links SET revoked_at = ? WHERE id = ?
	`, formatTimeUTC(revokedAt), id)
	if err != nil {
		return fmt.Errorf("revoke share_link: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrShareNotFound, "share link not found")
	}
	return nil
}

func scanShareLink(r rowScanner) (*domain.ShareLink, error) {
	var sl domain.ShareLink
	var versionID, pwHash, expiresAt, revokedAt sql.NullString
	var accessMode, createdAt string

	if err := r.Scan(
		&sl.ID, &sl.ProjectID, &versionID, &sl.Token, &accessMode,
		&pwHash, &expiresAt, &sl.ViewCount, &revokedAt, &createdAt,
	); err != nil {
		return nil, err
	}
	sl.VersionID = nullStringPtr(versionID)
	sl.AccessMode = domain.AccessMode(accessMode)
	if pwHash.Valid {
		sl.PasswordHash = pwHash.String
	}
	var err error
	if sl.ExpiresAt, err = parseNullTimeUTC(expiresAt); err != nil {
		return nil, err
	}
	if sl.RevokedAt, err = parseNullTimeUTC(revokedAt); err != nil {
		return nil, err
	}
	if sl.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	return &sl, nil
}
