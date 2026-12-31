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

const commentColumns = `
	id, project_id, version_id, page_path, kind, category, parent_id,
	author_name, author_role, body, anchor_x, anchor_y, anchor_w, anchor_h,
	anchor_label, persistent, pin_number, resolved, created_at, updated_at
`

func (s *ServerStore) CreateComment(ctx context.Context, c *domain.Comment) error {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = c.CreatedAt
	}
	if c.PagePath == "" {
		c.PagePath = "/"
	}
	if c.Kind == "" {
		c.Kind = domain.CommentKindReview
	}
	if c.Category == "" {
		c.Category = domain.CommentCategoryGeneral
	}
	if c.AuthorRole == "" {
		c.AuthorRole = domain.AuthorRoleReviewer
	}
	if err := domain.ValidateCommentKind(c.Kind); err != nil {
		return err
	}
	if err := domain.ValidateCommentCategory(c.Category); err != nil {
		return err
	}
	if err := domain.ValidateAuthorRole(c.AuthorRole); err != nil {
		return err
	}
	if err := domain.ValidateCommentBox(c.AnchorX, c.AnchorY, c.AnchorW, c.AnchorH); err != nil {
		return err
	}

	return s.Tx(ctx, func(tx store.Store) error {
		st := tx.(*ServerStore)
		if c.ParentID == nil && c.PinNumber == 0 {
			var nextPin int
			if err := st.readExec().QueryRowContext(ctx, `
				SELECT COALESCE(MAX(pin_number), 0) + 1
				FROM comments
				WHERE project_id = ? AND page_path = ? AND parent_id IS NULL
			`, c.ProjectID, c.PagePath).Scan(&nextPin); err != nil {
				return fmt.Errorf("compute next pin_number: %w", err)
			}
			c.PinNumber = nextPin
		}

		_, err := st.writeExec().ExecContext(ctx, `
			INSERT INTO comments (`+commentColumns+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			c.ID, c.ProjectID, c.VersionID, c.PagePath, string(c.Kind), string(c.Category), ptrToNullString(c.ParentID),
			c.AuthorName, string(c.AuthorRole), c.Body,
			ptrToNullFloat64(c.AnchorX), ptrToNullFloat64(c.AnchorY), ptrToNullFloat64(c.AnchorW), ptrToNullFloat64(c.AnchorH),
			c.AnchorLabel, boolToInt(c.Persistent), c.PinNumber, boolToInt(c.Resolved),
			formatTimeUTC(c.CreatedAt), formatTimeUTC(c.UpdatedAt),
		)
		if err != nil {
			return fmt.Errorf("insert comment: %w", err)
		}
		return nil
	})
}

func (s *ServerStore) GetCommentByID(ctx context.Context, id string) (*domain.Comment, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT `+commentColumns+`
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
		if f.IncludeInherited {
			conds = append(conds, "(version_id = ? OR (persistent = 1 AND kind = 'spec') OR parent_id IN (SELECT id FROM comments WHERE project_id = ? AND persistent = 1 AND kind = 'spec'))")
			args = append(args, f.VersionID, projectID)
		} else {
			conds = append(conds, "version_id = ?")
			args = append(args, f.VersionID)
		}
	}
	if f.PagePath != "" {
		conds = append(conds, "page_path = ?")
		args = append(args, f.PagePath)
	}
	if f.Kind != "" {
		conds = append(conds, "kind = ?")
		args = append(args, string(f.Kind))
	}
	if f.Category != "" {
		conds = append(conds, "category = ?")
		args = append(args, string(f.Category))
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
		SELECT `+commentColumns+`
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

func (s *ServerStore) UpdateComment(ctx context.Context, c *domain.Comment) error {
	if c.Category == "" {
		c.Category = domain.CommentCategoryGeneral
	}
	if err := domain.ValidateCommentCategory(c.Category); err != nil {
		return err
	}
	if err := domain.ValidateCommentBox(c.AnchorX, c.AnchorY, c.AnchorW, c.AnchorH); err != nil {
		return err
	}
	c.UpdatedAt = time.Now().UTC()

	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE comments
		SET body = ?, category = ?, anchor_label = ?,
		    anchor_x = ?, anchor_y = ?, anchor_w = ?, anchor_h = ?,
		    persistent = ?, resolved = ?, updated_at = ?
		WHERE id = ?
	`,
		c.Body, string(c.Category), c.AnchorLabel,
		ptrToNullFloat64(c.AnchorX), ptrToNullFloat64(c.AnchorY),
		ptrToNullFloat64(c.AnchorW), ptrToNullFloat64(c.AnchorH),
		boolToInt(c.Persistent), boolToInt(c.Resolved), formatTimeUTC(c.UpdatedAt),
		c.ID,
	)
	if err != nil {
		return fmt.Errorf("update comment: %w", err)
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

func (s *ServerStore) UpdateCommentResolved(ctx context.Context, id string, resolved bool) error {
	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE comments SET resolved = ?, updated_at = ? WHERE id = ?
	`, boolToInt(resolved), formatTimeUTC(time.Now().UTC()), id)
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
	var kind, category, authorRole string
	var parentID sql.NullString
	var anchorX, anchorY, anchorW, anchorH sql.NullFloat64
	var persistentInt, resolvedInt int
	var createdAt, updatedAt string

	if err := r.Scan(
		&c.ID, &c.ProjectID, &c.VersionID, &c.PagePath, &kind, &category, &parentID,
		&c.AuthorName, &authorRole, &c.Body, &anchorX, &anchorY, &anchorW, &anchorH,
		&c.AnchorLabel, &persistentInt, &c.PinNumber, &resolvedInt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	c.Kind = domain.CommentKind(kind)
	c.Category = domain.CommentCategory(category)
	c.ParentID = nullStringPtr(parentID)
	c.AuthorRole = domain.AuthorRole(authorRole)
	c.AnchorX = nullFloat64Ptr(anchorX)
	c.AnchorY = nullFloat64Ptr(anchorY)
	c.AnchorW = nullFloat64Ptr(anchorW)
	c.AnchorH = nullFloat64Ptr(anchorH)
	c.Persistent = persistentInt != 0
	c.Resolved = resolvedInt != 0
	var err error
	if c.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	if strings.TrimSpace(updatedAt) != "" {
		if c.UpdatedAt, err = parseTimeUTC(updatedAt); err != nil {
			return nil, err
		}
	} else {
		c.UpdatedAt = c.CreatedAt
	}
	return &c, nil
}
