package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/storage/cas"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/store/sqlite"
	_ "modernc.org/sqlite"
)

func TestSQLite_WALConcurrency_50Readers_10Writers(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "wal-stress.db")
	st, err := sqlite.OpenServerDB(dbPath)
	if err != nil {
		t.Fatalf("OpenServerDB: %v", err)
	}
	defer st.Close()

	// Verify WAL mode is active
	jm, err := st.JournalMode(ctx)
	if err != nil || jm != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q (err=%v)", jm, err)
	}

	// Verify PRAGMAs directly
	rawDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	defer rawDB.Close()

	var fk, busy int
	var mode string
	_ = rawDB.QueryRow("PRAGMA journal_mode").Scan(&mode)
	_ = rawDB.QueryRow("PRAGMA busy_timeout").Scan(&busy)
	_ = rawDB.QueryRow("PRAGMA foreign_keys").Scan(&fk)
	if strings.ToLower(mode) != "wal" || busy != 5000 || fk != 1 {
		t.Fatalf("unexpected PRAGMAs: journal_mode=%s busy_timeout=%d foreign_keys=%d", mode, busy, fk)
	}

	// Seed project + base blob + v1
	now := time.Now().UTC()
	seedContent := []byte("<html><body>WAL seed</body></html>")
	sum := sha256.Sum256(seedContent)
	seedSHA := hex.EncodeToString(sum[:])

	if err := st.UpsertBlob(ctx, &domain.Blob{
		SHA256:      seedSHA,
		SizeBytes:   int64(len(seedContent)),
		ContentType: "text/html; charset=utf-8",
		StorageKey:  seedSHA[:2] + "/" + seedSHA[2:4] + "/" + seedSHA,
		CreatedAt:   now,
	}); err != nil {
		t.Fatalf("UpsertBlob seed: %v", err)
	}

	proj := &domain.Project{
		ID:         idgen.NewID("prj"),
		Slug:       "wal-stress-proj",
		Name:       "WAL Stress",
		AccessMode: domain.AccessPublic,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("CreateProject seed: %v", err)
	}

	seedVer := &domain.Version{
		ID:             idgen.NewID("ver"),
		ProjectID:      proj.ID,
		VersionNum:     1,
		EntryPath:      "index.html",
		FileCount:      1,
		TotalBytes:     int64(len(seedContent)),
		ManifestSHA256: seedSHA,
		SourceType:     domain.SourceStaticDir,
		CreatedAt:      now,
	}
	if err := st.CreateVersionWithFiles(ctx, seedVer, []domain.VersionFile{{
		VersionID:   seedVer.ID,
		RelPath:     "index.html",
		SHA256:      seedSHA,
		SizeBytes:   int64(len(seedContent)),
		ContentType: "text/html; charset=utf-8",
	}}); err != nil {
		t.Fatalf("CreateVersionWithFiles seed: %v", err)
	}
	if err := st.SetActiveVersion(ctx, proj.ID, seedVer.ID); err != nil {
		t.Fatalf("SetActiveVersion seed: %v", err)
	}

	// Launch 50 concurrent readers + 10 concurrent writers
	const (
		numReaders    = 50
		numWriters    = 10
		readIters     = 30
		writeIters    = 15
	)

	var (
		wg        sync.WaitGroup
		errCount  atomic.Int64
		busyCount atomic.Int64
		errMu     sync.Mutex
		firstErr  error
	)
	recordErr := func(err error) {
		if err == nil {
			return
		}
		errCount.Add(1)
		if strings.Contains(strings.ToUpper(err.Error()), "SQLITE_BUSY") || strings.Contains(strings.ToLower(err.Error()), "database is locked") {
			busyCount.Add(1)
		}
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		errMu.Unlock()
	}

	for r := 0; r < numReaders; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < readIters; i++ {
				if _, err := st.GetProjectBySlug(ctx, proj.Slug); err != nil {
					recordErr(err)
				}
				if _, err := st.ListVersions(ctx, proj.ID); err != nil {
					recordErr(err)
				}
				if _, _, err := st.ListAuditLogs(ctx, store.ListAuditLogsFilter{Limit: 10}); err != nil {
					recordErr(err)
				}
			}
		}()
	}

	for w := 0; w < numWriters; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := 0; i < writeIters; i++ {
				// Alternate publishing new versions in Tx and appending audit logs
				if i%3 == 0 {
					err := st.Tx(ctx, func(tx store.Store) error {
						nextNum, err := tx.NextVersionNum(ctx, proj.ID)
						if err != nil {
							return err
						}
						ver := &domain.Version{
							ID:             idgen.NewID("ver"),
							ProjectID:      proj.ID,
							VersionNum:     nextNum,
							EntryPath:      "index.html",
							FileCount:      1,
							TotalBytes:     int64(len(seedContent)),
							ManifestSHA256: seedSHA,
							SourceType:     domain.SourceStaticDir,
							Changelog:      fmt.Sprintf("writer-%d-iter-%d", workerID, i),
							CreatedAt:      time.Now().UTC(),
						}
						if err := tx.CreateVersionWithFiles(ctx, ver, []domain.VersionFile{{
							VersionID:   ver.ID,
							RelPath:     "index.html",
							SHA256:      seedSHA,
							SizeBytes:   int64(len(seedContent)),
							ContentType: "text/html; charset=utf-8",
						}}); err != nil {
							return err
						}
						if err := tx.SetActiveVersion(ctx, proj.ID, ver.ID); err != nil {
							return err
						}
						return tx.AppendAuditLog(ctx, &domain.AuditLog{
							ID:         idgen.NewID("aud"),
							Action:     "version.publish",
							Actor:      fmt.Sprintf("worker:%d", workerID),
							TargetType: "project",
							TargetID:   proj.ID,
							DetailJSON: "{}",
							CreatedAt:  time.Now().UTC(),
						})
					})
					recordErr(err)
				} else {
					recordErr(st.AppendAuditLog(ctx, &domain.AuditLog{
						ID:         idgen.NewID("aud"),
						Action:     "stress.event",
						Actor:      fmt.Sprintf("worker:%d", workerID),
						TargetType: "project",
						TargetID:   proj.ID,
						DetailJSON: fmt.Sprintf(`{"iter":%d}`, i),
						CreatedAt:  time.Now().UTC(),
					}))
				}
			}
		}(w)
	}

	wg.Wait()

	if busyCount.Load() > 0 || errCount.Load() > 0 {
		t.Fatalf("WAL concurrency test failed: total_errors=%d sqlite_busy=%d first_err=%v",
			errCount.Load(), busyCount.Load(), firstErr)
	}

	// Verify PRAGMA integrity_check returns "ok"
	var integrity string
	if err := rawDB.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil {
		t.Fatalf("PRAGMA integrity_check query failed: %v", err)
	}
	if strings.ToLower(integrity) != "ok" {
		t.Fatalf("PRAGMA integrity_check failed: %q", integrity)
	}
}

func TestSQLite_MigrationIdempotency(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	serverDBPath := filepath.Join(tmpDir, "migrate-server.db")

	// First open -> runs initial migrations
	st1, err := sqlite.OpenServerDB(serverDBPath)
	if err != nil {
		t.Fatalf("first OpenServerDB: %v", err)
	}
	now := time.Now().UTC()
	p := &domain.Project{
		ID:         idgen.NewID("prj"),
		Slug:       "migrate-persist",
		Name:       "Migrate Persist",
		AccessMode: domain.AccessPublic,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := st1.CreateProject(ctx, p); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("Close st1: %v", err)
	}

	// Re-open twice -> migrations MUST be idempotent and preserve existing data
	for attempt := 2; attempt <= 3; attempt++ {
		st, err := sqlite.OpenServerDB(serverDBPath)
		if err != nil {
			t.Fatalf("re-open #%d OpenServerDB failed: %v", attempt, err)
		}
		got, err := st.GetProjectBySlug(ctx, "migrate-persist")
		if err != nil || got.ID != p.ID {
			_ = st.Close()
			t.Fatalf("re-open #%d lost persisted project: got=%+v err=%v", attempt, got, err)
		}
		_ = st.Close()
	}

	// Verify all 8 core tables exist & integrity_check == ok
	rawDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(serverDBPath))
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	defer rawDB.Close()

	requiredTables := []string{
		"projects", "versions", "blobs", "version_files",
		"share_links", "comments", "api_tokens", "audit_logs",
	}
	for _, tbl := range requiredTables {
		var name string
		if err := rawDB.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&name); err != nil {
			t.Fatalf("required table %q missing: %v", tbl, err)
		}
	}
	var integrity string
	if err := rawDB.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("PRAGMA integrity_check=%q err=%v", integrity, err)
	}

	// Also test LocalDB migration idempotency
	localDBPath := filepath.Join(tmpDir, "migrate-local.db")
	lst1, err := sqlite.OpenLocalDB(localDBPath)
	if err != nil {
		t.Fatalf("first OpenLocalDB: %v", err)
	}
	_ = lst1.Close()
	lst2, err := sqlite.OpenLocalDB(localDBPath)
	if err != nil {
		t.Fatalf("second OpenLocalDB: %v", err)
	}
	_ = lst2.Close()
}

func TestSQLite_ConcurrentPublishAndGCGracePeriod(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "gc-test.db")

	st, err := sqlite.OpenServerDB(dbPath)
	if err != nil {
		t.Fatalf("OpenServerDB: %v", err)
	}
	defer st.Close()

	bs, err := cas.New(dataDir, st)
	if err != nil {
		t.Fatalf("cas.New: %v", err)
	}

	now := time.Now().UTC()
	oldTime := now.Add(-3 * time.Hour)
	grace := 1 * time.Hour

	// 1. Blob A: uploaded for an IN-FLIGHT two-phase publish (UploadSession active, ref_count=0, NOT yet committed).
	// Even if its created_at is backdated, active upload_session protection MUST keep it alive!
	blobAData := []byte("<html><body>active upload session blob</body></html>")
	metaA, err := bs.Put(ctx, bytes.NewReader(blobAData), "", 1024*1024)
	if err != nil {
		t.Fatalf("Put blob A: %v", err)
	}
	if err := st.UpsertBlob(ctx, &domain.Blob{
		SHA256:      metaA.SHA256,
		SizeBytes:   metaA.SizeBytes,
		ContentType: "text/html",
		StorageKey:  metaA.StorageKey,
		RefCount:    0,
		CreatedAt:   now,
	}); err != nil {
		t.Fatalf("UpsertBlob A: %v", err)
	}

	sess := &domain.UploadSession{
		ID:             idgen.NewID("ups"),
		ProjectSlug:    "gc-inflight",
		ProjectName:    "GC Inflight",
		AutoCreate:     true,
		SourceType:     domain.SourceStaticDir,
		EntryPath:      "index.html",
		ManifestSHA256: metaA.SHA256,
		Files: []domain.UploadSessionFile{{
			RelPath:     "index.html",
			SHA256:      metaA.SHA256,
			SizeBytes:   metaA.SizeBytes,
			ContentType: "text/html",
		}},
		TotalBytes: metaA.SizeBytes,
		ExpiresAt:  now.Add(30 * time.Minute),
		CreatedAt:  now,
	}
	if err := st.CreateUploadSession(ctx, sess); err != nil {
		t.Fatalf("CreateUploadSession: %v", err)
	}

	// 2. Blob B: unreferenced orphan blob OLDER than grace period (not in any session, ref_count=0).
	blobBData := []byte("orphan blob past grace period")
	metaB, err := bs.Put(ctx, bytes.NewReader(blobBData), "", 1024*1024)
	if err != nil {
		t.Fatalf("Put blob B: %v", err)
	}
	if err := st.UpsertBlob(ctx, &domain.Blob{
		SHA256:      metaB.SHA256,
		SizeBytes:   metaB.SizeBytes,
		ContentType: "text/plain",
		StorageKey:  metaB.StorageKey,
		RefCount:    0,
		CreatedAt:   oldTime,
	}); err != nil {
		t.Fatalf("UpsertBlob B: %v", err)
	}

	// Backdate blob B's created_at in SQLite and mtime on disk to exceed grace period.
	rawDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	defer rawDB.Close()
	if _, err := rawDB.Exec(`UPDATE blobs SET created_at = ? WHERE sha256 = ?`, oldTime.Format(time.RFC3339), metaB.SHA256); err != nil {
		t.Fatalf("backdate blob B: %v", err)
	}
	// Also backdate blob A's created_at in DB to verify active upload_session protects it regardless of age!
	if _, err := rawDB.Exec(`UPDATE blobs SET created_at = ? WHERE sha256 = ?`, oldTime.Format(time.RFC3339), metaA.SHA256); err != nil {
		t.Fatalf("backdate blob A: %v", err)
	}

	// 3. Blob C: unreferenced blob WITHIN grace period (created just now, not in session) -> must NOT be deleted.
	blobCData := []byte("recent unreferenced blob within grace period")
	metaC, err := bs.Put(ctx, bytes.NewReader(blobCData), "", 1024*1024)
	if err != nil {
		t.Fatalf("Put blob C: %v", err)
	}
	if err := st.UpsertBlob(ctx, &domain.Blob{
		SHA256:      metaC.SHA256,
		SizeBytes:   metaC.SizeBytes,
		ContentType: "text/plain",
		StorageKey:  metaC.StorageKey,
		RefCount:    0,
		CreatedAt:   now,
	}); err != nil {
		t.Fatalf("UpsertBlob C: %v", err)
	}

	// 4. Orphan disk file with no DB record and old mtime -> should be cleaned by GC sweepOrphanBlobs.
	orphanDiskPath := filepath.Join(dataDir, "blobs", "ff", "ee", "ffee"+strings.Repeat("0", 60))
	writeFile(t, orphanDiskPath, []byte("orphan on disk"))
	if err := os.Chtimes(orphanDiskPath, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes orphan file: %v", err)
	}

	// Run GC concurrently with another GC call & in-flight reads to test thread safety
	var wg sync.WaitGroup
	wg.Add(2)
	var rep1Err, rep2Err error
	go func() {
		defer wg.Done()
		_, rep1Err = bs.GC(ctx, false, grace)
	}()
	go func() {
		defer wg.Done()
		_, rep2Err = bs.GC(ctx, true, grace) // concurrent dry-run GC
	}()
	wg.Wait()
	if rep1Err != nil || rep2Err != nil {
		t.Fatalf("concurrent GC errors: run=%v dryRun=%v", rep1Err, rep2Err)
	}

	// Assert Blob A (protected by active upload session) STILL exists on disk & DB
	if ok, err := bs.Exists(ctx, metaA.SHA256); err != nil || !ok {
		t.Fatalf("active upload session blob A was wrongly deleted! ok=%v err=%v", ok, err)
	}
	if has, err := st.HasBlob(ctx, metaA.SHA256); err != nil || !has {
		t.Fatalf("active upload session blob A missing from DB! has=%v err=%v", has, err)
	}

	// Assert Blob C (within grace period) STILL exists on disk & DB
	if ok, err := bs.Exists(ctx, metaC.SHA256); err != nil || !ok {
		t.Fatalf("grace-period blob C was wrongly deleted! ok=%v err=%v", ok, err)
	}

	// Assert Blob B (unreferenced & past grace period) WAS safely deleted from both disk & DB
	if ok, _ := bs.Exists(ctx, metaB.SHA256); ok {
		t.Fatalf("expired orphan blob B should have been deleted from disk")
	}
	if has, _ := st.HasBlob(ctx, metaB.SHA256); has {
		t.Fatalf("expired orphan blob B should have been deleted from DB")
	}

	// Assert orphan disk file WAS deleted
	if _, err := os.Stat(orphanDiskPath); !os.IsNotExist(err) {
		t.Fatalf("expired orphan disk file should have been removed, stat err=%v", err)
	}

	// Commit the active publish using Blob A -> succeeds cleanly!
	proj := &domain.Project{
		ID:         idgen.NewID("prj"),
		Slug:       sess.ProjectSlug,
		Name:       sess.ProjectName,
		AccessMode: domain.AccessPublic,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("CreateProject after GC: %v", err)
	}
	ver := &domain.Version{
		ID:             idgen.NewID("ver"),
		ProjectID:      proj.ID,
		VersionNum:     1,
		EntryPath:      "index.html",
		FileCount:      1,
		TotalBytes:     metaA.SizeBytes,
		ManifestSHA256: metaA.SHA256,
		SourceType:     domain.SourceStaticDir,
		CreatedAt:      now,
	}
	if err := st.CreateVersionWithFiles(ctx, ver, []domain.VersionFile{{
		VersionID:   ver.ID,
		RelPath:     "index.html",
		SHA256:      metaA.SHA256,
		SizeBytes:   metaA.SizeBytes,
		ContentType: "text/html",
	}}); err != nil {
		t.Fatalf("commit version referencing blob A after GC failed: %v", err)
	}
	_ = st.DeleteUploadSession(ctx, sess.ID)

	var integrity string
	if err := rawDB.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("PRAGMA integrity_check=%q err=%v", integrity, err)
	}
}
