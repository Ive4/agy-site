package locald

import (
	"context"
	"sync"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/devsite/devsite/internal/store"
)

const (
	JobStatusQueued    = "queued"
	JobStatusRunning   = "running"
	JobStatusSucceeded = "succeeded"
	JobStatusFailed    = "failed"
)

// PublishJob represents the runtime state of a locald publish task.
type PublishJob struct {
	ID             string                     `json:"job_id"`
	LocalProjectID string                     `json:"local_project_id"`
	ProjectSlug    string                     `json:"project_slug,omitempty"`
	Status         string                     `json:"status"`
	Progress       *publisher.PublishProgress `json:"progress,omitempty"`
	Receipt        *publisher.PublishReceipt  `json:"receipt,omitempty"`
	Error          *domain.AppError           `json:"error,omitempty"`
	CreatedAt      time.Time                  `json:"created_at"`
	UpdatedAt      time.Time                  `json:"updated_at"`
	FinishedAt     *time.Time                 `json:"finished_at,omitempty"`
}

// PublishQueue orchestrates asynchronous (and optional synchronous) remote pushes
// with per-project mutual exclusion, SSE progress broadcasting, and local_publish_history persistence.
type PublishQueue struct {
	pub    publisher.Publisher
	store  store.LocalStore
	broker *SSEBroker

	mu        sync.Mutex
	jobs      map[string]*PublishJob
	activePrj map[string]string // local_project_id -> active job_id
	wg        sync.WaitGroup
}

// NewPublishQueue creates a new publish task queue.
func NewPublishQueue(pub publisher.Publisher, st store.LocalStore, broker *SSEBroker) *PublishQueue {
	if pub == nil {
		pub = publisher.NewEngine()
	}
	return &PublishQueue{
		pub:       pub,
		store:     st,
		broker:    broker,
		jobs:      make(map[string]*PublishJob),
		activePrj: make(map[string]string),
	}
}

// Enqueue validates per-project mutual exclusion and launches an asynchronous publish job.
// Returns domain.ErrLocalPublishBusy (409) if the project already has an in-flight job.
func (q *PublishQueue) Enqueue(ctx context.Context, proj *domain.LocalProject, opts publisher.PublishOptions) (*PublishJob, error) {
	snapshot, err := q.reserveJob(proj, opts)
	if err != nil {
		return nil, err
	}

	projCopy := *proj
	jobID := snapshot.ID

	// Detach from HTTP request cancellation while respecting daemon lifecycle context.
	runCtx := context.WithoutCancel(ctx)
	q.wg.Add(1)
	go func() {
		defer q.wg.Done()
		q.executeJob(runCtx, jobID, &projCopy, opts)
	}()

	return snapshot, nil
}

// PublishSync executes a publish job synchronously while still enforcing the per-project mutex,
// emitting SSE events, and writing local_publish_history.
func (q *PublishQueue) PublishSync(ctx context.Context, proj *domain.LocalProject, opts publisher.PublishOptions) (*PublishJob, error) {
	snapshot, err := q.reserveJob(proj, opts)
	if err != nil {
		return nil, err
	}

	projCopy := *proj
	q.wg.Add(1)
	defer q.wg.Done()
	q.executeJob(ctx, snapshot.ID, &projCopy, opts)

	finalJob, _ := q.GetJob(snapshot.ID)
	if finalJob.Error != nil {
		return finalJob, finalJob.Error
	}
	return finalJob, nil
}

// GetJob returns a snapshot of the publish job by ID.
func (q *PublishQueue) GetJob(jobID string) (*PublishJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j, ok := q.jobs[jobID]
	if !ok {
		return nil, false
	}
	return cloneJob(j), true
}

// Wait blocks until all in-flight async publish jobs finish or ctx expires.
func (q *PublishQueue) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		q.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q *PublishQueue) reserveJob(proj *domain.LocalProject, opts publisher.PublishOptions) (*PublishJob, error) {
	if proj == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "local project is nil")
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	if existingID, busy := q.activePrj[proj.ID]; busy {
		return nil, domain.NewError(domain.ErrLocalPublishBusy, "a publish job is already running for this local project").
			WithDetail("active_job_id", existingID)
	}

	now := time.Now().UTC()
	slug := opts.ProjectSlug
	if slug == "" {
		slug = proj.ProjectSlug
	}
	job := &PublishJob{
		ID:             idgen.NewID("job"),
		LocalProjectID: proj.ID,
		ProjectSlug:    slug,
		Status:         JobStatusQueued,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	q.jobs[job.ID] = job
	q.activePrj[proj.ID] = job.ID
	return cloneJob(job), nil
}

func (q *PublishQueue) executeJob(ctx context.Context, jobID string, proj *domain.LocalProject, opts publisher.PublishOptions) {
	defer func() {
		q.mu.Lock()
		if q.activePrj[proj.ID] == jobID {
			delete(q.activePrj, proj.ID)
		}
		q.mu.Unlock()
	}()

	q.updateJob(jobID, func(j *PublishJob) {
		j.Status = JobStatusRunning
		j.UpdatedAt = time.Now().UTC()
	})

	if opts.TargetDir == "" {
		opts.TargetDir = proj.DirPath
	}
	if opts.ProjectSlug == "" {
		opts.ProjectSlug = proj.ProjectSlug
	}
	if opts.Entry == "" && proj.EntryPath != "" {
		opts.Entry = proj.EntryPath
	}

	origProgress := opts.OnProgress
	opts.OnProgress = func(p publisher.PublishProgress) {
		cp := p
		q.updateJob(jobID, func(j *PublishJob) {
			j.Progress = &cp
			j.UpdatedAt = time.Now().UTC()
		})
		if q.broker != nil {
			q.broker.Publish(LocalEvent{
				Type:      "publish_progress",
				ProjectID: proj.ID,
				JobID:     jobID,
				Payload: map[string]any{
					"job_id":         jobID,
					"project_id":     proj.ID,
					"stage":          p.Stage,
					"completed":      p.Completed,
					"total":          p.Total,
					"uploaded_bytes": p.UploadedBytes,
					"total_bytes":    p.TotalBytes,
					"current_file":   p.CurrentFile,
				},
			})
		}
		if origProgress != nil {
			origProgress(p)
		}
	}

	receipt, err := q.pub.Publish(ctx, opts)
	finishedAt := time.Now().UTC()

	if err != nil {
		appErr := domain.AsAppError(err)

		if q.store != nil {
			_ = q.store.AppendLocalPublishHistory(context.Background(), &domain.LocalPublishHistory{
				ID:             idgen.NewID("lph"),
				LocalProjectID: proj.ID,
				RemoteURL:      opts.Remote,
				ProjectSlug:    opts.ProjectSlug,
				Status:         JobStatusFailed,
				CreatedAt:      finishedAt,
			})
		}

		q.updateJob(jobID, func(j *PublishJob) {
			j.Status = JobStatusFailed
			j.Error = appErr
			j.UpdatedAt = finishedAt
			j.FinishedAt = &finishedAt
		})

		if q.broker != nil {
			q.broker.Publish(LocalEvent{
				Type:      "publish_error",
				ProjectID: proj.ID,
				JobID:     jobID,
				Payload: map[string]any{
					"job_id":     jobID,
					"project_id": proj.ID,
					"code":       appErr.Code,
					"message":    appErr.Message,
					"error":      appErr.Message,
				},
			})
		}
		return
	}

	if q.store != nil {
		updatedProj := *proj
		updatedProj.ProjectSlug = receipt.ProjectSlug
		updatedProj.LastPublishedVersion = receipt.VersionNum
		updatedProj.LastPublishedURL = receipt.LatestURL
		updatedProj.LastPublishedAt = &finishedAt
		if opts.Remote != "" {
			updatedProj.RemoteURL = opts.Remote
		}
		_ = q.store.UpsertLocalProject(context.Background(), &updatedProj)

		_ = q.store.AppendLocalPublishHistory(context.Background(), &domain.LocalPublishHistory{
			ID:             idgen.NewID("lph"),
			LocalProjectID: proj.ID,
			RemoteURL:      updatedProj.RemoteURL,
			ProjectSlug:    receipt.ProjectSlug,
			VersionNum:     receipt.VersionNum,
			PreviewURL:     receipt.LatestURL,
			ManifestSHA256: receipt.ManifestSHA256,
			Status:         JobStatusSucceeded,
			CreatedAt:      finishedAt,
		})
	}

	q.updateJob(jobID, func(j *PublishJob) {
		j.Status = JobStatusSucceeded
		j.ProjectSlug = receipt.ProjectSlug
		j.Receipt = receipt
		j.UpdatedAt = finishedAt
		j.FinishedAt = &finishedAt
	})

	if q.broker != nil {
		q.broker.Publish(LocalEvent{
			Type:      "publish_done",
			ProjectID: proj.ID,
			JobID:     jobID,
			Payload: map[string]any{
				"job_id":      jobID,
				"project_id":  proj.ID,
				"project_slug": receipt.ProjectSlug,
				"latest_url":  receipt.LatestURL,
				"version_url": receipt.VersionURL,
				"version_num": receipt.VersionNum,
				"receipt":     receipt,
			},
		})
	}
}

func (q *PublishQueue) updateJob(jobID string, fn func(*PublishJob)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if j, ok := q.jobs[jobID]; ok {
		fn(j)
	}
}

func cloneJob(j *PublishJob) *PublishJob {
	if j == nil {
		return nil
	}
	cp := *j
	if j.Progress != nil {
		p := *j.Progress
		cp.Progress = &p
	}
	if j.Receipt != nil {
		r := *j.Receipt
		cp.Receipt = &r
	}
	if j.Error != nil {
		e := *j.Error
		cp.Error = &e
	}
	if j.FinishedAt != nil {
		t := *j.FinishedAt
		cp.FinishedAt = &t
	}
	return &cp
}
