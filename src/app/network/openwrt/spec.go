package openwrt

import (
	"slices"
	"strings"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	dnsmasq "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/dnsmasq"
	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	routing "github.com/SaltyMonkey/justclash-go/src/app/network/routing"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
	doh "github.com/SaltyMonkey/justclash-go/src/app/resources/doh"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// Spec groups the network settings for a single OpenWrt configuration.
type Spec struct {
	Routing  routing.Config
	NFTables nftables.Config
	DNSMasq  dnsmasq.Options
}

// SpecInput shares the sections and listener ports already resolved for Mihomo.
type SpecInput struct {
	Config           *uci.Config
	Settings         *uci.Section
	Proxy            *uci.Section
	TProxyPort       int
	DNSListenPort    int
	DoHFile          string
	RulesWorkdirPath string
	StaticIPs        []string
	StaticSourceIPs  []string
	Rulesets         []workdir.IPCIDRRuleset
}

// StaticLists returns the two lists persisted for incremental firewall updates.
func (s *Spec) StaticLists() (destinations, sources []string) {
	return s.NFTables.StaticIPs, s.NFTables.StaticSourceIPs
}

type dnsmasqSpec struct {
	ApplyChanges  bool `json:"apply_changes"`
	DNSListenPort int  `json:"dns_listen_port"`
}

// BuildSpec computes only the network layers. The caller supplies the core hash.
func BuildSpec(in SpecInput) (Spec, workdir.LayerHashes, error) {
	settingsSec, proxySec := in.Settings, in.Proxy
	ipv6Enabled := settingsSec.GetBoolOr("ipv6_enabled", defaults.IPv6Enabled)
	pbrPriority := settingsSec.GetIntOr("pbr_priority", defaults.PBRPriority)

	routingCfg := routing.Config{
		RoutingMark: defaults.NFTableFwmarkFinal,
		RouteTable:  defaults.NFRouteTable,
		Priority:    pbrPriority,
		IPv6Enabled: ipv6Enabled,
	}

	dmSpec := dnsmasqSpec{
		ApplyChanges:  settingsSec.GetBoolOr("dnsmasq_apply_changes", defaults.DNSMasqApplyChanges),
		DNSListenPort: in.DNSListenPort,
	}

	nftApply := settingsSec.GetBoolOr("nft_apply_changes", defaults.NFTApplyChanges)
	dohMode := settingsSec.GetTrimmedOr("nft_doh_mode", defaults.NFTMode)
	var dohIP4, dohIP6 []string
	if nftApply && dohMode == "DROP" {
		dohData, err := doh.LoadFile(in.DoHFile)
		if err != nil {
			return Spec{}, workdir.LayerHashes{}, err
		}
		dohIP4 = dohData.IPv4
		dohIP6 = dohData.IPv6
	}

	proxyMarks := collectRoutingMarks(in.Config, "proxies", "routing_mark")
	providerMarks := collectRoutingMarks(in.Config, "proxy_provider", "override_routing_mark")

	refs := make([]rulesets.Ref, 0, len(in.Rulesets))
	rulesetNames := make([]string, 0, len(in.Rulesets))
	for _, r := range in.Rulesets {
		refs = append(refs, rulesets.Ref{Name: r.Name, Source: r.URL})
		rulesetNames = append(rulesetNames, nftables.SanitizeSetName(r.Name))
	}
	slices.Sort(rulesetNames)

	inputIfaces := settingsSec.GetListOrFields("tproxy_input_interfaces")
	if len(inputIfaces) == 0 {
		inputIfaces = []string{defaults.InputInterface}
	}

	nftCfg := nftables.Config{
		TableName:                   defaults.NFTableName,
		ApplyChanges:                nftApply,
		IPv6Enabled:                 ipv6Enabled,
		RejectForwardedIPv6:         settingsSec.GetBoolOr("nft_ipv6_reject_forwarded", defaults.NFTIPv6RejectForwarded),
		TProxyPort:                  uint16(in.TProxyPort),
		FakeIPRange:                 proxySec.GetOr("fake_ip_range", ""),
		FakeIPRange6:                proxySec.GetOr("fake_ip_range6", ""),
		InputInterfaces:             inputIfaces,
		DNSMode:                     settingsSec.GetTrimmedOr("nft_dns_mode", defaults.NFTMode),
		QUICMode:                    settingsSec.GetTrimmedOr("nft_quic_mode", defaults.NFTMode),
		DoTMode:                     settingsSec.GetTrimmedOr("nft_dot_mode", defaults.NFTMode),
		DoTQUICMode:                 settingsSec.GetTrimmedOr("nft_dot_quic_mode", defaults.NFTMode),
		DoHMode:                     dohMode,
		NTPMode:                     settingsSec.GetTrimmedOr("nft_ntp_mode", defaults.NFTMode),
		NTPModeRouter:               settingsSec.GetTrimmedOr("nft_ntp_mode_router", defaults.NFTMode),
		ExcludedHijackDNSPort:       uint16(settingsSec.GetIntOr("nft_excluded_hijack_dns_port", 0)),
		ExcludedHijackDNSInterfaces: settingsSec.GetListOrFields("nft_excluded_hijack_dns_interfaces"),
		ExcludedMACs:                settingsSec.GetListOrFields("nft_mac_exclude"),
		ExcludedIPs:                 settingsSec.GetListOrFields("nft_ips_exclude"),
		ExcludedPorts:               settingsSec.GetListOrFields("nft_ports_exclude"),
		ExcludedPortsRouter:         settingsSec.GetListOrFields("nft_ports_exclude_router"),
		ExcludedUIDs:                settingsSec.GetListOrFields("nft_skuid_exclude_router"),
		ProxyRoutingMarks:           proxyMarks,
		ProviderRoutingMarks:        providerMarks,
		DoHIPv4:                     dohIP4,
		DoHIPv6:                     dohIP6,
		RulesWorkdirPath:            in.RulesWorkdirPath,
		StaticIPs:                   in.StaticIPs,
		StaticSourceIPs:             in.StaticSourceIPs,
		Rulesets:                    refs,
	}

	// Static IP contents are excluded from nftables.Config JSON (json:"-") so IP-only updates use UpdateStaticSets.
	nftHashObj := struct {
		nftables.Config
		RulesetNames []string `json:"ruleset_names"`
	}{
		Config:       nftCfg,
		RulesetNames: rulesetNames,
	}

	routingHash, err := workdir.HashValue(routingCfg)
	if err != nil {
		return Spec{}, workdir.LayerHashes{}, err
	}
	nftHash, err := workdir.HashValue(nftHashObj)
	if err != nil {
		return Spec{}, workdir.LayerHashes{}, err
	}
	dmHash, err := workdir.HashValue(dmSpec)
	if err != nil {
		return Spec{}, workdir.LayerHashes{}, err
	}

	return Spec{
		Routing:  routingCfg,
		NFTables: nftCfg,
		DNSMasq: dnsmasq.Options{
			ApplyChanges:  dmSpec.ApplyChanges,
			DNSListenPort: dmSpec.DNSListenPort,
		},
	}, workdir.LayerHashes{
		DNS:      dmHash,
		Routing:  routingHash,
		Firewall: nftHash,
	}, nil
}

func collectRoutingMarks(cfg *uci.Config, secType, key string) []uint32 {
	seen := make(map[uint32]struct{})
	var out []uint32
	addMark := func(raw string) {
		mark, err := config.ParseRoutingMark(raw)
		if err != nil || mark == 0 {
			return
		}
		if _, dup := seen[mark]; dup {
			return
		}
		seen[mark] = struct{}{}
		out = append(out, mark)
	}

	for _, sec := range cfg.SectionsByType(secType) {
		if !(&sec).GetBoolOr("enabled", true) {
			continue
		}
		if secType == "proxies" && (&sec).GetTrimmedOr("mode", "uri") == "object" {
			markStr, found, err := config.ExtractProxyObjectRoutingMark(sec.GetOr("proxy_link_object", ""))
			if err != nil || !found {
				continue
			}
			addMark(markStr)
			continue
		}
		if raw := strings.TrimSpace(sec.GetOr(key, "")); raw != "" {
			addMark(raw)
		}
	}
	slices.Sort(out)
	return out
}
