package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

func TestWorkspaceConfigIsolationAndWarnings(t *testing.T) {
	dir := t.TempDir()
	cfg := &WorkspaceConfig{
		ProjectSlug:   "checkout-redesign",
		Remote:        "https://proto.example.com",
		RootDir:       "./dist",
		Entry:         "index.html",
		BuildCmd:      "npm run build",
		Ignore:        []string{"*.map"},
		DefaultAccess: domain.AccessPassword,
		DefaultTTL:    "7d",
	}

	if err := SaveWorkspaceConfig(dir, cfg); err != nil {
		t.Fatalf("SaveWorkspaceConfig failed: %v", err)
	}
	loaded, warnings, err := LoadWorkspaceConfig(dir)
	if err != nil {
		t.Fatalf("LoadWorkspaceConfig failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if loaded.ProjectSlug != "checkout-redesign" || loaded.DefaultAccess != domain.AccessPassword {
		t.Errorf("loaded config mismatch: %+v", loaded)
	}

	// Simulate someone accidentally placing a token inside .devsite.json.
	if err := os.WriteFile(filepath.Join(dir, WorkspaceFileName), []byte(`{"projectSlug":"demo","token":"dsk_leaked"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, warnings, err = LoadWorkspaceConfig(dir)
	if err != nil {
		t.Fatalf("LoadWorkspaceConfig with warning failed: %v", err)
	}
	if len(warnings) == 0 || !strings.Contains(warnings[0], "token") {
		t.Errorf("expected secret key warning, got %v", warnings)
	}
}

func TestCredentialsMultiRemoteAndEnvOverrides(t *testing.T) {
	devsiteDir := t.TempDir()

	cf := &CredentialsFile{}
	cf.SetRemote("prod", "https://proto.example.com/", "dsk_prodtoken123", true)
	cf.SetRemote("staging", "https://stage.example.com", "dsk_stagetoken456", false)
	if err := SaveCredentials(devsiteDir, cf); err != nil {
		t.Fatalf("SaveCredentials failed: %v", err)
	}

	// Active remote resolution.
	t.Setenv(EnvDevSiteRemote, "")
	t.Setenv(EnvDevSiteToken, "")
	res, _, err := ResolveRemote(devsiteDir, "")
	if err != nil {
		t.Fatalf("ResolveRemote active failed: %v", err)
	}
	if res.BaseURL != "https://proto.example.com" || res.Token != "dsk_prodtoken123" || res.Source != "credentials" {
		t.Errorf("unexpected active remote: %+v", res)
	}

	// Named remote resolution.
	res, _, err = ResolveRemote(devsiteDir, "staging")
	if err != nil {
		t.Fatalf("ResolveRemote staging failed: %v", err)
	}
	if res.BaseURL != "https://stage.example.com" || res.Token != "dsk_stagetoken456" {
		t.Errorf("unexpected staging remote: %+v", res)
	}

	// URL match resolution.
	res, _, err = ResolveRemote(devsiteDir, "https://stage.example.com/")
	if err != nil || res.Token != "dsk_stagetoken456" {
		t.Errorf("ResolveRemote by URL failed: (%+v, %v)", res, err)
	}

	// Env override precedence.
	t.Setenv(EnvDevSiteRemote, "https://env.example.com/")
	t.Setenv(EnvDevSiteToken, "dsk_envoverride999")
	res, _, err = ResolveRemote(devsiteDir, "")
	if err != nil {
		t.Fatalf("ResolveRemote env failed: %v", err)
	}
	if res.BaseURL != "https://env.example.com" || res.Token != "dsk_envoverride999" || res.Source != "env" {
		t.Errorf("unexpected env override result: %+v", res)
	}
}

func TestServerConfigAndLocalLock(t *testing.T) {
	t.Setenv("DEVSITE_LISTEN", ":9090")
	t.Setenv("DEVSITE_DATA_DIR", "/tmp/devsite")
	t.Setenv("DEVSITE_PUBLIC_URL", "https://proto.example.com/")
	t.Setenv("DEVSITE_PREVIEW_DOMAIN", "*.preview.example.com")
	t.Setenv("DEVSITE_GC_GRACE_PERIOD", "12h")
	t.Setenv("DEVSITE_COOKIE_SECURE", "")

	sc, err := LoadServerConfigFromEnv()
	if err != nil {
		t.Fatalf("LoadServerConfigFromEnv failed: %v", err)
	}
	if err := sc.Validate(); err != nil {
		t.Fatalf("ServerConfig Validate failed: %v", err)
	}
	if sc.SandboxMode() != "subdomain" || sc.PreviewDomain != "preview.example.com" {
		t.Errorf("unexpected sandbox config: %+v", sc)
	}
	if !sc.CookieSecure {
		t.Errorf("expected CookieSecure=true for https PublicURL")
	}

	// Local config & lockfile roundtrip
	devsiteDir := t.TempDir()
	t.Setenv(EnvDevSiteHome, devsiteDir)
	lc, err := DefaultLocalConfig()
	if err != nil {
		t.Fatalf("DefaultLocalConfig failed: %v", err)
	}
	if lc.ListenAddr() != "127.0.0.1:4173" {
		t.Errorf("default ListenAddr = %q, want 127.0.0.1:4173", lc.ListenAddr())
	}

	lock := &LocalLockInfo{
		PID:       12345,
		Addr:      "127.0.0.1:4173",
		BaseURL:   "http://127.0.0.1:4173",
		Version:   "0.1.0",
		StartedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := WriteLocalLock(devsiteDir, lock); err != nil {
		t.Fatalf("WriteLocalLock failed: %v", err)
	}
	got, err := ReadLocalLock(devsiteDir)
	if err != nil {
		t.Fatalf("ReadLocalLock failed: %v", err)
	}
	if got.PID != 12345 || got.Addr != "127.0.0.1:4173" {
		t.Errorf("ReadLocalLock mismatch: %+v", got)
	}
	if err := RemoveLocalLock(devsiteDir); err != nil {
		t.Fatalf("RemoveLocalLock failed: %v", err)
	}
	if _, err := ReadLocalLock(devsiteDir); !os.IsNotExist(err) {
		t.Errorf("expected os.ErrNotExist after removal, got %v", err)
	}
}
