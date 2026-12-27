package cmd

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	cobra "github.com/spf13/cobra"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newConfigEntryCommand(opts *cliOptions, use, short string, kind config.EntryKind) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
	}

	cmd.AddCommand(
		newConfigEntryAddCommand(opts, use, kind),
		newConfigEntrySetCommand(opts, use, kind),
		newConfigEntryShowCommand(opts, use, kind),
		newConfigEntryListCommand(opts, use, kind),
		newConfigEntryToggleCommand(opts, use, kind, "enable", true),
		newConfigEntryToggleCommand(opts, use, kind, "disable", false),
		newConfigEntryRemoveCommand(opts, use, kind),
	)
	if kind == config.EntryProxy || kind == config.EntryGroup {
		cmd.AddCommand(newConfigEntryReorderCommand(opts, use, kind))
	}

	return cmd
}

func newConfigEntryAddCommand(opts *cliOptions, use string, kind config.EntryKind) *cobra.Command {
	in := config.EntryInput{Warn: logging.Warn}
	example := commandExamples("config group add --name streaming --type select --provider sub1")
	switch kind {
	case config.EntryProxy:
		example = commandExamples(
			"config proxy add --name eu1 --url 'vless://...'",
			"config proxy add --name wan2 --url 'direct://' --interface eth1",
		)
	case config.EntryProvider:
		example = commandExamples("config provider add --name sub1 --url 'https://example.com/sub' --proxy DIRECT")
	case config.EntryInbound:
		example = commandExamples("config inbound add --name local-mixed --type mixed --port 7890 --exit-rule 'BY RULES'")
	}

	cmd := &cobra.Command{
		Use:     "add",
		Short:   "Add a new " + use + " entry with LuCI defaults",
		Example: example,
		Args:    cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			ref, err := config.AddEntry(opts.configPath, kind, in)
			if err != nil {
				return err
			}
			logging.Infof("Added %s %q (%s).", use, in.Name, ref)
			return nil
		},
	}

	cmd.Flags().StringVar(&in.Name, "name", "", "Entry name")
	_ = cmd.MarkFlagRequired("name")

	switch kind {
	case config.EntryProxy:
		cmd.Flags().StringVar(&in.URL, "url", "", "Proxy URI (or direct://; mutually exclusive with --json)")
		cmd.Flags().StringVar(&in.JSON, "json", "", "Mihomo outbound JSON object (mode=object; mutually exclusive with --url)")
		cmd.Flags().StringVar(&in.InterfaceName, "interface", "", "Outgoing Linux device name (URI mode)")
		cmd.Flags().StringVar(&in.RoutingMark, "routing-mark", "", "Routing mark in decimal or 0x hex (URI mode)")
		cmd.Flags().StringVar(&in.IPVersion, "ip-version", "", "IP version (dual, ipv4, ipv6, ipv4-prefer, ipv6-prefer; URI mode)")
		cmd.Flags().StringVar(&in.DialerProxy, "dialer-proxy", "", "Chain connection through outbound/group (URI mode)")
	case config.EntryProvider:
		cmd.Flags().StringVar(&in.URL, "url", "", "Subscription URL")
		_ = cmd.MarkFlagRequired("url")
		cmd.Flags().StringVar(&in.Proxy, "proxy", "", "Outbound/group used to download the subscription")
		cmd.Flags().StringVar(&in.UpdateInterval, "update-interval", "", "Subscription refresh interval in seconds")
		cmd.Flags().StringVar(&in.HeaderHWID, "hwid", "", "Identity header mode (real, spoofed, -)")
		cmd.Flags().StringVar(&in.HeaderUserAgent, "user-agent", "", "User-Agent header preset or literal")
		cmd.Flags().StringVar(&in.OverrideInterface, "override-interface", "", "Override outgoing device for imported nodes")
		cmd.Flags().StringVar(&in.OverrideRoutingMark, "override-mark", "", "Override routing mark for imported nodes")
		cmd.Flags().StringVar(&in.OverrideIPVersion, "override-ip-version", "", "Override IP version for imported nodes")
		cmd.Flags().StringVar(&in.OverrideTFO, "override-tfo", "", "Override TCP Fast Open for imported nodes (enable, disable)")
		cmd.Flags().StringVar(&in.OverrideRealityMLKEM768, "override-reality-mlkem768", "", "Enable X25519-MLKEM768 on Reality nodes (0, 1)")
		cmd.Flags().StringVar(&in.OverrideDialerProxy, "override-dialer-proxy", "", "Override dialer-proxy for imported nodes")
	case config.EntryGroup:
		cmd.Flags().StringVar(&in.GroupType, "type", "", "Group type (select, fallback, url-test, load-balance)")
		cmd.Flags().StringVar(&in.Strategy, "strategy", "", "Load-balance strategy")
		cmd.Flags().StringVar(&in.DefaultSelected, "default", "", "Default selected member for select groups")
		cmd.Flags().StringSliceVar(&in.Proxies, "proxy", nil, "Member outbound or group name (repeatable or comma-separated)")
		cmd.Flags().StringSliceVar(&in.Providers, "provider", nil, "Member proxy provider name (repeatable or comma-separated)")
	case config.EntryInbound:
		cmd.Flags().StringVar(&in.Type, "type", "", "Inbound type (mixed, socks, http; default mixed)")
		cmd.Flags().IntVar(&in.Port, "port", 0, "Listen port (1-65535)")
		_ = cmd.MarkFlagRequired("port")
		cmd.Flags().StringVar(&in.ExitRule, "exit-rule", "", "Target outbound, group, DIRECT, REJECT, or BY RULES (default BY RULES)")
		cmd.Flags().StringArrayVar(&in.Authentication, "auth", nil, "Optional user:pass authentication entry (repeatable)")
	}
	return cmd
}

func newConfigEntrySetCommand(opts *cliOptions, use string, kind config.EntryKind) *cobra.Command {
	var (
		rawURL              string
		rawJSON             string
		interfaceName       string
		routingMark         string
		ipVersion           string
		dialerProxy         string
		proxy               string
		updateInterval      string
		headerHWID          string
		headerUserAgent     string
		overrideInterface   string
		overrideRoutingMark string
		overrideIPVersion       string
		overrideTFO             string
		overrideRealityMLKEM768 string
		overrideDialerProxy     string
		groupType           string
		strategy            string
		defaultSelected     string
		addProxies          []string
		removeProxies       []string
		addProviders        []string
		removeProviders     []string
		inboundType         string
		inboundPort         int
		exitRule            string
		addAuth             []string
		removeAuth          []string
		clearAuth           bool
	)

	cmd := &cobra.Command{
		Use:   "set <name>",
		Short: "Update fields on an existing " + use + " entry (empty string clears optional fields)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			flags := cmd.Flags()
			strPtr := func(flagName string, val string) *string {
				if flags.Changed(flagName) {
					return &val
				}
				return nil
			}
			var portPtr *int
			if flags.Changed("port") {
				portPtr = &inboundPort
			}
			patch := config.EntryPatch{
				Warn:                logging.Warn,
				URL:                 strPtr("url", rawURL),
				JSON:                strPtr("json", rawJSON),
				InterfaceName:       strPtr("interface", interfaceName),
				RoutingMark:         strPtr("routing-mark", routingMark),
				IPVersion:           strPtr("ip-version", ipVersion),
				DialerProxy:         strPtr("dialer-proxy", dialerProxy),
				Proxy:               strPtr("proxy", proxy),
				UpdateInterval:      strPtr("update-interval", updateInterval),
				HeaderHWID:          strPtr("hwid", headerHWID),
				HeaderUserAgent:     strPtr("user-agent", headerUserAgent),
				OverrideInterface:   strPtr("override-interface", overrideInterface),
				OverrideRoutingMark: strPtr("override-mark", overrideRoutingMark),
				OverrideIPVersion:       strPtr("override-ip-version", overrideIPVersion),
				OverrideTFO:             strPtr("override-tfo", overrideTFO),
				OverrideRealityMLKEM768: strPtr("override-reality-mlkem768", overrideRealityMLKEM768),
				OverrideDialerProxy:     strPtr("override-dialer-proxy", overrideDialerProxy),
				GroupType:           strPtr("type", groupType),
				Strategy:            strPtr("strategy", strategy),
				DefaultSelected:     strPtr("default", defaultSelected),
				AddProxies:          addProxies,
				RemoveProxies:       removeProxies,
				AddProviders:        addProviders,
				RemoveProviders:     removeProviders,
				Type:                strPtr("type", inboundType),
				Port:                portPtr,
				ExitRule:            strPtr("exit-rule", exitRule),
				AddAuth:             addAuth,
				RemoveAuth:          removeAuth,
				ClearAuth:           clearAuth,
			}
			if flags.NFlag() == 0 {
				return fmt.Errorf("specify at least one flag to update %s %q", use, args[0])
			}
			if err := config.UpdateEntry(opts.configPath, kind, args[0], patch); err != nil {
				return err
			}
			logging.Infof("Updated %s %q.", use, args[0])
			return nil
		},
	}

	switch kind {
	case config.EntryProxy:
		cmd.Flags().StringVar(&rawURL, "url", "", "Switch to URI mode with this proxy URI")
		cmd.Flags().StringVar(&rawJSON, "json", "", "Switch to object mode with this Mihomo JSON object")
		cmd.Flags().StringVar(&interfaceName, "interface", "", "Outgoing Linux device name (URI mode)")
		cmd.Flags().StringVar(&routingMark, "routing-mark", "", "Routing mark in decimal or 0x hex (URI mode)")
		cmd.Flags().StringVar(&ipVersion, "ip-version", "", "IP version (dual, ipv4, ipv6, ipv4-prefer, ipv6-prefer; URI mode)")
		cmd.Flags().StringVar(&dialerProxy, "dialer-proxy", "", "Chain connection through outbound/group (URI mode)")
	case config.EntryProvider:
		cmd.Flags().StringVar(&rawURL, "url", "", "Subscription URL")
		cmd.Flags().StringVar(&proxy, "proxy", "", "Outbound/group used to download the subscription")
		cmd.Flags().StringVar(&updateInterval, "update-interval", "", "Subscription refresh interval in seconds")
		cmd.Flags().StringVar(&headerHWID, "hwid", "", "Identity header mode (real, spoofed, -)")
		cmd.Flags().StringVar(&headerUserAgent, "user-agent", "", "User-Agent header preset or literal")
		cmd.Flags().StringVar(&overrideInterface, "override-interface", "", "Override outgoing device for imported nodes")
		cmd.Flags().StringVar(&overrideRoutingMark, "override-mark", "", "Override routing mark for imported nodes")
		cmd.Flags().StringVar(&overrideIPVersion, "override-ip-version", "", "Override IP version for imported nodes")
		cmd.Flags().StringVar(&overrideTFO, "override-tfo", "", "Override TCP Fast Open for imported nodes (enable, disable)")
		cmd.Flags().StringVar(&overrideRealityMLKEM768, "override-reality-mlkem768", "", "Enable X25519-MLKEM768 on Reality nodes (0, 1)")
		cmd.Flags().StringVar(&overrideDialerProxy, "override-dialer-proxy", "", "Override dialer-proxy for imported nodes")
	case config.EntryGroup:
		cmd.Flags().StringVar(&groupType, "type", "", "Group type (select, fallback, url-test, load-balance)")
		cmd.Flags().StringVar(&strategy, "strategy", "", "Load-balance strategy")
		cmd.Flags().StringVar(&defaultSelected, "default", "", "Default selected member for select groups")
		cmd.Flags().StringSliceVar(&addProxies, "add-proxy", nil, "Add member outbound or group (repeatable or comma-separated)")
		cmd.Flags().StringSliceVar(&removeProxies, "remove-proxy", nil, "Remove member outbound or group (repeatable or comma-separated)")
		cmd.Flags().StringSliceVar(&addProviders, "add-provider", nil, "Add member proxy provider (repeatable or comma-separated)")
		cmd.Flags().StringSliceVar(&removeProviders, "remove-provider", nil, "Remove member proxy provider (repeatable or comma-separated)")
	case config.EntryInbound:
		cmd.Flags().StringVar(&inboundType, "type", "", "Inbound type (mixed, socks, http)")
		cmd.Flags().IntVar(&inboundPort, "port", 0, "Listen port (1-65535)")
		cmd.Flags().StringVar(&exitRule, "exit-rule", "", "Target outbound, group, DIRECT, REJECT, or BY RULES")
		cmd.Flags().StringArrayVar(&addAuth, "add-auth", nil, "Add user:pass authentication entry (repeatable)")
		cmd.Flags().StringArrayVar(&removeAuth, "remove-auth", nil, "Remove user:pass authentication entry (repeatable)")
		cmd.Flags().BoolVar(&clearAuth, "clear-auth", false, "Remove all authentication entries")
	}
	return cmd
}

func newConfigEntryShowCommand(opts *cliOptions, use string, kind config.EntryKind) *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Show redacted details for a " + use + " entry",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			detail, err := config.ShowEntry(opts.configPath, kind, args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			enabled := "no"
			if detail.Enabled {
				enabled = "yes"
			}
			fmt.Fprintf(out, "name: %s\nenabled: %s\nref: %s\n", detail.Name, enabled, detail.Ref)
			for _, kv := range detail.Fields {
				fmt.Fprintf(out, "%s: %s\n", kv.Key, kv.Value)
			}
			if len(detail.Proxies) > 0 {
				fmt.Fprintf(out, "proxies: %s\n", strings.Join(detail.Proxies, ", "))
			}
			if len(detail.Providers) > 0 {
				fmt.Fprintf(out, "providers: %s\n", strings.Join(detail.Providers, ", "))
			}
			if !detail.Routes.IsEmpty() {
				fmt.Fprintln(out, "routes:")
				printRouteRuleSet(out, detail.Routes, "  ")
			}
			return nil
		},
	}
}

func newConfigEntryListCommand(opts *cliOptions, use string, kind config.EntryKind) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List configured " + use + " entries (secrets redacted)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			entries, err := config.ListEntries(opts.configPath, kind)
			if err != nil {
				return err
			}
			if len(entries) == 0 {
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			showIndex := kind == config.EntryProxy || kind == config.EntryGroup
			if showIndex {
				fmt.Fprintln(tw, "#\tNAME\tENABLED\tDETAIL")
			} else {
				fmt.Fprintln(tw, "NAME\tENABLED\tDETAIL")
			}
			for i, e := range entries {
				enabled := "no"
				if e.Enabled {
					enabled = "yes"
				}
				if showIndex {
					fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", i+1, e.Name, enabled, e.Detail)
				} else {
					fmt.Fprintf(tw, "%s\t%s\t%s\n", e.Name, enabled, e.Detail)
				}
			}
			return tw.Flush()
		},
	}
}

func newConfigEntryToggleCommand(opts *cliOptions, use string, kind config.EntryKind, action string, enabled bool) *cobra.Command {
	return &cobra.Command{
		Use:   action + " <name>",
		Short: fmt.Sprintf("%s a %s entry by name", capitalizeFirst(action), use),
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if err := config.SetEntryEnabled(opts.configPath, kind, args[0], enabled); err != nil {
				return err
			}
			logging.Infof("%sd %s %q.", capitalizeFirst(action), use, args[0])
			return nil
		},
	}
}

func newConfigEntryRemoveCommand(opts *cliOptions, use string, kind config.EntryKind) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a " + use + " entry by name",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			warnings, err := config.RemoveEntry(opts.configPath, kind, args[0])
			if err != nil {
				return err
			}
			logging.Infof("Removed %s %q.", use, args[0])
			for _, w := range warnings {
				logging.Warn(w)
			}
			return nil
		},
	}
}

func newConfigEntryReorderCommand(opts *cliOptions, use string, kind config.EntryKind) *cobra.Command {
	var (
		rawIDs   string
		rawNames string
	)
	cmd := &cobra.Command{
		Use:   "reorder",
		Short: "Reorder all " + use + " entries (defines rule priority)",
		Example: commandExamples(
			"config "+use+" reorder --ids 3,1,2",
			"config "+use+" reorder --names third,first,second",
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			hasIDs := cmd.Flags().Changed("ids")
			hasNames := cmd.Flags().Changed("names")
			if hasIDs == hasNames {
				return errors.New("specify exactly one of --ids or --names")
			}
			var (
				ids   []int
				names []string
				err   error
			)
			if hasIDs {
				ids, err = parseCSVInts(rawIDs)
				if err != nil {
					return err
				}
			} else {
				names, err = parseCSVNames(rawNames)
				if err != nil {
					return err
				}
			}
			if err := config.ReorderEntries(opts.configPath, kind, ids, names); err != nil {
				return err
			}
			logging.Infof("Reordered %s entries.", use)
			return nil
		},
	}
	cmd.Flags().StringVar(&rawIDs, "ids", "", "Comma-separated 1-based indices from list (must include every entry once)")
	cmd.Flags().StringVar(&rawNames, "names", "", "Comma-separated entry names (must include every entry once)")
	return cmd
}

func parseCSVInts(raw string) ([]int, error) {
	parts := strings.Split(raw, ",")
	ids := make([]int, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return nil, fmt.Errorf("empty value in --ids %q", raw)
		}
		n, err := strconv.Atoi(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid index %q in --ids", trimmed)
		}
		ids = append(ids, n)
	}
	return ids, nil
}

func parseCSVNames(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	names := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return nil, fmt.Errorf("empty value in --names %q", raw)
		}
		names = append(names, trimmed)
	}
	return names, nil
}

func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	if s[0] >= 'a' && s[0] <= 'z' {
		return string(s[0]-'a'+'A') + s[1:]
	}
	return s
}
