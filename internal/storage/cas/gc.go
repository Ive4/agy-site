package cas

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/storage"
)

const (
	// DefaultGCGracePeriod is the default safety window before unreferenced blobs are swept (docs/01 §2.4).
	DefaultGCGracePeriod = 24 * time.Hour
	gcBatchSize          = 500
)

// GC executes Mark-and-Sweep + grace-period garbage collection:
//  1. Reconciles blobs.ref_count against version_files (when !dryRun and store is attached).
//  2. Collects all blobs referenced by active (non-expired) upload_sessions so in-flight publishes are never broken.
//  3. Sweeps DB records where ref_count=0 and created_at < now - gracePeriod using guarded atomic delete,
//     removing physical files ONLY when the guarded DB delete succeeded.
//  4. Scans <dataDir>/blobs/ for orphan files without DB records and <dataDir>/tmp/ for stale *.part files.
func (s *Storage) GC(ctx context.Context, dryRun bool, gracePeriod time.Duration) (*storage.GCReport, error) {
	start := time.Now()
	now := s.nowFunc().UTC()
	if gracePeriod < 0 {
		gracePeriod = DefaultGCGracePeriod
	}
	cutoff := now.Add(-gracePeriod)

	report := &storage.GCReport{
		DryRun: dryRun,
	}

	activeSessionBlobs := make(map[string]struct{})

	if s.store != nil {
		// Phase 1: Reconcile ref_counts & prune expired sessions.
		if !dryRun {
			if _, err := s.store.ReconcileBlobRefCounts(ctx); err != nil {
				return nil, fmt.Errorf("gc reconcile ref_counts: %w", err)
			}
			if _, err := s.store.DeleteExpiredUploadSessions(ctx, now); err != nil {
				return nil, fmt.Errorf("gc prune expired upload_sessions: %w", err)
			}
		}

		// Protect all blobs referenced by active upload sessions.
		var err error
		activeSessionBlobs, err = s.store.ListActiveSessionBlobs(ctx, now)
		if err != nil {
			return nil, fmt.Errorf("gc list active upload session blobs: %w", err)
		}

		// Phase 2: Sweep unreferenced DB blob records older than cutoff.
		seen := make(map[string]struct{})
		for {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			candidates, err := s.store.ListUnreferencedBlobs(ctx, cutoff, gcBatchSize)
			if err != nil {
				return nil, fmt.Errorf("gc list unreferenced blobs: %w", err)
			}
			if len(candidates) == 0 {
				break
			}

			progressed := 0
			for _, b := range candidates {
				if _, already := seen[b.SHA256]; already {
					continue
				}
				seen[b.SHA256] = struct{}{}
				report.ScannedBlobs++

				// Never delete a blob referenced by an active upload session.
				if _, protected := activeSessionBlobs[b.SHA256]; protected {
					continue
				}

				reclaimSize := b.SizeBytes
				if meta, statErr := s.Stat(ctx, b.SHA256); statErr == nil {
					reclaimSize = meta.SizeBytes
				}

				if dryRun {
					report.DeletedBlobs++
					report.ReclaimedBytes += reclaimSize
					continue
				}

				// Guarded conditional DB delete prevents TOCTOU race with concurrent publish commits.
				deleted, err := s.store.DeleteUnreferencedBlobRecord(ctx, b.SHA256, cutoff)
				if err != nil {
					return nil, fmt.Errorf("gc delete blob record %s: %w", b.SHA256, err)
				}
				if !deleted {
					continue
				}

				if err := s.Delete(ctx, b.SHA256); err != nil {
					return nil, fmt.Errorf("gc remove blob file %s: %w", b.SHA256, err)
				}
				report.DeletedBlobs++
				report.ReclaimedBytes += reclaimSize
				progressed++
			}

			// In dry-run mode or if no rows were removed (all remaining were protected), stop looping.
			if dryRun || progressed == 0 || len(candidates) < gcBatchSize {
				break
			}
		}
	}

	// Phase 3: Scan blobs/ for orphan files missing from SQLite and older than cutoff.
	if err := s.sweepOrphanBlobs(ctx, dryRun, cutoff, activeSessionBlobs, report); err != nil {
		return nil, err
	}

	// Phase 4: Clean stale tmp/*.part files older than cutoff.
	if err := s.sweepStaleTempFiles(ctx, dryRun, cutoff, report); err != nil {
		return nil, err
	}

	report.Duration = time.Since(start)
	report.DurationMS = report.Duration.Milliseconds()
	return report, nil
}

func (s *Storage) sweepOrphanBlobs(
	ctx context.Context,
	dryRun bool,
	cutoff time.Time,
	activeSessionBlobs map[string]struct{},
	report *storage.GCReport,
) error {
	if s.store == nil {
		return nil
	}
	return filepath.WalkDir(s.blobsDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !info.ModTime().UTC().Before(cutoff) {
			return nil
		}

		name := d.Name()
		if err := domain.ValidateSHA256(name); err == nil {
			if _, protected := activeSessionBlobs[name]; protected {
				return nil
			}
			existsInDB, err := s.store.HasBlob(ctx, name)
			if err != nil {
				return err
			}
			if existsInDB {
				return nil
			}
		}

		// File has no corresponding DB record and is past grace period -> orphan.
		report.OrphanFiles++
		report.ReclaimedBytes += info.Size()
		if !dryRun {
			_ = os.Remove(p)
		}
		return nil
	})
}

func (s *Storage) sweepStaleTempFiles(ctx context.Context, dryRun bool, cutoff time.Time, report *storage.GCReport) error {
	entries, err := os.ReadDir(s.tmpDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read tmp dir: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".part") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if !info.ModTime().UTC().Before(cutoff) {
			continue
		}
		report.OrphanFiles++
		report.ReclaimedBytes += info.Size()
		if !dryRun {
			_ = os.Remove(filepath.Join(s.tmpDir, entry.Name()))
		}
	}
	return nil
}
