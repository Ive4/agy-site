package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/store"
)

func (s *ServerStore) AppendAuditLog(ctx context.Context, log *domain.AuditLog) error {
	if log.CreatedAt.IsZero() {
		log.CreatedAt = time.Now().UTC()
	}
	detail := log.DetailJSON
	if detail == "" {
		detail = "{}"
	}
	_, err := s.writeExec().ExecContext(ctx, `
		INSERT INTO audit_logs (id, action, actor, target_type, target_id, detail_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, log.ID, log.Action, log.Actor, log.TargetType, log.TargetID, detail, formatTimeUTC(log.CreatedAt))
	if err != nil {
		return fmt.Errorf("insert audit_log: %w", err)
	}
	return nil
}

func (s *ServerStore) ListAuditLogs(ctx context.Context, f store.ListAuditLogsFilter) ([]domain.AuditLog, int, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	var conds []string
	var args []any
	if f.TargetType != "" {
		conds = append(conds, "target_type = ?")
		args = append(args, f.TargetType)
	}
	if f.TargetID != "" {
		conds = append(conds, "target_id = ?")
		args = append(args, f.TargetID)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := s.readExec().QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit_logs: %w", err)
	}

	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT id, action, actor, target_type, target_id, detail_json, created_at
		FROM audit_logs `+where+`
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?
	`, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list audit_logs: %w", err)
	}
	defer rows.Close()

	out := make([]domain.AuditLog, 0)
	for rows.Next() {
		var l domain.AuditLog
		var createdAt string
		if err := rows.Scan(&l.ID, &l.Action, &l.Actor, &l.TargetType, &l.TargetID, &l.DetailJSON, &createdAt); err != nil {
			return nil, 0, err
		}
		var err error
		if l.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
			return nil, 0, err
		}
		out = append(out, l)
	}
	return out, total, rows.Err()
}
