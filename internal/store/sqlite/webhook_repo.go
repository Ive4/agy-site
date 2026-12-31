package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

var defaultWebhookEvents = []string{
	"version.published",
	"project.status_changed",
	"comment.created",
}

func marshalEventsJSON(events []string) string {
	seen := make(map[string]struct{}, len(events))
	clean := make([]string, 0, len(events))
	for _, raw := range events {
		e := strings.TrimSpace(raw)
		if e == "" {
			continue
		}
		if _, ok := seen[e]; ok {
			continue
		}
		seen[e] = struct{}{}
		clean = append(clean, e)
	}
	if len(clean) == 0 {
		clean = defaultWebhookEvents
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return `["version.published","project.status_changed","comment.created"]`
	}
	return string(b)
}

func unmarshalEventsJSON(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return append([]string{}, defaultWebhookEvents...)
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []string{}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func (s *ServerStore) CreateWebhook(ctx context.Context, w *domain.Webhook) error {
	now := time.Now().UTC()
	if w.CreatedAt.IsZero() {
		w.CreatedAt = now
	}
	if w.UpdatedAt.IsZero() {
		w.UpdatedAt = w.CreatedAt
	}
	if w.Provider == "" {
		w.Provider = domain.WebhookGeneric
	}
	if err := domain.ValidateWebhookProvider(w.Provider); err != nil {
		return err
	}
	if err := domain.ValidateWebhookURL(w.URL); err != nil {
		return err
	}
	eventsJSON := marshalEventsJSON(w.Events)
	w.Events = unmarshalEventsJSON(eventsJSON)

	_, err := s.writeExec().ExecContext(ctx, `
		INSERT INTO webhooks (id, name, url, provider, events_json, secret, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		w.ID, w.Name, w.URL, string(w.Provider), eventsJSON,
		w.Secret, boolToInt(w.Enabled), formatTimeUTC(w.CreatedAt), formatTimeUTC(w.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("insert webhook: %w", err)
	}
	return nil
}

func (s *ServerStore) GetWebhookByID(ctx context.Context, id string) (*domain.Webhook, error) {
	row := s.readExec().QueryRowContext(ctx, `
		SELECT id, name, url, provider, events_json, secret, enabled, created_at, updated_at
		FROM webhooks WHERE id = ?
	`, id)
	w, err := scanWebhook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.NewError(domain.ErrWebhookNotFound, "webhook not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get webhook: %w", err)
	}
	return w, nil
}

func (s *ServerStore) ListWebhooks(ctx context.Context) ([]domain.Webhook, error) {
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT id, name, url, provider, events_json, secret, enabled, created_at, updated_at
		FROM webhooks
		ORDER BY created_at DESC, id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list webhooks: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Webhook, 0)
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, fmt.Errorf("scan webhook: %w", err)
		}
		items = append(items, *w)
	}
	return items, rows.Err()
}

func (s *ServerStore) UpdateWebhook(ctx context.Context, w *domain.Webhook) error {
	if w.Provider == "" {
		w.Provider = domain.WebhookGeneric
	}
	if err := domain.ValidateWebhookProvider(w.Provider); err != nil {
		return err
	}
	if err := domain.ValidateWebhookURL(w.URL); err != nil {
		return err
	}
	w.UpdatedAt = time.Now().UTC()
	eventsJSON := marshalEventsJSON(w.Events)
	w.Events = unmarshalEventsJSON(eventsJSON)

	res, err := s.writeExec().ExecContext(ctx, `
		UPDATE webhooks
		SET name = ?, url = ?, provider = ?, events_json = ?, secret = ?, enabled = ?, updated_at = ?
		WHERE id = ?
	`,
		w.Name, w.URL, string(w.Provider), eventsJSON, w.Secret, boolToInt(w.Enabled),
		formatTimeUTC(w.UpdatedAt), w.ID,
	)
	if err != nil {
		return fmt.Errorf("update webhook: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrWebhookNotFound, "webhook not found")
	}
	return nil
}

func (s *ServerStore) DeleteWebhook(ctx context.Context, id string) error {
	res, err := s.writeExec().ExecContext(ctx, `DELETE FROM webhooks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete webhook: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewError(domain.ErrWebhookNotFound, "webhook not found")
	}
	return nil
}

func (s *ServerStore) ListEnabledWebhooksForEvent(ctx context.Context, event string) ([]domain.Webhook, error) {
	rows, err := s.readExec().QueryContext(ctx, `
		SELECT id, name, url, provider, events_json, secret, enabled, created_at, updated_at
		FROM webhooks
		WHERE enabled = 1
		  AND EXISTS (SELECT 1 FROM json_each(events_json) WHERE value = ?)
		ORDER BY created_at ASC, id ASC
	`, event)
	if err != nil {
		return nil, fmt.Errorf("list enabled webhooks for event: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Webhook, 0)
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, fmt.Errorf("scan webhook: %w", err)
		}
		items = append(items, *w)
	}
	return items, rows.Err()
}

func scanWebhook(r rowScanner) (*domain.Webhook, error) {
	var w domain.Webhook
	var provider, eventsJSON, createdAt, updatedAt string
	var enabledInt int

	if err := r.Scan(
		&w.ID, &w.Name, &w.URL, &provider, &eventsJSON,
		&w.Secret, &enabledInt, &createdAt, &updatedAt,
	); err != nil {
		return nil, err
	}
	w.Provider = domain.WebhookProvider(provider)
	w.Events = unmarshalEventsJSON(eventsJSON)
	w.Enabled = enabledInt != 0
	var err error
	if w.CreatedAt, err = parseTimeUTC(createdAt); err != nil {
		return nil, err
	}
	if w.UpdatedAt, err = parseTimeUTC(updatedAt); err != nil {
		return nil, err
	}
	return &w, nil
}
