package cmd

import (
	"context"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newRuntimeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "runtime",
		Short: "Control and inspect a running Mihomo instance via its unix socket",
	}

	cmd.AddCommand(
		newRuntimeActionCmd("flush-dns", "Clear Mihomo DNS cache", "DNS cache cleared.", core.FlushDNSCache),
		newRuntimeActionCmd("flush-fakeip", "Clear Mihomo Fake-IP cache", "Fake-IP cache cleared.", core.FlushFakeIPCache),
		newRuntimeActionCmd("close-all-connections", "Close all active connections in Mihomo", "All active connections closed.", core.CloseAllConnections),
		newRuntimeProxyCommand(),
		newRuntimeConnectionsCommand(),
		newRuntimeCloseConnectionCommand(),
		newRuntimeMemoryCommand(),
		newRuntimeTrafficCommand(),
		newRuntimeProvidersCommand(),
		newRuntimeUpdateProvidersCommand(),
		newRuntimeUpdateProviderCommand(),
		newRuntimeRulesCommand(),
		newRuntimeRuleCommand(),
		newRuntimeLogsCommand(),
	)

	return cmd
}

func newRuntimeActionCmd(use, short, successMsg string, fn func(context.Context, string) error) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := fn(cmd.Context(), paths.CoreUnixSocketPath); err != nil {
				return err
			}
			logging.Info(successMsg)
			return nil
		},
	}
}

func newRuntimeProxyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "proxy",
		Short: "Inspect and control Mihomo proxies and selector groups",
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List Mihomo proxies and groups",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			proxies, err := core.ListProxies(cmd.Context(), paths.CoreUnixSocketPath)
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tTYPE\tNOW\tDELAY")
			for _, p := range proxies {
				now := p.Now
				if now == "" {
					now = "-"
				}
				delay := "-"
				if p.Delay > 0 {
					delay = fmt.Sprintf("%d ms", p.Delay)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.Name, p.Type, now, delay)
			}
			return tw.Flush()
		},
	}

	selectCmd := &cobra.Command{
		Use:     "select <group> <node>",
		Short:   "Switch active node in a selector group",
		Example: commandExamples("runtime proxy select streaming eu1"),
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := core.SelectProxy(cmd.Context(), paths.CoreUnixSocketPath, args[0], args[1]); err != nil {
				return err
			}
			logging.Infof("Selected %q in group %q.", args[1], args[0])
			return nil
		},
	}

	resetCmd := &cobra.Command{
		Use:   "reset <group>",
		Short: "Reset pinned selection on an automatic proxy group",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := core.ResetProxySelection(cmd.Context(), paths.CoreUnixSocketPath, args[0]); err != nil {
				return err
			}
			logging.Infof("Selection reset for group %q.", args[0])
			return nil
		},
	}

	var (
		delayGroup   bool
		delayURL     string
		delayTimeout int
	)
	delayCmd := &cobra.Command{
		Use:   "delay <name>",
		Short: "Measure latency for a proxy node or group",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if delayGroup {
				delays, err := core.MeasureGroupDelay(cmd.Context(), paths.CoreUnixSocketPath, args[0], delayURL, delayTimeout)
				if err != nil {
					return err
				}
				names := slices.Sorted(maps.Keys(delays))
				tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, "NAME\tDELAY")
				for _, name := range names {
					fmt.Fprintf(tw, "%s\t%d ms\n", name, delays[name])
				}
				return tw.Flush()
			}
			ms, err := core.MeasureProxyDelay(cmd.Context(), paths.CoreUnixSocketPath, args[0], delayURL, delayTimeout)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "%s: %d ms\n", args[0], ms)
			return err
		},
	}
	delayCmd.Flags().BoolVar(&delayGroup, "group", false, "Probe every node in the named group")
	delayCmd.Flags().StringVar(&delayURL, "url", defaults.HealthCheckURL, "URL used for the latency probe")
	delayCmd.Flags().IntVar(&delayTimeout, "timeout", defaults.HealthCheckTimeout, "Probe timeout in milliseconds (100-60000)")

	cmd.AddCommand(listCmd, selectCmd, resetCmd, delayCmd)
	return cmd
}

func newRuntimeConnectionsCommand() *cobra.Command {
	runList := func(cmd *cobra.Command, _ []string) error {
		snap, err := core.ListConnections(cmd.Context(), paths.CoreUnixSocketPath)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNET\tSRC\tDST\tRULE\tCHAIN\tUP\tDOWN")
		for _, c := range snap.Connections {
			src := c.Metadata.Type
			if src != "Inner" {
				src = formatHostPort(c.Metadata.SourceIP, c.Metadata.SourcePort)
			}
			dst := formatHostPort(c.Metadata.DestinationIP, c.Metadata.DestinationPort)
			if c.Metadata.DestinationIP == "" {
				dst = c.Metadata.RemoteDestination
			}
			if c.Metadata.Host != "" && dst != "" {
				dst = c.Metadata.Host + " (" + dst + ")"
			} else if c.Metadata.Host != "" {
				dst = c.Metadata.Host
			}
			rule := c.Rule
			if c.RulePayload != "" {
				rule = c.Rule + ":" + c.RulePayload
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				c.ID,
				c.Metadata.Network,
				src,
				dst,
				rule,
				strings.Join(c.Chains, " -> "),
				formatBytesIEC(c.Upload),
				formatBytesIEC(c.Download),
			)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Total: %d connection(s), up=%s, down=%s\n",
			len(snap.Connections), formatBytesIEC(snap.UploadTotal), formatBytesIEC(snap.DownloadTotal))
		return err
	}

	cmd := &cobra.Command{
		Use:   "connections",
		Short: "List active Mihomo connections or show their count",
		Args:  cobra.NoArgs,
		RunE:  runList,
	}

	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "List active Mihomo connections",
			Args:  cobra.NoArgs,
			RunE:  runList,
		},
		&cobra.Command{
			Use:   "count",
			Short: "Show active Mihomo connection count",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				count, err := core.ConnectionCount(cmd.Context(), paths.CoreUnixSocketPath)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), count)
				return err
			},
		},
	)

	return cmd
}

func newRuntimeCloseConnectionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "close-connection <id>",
		Short: "Close a single active Mihomo connection by ID",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := core.CloseConnection(cmd.Context(), paths.CoreUnixSocketPath, args[0]); err != nil {
				return err
			}
			logging.Infof("Connection %q closed.", args[0])
			return nil
		},
	}
}

func newRuntimeMemoryCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "memory",
		Short: "Show current Mihomo memory usage snapshot",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			snap, err := core.ReadMemory(cmd.Context(), paths.CoreUnixSocketPath)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "inuse: %s (%d B)\noslimit: %s (%d B)\n",
				formatBytesIEC(snap.InUse), snap.InUse, formatBytesIEC(snap.OSLimit), snap.OSLimit)
			return err
		},
	}
}

func newRuntimeTrafficCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "traffic",
		Short: "Show current Mihomo traffic rate snapshot",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			snap, err := core.ReadTraffic(cmd.Context(), paths.CoreUnixSocketPath)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "up: %s/s (%d B/s)\ndown: %s/s (%d B/s)\n",
				formatBytesIEC(snap.Up), snap.Up, formatBytesIEC(snap.Down), snap.Down)
			return err
		},
	}
}

func newRuntimeProvidersCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "providers",
		Short: "List Mihomo proxy and rule providers with status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			providers, err := core.ListProviders(cmd.Context(), paths.CoreUnixSocketPath)
			if err != nil {
				return err
			}
			if len(providers) == 0 {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), "No providers returned by API.")
				return err
			}
			hasSub := false
			for _, p := range providers {
				if p.Subscription != nil {
					hasSub = true
					break
				}
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			if hasSub {
				fmt.Fprintln(tw, "KIND\tNAME\tVEHICLE\tCOUNT\tUPDATED\tSUBSCRIPTION")
			} else {
				fmt.Fprintln(tw, "KIND\tNAME\tVEHICLE\tCOUNT\tUPDATED")
			}
			for _, p := range providers {
				updated := p.UpdatedAt
				if updated == "" || strings.HasPrefix(updated, "0001-") {
					updated = "-"
				}
				vehicle := p.VehicleType
				if vehicle == "" {
					vehicle = "-"
				}
				if hasSub {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", p.Kind, p.Name, vehicle, p.Count, updated, formatSubscriptionInfo(p.Subscription))
				} else {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", p.Kind, p.Name, vehicle, p.Count, updated)
				}
			}
			return tw.Flush()
		},
	}
}

func newRuntimeUpdateProvidersCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "update-providers",
		Short: "Refresh all proxy and rule providers in Mihomo",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			results, err := core.UpdateProviders(cmd.Context(), paths.CoreUnixSocketPath)
			out := cmd.OutOrStdout()
			if len(results) == 0 && err == nil {
				fmt.Fprintln(out, "No providers returned by API.")
				return nil
			}
			for _, r := range results {
				if r.Err != nil {
					fmt.Fprintf(out, "%s:%s: failed (%v)\n", r.Kind, r.Name, r.Err)
				} else {
					fmt.Fprintf(out, "%s:%s: updated\n", r.Kind, r.Name)
				}
			}
			return err
		},
	}
}

func newRuntimeUpdateProviderCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "update-provider <proxy|rule> <name>",
		Short:   "Refresh a single Mihomo proxy or rule provider",
		Example: commandExamples("runtime update-provider rule my_ruleset"),
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := core.UpdateProvider(cmd.Context(), paths.CoreUnixSocketPath, args[0], args[1]); err != nil {
				return err
			}
			logging.Infof("Updated %s provider %q.", args[0], args[1])
			return nil
		},
	}
}

func newRuntimeRulesCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rules",
		Short: "List active Mihomo rules and their indices",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rules, err := core.ListRules(cmd.Context(), paths.CoreUnixSocketPath)
			if err != nil {
				return err
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "INDEX\tSTATUS\tTYPE\tPAYLOAD\tPROXY")
			for _, r := range rules {
				status := "enabled"
				if r.Disabled {
					status = "disabled"
				}
				fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", r.Index, status, r.Type, r.Payload, r.Proxy)
			}
			return tw.Flush()
		},
	}
}

func newRuntimeRuleCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rule",
		Short: "Enable or disable an active Mihomo rule by index",
	}

	makeToggle := func(use, short string, disabled bool) *cobra.Command {
		return &cobra.Command{
			Use:   use + " <index>",
			Short: short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				idx, err := strconv.Atoi(args[0])
				if err != nil || idx < 0 {
					return fmt.Errorf("invalid rule index %q", args[0])
				}
				if err := core.SetRuleDisabled(cmd.Context(), paths.CoreUnixSocketPath, idx, disabled); err != nil {
					return err
				}
				state := "enabled"
				if disabled {
					state = "disabled"
				}
				logging.Infof("Rule %d %s.", idx, state)
				return nil
			},
		}
	}

	cmd.AddCommand(
		makeToggle("disable", "Temporarily disable a rule by index", true),
		makeToggle("enable", "Re-enable a rule by index", false),
	)
	return cmd
}

func newRuntimeLogsCommand() *cobra.Command {
	var level string
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Stream live Mihomo logs directly from /logs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			return core.StreamLogs(cmd.Context(), paths.CoreUnixSocketPath, level, func(entry core.LogEntry) {
				if entry.Type != "" {
					fmt.Fprintf(out, "[%s] %s\n", strings.ToUpper(entry.Type), entry.Payload)
				} else {
					fmt.Fprintln(out, entry.Payload)
				}
			})
		},
	}
	cmd.Flags().StringVar(&level, "level", "", "Log level filter (debug, info, warning, error, silent)")
	return cmd
}

func formatSubscriptionInfo(sub *core.SubscriptionInfo) string {
	if sub == nil {
		return "-"
	}
	used := sub.Upload + sub.Download
	var usage string
	switch {
	case sub.Total > 0:
		usage = fmt.Sprintf("%s / %s", formatBytesIEC(used), formatBytesIEC(sub.Total))
	case used > 0:
		usage = formatBytesIEC(used)
	}
	var exp string
	if sub.Expire > 0 {
		exp = "exp " + time.Unix(sub.Expire, 0).Format("2006-01-02")
	}
	switch {
	case usage != "" && exp != "":
		return usage + " (" + exp + ")"
	case usage != "":
		return usage
	case exp != "":
		return exp
	default:
		return "-"
	}
}

func formatHostPort(host, port string) string {
	if host == "" {
		return ""
	}
	if port == "" {
		return host
	}
	return net.JoinHostPort(host, port)
}

func formatBytesIEC(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	val := float64(b)
	unit := "B"
	for _, u := range units {
		val /= 1024
		unit = u
		if val < 1024 {
			break
		}
	}
	return fmt.Sprintf("%.2f %s", val, unit)
}
