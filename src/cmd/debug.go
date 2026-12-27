package cmd

import (
	"context"
	"fmt"

	fsnotify "github.com/fsnotify/fsnotify"
	cobra "github.com/spf13/cobra"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
	generator "github.com/SaltyMonkey/justclash-go/src/app/generator"
	uri "github.com/SaltyMonkey/justclash-go/src/app/uri"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	watcher "github.com/SaltyMonkey/justclash-go/src/internal/watcher"
)

func newDebugCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "debug",
		Short:  "Internal debug commands",
		Hidden: true,
	}

	cmd.AddCommand(
		newDebugWatchCommand(),
		newDebugParseCommand(),
	)
	return cmd
}

func newDebugWatchCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "watch <path> [path ...]",
		Short: "Watch configuration files or directories for changes",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := watcher.New(args...)
			if err != nil {
				return err
			}
			defer w.Close()

			out := cmd.OutOrStdout()
			return w.Run(cmd.Context(), func(event fsnotify.Event) {
				fmt.Fprintf(out, "%s %s\n", event.Op, event.Name)
			})
		},
	}
}

func newDebugParseCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "parse",
		Short: "Parse a proxy URI, provider, or group into Mihomo JSON without modifying UCI",
	}

	var uriName, uriURL string
	uriCmd := &cobra.Command{
		Use:     "uri",
		Short:   "Parse a proxy URI and print the resulting Mihomo JSON object",
		Example: commandExamples("debug parse uri --name eu1 --url 'vless://...'"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			parsed, err := uri.Parse(uriURL, uri.Options{
				Name: uriName,
				Warn: func(msg string) { fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", msg) },
			})
			if err != nil {
				return err
			}
			return writePrettyJSON(cmd, parsed)
		},
	}
	uriCmd.Flags().StringVar(&uriName, "name", "preview", "Proxy name in output JSON")
	uriCmd.Flags().StringVar(&uriURL, "url", "", "Proxy URI to parse")
	_ = uriCmd.MarkFlagRequired("url")

	var providerName, providerURL string
	providerCmd := &cobra.Command{
		Use:     "provider",
		Short:   "Preview a proxy provider with LuCI defaults as Mihomo JSON",
		Example: commandExamples("debug parse provider --name sub1 --url 'https://example.com/sub'"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sec, _, err := config.BuildDefaultEntrySection(config.EntryProvider, config.EntryInput{
				Name: providerName,
				URL:  providerURL,
			})
			if err != nil {
				return err
			}
			opts := generator.DefaultOptions()
			opts.CoreVersionProvider = func(ctx context.Context) string {
				return core.ReadVersion(ctx, paths.CorePath)
			}
			name, provider, warnings, err := generator.PreviewProxyProvider(cmd.Context(), &sec, opts)
			for _, w := range warnings {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
			}
			if err != nil {
				return err
			}
			return writePrettyJSON(cmd, map[string]generator.ProxyProvider{name: provider})
		},
	}
	providerCmd.Flags().StringVar(&providerName, "name", "", "Provider name")
	providerCmd.Flags().StringVar(&providerURL, "url", "", "Subscription URL")
	_ = providerCmd.MarkFlagRequired("name")
	_ = providerCmd.MarkFlagRequired("url")

	var groupName string
	groupCmd := &cobra.Command{
		Use:     "group",
		Short:   "Preview a proxy group with LuCI defaults as Mihomo JSON",
		Example: commandExamples("debug parse group --name streaming"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			sec, _, err := config.BuildDefaultEntrySection(config.EntryGroup, config.EntryInput{
				Name: groupName,
			})
			if err != nil {
				return err
			}
			group, err := generator.PreviewProxyGroup(&sec)
			if err != nil {
				return err
			}
			return writePrettyJSON(cmd, group)
		},
	}
	groupCmd.Flags().StringVar(&groupName, "name", "", "Group name")
	_ = groupCmd.MarkFlagRequired("name")

	cmd.AddCommand(uriCmd, providerCmd, groupCmd)
	return cmd
}

func writePrettyJSON(cmd *cobra.Command, v any) error {
	raw, err := jsonutil.MarshalIndent(v, 2)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\n", raw)
	return err
}
