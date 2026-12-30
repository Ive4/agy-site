package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/store"
)

func openTestServerStore(t *testing.T) *ServerStore {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "devsite.db")
	st, err := OpenServerDB(dbPath)
	if err != nil {
		t.Fatalf("OpenServerDB failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestServerDBPragmasAndIdempotentMigrations(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "devsite.db")

	st1, err := OpenServerDB(dbPath)
	if err != nil {
		t.Fatalf("first OpenServerDB failed: %v", err)
	}
	mode, err := st1.JournalMode(ctx)
	if err != nil || mode != "wal" {
		t.Fatalf("JournalMode = (%q, %v), want wal", mode, err)
	}
	var fk int
	if err := st1.rdb.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("read pool PRAGMA foreign_keys = (%d, %v), want 1", fk, err)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Re-opening must be idempotent.
	st2, err := OpenServerDB(dbPath)
	if err != nil {
		t.Fatalf("second OpenServerDB failed: %v", err)
	}
	defer st2.Close()
	if err := st2.Ping(ctx); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
}

func TestProjectVersionBlobRefCountAndDeleteLifecycle(t *testing.T) {
	ctx := context.Background()
	st := openTestServerStore(t)

	h1 := strings.Repeat("1", 64)
	h2 := strings.Repeat("2", 64)
	h3 := strings.Repeat("3", 64)
	for _, h := range []string{h1, h2, h3} {
		if err := st.UpsertBlob(ctx, &domain.Blob{
			SHA256: h, SizeBytes: 100, ContentType: "text/html",
			StorageKey: "blobs/" + h[0:2] + "/" + h[2:4] + "/" + h,
		}); err != nil {
			t.Fatal(err)
		}
	}

	proj := &domain.Project{
		ID: "prj_01", Slug: "checkout-demo", Name: "Checkout Demo",
		Description: "v1", AccessMode: domain.AccessPublic,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}
	// Duplicate slug rejected with ERR_SLUG_CONFLICT.
	if err := st.CreateProject(ctx, &domain.Project{ID: "prj_02", Slug: "checkout-demo", Name: "Dup"}); !domain.IsCode(err, domain.ErrSlugConflict) {
		t.Fatalf("expected ERR_SLUG_CONFLICT, got %v", err)
	}

	// Version 1 uses h1 + h2 (h1 referenced twice by two paths -> ref_count=2).
	v1Num, err := st.NextVersionNum(ctx, proj.ID)
	if err != nil || v1Num != 1 {
		t.Fatalf("NextVersionNum = (%d, %v), want 1", v1Num, err)
	}
	m1, err := domain.ComputeManifestSHA256([]domain.ManifestEntry{
		{RelPath: "index.html", SHA256: h1, SizeBytes: 100},
		{RelPath: "copy.html", SHA256: h1, SizeBytes: 100},
		{RelPath: "app.js", SHA256: h2, SizeBytes: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	v1 := &domain.Version{
		ID: "ver_01", ProjectID: proj.ID, VersionNum: v1Num, Label: "v1",
		EntryPath: "index.html", FileCount: 3, TotalBytes: 300, ManifestSHA256: m1, SourceType: domain.SourceSPAStatic,
	}
	if err := st.CreateVersionWithFiles(ctx, v1, []domain.VersionFile{
		{RelPath: "index.html", SHA256: h1, SizeBytes: 100, ContentType: "text/html"},
		{RelPath: "copy.html", SHA256: h1, SizeBytes: 100, ContentType: "text/html"},
		{RelPath: "app.js", SHA256: h2, SizeBytes: 100, ContentType: "application/javascript"},
	}); err != nil {
		t.Fatalf("CreateVersionWithFiles v1 failed: %v", err)
	}
	if err := st.SetActiveVersion(ctx, proj.ID, v1.ID); err != nil {
		t.Fatal(err)
	}

	// Version 2 reuses h2 and adds h3.
	v2Num, _ := st.NextVersionNum(ctx, proj.ID)
	if v2Num != 2 {
		t.Fatalf("NextVersionNum = %d, want 2", v2Num)
	}
	m2, _ := domain.ComputeManifestSHA256([]domain.ManifestEntry{
		{RelPath: "app.js", SHA256: h2, SizeBytes: 100},
		{RelPath: "index.html", SHA256: h3, SizeBytes: 100},
	})
	v2 := &domain.Version{
		ID: "ver_02", ProjectID: proj.ID, VersionNum: v2Num, Label: "v2",
		EntryPath: "index.html", FileCount: 2, TotalBytes: 200, ManifestSHA256: m2, SourceType: domain.SourceStaticDir,
	}
	if err := st.CreateVersionWithFiles(ctx, v2, []domain.VersionFile{
		{RelPath: "app.js", SHA256: h2, SizeBytes: 100, ContentType: "application/javascript"},
		{RelPath: "index.html", SHA256: h3, SizeBytes: 100, ContentType: "text/html"},
	}); err != nil {
		t.Fatalf("CreateVersionWithFiles v2 failed: %v", err)
	}
	if err := st.SetActiveVersion(ctx, proj.ID, v2.ID); err != nil {
		t.Fatal(err)
	}

	// Verify ref counts: h1=2, h2=2, h3=1.
	blobs, err := st.FindExistingBlobs(ctx, []string{h1, h2, h3})
	if err != nil {
		t.Fatal(err)
	}
	if blobs[h1].RefCount != 2 || blobs[h2].RefCount != 2 || blobs[h3].RefCount != 1 {
		t.Fatalf("unexpected ref_counts: h1=%d h2=%d h3=%d", blobs[h1].RefCount, blobs[h2].RefCount, blobs[h3].RefCount)
	}

	// Deleting active version v2 without force must fail with ERR_VERSION_ACTIVE_CONFLICT.
	if _, err := st.DeleteVersion(ctx, v2.ID); !domain.IsCode(err, domain.ErrVersionActiveConflict) {
		t.Fatalf("expected ERR_VERSION_ACTIVE_CONFLICT, got %v", err)
	}

	// Rollback active version to v1, then delete v2 cleanly.
	if err := st.SetActiveVersion(ctx, proj.ID, v1.ID); err != nil {
		t.Fatal(err)
	}
	released, err := st.DeleteVersion(ctx, v2.ID)
	if err != nil {
		t.Fatalf("DeleteVersion v2 failed: %v", err)
	}
	if len(released) != 1 || released[0] != h3 {
		t.Errorf("expected h3 released, got %v", released)
	}

	blobs, _ = st.FindExistingBlobs(ctx, []string{h1, h2, h3})
	if blobs[h1].RefCount != 2 || blobs[h2].RefCount != 1 || blobs[h3].RefCount != 0 {
		t.Fatalf("ref_counts after v2 delete: h1=%d h2=%d h3=%d", blobs[h1].RefCount, blobs[h2].RefCount, blobs[h3].RefCount)
	}

	// DeleteVersionForce on active v1 switches active_version_id to NULL and releases h1, h2.
	released, err = st.DeleteVersionForce(ctx, v1.ID)
	if err != nil {
		t.Fatalf("DeleteVersionForce v1 failed: %v", err)
	}
	if len(released) != 2 {
		t.Errorf("expected 2 released blobs, got %v", released)
	}
	gotProj, _ := st.GetProjectByID(ctx, proj.ID)
	if gotProj.ActiveVersionID != nil {
		t.Errorf("expected active_version_id=nil after force deleting last version, got %v", *gotProj.ActiveVersionID)
	}
}

func TestSharesCommentsTokensAuditAndUploadSessions(t *testing.T) {
	ctx := context.Background()
	st := openTestServerStore(t)

	// Setup project + blob + version
	h := strings.Repeat("a", 64)
	_ = st.UpsertBlob(ctx, &domain.Blob{SHA256: h, SizeBytes: 10, StorageKey: "blobs/aa/aa/" + h})
	_ = st.CreateProject(ctx, &domain.Project{ID: "prj_1", Slug: "demo-app", Name: "Demo App", AccessMode: domain.AccessPublic})
	m, _ := domain.ComputeManifestSHA256([]domain.ManifestEntry{{RelPath: "index.html", SHA256: h, SizeBytes: 10}})
	_ = st.CreateVersionWithFiles(ctx, &domain.Version{
		ID: "ver_1", ProjectID: "prj_1", VersionNum: 1, EntryPath: "index.html",
		FileCount: 1, TotalBytes: 10, ManifestSHA256: m, SourceType: domain.SourceSingleHTML,
	}, []domain.VersionFile{{RelPath: "index.html", SHA256: h, SizeBytes: 10, ContentType: "text/html"}})

	// ShareLinks
	verID := "ver_1"
	sl := &domain.ShareLink{ID: "shr_1", ProjectID: "prj_1", VersionID: &verID, Token: "tok12345", AccessMode: domain.AccessPublic}
	if err := st.CreateShareLink(ctx, sl); err != nil {
		t.Fatalf("CreateShareLink failed: %v", err)
	}
	if err := st.IncrementShareLinkView(ctx, sl.ID); err != nil {
		t.Fatal(err)
	}
	gotSL, err := st.GetShareLinkByToken(ctx, "tok12345")
	if err != nil || gotSL.ViewCount != 1 {
		t.Fatalf("GetShareLinkByToken = (%+v, %v)", gotSL, err)
	}
	if err := st.RevokeShareLink(ctx, sl.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	gotSL, _ = st.GetShareLinkByID(ctx, sl.ID)
	if !gotSL.IsRevoked() {
		t.Errorf("expected share link revoked")
	}

	// Comments
	ax, ay := 0.25, 0.75
	cmt := &domain.Comment{
		ID: "cmt_1", ProjectID: "prj_1", VersionID: "ver_1",
		PagePath: "index.html", AuthorName: "Reviewer", Body: "Move CTA button up",
		AnchorX: &ax, AnchorY: &ay,
	}
	if err := st.CreateComment(ctx, cmt); err != nil {
		t.Fatalf("CreateComment failed: %v", err)
	}
	resolvedFalse := false
	cmts, total, err := st.ListComments(ctx, "prj_1", store.ListCommentsFilter{VersionID: "ver_1", Resolved: &resolvedFalse})
	if err != nil || total != 1 || len(cmts) != 1 || *cmts[0].AnchorX != 0.25 {
		t.Fatalf("ListComments = (%+v, total=%d, err=%v)", cmts, total, err)
	}
	if err := st.UpdateCommentResolved(ctx, "cmt_1", true); err != nil {
		t.Fatal(err)
	}
	gotCmt, _ := st.GetCommentByID(ctx, "cmt_1")
	if !gotCmt.Resolved {
		t.Errorf("expected comment resolved")
	}

	// APITokens
	tok := &domain.APIToken{
		ID: "tok_1", Name: "CLI", TokenPrefix: "dsk_123456",
		TokenHash: strings.Repeat("f", 64),
		Scopes:    []domain.TokenScope{domain.ScopeRead, domain.ScopePublish, domain.ScopeComment},
	}
	if err := st.CreateAPIToken(ctx, tok); err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}
	gotTok, err := st.GetAPITokenByHash(ctx, tok.TokenHash)
	if err != nil || len(gotTok.Scopes) != 3 {
		t.Fatalf("GetAPITokenByHash = (%+v, %v)", gotTok, err)
	}
	if err := st.TouchAPITokenLastUsed(ctx, tok.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeAPIToken(ctx, tok.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// AuditLogs
	if err := st.AppendAuditLog(ctx, &domain.AuditLog{
		ID: "aud_1", Action: "version.publish", Actor: "token:dsk_123456",
		TargetType: "project", TargetID: "prj_1", DetailJSON: `{"version_num":1}`,
	}); err != nil {
		t.Fatal(err)
	}
	logs, logTotal, err := st.ListAuditLogs(ctx, store.ListAuditLogsFilter{TargetType: "project", TargetID: "prj_1"})
	if err != nil || logTotal != 1 || len(logs) != 1 {
		t.Fatalf("ListAuditLogs = (%+v, total=%d, err=%v)", logs, logTotal, err)
	}

	// UploadSessions
	sess := &domain.UploadSession{
		ID: "ups_1", ProjectSlug: "demo-app", AutoCreate: true, SourceType: domain.SourceStaticDir,
		EntryPath: "index.html", ManifestSHA256: m,
		Files:     []domain.UploadSessionFile{{RelPath: "index.html", SHA256: h, SizeBytes: 10}},
		TotalBytes: 10, ExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	}
	if err := st.CreateUploadSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	gotSess, err := st.GetUploadSession(ctx, "ups_1")
	if err != nil || len(gotSess.Files) != 1 || gotSess.Files[0].SHA256 != h {
		t.Fatalf("GetUploadSession = (%+v, %v)", gotSess, err)
	}
	activeBlobs, err := st.ListActiveSessionBlobs(ctx, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := activeBlobs[h]; !ok {
		t.Errorf("expected blob %s in active upload session blobs", h)
	}

	// DeleteProject cleans up cascades and decrements blob ref_count to 0.
	if err := st.DeleteProject(ctx, "prj_1"); err != nil {
		t.Fatalf("DeleteProject failed: %v", err)
	}
	blobAfter, err := st.GetBlob(ctx, h)
	if err != nil || blobAfter.RefCount != 0 {
		t.Fatalf("blob ref_count after DeleteProject = (%+v, %v), want 0", blobAfter, err)
	}
}

func TestConcurrentWritesDoNotTriggerSQLiteBusy(t *testing.T) {
	ctx := context.Background()
	st := openTestServerStore(t)

	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := "aud_" + string(rune('a'+idx))
			if err := st.AppendAuditLog(ctx, &domain.AuditLog{
				ID: id, Action: "concurrent.test", Actor: "test", TargetType: "system", TargetID: id,
			}); err != nil {
				errs <- err
				return
			}
			if _, _, err := st.ListAuditLogs(ctx, store.ListAuditLogsFilter{Limit: 10}); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SQLite op failed: %v", err)
	}
}

func TestLocalStoreCRUD(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "local.db")
	ls, err := OpenLocalDB(dbPath)
	if err != nil {
		t.Fatalf("OpenLocalDB failed: %v", err)
	}
	defer ls.Close()

	now := time.Now().UTC().Truncate(time.Second)
	lp := &domain.LocalProject{
		ID: "loc_1", Name: "Checkout Local", DirPath: "D:/Prototypes/checkout",
		ProjectSlug: "checkout", RemoteURL: "https://proto.example.com",
		EntryPath: "index.html", SourceType: domain.SourceSPAStatic,
		Watching: true, LastOpenedAt: &now,
	}
	if err := ls.UpsertLocalProject(ctx, lp); err != nil {
		t.Fatalf("UpsertLocalProject failed: %v", err)
	}
	got, err := ls.GetLocalProjectByDir(ctx, "D:/Prototypes/checkout")
	if err != nil || got.ID != "loc_1" || !got.Watching {
		t.Fatalf("GetLocalProjectByDir = (%+v, %v)", got, err)
	}

	if err := ls.AppendLocalPublishHistory(ctx, &domain.LocalPublishHistory{
		ID: "lph_1", LocalProjectID: "loc_1", RemoteURL: "https://proto.example.com",
		ProjectSlug: "checkout", VersionNum: 1, PreviewURL: "https://proto.example.com/s/checkout/",
		ManifestSHA256: strings.Repeat("c", 64), Status: "succeeded",
	}); err != nil {
		t.Fatalf("AppendLocalPublishHistory failed: %v", err)
	}
	hist, err := ls.ListLocalPublishHistory(ctx, "loc_1", 10)
	if err != nil || len(hist) != 1 || hist[0].VersionNum != 1 {
		t.Fatalf("ListLocalPublishHistory = (%+v, %v)", hist, err)
	}

	if err := ls.DeleteLocalProject(ctx, "loc_1"); err != nil {
		t.Fatalf("DeleteLocalProject failed: %v", err)
	}
	// History should cascade delete.
	hist, _ = ls.ListLocalPublishHistory(ctx, "loc_1", 10)
	if len(hist) != 0 {
		t.Errorf("expected publish history cascade deleted, got %d", len(hist))
	}
}
