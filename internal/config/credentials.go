package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

const (
	CredentialsFileName = "credentials.json"
	EnvDevSiteHome      = "DEVSITE_HOME"
	EnvDevSiteRemote    = "DEVSITE_REMOTE"
	EnvDevSiteToken     = "DEVSITE_TOKEN"
)

// CredentialsFile corresponds to ~/.devsite/credentials.json (0600 permissions).
type CredentialsFile struct {
	ActiveRemote string                      `json:"active_remote"`
	Remotes      map[string]RemoteCredential `json:"remotes"`
}

// RemoteCredential holds a named remote endpoint and its API token.
type RemoteCredential struct {
	Name      string `json:"name"`
	BaseURL   string `json:"base_url"`
	Token     string `json:"token"`
	UpdatedAt string `json:"updated_at"`
}

// ResolvedRemote holds the effective remote URL and API token after merging CLI args, env vars, and credentials.json.
type ResolvedRemote struct {
	Name    string
	BaseURL string
	Token   string
	Source  string // "env" | "credentials"
}

// DefaultDevSiteDir resolves ~/.devsite (or $DEVSITE_HOME if set).
func DefaultDevSiteDir() (string, error) {
	if custom := strings.TrimSpace(os.Getenv(EnvDevSiteHome)); custom != "" {
		return custom, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, ".devsite"), nil
}

// CredentialsPath returns the path to credentials.json within devsiteDir.
func CredentialsPath(devsiteDir string) string {
	return filepath.Join(devsiteDir, CredentialsFileName)
}

// LoadCredentials reads credentials.json from devsiteDir.
// If the file does not exist, an empty initialized CredentialsFile is returned with no error.
// On Unix systems, if file permissions are wider than 0600, a security warning is returned.
func LoadCredentials(devsiteDir string) (*CredentialsFile, []string, error) {
	if devsiteDir == "" {
		var err error
		devsiteDir, err = DefaultDevSiteDir()
		if err != nil {
			return nil, nil, err
		}
	}

	credPath := CredentialsPath(devsiteDir)
	info, err := os.Stat(credPath)
	if errors.Is(err, os.ErrNotExist) {
		return &CredentialsFile{Remotes: map[string]RemoteCredential{}}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}

	var warnings []string
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			warnings = append(warnings, fmt.Sprintf("security warning: %s has overly permissive mode %04o (expected 0600)", credPath, perm))
		}
	}

	data, err := os.ReadFile(credPath)
	if err != nil {
		return nil, warnings, err
	}

	var cf CredentialsFile
	if len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, &cf); err != nil {
			return nil, warnings, domain.WrapError(domain.ErrInvalidRequest, "invalid credentials.json syntax", err)
		}
	}
	if cf.Remotes == nil {
		cf.Remotes = map[string]RemoteCredential{}
	}
	return &cf, warnings, nil
}

// SaveCredentials atomically writes credentials.json with 0600 permissions inside a 0700 directory.
func SaveCredentials(devsiteDir string, cf *CredentialsFile) error {
	if devsiteDir == "" {
		var err error
		devsiteDir, err = DefaultDevSiteDir()
		if err != nil {
			return err
		}
	}
	if cf == nil {
		return domain.NewError(domain.ErrInvalidRequest, "credentials file is nil")
	}
	if cf.Remotes == nil {
		cf.Remotes = map[string]RemoteCredential{}
	}
	if err := os.MkdirAll(devsiteDir, 0o700); err != nil {
		return fmt.Errorf("create devsite dir: %w", err)
	}
	data, err := json.MarshalIndent(cf, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal credentials: %w", err)
	}
	data = append(data, '\n')
	return atomicWriteFile(CredentialsPath(devsiteDir), data, 0o600)
}

// SetRemote inserts or updates a named remote credential and optionally sets it as active.
func (cf *CredentialsFile) SetRemote(name, baseURL, token string, setActive bool) {
	if cf.Remotes == nil {
		cf.Remotes = map[string]RemoteCredential{}
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "default"
	}
	cf.Remotes[name] = RemoteCredential{
		Name:      name,
		BaseURL:   NormalizeBaseURL(baseURL),
		Token:     strings.TrimSpace(token),
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if setActive || cf.ActiveRemote == "" {
		cf.ActiveRemote = name
	}
}

// DeleteRemote removes a named remote and updates ActiveRemote if needed.
func (cf *CredentialsFile) DeleteRemote(name string) bool {
	if cf == nil || cf.Remotes == nil {
		return false
	}
	if _, ok := cf.Remotes[name]; !ok {
		return false
	}
	delete(cf.Remotes, name)
	if cf.ActiveRemote == name {
		cf.ActiveRemote = ""
		for k := range cf.Remotes {
			cf.ActiveRemote = k
			break
		}
	}
	return true
}

// ResolveRemote resolves the effective remote BaseURL and API Token using precedence:
//   - Remote URL: preferredRemote (URL or alias) > DEVSITE_REMOTE > credentials active_remote
//   - Token:      DEVSITE_TOKEN > matched credential entry in credentials.json
func ResolveRemote(devsiteDir, preferredRemote string) (*ResolvedRemote, []string, error) {
	cf, warnings, err := LoadCredentials(devsiteDir)
	if err != nil {
		return nil, warnings, err
	}

	envRemote := strings.TrimSpace(os.Getenv(EnvDevSiteRemote))
	envToken := strings.TrimSpace(os.Getenv(EnvDevSiteToken))

	target := strings.TrimSpace(preferredRemote)
	if target == "" {
		target = envRemote
	}

	var matched *RemoteCredential
	var baseURL string
	var remoteName string

	if target != "" {
		// 1. Check alias match in credentials.json
		if rc, ok := cf.Remotes[target]; ok {
			cp := rc
			matched = &cp
			baseURL = NormalizeBaseURL(rc.BaseURL)
			remoteName = rc.Name
		} else {
			// 2. Treat target as URL and check URL match in credentials.json
			normTarget := NormalizeBaseURL(target)
			baseURL = normTarget
			for name, rc := range cf.Remotes {
				if NormalizeBaseURL(rc.BaseURL) == normTarget {
					cp := rc
					matched = &cp
					remoteName = name
					break
				}
			}
		}
	} else if cf.ActiveRemote != "" {
		if rc, ok := cf.Remotes[cf.ActiveRemote]; ok {
			cp := rc
			matched = &cp
			baseURL = NormalizeBaseURL(rc.BaseURL)
			remoteName = rc.Name
		}
	}

	if baseURL == "" {
		return nil, warnings, domain.NewError(domain.ErrUnauthenticated, "no remote configured; run 'devsite login' or set DEVSITE_REMOTE")
	}

	res := &ResolvedRemote{
		Name:    remoteName,
		BaseURL: baseURL,
	}
	if envToken != "" {
		res.Token = envToken
		res.Source = "env"
	} else if matched != nil && matched.Token != "" {
		res.Token = matched.Token
		res.Source = "credentials"
	} else {
		return nil, warnings, domain.NewError(domain.ErrUnauthenticated, fmt.Sprintf("no API token found for remote %q; run 'devsite login' or set DEVSITE_TOKEN", baseURL))
	}

	return res, warnings, nil
}

// NormalizeBaseURL trims whitespace and trailing slashes from a remote URL.
func NormalizeBaseURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func atomicWriteFile(destPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-devsite-*")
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

	if err := tmp.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		_ = tmp.Close()
		return err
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
		return err
	}
	cleanup = false
	return nil
}
