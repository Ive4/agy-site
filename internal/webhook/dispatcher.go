package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

const (
	EventVersionPublished = "version.published"
	EventStatusChanged    = "project.status_changed"
	EventCommentCreated   = "comment.created"

	defaultTimeout = 5 * time.Second
	defaultWorkers = 4
	defaultQueue   = 64
)

// EventPayload describes an outbound collaboration webhook notification event.
type EventPayload struct {
	Event        string    `json:"event"`
	ProjectSlug  string    `json:"project_slug"`
	ProjectName  string    `json:"project_name"`
	DemandStatus string    `json:"demand_status,omitempty"`
	VersionNum   int       `json:"version_num,omitempty"`
	PreviewURL   string    `json:"preview_url,omitempty"`
	Actor        string    `json:"actor,omitempty"`
	Summary      string    `json:"summary"`
	Detail       string    `json:"detail,omitempty"`
	Timestamp    time.Time `json:"timestamp"`
}

// WebhookLister is satisfied by store.Store and returns enabled webhooks subscribed to an event.
type WebhookLister interface {
	ListEnabledWebhooksForEvent(ctx context.Context, event string) ([]domain.Webhook, error)
}

type dispatchJob struct {
	webhook domain.Webhook
	payload EventPayload
}

// Option customizes Dispatcher behavior.
type Option func(*Dispatcher)

// WithHTTPClient sets a custom HTTP client for webhook delivery.
func WithHTTPClient(c *http.Client) Option {
	return func(d *Dispatcher) {
		if c != nil {
			d.client = c
		}
	}
}

// WithTimeout sets the per-request HTTP timeout (default 5s).
func WithTimeout(t time.Duration) Option {
	return func(d *Dispatcher) {
		if t > 0 {
			d.timeout = t
		}
	}
}

// WithLogger sets the structured logger used for non-blocking delivery failures.
func WithLogger(l *slog.Logger) Option {
	return func(d *Dispatcher) {
		if l != nil {
			d.logger = l
		}
	}
}

// WithWorkers sets the worker pool size for async webhook deliveries.
func WithWorkers(n int) Option {
	return func(d *Dispatcher) {
		if n > 0 {
			d.workers = n
		}
	}
}

// Dispatcher delivers webhook events asynchronously via a bounded worker pool
// and supports synchronous test pushes.
type Dispatcher struct {
	lister  WebhookLister
	client  *http.Client
	timeout time.Duration
	logger  *slog.Logger
	workers int

	jobs     chan dispatchJob
	lookupWG sync.WaitGroup
	wg       sync.WaitGroup
	mu       sync.RWMutex
	closing  bool
	closed   bool
}

// NewDispatcher creates and starts a webhook Dispatcher.
func NewDispatcher(lister WebhookLister, opts ...Option) *Dispatcher {
	d := &Dispatcher{
		lister:  lister,
		client:  &http.Client{Timeout: defaultTimeout},
		timeout: defaultTimeout,
		logger:  slog.Default(),
		workers: defaultWorkers,
		jobs:    make(chan dispatchJob, defaultQueue),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(d)
		}
	}
	if d.client.Timeout == 0 || d.client.Timeout > d.timeout {
		cp := *d.client
		cp.Timeout = d.timeout
		d.client = &cp
	}
	for i := 0; i < d.workers; i++ {
		d.wg.Add(1)
		go d.worker()
	}
	return d
}

// Dispatch resolves enabled webhooks subscribed to event and enqueues deliveries asynchronously.
// It never blocks request handlers.
func (d *Dispatcher) Dispatch(ctx context.Context, event string, payload EventPayload) {
	if d == nil || d.lister == nil {
		return
	}
	payload.Event = event
	if payload.Timestamp.IsZero() {
		payload.Timestamp = time.Now().UTC()
	}

	// Look up subscribers in a detached background goroutine so Dispatch never blocks the caller.
	d.mu.RLock()
	if d.closing || d.closed {
		d.mu.RUnlock()
		return
	}
	d.lookupWG.Add(1)
	d.mu.RUnlock()

	go func() {
		defer d.lookupWG.Done()

		lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d.timeout)
		defer cancel()

		hooks, err := d.lister.ListEnabledWebhooksForEvent(lookupCtx, event)
		if err != nil {
			d.logger.Warn("webhook subscriber lookup failed", "event", event, "error", err.Error())
			return
		}
		for _, wh := range hooks {
			d.mu.RLock()
			if d.closed {
				d.mu.RUnlock()
				return
			}
			select {
			case d.jobs <- dispatchJob{webhook: wh, payload: payload}:
			default:
				d.logger.Warn("webhook queue full; dropping delivery", "webhook_id", wh.ID, "event", event)
			}
			d.mu.RUnlock()
		}
	}()
}

// SendTest synchronously sends a test notification to the specified webhook.
func (d *Dispatcher) SendTest(ctx context.Context, wh domain.Webhook) error {
	payload := EventPayload{
		Event:       "webhook.test",
		ProjectSlug: "devsite-test",
		ProjectName: "DevSite Webhook Test",
		Actor:       "system",
		Summary:     "Webhook connectivity test from DevSite",
		Detail:      "If you see this message, your webhook endpoint is configured correctly.",
		Timestamp:   time.Now().UTC(),
	}
	return d.deliver(ctx, wh, payload)
}

// Close stops accepting new async jobs, drains in-flight lookups, and waits for queued deliveries to complete.
func (d *Dispatcher) Close() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.closing = true
	d.mu.Unlock()

	d.lookupWG.Wait()

	d.mu.Lock()
	if !d.closed {
		d.closed = true
		close(d.jobs)
	}
	d.mu.Unlock()
	d.wg.Wait()
}

func (d *Dispatcher) worker() {
	defer d.wg.Done()
	for job := range d.jobs {
		ctx, cancel := context.WithTimeout(context.Background(), d.timeout)
		if err := d.deliver(ctx, job.webhook, job.payload); err != nil {
			d.logger.Warn("webhook delivery failed",
				"webhook_id", job.webhook.ID,
				"provider", job.webhook.Provider,
				"event", job.payload.Event,
				"target", redactURL(job.webhook.URL),
				"error", redactError(err, job.webhook.URL, job.webhook.Secret),
			)
		}
		cancel()
	}
}

func (d *Dispatcher) deliver(ctx context.Context, wh domain.Webhook, payload EventPayload) error {
	if err := domain.ValidateWebhookURL(wh.URL); err != nil {
		return err
	}
	body, headers, err := FormatPayload(wh, payload)
	if err != nil {
		return err
	}

	reqCtx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, wh.URL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build webhook request for %s: %s", redactURL(wh.URL), redactError(err, wh.URL, wh.Secret))
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := d.client.Do(req)
	if err != nil {
		return fmt.Errorf("deliver webhook to %s: %s", redactURL(wh.URL), redactError(err, wh.URL, wh.Secret))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook %s returned HTTP %d", redactURL(wh.URL), resp.StatusCode)
	}
	return nil
}

// FormatPayload renders the HTTP JSON body and optional headers for the webhook provider.
func FormatPayload(wh domain.Webhook, payload EventPayload) ([]byte, map[string]string, error) {
	if payload.Timestamp.IsZero() {
		payload.Timestamp = time.Now().UTC()
	}
	headers := make(map[string]string)
	headers["X-DevSite-Event"] = payload.Event

	var body []byte
	var err error

	switch wh.Provider {
	case domain.WebhookFeishu:
		body, err = json.Marshal(map[string]any{
			"msg_type": "text",
			"content": map[string]string{
				"text": formatPlainText(payload),
			},
		})
	case domain.WebhookWeCom:
		body, err = json.Marshal(map[string]any{
			"msg_type": "markdown",
			"markdown": map[string]string{
				"content": formatMarkdown(payload),
			},
		})
	case domain.WebhookDingTalk:
		title := payload.Summary
		if title == "" {
			title = fmt.Sprintf("DevSite: %s", payload.Event)
		}
		body, err = json.Marshal(map[string]any{
			"msg_type": "markdown",
			"markdown": map[string]string{
				"title": title,
				"text":  formatMarkdown(payload),
			},
		})
	case "", domain.WebhookGeneric:
		body, err = json.Marshal(payload)
		if err == nil && wh.Secret != "" {
			headers["X-DevSite-Signature"] = "sha256=" + ComputeSignature(body, wh.Secret)
		}
	default:
		return nil, nil, domain.NewError(domain.ErrInvalidRequest, fmt.Sprintf("unsupported webhook provider %q", wh.Provider))
	}
	if err != nil {
		return nil, nil, err
	}
	return body, headers, nil
}

// ComputeSignature computes the hex-encoded HMAC-SHA256 signature of body using secret.
func ComputeSignature(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func formatPlainText(p EventPayload) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[DevSite] %s\n", p.Summary)
	if p.ProjectName != "" || p.ProjectSlug != "" {
		fmt.Fprintf(&b, "Project: %s (%s)\n", fallback(p.ProjectName, p.ProjectSlug), p.ProjectSlug)
	}
	fmt.Fprintf(&b, "Event: %s\n", p.Event)
	if p.DemandStatus != "" {
		fmt.Fprintf(&b, "Status: %s\n", p.DemandStatus)
	}
	if p.VersionNum > 0 {
		fmt.Fprintf(&b, "Version: v%d\n", p.VersionNum)
	}
	if p.Actor != "" {
		fmt.Fprintf(&b, "Actor: %s\n", p.Actor)
	}
	if p.Detail != "" {
		fmt.Fprintf(&b, "Detail: %s\n", p.Detail)
	}
	if p.PreviewURL != "" {
		fmt.Fprintf(&b, "Preview: %s\n", p.PreviewURL)
	}
	return strings.TrimRight(b.String(), "\n")
}

func formatMarkdown(p EventPayload) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### %s\n", p.Summary)
	if p.ProjectName != "" || p.ProjectSlug != "" {
		fmt.Fprintf(&b, "- **Project**: %s (`%s`)\n", fallback(p.ProjectName, p.ProjectSlug), p.ProjectSlug)
	}
	fmt.Fprintf(&b, "- **Event**: `%s`\n", p.Event)
	if p.DemandStatus != "" {
		fmt.Fprintf(&b, "- **Status**: `%s`\n", p.DemandStatus)
	}
	if p.VersionNum > 0 {
		fmt.Fprintf(&b, "- **Version**: v%d\n", p.VersionNum)
	}
	if p.Actor != "" {
		fmt.Fprintf(&b, "- **Actor**: %s\n", p.Actor)
	}
	if p.Detail != "" {
		fmt.Fprintf(&b, "\n%s\n", p.Detail)
	}
	if p.PreviewURL != "" {
		fmt.Fprintf(&b, "\n[Open Preview](%s)\n", p.PreviewURL)
	}
	return strings.TrimRight(b.String(), "\n")
}

func fallback(s, def string) string {
	if strings.TrimSpace(s) != "" {
		return s
	}
	return def
}

func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid-url>"
	}
	host := u.Host
	if u.User != nil {
		host = "<redacted>@" + host
	}
	if u.RawQuery != "" {
		return u.Scheme + "://" + host + u.Path + "?<redacted>"
	}
	return u.Scheme + "://" + host + u.Path
}

func redactError(err error, rawURL, secret string) string {
	if err == nil {
		return ""
	}
	var msg string
	if uerr, ok := err.(*url.Error); ok {
		msg = fmt.Sprintf("%s %q: %s", uerr.Op, redactURL(uerr.URL), uerr.Err.Error())
	} else {
		msg = err.Error()
	}
	return redactSecrets(msg, rawURL, secret)
}

func redactSecrets(msg, rawURL, secret string) string {
	if rawURL != "" {
		safeURL := redactURL(rawURL)
		msg = strings.ReplaceAll(msg, rawURL, safeURL)
		if u, err := url.Parse(rawURL); err == nil {
			if u.RawQuery != "" {
				msg = strings.ReplaceAll(msg, u.RawQuery, "<redacted>")
			}
			if u.User != nil {
				if userStr := u.User.String(); userStr != "" {
					msg = strings.ReplaceAll(msg, userStr, "<redacted>")
				}
				if pw, ok := u.User.Password(); ok && pw != "" {
					msg = strings.ReplaceAll(msg, pw, "<redacted>")
				}
			}
		}
	}
	if secret != "" && strings.Contains(msg, secret) {
		msg = strings.ReplaceAll(msg, secret, "[REDACTED]")
	}
	return msg
}
