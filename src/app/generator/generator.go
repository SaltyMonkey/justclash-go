package generator

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	useragent "github.com/SaltyMonkey/justclash-go/src/app/resources/useragent"
	sysinfo "github.com/SaltyMonkey/justclash-go/src/app/sysinfo"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// Options controls file paths and runtime hooks used during Mihomo JSON generation.
type Options struct {
	ControllerBindAddr       string
	ControllerUnixSocketPath string
	DashboardPath            string
	RulesetsFile             string
	UserRulesetsFile         string
	BlockRulesetsFile        string
	UserBlockRulesetsFile    string
	UserAgentsFile           string
	RulesWorkdirPath         string
	UserRulesets             config.RulesetSnapshot
	// CoreVersionProvider returns the installed Mihomo version (for global-ua=__mihomo__).
	// When nil, constants.NoDataString is used.
	CoreVersionProvider func(context.Context) string
	HWIDProvider        func(context.Context) (HWIDInfo, error)
	RandomUAProvider    func() (string, error)
}

// HWIDInfo supplies device identity headers for proxy providers with header_hwid=real.
type HWIDInfo struct {
	HWID        string
	DeviceOS    string
	VersionOS   string
	DeviceModel string
}

// IPCIDRRulesetRef identifies an active IP-CIDR ruleset for nftables sidecar caching.
type IPCIDRRulesetRef struct {
	Name string
	URL  string
}

// Result contains the generated Mihomo JSON document, sidecar caches, and warnings.
type Result struct {
	Config                *Document
	ActiveStaticIPs       []string
	ActiveStaticSourceIPs []string
	ActiveIPCIDRRulesets  []IPCIDRRulesetRef
	Warnings              []string
}

type buildState struct {
	opts              Options
	ctx               context.Context
	fakeIPExcluded    map[string]struct{}
	routingRulesets   map[string]config.RulesetEntry
	blockRulesets     map[string]config.RulesetEntry
	staticIPs         map[string]struct{}
	staticSourceIPs   map[string]struct{}
	ipcidrRulesets    map[IPCIDRRulesetRef]struct{}
	warnings          []string
	coreVersionCached string
	coreVersionLoaded bool
	userAgents        []string
	userAgentsLoaded  bool
	hwidCached        HWIDInfo
	hwidLoaded        bool
}

// DefaultOptions returns Options populated with packaged OpenWrt paths and default HWID provider.
// Callers running against an installed Mihomo binary should set CoreVersionProvider.
func DefaultOptions() Options {
	return Options{
		ControllerBindAddr:       "127.0.0.1",
		ControllerUnixSocketPath: paths.CoreUnixSocketPath,
		DashboardPath:            paths.DashboardPath,
		RulesetsFile:             paths.RulesetsFile,
		UserRulesetsFile:         paths.UserRulesetsFile,
		BlockRulesetsFile:        paths.RulesetsBlocksFile,
		UserBlockRulesetsFile:    paths.UserRulesetsBlocksFile,
		UserAgentsFile:           paths.UserAgentsFile,
		RulesWorkdirPath:         paths.CoreWorkdirRulesPath,
		HWIDProvider:             defaultHWIDProvider,
	}
}

func defaultHWIDProvider(ctx context.Context) (HWIDInfo, error) {
	info, err := sysinfo.ReadDeviceInfo(ctx)
	if err != nil {
		return HWIDInfo{}, err
	}
	return HWIDInfo{
		HWID:        info.HWID,
		DeviceOS:    info.OS.Name,
		VersionOS:   info.OS.Version,
		DeviceModel: info.Model,
	}, nil
}

// GenerateFromFile parses configPath and builds a Mihomo JSON configuration.
func GenerateFromFile(ctx context.Context, configPath string, opts Options) (*Result, error) {
	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		return nil, err
	}
	return Generate(ctx, cfg, opts)
}

// Generate compiles a parsed JustClash UCI configuration into a typed Mihomo Document.
func Generate(ctx context.Context, cfg *uci.Config, opts Options) (*Result, error) {
	if cfg == nil {
		return nil, errors.New("UCI configuration is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opts = fillDefaultOptions(opts)

	settingsSec, ok := cfg.Section("settings")
	if !ok {
		return nil, errors.New("missing required UCI section: settings")
	}
	proxySec, ok := cfg.Section("proxy")
	if !ok {
		return nil, errors.New("missing required UCI section: proxy")
	}

	st, err := newBuildState(ctx, opts, proxySec)
	if err != nil {
		return nil, err
	}

	ipv6Enabled := settingsSec.GetBoolOr("ipv6_enabled", defaults.IPv6Enabled)
	coreRules := buildCoreRules(settingsSec)
	listeners, inboundRules := st.buildListeners(cfg, proxySec.GetIntOr("tproxy_port", defaults.TProxyPort), ipv6Enabled)
	proxyProviders := st.buildProxyProviders(cfg)
	blockRes := st.buildOptionalBlockSection(cfg)
	directRes := st.buildOptionalDirectSection(cfg)
	proxyGroups, groupRules, groupRuleProviders, groupFakeIPRules := st.buildProxyGroups(cfg)
	proxies, proxyRules, proxyRuleProviders, proxyFakeIPRules := st.buildProxies(cfg)

	doc := &Document{
		AllowLAN:      true,
		InterfaceName: strings.TrimSpace(proxySec.GetOr("interface_name", "")),
		Mode:          "rule",
		IPv6:          ipv6Enabled,
		Secret:        proxySec.GetOr("api_password", ""),
		ExternalControllerCORS: CORS{
			AllowOrigins:        []string{"*"},
			AllowPrivateNetwork: true,
		},
		LogLevel:          proxySec.GetTrimmedOr("log_level", "warning"),
		UnifiedDelay:      proxySec.GetBoolOr("unified_delay", false),
		TCPConcurrent:     proxySec.GetBoolOr("tcp_concurrent", false),
		RoutingMark:       defaults.NFTableFwmarkProxy,
		GlobalUA:          st.resolveUserAgent(proxySec.GetTrimmedOr("global_ua", "__mihomo__")),
		FindProcessMode:   "off",
		ETagSupport:       proxySec.GetBoolOr("etag_support", false),
		KeepAliveIdle:     proxySec.GetIntOr("keep_alive_idle", defaults.KeepAliveIdle),
		KeepAliveInterval: proxySec.GetIntOr("keep_alive_interval", defaults.KeepAliveInterval),
		Profile: Profile{
			StoreSelected: proxySec.GetBoolOr("profile_store_selected", false),
			StoreFakeIP:   proxySec.GetBoolOr("profile_store_fake_ip", false),
		},
		Listeners:      listeners,
		Hosts:          buildSlashMultimap(proxySec.GetList("hosts")),
		NTP:            buildNTP(proxySec),
		RuleProviders:  mergeRuleProviderMaps(directRes.ruleProviders, blockRes.ruleProviders, groupRuleProviders, proxyRuleProviders),
		DNS:            buildDNS(proxySec, ipv6Enabled, blockRes, proxySec.GetListOrFields("fake_ip_exclude_domains"), directRes.fakeIPRules, groupFakeIPRules, proxyFakeIPRules),
		Sniffer:        buildSniffer(proxySec),
		Proxies:        proxies,
		ProxyGroups:    proxyGroups,
		ProxyProviders: proxyProviders,
		Rules:          mergeRules(coreRules, inboundRules, blockRes.rules, directRes.rules, groupRules, proxyRules),
	}

	st.applyController(doc, settingsSec, proxySec)
	applyGeoData(doc, settingsSec, proxySec)

	return &Result{
		Config:                doc,
		ActiveStaticIPs:       sortedKeys(st.staticIPs),
		ActiveStaticSourceIPs: sortedKeys(st.staticSourceIPs),
		ActiveIPCIDRRulesets:  sortedIPCIDRRefs(st.ipcidrRulesets),
		Warnings:              st.warnings,
	}, nil
}

// WriteConfig writes the compact Mihomo configuration and returns the byte count.
func WriteConfig(w io.Writer, res *Result) (int, error) {
	if res == nil || res.Config == nil {
		return 0, errors.New("generator result is empty")
	}
	return jsonutil.EncodeCompact(w, res.Config)
}

// MarshalConfig encodes res.Config as compact JSON without HTML escaping.
func MarshalConfig(res *Result) ([]byte, error) {
	var buf bytes.Buffer
	if _, err := WriteConfig(&buf, res); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// MarshalConfigPretty encodes res.Config as indented JSON without HTML escaping for human-readable output.
func MarshalConfigPretty(res *Result) ([]byte, error) {
	if res == nil || res.Config == nil {
		return nil, errors.New("generator result is empty")
	}
	return jsonutil.MarshalIndent(res.Config, 2)
}

func newBuildState(ctx context.Context, opts Options, proxySec *uci.Section) (*buildState, error) {
	routingCatalog, err := opts.UserRulesets.LoadCatalog(opts.RulesetsFile, opts.UserRulesetsFile)
	if err != nil {
		return nil, fmt.Errorf("load routing rulesets: %w", err)
	}
	blockCatalog, err := opts.UserRulesets.LoadCatalog(opts.BlockRulesetsFile, opts.UserBlockRulesetsFile)
	if err != nil {
		return nil, fmt.Errorf("load blocking rulesets: %w", err)
	}
	fakeIPExcludeDomains := proxySec.GetListOrFields("fake_ip_exclude_domains")
	fakeIPExcluded := make(map[string]struct{}, len(fakeIPExcludeDomains))
	for _, d := range fakeIPExcludeDomains {
		fakeIPExcluded[d] = struct{}{}
	}
	st := &buildState{
		opts:            opts,
		ctx:             ctx,
		fakeIPExcluded:  fakeIPExcluded,
		staticIPs:       make(map[string]struct{}),
		staticSourceIPs: make(map[string]struct{}),
		ipcidrRulesets:  make(map[IPCIDRRulesetRef]struct{}),
	}
	st.routingRulesets = st.indexRulesetCatalog(routingCatalog)
	st.blockRulesets = st.indexRulesetCatalog(blockCatalog)
	return st, nil
}

func buildCoreRules(settingsSec *uci.Section) []string {
	// Core drops precede inbound, block, direct, group, and proxy routes.
	if settingsSec.GetTrimmedOr("nft_quic_mode", defaults.NFTMode) != "DROP IN CORE" {
		return nil
	}
	return buildDstPortRules(
		[]string{strconv.Itoa(defaults.TLSPort), strconv.Itoa(defaults.SecondaryTLSPort)},
		nil,
		"REJECT-DROP",
	)
}

func (st *buildState) buildOptionalBlockSection(cfg *uci.Config) blockSectionResult {
	blockSec, ok := cfg.Section("block_rules")
	if !ok {
		return blockSectionResult{}
	}
	return st.buildBlockSection(blockSec)
}

func (st *buildState) buildOptionalDirectSection(cfg *uci.Config) directSectionResult {
	for _, sec := range cfg.SectionsByType("direct_rules") {
		if !sec.Anonymous && sec.Name == "direct_rules" {
			return st.buildDirectSection(&sec)
		}
	}
	return directSectionResult{}
}

func (st *buildState) applyController(doc *Document, settingsSec, proxySec *uci.Section) {
	if proxySec.GetBoolOr("use_dashboard", false) {
		dashboardRepo := proxySec.GetTrimmedOr("dashboard_repo", defaults.ExternalPanel)
		doc.ExternalUI = st.opts.DashboardPath
		doc.ExternalUIURL = resolveDashboardURL(settingsSec, dashboardRepo)
	}
	endpoint := net.JoinHostPort(st.opts.ControllerBindAddr, strconv.Itoa(defaults.ExternalControllerPort))
	doc.ExternalControllerUnix = st.opts.ControllerUnixSocketPath
	if proxySec.GetBoolOr("api_tls", defaults.APITLS) {
		doc.ExternalControllerTLS = endpoint
		doc.TLS = &TLSConfig{
			Certificate: proxySec.GetTrimmedOr("api_tls_cert", paths.DefaultAPITLSCertPath),
			PrivateKey:  proxySec.GetTrimmedOr("api_tls_key", paths.DefaultAPITLSKeyPath),
		}
		return
	}
	doc.ExternalController = endpoint
}

func applyGeoData(doc *Document, settingsSec, proxySec *uci.Section) {
	if !proxySec.GetBoolOr("geodata_mode", false) {
		return
	}
	geodataAutoUpdate := proxySec.GetBoolOr("geodata_autoupdate", false)
	doc.GeodataMode = true
	doc.GeodataLoader = "memconservative"
	doc.GeoAutoUpdate = &geodataAutoUpdate
	doc.GeoAutoupdateInterval = proxySec.GetIntOr("geodata_autoupdate_interval", defaults.GeoDataUpdateInterval)
	doc.GeoXURL = &GeoXURL{
		GeoIP:   settingsSec.GetTrimmedOr("mihomo_geoip_url", defaults.GeoIPURL),
		GeoSite: settingsSec.GetTrimmedOr("mihomo_geosite_url", defaults.GeoSiteURL),
		MMDB:    false,
		ASN:     false,
	}
}

func buildNTP(proxySec *uci.Section) NTP {
	return NTP{
		Enable:        proxySec.GetBoolOr("core_ntp_enabled", false),
		WriteToSystem: proxySec.GetBoolOr("core_ntp_write_system", false),
		Server:        proxySec.GetOr("core_ntp_server", ""),
		Port:          proxySec.GetIntOr("core_ntp_port", defaults.NTPPort),
		Interval:      proxySec.GetIntOr("core_ntp_interval", defaults.CoreNTPInterval),
		DialerProxy:   defaults.Proxy,
	}
}

func buildDNS(
	proxySec *uci.Section,
	ipv6Enabled bool,
	blockRes blockSectionResult,
	fakeIPExcludeDomains []string,
	directFakeIPRules, groupFakeIPRules, proxyFakeIPRules []string,
) DNS {
	customNSPolicy := buildSlashMultimap(proxySec.GetList("nameserver_policy"))
	nsPolicy := mergeNameserverPolicies(
		blockRes.policyRulesets,
		blockRes.policyGeoSite,
		blockRes.policySuffixes,
		customNSPolicy,
	)
	customRealIPRules := buildFakeIPRules(fakeIPExcludeDomains, "DOMAIN-SUFFIX", "real-ip")

	dns := DNS{
		Enable:                true,
		CacheAlgorithm:        "arc",
		CacheMaxSize:          proxySec.GetIntOr("dns_cache_max_size", defaults.DNSCacheMaxSize),
		Listen:                fmt.Sprintf("127.0.0.1:%d", proxySec.GetIntOr("dns_listen_port", defaults.DNSListenPort)),
		PreferH3:              false,
		IPv6:                  ipv6Enabled,
		UseSystemHosts:        proxySec.GetBoolOr("use_system_hosts", false),
		UseHosts:              true,
		NameserverPolicy:      nsPolicy,
		DefaultNameserver:     nonNilSlice(proxySec.GetList("default_nameserver")),
		Nameserver:            nonNilSlice(proxySec.GetList("nameserver")),
		ProxyServerNameserver: nonNilSlice(proxySec.GetList("proxy_server_nameserver")),
		RespectRules:          proxySec.GetBoolOr("respect_rules", false),
		EnhancedMode:          "fake-ip",
		FakeIPRange:           proxySec.GetOr("fake_ip_range", ""),
		FakeIPFilterMode:      "rule",
		FakeIPTTL:             proxySec.GetIntOr("fake_ip_ttl", defaults.FakeIPTTL),
		FakeIPFilter:          buildFakeIPFilter(customRealIPRules, directFakeIPRules, groupFakeIPRules, proxyFakeIPRules),
	}
	if directNS := proxySec.GetList("direct_nameserver"); len(directNS) > 0 {
		dns.DirectNameserver = directNS
		dns.DirectNameserverFollowPolicy = true
	}
	if ipv6Enabled {
		dns.FakeIPRange6 = proxySec.GetOr("fake_ip_range6", "")
	}
	return dns
}

func buildSniffer(proxySec *uci.Section) Sniffer {
	return Sniffer{
		Enable:              proxySec.GetBoolOr("sniffer_enable", false),
		ParsePureIP:         proxySec.GetBoolOr("sniffer_parse_pure_ip", false),
		OverrideDestination: proxySec.GetBoolOr("sniffer_override_destination", false),
		Sniff: SniffProtocols{
			HTTP: StringPorts{
				Ports: []string{
					strconv.Itoa(defaults.HTTPPort),
					fmt.Sprintf("%d-%d", defaults.SecondaryHTTPPortStart, defaults.SecondaryHTTPPortEnd),
				},
			},
			TLS: IntPorts{
				Ports: []int{defaults.TLSPort, defaults.SecondaryTLSPort},
			},
			QUIC: IntPorts{
				Ports: []int{defaults.TLSPort, defaults.SecondaryTLSPort},
			},
		},
		SkipDomain:     nonNilSlice(proxySec.GetList("sniffer_exclude_domain")),
		ForceDomain:    nonNilSlice(proxySec.GetList("sniffer_force_domain")),
		SkipSrcAddress: nonNilSlice(proxySec.GetList("sniffer_skip_src_address")),
		SkipDstAddress: nonNilSlice(proxySec.GetList("sniffer_skip_dst_address")),
	}
}

func fillDefaultOptions(opts Options) Options {
	def := DefaultOptions()
	opts.ControllerBindAddr = cmp.Or(opts.ControllerBindAddr, def.ControllerBindAddr)
	opts.ControllerUnixSocketPath = cmp.Or(opts.ControllerUnixSocketPath, def.ControllerUnixSocketPath)
	opts.DashboardPath = cmp.Or(opts.DashboardPath, def.DashboardPath)
	opts.RulesetsFile = cmp.Or(opts.RulesetsFile, def.RulesetsFile)
	opts.UserRulesetsFile = cmp.Or(opts.UserRulesetsFile, def.UserRulesetsFile)
	opts.BlockRulesetsFile = cmp.Or(opts.BlockRulesetsFile, def.BlockRulesetsFile)
	opts.UserBlockRulesetsFile = cmp.Or(opts.UserBlockRulesetsFile, def.UserBlockRulesetsFile)
	opts.UserAgentsFile = cmp.Or(opts.UserAgentsFile, def.UserAgentsFile)
	opts.RulesWorkdirPath = cmp.Or(opts.RulesWorkdirPath, def.RulesWorkdirPath)
	if opts.HWIDProvider == nil {
		opts.HWIDProvider = def.HWIDProvider
	}
	return opts
}

func resolveDashboardURL(settings *uci.Section, repo string) string {
	switch repo {
	case "yacd-meta":
		return settings.GetTrimmedOr("mihomo_dashboard_yacd_meta_url", defaults.DashboardYacdMetaURL)
	case "zashboard":
		return settings.GetTrimmedOr("mihomo_dashboard_zashboard_url", defaults.DashboardZashboardURL)
	default:
		return settings.GetTrimmedOr("mihomo_dashboard_metacubexd_url", defaults.DashboardMetaCubeXDURL)
	}
}

func (st *buildState) resolveUserAgent(raw string) string {
	switch raw {
	case "__random__":
		return st.randomUA()
	case "__justclash__":
		return constants.DisplayName + "/" + constants.Version
	case "__mihomo__":
		return "Mihomo/" + st.coreVersion()
	default:
		return raw
	}
}

func (st *buildState) randomUA() string {
	var ua string
	var err error
	if pick := st.opts.RandomUAProvider; pick != nil {
		ua, err = pick()
	} else {
		// Each proxy gets a fresh draw. A missing file deserves just one warning.
		if !st.userAgentsLoaded {
			st.userAgents, err = useragent.LoadFile(st.opts.UserAgentsFile)
			st.userAgentsLoaded = true
			if err != nil {
				st.warnf("failed to load random user agent: %v", err)
			}
		}
		if len(st.userAgents) == 0 {
			return ""
		}
		ua, err = useragent.PickRandom(st.userAgents)
	}
	if err != nil {
		st.warnf("failed to pick random user agent: %v", err)
		return ""
	}
	return ua
}

func (st *buildState) hwidInfo() HWIDInfo {
	if !st.hwidLoaded {
		info, err := st.opts.HWIDProvider(st.ctx)
		if err != nil {
			st.warnf("failed to generate HWID headers: %v", err)
		} else {
			st.hwidCached = info
		}
		st.hwidLoaded = true
	}
	return st.hwidCached
}

func (st *buildState) coreVersion() string {
	if !st.coreVersionLoaded {
		if st.opts.CoreVersionProvider != nil {
			st.coreVersionCached = st.opts.CoreVersionProvider(st.ctx)
		} else {
			st.coreVersionCached = constants.NoDataString
		}
		st.coreVersionLoaded = true
	}
	return st.coreVersionCached
}

func (st *buildState) warnf(format string, args ...any) {
	st.warnings = append(st.warnings, fmt.Sprintf(format, args...))
}

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
