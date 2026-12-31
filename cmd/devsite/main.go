package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/devsite/devsite/internal/pkg/redact"
	"github.com/devsite/devsite/internal/version"
	"github.com/spf13/cobra"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := newRootCmd()
	if err := cmd.ExecuteContext(ctx); err != nil {
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "devsite",
		Short:         "DevSite — self-hosted product prototype publisher, local preview daemon & AGY MCP server",
		SilenceUsage:  true,
		SilenceErrors: false,
		Version:       version.Version,
	}

	root.AddCommand(
		newServeCmd(),
		newLocalCmd(),
		newPublishCmd(),
		newPullCmd(),
		newLoginCmd(),
		newRemoteCmd(),
		newMCPCmd(),
		newHookCmd(),
		newPluginCmd(),
		newVersionCmd(),
	)
	return root
}

func newStderrLogger(levelStr string) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	h := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	return slog.New(redact.NewHandler(h))
}
