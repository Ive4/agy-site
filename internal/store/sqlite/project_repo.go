package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/store"
)

func marshalTagsJSON(tags []string) string {
	norm := domain.NormalizeTags(tags)
	b, err := json.Marshal(norm)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func unmarshalTagsJSON(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{}
	}
	return domain.NormalizeTags(out)
}

func (s *ServerStore) CreateProject(ctx context.Context, p *domain.Project) error {
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	if p.UpdatedAt.IsZero() {
		p.UpdatedAt = p.CreatedAt
	}
	if p.AccessMode == "" {
		p.AccessMode = domain.AccessPublic
	}
	if p.DemandStatus == "" {
		p.DemandStatus = domain.DemandDraft
	}
	if err := domain.ValidateDemandStatus(p.DemandStatus); err != nil {
		return err
	}
	p.Tags = domain.NormalizeTags(p.Tags)
	p.Folder = strings.TrimSpace(p.Folder)

	var pwHash sql.NullString
	if p.PasswordHash != "" {
		pwHash = sql.NullString{String: p.PasswordHash, Valid: true}
	}

	_, err := s.writeExec().ExecContext(ctx, `
		INSERT INTO projects (
			id, slug, name, description, folder, tags_json, demand_status, spec_markdown,
			active_version_id, access_mode, password_hash, expires_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		p.ID, p.Slug, p.Name, p.Description, p.Folder, marshalTagsJSON(p.Tags),
		string(p.DemandStatus), p.SpecMarkdown, ptrToNullString(p.ActiveVersionID),
		string(p.AccessMode), pwHash, formatNullTimeUTC(p.ExpiresAt),
		formatTimeUTC(p.CreatedAt), formatTimeUTC(p.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return domain.WrapError(domain.ErrSlugConflict, fmt.Sprintf("project slug %q already exists", p.Slug), err)
		}
		return fmt.Errorf("insert project: %w", err)
	}
	return nil
}

func (s *ServerStore) GetProjectByID(ctx context.Context, id string) (*domain.Project, error) {
	return s.getProjectWhere(ctx, "id = ?", id)
}

func (s *ServerStore) GetProjectBySlug(ctx context.Context, slug string) (*domain.Project, error) {
	return s.getProjectWhere(ctx, "slug = ?", slug)
}

func (s *ServerStore) getProjectWhere(ctx context.Context, where string, arg any) (*domain.Project, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT id, slug, name, description, folder, tags_json, demand_status, spec_markdown,
		       active_version_id, access_mode, password_hash, expires_at, created_at, updated_at
		FROM projects WHERE `+where, arg)

	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrProjectNotFound, "project not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get project: %w", err)
	}
	return p, nil
}

func (s *ServerStore) ListProjects(ctx context.Context, f store.ListProjectsFilter) ([]domain.Project, int, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	var conds []string
	var args []any
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		conds = append(conds, "(lower(slug) LIKE ? OR lower(name) LIKE ? OR lower(description) LIKE ? OR lower(folder) LIKE ?)")
		args = append(args, like, like, like, like)
	}
	if folder := strings.TrimSpace(f.Folder); folder != "" {
		conds = append(conds, "folder = ?")
		args = append(args, folder)
	}
	if f.DemandStatus != "" {
		conds = append(conds, "demand_status = ?")
		args = append(args, string(f.DemandStatus))
	}
	if tag := strings.TrimSpace(f.Tag); tag != "" {
		conds = append(conds, "EXISTS (SELECT 1 FROM json_each(tags_json) WHERE value = ?)")
		args = append(args, tag)
	}
	var where string
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	countSQL := "SELECT COUNT(*) FROM projects " + where
	if err := s.readExec().QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count projects: %w", err)
	}

	listSQL := `
		SELECT id, slug, name, description, folder, tags_json, demand_status, spec_markdown,
		       active_version_id, access_mode, password_hash, expires_at, created_at, updated_at
		FROM projects ` + where + `
		ORDER BY updated_at DESC, id DESC
		LIMIT ? OFFSET ?
	`
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.readExec().QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Project, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan project: %w", err)
		}
		items = append(items, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *ServerStore) ListProjectFacets(ctx context.Context) (folders []string, tags []string, err error) {
	fRows, err := s.readExec().QueryContext(ctx, `
		SELECT DISTINCT folder FROM projects WHERE folder != '' ORDER BY folder ASC
	`)
	if err != nil {
		return nil, nil, fmt.Errorf("list project folders: %w", err)
	}
	folders = make([]string, 0)
	for fRows.Next() {
		var folder string
		if err := fRows.Scan(&folder); err != nil {
			_ = fRows.Close()
			return nil, nil, err
		}
		folders = append(folders, folder)
	}
	if err := fRows.Close(); err != nil {
		return nil, nil, err
	}

	tRows, err := s.readExec().QueryContext(ctx, `SELECT tags_json FROM projects`)
	if err != nil {
		return nil, nil, fmt.Errorf("list project tags: %w", err)
	}
	tagSet := make(map[string]struct{})
	for tRows.Next() {
		var raw string
		if err := tRows.Scan(&raw); err != nil {
			_ = tRows.Close()
			return nil, nil, err
		}
		for _, tag := range unmarshalTagsJSON(raw) {
			tagSet[tag] = struct{}{}
		}
	}
	if err := tRows.Close(); err != nil {
		return nil, nil, err
	}
	tags = make([]string, 0, len(tagSet))
	for tag := range tagSet {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	return folders, tags, nil
}

func (s *ServerStore) UpdateProject(ctx context.Context, p *domain.Project) error {
	p.UpdatedAt = time.Now().UTC()
	if p.DemandStatus == "" {
		p.DemandStatus = domain.DemandDraft
	}
	if err := domain.ValidateDemandStatus(p.DemandStatus); err != nil {
		return err
	}
	p.Tags = domain.NormalizeTags(p.Tags)
	p.Folder = strings.TrimSpace(p.Folder)

	var pwHash sql.NullString
	if p.PasswordHash != "" {
		pwHash = sql.NullString{String: p.PasswordHash, Valid: true}
	}

	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE projects
		SET name = ?, description = ?, folder = ?, tags_json = ?, demand_status = ?, spec_markdown = ?,
		    active_version_id = ?, access_mode = ?, password_hash = ?, expires_at = ?, updated_at = ?
		WHERE id = ?
	`,
		p.Name, p.Description, p.Folder, marshalTagsJSON(p.Tags), string(p.DemandStatus), p.SpecMarkdown,
		ptrToNullString(p.ActiveVersionID), string(p.AccessMode), pwHash, formatNullTimeUTC(p.ExpiresAt),
		formatTimeUTC(p.UpdatedAt), p.ID,
	)
	if err != nil {
		return fmt.Errorf("update project: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return domain.NewError(domain.ErrProjectNotFound, "project not found")
	}
	return nil
}

func (s *ServerStore) SetActiveVersion(ctx context.Context, projectID, versionID string) error {
	var verArg sql.NullString
	if versionID != "" {
		verArg = sql.NullString{String: versionID, Valid: true}
	}
	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE projects
		SET active_version_id = ?, updated_at = ?
		WHERE id = ?
	`, verArg, formatTimeUTC(time.Now()), projectID)
	if err != nil {
		return fmt.Errorf("set active version: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return domain.NewError(domain.ErrProjectNotFound, "project not found")
	}
	return nil
}

func (s *ServerStore) DeleteProject(ctx context.Context, projectID string) error {
	return s.Tx(ctx, func(tx store.Store) error {
		st := tx.(*ServerStore)
		if _, err := st.GetProjectByID(ctx, projectID); err != nil {
			return err
		}

		// Collect all blob reference counts across all versions of this project before cascading delete.
		deltas := make(map[string]int)
		rows, err := st.readExec().QueryContext(ctx, `
			SELECT vf.sha256, COUNT(*)
			FROM version_files vf
			JOIN versions v ON vf.version_id = v.id
			WHERE v.project_id = ?
			GROUP BY vf.sha256
		`, projectID)
		if err != nil {
			return fmt.Errorf("collect project blob refs: %w", err)
		}
		for rows.Next() {
			var sha string
			var cnt int
			if err := rows.Scan(&sha, &cnt); err != nil {
				_ = rows.Close()
				return err
			}
			deltas[sha] = -cnt
		}
		if err := rows.Close(); err != nil {
			return err
		}

		// Clear active_version_id first, then delete project (cascades versions, version_files, share_links, comments).
		if _, err := st.writeExec().ExecContext(ctx, `UPDATE projects SET active_version_id = NULL WHERE id = ?`, projectID); err != nil {
			return fmt.Errorf("clear active_version_id: %w", err)
		}
		if _, err := st.writeExec().ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, projectID); err != nil {
			return fmt.Errorf("delete project: %w", err)
		}

		if len(deltas) > 0 {
			if err := st.AdjustBlobRefCounts(ctx, deltas); err != nil {
				return err
			}
		}
		return nil
	})
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProject(r rowScanner) (*domain.Project, error) {
	var p domain.Project
	var activeVer, pwHash, expiresAt sql.NullString
	var tagsJSON, demandStatus, accessMode, createdAt, updatedAt string

	if err := r.Scan(
		&p.ID, &p.Slug, &p.Name, &p.Description, &p.Folder, &tagsJSON, &demandStatus, &p.SpecMarkdown,
		&activeVer, &accessMode, &pwHash, &expiresAt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	p.Tags = unmarshalTagsJSON(tagsJSON)
	p.DemandStatus = domain.DemandStatus(demandStatus)
	p.ActiveVersionID = nullStringPtr(activeVer)
	p.AccessMode = domain.AccessMode(accessMode)
	if pwHash.Valid {
		p.PasswordHash = pwHash.String
	}
	var err error
	if p.ExpiresAt, err = parseNullTimeUTC(expiresAt); err != nil {
		return nil, err
	}
	if p.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	if p.UpdatedAt, err = parseTimeUTC(updatedAt); err != nil {
		return nil, err
	}
	return &p, nil
}
