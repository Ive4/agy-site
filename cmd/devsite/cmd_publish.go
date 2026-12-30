package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/spf13/cobra"
)

func newPublishCmd() *cobra.Command {
	var (
		slug       string
		remote     string
		access     string
		password   string
		ttl        string
		changelog  string
		entry      string
		archive    bool
		dryRun     bool
		asJSON     bool
		skipBuild  bool
		strict     bool
		devsiteDir string
	)

	cmd := &cobra.Command{
		Use:   "publish [dir]",
		Short: "Scan and publish a local prototype directory to a remote DevSite server",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			targetDir := "."
			if len(args) == 1 && strings.TrimSpace(args[0]) != "" {
				targetDir = args[0]
			}

			var accessMode domain.AccessMode
			if strings.TrimSpace(access) != "" {
				accessMode = domain.AccessMode(strings.TrimSpace(access))
				if err := domain.ValidateAccessMode(accessMode); err != nil {
					return err
				}
			}

			eng := publisher.NewEngine(publisher.WithDevSiteDir(strings.TrimSpace(devsiteDir)))
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			opts := publisher.PublishOptions{
				TargetDir:    targetDir,
				ProjectSlug:  strings.TrimSpace(slug),
				Remote:       strings.TrimSpace(remote),
				Entry:        strings.TrimSpace(entry),
				Changelog:    strings.TrimSpace(changelog),
				AccessMode:   accessMode,
				Password:     password,
				TTL:          strings.TrimSpace(ttl),
				SkipBuild:    skipBuild,
				ForceArchive: archive,
				Strict:       strict,
			}

			if dryRun {
				plan, err := eng.Plan(ctx, opts)
				if err != nil {
					return err
				}
				if asJSON {
					enc := json.NewEncoder(cmd.OutOrStdout())
					enc.SetIndent("", "  ")
					return enc.Encode(plan)
				}
				out := cmd.OutOrStdout()
				fmt.Fprintf(out, "Dry-Run OK: %s (%s)\n", plan.ProjectSlug, plan.SourceType)
				fmt.Fprintf(out, "  Entry:         %s\n", plan.EntryPath)
				fmt.Fprintf(out, "  Files:         %d (%d bytes)\n", len(plan.Files), plan.TotalBytes)
				fmt.Fprintf(out, "  Missing blobs: %d (%d bytes to upload)\n", len(plan.MissingBlobs), plan.UploadBytes)
				fmt.Fprintf(out, "  Reused blobs:  %d\n", plan.ReusedBlobs)
				fmt.Fprintf(out, "  Manifest SHA:  %s\n", plan.ManifestSHA256)
				return nil
			}

			receipt, err := eng.Publish(ctx, opts)
			if err != nil {
				return err
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(receipt)
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Published %s v%d\n", receipt.ProjectSlug, receipt.VersionNum)
			fmt.Fprintf(out, "  Latest URL:  %s\n", receipt.LatestURL)
			fmt.Fprintf(out, "  Version URL: %s\n", receipt.VersionURL)
			fmt.Fprintf(out, "  Access Mode: %s\n", receipt.AccessMode)
			if receipt.ExpiresAt != nil {
				fmt.Fprintf(out, "  Expires At:  %s\n", receipt.ExpiresAt.UTC().Format(time.RFC3339))
			}
			fmt.Fprintf(out, "  Blobs:       %d uploaded, %d reused (%d bytes total)\n", receipt.UploadedBlobs, receipt.ReusedBlobs, receipt.TotalBytes)
			return nil
		},
	}

	cmd.Flags().StringVar(&slug, "slug", "", "Project slug (defaults to .devsite.json or directory name)")
	cmd.Flags().StringVar(&remote, "remote", "", "Remote alias or URL")
	cmd.Flags().StringVar(&access, "access", "", "Access mode (public|password|token)")
	cmd.Flags().StringVar(&password, "password", "", "Access password when --access=password")
	cmd.Flags().StringVar(&ttl, "ttl", "", "Expiration TTL (e.g. 24h, 7d, 30d, never)")
	cmd.Flags().StringVar(&changelog, "changelog", "", "Version changelog note")
	cmd.Flags().StringVar(&entry, "entry", "", "Entry HTML relative path")
	cmd.Flags().BoolVar(&archive, "archive", false, "Upload as a single ZIP archive instead of two-phase CAS")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Scan and compute publish plan without uploading")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output structured JSON")
	cmd.Flags().BoolVar(&skipBuild, "skip-build", false, "Skip .devsite.json buildCmd")
	cmd.Flags().BoolVar(&strict, "strict", false, "Treat preflight warnings as errors")
	cmd.Flags().StringVar(&devsiteDir, "devsite-dir", "", "Override ~/.devsite directory")
	return cmd
}
