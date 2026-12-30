package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

const sqliteInChunkSize = 500

func (s *ServerStore) FindExistingBlobs(ctx context.Context, sha256List []string) (map[string]domain.Blob, error) {
	result := make(map[string]domain.Blob)
	if len(sha256List) == 0 {
		return result, nil
	}

	// Deduplicate input list.
	unique := make([]string, 0, len(sha256List))
	seen := make(map[string]struct{}, len(sha256List))
	for _, h := range sha256List {
		if _, ok := seen[h]; !ok {
			seen[h] = struct{}{}
			unique = append(unique, h)
		}
	}

	for start := 0; start < len(unique); start += sqliteInChunkSize {
		end := start + sqliteInChunkSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		placeholders := strings.TrimRight(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, len(chunk))
		for i, h := range chunk {
			args[i] = h
		}

		rows, err := s.readExec().QueryContext(ctx, `
			SELECT sha256, size_bytes, content_type, storage_key, ref_count, created_at
			FROM blobs
			WHERE sha256 IN (`+placeholders+`)
		`, args...)
		if err != nil {
			return nil, fmt.Errorf("find existing blobs: %w", err)
		}
		for rows.Next() {
			b, err := scanBlob(rows)
			if err != nil {
				_ = rows.Close()
				return nil, err
			}
			result[b.SHA256] = *b
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (s *ServerStore) GetBlob(ctx context.Context, sha256 string) (*domain.Blob, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT sha256, size_bytes, content_type, storage_key, ref_count, created_at
		FROM blobs WHERE sha256 = ?
	`, sha256)
	b, err := scanBlob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrBlobNotFound, "blob not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get blob: %w", err)
	}
	return b, nil
}

func (s *ServerStore) HasBlob(ctx context.Context, sha256 string) (bool, error) {
	var one int
	err := s.readExec().QueryRowContext(ctx, `SELECT 1 FROM blobs WHERE sha256 = ?`, sha256).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("has blob: %w", err)
	}
	return true, nil
}

func (s *ServerStore) UpsertBlob(ctx context.Context, b *domain.Blob) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	ct := b.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	_, err := s.writeExec().ExecContext(ctx, `
		INSERT INTO blobs (sha256, size_bytes, content_type, storage_key, ref_count, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(sha256) DO UPDATE SET
			created_at = CASE WHEN blobs.ref_count = 0 THEN excluded.created_at ELSE blobs.created_at END
	`, b.SHA256, b.SizeBytes, ct, b.StorageKey, b.RefCount, formatTimeUTC(b.CreatedAt))
	if err != nil {
		return fmt.Errorf("upsert blob: %w", err)
	}
	return nil
}

// TouchBlobs refreshes created_at for unreferenced (ref_count=0) blobs matched during publish plan,
// extending their GC grace period while a client uploads remaining blobs.
func (s *ServerStore) TouchBlobs(ctx context.Context, sha256List []string, at time.Time) error {
	if len(sha256List) == 0 {
		return nil
	}
	ts := formatTimeUTC(at)
	for start := 0; start < len(sha256List); start += sqliteInChunkSize {
		end := start + sqliteInChunkSize
		if end > len(sha256List) {
			end = len(sha256List)
		}
		chunk := sha256List[start:end]
		placeholders := strings.TrimRight(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk)+1)
		args = append(args, ts)
		for _, h := range chunk {
			args = append(args, h)
		}
		if _, err := s.writeExec().ExecContext(ctx, `
			UPDATE blobs SET created_at = ?
			WHERE ref_count = 0 AND sha256 IN (`+placeholders+`)
		`, args...); err != nil {
			return fmt.Errorf("touch blobs: %w", err)
		}
	}
	return nil
}

func (s *ServerStore) AdjustBlobRefCounts(ctx context.Context, deltas map[string]int) error {
	nowStr := formatTimeUTC(time.Now())
	for sha, delta := range deltas {
		if delta == 0 {
			continue
		}
		// When ref_count drops to 0, refresh created_at so the grace period starts from dereference time.
		if delta < 0 {
			if _, err := s.writeExec().ExecContext(ctx, `
				UPDATE blobs
				SET ref_count = MAX(0, ref_count + ?),
				    created_at = CASE WHEN MAX(0, ref_count + ?) = 0 THEN ? ELSE created_at END
				WHERE sha256 = ?
			`, delta, delta, nowStr, sha); err != nil {
				return fmt.Errorf("decrement blob ref_count %s: %w", sha, err)
			}
		} else {
			if _, err := s.writeExec().ExecContext(ctx, `
				UPDATE blobs SET ref_count = ref_count + ? WHERE sha256 = ?
			`, delta, sha); err != nil {
				return fmt.Errorf("increment blob ref_count %s: %w", sha, err)
			}
		}
	}
	return nil
}

// ReconcileBlobRefCounts calibrates blobs.ref_count against version_files as single source of truth (docs/01 §2.4).
func (s *ServerStore) ReconcileBlobRefCounts(ctx context.Context) (int64, error) {
	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE blobs
		SET ref_count = (
			SELECT COUNT(*) FROM version_files vf WHERE vf.sha256 = blobs.sha256
		)
		WHERE ref_count != (
			SELECT COUNT(*) FROM version_files vf WHERE vf.sha256 = blobs.sha256
		)
	`)
	if err != nil {
		return 0, fmt.Errorf("reconcile blob ref_counts: %w", err)
	}
	return res.RowsAffected()
}

func (s *ServerStore) ListUnreferencedBlobs(ctx context.Context, createdBefore time.Time, limit int) ([]domain.Blob, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT sha256, size_bytes, content_type, storage_key, ref_count, created_at
		FROM blobs
		WHERE ref_count = 0 AND created_at < ?
		ORDER BY created_at ASC
		LIMIT ?
	`, formatTimeUTC(createdBefore), limit)
	if err != nil {
		return nil, fmt.Errorf("list unreferenced blobs: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Blob, 0)
	for rows.Next() {
		b, err := scanBlob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

func (s *ServerStore) DeleteBlobRecord(ctx context.Context, sha256 string) error {
	_, err := s.writeExec().ExecContext(ctx, `DELETE FROM blobs WHERE sha256 = ?`, sha256)
	if err != nil {
		return fmt.Errorf("delete blob record: %w", err)
	}
	return nil
}

// DeleteUnreferencedBlobRecord executes the guarded conditional delete per docs/01 §2.4,
// returning true only if the blob was still unreferenced and older than createdBefore.
func (s *ServerStore) DeleteUnreferencedBlobRecord(ctx context.Context, sha256 string, createdBefore time.Time) (bool, error) {
	res, err := s.writeExec().ExecContext(ctx, `
		DELETE FROM blobs WHERE sha256 = ? AND ref_count = 0 AND created_at < ?
	`, sha256, formatTimeUTC(createdBefore))
	if err != nil {
		return false, fmt.Errorf("conditional delete blob record: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func scanBlob(r rowScanner) (*domain.Blob, error) {
	var b domain.Blob
	var createdAt string
	if err := r.Scan(&b.SHA256, &b.SizeBytes, &b.ContentType, &b.StorageKey, &b.RefCount, &createdAt); err != nil {
		return nil, err
	}
	var err error
	if b.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	return &b, nil
}
