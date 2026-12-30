package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/store"
)

func (s *ServerStore) NextVersionNum(ctx context.Context, projectID string) (int, error) {
	var maxNum sql.NullInt64
	if err := s.readExec().QueryRowContext(ctx,
		`SELECT MAX(version_num) FROM versions WHERE project_id = ?`, projectID,
	).Scan(&maxNum); err != nil {
		return 0, fmt.Errorf("query max version_num: %w", err)
	}
	if !maxNum.Valid {
		return 1, nil
	}
	return int(maxNum.Int64) + 1, nil
}

func (s *ServerStore) CreateVersionWithFiles(ctx context.Context, v *domain.Version, files []domain.VersionFile) error {
	return s.Tx(ctx, func(tx store.Store) error {
		st := tx.(*ServerStore)
		if v.CreatedAt.IsZero() {
			v.CreatedAt = time.Now().UTC()
		}
		if v.EntryPath == "" {
			v.EntryPath = "index.html"
		}
		if v.SourceType == "" {
			v.SourceType = domain.SourceStaticDir
		}

		_, err := st.writeExec().ExecContext(ctx, `
			INSERT INTO versions (
				id, project_id, version_num, label, entry_path,
				file_count, total_bytes, manifest_sha256, source_type, changelog, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`,
			v.ID, v.ProjectID, v.VersionNum, v.Label, v.EntryPath,
			v.FileCount, v.TotalBytes, v.ManifestSHA256, string(v.SourceType), v.Changelog,
			formatTimeUTC(v.CreatedAt),
		)
		if err != nil {
			return fmt.Errorf("insert version: %w", err)
		}

		deltas := make(map[string]int, len(files))
		for _, f := range files {
			verID := f.VersionID
			if verID == "" {
				verID = v.ID
			}
			ct := f.ContentType
			if ct == "" {
				ct = "application/octet-stream"
			}
			if _, err := st.writeExec().ExecContext(ctx, `
				INSERT INTO version_files (version_id, rel_path, sha256, size_bytes, content_type)
				VALUES (?, ?, ?, ?, ?)
			`, verID, f.RelPath, f.SHA256, f.SizeBytes, ct); err != nil {
				return fmt.Errorf("insert version_file %q: %w", f.RelPath, err)
			}
			// Per docs/01 §2.2, blobs.ref_count strictly equals total version_files rows referencing sha256.
			deltas[f.SHA256]++
		}

		if len(deltas) > 0 {
			if err := st.AdjustBlobRefCounts(ctx, deltas); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *ServerStore) GetVersionByID(ctx context.Context, id string) (*domain.Version, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT id, project_id, version_num, label, entry_path,
		       file_count, total_bytes, manifest_sha256, source_type, changelog, created_at
		FROM versions WHERE id = ?
	`, id)
	v, err := scanVersion(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrVersionNotFound, "version not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get version by id: %w", err)
	}
	return v, nil
}

func (s *ServerStore) GetVersionByNum(ctx context.Context, projectID string, versionNum int) (*domain.Version, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT id, project_id, version_num, label, entry_path,
		       file_count, total_bytes, manifest_sha256, source_type, changelog, created_at
		FROM versions WHERE project_id = ? AND version_num = ?
	`, projectID, versionNum)
	v, err := scanVersion(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrVersionNotFound, fmt.Sprintf("version %d not found", versionNum))
	}
	if err != nil {
		return nil, fmt.Errorf("get version by num: %w", err)
	}
	return v, nil
}

func (s *ServerStore) ListVersions(ctx context.Context, projectID string) ([]domain.Version, error) {
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT id, project_id, version_num, label, entry_path,
		       file_count, total_bytes, manifest_sha256, source_type, changelog, created_at
		FROM versions
		WHERE project_id = ?
		ORDER BY version_num DESC
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list versions: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Version, 0)
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, fmt.Errorf("scan version: %w", err)
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}

func (s *ServerStore) ListVersionFiles(ctx context.Context, versionID string) ([]domain.VersionFile, error) {
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT version_id, rel_path, sha256, size_bytes, content_type
		FROM version_files
		WHERE version_id = ?
		ORDER BY rel_path ASC
	`, versionID)
	if err != nil {
		return nil, fmt.Errorf("list version files: %w", err)
	}
	defer rows.Close()

	out := make([]domain.VersionFile, 0)
	for rows.Next() {
		var vf domain.VersionFile
		if err := rows.Scan(&vf.VersionID, &vf.RelPath, &vf.SHA256, &vf.SizeBytes, &vf.ContentType); err != nil {
			return nil, err
		}
		out = append(out, vf)
	}
	return out, rows.Err()
}

func (s *ServerStore) GetVersionFile(ctx context.Context, versionID, relPath string) (*domain.VersionFile, error) {
	var vf domain.VersionFile
	err := s.readExec().QueryRowContext(ctx, `
		SELECT version_id, rel_path, sha256, size_bytes, content_type
		FROM version_files
		WHERE version_id = ? AND rel_path = ?
	`, versionID, relPath).Scan(&vf.VersionID, &vf.RelPath, &vf.SHA256, &vf.SizeBytes, &vf.ContentType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrVersionNotFound, "version file not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get version file: %w", err)
	}
	return &vf, nil
}

func (s *ServerStore) DeleteVersion(ctx context.Context, versionID string) ([]string, error) {
	return s.deleteVersion(ctx, versionID, false)
}

func (s *ServerStore) DeleteVersionForce(ctx context.Context, versionID string) ([]string, error) {
	return s.deleteVersion(ctx, versionID, true)
}

func (s *ServerStore) deleteVersion(ctx context.Context, versionID string, force bool) ([]string, error) {
	var released []string
	err := s.Tx(ctx, func(tx store.Store) error {
		st := tx.(*ServerStore)

		v, err := st.GetVersionByID(ctx, versionID)
		if err != nil {
			return err
		}
		proj, err := st.GetProjectByID(ctx, v.ProjectID)
		if err != nil {
			return err
		}

		isActive := proj.ActiveVersionID != nil && *proj.ActiveVersionID == versionID
		if isActive && !force {
			return domain.NewError(domain.ErrVersionActiveConflict, "cannot delete currently active version without force=true").
				WithDetail("version_id", versionID).
				WithDetail("version_num", v.VersionNum)
		}

		if isActive && force {
			var nextActive sql.NullString
			err := st.readExec().QueryRowContext(ctx, `
				SELECT id FROM versions
				WHERE project_id = ? AND id != ?
				ORDER BY version_num DESC
				LIMIT 1
			`, v.ProjectID, versionID).Scan(&nextActive)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("select fallback active version: %w", err)
			}
			newActiveID := ""
			if nextActive.Valid {
				newActiveID = nextActive.String
			}
			if err := st.SetActiveVersion(ctx, v.ProjectID, newActiveID); err != nil {
				return err
			}
		}

		// Aggregate sha256 counts for this version before deleting version_files via cascade.
		deltas := make(map[string]int)
		rows, err := st.readExec().QueryContext(ctx, `
			SELECT sha256, COUNT(*) FROM version_files WHERE version_id = ? GROUP BY sha256
		`, versionID)
		if err != nil {
			return fmt.Errorf("query version blob counts: %w", err)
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

		if _, err := st.writeExec().ExecContext(ctx, `DELETE FROM versions WHERE id = ?`, versionID); err != nil {
			return fmt.Errorf("delete version: %w", err)
		}

		if len(deltas) > 0 {
			if err := st.AdjustBlobRefCounts(ctx, deltas); err != nil {
				return err
			}
			// Check which blobs dropped to ref_count = 0.
			for sha := range deltas {
				var refCnt int
				if err := st.readExec().QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE sha256 = ?`, sha).Scan(&refCnt); err == nil && refCnt == 0 {
					released = append(released, sha)
				}
			}
		}
		return nil
	})
	return released, err
}

func scanVersion(r rowScanner) (*domain.Version, error) {
	var v domain.Version
	var sourceType, createdAt string
	if err := r.Scan(
		&v.ID, &v.ProjectID, &v.VersionNum, &v.Label, &v.EntryPath,
		&v.FileCount, &v.TotalBytes, &v.ManifestSHA256, &sourceType, &v.Changelog, &createdAt,
	); err != nil {
		return nil, err
	}
	v.SourceType = domain.SourceType(sourceType)
	var err error
	if v.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	return &v, nil
}
