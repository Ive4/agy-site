package analyzer

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

func TestBuildSiteMapAndInspectPage(t *testing.T) {
	ctx := context.Background()

	indexHTML := `<!doctype html>
<html>
<head>
  <title>Checkout &amp; Pay</title>
  <style>
    :root { --brand-primary: #2563eb; --radius-md: 8px; }
    body { font-family: Inter, sans-serif; color: #111827; background: rgb(255, 255, 255); }
  </style>
</head>
<body>
  <!-- hidden comment -->
  <h1>Checkout Flow</h1>
  <h2>Order Summary</h2>
  <a href="/pages/address.html">Edit Address</a>
  <form>
    <label for="email">Email Address</label>
    <input id="email" type="email" name="email" placeholder="you@example.com" required>
    <input type="hidden" name="csrf" value="abc">
    <button type="submit">Pay Now</button>
  </form>
  <script>console.log("ignore me in text summary");</script>
</body>
</html>`

	addressHTML := `<html><head><title>Shipping Address</title></head><body><h1>Address</h1></body></html>`
	stylesCSS := `/* comment */ :root { --brand-primary: #2563eb; --surface: #f8fafc; } .btn { background: #2563eb; }`
	readmeMD := "# Checkout Prototype\n\nPrimary purchase flow."

	blobs := map[string][]byte{
		"sha-index":   []byte(indexHTML),
		"sha-address": []byte(addressHTML),
		"sha-css":     []byte(stylesCSS),
		"sha-md":      []byte(readmeMD),
	}
	readBlob := func(_ context.Context, sha string) ([]byte, error) {
		return blobs[sha], nil
	}

	files := []domain.VersionFile{
		{RelPath: "index.html", SHA256: "sha-index", SizeBytes: int64(len(indexHTML)), ContentType: "text/html"},
		{RelPath: "pages/address.html", SHA256: "sha-address", SizeBytes: int64(len(addressHTML)), ContentType: "text/html"},
		{RelPath: "assets/styles.css", SHA256: "sha-css", SizeBytes: int64(len(stylesCSS)), ContentType: "text/css"},
		{RelPath: "README.md", SHA256: "sha-md", SizeBytes: int64(len(readmeMD)), ContentType: "text/markdown"},
		{RelPath: "assets/logo.svg", SHA256: "sha-logo", SizeBytes: 256, ContentType: "image/svg+xml"},
	}

	specs := []domain.PageSpec{
		{ID: "ps_1", PagePath: "pages/address.html", Title: "Address Spec", SpecMarkdown: "Validate postal code."},
	}

	sm, err := BuildSiteMap(ctx, files, readBlob, "index.html", specs)
	if err != nil {
		t.Fatalf("BuildSiteMap failed: %v", err)
	}
	if len(sm.Pages) != 2 {
		t.Fatalf("len(Pages) = %d, want 2", len(sm.Pages))
	}
	if !sm.Pages[0].IsEntry || sm.Pages[0].Title != "Checkout & Pay" || sm.Pages[0].H1 != "Checkout Flow" {
		t.Fatalf("unexpected entry page: %+v", sm.Pages[0])
	}
	if sm.Pages[1].Group != "pages" || sm.Pages[1].PageSpec == nil || sm.Pages[1].PageSpec.Title != "Address Spec" {
		t.Fatalf("unexpected sub page: %+v", sm.Pages[1])
	}
	if len(sm.Docs) != 1 || sm.Docs[0].Title != "Checkout Prototype" {
		t.Fatalf("unexpected docs: %+v", sm.Docs)
	}
	if len(sm.Assets) != 1 || sm.Assets[0].RelPath != "assets/logo.svg" {
		t.Fatalf("unexpected assets: %+v", sm.Assets)
	}
	if len(sm.DesignTokens.Variables) < 2 || len(sm.DesignTokens.Colors) == 0 || len(sm.DesignTokens.Fonts) == 0 {
		t.Fatalf("expected design tokens extracted, got %+v", sm.DesignTokens)
	}

	insp, err := InspectPage(ctx, "index.html", []byte(indexHTML), [][]byte{[]byte(stylesCSS)})
	if err != nil {
		t.Fatalf("InspectPage failed: %v", err)
	}
	if insp.Title != "Checkout & Pay" {
		t.Errorf("Title = %q", insp.Title)
	}
	if len(insp.Headings) != 2 || insp.Headings[0].Level != 1 || insp.Headings[1].Level != 2 {
		t.Errorf("Headings = %+v", insp.Headings)
	}
	if len(insp.Links) != 1 || insp.Links[0].Href != "/pages/address.html" {
		t.Errorf("Links = %+v", insp.Links)
	}
	if len(insp.Forms) != 1 || insp.Forms[0].Label != "Email Address" || !insp.Forms[0].Required {
		t.Errorf("Forms = %+v", insp.Forms)
	}
	if len(insp.Buttons) != 1 || insp.Buttons[0] != "Pay Now" {
		t.Errorf("Buttons = %+v", insp.Buttons)
	}
	if strings.Contains(insp.TextSummary, "ignore me") {
		t.Errorf("script content leaked into TextSummary: %q", insp.TextSummary)
	}
}

func TestDiffVersions(t *testing.T) {
	ctx := context.Background()
	v1 := domain.Version{ID: "v1", VersionNum: 1}
	v2 := domain.Version{ID: "v2", VersionNum: 2}

	oldHTML := "line1\nline2\nold line\nline4\n"
	newHTML := "line1\nline2\nnew line\nline4\nline5\n"
	blobs := map[string][]byte{
		"old": []byte(oldHTML),
		"new": []byte(newHTML),
	}
	readBlob := func(_ context.Context, sha string) ([]byte, error) {
		return blobs[sha], nil
	}

	fromFiles := []domain.VersionFile{
		{RelPath: "index.html", SHA256: "old", SizeBytes: int64(len(oldHTML))},
		{RelPath: "old.html", SHA256: "old", SizeBytes: 10},
		{RelPath: "same.css", SHA256: "same", SizeBytes: 5},
	}
	toFiles := []domain.VersionFile{
		{RelPath: "index.html", SHA256: "new", SizeBytes: int64(len(newHTML))},
		{RelPath: "added.html", SHA256: "new", SizeBytes: 10},
		{RelPath: "same.css", SHA256: "same", SizeBytes: 5},
	}

	fromComments := []domain.Comment{
		{ID: "c1", Kind: domain.CommentKindSpec, Resolved: false},
		{ID: "c2", Kind: domain.CommentKindReview, Resolved: false},
	}
	toComments := []domain.Comment{
		{ID: "c1", Kind: domain.CommentKindSpec, Resolved: true},
		{ID: "c3", Kind: domain.CommentKindSpec, Resolved: false},
	}

	diff, err := DiffVersions(ctx, v1, v2, fromFiles, toFiles, readBlob, fromComments, toComments)
	if err != nil {
		t.Fatalf("DiffVersions failed: %v", err)
	}
	if diff.Summary.Added != 1 || diff.Summary.Modified != 1 || diff.Summary.Removed != 1 || diff.Summary.Unchanged != 1 {
		t.Fatalf("unexpected summary: %+v", diff.Summary)
	}
	var modEntry FileDiffEntry
	for _, f := range diff.Files {
		if f.RelPath == "index.html" {
			modEntry = f
		}
	}
	if !strings.Contains(modEntry.UnifiedDiff, "-old line") || !strings.Contains(modEntry.UnifiedDiff, "+new line") {
		t.Fatalf("unexpected unified diff:\n%s", modEntry.UnifiedDiff)
	}
	if diff.Comments.AddedSpecs != 1 || diff.Comments.ResolvedSpecs != 1 || diff.Comments.RemovedReviews != 1 {
		t.Fatalf("unexpected comment diff summary: %+v", diff.Comments)
	}
}

func TestCompileSpecBrief(t *testing.T) {
	now := time.Now().UTC()
	parentID := "s1"
	project := domain.Project{
		Slug: "checkout", Name: "Checkout Demo", Folder: "Commerce",
		Tags: []string{"web", "p0"}, DemandStatus: domain.DemandApproved,
		SpecMarkdown: "Goal: reduce drop-off at payment step.",
	}
	ver := &domain.Version{VersionNum: 3, Label: "v3-final"}
	sm := &SiteMap{
		EntryPath: "index.html",
		Pages: []PageEntry{
			{RelPath: "index.html", Title: "Checkout", Group: "root", IsEntry: true},
		},
		DesignTokens: DesignTokens{
			Variables: []CSSVar{{Name: "--primary", Value: "#2563eb"}},
			Colors:    []string{"#2563eb"},
			Fonts:     []string{"Inter"},
		},
	}
	docs := map[string]string{
		"README.md": "Shipped overview doc.",
		"NOTES.md":  "Standalone notes.",
	}
	pageSpecs := []domain.PageSpec{
		{PagePath: "index.html", Title: "Checkout", SpecMarkdown: "Online rule: lock button while submitting."},
	}
	comments := []domain.Comment{
		{
			ID: "s1", PagePath: "index.html", Kind: domain.CommentKindSpec,
			Category: domain.CommentCategoryBusinessRule, AuthorName: "Alice", AuthorRole: domain.AuthorRolePM,
			Body: "Apply promo before tax.", AnchorLabel: "Promo Box", Persistent: true, PinNumber: 1, CreatedAt: now,
		},
		{
			ID: "r1", PagePath: "index.html", Kind: domain.CommentKindReview, ParentID: &parentID,
			AuthorName: "Bob", AuthorRole: domain.AuthorRoleDev, Body: "Confirmed with billing API.", CreatedAt: now.Add(time.Minute),
		},
	}

	brief := CompileSpecBrief(project, ver, sm, docs, pageSpecs, comments)
	if brief.TotalSpecs != 1 || brief.TotalReviews != 0 {
		t.Fatalf("unexpected counts: specs=%d reviews=%d", brief.TotalSpecs, brief.TotalReviews)
	}
	for _, want := range []string{
		"# Checkout Demo — Specification Brief",
		"Demand Status**: `approved`",
		"Goal: reduce drop-off at payment step.",
		"Shipped overview doc.",
		"Online rule: lock button while submitting.",
		"#1 [business_rule] @Promo Box [persistent]",
		"Reply (Bob, dev): Confirmed with billing API.",
		"Standalone notes.",
		"`--primary`: `#2563eb`",
	} {
		if !strings.Contains(brief.Markdown, want) {
			t.Errorf("Markdown missing %q:\n%s", want, brief.Markdown)
		}
	}

	// Verify PageSpec with page_path="/" attaches to entry page.
	rootBrief := CompileSpecBrief(project, ver, sm, nil, []domain.PageSpec{
		{PagePath: "/", Title: "Root Entry Spec", SpecMarkdown: "Root slash spec body."},
	}, nil)
	if len(rootBrief.Pages) == 0 || rootBrief.Pages[0].OnlineSpec != "Root slash spec body." {
		t.Fatalf("expected page_path='/' spec attached to entry page, got %+v", rootBrief.Pages)
	}
}

func TestInspectPageUTF8SnippetNotSplit(t *testing.T) {
	ctx := context.Background()
	content := "<html><head><title>中文标题</title></head><body><p>" + strings.Repeat("需求说明", 3000) + "</p></body></html>"
	insp, err := InspectPage(ctx, "zh.html", []byte(content), nil)
	if err != nil {
		t.Fatalf("InspectPage failed: %v", err)
	}
	if !strings.Contains(insp.SourceSnippet, "中文标题") {
		t.Fatalf("expected title in snippet")
	}
	for i, r := range insp.SourceSnippet {
		if r == '\uFFFD' {
			t.Fatalf("invalid UTF-8 replacement rune at byte %d in SourceSnippet", i)
		}
	}
}
