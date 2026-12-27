package cmd

import (
	"fmt"
	"io"
	"strings"

	cobra "github.com/spf13/cobra"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newConfigRouteCommand(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "route",
		Short: "List, add, or remove routing rules on proxies, groups, direct_rules, or block_rules",
	}

	cmd.AddCommand(
		newConfigRouteListCommand(opts),
		newConfigRouteMutateCommand(opts, "add", false),
		newConfigRouteMutateCommand(opts, "remove", true),
	)
	return cmd
}

func newConfigRouteListCommand(opts *cliOptions) *cobra.Command {
	var (
		rawTarget string
		name      string
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List routing rules attached to a target",
		Example: commandExamples(
			"config route list --target group --name Streaming",
			"config route list --target block",
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			target, err := config.ParseRouteTarget(rawTarget)
			if err != nil {
				return err
			}
			rules, err := config.ListRoutes(opts.configPath, target, name)
			if err != nil {
				return err
			}
			if rules.IsEmpty() {
				return nil
			}
			printRouteRuleSet(cmd.OutOrStdout(), rules, "")
			return nil
		},
	}
	cmd.Flags().StringVar(&rawTarget, "target", "", "Rule target (proxy, group, direct, block)")
	cmd.Flags().StringVar(&name, "name", "", "Outbound or group name (required for proxy and group)")
	_ = cmd.MarkFlagRequired("target")
	return cmd
}

func newConfigRouteMutateCommand(opts *cliOptions, use string, remove bool) *cobra.Command {
	var (
		rawTarget string
		name      string
		rules     config.RouteRuleSet
	)
	verb := "Add"
	past := "Added"
	if remove {
		verb = "Remove"
		past = "Removed"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: verb + " routing rules on a proxy, group, direct_rules, or block_rules",
		Example: commandExamples(
			"config route "+use+" --target group --name Streaming --domain example.com --ruleset my-domains",
			"config route "+use+" --target block --dest-ip 203.0.113.0/24",
		),
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			target, err := config.ParseRouteTarget(rawTarget)
			if err != nil {
				return err
			}
			if err := config.UpdateRoutes(opts.configPath, target, name, rules, remove); err != nil {
				return err
			}
			if name != "" {
				logging.Infof("%s rules on %s %q.", past, target, name)
			} else {
				logging.Infof("%s rules on %s.", past, target)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&rawTarget, "target", "", "Rule target (proxy, group, direct, block)")
	cmd.Flags().StringVar(&name, "name", "", "Outbound or group name (required for proxy and group)")
	cmd.Flags().StringSliceVar(&rules.Domains, "domain", nil, "Domain suffix rule (repeatable or comma-separated)")
	cmd.Flags().StringSliceVar(&rules.Rulesets, "ruleset", nil, "Ruleset catalog ID (repeatable or comma-separated)")
	cmd.Flags().StringSliceVar(&rules.DestIPs, "dest-ip", nil, "Destination IP/CIDR rule (repeatable or comma-separated)")
	cmd.Flags().StringSliceVar(&rules.SrcIPs, "src-ip", nil, "Source IP/CIDR rule (proxy/group only, repeatable or comma-separated)")
	cmd.Flags().StringSliceVar(&rules.TCPPorts, "tcp-port", nil, "Destination TCP port or range (proxy/group only, repeatable or comma-separated)")
	cmd.Flags().StringSliceVar(&rules.UDPPorts, "udp-port", nil, "Destination UDP port or range (proxy/group only, repeatable or comma-separated)")
	cmd.Flags().StringSliceVar(&rules.Geosites, "geosite", nil, "Geosite category (repeatable or comma-separated)")
	cmd.Flags().StringSliceVar(&rules.GeoIPs, "geoip", nil, "GeoIP category (repeatable or comma-separated)")
	_ = cmd.MarkFlagRequired("target")
	return cmd
}

func printRouteRuleSet(w io.Writer, rules config.RouteRuleSet, indent string) {
	for _, field := range []struct {
		label  string
		values []string
	}{
		{"domains", rules.Domains},
		{"rulesets", rules.Rulesets},
		{"dest-ips", rules.DestIPs},
		{"src-ips", rules.SrcIPs},
		{"tcp-ports", rules.TCPPorts},
		{"udp-ports", rules.UDPPorts},
		{"geosites", rules.Geosites},
		{"geoips", rules.GeoIPs},
	} {
		if len(field.values) == 0 {
			continue
		}
		fmt.Fprintf(w, "%s%s: %s\n", indent, field.label, strings.Join(field.values, ", "))
	}
}
