package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

func (s *ServerStore) UpsertPageSpec(ctx context.Context, ps *domain.PageSpec) error {
	if ps.UpdatedAt.IsZero() {
		ps.UpdatedAt = time.Now().UTC()
	}
	var savedID string
	err := s.writeExec().QueryRowContext(ctx, `
		INSERT INTO page_specs (id, project_id, page_path, title, spec_markdown, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, page_path) DO UPDATE SET
			title = excluded.title,
			spec_markdown = excluded.spec_markdown,
			updated_at = excluded.updated_at
		RETURNING id
	`,
		ps.ID, ps.ProjectID, ps.PagePath, ps.Title, ps.SpecMarkdown, formatTimeUTC(ps.UpdatedAt),
	).Scan(&savedID)
	if err != nil {
		return fmt.Errorf("upsert page spec: %w", err)
	}
	ps.ID = savedID
	return nil
}

func (s *ServerStore) GetPageSpec(ctx context.Context, projectID, pagePath string) (*domain.PageSpec, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT id, project_id, page_path, title, spec_markdown, updated_at
		FROM page_specs
		WHERE project_id = ? AND page_path = ?
	`, projectID, pagePath)
	ps, err := scanPageSpec(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrPageSpecNotFound, "page spec not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get page spec: %w", err)
	}
	return ps, nil
}

func (s *ServerStore) ListPageSpecs(ctx context.Context, projectID string) ([]domain.PageSpec, error) {
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT id, project_id, page_path, title, spec_markdown, updated_at
		FROM page_specs
		WHERE project_id = ?
		ORDER BY page_path ASC
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list page specs: %w", err)
	}
	defer rows.Close()

	items := make([]domain.PageSpec, 0)
	for rows.Next() {
		ps, err := scanPageSpec(rows)
		if err != nil {
			return nil, fmt.Errorf("scan page spec: %w", err)
		}
		items = append(items, *ps)
	}
	return items, rows.Err()
}

func (s *ServerStore) DeletePageSpec(ctx context.Context, projectID, pagePath string) error {
	res, err := s.writeExec().ExecContext(ctx, `
		DELETE FROM page_specs WHERE project_id = ? AND page_path = ?
	`, projectID, pagePath)
	if err != nil {
		return fmt.Errorf("delete page spec: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrPageSpecNotFound, "page spec not found")
	}
	return nil
}

func scanPageSpec(r rowScanner) (*domain.PageSpec, error) {
	var ps domain.PageSpec
	var updatedAt string
	if err := r.Scan(&ps.ID, &ps.ProjectID, &ps.PagePath, &ps.Title, &ps.SpecMarkdown, &updatedAt); err != nil {
		return nil, err
	}
	var err error
	if ps.UpdatedAt, err = parseTimeUTC(updatedAt); err != nil {
		return nil, err
	}
	return &ps, nil
}
