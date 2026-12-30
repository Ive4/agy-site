package publisher

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/safepath"
)

// DetectResult describes the detected prototype type, effective publish root, and entry path.
type DetectResult struct {
	SourceType domain.SourceType
	RootDir    string
	EntryPath  string
	SingleFile string // non-empty when targetPath itself is a single HTML file
	Warnings   []PreflightWarning
}

// DetectPrototype inspects targetPath (either an HTML file or a directory) along with optional
// WorkspaceConfig and explicit entryOverride, strictly following docs/02 §5.2 priority rules:
//  1. single_html: target is a .html/.htm file, or dir has exactly 1 HTML file and no build/Axure markers
//  2. axure:       start.html + (resources/scripts/axure or data/document.js)
//  3. spa_static:  package.json with SPA framework + non-empty dist/out/build containing index.html, or buildCmd set
//  4. static_dir:  index.html (or lexicographically first root .html with warning)
func DetectPrototype(targetPath string, wsCfg *config.WorkspaceConfig, entryOverride string) (*DetectResult, error) {
	if strings.TrimSpace(targetPath) == "" {
		return nil, domain.NewError(domain.ErrInvalidPath, "target path cannot be empty")
	}

	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, "failed to resolve target path", err)
	}

	info, err := os.Lstat(absTarget)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, fmt.Sprintf("target path not accessible: %s", targetPath), err)
	}

	explicitEntry := strings.TrimSpace(entryOverride)
	if explicitEntry == "" && wsCfg != nil {
		explicitEntry = strings.TrimSpace(wsCfg.Entry)
	}
	if explicitEntry != "" {
		cleanEntry, err := safepath.CleanRelPath(explicitEntry)
		if err != nil {
			return nil, err
		}
		if safepath.IsHardForbidden(cleanEntry) {
			return nil, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("entry path %q is a forbidden sensitive file", cleanEntry))
		}
		explicitEntry = cleanEntry
	}

	// Priority 1a: Target itself is a single file.
	if !info.IsDir() {
		if info.Mode()&os.ModeSymlink != 0 {
			if err := safepath.CheckSymlinkEscape(filepath.Dir(absTarget), absTarget); err != nil {
				return nil, err
			}
		}
		base := filepath.Base(absTarget)
		if safepath.IsHardForbidden(base) {
			return nil, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("target file %q is blocked by security policy", base))
		}
		if !isHTMLFile(base) {
			return nil, domain.NewError(domain.ErrPreflightBlocked, fmt.Sprintf("target file %q is not an HTML file", base))
		}
		return &DetectResult{
			SourceType: domain.SourceSingleHTML,
			RootDir:    filepath.Dir(absTarget),
			EntryPath:  base,
			SingleFile: absTarget,
		}, nil
	}

	// Apply wsCfg.RootDir if configured and non-trivial.
	effectiveRoot := absTarget
	hasCustomRootDir := false
	if wsCfg != nil && strings.TrimSpace(wsCfg.RootDir) != "" && wsCfg.RootDir != "." {
		resolved, err := safepath.ResolveUnderRoot(absTarget, wsCfg.RootDir)
		if err != nil {
			return nil, err
		}
		if st, err := os.Stat(resolved); err == nil && st.IsDir() {
			effectiveRoot = resolved
			hasCustomRootDir = true
		}
	}

	// Priority 2: Axure export (start.html + resources/scripts/axure or data/document.js)
	if isAxureDir(effectiveRoot) {
		entry := "start.html"
		if explicitEntry != "" {
			entry = explicitEntry
		}
		return &DetectResult{
			SourceType: domain.SourceAxure,
			RootDir:    effectiveRoot,
			EntryPath:  entry,
		}, nil
	}

	// Priority 3: SPA static project (package.json with SPA framework + build output dir, or buildCmd)
	hasBuildCmd := wsCfg != nil && strings.TrimSpace(wsCfg.BuildCmd) != ""
	isSPAProject := hasSPAFrameworkPackageJSON(absTarget)
	if isSPAProject || hasBuildCmd {
		buildRoot := ""
		if hasCustomRootDir && fileExists(filepath.Join(effectiveRoot, "index.html")) {
			buildRoot = effectiveRoot
		} else {
			for _, candidate := range []string{"dist", "out", "build"} {
				candDir := filepath.Join(absTarget, candidate)
				if fileExists(filepath.Join(candDir, "index.html")) {
					buildRoot = candDir
					break
				}
			}
		}
		if buildRoot == "" && hasCustomRootDir {
			buildRoot = effectiveRoot
		}
		if buildRoot == "" && hasBuildCmd && fileExists(filepath.Join(absTarget, "index.html")) {
			buildRoot = absTarget
		}
		if buildRoot != "" {
			entry := "index.html"
			if explicitEntry != "" {
				entry = explicitEntry
			}
			return &DetectResult{
				SourceType: domain.SourceSPAStatic,
				RootDir:    buildRoot,
				EntryPath:  entry,
			}, nil
		}
	}

	// Priority 1b: Directory with a single HTML file and no package.json / build engineering markers.
	rootHTMLs := listRootHTMLFiles(effectiveRoot)
	if !fileExists(filepath.Join(absTarget, "package.json")) && len(rootHTMLs) == 1 && countSubHTMLFiles(effectiveRoot, 2) == 0 {
		entry := rootHTMLs[0]
		if explicitEntry != "" {
			entry = explicitEntry
		}
		return &DetectResult{
			SourceType: domain.SourceSingleHTML,
			RootDir:    effectiveRoot,
			EntryPath:  entry,
		}, nil
	}

	// Priority 4: Static directory with index.html or any root HTML file (or explicit entry).
	if explicitEntry != "" {
		if fileExists(filepath.Join(effectiveRoot, filepath.FromSlash(explicitEntry))) {
			return &DetectResult{
				SourceType: domain.SourceStaticDir,
				RootDir:    effectiveRoot,
				EntryPath:  explicitEntry,
			}, nil
		}
		return nil, domain.NewError(domain.ErrPreflightBlocked, fmt.Sprintf("specified entry file %q not found in %s", explicitEntry, effectiveRoot))
	}

	if fileExists(filepath.Join(effectiveRoot, "index.html")) {
		return &DetectResult{
			SourceType: domain.SourceStaticDir,
			RootDir:    effectiveRoot,
			EntryPath:  "index.html",
		}, nil
	}
	if fileExists(filepath.Join(effectiveRoot, "index.htm")) {
		return &DetectResult{
			SourceType: domain.SourceStaticDir,
			RootDir:    effectiveRoot,
			EntryPath:  "index.htm",
		}, nil
	}
	if len(rootHTMLs) > 0 {
		return &DetectResult{
			SourceType: domain.SourceStaticDir,
			RootDir:    effectiveRoot,
			EntryPath:  rootHTMLs[0],
			Warnings: []PreflightWarning{
				{
					Code:    "WARN_FALLBACK_ENTRY",
					Level:   "warn",
					Path:    rootHTMLs[0],
					Message: fmt.Sprintf("index.html not found; falling back to %q as entry", rootHTMLs[0]),
				},
			},
		}, nil
	}

	// Priority 5: No renderable HTML entry found -> preflight blocked.
	return nil, domain.NewError(domain.ErrPreflightBlocked, "no HTML entry file found; run your build command first or specify --entry")
}

func isHTMLFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".html" || ext == ".htm"
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func isAxureDir(dir string) bool {
	if !fileExists(filepath.Join(dir, "start.html")) {
		return false
	}
	return dirExists(filepath.Join(dir, "resources", "scripts", "axure")) ||
		fileExists(filepath.Join(dir, "data", "document.js"))
}

func hasSPAFrameworkPackageJSON(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		Scripts         map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false
	}
	spaMarkers := []string{"vite", "next", "react-scripts", "astro", "nuxt", "@sveltejs/kit", "@vue/cli-service"}
	for _, m := range spaMarkers {
		if _, ok := pkg.Dependencies[m]; ok {
			return true
		}
		if _, ok := pkg.DevDependencies[m]; ok {
			return true
		}
	}
	if buildScript, ok := pkg.Scripts["build"]; ok {
		lower := strings.ToLower(buildScript)
		for _, m := range []string{"vite", "next", "react-scripts", "astro", "nuxt"} {
			if strings.Contains(lower, m) {
				return true
			}
		}
	}
	return false
}

func listRootHTMLFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if isHTMLFile(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

func countSubHTMLFiles(dir string, limit int) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := strings.ToLower(e.Name())
		if name == ".git" || name == ".svn" || name == ".hg" || name == "node_modules" || name == ".idea" || name == ".vscode" {
			continue
		}
		subEntries, err := os.ReadDir(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		for _, se := range subEntries {
			if !se.IsDir() && isHTMLFile(se.Name()) {
				count++
				if count >= limit {
					return count
				}
			}
		}
	}
	return count
}
