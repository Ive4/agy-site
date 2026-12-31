package mcpserver

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDiscoverLocalPrototypes(t *testing.T) {
	ws := t.TempDir()

	// 1. Directory prototype with index.html and HTML <title>
	dirProto := filepath.Join(ws, "checkout-v2")
	if err := os.MkdirAll(filepath.Join(dirProto, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	dirEntry := filepath.Join(dirProto, "index.html")
	if err := os.WriteFile(dirEntry, []byte("<!doctype html><head><title>结账页改版</title></head><body>Hi</body>"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Sub-HTML inside directory prototype must NOT be discovered separately.
	if err := os.WriteFile(filepath.Join(dirProto, "assets", "nested.html"), []byte("<title>Nested</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(dirEntry, oldTime, oldTime)
	_ = os.Chtimes(filepath.Join(dirProto, "assets", "nested.html"), oldTime, oldTime)

	// 2. Standalone HTML prototype (most recently edited)
	standaloneDir := filepath.Join(ws, "docs", "prototypes")
	if err := os.MkdirAll(standaloneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	singleFile := filepath.Join(standaloneDir, "demo.html")
	if err := os.WriteFile(singleFile, []byte("<!doctype html><title>会员中心引导</title><h1>Hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	newTime := time.Now().Add(-5 * time.Minute)
	_ = os.Chtimes(singleFile, newTime, newTime)

	// 3. Ignored directories and forbidden files must never appear.
	for _, skip := range []string{"node_modules/pkg", ".git/hooks", "internal/web", ".worktrees/wt"} {
		d := filepath.Join(ws, filepath.FromSlash(skip))
		_ = os.MkdirAll(d, 0o755)
		_ = os.WriteFile(filepath.Join(d, "index.html"), []byte("<title>ShouldSkip</title>"), 0o644)
	}
	_ = os.WriteFile(filepath.Join(ws, ".env.html"), []byte("<title>Forbidden</title>"), 0o644)

	list := DiscoverLocalPrototypes([]string{ws})
	if len(list) != 2 {
		t.Fatalf("expected 2 discovered prototypes, got %d: %+v", len(list), list)
	}
	if list[0].Title != "会员中心引导" || !list[0].SingleFile {
		t.Fatalf("expected most recently modified standalone prototype first, got %+v", list[0])
	}
	if list[1].Title != "结账页改版" || list[1].SingleFile {
		t.Fatalf("expected directory prototype second, got %+v", list[1])
	}
	if list[0].ID == list[1].ID {
		t.Fatalf("prototype IDs must be distinct")
	}
	if list[0].ContentHash == "" || list[1].ContentHash == "" {
		t.Fatalf("content hashes must be populated")
	}
}
