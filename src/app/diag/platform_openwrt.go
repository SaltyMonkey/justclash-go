package diag

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	openwrt "github.com/SaltyMonkey/justclash-go/src/app/diag/openwrt"
	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

const defaultTableName = defaults.NFTableName

// InspectNFTables returns a human-readable snapshot of the JustClash inet nftables table
// obtained via `nft -j list table`. When unsafe is true, named set elements and terse rule
// expressions are included; otherwise only rule comments and element counts are shown.
func InspectNFTables(ctx context.Context, tableName string, unsafe bool) (string, error) {
	out, _, err := openwrt.InspectNFTables(ctx, tableName, unsafe)
	return out, err
}

func inspectFirewall(ctx context.Context, opts *FullOptions) (string, error) {
	if opts.NFTablesReport != nil {
		return opts.NFTablesReport(opts.TableName, opts.Unsafe)
	}
	out, exists, err := openwrt.InspectNFTables(ctx, opts.TableName, opts.Unsafe)
	if opts.TableExists == nil {
		// Reuse this snapshot in the orchestrator section, including query failures.
		opts.TableExists = func(string) (bool, error) { return exists, err }
	}
	return out, err
}

func tableExists(ctx context.Context, opts OrchestratorOptions) (bool, error) {
	if opts.TableExists != nil {
		return opts.TableExists(opts.TableName)
	}
	return nftables.TableExists(ctx, opts.TableName)
}

func writeDNSReport(b *strings.Builder, path string) {
	b.WriteString("\n=== DNSMasq ===\n")
	b.WriteString(openwrt.InspectDNSMasqState(path))
}

func writeFirewallStatus(ctx context.Context, b *strings.Builder, opts OrchestratorOptions) {
	if exists, err := tableExists(ctx, opts); err != nil {
		fmt.Fprintf(b, "  nftables table: inet %s (error: %v)\n", opts.TableName, err)
	} else if exists {
		fmt.Fprintf(b, "  nftables table: inet %s (present)\n", opts.TableName)
	} else {
		fmt.Fprintf(b, "  nftables table: inet %s (absent)\n", opts.TableName)
	}
}

// InspectPolicyRouting reports the policy rules and routes used by JustClash.
func InspectPolicyRouting() (string, error) {
	mgr, err := internalnetlink.New()
	if err != nil {
		return "", err
	}
	defer mgr.Close()
	return InspectRoutes(mgr, 0, 0)
}

func writeNetworkHashes(b *strings.Builder, layers workdir.LayerHashes) {
	fmt.Fprintf(b, "    dnsmasq:      %s\n", shortHash(layers.DNS))
	fmt.Fprintf(b, "    routing:      %s\n", shortHash(layers.Routing))
	fmt.Fprintf(b, "    nftables:     %s\n", shortHash(layers.Firewall))
}

func writeFirewallReport(b *strings.Builder, report string, err error) {
	b.WriteString("\n=== NFTables ===\n")
	writeReportBody(b, report, err)
}

func inspectConfigSummary(configPath string) string {
	if configPath == "" {
		configPath = paths.ConfigPath
	}
	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Sprintf("  %s (absent)\n", configPath)
		}
		return fmt.Sprintf("  error reading %s: %v\n", configPath, err)
	}

	var b strings.Builder
	errs := config.Validate(cfg)
	if len(errs) == 0 {
		fmt.Fprintf(&b, "  validation:              valid\n")
	} else {
		fmt.Fprintf(&b, "  validation:              %d error(s)\n", len(errs))
		for _, e := range errs {
			fmt.Fprintf(&b, "    - %s\n", e)
		}
	}

	if settings, ok := cfg.Section("settings"); ok {
		ifaces := "-"
		if list := settings.GetListOrFields("tproxy_input_interfaces"); len(list) > 0 {
			ifaces = strings.Join(list, ", ")
		}
		for _, kv := range [][2]string{
			{"ipv6_enabled", "0"},
			{"nft_apply_changes", "0"},
			{"dnsmasq_apply_changes", "0"},
		} {
			fmt.Fprintf(&b, "  %-24s %s\n", kv[0]+":", settings.GetTrimmedOr(kv[0], kv[1]))
		}
		fmt.Fprintf(&b, "  %-24s %s\n", "tproxy_input_interfaces:", ifaces)
		for _, kv := range [][2]string{
			{"nft_quic_mode", "-"},
			{"nft_dns_mode", "-"},
			{"nft_dot_mode", "-"},
			{"nft_doh_mode", "-"},
			{"nft_ntp_mode", "-"},
			{"nft_ntp_mode_router", "-"},
			{"mihomo_core_source_type", "-"},
		} {
			fmt.Fprintf(&b, "  %-24s %s\n", kv[0]+":", settings.GetTrimmedOr(kv[0], kv[1]))
		}
	}

	if proxy, ok := cfg.Section("proxy"); ok {
		bindIface := proxy.GetTrimmedOr("controller_bind_interface", defaults.ControllerBindInterface)
		apiTLS := proxy.GetTrimmedOr("api_tls", "0")
		fmt.Fprintf(&b, "  %-24s %s\n", "controller_bind_iface:", bindIface)
		fmt.Fprintf(&b, "  %-24s %s\n", "api_tls:", apiTLS)
		if apiTLS == "1" || strings.EqualFold(apiTLS, "true") {
			certPath := proxy.GetTrimmedOr("api_tls_cert", paths.DefaultAPITLSCertPath)
			keyPath := proxy.GetTrimmedOr("api_tls_key", paths.DefaultAPITLSKeyPath)
			fmt.Fprintf(&b, "  %-24s %s\n", "api_tls_cert:", inspectTLSCert(certPath, time.Now()))
			fmt.Fprintf(&b, "  %-24s %s\n", "api_tls_key:", inspectTLSKeyFile(keyPath))
		}
	}

	return b.String()
}
