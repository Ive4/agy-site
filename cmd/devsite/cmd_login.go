package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/spf13/cobra"
)

func newLoginCmd() *cobra.Command {
	var (
		remote     string
		token      string
		tokenStdin bool
		name       string
		noVerify   bool
		devsiteDir string
	)

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Configure and verify credentials for a remote DevSite server (~/.devsite/credentials.json)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			remoteURL := config.NormalizeBaseURL(remote)
			if remoteURL == "" {
				remoteURL = config.NormalizeBaseURL(os.Getenv(config.EnvDevSiteRemote))
			}
			if remoteURL == "" {
				return fmt.Errorf("--remote URL is required (e.g. --remote https://proto.example.com)")
			}
			if !strings.HasPrefix(remoteURL, "http://") && !strings.HasPrefix(remoteURL, "https://") {
				return fmt.Errorf("invalid --remote URL %q: must start with http:// or https://", remoteURL)
			}

			rawToken := strings.TrimSpace(token)
			if tokenStdin {
				data, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), 4096))
				if err != nil {
					return fmt.Errorf("read token from stdin: %w", err)
				}
				rawToken = strings.TrimSpace(string(data))
			}
			if rawToken == "" {
				rawToken = strings.TrimSpace(os.Getenv(config.EnvDevSiteToken))
			}
			if rawToken == "" {
				fmt.Fprint(cmd.ErrOrStderr(), "API Token (dsk_*): ")
				sc := bufio.NewScanner(cmd.InOrStdin())
				if sc.Scan() {
					rawToken = strings.TrimSpace(sc.Text())
				}
			}
			if rawToken == "" {
				return fmt.Errorf("API token is required (pass --token, --token-stdin, or set DEVSITE_TOKEN)")
			}

			alias := strings.TrimSpace(name)
			if alias == "" {
				alias = "default"
			}

			if !noVerify {
				ctx := cmd.Context()
				if ctx == nil {
					ctx = context.Background()
				}
				client := publisher.NewClient(remoteURL, rawToken)
				if _, err := client.Healthz(ctx); err != nil {
					return fmt.Errorf("failed to reach %s/api/v1/healthz: %w", remoteURL, err)
				}
				if _, err := client.ListProjects(ctx, "", 1, 0); err != nil {
					return fmt.Errorf("API token verification failed on %s: %w", remoteURL, err)
				}
			}

			cf, _, err := config.LoadCredentials(devsiteDir)
			if err != nil {
				return err
			}
			cf.SetRemote(alias, remoteURL, rawToken, true)
			if err := config.SaveCredentials(devsiteDir, cf); err != nil {
				return err
			}

			// NEVER echo raw token to stdout or stderr.
			fmt.Fprintf(cmd.OutOrStdout(), "Saved credentials for remote %q (%s) and set as active.\n", alias, remoteURL)
			return nil
		},
	}

	cmd.Flags().StringVar(&remote, "remote", "", "Remote DevSite server base URL (e.g. https://proto.example.com)")
	cmd.Flags().StringVar(&token, "token", "", "DevSite API token (dsk_*)")
	cmd.Flags().BoolVar(&tokenStdin, "token-stdin", false, "Read API token from stdin")
	cmd.Flags().StringVar(&name, "name", "default", "Remote alias name")
	cmd.Flags().BoolVar(&noVerify, "no-verify", false, "Skip remote healthz and token verification")
	cmd.Flags().StringVar(&devsiteDir, "devsite-dir", "", "Override ~/.devsite directory")
	return cmd
}
