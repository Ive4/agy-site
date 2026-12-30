package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	DefaultLocalHost      = "127.0.0.1"
	DefaultLocalPort      = 4173
	DefaultLocalPortRange = 11 // 4173..4183
	LocalLockFileName     = "locald.lock"
	LocalDBFileName       = "local.db"
)

// LocalConfig holds configuration for the local prototype daemon (`devsite local`).
type LocalConfig struct {
	ListenHost        string
	Port              int
	PortRange         int
	AllowLAN          bool
	DevSiteDir        string
	DebounceDuration  time.Duration
	HeartbeatInterval time.Duration
}

// DefaultLocalConfig returns defaults listening strictly on 127.0.0.1:4173.
func DefaultLocalConfig() (*LocalConfig, error) {
	dir, err := DefaultDevSiteDir()
	if err != nil {
		return nil, err
	}
	return &LocalConfig{
		ListenHost:        DefaultLocalHost,
		Port:              DefaultLocalPort,
		PortRange:         DefaultLocalPortRange,
		AllowLAN:          false,
		DevSiteDir:        dir,
		DebounceDuration:  150 * time.Millisecond,
		HeartbeatInterval: 25 * time.Second,
	}, nil
}

// ListenAddr returns the preferred host:port string.
func (c *LocalConfig) ListenAddr() string {
	host := c.ListenHost
	if host == "" {
		host = DefaultLocalHost
	}
	port := c.Port
	if port <= 0 {
		port = DefaultLocalPort
	}
	return fmt.Sprintf("%s:%d", host, port)
}

// LocalDBPath returns the path to ~/.devsite/local.db.
func (c *LocalConfig) LocalDBPath() string {
	return filepath.Join(c.DevSiteDir, LocalDBFileName)
}

// LocalLockInfo is persisted to ~/.devsite/locald.lock for daemon discovery.
type LocalLockInfo struct {
	PID       int       `json:"pid"`
	Addr      string    `json:"addr"`
	BaseURL   string    `json:"base_url"`
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
}

// LocalLockPath returns the path to locald.lock inside devsiteDir.
func LocalLockPath(devsiteDir string) string {
	return filepath.Join(devsiteDir, LocalLockFileName)
}

// ReadLocalLock reads ~/.devsite/locald.lock. Returns os.ErrNotExist if missing.
func ReadLocalLock(devsiteDir string) (*LocalLockInfo, error) {
	if devsiteDir == "" {
		var err error
		devsiteDir, err = DefaultDevSiteDir()
		if err != nil {
			return nil, err
		}
	}
	data, err := os.ReadFile(LocalLockPath(devsiteDir))
	if err != nil {
		return nil, err
	}
	var info LocalLockInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("parse locald.lock: %w", err)
	}
	return &info, nil
}

// WriteLocalLock atomically persists locald.lock with 0600 permissions.
func WriteLocalLock(devsiteDir string, info *LocalLockInfo) error {
	if devsiteDir == "" {
		var err error
		devsiteDir, err = DefaultDevSiteDir()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(devsiteDir, 0o700); err != nil {
		return fmt.Errorf("create devsite dir: %w", err)
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal locald.lock: %w", err)
	}
	data = append(data, '\n')
	return atomicWriteFile(LocalLockPath(devsiteDir), data, 0o600)
}

// RemoveLocalLock deletes locald.lock, ignoring os.ErrNotExist.
func RemoveLocalLock(devsiteDir string) error {
	if devsiteDir == "" {
		var err error
		devsiteDir, err = DefaultDevSiteDir()
		if err != nil {
			return err
		}
	}
	err := os.Remove(LocalLockPath(devsiteDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
