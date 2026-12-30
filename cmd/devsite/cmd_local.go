package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/locald"
	"github.com/devsite/devsite/internal/store/sqlite"
	"github.com/spf13/cobra"
)

func newLocalCmd() *cobra.Command {
	var (
		port         int
		devsiteDir   string
		dataDir      string
		registerDirs []string
		allowLAN     bool
	)

	cmd := &cobra.Command{
		Use:   "local",
		Short: "Start the local hot-reload prototype preview daemon (127.0.0.1:4173)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.DefaultLocalConfig()
			if err != nil {
				return err
			}
			if port > 0 {
				cfg.Port = port
			}
			if strings.TrimSpace(devsiteDir) != "" {
				cfg.DevSiteDir = strings.TrimSpace(devsiteDir)
			} else if strings.TrimSpace(dataDir) != "" {
				cfg.DevSiteDir = strings.TrimSpace(dataDir)
			}
			cfg.AllowLAN = allowLAN

			st, err := sqlite.OpenLocalDB(cfg.LocalDBPath())
			if err != nil {
				return fmt.Errorf("open local db: %w", err)
			}
			defer st.Close()

			daemon, err := locald.NewDaemon(cfg, st)
			if err != nil {
				return fmt.Errorf("init local daemon: %w", err)
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			if err := daemon.Start(ctx); err != nil {
				return err
			}

			fmt.Fprintf(cmd.ErrOrStderr(), "DevSite local preview daemon listening at %s (admin: %s/admin/)\n", daemon.BaseURL(), daemon.BaseURL())

			for _, dir := range registerDirs {
				if strings.TrimSpace(dir) == "" {
					continue
				}
				view, regErr := daemon.Register(ctx, dir)
				if regErr != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "Warning: failed to register %s: %v\n", dir, regErr)
					continue
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "Registered prototype %q -> %s\n", view.Name, view.PreviewURL)
			}

			<-ctx.Done()
			shutCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			return daemon.Shutdown(shutCtx)
		},
	}

	cmd.Flags().IntVar(&port, "port", config.DefaultLocalPort, "Preferred loopback TCP port")
	cmd.Flags().StringVar(&devsiteDir, "devsite-dir", "", "Override ~/.devsite directory")
	cmd.Flags().StringVar(&dataDir, "data-dir", "", "Alias for --devsite-dir")
	cmd.Flags().StringSliceVar(&registerDirs, "register", nil, "Prototype directory paths to register on startup")
	cmd.Flags().BoolVar(&allowLAN, "allow-lan", false, "Allow non-loopback requests (disabled by default for security)")
	return cmd
}
