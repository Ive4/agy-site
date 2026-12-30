package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/devsite/devsite/internal/config"
	"github.com/spf13/cobra"
)

func newRemoteCmd() *cobra.Command {
	var devsiteDir string

	cmd := &cobra.Command{
		Use:   "remote",
		Short: "Manage configured DevSite remotes (~/.devsite/credentials.json)",
	}
	cmd.PersistentFlags().StringVar(&devsiteDir, "devsite-dir", "", "Override ~/.devsite directory")

	// devsite remote list
	var asJSON bool
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List configured DevSite remotes",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cf, warnings, err := config.LoadCredentials(devsiteDir)
			if err != nil {
				return err
			}
			for _, w := range warnings {
				fmt.Fprintln(cmd.ErrOrStderr(), w)
			}

			names := make([]string, 0, len(cf.Remotes))
			for k := range cf.Remotes {
				names = append(names, k)
			}
			sort.Strings(names)

			type remoteView struct {
				Name      string `json:"name"`
				BaseURL   string `json:"base_url"`
				Active    bool   `json:"active"`
				HasToken  bool   `json:"has_token"`
				UpdatedAt string `json:"updated_at,omitempty"`
			}
			views := make([]remoteView, 0, len(names))
			for _, n := range names {
				r := cf.Remotes[n]
				views = append(views, remoteView{
					Name:      n,
					BaseURL:   r.BaseURL,
					Active:    n == cf.ActiveRemote,
					HasToken:  r.Token != "",
					UpdatedAt: r.UpdatedAt,
				})
			}

			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(map[string]any{
					"active_remote": cf.ActiveRemote,
					"remotes":       views,
				})
			}

			out := cmd.OutOrStdout()
			if len(views) == 0 {
				fmt.Fprintln(out, "No remotes configured. Run 'devsite login --remote <url>' to add one.")
				return nil
			}
			for _, v := range views {
				mark := " "
				if v.Active {
					mark = "*"
				}
				fmt.Fprintf(out, "%s %-14s %s\n", mark, v.Name, v.BaseURL)
			}
			return nil
		},
	}
	listCmd.Flags().BoolVar(&asJSON, "json", false, "Output remotes as JSON")

	// devsite remote set-default <name>
	setDefaultCmd := &cobra.Command{
		Use:   "set-default <name>",
		Short: "Set the active default remote",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			cf, _, err := config.LoadCredentials(devsiteDir)
			if err != nil {
				return err
			}
			if _, ok := cf.Remotes[name]; !ok {
				return fmt.Errorf("remote %q not found", name)
			}
			cf.ActiveRemote = name
			if err := config.SaveCredentials(devsiteDir, cf); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Active remote set to %q (%s).\n", name, cf.Remotes[name].BaseURL)
			return nil
		},
	}

	// devsite remote remove <name>
	removeCmd := &cobra.Command{
		Use:     "remove <name>",
		Aliases: []string{"rm", "delete"},
		Short:   "Remove a configured remote",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			cf, _, err := config.LoadCredentials(devsiteDir)
			if err != nil {
				return err
			}
			if !cf.DeleteRemote(name) {
				return fmt.Errorf("remote %q not found", name)
			}
			if err := config.SaveCredentials(devsiteDir, cf); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Removed remote %q.\n", name)
			return nil
		},
	}

	cmd.AddCommand(listCmd, setDefaultCmd, removeCmd)
	return cmd
}
