package locald

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

const defaultDebounceDuration = 150 * time.Millisecond

// ReloadCallback receives debounced file change notifications for a watched local project.
type ReloadCallback func(projectID string, changedFiles []string, cssOnly bool)

type watchedProject struct {
	id      string
	rootDir string
	dirs    map[string]struct{}

	pending map[string]struct{}
	timer   *time.Timer
}

// WatcherManager manages recursive fsnotify watching across multiple local projects
// with automatic newly-created directory tracking and 150ms per-project debounce.
type WatcherManager struct {
	watcher  *fsnotify.Watcher
	debounce time.Duration
	onReload ReloadCallback

	mu       sync.Mutex
	projects map[string]*watchedProject
	dirRefs  map[string]int
	closed   bool
	doneCh   chan struct{}
}

// NewWatcherManager initializes a recursive fsnotify watcher manager.
func NewWatcherManager(debounce time.Duration, onReload ReloadCallback) (*WatcherManager, error) {
	if debounce <= 0 {
		debounce = defaultDebounceDuration
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	m := &WatcherManager{
		watcher:  w,
		debounce: debounce,
		onReload: onReload,
		projects: make(map[string]*watchedProject),
		dirRefs:  make(map[string]int),
		doneCh:   make(chan struct{}),
	}
	go m.eventLoop()
	return m, nil
}

// WatchProject recursively registers rootDir and all non-ignored subdirectories for projectID.
func (m *WatcherManager) WatchProject(projectID, rootDir string) error {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return err
	}
	absRoot = filepath.Clean(absRoot)

	var dirs []string
	err = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if p != absRoot && isIgnoredWatchDir(d.Name()) {
			return filepath.SkipDir
		}
		dirs = append(dirs, filepath.Clean(p))
		return nil
	})
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}

	// Unwatch previous registration if updating the same projectID.
	if prev, exists := m.projects[projectID]; exists {
		m.removeProjectLocked(prev)
	}

	wp := &watchedProject{
		id:      projectID,
		rootDir: absRoot,
		dirs:    make(map[string]struct{}, len(dirs)),
		pending: make(map[string]struct{}),
	}

	for _, dir := range dirs {
		if err := m.addDirRefLocked(wp, dir); err != nil {
			// Best-effort continue if one subdirectory cannot be watched.
			continue
		}
	}

	m.projects[projectID] = wp
	return nil
}

// UnwatchProject stops watching projectID and releases unreferenced directory watches.
func (m *WatcherManager) UnwatchProject(projectID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if wp, ok := m.projects[projectID]; ok {
		m.removeProjectLocked(wp)
		delete(m.projects, projectID)
	}
}

// Close stops all debounce timers and closes the underlying fsnotify watcher.
func (m *WatcherManager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	for _, wp := range m.projects {
		if wp.timer != nil {
			wp.timer.Stop()
		}
	}
	m.projects = make(map[string]*watchedProject)
	m.dirRefs = make(map[string]int)
	m.mu.Unlock()

	err := m.watcher.Close()
	<-m.doneCh
	return err
}

func (m *WatcherManager) addDirRefLocked(wp *watchedProject, dir string) error {
	if _, already := wp.dirs[dir]; already {
		return nil
	}
	if m.dirRefs[dir] == 0 {
		if err := m.watcher.Add(dir); err != nil {
			return err
		}
	}
	wp.dirs[dir] = struct{}{}
	m.dirRefs[dir]++
	return nil
}

func (m *WatcherManager) removeProjectLocked(wp *watchedProject) {
	if wp.timer != nil {
		wp.timer.Stop()
		wp.timer = nil
	}
	for dir := range wp.dirs {
		m.dirRefs[dir]--
		if m.dirRefs[dir] <= 0 {
			delete(m.dirRefs, dir)
			_ = m.watcher.Remove(dir)
		}
	}
}

func (m *WatcherManager) eventLoop() {
	defer close(m.doneCh)
	for {
		select {
		case ev, ok := <-m.watcher.Events:
			if !ok {
				return
			}
			m.handleFSNotifyEvent(ev)
		case _, ok := <-m.watcher.Errors:
			if !ok {
				return
			}
		}
	}
}

func (m *WatcherManager) handleFSNotifyEvent(ev fsnotify.Event) {
	if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) == 0 {
		return
	}
	cleanPath := filepath.Clean(ev.Name)
	base := filepath.Base(cleanPath)
	if isIgnoredWatchFile(base) {
		return
	}

	// If a new directory was created, dynamically track it recursively.
	isNewDir := false
	if ev.Op&fsnotify.Create != 0 {
		if st, err := os.Stat(cleanPath); err == nil && st.IsDir() {
			if isIgnoredWatchDir(base) {
				return
			}
			isNewDir = true
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}

	for _, wp := range m.projects {
		rel, ok := relativeUnder(wp.rootDir, cleanPath)
		if !ok {
			continue
		}
		if hasIgnoredSegment(rel) {
			continue
		}

		if isNewDir {
			_ = filepath.WalkDir(cleanPath, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return nil
				}
				if d.IsDir() {
					if isIgnoredWatchDir(d.Name()) {
						return filepath.SkipDir
					}
					_ = m.addDirRefLocked(wp, filepath.Clean(p))
				}
				return nil
			})
			continue
		}

		wp.pending[rel] = struct{}{}
		projectID := wp.id
		if wp.timer != nil {
			wp.timer.Stop()
		}
		wp.timer = time.AfterFunc(m.debounce, func() {
			m.flushProject(projectID)
		})
	}
}

func (m *WatcherManager) flushProject(projectID string) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	wp, ok := m.projects[projectID]
	if !ok || len(wp.pending) == 0 {
		m.mu.Unlock()
		return
	}
	files := make([]string, 0, len(wp.pending))
	for rel := range wp.pending {
		files = append(files, rel)
	}
	wp.pending = make(map[string]struct{})
	wp.timer = nil
	cb := m.onReload
	m.mu.Unlock()

	slices.Sort(files)
	cssOnly := len(files) > 0
	for _, f := range files {
		if !strings.EqualFold(filepath.Ext(f), ".css") {
			cssOnly = false
			break
		}
	}

	if cb != nil {
		cb(projectID, files, cssOnly)
	}
}

func relativeUnder(rootDir, target string) (string, bool) {
	rel, err := filepath.Rel(rootDir, target)
	if err != nil {
		return "", false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func isIgnoredWatchDir(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".svn", ".hg", "node_modules", ".pnpm-store", "vendor", "__pycache__", ".idea", ".vscode", ".cache", "__macosx":
		return true
	default:
		return false
	}
}

func isIgnoredWatchFile(base string) bool {
	lower := strings.ToLower(base)
	if lower == ".ds_store" || lower == "thumbs.db" || lower == "desktop.ini" || lower == "4913" {
		return true
	}
	if strings.HasPrefix(lower, ".#") || strings.HasPrefix(lower, "~$") {
		return true
	}
	if strings.HasSuffix(lower, ".swp") || strings.HasSuffix(lower, ".swo") || strings.HasSuffix(lower, ".swx") ||
		strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, "~") || strings.HasSuffix(lower, ".bak") {
		return true
	}
	return false
}

func hasIgnoredSegment(posixRel string) bool {
	for _, seg := range strings.Split(posixRel, "/") {
		if isIgnoredWatchDir(seg) {
			return true
		}
	}
	return false
}
