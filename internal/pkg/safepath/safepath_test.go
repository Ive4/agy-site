package safepath

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/devsite/devsite/internal/domain"
)

func TestCleanRelPath(t *testing.T) {
	cases := map[string]string{
		"index.html":       "index.html",
		"./index.html":     "index.html",
		"./a/b/c.js":       "a/b/c.js",
		"assets/style.css": "assets/style.css",
	}
	for in, want := range cases {
		got, err := CleanRelPath(in)
		if err != nil || got != want {
			t.Errorf("CleanRelPath(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
	}

	bad := []string{"", "/", "/etc/passwd", "../secret", "a/../b", `a\b`, "C:/windows/win.ini", "c:foo", "bad\x00name"}
	for _, in := range bad {
		if _, err := CleanRelPath(in); !domain.IsCode(err, domain.ErrInvalidPath) {
			t.Errorf("CleanRelPath(%q) = %v, want ERR_INVALID_PATH", in, err)
		}
	}
}

func TestResolveUnderRootAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	sub := filepath.Join(root, "assets")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(sub, "app.js")
	if err := os.WriteFile(filePath, []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}

	resolved, err := ResolveUnderRoot(root, "assets/app.js")
	if err != nil {
		t.Fatalf("ResolveUnderRoot valid failed: %v", err)
	}
	if filepath.Base(resolved) != "app.js" {
		t.Errorf("unexpected resolved path: %s", resolved)
	}

	// Lexical traversal rejected.
	if _, err := ResolveUnderRoot(root, "../outside.txt"); !domain.IsCode(err, domain.ErrInvalidPath) {
		t.Errorf("expected ERR_INVALID_PATH on traversal, got %v", err)
	}

	// Deterministic symlink escape test using injected evalSymlinks (works on Windows without admin privileges).
	outsideSecret := filepath.Join(outside, "secret.txt")
	fakeEval := func(p string) (string, error) {
		if filepath.Clean(p) == filepath.Clean(filePath) {
			return outsideSecret, nil
		}
		return filepath.Clean(p), nil
	}
	if _, err := resolveUnderRoot(root, "assets/app.js", fakeEval); !domain.IsCode(err, domain.ErrSymlinkEscape) {
		t.Errorf("expected ERR_SYMLINK_ESCAPE, got %v", err)
	}

	// Also verify CheckSymlinkEscape detects path directly outside root.
	if err := CheckSymlinkEscape(root, outsideSecret); !domain.IsCode(err, domain.ErrSymlinkEscape) {
		t.Errorf("expected ERR_SYMLINK_ESCAPE for outside path, got %v", err)
	}
	// Valid path inside root passes.
	if err := CheckSymlinkEscape(root, filePath); err != nil {
		t.Errorf("CheckSymlinkEscape valid path failed: %v", err)
	}
}

func TestIsHardForbidden(t *testing.T) {
	forbidden := []string{
		".env",
		".env.local",
		".env.production",
		"sub/.env",
		"sub/.env.secret",
		".git/config",
		".git/HEAD",
		"nested/.git/objects/ab",
		".svn/entries",
		".hg/dirstate",
		"server.pem",
		"certs/private.key",
		"keystore.p12",
		"cert.pfx",
		"keys/id_rsa",
		"keys/id_rsa.pub",
		"id_ed25519",
		"id_ed25519_work",
		"credentials.json",
		"sub/credentials.json",
		".devsite.local.json",
		"local.db",
		"local.db-wal",
		"local.db-shm",
	}
	for _, p := range forbidden {
		if !IsHardForbidden(p) {
			t.Errorf("IsHardForbidden(%q) = false, want true", p)
		}
	}

	allowed := []string{
		"index.html",
		".env.example",
		"sub/.env.example",
		".devsite.json",
		"assets/app.js",
		"styles/main.css",
		"data/document.js",
	}
	for _, p := range allowed {
		if IsHardForbidden(p) {
			t.Errorf("IsHardForbidden(%q) = true, want false", p)
		}
	}
}

func TestDefaultJunkAndGlob(t *testing.T) {
	if !IsDefaultJunk(".DS_Store") || !IsDefaultJunk("__MACOSX/foo/._index.html") || !IsDefaultJunk("sub/Thumbs.db") {
		t.Errorf("expected default junk to match")
	}
	if IsDefaultJunk("index.html") {
		t.Errorf("index.html should not be junk")
	}

	ok, err := MatchGlob("node_modules/**", "node_modules/pkg/index.js")
	if err != nil || !ok {
		t.Errorf("MatchGlob node_modules = (%v, %v)", ok, err)
	}
	if len(DefaultIgnorePatterns()) == 0 {
		t.Errorf("DefaultIgnorePatterns should not be empty")
	}
}
