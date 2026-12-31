package mcpserver

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const randomSlugAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// PrototypeBinding links a local discovered prototype ID to its remote random-slug site.
// Never store tokens or passwords here.
type PrototypeBinding struct {
	ProtoID          string `json:"protoId"`
	TargetPath       string `json:"targetPath"`
	Title            string `json:"title,omitempty"`
	ProjectSlug      string `json:"projectSlug"`
	RemoteBaseURL    string `json:"remoteBaseUrl"`
	LastPublishedVer int    `json:"lastPublishedVer"`
	LastContentHash  string `json:"lastContentHash,omitempty"`
	PublishedAt      string `json:"publishedAt,omitempty"`
}

// UIPrefs stores non-sensitive MCP App UI preferences persisted in ${PLUGIN_DATA}/state.json.
type UIPrefs struct {
	LastProjectSlug string `json:"lastProjectSlug,omitempty"`
	ActiveTab       string `json:"activeTab,omitempty"`
}

// PluginState holds non-sensitive runtime state persisted to ${PLUGIN_DATA}/state.json.
// NEVER store API tokens, passwords, or secrets here.
type PluginState struct {
	UIPrefs       UIPrefs                     `json:"uiPrefs"`
	LastPublished map[string]int              `json:"lastPublished,omitempty"`
	Bindings      map[string]PrototypeBinding `json:"bindings,omitempty"`
	LastProtoID   string                      `json:"lastProtoId,omitempty"`
	UpdatedAt     string                      `json:"updatedAt,omitempty"`
}

// GenerateRandomSlug returns a collision-resistant 8-character lowercase alphanumeric slug.
func GenerateRandomSlug() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		// Deterministic time fallback only if OS CSPRNG fails.
		ns := time.Now().UnixNano()
		for i := range b {
			b[i] = randomSlugAlphabet[int((ns>>uint(i*4))&0x7f)%len(randomSlugAlphabet)]
		}
		return string(b)
	}
	for i := range b {
		b[i] = randomSlugAlphabet[int(b[i])%len(randomSlugAlphabet)]
	}
	return string(b)
}

// LoadWorkspaceHint reads ${PLUGIN_DATA}/workspace.json written by the SessionStart hook.
func LoadWorkspaceHint(dataDir string) []string {
	d := strings.TrimSpace(dataDir)
	if d == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(d, "workspace.json"))
	if err != nil {
		return nil
	}
	var hint struct {
		Cwd            string   `json:"cwd"`
		WorkspacePaths []string `json:"workspacePaths"`
	}
	if err := json.Unmarshal(raw, &hint); err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	add(hint.Cwd)
	for _, wp := range hint.WorkspacePaths {
		add(wp)
	}
	return out
}

// SaveWorkspaceHint atomically writes ${PLUGIN_DATA}/workspace.json with non-sensitive workspace paths.
func SaveWorkspaceHint(dataDir, cwd string, workspacePaths []string) error {
	d := strings.TrimSpace(dataDir)
	if d == "" {
		return nil
	}
	seen := map[string]struct{}{}
	dedup := make([]string, 0, len(workspacePaths))
	for _, wp := range workspacePaths {
		wp = strings.TrimSpace(wp)
		if wp == "" {
			continue
		}
		clean := filepath.Clean(wp)
		key := clean
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		dedup = append(dedup, clean)
	}
	cleanCwd := strings.TrimSpace(cwd)
	if cleanCwd != "" {
		cleanCwd = filepath.Clean(cleanCwd)
	}
	if err := os.MkdirAll(d, 0o750); err != nil {
		return err
	}
	payload := map[string]any{
		"cwd":            cleanCwd,
		"workspacePaths": dedup,
		"updatedAt":      time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return writeFileAtomic(filepath.Join(d, "workspace.json"), raw, 0o600)
}

type stateStore struct {
	mu      sync.Mutex
	dataDir string
}

func newStateStore(dataDir string) *stateStore {
	return &stateStore{dataDir: strings.TrimSpace(dataDir)}
}

func (s *stateStore) statePath() string {
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "state.json")
}

func (s *stateStore) Load() PluginState {
	s.mu.Lock()
	defer s.mu.Unlock()

	st := PluginState{
		UIPrefs:       UIPrefs{ActiveTab: "overview"},
		LastPublished: map[string]int{},
		Bindings:      map[string]PrototypeBinding{},
	}
	p := s.statePath()
	if p == "" {
		return st
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return st
	}
	var parsed PluginState
	if err := json.Unmarshal(data, &parsed); err != nil {
		return st
	}
	if parsed.UIPrefs.ActiveTab == "" {
		parsed.UIPrefs.ActiveTab = "overview"
	}
	if parsed.LastPublished == nil {
		parsed.LastPublished = map[string]int{}
	}
	if parsed.Bindings == nil {
		parsed.Bindings = map[string]PrototypeBinding{}
	}
	return parsed
}

func (s *stateStore) Save(st PluginState) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	p := s.statePath()
	if p == "" {
		return nil
	}
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if st.UIPrefs.ActiveTab == "" {
		st.UIPrefs.ActiveTab = "overview"
	}
	if st.LastPublished == nil {
		st.LastPublished = map[string]int{}
	}
	if st.Bindings == nil {
		st.Bindings = map[string]PrototypeBinding{}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return writeFileAtomic(p, raw, 0o600)
}

func (s *stateStore) Update(fn func(*PluginState)) (PluginState, error) {
	st := s.Load()
	fn(&st)
	if err := s.Save(st); err != nil {
		return st, err
	}
	return st, nil
}

func writeFileAtomic(destPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(destPath)
	tmp, err := os.CreateTemp(dir, ".tmp-state-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if runtime.GOOS != "windows" {
		_ = tmp.Chmod(perm)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, destPath); err != nil {
		// Windows fallback when destination exists and concurrent reader holds handle briefly.
		if errors.Is(err, os.ErrExist) || runtime.GOOS == "windows" {
			_ = os.Remove(destPath)
			if err2 := os.Rename(tmpName, destPath); err2 == nil {
				cleanup = false
				return nil
			}
		}
		return err
	}
	cleanup = false
	return nil
}
