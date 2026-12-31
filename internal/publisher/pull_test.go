package publisher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devsite/devsite/internal/analyzer"
	"github.com/devsite/devsite/internal/domain"
)

func TestParseDevSiteURL(t *testing.T) {
	cases := []struct {
		in      string
		remote  string
		slug    string
		ver     int
		isURL   bool
	}{
		{"https://proto.example.com/s/k8m2x9q4", "https://proto.example.com", "k8m2x9q4", 0, true},
		{"https://proto.example.com/s/k8m2x9q4/", "https://proto.example.com", "k8m2x9q4", 0, true},
		{"https://proto.example.com/s/k8m2x9q4/v/2/", "https://proto.example.com", "k8m2x9q4", 2, true},
		{"http://127.0.0.1:8080/s/checkout-v1/v/5/pages/pay.html", "http://127.0.0.1:8080", "checkout-v1", 5, true},
		{"https://proto.example.com/raw/abc12345/v/3/index.html", "https://proto.example.com", "abc12345", 3, true},
		{"https://proto.example.com/admin/projects/my-proj", "https://proto.example.com", "my-proj", 0, true},
		{"k8m2x9q4", "", "k8m2x9q4", 0, false},
		{"  my-slug/ ", "", "my-slug", 0, false},
	}
	for _, tc := range cases {
		r, s, v, ok := ParseDevSiteURL(tc.in)
		if r != tc.remote || s != tc.slug || v != tc.ver || ok != tc.isURL {
			t.Errorf("ParseDevSiteURL(%q) = (%q, %q, %d, %v), want (%q, %q, %d, %v)",
				tc.in, r, s, v, ok, tc.remote, tc.slug, tc.ver, tc.isURL)
		}
	}
}

func shaHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestPullVersion_AndTraversalProtection(t *testing.T) {
	indexHTML := []byte("<!doctype html><html><body><h1>Pulled OK</h1></body></html>")
	cssBytes := []byte("body { color: #111; }")
	indexHash := shaHex(indexHTML)
	cssHash := shaHex(cssBytes)

	manifestFiles := []domain.VersionFile{
		{RelPath: "index.html", SHA256: indexHash, SizeBytes: int64(len(indexHTML)), ContentType: "text/html"},
		{RelPath: "assets/app.css", SHA256: cssHash, SizeBytes: int64(len(cssBytes)), ContentType: "text/css"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo-pull":
			_ = json.NewEncoder(w).Encode(ProjectDetail{
				ProjectItem: ProjectItem{ID: "p1", Slug: "demo-pull", Name: "Demo", ActiveVersionNum: 2, AccessMode: domain.AccessPublic},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo-pull/versions/2/files":
			_ = json.NewEncoder(w).Encode(ListVersionFilesResponse{
				VersionID: "v2", VersionNum: 2, EntryPath: "index.html", Files: manifestFiles,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/blobs/"+indexHash:
			_, _ = w.Write(indexHTML)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/blobs/"+cssHash:
			_, _ = w.Write(cssBytes)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/demo-pull/spec-brief":
			if r.URL.Query().Get("format") == "markdown" {
				w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
				_, _ = w.Write([]byte("# Spec Brief\n\n## Rule 1\nVerify checkout.\n"))
				return
			}
			_ = json.NewEncoder(w).Encode(analyzer.SpecBrief{ProjectSlug: "demo-pull", VersionNum: 2, Markdown: "# Spec Brief"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "dsk_test")
	outDir := filepath.Join(t.TempDir(), "ref")
	res, err := PullVersion(context.Background(), client, "demo-pull", 0, outDir)
	if err != nil {
		t.Fatalf("PullVersion failed: %v", err)
	}
	if res.VersionNum != 2 || res.FilesWritten != 2 || res.SpecFile == "" {
		t.Fatalf("unexpected PullResult: %+v", res)
	}
	gotHTML, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	if err != nil || string(gotHTML) != string(indexHTML) {
		t.Fatalf("index.html mismatch: err=%v got=%q", err, string(gotHTML))
	}
	gotCSS, err := os.ReadFile(filepath.Join(outDir, "assets", "app.css"))
	if err != nil || string(gotCSS) != string(cssBytes) {
		t.Fatalf("assets/app.css mismatch: err=%v got=%q", err, string(gotCSS))
	}
	gotSpec, err := os.ReadFile(res.SpecFile)
	if err != nil || !strings.Contains(string(gotSpec), "Verify checkout.") {
		t.Fatalf("SPECS.md mismatch: err=%v got=%q", err, string(gotSpec))
	}

	// Path traversal in manifest MUST be rejected before writing anything.
	manifestFiles = []domain.VersionFile{
		{RelPath: "../escape.txt", SHA256: indexHash, SizeBytes: int64(len(indexHTML))},
	}
	badOut := filepath.Join(t.TempDir(), "bad")
	if _, err := PullVersion(context.Background(), client, "demo-pull", 2, badOut); err == nil {
		t.Fatalf("expected path traversal manifest entry to be rejected")
	}

	// Hard-forbidden file should be skipped with a warning.
	manifestFiles = []domain.VersionFile{
		{RelPath: ".env", SHA256: indexHash, SizeBytes: int64(len(indexHTML))},
		{RelPath: "index.html", SHA256: indexHash, SizeBytes: int64(len(indexHTML))},
	}
	warnOut := filepath.Join(t.TempDir(), "warn")
	warnRes, err := PullVersion(context.Background(), client, "demo-pull", 2, warnOut)
	if err != nil {
		t.Fatalf("PullVersion with forbidden file failed: %v", err)
	}
	if warnRes.FilesWritten != 1 || len(warnRes.Warnings) == 0 {
		t.Fatalf("expected .env skipped with warning, got %+v", warnRes)
	}
	if _, err := os.Stat(filepath.Join(warnOut, ".env")); !os.IsNotExist(err) {
		t.Fatalf(".env must not be written")
	}
}

func TestV2ClientEndpoints(t *testing.T) {
	var seenQueries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenQueries = append(seenQueries, r.Method+" "+r.URL.RequestURI())
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects":
			_ = json.NewEncoder(w).Encode(ListProjectsResponse{
				Items:   []ProjectItem{{Slug: "p1", Folder: "payments", DemandStatus: domain.DemandApproved}},
				Total:   1,
				Folders: []string{"payments"},
				Tags:    []string{"q4"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/p1/pages":
			_ = json.NewEncoder(w).Encode(PagesResponse{ProjectSlug: "p1", VersionNum: 3, DemandStatus: domain.DemandApproved})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/projects/p1/pages/spec":
			_ = json.NewEncoder(w).Encode(domain.PageSpec{ID: "ps1", PagePath: "index.html", Title: "Home", SpecMarkdown: "# PRD"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/p1/page-inspect":
			_ = json.NewEncoder(w).Encode(analyzer.PageInspection{RelPath: "index.html", Title: "Home"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/p1/file":
			_ = json.NewEncoder(w).Encode(FileContentResponse{RelPath: "index.html", Content: "<h1>hi</h1>"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/p1/diff":
			_ = json.NewEncoder(w).Encode(analyzer.VersionDiff{FromVersionNum: 1, ToVersionNum: 2})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects/p1/comments":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(CommentItem{Comment: domain.Comment{ID: "c1", Kind: domain.CommentKindSpec, PinNumber: 1, Body: "rule"}, VersionNum: 2})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/projects/p1/comments/c1":
			_ = json.NewEncoder(w).Encode(CommentItem{Comment: domain.Comment{ID: "c1", Resolved: true}})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/projects/p1":
			_ = json.NewEncoder(w).Encode(ProjectItem{Slug: "p1", DemandStatus: domain.DemandReview})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "dsk_test")
	ctx := context.Background()

	lp, err := c.ListProjectsFiltered(ctx, ListProjectsFilter{Query: "pay", Folder: "payments", Tag: "q4", Status: "approved"})
	if err != nil || len(lp.Folders) != 1 || lp.Items[0].DemandStatus != domain.DemandApproved {
		t.Fatalf("ListProjectsFiltered failed: %v %+v", err, lp)
	}
	if _, err := c.GetPages(ctx, "p1", 3); err != nil {
		t.Fatalf("GetPages failed: %v", err)
	}
	if ps, err := c.UpsertPageSpec(ctx, "p1", UpsertPageSpecRequest{PagePath: "index.html", Title: "Home", SpecMarkdown: "# PRD"}); err != nil || ps.ID != "ps1" {
		t.Fatalf("UpsertPageSpec failed: %v %+v", err, ps)
	}
	if _, err := c.InspectPage(ctx, "p1", "index.html", 3, true); err != nil {
		t.Fatalf("InspectPage failed: %v", err)
	}
	if fc, err := c.GetFileContent(ctx, "p1", "index.html", 3); err != nil || fc.Content != "<h1>hi</h1>" {
		t.Fatalf("GetFileContent failed: %v %+v", err, fc)
	}
	if d, err := c.DiffVersions(ctx, "p1", 1, 2); err != nil || d.ToVersionNum != 2 {
		t.Fatalf("DiffVersions failed: %v %+v", err, d)
	}
	if cm, err := c.CreateComment(ctx, "p1", CreateCommentRequest{PagePath: "index.html", AuthorName: "AI", Body: "rule", Kind: domain.CommentKindSpec}); err != nil || cm.PinNumber != 1 {
		t.Fatalf("CreateComment failed: %v %+v", err, cm)
	}
	res := true
	if cm, err := c.UpdateCommentFields(ctx, "p1", "c1", UpdateCommentRequest{Resolved: &res}); err != nil || !cm.Resolved {
		t.Fatalf("UpdateCommentFields failed: %v %+v", err, cm)
	}
	ds := domain.DemandReview
	if pr, err := c.UpdateProjectMeta(ctx, "p1", UpdateProjectRequest{DemandStatus: &ds}); err != nil || pr.DemandStatus != domain.DemandReview {
		t.Fatalf("UpdateProjectMeta failed: %v %+v", err, pr)
	}
}
