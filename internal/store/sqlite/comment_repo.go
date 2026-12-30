package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/store"
)

func (s *ServerStore) CreateComment(ctx context.Context, c *domain.Comment) error {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.PagePath == "" {
		c.PagePath = "/"
	}
	_, err := s.writeExec().ExecContext(ctx, `
		INSERT INTO comments (
			id, project_id, version_id, page_path, author_name,
			body, anchor_x, anchor_y, resolved, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		c.ID, c.ProjectID, c.VersionID, c.PagePath, c.AuthorName,
		c.Body, ptrToNullFloat64(c.AnchorX), ptrToNullFloat64(c.AnchorY),
		boolToInt(c.Resolved), formatTimeUTC(c.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert comment: %w", err)
	}
	return nil
}

func (s *ServerStore) GetCommentByID(ctx context.Context, id string) (*domain.Comment, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT id, project_id, version_id, page_path, author_name,
		       body, anchor_x, anchor_y, resolved, created_at
		FROM comments WHERE id = ?
	`, id)
	c, err := scanComment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrCommentNotFound, "comment not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get comment: %w", err)
	}
	return c, nil
}

func (s *ServerStore) ListComments(ctx context.Context, projectID string, f store.ListCommentsFilter) ([]domain.Comment, int, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	conds := []string{"project_id = ?"}
	args := []any{projectID}
	if f.VersionID != "" {
		conds = append(conds, "version_id = ?")
		args = append(args, f.VersionID)
	}
	if f.PagePath != "" {
		conds = append(conds, "page_path = ?")
		args = append(args, f.PagePath)
	}
	if f.Resolved != nil {
		conds = append(conds, "resolved = ?")
		args = append(args, boolToInt(*f.Resolved))
	}
	where := "WHERE " + strings.Join(conds, " AND ")

	var total int
	if err := s.readExec().QueryRowContext(ctx, "SELECT COUNT(*) FROM comments "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count comments: %w", err)
	}

	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT id, project_id, version_id, page_path, author_name,
		       body, anchor_x, anchor_y, resolved, created_at
		FROM comments `+where+`
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?
	`, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list comments: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Comment, 0)
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *c)
	}
	return items, total, rows.Err()
}

func (s *ServerStore) UpdateCommentResolved(ctx context.Context, id string, resolved bool) error {
	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE comments SET resolved = ? WHERE id = ?
	`, boolToInt(resolved), id)
	if err != nil {
		return fmt.Errorf("update comment resolved: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrCommentNotFound, "comment not found")
	}
	return nil
}

func (s *ServerStore) DeleteComment(ctx context.Context, id string) error {
	res, err := s.writeExec().ExecContext(ctx, `DELETE FROM comments WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrCommentNotFound, "comment not found")
	}
	return nil
}

func scanComment(r rowScanner) (*domain.Comment, error) {
	var c domain.Comment
	var anchorX, anchorY sql.NullFloat64
	var resolvedInt int
	var createdAt string

	if err := r.Scan(
		&c.ID, &c.ProjectID, &c.VersionID, &c.PagePath, &c.AuthorName,
		&c.Body, &anchorX, &anchorY, &resolvedInt, &createdAt,
	); err != nil {
		return nil, err
	}
	c.AnchorX = nullFloat64Ptr(anchorX)
	c.AnchorY = nullFloat64Ptr(anchorY)
	c.Resolved = resolvedInt != 0
	var err error
	if c.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	return &c, nil
}
