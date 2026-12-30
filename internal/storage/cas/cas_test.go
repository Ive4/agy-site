package cas

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/store/sqlite"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestCASPutOpenStatExistsDeleteAndSecurity(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	st, err := New(dataDir, nil)
	if err != nil {
		t.Fatalf("cas.New failed: %v", err)
	}

	payload := []byte("<html><body>Hello DevSite CAS</body></html>")
	wantHash := sha256Hex(payload)

	// Put new blob
	meta, err := st.Put(ctx, bytes.NewReader(payload), wantHash, 1024)
	if err != nil {
		t.Fatalf("Put failed: %v", err)
	}
	if meta.SHA256 != wantHash || meta.SizeBytes != int64(len(payload)) || meta.Existed {
		t.Errorf("unexpected meta: %+v", meta)
	}
	expectedKey := "blobs/" + wantHash[0:2] + "/" + wantHash[2:4] + "/" + wantHash
	if meta.StorageKey != expectedKey {
		t.Errorf("StorageKey = %q, want %q", meta.StorageKey, expectedKey)
	}

	// Idempotent second Put returns Existed=true
	meta2, err := st.Put(ctx, bytes.NewReader(payload), wantHash, 1024)
	if err != nil || !meta2.Existed {
		t.Fatalf("second Put = (%+v, %v), want Existed=true", meta2, err)
	}

	// Hash mismatch rejected and temp cleaned
	wrongHash := sha256Hex([]byte("other"))
	if _, err := st.Put(ctx, bytes.NewReader(payload), wrongHash, 1024); !domain.IsCode(err, domain.ErrBlobHashMismatch) {
		t.Errorf("expected ERR_BLOB_HASH_MISMATCH, got %v", err)
	}

	// Oversized payload rejected
	if _, err := st.Put(ctx, bytes.NewReader(payload), "", 5); !domain.IsCode(err, domain.ErrPayloadTooLarge) {
		t.Errorf("expected ERR_PAYLOAD_TOO_LARGE, got %v", err)
	}

	// Stat & Exists & Open
	ok, err := st.Exists(ctx, wantHash)
	if err != nil || !ok {
		t.Fatalf("Exists = (%v, %v), want (true, nil)", ok, err)
	}
	statMeta, err := st.Stat(ctx, wantHash)
	if err != nil || statMeta.SizeBytes != int64(len(payload)) {
		t.Fatalf("Stat = (%+v, %v)", statMeta, err)
	}
	rc, sz, err := st.Open(ctx, wantHash)
	if err != nil || sz != int64(len(payload)) {
		t.Fatalf("Open = (%d, %v)", sz, err)
	}
	gotBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(gotBytes, payload) {
		t.Errorf("Open content mismatch")
	}

	// Traversal attempts rejected
	for _, bad := range []string{"../etc/passwd", "ab/cd/ef", "ZZZZ"} {
		if _, err := st.Exists(ctx, bad); !domain.IsCode(err, domain.ErrInvalidPath) {
			t.Errorf("Exists(%q) = %v, want ERR_INVALID_PATH", bad, err)
		}
	}

	// Delete
	if err := st.Delete(ctx, wantHash); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	ok, _ = st.Exists(ctx, wantHash)
	if ok {
		t.Errorf("blob still exists after Delete")
	}
}

func TestCASMarkAndSweepGCWithGracePeriodAndActiveSessions(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "devsite.db")

	db, err := sqlite.OpenServerDB(dbPath)
	if err != nil {
		t.Fatalf("OpenServerDB failed: %v", err)
	}
	defer db.Close()

	casStore, err := New(dataDir, db)
	if err != nil {
		t.Fatalf("cas.New failed: %v", err)
	}

	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	casStore.nowFunc = func() time.Time { return now }

	// 1. Referenced blob (ref_count = 1) -> MUST survive GC.
	refData := []byte("referenced-content")
	refMeta, err := casStore.Put(ctx, bytes.NewReader(refData), "", 1024)
	if err != nil {
		t.Fatal(err)
	}
	// 2. Old unreferenced blob (ref_count = 0, created 48h ago) -> MUST be swept.
	oldData := []byte("old-unreferenced-content")
	oldMeta, err := casStore.Put(ctx, bytes.NewReader(oldData), "", 1024)
	if err != nil {
		t.Fatal(err)
	}
	// 3. Recent unreferenced blob (ref_count = 0, created 1h ago, inside 24h grace) -> MUST survive.
	recentData := []byte("recent-unreferenced-content")
	recentMeta, err := casStore.Put(ctx, bytes.NewReader(recentData), "", 1024)
	if err != nil {
		t.Fatal(err)
	}
	// 4. Old unreferenced blob BUT referenced by an active upload_session -> MUST survive!
	sessData := []byte("in-flight-session-content")
	sessMeta, err := casStore.Put(ctx, bytes.NewReader(sessData), "", 1024)
	if err != nil {
		t.Fatal(err)
	}

	oldTime := now.Add(-48 * time.Hour)
	recentTime := now.Add(-1 * time.Hour)

	if err := db.UpsertBlob(ctx, &domain.Blob{SHA256: refMeta.SHA256, SizeBytes: refMeta.SizeBytes, ContentType: "text/html", StorageKey: refMeta.StorageKey, RefCount: 0, CreatedAt: oldTime}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertBlob(ctx, &domain.Blob{SHA256: oldMeta.SHA256, SizeBytes: oldMeta.SizeBytes, ContentType: "text/plain", StorageKey: oldMeta.StorageKey, RefCount: 0, CreatedAt: oldTime}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertBlob(ctx, &domain.Blob{SHA256: recentMeta.SHA256, SizeBytes: recentMeta.SizeBytes, ContentType: "text/plain", StorageKey: recentMeta.StorageKey, RefCount: 0, CreatedAt: recentTime}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertBlob(ctx, &domain.Blob{SHA256: sessMeta.SHA256, SizeBytes: sessMeta.SizeBytes, ContentType: "text/plain", StorageKey: sessMeta.StorageKey, RefCount: 0, CreatedAt: oldTime}); err != nil {
		t.Fatal(err)
	}

	// Create project + version referencing refMeta.
	if err := db.CreateProject(ctx, &domain.Project{ID: "prj_gc", Slug: "gc-demo", Name: "GC Demo", AccessMode: domain.AccessPublic}); err != nil {
		t.Fatal(err)
	}
	manifest, err := domain.ComputeManifestSHA256([]domain.ManifestEntry{{RelPath: "index.html", SHA256: refMeta.SHA256, SizeBytes: refMeta.SizeBytes}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CreateVersionWithFiles(ctx, &domain.Version{
		ID: "ver_gc1", ProjectID: "prj_gc", VersionNum: 1, EntryPath: "index.html",
		FileCount: 1, TotalBytes: refMeta.SizeBytes, ManifestSHA256: manifest, SourceType: domain.SourceStaticDir,
	}, []domain.VersionFile{
		{VersionID: "ver_gc1", RelPath: "index.html", SHA256: refMeta.SHA256, SizeBytes: refMeta.SizeBytes, ContentType: "text/html"},
	}); err != nil {
		t.Fatal(err)
	}

	// Create active upload session protecting sessMeta.
	if err := db.CreateUploadSession(ctx, &domain.UploadSession{
		ID: "ups_active", ProjectSlug: "gc-demo", SourceType: domain.SourceStaticDir, EntryPath: "index.html",
		ManifestSHA256: manifest,
		Files:          []domain.UploadSessionFile{{RelPath: "in-flight.txt", SHA256: sessMeta.SHA256, SizeBytes: sessMeta.SizeBytes}},
		TotalBytes:     sessMeta.SizeBytes,
		ExpiresAt:      now.Add(20 * time.Minute),
		CreatedAt:      now.Add(-5 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	// Plant an orphan disk file (no DB row) and a stale .part file, both backdated 48h.
	orphanData := []byte("orphan-disk-blob")
	orphanMeta, err := casStore.Put(ctx, bytes.NewReader(orphanData), "", 1024)
	if err != nil {
		t.Fatal(err)
	}
	orphanPath := filepath.Join(dataDir, filepath.FromSlash(orphanMeta.StorageKey))
	if err := os.Chtimes(orphanPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	stalePart := filepath.Join(dataDir, "tmp", "stale.part")
	if err := os.WriteFile(stalePart, []byte("partial"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stalePart, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	// Dry-run GC first: reports what would be deleted without modifying anything.
	dryReport, err := casStore.GC(ctx, true, 24*time.Hour)
	if err != nil {
		t.Fatalf("GC dryRun failed: %v", err)
	}
	if !dryReport.DryRun || dryReport.DeletedBlobs != 1 || dryReport.OrphanFiles != 2 {
		t.Errorf("unexpected dry-run report: %+v", dryReport)
	}
	if ok, _ := casStore.Exists(ctx, oldMeta.SHA256); !ok {
		t.Errorf("dry-run deleted old blob prematurely")
	}

	// Real GC run.
	report, err := casStore.GC(ctx, false, 24*time.Hour)
	if err != nil {
		t.Fatalf("GC failed: %v", err)
	}
	if report.DryRun || report.DeletedBlobs != 1 || report.OrphanFiles != 2 {
		t.Errorf("unexpected GC report: %+v", report)
	}

	// Verify exact outcomes.
	if ok, _ := casStore.Exists(ctx, oldMeta.SHA256); ok {
		t.Errorf("old unreferenced blob should have been deleted from disk")
	}
	if has, _ := db.HasBlob(ctx, oldMeta.SHA256); has {
		t.Errorf("old unreferenced blob should have been deleted from DB")
	}
	if ok, _ := casStore.Exists(ctx, refMeta.SHA256); !ok {
		t.Errorf("referenced blob must survive GC")
	}
	if ok, _ := casStore.Exists(ctx, recentMeta.SHA256); !ok {
		t.Errorf("recent blob inside grace period must survive GC")
	}
	if ok, _ := casStore.Exists(ctx, sessMeta.SHA256); !ok {
		t.Errorf("active upload_session blob must survive GC")
	}
	if ok, _ := casStore.Exists(ctx, orphanMeta.SHA256); ok {
		t.Errorf("orphan blob file should have been removed")
	}
	if _, err := os.Stat(stalePart); !os.IsNotExist(err) {
		t.Errorf("stale .part file should have been removed")
	}
}
