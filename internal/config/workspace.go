package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/devsite/devsite/internal/domain"
)

// WorkspaceFileName is the project-root workspace configuration filename.
// It is safe to commit to Git and MUST NEVER store credentials or tokens.
const WorkspaceFileName = ".devsite.json"

// WorkspaceConfig corresponds to <project>/.devsite.json (physically isolated from credentials).
type WorkspaceConfig struct {
	ProjectSlug   string            `json:"projectSlug"`
	Remote        string            `json:"remote,omitempty"`
	RootDir       string            `json:"rootDir,omitempty"`
	Entry         string            `json:"entry,omitempty"`
	BuildCmd      string            `json:"buildCmd,omitempty"`
	Ignore        []string          `json:"ignore,omitempty"`
	DefaultAccess domain.AccessMode `json:"defaultAccess,omitempty"`
	DefaultTTL    string            `json:"defaultTTL,omitempty"`
}

var forbiddenWorkspaceKeys = map[string]struct{}{
	"token":         {},
	"apitoken":      {},
	"api_token":     {},
	"apikey":        {},
	"api_key":       {},
	"password":      {},
	"passwordhash":  {},
	"password_hash": {},
	"secret":        {},
	"credentials":   {},
	"authorization": {},
}

// WorkspacePath returns the absolute path to .devsite.json inside dir.
func WorkspacePath(dir string) string {
	return filepath.Join(dir, WorkspaceFileName)
}

// LoadWorkspaceConfig reads <dir>/.devsite.json and returns any security warnings
// if forbidden secret-like keys are found in the raw JSON file.
func LoadWorkspaceConfig(dir string) (*WorkspaceConfig, []string, error) {
	data, err := os.ReadFile(WorkspacePath(dir))
	if err != nil {
		return nil, nil, err
	}

	var rawMap map[string]any
	if err := json.Unmarshal(data, &rawMap); err != nil {
		return nil, nil, domain.WrapError(domain.ErrInvalidRequest, "invalid .devsite.json syntax", err)
	}

	var warnings []string
	for k := range rawMap {
		if _, bad := forbiddenWorkspaceKeys[strings.ToLower(strings.TrimSpace(k))]; bad {
			warnings = append(warnings, fmt.Sprintf("security warning: .devsite.json contains forbidden secret key %q; remove it immediately and rotate exposed credentials", k))
		}
	}

	var cfg WorkspaceConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, warnings, domain.WrapError(domain.ErrInvalidRequest, "invalid .devsite.json structure", err)
	}
	return &cfg, warnings, nil
}

// LoadWorkspaceConfigOptional loads .devsite.json if present, returning (nil, nil, nil) when not found.
func LoadWorkspaceConfigOptional(dir string) (*WorkspaceConfig, []string, error) {
	cfg, warnings, err := LoadWorkspaceConfig(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	return cfg, warnings, err
}

// SaveWorkspaceConfig atomically writes .devsite.json into dir (temp file -> fsync -> rename).
func SaveWorkspaceConfig(dir string, cfg *WorkspaceConfig) error {
	if cfg == nil {
		return domain.NewError(domain.ErrInvalidRequest, "workspace config is nil")
	}
	if cfg.ProjectSlug != "" {
		if err := domain.ValidateSlug(cfg.ProjectSlug); err != nil {
			return err
		}
	}
	if cfg.DefaultAccess != "" {
		if err := domain.ValidateAccessMode(cfg.DefaultAccess); err != nil {
			return err
		}
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "failed to marshal workspace config", err)
	}
	data = append(data, '\n')

	return atomicWriteFile(WorkspacePath(dir), data, 0o644)
}
