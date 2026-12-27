package generator

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"strings"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	uri "github.com/SaltyMonkey/justclash-go/src/app/uri"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// PreviewProxyProvider renders a single proxy_provider UCI section into a Mihomo ProxyProvider
// without loading ruleset catalogs or modifying UCI.
func PreviewProxyProvider(ctx context.Context, sec *uci.Section, opts Options) (string, ProxyProvider, []string, error) {
	if sec == nil {
		return "", ProxyProvider{}, nil, fmt.Errorf("proxy_provider section is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	st := &buildState{
		opts: fillDefaultOptions(opts),
		ctx:  ctx,
	}
	name, provider, ok := st.buildProxyProvider(sec)
	if !ok {
		return "", ProxyProvider{}, st.warnings, fmt.Errorf("proxy_provider requires enabled=1, name, and subscription")
	}
	return name, provider, st.warnings, nil
}

// PreviewProxyGroup renders a single proxy_group UCI section into a Mihomo ProxyGroup
// without loading ruleset catalogs or modifying UCI.
func PreviewProxyGroup(sec *uci.Section) (ProxyGroup, error) {
	if sec == nil {
		return ProxyGroup{}, fmt.Errorf("proxy_group section is nil")
	}
	_, group, ok := buildProxyGroup(sec)
	if !ok {
		return ProxyGroup{}, fmt.Errorf("proxy_group requires enabled=1, name, and group_type")
	}
	return group, nil
}

func (st *buildState) buildProxyProviders(cfg *uci.Config) map[string]ProxyProvider {
	out := make(map[string]ProxyProvider)
	for _, sec := range cfg.SectionsByType("proxy_provider") {
		if name, provider, ok := st.buildProxyProvider(&sec); ok {
			out[name] = provider
		}
	}
	return out
}

func (st *buildState) buildProxyProvider(sec *uci.Section) (string, ProxyProvider, bool) {
	if !sec.GetBoolOr("enabled", true) {
		return "", ProxyProvider{}, false
	}
	name := strings.TrimSpace(sec.GetOr("name", ""))
	subURL := strings.TrimSpace(sec.GetOr("subscription", ""))
	if name == "" || subURL == "" {
		st.warnf("skip proxy_provider without name or subscription")
		return "", ProxyProvider{}, false
	}

	overrideExpr := []string{
		`(select(.network == "grpc" and (.["grpc-opts"]["grpc-service-name"] == null or .["grpc-opts"]["grpc-service-name"] == "")) | .["grpc-opts"]["grpc-service-name"]) = "/"`,
	}
	if sec.GetBoolOr("override_reality_mlkem768", true) {
		overrideExpr = append(overrideExpr, `.["reality-opts"] |= (select(. != null) | .["support-x25519mlkem768"] = true)`)
	}

	override := ProviderOverride{
		UDP:           true,
		DialerProxy:   strings.TrimSpace(sec.GetOr("override_dialer_proxy", "")),
		InterfaceName: strings.TrimSpace(sec.GetOr("override_interface_name", "")),
		IPVersion:     strings.TrimSpace(sec.GetOr("override_ip_version", "")),
		OverrideExpr:  overrideExpr,
	}
	switch strings.TrimSpace(sec.GetOr("override_tfo", "")) {
	case "enable":
		override.TFO = new(true)
	case "disable":
		override.TFO = new(false)
	}
	if rawMark := strings.TrimSpace(sec.GetOr("override_routing_mark", "")); rawMark != "" {
		if mark, err := config.ParseRoutingMark(rawMark); err == nil {
			override.RoutingMark = mark
		}
	}

	provider := ProxyProvider{
		Type:          "http",
		URL:           subURL,
		Interval:      sec.GetIntOr("update_interval", defaults.ProviderUpdateInterval),
		SizeLimit:     sec.GetIntOr("size_limit", defaults.SizeLimitBytes),
		Proxy:         sec.GetTrimmedOr("proxy", defaults.Proxy),
		Filter:        sec.GetOr("filter", ""),
		ExcludeFilter: sec.GetOr("exclude_filter", ""),
		ExcludeType:   sec.GetOr("exclude_type", ""),
		Override:      override,
		AgePrivateKey: strings.TrimSpace(sec.GetOr("age_private_key", "")),
	}

	ua := st.resolveUserAgent(sec.GetTrimmedOr("header_user_agent", "__mihomo__"))
	if headers := st.buildProviderHeaders(sec, ua); len(headers) > 0 {
		provider.Header = headers
	}

	if sec.GetBoolOr("health_check", false) {
		provider.HealthCheck = &HealthCheck{
			Enable:         true,
			Lazy:           sec.GetBoolOr("health_check_lazy", false),
			URL:            sec.GetTrimmedOr("health_check_url", defaults.HealthCheckURL),
			ExpectedStatus: sec.GetTrimmedOr("health_check_expected_status", defaults.HealthCheckResult),
			Interval:       sec.GetIntOr("health_check_interval", defaults.HealthCheckInterval),
			Timeout:        sec.GetIntOr("health_check_timeout", defaults.HealthCheckTimeout),
		}
	}

	return name, provider, true
}

func (st *buildState) buildProviderHeaders(sec *uci.Section, userAgent string) map[string][]string {
	headers := make(map[string][]string)

	hwidMode := strings.TrimSpace(sec.GetOr("header_hwid", ""))
	switch hwidMode {
	case "1", "real":
		if info := st.hwidInfo(); info.HWID != "" {
			headers["x-hwid"] = []string{info.HWID}
			headers["x-device-os"] = []string{info.DeviceOS}
			headers["x-ver-os"] = []string{info.VersionOS}
			headers["x-device-model"] = []string{info.DeviceModel}
		}
	case "spoofed":
		headers["x-hwid"] = []string{sec.GetOr("header_hwid_custom", "")}
		headers["x-device-os"] = []string{sec.GetOr("header_os_custom", "")}
		headers["x-ver-os"] = []string{sec.GetOr("header_os_version_custom", "")}
		headers["x-device-model"] = []string{sec.GetOr("header_device_model_custom", "")}
	}

	if auth := sec.GetOr("header_authorization", ""); auth != "" {
		headers["Authorization"] = []string{auth}
	}
	if userAgent != "" {
		headers["User-Agent"] = []string{userAgent}
	}
	if agePub := strings.TrimSpace(sec.GetOr("header_age_public_key", "")); agePub != "" {
		headers["X-Age-Public-Key"] = []string{agePub}
	}
	return headers
}

func (st *buildState) buildProxyGroups(cfg *uci.Config) (groups []ProxyGroup, rules []string, providers map[string]RuleProvider, fakeIPRules []string) {
	groups = make([]ProxyGroup, 0)
	providers = make(map[string]RuleProvider)

	for _, sec := range cfg.SectionsByType("proxy_group") {
		name, group, ok := buildProxyGroup(&sec)
		if !ok {
			continue
		}
		groups = append(groups, group)

		downloadProxy := defaults.Proxy
		if (&sec).GetBoolOr("use_proxy_group_for_list_update", false) {
			downloadProxy = name
		}
		st.appendRoutingSection(&sec, name, downloadProxy, &rules, providers, &fakeIPRules)
	}
	return groups, rules, providers, fakeIPRules
}

func buildProxyGroup(sec *uci.Section) (string, ProxyGroup, bool) {
	if !sec.GetBoolOr("enabled", true) {
		return "", ProxyGroup{}, false
	}
	name := strings.TrimSpace(sec.GetOr("name", ""))
	groupType := strings.TrimSpace(sec.GetOr("group_type", ""))
	if name == "" || groupType == "" {
		return "", ProxyGroup{}, false
	}

	group := ProxyGroup{
		Name:           name,
		Type:           groupType,
		URL:            strings.TrimSpace(sec.GetOr("check_url", "")),
		ExpectedStatus: strings.TrimSpace(sec.GetOr("expected_status", "")),
		Proxies:        sec.GetListOrFields("proxies"),
		Use:            sec.GetListOrFields("providers"),
		Filter:         sec.GetOr("filter", ""),
		ExcludeFilter:  sec.GetOr("exclude_filter", ""),
		ExcludeType:    sec.GetOr("exclude_type", ""),
		Interval:       sec.GetIntOr("check_interval", 0),
		Timeout:        sec.GetIntOr("check_timeout", 0),
		MaxFailedTimes: sec.GetIntOr("max_failed_times", 0),
		Lazy:           sec.GetBoolPtr("lazy"),
	}

	switch groupType {
	case "url-test":
		group.Tolerance = sec.GetIntPtr("tolerance")
	case "load-balance":
		group.Strategy = strings.TrimSpace(sec.GetOr("strategy", ""))
	case "select":
		group.DefaultSelected = strings.TrimSpace(sec.GetOr("default_selected", ""))
	}

	return name, group, true
}

func (st *buildState) buildProxies(cfg *uci.Config) (proxies []jsontext.Value, rules []string, providers map[string]RuleProvider, fakeIPRules []string) {
	proxies = make([]jsontext.Value, 0)
	providers = make(map[string]RuleProvider)

	for _, sec := range cfg.SectionsByType("proxies") {
		if !(&sec).GetBoolOr("enabled", true) {
			continue
		}
		name := strings.TrimSpace(sec.GetOr("name", ""))
		if name == "" {
			continue
		}
		mode := (&sec).GetTrimmedOr("mode", "uri")

		var rawProxy jsontext.Value
		if mode == "object" {
			rawObj := strings.TrimSpace(sec.GetOr("proxy_link_object", ""))
			if rawObj == "" {
				st.warnf("skip empty proxy %q", name)
				continue
			}
			encoded, err := injectProxyName([]byte(rawObj), name)
			if err != nil {
				st.warnf("failed to parse proxy object %q: %v", name, err)
				continue
			}
			rawProxy = encoded
		} else {
			rawURI := strings.TrimSpace(sec.GetOr("proxy_link_uri", ""))
			if rawURI == "" {
				st.warnf("skip empty proxy %q", name)
				continue
			}
			var mark uint32
			if rawMark := strings.TrimSpace(sec.GetOr("routing_mark", "")); rawMark != "" {
				if parsed, err := config.ParseRoutingMark(rawMark); err == nil {
					mark = parsed
				}
			}
			parsed, err := uri.Parse(rawURI, uri.Options{
				Name:          name,
				DialerProxy:   strings.TrimSpace(sec.GetOr("dialer_proxy", "")),
				InterfaceName: strings.TrimSpace(sec.GetOr("interface_name", "")),
				RoutingMark:   mark,
				IPVersion:     strings.TrimSpace(sec.GetOr("ip_version", "")),
				RandomUA:      st.randomUA(),
				Warn:          func(msg string) { st.warnf("proxy %q: %s", name, msg) },
			})
			if err != nil {
				st.warnf("failed to parse proxy URI %q: %v", name, err)
				continue
			}
			encoded, err := jsonutil.MarshalCompact(parsed)
			if err != nil {
				st.warnf("failed to encode proxy URI %q: %v", name, err)
				continue
			}
			rawProxy = encoded
		}

		proxies = append(proxies, rawProxy)

		downloadProxy := defaults.Proxy
		if (&sec).GetBoolOr("use_proxy_for_list_update", false) {
			downloadProxy = name
		}
		st.appendRoutingSection(&sec, name, downloadProxy, &rules, providers, &fakeIPRules)
	}
	return proxies, rules, providers, fakeIPRules
}

// injectProxyName validates raw as a JSON object and injects the UCI name
// while keeping all other field values verbatim (preserving integer precision).
func injectProxyName(raw []byte, name string) (jsontext.Value, error) {
	decoded, err := jsonutil.Decode[map[string]jsontext.Value](raw)
	if err != nil {
		return nil, err
	}
	if decoded == nil {
		return nil, fmt.Errorf("expected JSON object, got null")
	}
	encodedName, err := jsonutil.MarshalCompact(name)
	if err != nil {
		return nil, err
	}
	decoded["name"] = encodedName
	return jsonutil.MarshalCompact(decoded)
}

func (st *buildState) appendRoutingSection(
	sec *uci.Section,
	targetName, downloadProxy string,
	rules *[]string,
	providers map[string]RuleProvider,
	fakeIPRules *[]string,
) {
	enabledList := sec.GetListOrFields("enabled_list")
	interval := sec.GetIntOr("list_update_interval", defaults.RulesetInterval)
	sizeLimit := sec.GetIntOr("size_limit", defaults.SizeLimitBytes)
	srcIPs := sec.GetListOrFields("additional_srcip_route")
	udpPorts := sec.GetListOrFields("additional_udp_dst_port_route")
	tcpPorts := sec.GetListOrFields("additional_tcp_dst_port_route")
	domains := sec.GetListOrFields("additional_domain_route")
	geoSites := sec.GetListOrFields("enabled_geosite_list")
	destIPs := sec.GetListOrFields("additional_destip_route")
	geoIPs := sec.GetListOrFields("enabled_geoip_list")

	for _, cidr := range srcIPs {
		st.staticSourceIPs[cidr] = struct{}{}
	}
	*rules = append(*rules, buildManualRules(srcIPs, "SRC-IP-CIDR", targetName, "")...)
	*rules = append(*rules, buildDstPortRules(udpPorts, tcpPorts, targetName)...)

	bundle := st.buildRulesetBundle(st.routingRulesets, enabledList, targetName, downloadProxy, interval, sizeLimit, "all")
	for k, v := range bundle.ruleProviders {
		providers[k] = v
	}
	*fakeIPRules = append(*fakeIPRules, bundle.fakeIPRules...)

	// Domain-based rules precede IP-based destination rules.
	for _, domain := range domains {
		*rules = append(*rules, fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", domain, targetName))
		if _, excluded := st.fakeIPExcluded[domain]; !excluded {
			*fakeIPRules = append(*fakeIPRules, fmt.Sprintf("DOMAIN-SUFFIX,%s,fake-ip", domain))
		}
	}
	for _, gs := range geoSites {
		*rules = append(*rules, fmt.Sprintf("GEOSITE,%s,%s", gs, targetName))
		*fakeIPRules = append(*fakeIPRules, fmt.Sprintf("GEOSITE,%s,fake-ip", gs))
	}
	*rules = append(*rules, bundle.domainRules...)

	for _, cidr := range destIPs {
		st.staticIPs[cidr] = struct{}{}
	}
	*rules = append(*rules, buildManualRules(destIPs, "IP-CIDR", targetName, "no-resolve")...)
	*rules = append(*rules, buildManualRules(geoIPs, "GEOIP", targetName, "no-resolve")...)
	*rules = append(*rules, bundle.ipRules...)
}
