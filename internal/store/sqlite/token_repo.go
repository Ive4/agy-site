package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

func (s *ServerStore) CreateAPIToken(ctx context.Context, t *domain.APIToken) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	scopesStr := domain.FormatScopes(t.Scopes)
	if scopesStr == "" {
		scopesStr = "read,publish,comment"
	}

	_, err := s.writeExec().ExecContext(ctx, `
		INSERT INTO api_tokens (
			id, name, token_prefix, token_hash, scopes,
			last_used_at, expires_at, revoked_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		t.ID, t.Name, t.TokenPrefix, t.TokenHash, scopesStr,
		formatNullTimeUTC(t.LastUsedAt), formatNullTimeUTC(t.ExpiresAt),
		formatNullTimeUTC(t.RevokedAt), formatTimeUTC(t.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert api_token: %w", err)
	}
	return nil
}

func (s *ServerStore) GetAPITokenByHash(ctx context.Context, tokenHash string) (*domain.APIToken, error) {
	return s.getAPITokenWhere(ctx, "token_hash = ?", tokenHash)
}

func (s *ServerStore) GetAPITokenByID(ctx context.Context, id string) (*domain.APIToken, error) {
	return s.getAPITokenWhere(ctx, "id = ?", id)
}

func (s *ServerStore) getAPITokenWhere(ctx context.Context, where string, arg any) (*domain.APIToken, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT id, name, token_prefix, token_hash, scopes,
		       last_used_at, expires_at, revoked_at, created_at
		FROM api_tokens WHERE `+where, arg)

	t, err := scanAPIToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrTokenNotFound, "api token not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get api_token: %w", err)
	}
	return t, nil
}

func (s *ServerStore) ListAPITokens(ctx context.Context) ([]domain.APIToken, error) {
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT id, name, token_prefix, token_hash, scopes,
		       last_used_at, expires_at, revoked_at, created_at
		FROM api_tokens
		ORDER BY created_at DESC, id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list api_tokens: %w", err)
	}
	defer rows.Close()

	out := make([]domain.APIToken, 0)
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *ServerStore) TouchAPITokenLastUsed(ctx context.Context, id string, usedAt time.Time) error {
	if usedAt.IsZero() {
		usedAt = time.Now().UTC()
	}
	_, err := s.writeExec().ExecContext(ctx, `
		UPDATE api_tokens SET last_used_at = ? WHERE id = ?
	`, formatTimeUTC(usedAt), id)
	if err != nil {
		return fmt.Errorf("touch api_token last_used_at: %w", err)
	}
	return nil
}

func (s *ServerStore) RevokeAPIToken(ctx context.Context, id string, revokedAt time.Time) error {
	if revokedAt.IsZero() {
		revokedAt = time.Now().UTC()
	}
	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE api_tokens SET revoked_at = ? WHERE id = ?
	`, formatTimeUTC(revokedAt), id)
	if err != nil {
		return fmt.Errorf("revoke api_token: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrTokenNotFound, "api token not found")
	}
	return nil
}

func scanAPIToken(r rowScanner) (*domain.APIToken, error) {
	var t domain.APIToken
	var scopesCSV, createdAt string
	var lastUsedAt, expiresAt, revokedAt sql.NullString

	if err := r.Scan(
		&t.ID, &t.Name, &t.TokenPrefix, &t.TokenHash, &scopesCSV,
		&lastUsedAt, &expiresAt, &revokedAt, &createdAt,
	); err != nil {
		return nil, err
	}
	var err error
	if t.Scopes, err = domain.ParseScopes(scopesCSV); err != nil {
		return nil, err
	}
	if t.LastUsedAt, err = parseNullTimeUTC(lastUsedAt); err != nil {
		return nil, err
	}
	if t.ExpiresAt, err = parseNullTimeUTC(expiresAt); err != nil {
		return nil, err
	}
	if t.RevokedAt, err = parseNullTimeUTC(revokedAt); err != nil {
		return nil, err
	}
	if t.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	return &t, nil
}
