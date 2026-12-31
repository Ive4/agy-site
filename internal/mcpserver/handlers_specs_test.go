package mcpserver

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
	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/publisher"
)

func TestWave2SpecToolsAndDualModeApp(t *testing.T) {
	htmlBytes := []byte("<!doctype html><html><head><title>Checkout</title></head><body><h1>Pay</h1><button>Submit</button></body></html>")
	sum := sha256.Sum256(htmlBytes)
	htmlHash := hex.EncodeToString(sum[:])

	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects":
			_ = json.NewEncoder(w).Encode(publisher.ListProjectsResponse{
				Items: []publisher.ProjectItem{
					{
						Slug:             "k8m2x9q4",
						Name:             "Checkout Flow",
						Folder:           "payments",
						Tags:             []string{"v2"},
						DemandStatus:     domain.DemandApproved,
						SpecMarkdown:     "# Project PRD\nAllow coupon.",
						ActiveVersionNum: 2,
						AccessMode:       domain.AccessPublic,
					},
				},
				Total:   1,
				Folders: []string{"payments"},
				Tags:    []string{"v2"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4":
			_ = json.NewEncoder(w).Encode(publisher.ProjectDetail{
				ProjectItem: publisher.ProjectItem{
					Slug: "k8m2x9q4", Name: "Checkout Flow", Folder: "payments",
					DemandStatus: domain.DemandApproved, ActiveVersionNum: 2, AccessMode: domain.AccessPublic,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4/versions":
			_ = json.NewEncoder(w).Encode(publisher.ListVersionsResponse{
				Items: []publisher.VersionItem{{Version: domain.Version{VersionNum: 2, EntryPath: "index.html"}, IsActive: true}},
				Total: 1,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4/shares":
			_ = json.NewEncoder(w).Encode(publisher.ListSharesResponse{Items: []publisher.ShareItem{}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4/versions/2/files":
			_ = json.NewEncoder(w).Encode(publisher.ListVersionFilesResponse{
				VersionID: "v2", VersionNum: 2, EntryPath: "index.html",
				Files: []domain.VersionFile{{RelPath: "index.html", SHA256: htmlHash, SizeBytes: int64(len(htmlBytes)), ContentType: "text/html"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/blobs/"+htmlHash:
			_, _ = w.Write(htmlBytes)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4/spec-brief":
			if r.URL.Query().Get("format") == "markdown" {
				w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
				_, _ = w.Write([]byte("# Checkout Flow\n\n- SPEC #1: Support promo codes\n"))
				return
			}
			_ = json.NewEncoder(w).Encode(analyzer.SpecBrief{
				ProjectSlug:  "k8m2x9q4",
				ProjectName:  "Checkout Flow",
				DemandStatus: "approved",
				Folder:       "payments",
				Tags:         []string{"v2"},
				VersionNum:   2,
				ProjectPRD:   "Allow coupon.",
				TotalSpecs:   1,
				TotalReviews: 1,
				Pages: []analyzer.SpecBriefPage{
					{
						PagePath:   "index.html",
						Title:      "Checkout",
						OnlineSpec: "Validate card number.",
						SpecPins:   []domain.Comment{{PinNumber: 1, AnchorLabel: "PayBtn", Category: domain.CommentCategoryBusinessRule, Body: "Disable double submit"}},
						ReviewThreads: []domain.Comment{{AuthorName: "Dev A", Resolved: false, Body: "Max coupon count?"}},
					},
				},
				Markdown: "# Checkout Flow\n\n- SPEC #1: Support promo codes\n",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4/pages":
			_ = json.NewEncoder(w).Encode(publisher.PagesResponse{
				ProjectSlug: "k8m2x9q4", VersionNum: 2, DemandStatus: domain.DemandApproved,
				SiteMap: analyzer.SiteMap{EntryPath: "index.html", Pages: []analyzer.PageEntry{{RelPath: "index.html", Title: "Checkout"}}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4/page-inspect":
			_ = json.NewEncoder(w).Encode(analyzer.PageInspection{
				RelPath: "index.html", Title: "Checkout", Buttons: []string{"Submit"},
				Headings: []analyzer.Heading{{Level: 1, Text: "Pay"}}, TextSummary: "Pay Submit",
				SourceSize: len(htmlBytes), SourceSnippet: string(htmlBytes),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4/diff":
			_ = json.NewEncoder(w).Encode(analyzer.VersionDiff{
				FromVersionNum: 1, ToVersionNum: 2,
				Summary:  analyzer.DiffSummary{Modified: 1},
				Files:    []analyzer.FileDiffEntry{{RelPath: "index.html", Status: "modified", Role: "page", UnifiedDiff: "@@ -1 +1 @@\n-old\n+new"}},
				Comments: analyzer.CommentDiffSummary{AddedSpecs: 1},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/projects/k8m2x9q4/comments":
			_ = json.NewEncoder(w).Encode(publisher.ListCommentsResponse{
				Total: 1,
				Items: []publisher.CommentItem{
					{
						Comment: domain.Comment{
							ID: "c1", PagePath: "index.html", AuthorName: "PM", AuthorRole: domain.AuthorRolePM,
							Kind: domain.CommentKindSpec, Category: domain.CommentCategoryAPI,
							AnchorLabel: "PayBtn", Persistent: true, PinNumber: 1, Body: "POST /api/pay",
						},
						VersionNum: 2,
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/projects/k8m2x9q4/comments":
			var req publisher.CreateCommentRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(publisher.CommentItem{
				Comment: domain.Comment{
					ID: "c2", PagePath: req.PagePath, AuthorName: req.AuthorName, AuthorRole: req.AuthorRole,
					Kind: req.Kind, Category: req.Category, ParentID: req.ParentID, Body: req.Body, PinNumber: 2,
				},
				VersionNum: 2,
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/projects/k8m2x9q4/comments/c1":
			_ = json.NewEncoder(w).Encode(publisher.CommentItem{
				Comment: domain.Comment{ID: "c1", Resolved: true, Body: "updated"},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/projects/k8m2x9q4/pages/spec":
			var req publisher.UpsertPageSpecRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(domain.PageSpec{ID: "ps1", PagePath: req.PagePath, Title: req.Title, SpecMarkdown: req.SpecMarkdown})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/projects/k8m2x9q4":
			var req publisher.UpdateProjectRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			ds := domain.DemandApproved
			if req.DemandStatus != nil {
				ds = *req.DemandStatus
			}
			_ = json.NewEncoder(w).Encode(publisher.ProjectItem{Slug: "k8m2x9q4", DemandStatus: ds})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	devsiteDir := t.TempDir()
	wsDir := t.TempDir() // empty workspace -> defaultMode should be "dev" when connected
	dataDir := t.TempDir()

	cf := &config.CredentialsFile{Remotes: map[string]config.RemoteCredential{}}
	cf.SetRemote("default", mockSrv.URL, "dsk_mock_token", true)
	if err := config.SaveCredentials(devsiteDir, cf); err != nil {
		t.Fatal(err)
	}

	srv, err := New(Options{
		DevSiteDir:   devsiteDir,
		WorkspaceDir: wsDir,
		DataDir:      dataDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	if len(srv.tools) != 16 {
		t.Fatalf("expected 16 MCP tools, got %d", len(srv.tools))
	}

	ctx := context.Background()
	call := func(name string, args map[string]any) *CallToolResult {
		t.Helper()
		b, _ := json.Marshal(args)
		res, rpcErr := srv.handleToolsCall(ctx, mustMarshal(t, CallToolParams{Name: name, Arguments: b}))
		if rpcErr != nil {
			t.Fatalf("tool %s rpcErr: %+v", name, rpcErr)
		}
		return res
	}

	// 1. devsite_list with filters
	rList := call("devsite_list", map[string]any{"folder": "payments", "status": "approved"})
	if rList.IsError {
		t.Fatalf("devsite_list error: %+v", rList)
	}

	// 2. devsite_list_comments with kind/includeInherited
	rCmts := call("devsite_list_comments", map[string]any{"projectSlug": "k8m2x9q4", "kind": "spec", "status": "all", "includeInherited": true})
	if rCmts.IsError {
		t.Fatalf("devsite_list_comments error: %+v", rCmts)
	}

	// 3. devsite_get_spec (via pasted URL!)
	rSpec := call("devsite_get_spec", map[string]any{"url": mockSrv.URL + "/s/k8m2x9q4/v/2/", "format": "summary"})
	if rSpec.IsError || !strings.Contains(rSpec.Content[0].Text, "Disable double submit") {
		t.Fatalf("devsite_get_spec summary failed: %+v", rSpec)
	}
	rSpecMD := call("devsite_get_spec", map[string]any{"url": mockSrv.URL + "/s/k8m2x9q4/v/2/", "format": "markdown"})
	if rSpecMD.IsError || !strings.Contains(rSpecMD.Content[0].Text, "Support promo codes") {
		t.Fatalf("devsite_get_spec markdown failed: %+v", rSpecMD)
	}

	// 4. devsite_read_page
	rPage := call("devsite_read_page", map[string]any{"projectSlug": "k8m2x9q4", "pagePath": "index.html", "includeSource": true})
	if rPage.IsError || !strings.Contains(rPage.Content[0].Text, "Submit") {
		t.Fatalf("devsite_read_page failed: %+v", rPage)
	}

	// 5. devsite_diff_versions
	rDiff := call("devsite_diff_versions", map[string]any{"url": mockSrv.URL + "/s/k8m2x9q4/v/2/", "fromVersion": 1})
	if rDiff.IsError || !strings.Contains(rDiff.Content[0].Text, "index.html") {
		t.Fatalf("devsite_diff_versions failed: %+v", rDiff)
	}

	// 6. devsite_pull (defaults to <workspace>/.devsite-ref/<slug>)
	rPull := call("devsite_pull", map[string]any{"url": mockSrv.URL + "/s/k8m2x9q4/v/2/"})
	if rPull.IsError {
		t.Fatalf("devsite_pull failed: %+v", rPull)
	}
	expectedDir := filepath.Join(wsDir, ".devsite-ref", "k8m2x9q4")
	if _, err := os.Stat(filepath.Join(expectedDir, "index.html")); err != nil {
		t.Fatalf("pulled index.html missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(expectedDir, "SPECS.md")); err != nil {
		t.Fatalf("pulled SPECS.md missing: %v", err)
	}

	// 7. devsite_annotate (all 5 actions)
	for _, args := range []map[string]any{
		{"projectSlug": "k8m2x9q4", "action": "create", "kind": "spec", "category": "api", "anchorLabel": "Pay", "body": "Idempotency key required"},
		{"projectSlug": "k8m2x9q4", "action": "reply", "parentId": "c1", "body": "Confirmed"},
		{"projectSlug": "k8m2x9q4", "action": "update", "commentId": "c1", "resolved": true, "body": "updated"},
		{"projectSlug": "k8m2x9q4", "action": "upsert_page_spec", "pagePath": "index.html", "title": "Checkout", "specMarkdown": "# Updated PRD"},
		{"projectSlug": "k8m2x9q4", "action": "set_status", "demandStatus": "review"},
	} {
		r := call("devsite_annotate", args)
		if r.IsError {
			t.Fatalf("devsite_annotate(%v) failed: %+v", args["action"], r)
		}
	}

	// 8. Dual-mode devsite_app_state (bootstrap defaultMode=dev, remote_projects, remote_detail, remote_diff)
	rBoot := call("devsite_app_state", map[string]any{"section": "bootstrap"})
	bootMap := rBoot.StructuredContent.(map[string]any)
	if bootMap["defaultMode"] != "dev" {
		t.Fatalf("expected defaultMode=dev for empty workspace + connected, got %v", bootMap["defaultMode"])
	}
	if _, ok := bootMap["remoteProjects"]; !ok {
		t.Fatalf("bootstrap missing remoteProjects")
	}

	for _, sec := range []string{"remote_projects", "remote_detail", "remote_diff"} {
		r := call("devsite_app_state", map[string]any{"section": sec, "projectSlug": "k8m2x9q4", "fromVersion": 1, "toVersion": 2})
		if r.IsError {
			t.Fatalf("devsite_app_state(%s) failed: %+v", sec, r)
		}
	}

	// 9. New devsite_app_action handlers
	for _, tc := range []struct {
		action  string
		payload map[string]any
	}{
		{"select_remote_project", map[string]any{"projectSlug": "k8m2x9q4", "version": 2}},
		{"create_annotation", map[string]any{"projectSlug": "k8m2x9q4", "kind": "review", "body": "Check mobile"}},
		{"reply_comment", map[string]any{"projectSlug": "k8m2x9q4", "parentId": "c1", "body": "Done"}},
		{"update_demand_status", map[string]any{"projectSlug": "k8m2x9q4", "demandStatus": "approved"}},
		{"upsert_page_spec", map[string]any{"projectSlug": "k8m2x9q4", "pagePath": "index.html", "specMarkdown": "# Spec"}},
		{"pull_project", map[string]any{"projectSlug": "k8m2x9q4", "version": 2, "outDir": filepath.Join(t.TempDir(), "app-pull")}},
		{"diff_versions", map[string]any{"projectSlug": "k8m2x9q4", "fromVersion": 1, "toVersion": 2}},
	} {
		r := call("devsite_app_action", map[string]any{"action": tc.action, "payload": tc.payload})
		if r.IsError {
			t.Fatalf("devsite_app_action(%s) failed: %+v", tc.action, r)
		}
	}
}

func mustMarshal(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
