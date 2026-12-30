package safepath

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/devsite/devsite/internal/domain"
)

// CleanRelPath normalizes an optional leading "./" and strictly validates the resulting POSIX relative path.
// It rejects backslashes, drive prefixes, leading/trailing slashes, control characters, "..", and excessive depth.
func CleanRelPath(p string) (string, error) {
	if p == "" {
		return "", domain.NewError(domain.ErrInvalidPath, "relative path cannot be empty")
	}
	if strings.ContainsRune(p, '\\') {
		return "", domain.NewError(domain.ErrInvalidPath, "relative path must not contain backslashes")
	}
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		return "", domain.NewError(domain.ErrInvalidPath, "relative path must not contain a drive letter")
	}
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	if err := domain.ValidateRelPath(p); err != nil {
		return "", err
	}
	return p, nil
}

// ResolveUnderRoot resolves relPath beneath rootDir and guarantees the target path
// (including after symlink evaluation) remains strictly within rootDir.
func ResolveUnderRoot(rootDir, relPath string) (string, error) {
	return resolveUnderRoot(rootDir, relPath, filepath.EvalSymlinks)
}

func resolveUnderRoot(rootDir, relPath string, evalSymlinks func(string) (string, error)) (string, error) {
	if rootDir == "" {
		return "", domain.NewError(domain.ErrInvalidPath, "root directory cannot be empty")
	}
	cleanRel, err := CleanRelPath(relPath)
	if err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", domain.WrapError(domain.ErrInvalidPath, "failed to resolve root directory", err)
	}
	evalRoot, err := evalSymlinks(absRoot)
	if err != nil {
		// Fall back to cleaned absRoot if root doesn't exist yet.
		evalRoot = filepath.Clean(absRoot)
	}

	joined := filepath.Join(evalRoot, filepath.FromSlash(cleanRel))
	if !isSubPath(evalRoot, joined) {
		return "", domain.NewError(domain.ErrInvalidPath, "path escapes root directory")
	}

	if err := checkSymlinkEscapeWithEval(evalRoot, joined, evalSymlinks); err != nil {
		return "", err
	}
	return joined, nil
}

// CheckSymlinkEscape checks whether fullPath (or any symlink along it) resolves outside rootDir.
func CheckSymlinkEscape(rootDir, fullPath string) error {
	return checkSymlinkEscapeWithEval(rootDir, fullPath, filepath.EvalSymlinks)
}

func checkSymlinkEscapeWithEval(rootDir, fullPath string, evalSymlinks func(string) (string, error)) error {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return domain.WrapError(domain.ErrInvalidPath, "failed to resolve root directory", err)
	}
	evalRoot, err := evalSymlinks(absRoot)
	if err != nil {
		evalRoot = filepath.Clean(absRoot)
	}

	absTarget, err := filepath.Abs(fullPath)
	if err != nil {
		return domain.WrapError(domain.ErrInvalidPath, "failed to resolve target path", err)
	}
	if !isSubPath(evalRoot, absTarget) && !isSubPath(absRoot, absTarget) {
		return domain.NewError(domain.ErrSymlinkEscape, "target path is outside root directory")
	}

	// Evaluate symlinks on the target or its deepest existing ancestor.
	resolved, err := evalDeepestExisting(absTarget, evalSymlinks)
	if err != nil {
		return domain.WrapError(domain.ErrSymlinkEscape, "failed to evaluate symlinks", err)
	}
	if !isSubPath(evalRoot, resolved) {
		return domain.NewError(domain.ErrSymlinkEscape, fmt.Sprintf("symlink target escapes root directory"))
	}
	return nil
}

func evalDeepestExisting(target string, evalSymlinks func(string) (string, error)) (string, error) {
	resolved, err := evalSymlinks(target)
	if err == nil {
		return resolved, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	// Walk upward until an existing ancestor is found, then re-append suffix.
	var suffix []string
	cur := target
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(target), nil
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		cur = parent
		r, e := evalSymlinks(cur)
		if e == nil {
			parts := append([]string{r}, suffix...)
			return filepath.Join(parts...), nil
		}
		if !os.IsNotExist(e) {
			return "", e
		}
	}
}

func isSubPath(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

// IsHardForbidden reports whether relPath matches the non-overridable security blacklist
// (.env, .env.* except .env.example, .git/**, .svn/**, .hg/**, *.pem, *.key, *.p12, *.pfx, *.jks,
// id_rsa*, id_ed25519*, credentials.json, .devsite.local.json, local.db, local.db-*).
func IsHardForbidden(relPath string) bool {
	p := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return false
	}

	segments := strings.Split(p, "/")
	for _, seg := range segments {
		lower := strings.ToLower(seg)
		if lower == ".git" || lower == ".svn" || lower == ".hg" {
			return true
		}
	}

	base := strings.ToLower(path.Base(p))

	// Environment files: .env and .env.* (excluding .env.example)
	if base == ".env" {
		return true
	}
	if strings.HasPrefix(base, ".env.") && base != ".env.example" {
		return true
	}

	// Private keys / certificates / keystores
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".jks"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}

	// SSH keys
	if base == "id_rsa" || strings.HasPrefix(base, "id_rsa.") || strings.HasPrefix(base, "id_ed25519") {
		return true
	}

	// DevSite / local credential & db files
	if base == "credentials.json" || base == ".devsite.local.json" || base == "local.db" || strings.HasPrefix(base, "local.db-") {
		return true
	}

	return false
}

// IsDefaultJunk reports whether relPath is harmless OS packaging junk (e.g. .DS_Store, __MACOSX/**, Thumbs.db).
func IsDefaultJunk(relPath string) bool {
	p := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	segments := strings.Split(p, "/")
	for _, seg := range segments {
		if strings.EqualFold(seg, "__MACOSX") {
			return true
		}
	}
	base := strings.ToLower(path.Base(p))
	return base == ".ds_store" || base == "thumbs.db" || base == "desktop.ini"
}

// DefaultIgnorePatterns returns the default non-sensitive ignore globs per docs/02 §5.3.
func DefaultIgnorePatterns() []string {
	return []string{
		"node_modules/**",
		".pnpm-store/**",
		"vendor/**",
		"__pycache__/**",
		".DS_Store",
		"**/.DS_Store",
		"Thumbs.db",
		"**/Thumbs.db",
		"desktop.ini",
		"**/desktop.ini",
		"__MACOSX/**",
		".idea/**",
		".vscode/**",
		"*.swp",
		"**/*.swp",
		"*.log",
		"**/*.log",
		"*.tmp",
		"**/*.tmp",
		".cache/**",
	}
}

// MatchGlob matches a POSIX relative path against a doublestar glob pattern.
func MatchGlob(pattern, relPath string) (bool, error) {
	return doublestar.Match(pattern, relPath)
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
