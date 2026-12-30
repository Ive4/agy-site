package mcpserver

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// UIPrefs stores non-sensitive MCP App UI preferences persisted in ${PLUGIN_DATA}/state.json.
type UIPrefs struct {
	LastProjectSlug string `json:"lastProjectSlug,omitempty"`
	ActiveTab       string `json:"activeTab,omitempty"`
}

// PluginState holds non-sensitive runtime state persisted to ${PLUGIN_DATA}/state.json.
// NEVER store API tokens, passwords, or secrets here.
type PluginState struct {
	UIPrefs        UIPrefs        `json:"uiPrefs"`
	LastPublished  map[string]int `json:"lastPublished,omitempty"`
	UpdatedAt      string         `json:"updatedAt,omitempty"`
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
