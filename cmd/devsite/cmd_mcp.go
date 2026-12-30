package main

import (
	"context"
	"strings"

	"github.com/devsite/devsite/internal/mcpserver"
	"github.com/spf13/cobra"
)

func newMCPCmd() *cobra.Command {
	var (
		dataDir      string
		remote       string
		devsiteDir   string
		workspaceDir string
	)

	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Start the Stdio JSON-RPC 2.0 MCP server + SEP-1865 MCP App host",
		RunE: func(cmd *cobra.Command, _ []string) error {
			srv, err := mcpserver.New(mcpserver.Options{
				DataDir:        strings.TrimSpace(dataDir),
				DevSiteDir:     strings.TrimSpace(devsiteDir),
				WorkspaceDir:   strings.TrimSpace(workspaceDir),
				RemoteOverride: strings.TrimSpace(remote),
			})
			if err != nil {
				return err
			}
			defer srv.Close()

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			// STRICT IRON RULE: cmd.OutOrStdout() MUST ONLY carry JSON-RPC 2.0 frames.
			return srv.Run(ctx, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}

	cmd.Flags().StringVar(&dataDir, "data-dir", "", "Persistent plugin data directory (${PLUGIN_DATA}) for state.json and logs")
	cmd.Flags().StringVar(&remote, "remote", "", "Override remote alias or URL")
	cmd.Flags().StringVar(&devsiteDir, "devsite-dir", "", "Override ~/.devsite directory")
	cmd.Flags().StringVar(&workspaceDir, "workspace", "", "Override default workspace directory")
	return cmd
}
