package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

const (
	DefaultServerListenAddr  = "127.0.0.1:8080"
	DefaultServerDataDir     = "./data"
	DefaultServerPublicURL   = "http://127.0.0.1:8080"
	DefaultGCGracePeriod     = 24 * time.Hour
	DefaultUploadSessionTTL  = 30 * time.Minute
	DefaultMaxFileBytes      = 50 * 1024 * 1024  // 50 MiB
	DefaultMaxVersionBytes   = 200 * 1024 * 1024 // 200 MiB
	DefaultMaxArchiveBytes   = 100 * 1024 * 1024 // 100 MiB
	DefaultMaxFiles          = 5000
	DefaultSessionTTL        = 7 * 24 * time.Hour
	DefaultAccessTokenTTL    = 12 * time.Hour
)

// ServerConfig holds runtime configuration for `devsite serve`.
type ServerConfig struct {
	ListenAddr        string
	DataDir           string
	PublicURL         string
	PreviewDomain     string
	AdminPasswordHash string
	AdminPassword     string
	SessionSecret     string
	GCGracePeriod     time.Duration
	CookieSecure      bool
	CookieSecureSet   bool
	AllowFrameEmbed   bool
	MaxFileBytes      int64
	MaxVersionBytes   int64
	MaxArchiveBytes   int64
	MaxFiles          int
	UploadSessionTTL  time.Duration
	SessionTTL        time.Duration
	AccessTokenTTL    time.Duration
	LogLevel          string
}

// DefaultServerConfig returns a ServerConfig populated with safe production defaults.
func DefaultServerConfig() *ServerConfig {
	return &ServerConfig{
		ListenAddr:       DefaultServerListenAddr,
		DataDir:          DefaultServerDataDir,
		PublicURL:        DefaultServerPublicURL,
		GCGracePeriod:    DefaultGCGracePeriod,
		MaxFileBytes:     DefaultMaxFileBytes,
		MaxVersionBytes:  DefaultMaxVersionBytes,
		MaxArchiveBytes:  DefaultMaxArchiveBytes,
		MaxFiles:         DefaultMaxFiles,
		UploadSessionTTL: DefaultUploadSessionTTL,
		SessionTTL:       DefaultSessionTTL,
		AccessTokenTTL:   DefaultAccessTokenTTL,
		LogLevel:         "info",
	}
}

// LoadServerConfigFromEnv builds a ServerConfig from DEVSITE_* environment variables overlaid on defaults.
func LoadServerConfigFromEnv() (*ServerConfig, error) {
	cfg := DefaultServerConfig()

	if v := strings.TrimSpace(os.Getenv("DEVSITE_LISTEN")); v != "" {
		cfg.ListenAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_DATA_DIR")); v != "" {
		cfg.DataDir = v
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_PUBLIC_URL")); v != "" {
		cfg.PublicURL = NormalizeBaseURL(v)
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_PREVIEW_DOMAIN")); v != "" {
		cfg.PreviewDomain = strings.ToLower(strings.TrimPrefix(v, "*."))
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_ADMIN_PASSWORD_HASH")); v != "" {
		cfg.AdminPasswordHash = v
	}
	if v := os.Getenv("DEVSITE_ADMIN_PASSWORD"); v != "" {
		cfg.AdminPassword = v
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_SESSION_SECRET")); v != "" {
		cfg.SessionSecret = v
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_GC_GRACE_PERIOD")); v != "" {
		dur, err := time.ParseDuration(v)
		if err != nil {
			return nil, domain.WrapError(domain.ErrInvalidRequest, "invalid DEVSITE_GC_GRACE_PERIOD", err)
		}
		cfg.GCGracePeriod = dur
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_COOKIE_SECURE")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, domain.WrapError(domain.ErrInvalidRequest, "invalid DEVSITE_COOKIE_SECURE", err)
		}
		cfg.CookieSecure = b
		cfg.CookieSecureSet = true
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_ALLOW_FRAME_EMBED")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, domain.WrapError(domain.ErrInvalidRequest, "invalid DEVSITE_ALLOW_FRAME_EMBED", err)
		}
		cfg.AllowFrameEmbed = b
	}
	if v := strings.TrimSpace(os.Getenv("DEVSITE_LOG_LEVEL")); v != "" {
		cfg.LogLevel = strings.ToLower(v)
	}

	cfg.Finalize()
	return cfg, nil
}

// Finalize normalizes derived fields such as PublicURL and CookieSecure.
func (c *ServerConfig) Finalize() {
	c.PublicURL = NormalizeBaseURL(c.PublicURL)
	c.PreviewDomain = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.PreviewDomain), "*."))
	if !c.CookieSecureSet {
		c.CookieSecure = strings.HasPrefix(strings.ToLower(c.PublicURL), "https://")
	}
}

// SandboxMode returns "subdomain" when PreviewDomain is configured, otherwise "single_domain".
func (c *ServerConfig) SandboxMode() string {
	if c != nil && strings.TrimSpace(c.PreviewDomain) != "" {
		return "subdomain"
	}
	return "single_domain"
}

// Validate checks required ServerConfig fields and safety bounds.
func (c *ServerConfig) Validate() error {
	if strings.TrimSpace(c.ListenAddr) == "" {
		return domain.NewError(domain.ErrInvalidRequest, "listen address cannot be empty")
	}
	if strings.TrimSpace(c.DataDir) == "" {
		return domain.NewError(domain.ErrInvalidRequest, "data directory cannot be empty")
	}
	if c.GCGracePeriod < 0 {
		return domain.NewError(domain.ErrInvalidRequest, "gc grace period cannot be negative")
	}
	if c.MaxFileBytes <= 0 || c.MaxVersionBytes <= 0 || c.MaxArchiveBytes <= 0 || c.MaxFiles <= 0 {
		return domain.NewError(domain.ErrInvalidRequest, "size and file count limits must be positive")
	}
	if c.PublicURL != "" && !strings.HasPrefix(c.PublicURL, "http://") && !strings.HasPrefix(c.PublicURL, "https://") {
		return domain.NewError(domain.ErrInvalidRequest, fmt.Sprintf("public URL must start with http:// or https://, got %q", c.PublicURL))
	}
	return nil
}
