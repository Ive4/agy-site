package main

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/server"
	"github.com/devsite/devsite/internal/storage/cas"
	"github.com/devsite/devsite/internal/store/sqlite"
	"github.com/devsite/devsite/internal/tunnel"
	"github.com/spf13/cobra"
)

func newServeCmd() *cobra.Command {
	var (
		listenAddr          string
		dataDir             string
		adminPassword       string
		publicURL           string
		previewDomain       string
		sessionSecret       string
		allowInsecureCookie bool
		allowFrameEmbed     bool
		tunnelMode          string
		logLevel            string
	)

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the remote DevSite HTTP server (/api/v1/, /admin/, /s/, /raw/)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.LoadServerConfigFromEnv()
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("listen") {
				cfg.ListenAddr = listenAddr
			}
			if cmd.Flags().Changed("data-dir") {
				cfg.DataDir = dataDir
			}
			if cmd.Flags().Changed("admin-password") {
				cfg.AdminPassword = adminPassword
			}
			if cmd.Flags().Changed("public-url") {
				cfg.PublicURL = publicURL
			}
			if cmd.Flags().Changed("preview-domain") {
				cfg.PreviewDomain = previewDomain
			}
			if cmd.Flags().Changed("session-secret") {
				cfg.SessionSecret = sessionSecret
			}
			if cmd.Flags().Changed("allow-insecure-cookie") {
				cfg.CookieSecure = !allowInsecureCookie
				cfg.CookieSecureSet = true
			}
			if cmd.Flags().Changed("allow-frame-embed") {
				cfg.AllowFrameEmbed = allowFrameEmbed
			}
			if cmd.Flags().Changed("log-level") {
				cfg.LogLevel = logLevel
			}

			generatedPassword := ""
			if strings.TrimSpace(cfg.AdminPassword) == "" && strings.TrimSpace(cfg.AdminPasswordHash) == "" {
				generatedPassword = idgen.NewRandomHex(12)
				cfg.AdminPassword = generatedPassword
			}

			cfg.Finalize()
			if err := cfg.Validate(); err != nil {
				return err
			}

			dbPath := filepath.Join(cfg.DataDir, "devsite.db")
			st, err := sqlite.OpenServerDB(dbPath)
			if err != nil {
				return fmt.Errorf("open server db: %w", err)
			}
			defer st.Close()

			bs, err := cas.New(cfg.DataDir, st)
			if err != nil {
				return fmt.Errorf("init CAS storage: %w", err)
			}

			logger := newStderrLogger(cfg.LogLevel)

			var tunProvider tunnel.TunnelProvider
			if strings.TrimSpace(tunnelMode) != "" {
				switch strings.ToLower(strings.TrimSpace(tunnelMode)) {
				case "cloudflared", "cloudflare":
					tunProvider = tunnel.NewCloudflaredProvider()
				case "tailscale":
					tunProvider = tunnel.NewTailscaleProvider()
				default:
					return fmt.Errorf("unsupported --tunnel provider %q (supported: cloudflared, tailscale)", tunnelMode)
				}
			}

			srv, err := server.New(*cfg, st, bs, logger)
			if err != nil {
				return fmt.Errorf("init devsite server: %w", err)
			}

			if generatedPassword != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "Generated initial admin password (save it now or set DEVSITE_ADMIN_PASSWORD): %s\n", generatedPassword)
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			if tunProvider != nil {
				localTarget := buildLocalTargetURL(cfg.ListenAddr)
				pubURL, err := tunProvider.Start(ctx, localTarget)
				if err != nil {
					return fmt.Errorf("start %s tunnel: %w", tunProvider.Name(), err)
				}
				defer func() { _ = tunProvider.Stop() }()
				fmt.Fprintf(cmd.ErrOrStderr(), "Tunnel (%s) active: %s -> %s\n", tunProvider.Name(), pubURL, localTarget)
			}

			return srv.ListenAndServe(ctx)
		},
	}

	cmd.Flags().StringVar(&listenAddr, "listen", config.DefaultServerListenAddr, "TCP address to listen on (env: DEVSITE_LISTEN)")
	cmd.Flags().StringVar(&dataDir, "data-dir", config.DefaultServerDataDir, "Data directory for SQLite DB and CAS blobs (env: DEVSITE_DATA_DIR)")
	cmd.Flags().StringVar(&adminPassword, "admin-password", "", "Admin password (env: DEVSITE_ADMIN_PASSWORD)")
	cmd.Flags().StringVar(&publicURL, "public-url", config.DefaultServerPublicURL, "Public external base URL (env: DEVSITE_PUBLIC_URL)")
	cmd.Flags().StringVar(&previewDomain, "preview-domain", "", "Wildcard preview domain for subdomain sandbox isolation (env: DEVSITE_PREVIEW_DOMAIN)")
	cmd.Flags().StringVar(&sessionSecret, "session-secret", "", "HMAC secret for session/access cookies (env: DEVSITE_SESSION_SECRET)")
	cmd.Flags().BoolVar(&allowInsecureCookie, "allow-insecure-cookie", false, "Allow cookies over plain HTTP (for local development)")
	cmd.Flags().BoolVar(&allowFrameEmbed, "allow-frame-embed", false, "Allow embedding /admin/, /s/, /l/, and /raw/ in outer frames (for local IDE side-pane preview)")
	cmd.Flags().StringVar(&tunnelMode, "tunnel", "", "Optional temporary public tunnel provider (cloudflared|tailscale)")
	cmd.Flags().StringVar(&logLevel, "log-level", "info", "Log level (debug|info|warn|error)")
	return cmd
}

func buildLocalTargetURL(listenAddr string) string {
	addr := strings.TrimSpace(listenAddr)
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	u := &url.URL{Scheme: "http", Host: addr}
	return u.String()
}
