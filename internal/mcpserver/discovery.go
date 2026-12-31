package mcpserver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/pkg/safepath"
)

const (
	maxDiscoveryDepth = 4
	maxDiscoveryItems = 30
	maxTitleScanBytes = 8 * 1024
)

var (
	reHTMLTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

	discoverySkipDirs = map[string]struct{}{
		".git":         {},
		".svn":         {},
		".hg":          {},
		"node_modules": {},
		".pnpm-store":  {},
		".worktrees":   {},
		".impeccable":  {},
		".agents":      {},
		".gemini":      {},
		"vendor":       {},
		"__pycache__":  {},
		".idea":        {},
		".vscode":      {},
		"cmd":          {},
		"internal":     {},
		"pkg":          {},
		"tests":        {},
		"target":       {},
		".cache":       {},
		"mcp-app":      {},
	}
)

// DiscoveredPrototype represents a locally discovered HTML prototype directory or standalone HTML file.
type DiscoveredPrototype struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	TargetPath   string    `json:"-"` // Abs dir or file path — NEVER sent to UI
	RootDir      string    `json:"-"` // Serve root dir — NEVER sent to UI
	Entry        string    `json:"entry"`
	SingleFile   bool      `json:"singleFile"`
	LastModified time.Time `json:"lastModified"`
	ContentHash  string    `json:"contentHash"`
}

// ComputeProtoID returns the stable 12-hex identifier for an absolute prototype path.
func ComputeProtoID(absTargetPath string) string {
	clean := filepath.Clean(absTargetPath)
	// Normalize case on Windows so drive letter casing never splits bindings.
	norm := strings.ToLower(filepath.ToSlash(clean))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])[:12]
}

// DiscoverLocalPrototypes scans workspaces for HTML prototype directories (index.html/index.htm/start.html)
// and standalone HTML files, skipping code/dependency/hidden directories and hard-forbidden files.
// Results are deduplicated by ID, sorted by LastModified descending, and capped at 30 items.
func DiscoverLocalPrototypes(workspaces []string) []DiscoveredPrototype {
	seen := map[string]struct{}{}
	var out []DiscoveredPrototype

	add := func(p DiscoveredPrototype) {
		if _, ok := seen[p.ID]; ok {
			return
		}
		seen[p.ID] = struct{}{}
		out = append(out, p)
	}

	for _, rawWS := range workspaces {
		ws := strings.TrimSpace(rawWS)
		if ws == "" {
			continue
		}
		absWS, err := filepath.Abs(ws)
		if err != nil {
			continue
		}
		info, err := os.Stat(absWS)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			discoverStandaloneHTML(absWS, add)
			continue
		}
		walkDiscover(absWS, 0, add)
	}

	slices.SortFunc(out, func(a, b DiscoveredPrototype) int {
		if a.LastModified.After(b.LastModified) {
			return -1
		}
		if a.LastModified.Before(b.LastModified) {
			return 1
		}
		return strings.Compare(a.Title, b.Title)
	})

	if len(out) > maxDiscoveryItems {
		out = out[:maxDiscoveryItems]
	}
	return out
}

func walkDiscover(dir string, depth int, add func(DiscoveredPrototype)) {
	if depth > maxDiscoveryDepth {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	// Check if this directory is itself a prototype bundle (index.html / index.htm / Axure start.html).
	entryName := ""
	fileSet := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() {
			fileSet[strings.ToLower(e.Name())] = true
		}
	}
	switch {
	case fileSet["index.html"]:
		entryName = findExactName(entries, "index.html")
	case fileSet["index.htm"]:
		entryName = findExactName(entries, "index.htm")
	case fileSet["start.html"] && isAxureLike(dir):
		entryName = findExactName(entries, "start.html")
	}

	if entryName != "" && !safepath.IsHardForbidden(entryName) {
		entryAbs := filepath.Join(dir, entryName)
		if !isSymlinkEscapeSafe(dir, entryAbs) {
			return
		}
		// Compute hash & latest mod time across directory contents.
		hash, latestMod := hashPrototypeDir(dir)
		if latestMod.IsZero() {
			if st, err := os.Stat(entryAbs); err == nil {
				latestMod = st.ModTime().UTC()
			}
		}
		title := extractHTMLTitle(entryAbs)
		if title == "" {
			title = friendlyName(filepath.Base(dir))
		}
		add(DiscoveredPrototype{
			ID:           ComputeProtoID(dir),
			Title:        title,
			TargetPath:   dir,
			RootDir:      dir,
			Entry:        entryName,
			SingleFile:   false,
			LastModified: latestMod,
			ContentHash:  hash,
		})
		// Stop descending into subdirectories of a directory prototype.
		return
	}

	// Otherwise register standalone HTML files in this directory and recurse into child dirs.
	for _, e := range entries {
		name := e.Name()
		lower := strings.ToLower(name)
		full := filepath.Join(dir, name)

		if e.IsDir() {
			if _, skip := discoverySkipDirs[lower]; skip {
				continue
			}
			if strings.HasPrefix(name, ".") {
				continue
			}
			walkDiscover(full, depth+1, add)
			continue
		}

		discoverStandaloneHTML(full, add)
	}
}

func discoverStandaloneHTML(full string, add func(DiscoveredPrototype)) {
	name := filepath.Base(full)
	lower := strings.ToLower(name)
	ext := filepath.Ext(lower)
	if ext != ".html" && ext != ".htm" {
		return
	}
	if safepath.IsHardForbidden(name) {
		return
	}
	linfo, err := os.Lstat(full)
	if err != nil || linfo.IsDir() || linfo.Mode()&os.ModeSymlink != 0 {
		return
	}
	hash := hashSingleFile(full, linfo)
	title := extractHTMLTitle(full)
	if title == "" {
		base := strings.TrimSuffix(name, filepath.Ext(name))
		title = friendlyName(base)
	}
	add(DiscoveredPrototype{
		ID:           ComputeProtoID(full),
		Title:        title,
		TargetPath:   full,
		RootDir:      filepath.Dir(full),
		Entry:        name,
		SingleFile:   true,
		LastModified: linfo.ModTime().UTC(),
		ContentHash:  hash,
	})
}

func findExactName(entries []fs.DirEntry, lowerTarget string) string {
	for _, e := range entries {
		if !e.IsDir() && strings.ToLower(e.Name()) == lowerTarget {
			return e.Name()
		}
	}
	return lowerTarget
}

func isAxureLike(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "resources", "scripts", "axure")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "document.js")); err == nil {
		return true
	}
	return false
}

func isSymlinkEscapeSafe(root, target string) bool {
	linfo, err := os.Lstat(target)
	if err != nil {
		return false
	}
	if linfo.Mode()&os.ModeSymlink == 0 {
		return true
	}
	return safepath.CheckSymlinkEscape(root, target) == nil
}

// ComputePrototypeHash refreshes the content hash and last modified time of a known prototype.
func ComputePrototypeHash(p DiscoveredPrototype) (string, time.Time) {
	if p.SingleFile {
		info, err := os.Stat(p.TargetPath)
		if err != nil {
			return p.ContentHash, p.LastModified
		}
		return hashSingleFile(p.TargetPath, info), info.ModTime().UTC()
	}
	return hashPrototypeDir(p.RootDir)
}

func hashSingleFile(absPath string, info os.FileInfo) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "file:%d:%d:", info.Size(), info.ModTime().UnixNano())
	if f, err := os.Open(absPath); err == nil {
		defer f.Close()
		// Hash full file when reasonably small, otherwise first 64 KiB + metadata.
		limit := int64(2 * 1024 * 1024)
		_, _ = io.CopyN(h, f, limit)
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func hashPrototypeDir(rootDir string) (string, time.Time) {
	type rec struct {
		rel   string
		size  int64
		mtime int64
	}
	var records []rec
	var latest time.Time

	_ = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		lower := strings.ToLower(name)
		if d.IsDir() {
			if path != rootDir {
				if lower == ".git" || lower == "node_modules" || lower == ".svn" || lower == ".hg" || lower == ".cache" {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, relErr := filepath.Rel(rootDir, path)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if safepath.IsHardForbidden(relSlash) {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		mt := info.ModTime().UTC()
		if mt.After(latest) {
			latest = mt
		}
		records = append(records, rec{
			rel:   relSlash,
			size:  info.Size(),
			mtime: mt.UnixNano(),
		})
		return nil
	})

	slices.SortFunc(records, func(a, b rec) int {
		return strings.Compare(a.rel, b.rel)
	})
	h := sha256.New()
	for _, r := range records {
		_, _ = fmt.Fprintf(h, "%s|%d|%d\n", r.rel, r.size, r.mtime)
	}
	return hex.EncodeToString(h.Sum(nil))[:24], latest
}

func extractHTMLTitle(absPath string) string {
	f, err := os.Open(absPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, maxTitleScanBytes)
	n, _ := f.Read(buf)
	if n <= 0 {
		return ""
	}
	m := reHTMLTitle.FindSubmatch(buf[:n])
	if len(m) < 2 {
		return ""
	}
	raw := html.UnescapeString(string(m[1]))
	clean := strings.Join(strings.Fields(raw), " ")
	if len([]rune(clean)) > 60 {
		clean = string([]rune(clean)[:60])
	}
	return clean
}

func friendlyName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	return strings.TrimSpace(s)
}
