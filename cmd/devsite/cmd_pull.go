package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/safepath"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/spf13/cobra"
)

func newPullCmd() *cobra.Command {
	var (
		versionNum int
		outDir     string
		remote     string
		asJSON     bool
		devsiteDir string
	)

	cmd := &cobra.Command{
		Use:   "pull <slug-or-url>",
		Short: "Download a DevSite prototype version and compiled SPECS.md to a local directory",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			parsedRemote, slug, urlVer, isURL := publisher.ParseDevSiteURL(args[0])
			if strings.TrimSpace(slug) == "" {
				return domain.NewError(domain.ErrInvalidRequest, fmt.Sprintf("could not extract project slug from %q", args[0]))
			}

			ver := versionNum
			if ver <= 0 && urlVer > 0 {
				ver = urlVer
			}

			remotePref := strings.TrimSpace(remote)
			if remotePref == "" && isURL {
				remotePref = parsedRemote
			}

			resolved, warnings, err := config.ResolveRemote(strings.TrimSpace(devsiteDir), remotePref)
			if err != nil {
				return err
			}
			for _, w := range warnings {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
			}

			dest := strings.TrimSpace(outDir)
			if dest == "" {
				cleanSlug, err := safepath.CleanRelPath(slug)
				if err != nil {
					return err
				}
				dest = filepath.Join(".devsite-ref", filepath.FromSlash(cleanSlug))
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			client := publisher.NewClient(resolved.BaseURL, resolved.Token)
			res, err := publisher.PullVersion(ctx, client, slug, ver, dest)
			if err != nil {
				return err
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(res)
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Pulled %s v%d -> %s\n", res.ProjectSlug, res.VersionNum, res.OutDir)
			fmt.Fprintf(out, "  Files: %d (%d bytes)\n", res.FilesWritten, res.TotalBytes)
			if res.SpecFile != "" {
				fmt.Fprintf(out, "  Specs: %s\n", res.SpecFile)
			}
			for _, w := range res.Warnings {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
			}
			return nil
		},
	}

	cmd.Flags().IntVar(&versionNum, "version", 0, "Version number to pull (defaults to URL version or active version)")
	cmd.Flags().StringVar(&outDir, "out", "", "Output directory (defaults to .devsite-ref/<slug>)")
	cmd.Flags().StringVar(&remote, "remote", "", "Remote alias or base URL")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output result as JSON")
	cmd.Flags().StringVar(&devsiteDir, "devsite-dir", "", "Override DevSite config directory (~/.devsite)")
	return cmd
}
