package publisher

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/devsite/devsite/internal/domain"
)

const (
	defaultUploadConcurrency = 4
	maxUploadConcurrency     = 8
)

// UploadOptions configures concurrent CAS blob uploads.
type UploadOptions struct {
	Concurrency int
	OnProgress  func(PublishProgress)
}

// UploadStats summarizes a completed blob upload phase.
type UploadStats struct {
	UploadedCount int
	UploadedBytes int64
}

// UploadMissingBlobs uploads missing content-addressed blobs using a bounded worker pool
// (default concurrency 4) with progress reporting and fast-fail on non-retryable errors.
func UploadMissingBlobs(
	ctx context.Context,
	client *Client,
	uploadSessionID string,
	missingHashes []string,
	files []FileManifestEntry,
	opts UploadOptions,
) (*UploadStats, error) {
	if len(missingHashes) == 0 {
		return &UploadStats{}, nil
	}
	if client == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "publisher client is nil")
	}

	byHash := make(map[string]FileManifestEntry, len(files))
	for _, f := range files {
		if _, exists := byHash[f.SHA256]; !exists {
			byHash[f.SHA256] = f
		}
	}

	// Deduplicate missing hashes and compute total upload bytes.
	seen := make(map[string]struct{}, len(missingHashes))
	tasks := make([]FileManifestEntry, 0, len(missingHashes))
	var totalBytes int64
	for _, h := range missingHashes {
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		entry, ok := byHash[h]
		if !ok {
			return nil, domain.NewError(domain.ErrInvalidRequest, fmt.Sprintf("missing blob hash %q not found in local scan manifest", h))
		}
		tasks = append(tasks, entry)
		totalBytes += entry.SizeBytes
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = defaultUploadConcurrency
	}
	if concurrency > maxUploadConcurrency {
		concurrency = maxUploadConcurrency
	}
	if concurrency > len(tasks) {
		concurrency = len(tasks)
	}

	poolCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobCh := make(chan FileManifestEntry, len(tasks))
	for _, t := range tasks {
		jobCh <- t
	}
	close(jobCh)

	var (
		wg            sync.WaitGroup
		progressMu    sync.Mutex
		errMu         sync.Mutex
		firstErr      error
		completedCnt  atomic.Int64
		uploadedBytes atomic.Int64
	)

	emitProgress := func(currentFile string) {
		if opts.OnProgress == nil {
			return
		}
		progressMu.Lock()
		defer progressMu.Unlock()
		opts.OnProgress(PublishProgress{
			Stage:         "upload",
			Completed:     int(completedCnt.Load()),
			Total:         len(tasks),
			UploadedBytes: uploadedBytes.Load(),
			TotalBytes:    totalBytes,
			CurrentFile:   currentFile,
		})
	}

	emitProgress("")

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for entry := range jobCh {
				if poolCtx.Err() != nil {
					return
				}
				if err := uploadOneBlob(poolCtx, client, uploadSessionID, entry); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
						cancel()
					}
					errMu.Unlock()
					return
				}
				completedCnt.Add(1)
				uploadedBytes.Add(entry.SizeBytes)
				emitProgress(entry.RelPath)
			}
		}()
	}

	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	return &UploadStats{
		UploadedCount: int(completedCnt.Load()),
		UploadedBytes: uploadedBytes.Load(),
	}, nil
}

func uploadOneBlob(ctx context.Context, client *Client, sessionID string, entry FileManifestEntry) error {
	f, err := os.Open(entry.AbsPath)
	if err != nil {
		return domain.WrapError(domain.ErrInvalidPath, fmt.Sprintf("failed to open blob source %q", entry.RelPath), err)
	}
	defer f.Close()

	_, err = client.UploadBlob(ctx, entry.SHA256, sessionID, entry.ContentType, f, entry.SizeBytes)
	return err
}
