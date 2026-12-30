package locald

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/devsite/devsite/internal/version"
)

const (
	defaultSSEBufferSize     = 32
	defaultHeartbeatInterval = 25 * time.Second
)

// LocalEvent represents a real-time event pushed over /api/v1/local/events.
type LocalEvent struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // connected | file_changed | reload | publish_progress | publish_done | publish_error | heartbeat
	ProjectID string `json:"project_id,omitempty"`
	JobID     string `json:"job_id,omitempty"`
	Payload   any    `json:"payload,omitempty"`
	Timestamp int64  `json:"timestamp"`
}

type sseSubscriber struct {
	id        uint64
	projectID string
	jobID     string
	ch        chan LocalEvent
}

// SSEBroker fans out live reload and publish progress events to connected SSE clients
// with heartbeat keepalives and non-blocking slow-consumer drop protection.
type SSEBroker struct {
	heartbeatInterval time.Duration

	mu     sync.RWMutex
	subs   map[uint64]*sseSubscriber
	closed bool

	nextSubID atomic.Uint64
	nextEvSeq atomic.Uint64
}

// NewSSEBroker creates a new SSE event broker.
func NewSSEBroker(heartbeatInterval time.Duration) *SSEBroker {
	if heartbeatInterval <= 0 {
		heartbeatInterval = defaultHeartbeatInterval
	}
	return &SSEBroker{
		heartbeatInterval: heartbeatInterval,
		subs:              make(map[uint64]*sseSubscriber),
	}
}

// Subscribe registers a subscriber optionally filtered by projectID and/or jobID.
// Call cancel to remove the subscriber and close its channel.
func (b *SSEBroker) Subscribe(projectID, jobID string) (<-chan LocalEvent, func()) {
	id := b.nextSubID.Add(1)
	sub := &sseSubscriber{
		id:        id,
		projectID: strings.TrimSpace(projectID),
		jobID:     strings.TrimSpace(jobID),
		ch:        make(chan LocalEvent, defaultSSEBufferSize),
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		close(sub.ch)
		return sub.ch, func() {}
	}
	b.subs[id] = sub
	b.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			if existing, ok := b.subs[id]; ok {
				delete(b.subs, id)
				close(existing.ch)
			}
			b.mu.Unlock()
		})
	}
	return sub.ch, cancel
}

// SubscriberCount returns the number of currently active SSE subscriptions.
func (b *SSEBroker) SubscriberCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}

// Publish broadcasts an event to all matching subscribers without ever blocking slow consumers.
func (b *SSEBroker) Publish(ev LocalEvent) {
	if ev.ID == "" {
		ev.ID = strconv.FormatUint(b.nextEvSeq.Add(1), 10)
	}
	if ev.Timestamp == 0 {
		ev.Timestamp = time.Now().UTC().Unix()
	}

	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}

	for _, sub := range b.subs {
		if sub.projectID != "" && ev.ProjectID != "" && sub.projectID != ev.ProjectID {
			continue
		}
		if sub.jobID != "" && ev.JobID != "" && sub.jobID != ev.JobID {
			continue
		}
		// Non-blocking send: slow consumers drop events rather than stalling watchers or publish workers.
		select {
		case sub.ch <- ev:
		default:
		}
	}
}

// Close terminates all active SSE subscriber channels during graceful shutdown.
func (b *SSEBroker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for id, sub := range b.subs {
		delete(b.subs, id)
		close(sub.ch)
	}
}

// ServeHTTP streams Server-Sent Events for GET /api/v1/local/events.
func (b *SSEBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	projectID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	if projectID == "" {
		projectID = strings.TrimSpace(r.URL.Query().Get("project"))
	}
	jobID := strings.TrimSpace(r.URL.Query().Get("job_id"))

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ch, cancel := b.Subscribe(projectID, jobID)
	defer cancel()

	// Send immediate connected handshake frame.
	connEv := LocalEvent{
		ID:   strconv.FormatUint(b.nextEvSeq.Add(1), 10),
		Type: "connected",
		Payload: map[string]any{
			"daemon_version": version.Version,
			"server_time":    time.Now().UTC().Unix(),
		},
		Timestamp: time.Now().UTC().Unix(),
	}
	if err := writeSSEEvent(w, connEv); err != nil {
		return
	}
	flusher.Flush()

	ticker := time.NewTicker(b.heartbeatInterval)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if err := writeSSEEvent(w, ev); err != nil {
				return
			}
			flusher.Flush()
		case now := <-ticker.C:
			if _, err := fmt.Fprintf(w, ": heartbeat %d\n\n", now.UTC().Unix()); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, ev LocalEvent) error {
	payload := ev.Payload
	if payload == nil {
		payload = ev
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if ev.ID != "" {
		if _, err := fmt.Fprintf(w, "id: %s\n", ev.ID); err != nil {
			return err
		}
	}
	if ev.Type != "" {
		if _, err := fmt.Fprintf(w, "event: %s\n", ev.Type); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", data)
	return err
}
