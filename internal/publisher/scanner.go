package publisher

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/pkg/safepath"
)

// FileManifestEntry represents a single scanned file ready for preflight & upload.
type FileManifestEntry struct {
	RelPath     string `json:"rel_path"`
	AbsPath     string `json:"-"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
}

// ScanOptions configures workspace scanning.
type ScanOptions struct {
	RootDir        string
	SingleFilePath string   // Optional: scan only this single file (single_html mode)
	IgnorePatterns []string // Additional glob patterns from .devsite.json
	Concurrency    int      // Worker count for SHA-256 hashing (defaults to min(NumCPU, 8))
}

// ScanResult holds the deterministic scanned file manifest and counters.
type ScanResult struct {
	RootDir          string
	Files            []FileManifestEntry
	TotalBytes       int64
	ManifestSHA256   string
	SkippedSensitive int
	SkippedIgnored   int
}

type ignoreRule struct {
	pattern string
	negate  bool
}

var defaultSkippedDirs = map[string]struct{}{
	".git":         {},
	".svn":         {},
	".hg":          {},
	"node_modules": {},
	".pnpm-store":  {},
	"vendor":       {},
	"__pycache__":  {},
	".idea":        {},
	".vscode":      {},
	".cache":       {},
	"__macosx":     {},
}

var defaultVCSDirs = map[string]struct{}{
	".git": {},
	".svn": {},
	".hg":  {},
}

// Scan walks RootDir using os.Lstat, enforces symlink escape rejection and the
// non-overridable sensitive file hard blacklist, applies default + user ignore globs,
// and concurrently computes SHA-256 digests and MIME types.
func Scan(ctx context.Context, opts ScanOptions) (*ScanResult, error) {
	if strings.TrimSpace(opts.RootDir) == "" {
		return nil, domain.NewError(domain.ErrInvalidPath, "scan root directory is required")
	}

	absRoot, err := filepath.Abs(opts.RootDir)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, "failed to resolve scan root directory", err)
	}

	// Single-file scan path.
	if opts.SingleFilePath != "" {
		return scanSingleFile(ctx, absRoot, opts.SingleFilePath)
	}

	rootInfo, err := os.Lstat(absRoot)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, "failed to stat scan root directory", err)
	}
	if !rootInfo.IsDir() {
		return nil, domain.NewError(domain.ErrInvalidPath, "scan root path is not a directory")
	}

	// Build ignore rules: defaults + .devsiteignore + workspace ignore patterns.
	defaultPatterns := append(safepath.DefaultIgnorePatterns(), ".devsite.json", ".devsiteignore")
	var defaultRules []ignoreRule
	for _, p := range defaultPatterns {
		if r, ok := parseIgnoreRule(p); ok {
			defaultRules = append(defaultRules, r)
		}
	}

	userPatterns := make([]string, 0, len(opts.IgnorePatterns))
	if filePatterns := loadDevSiteIgnoreFile(absRoot); len(filePatterns) > 0 {
		userPatterns = append(userPatterns, filePatterns...)
	}
	userPatterns = append(userPatterns, opts.IgnorePatterns...)

	var userRules []ignoreRule
	var negateRules []ignoreRule
	for _, p := range userPatterns {
		if r, ok := parseIgnoreRule(p); ok {
			userRules = append(userRules, r)
			if r.negate {
				negateRules = append(negateRules, r)
			}
		}
	}

	result := &ScanResult{RootDir: absRoot}
	type candidateFile struct {
		relPath string
		absPath string
		size    int64
	}
	var candidates []candidateFile

	var walkDir func(currentAbs, currentRel string) error
	walkDir = func(currentAbs, currentRel string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := os.ReadDir(currentAbs)
		if err != nil {
			return domain.WrapError(domain.ErrInvalidPath, fmt.Sprintf("failed to read directory %q", currentRel), err)
		}
		for _, de := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := de.Name()
			fullPath := filepath.Join(currentAbs, name)
			relPath := name
			if currentRel != "" {
				relPath = currentRel + "/" + name
			}

			// Always inspect with os.Lstat before following anything.
			linfo, err := os.Lstat(fullPath)
			if err != nil {
				return domain.WrapError(domain.ErrInvalidPath, fmt.Sprintf("failed to lstat %q", relPath), err)
			}

			// Reject any symlink escaping RootDir (including dangling symlinks).
			if linfo.Mode()&os.ModeSymlink != 0 {
				if err := checkSymlinkTargetUnderRoot(absRoot, fullPath); err != nil {
					return err
				}
				if err := safepath.CheckSymlinkEscape(absRoot, fullPath); err != nil {
					return err
				}
				// Even an in-root symlink must be checked against the hard blacklist.
				if safepath.IsHardForbidden(relPath) {
					return domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("forbidden sensitive file %q blocked by security policy", relPath))
				}
				targetInfo, statErr := os.Stat(fullPath)
				if statErr != nil {
					return domain.WrapError(domain.ErrSymlinkEscape, fmt.Sprintf("unresolvable symlink %q", relPath), statErr)
				}
				if targetInfo.IsDir() {
					// Avoid directory symlink cycles and skip symlinked directories cleanly.
					result.SkippedIgnored++
					continue
				}
				linfo = targetInfo
			}

			if linfo.IsDir() {
				lowerName := strings.ToLower(name)
				// VCS directories (.git, .svn, .hg): skipped by default unless a user negation rule tries to force-include them.
				if _, isVCS := defaultVCSDirs[lowerName]; isVCS {
					if matchesAnyNegateForDir(negateRules, relPath) {
						return domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("forbidden VCS directory %q cannot be force-included", relPath))
					}
					result.SkippedSensitive++
					continue
				}

				if _, skipDef := defaultSkippedDirs[lowerName]; skipDef {
					if !matchesAnyNegateForDir(negateRules, relPath) {
						result.SkippedIgnored++
						continue
					}
				}

				if isDirIgnored(relPath, defaultRules, userRules) && !matchesAnyNegateForDir(negateRules, relPath) {
					result.SkippedIgnored++
					continue
				}

				if err := walkDir(fullPath, relPath); err != nil {
					return err
				}
				continue
			}

			if !linfo.Mode().IsRegular() {
				continue
			}

			cleanRel, err := safepath.CleanRelPath(relPath)
			if err != nil {
				return err
			}

			// Enforce non-overridable hard sensitive file blacklist.
			if safepath.IsHardForbidden(cleanRel) {
				// If a user explicitly tries to force-include via negation (e.g. "!.env"), ALWAYS hard-block.
				if matchesAnyRule(negateRules, cleanRel) {
					return domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("forbidden sensitive file %q cannot be included via negation rule", cleanRel))
				}
				// Even without negation, if a sensitive file exists in the publish root (not inside default-excluded dirs like .git/**),
				// hard-block to prevent accidental exposure!
				return domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("forbidden sensitive file %q detected in publish directory", cleanRel))
			}

			if isFileIgnored(cleanRel, defaultRules, userRules) {
				result.SkippedIgnored++
				continue
			}

			candidates = append(candidates, candidateFile{
				relPath: cleanRel,
				absPath: fullPath,
				size:    linfo.Size(),
			})
		}
		return nil
	}

	if err := walkDir(absRoot, ""); err != nil {
		return nil, err
	}

	// Deterministic sort by UTF-8 raw byte order of relPath.
	slices.SortFunc(candidates, func(a, b candidateFile) int {
		return strings.Compare(a.relPath, b.relPath)
	})

	// Concurrently compute SHA-256 and MIME types.
	workers := opts.Concurrency
	if workers <= 0 {
		workers = min(runtime.NumCPU(), 8)
		if workers < 1 {
			workers = 1
		}
	}
	if workers > len(candidates) && len(candidates) > 0 {
		workers = len(candidates)
	}

	entries := make([]FileManifestEntry, len(candidates))
	if len(candidates) > 0 {
		hashCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		jobs := make(chan int, len(candidates))
		for i := range candidates {
			jobs <- i
		}
		close(jobs)

		var (
			wg       sync.WaitGroup
			errMu    sync.Mutex
			firstErr error
		)

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					if hashCtx.Err() != nil {
						return
					}
					c := candidates[idx]
					digest, actualSize, err := hashFileSHA256(c.absPath)
					if err != nil {
						errMu.Lock()
						if firstErr == nil {
							firstErr = err
							cancel()
						}
						errMu.Unlock()
						return
					}
					entries[idx] = FileManifestEntry{
						RelPath:     c.relPath,
						AbsPath:     c.absPath,
						SHA256:      digest,
						SizeBytes:   actualSize,
						ContentType: mimeutil.DetectContentType(c.relPath),
					}
				}
			}()
		}
		wg.Wait()
		if firstErr != nil {
			return nil, firstErr
		}
	}

	var totalBytes int64
	manifestInputs := make([]domain.ManifestEntry, len(entries))
	for i, e := range entries {
		totalBytes += e.SizeBytes
		manifestInputs[i] = domain.ManifestEntry{
			RelPath:   e.RelPath,
			SHA256:    e.SHA256,
			SizeBytes: e.SizeBytes,
		}
	}

	manifestSHA, err := domain.ComputeManifestSHA256(manifestInputs)
	if err != nil {
		return nil, err
	}

	result.Files = entries
	result.TotalBytes = totalBytes
	result.ManifestSHA256 = manifestSHA
	return result, nil
}

func scanSingleFile(ctx context.Context, absRoot, singlePath string) (*ScanResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	absFile, err := filepath.Abs(singlePath)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, "failed to resolve file path", err)
	}
	linfo, err := os.Lstat(absFile)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, "failed to lstat target file", err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		if err := checkSymlinkTargetUnderRoot(absRoot, absFile); err != nil {
			return nil, err
		}
		if err := safepath.CheckSymlinkEscape(absRoot, absFile); err != nil {
			return nil, err
		}
	}
	relPath := filepath.Base(absFile)
	cleanRel, err := safepath.CleanRelPath(relPath)
	if err != nil {
		return nil, err
	}
	if safepath.IsHardForbidden(cleanRel) {
		return nil, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("forbidden sensitive file %q blocked by security policy", cleanRel))
	}

	digest, size, err := hashFileSHA256(absFile)
	if err != nil {
		return nil, err
	}
	entry := FileManifestEntry{
		RelPath:     cleanRel,
		AbsPath:     absFile,
		SHA256:      digest,
		SizeBytes:   size,
		ContentType: mimeutil.DetectContentType(cleanRel),
	}
	manifestSHA, err := domain.ComputeManifestSHA256([]domain.ManifestEntry{{
		RelPath:   entry.RelPath,
		SHA256:    entry.SHA256,
		SizeBytes: entry.SizeBytes,
	}})
	if err != nil {
		return nil, err
	}
	return &ScanResult{
		RootDir:        absRoot,
		Files:          []FileManifestEntry{entry},
		TotalBytes:     size,
		ManifestSHA256: manifestSHA,
	}, nil
}

func hashFileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, domain.WrapError(domain.ErrInvalidPath, fmt.Sprintf("failed to open file %q", path), err)
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, domain.WrapError(domain.ErrInternal, fmt.Sprintf("failed to hash file %q", path), err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func checkSymlinkTargetUnderRoot(absRoot, linkPath string) error {
	target, err := os.Readlink(linkPath)
	if err != nil {
		return domain.WrapError(domain.ErrSymlinkEscape, "failed to read symlink target", err)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(linkPath), target)
	}
	cleanTarget := filepath.Clean(target)
	evalRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		evalRoot = filepath.Clean(absRoot)
	}
	rel1, err1 := filepath.Rel(absRoot, cleanTarget)
	rel2, err2 := filepath.Rel(evalRoot, cleanTarget)
	inside := func(rel string, err error) bool {
		if err != nil || filepath.IsAbs(rel) {
			return false
		}
		return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
	}
	if !inside(rel1, err1) && !inside(rel2, err2) {
		return domain.NewError(domain.ErrSymlinkEscape, fmt.Sprintf("symlink %q escapes root directory", linkPath))
	}
	return nil
}

func loadDevSiteIgnoreFile(rootDir string) []string {
	f, err := os.Open(filepath.Join(rootDir, ".devsiteignore"))
	if err != nil {
		return nil
	}
	defer f.Close()

	var patterns []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns
}

func parseIgnoreRule(raw string) (ignoreRule, bool) {
	p := strings.TrimSpace(raw)
	if p == "" || strings.HasPrefix(p, "#") {
		return ignoreRule{}, false
	}
	negate := false
	if strings.HasPrefix(p, "!") {
		negate = true
		p = strings.TrimSpace(strings.TrimPrefix(p, "!"))
	}
	if p == "" {
		return ignoreRule{}, false
	}
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	return ignoreRule{pattern: p, negate: negate}, true
}

func matchRule(r ignoreRule, relPath string) bool {
	pat := r.pattern
	if strings.HasSuffix(pat, "/") {
		dirPat := strings.TrimSuffix(pat, "/")
		if relPath == dirPat || strings.HasPrefix(relPath, dirPat+"/") {
			return true
		}
		if ok, _ := doublestar.Match(dirPat+"/**", relPath); ok {
			return true
		}
	}
	if ok, _ := doublestar.Match(pat, relPath); ok {
		return true
	}
	// If pattern has no slash (like "*.log" or ".env"), also match at any depth.
	if !strings.Contains(pat, "/") {
		if ok, _ := doublestar.Match("**/"+pat, relPath); ok {
			return true
		}
	}
	return false
}

func matchesAnyRule(rules []ignoreRule, relPath string) bool {
	for _, r := range rules {
		if matchRule(r, relPath) {
			return true
		}
	}
	return false
}

func matchesAnyNegateForDir(negateRules []ignoreRule, dirRel string) bool {
	for _, r := range negateRules {
		pat := strings.TrimSuffix(r.pattern, "/")
		if pat == dirRel || strings.HasPrefix(pat, dirRel+"/") || strings.HasPrefix(dirRel, pat+"/") {
			return true
		}
		if matchRule(r, dirRel) || matchRule(r, dirRel+"/x") {
			return true
		}
	}
	return false
}

func isDirIgnored(dirRel string, defaultRules, userRules []ignoreRule) bool {
	ignored := false
	for _, r := range defaultRules {
		if matchRule(r, dirRel) || matchRule(r, dirRel+"/placeholder") {
			ignored = !r.negate
		}
	}
	for _, r := range userRules {
		if matchRule(r, dirRel) || matchRule(r, dirRel+"/placeholder") {
			ignored = !r.negate
		}
	}
	return ignored
}

func isFileIgnored(relPath string, defaultRules, userRules []ignoreRule) bool {
	ignored := false
	for _, r := range defaultRules {
		if matchRule(r, relPath) {
			ignored = !r.negate
		}
	}
	for _, r := range userRules {
		if matchRule(r, relPath) {
			ignored = !r.negate
		}
	}
	return ignored
}
