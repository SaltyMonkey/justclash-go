package generator

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/config"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestWriteConfig(t *testing.T) {
	res := &Result{Config: &Document{Rules: []string{"<sample>&"}}}
	want, err := jsonutil.MarshalCompact(res.Config)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	n, err := WriteConfig(&buf, res)
	if err != nil || n != len(want) || !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("WriteConfig differs from compact JSON, size=%d, err=%v", n, err)
	}
	if _, err := WriteConfig(&buf, &Result{}); err == nil {
		t.Fatal("expected an empty result to be rejected")
	}
}

func TestMieruGeneration(t *testing.T) {
	st := buildState{opts: Options{RandomUAProvider: func() (string, error) { return "", nil }}}
	cfg := &uci.Config{Sections: []uci.Section{
		{Type: "proxies", Options: map[string]string{
			"name": "first", "proxy_link_uri": "mierus://X:Y@Z?port=10-20&protocol=tcp&port=30&protocol=udp",
		}},
		{Type: "proxies", Options: map[string]string{
			"name": "second", "proxy_link_uri": "vmess://X@Y:443?type=xhttp",
		}},
		{Type: "proxies", Options: map[string]string{
			"name": "third", "proxy_link_uri": "direct://",
		}},
	}}
	proxies, _, _, _ := st.buildProxies(cfg)
	if len(proxies) != 2 {
		t.Fatal("expected one Mieru outbound and the following valid proxy")
	}
	m, err := jsonutil.DecodeObject(proxies[0])
	if err != nil || m["name"] != "first" || m["port-range"] != "10-20" || m["port"] != nil || m["transport"] != "TCP" {
		t.Error("unexpected Mieru outbound")
	}
	if !slices.Equal(st.warnings, []string{
		`proxy "first": mierus: multiple port/protocol pairs, using only the first pair`,
		`failed to parse proxy URI "second": vmess: unsupported transport`,
	}) {
		t.Error("expected sanitized Mieru and VMess warnings")
	}
}

func packagedOpts(t *testing.T) Options {
	t.Helper()
	etcDir := filepath.Join("..", "..", "..", "justclash", "files", "etc", "justclash")
	return Options{
		ControllerBindAddr:    "192.168.1.1",
		RulesetsFile:          filepath.Join(etcDir, "rulesets.json"),
		UserRulesetsFile:      filepath.Join(etcDir, "user.rulesets.json"),
		BlockRulesetsFile:     filepath.Join(etcDir, "block.rulesets.json"),
		UserBlockRulesetsFile: filepath.Join(etcDir, "user.block.rulesets.json"),
		UserAgentsFile:        filepath.Join(etcDir, "user_agents.json"),
		CoreVersionProvider:   func(context.Context) string { return "v1.19.10" },
		HWIDProvider: func(context.Context) (HWIDInfo, error) {
			return HWIDInfo{HWID: "hw123", DeviceOS: "OpenWrt", VersionOS: "25.12.4", DeviceModel: "x86"}, nil
		},
		RandomUAProvider: func() (string, error) {
			return "TestUA/1.0", nil
		},
	}
}

func TestGenerateFromPackagedConfig(t *testing.T) {
	cfgPath := filepath.Join("..", "..", "..", "justclash", "files", "etc", "config", "justclash")
	res, err := GenerateFromFile(context.Background(), cfgPath, packagedOpts(t))
	if err != nil {
		t.Fatalf("GenerateFromFile failed: %v", err)
	}

	raw, err := MarshalConfig(res)
	if err != nil {
		t.Fatalf("MarshalConfig failed: %v", err)
	}
	if bytes.ContainsRune(raw, '\n') {
		t.Fatalf("expected compact JSON from MarshalConfig, got newline in output")
	}
	pretty, err := MarshalConfigPretty(res)
	if err != nil {
		t.Fatalf("MarshalConfigPretty failed: %v", err)
	}
	if !bytes.ContainsRune(pretty, '\n') {
		t.Fatalf("expected indented JSON from MarshalConfigPretty")
	}
	doc, err := jsonutil.DecodeObject(raw)
	if err != nil {
		t.Fatalf("generated JSON invalid: %v", err)
	}
	if doc["external-controller"] != "192.168.1.1:9090" {
		t.Fatalf("unexpected external-controller: %v", doc["external-controller"])
	}
	if doc["external-controller-unix"] != "/tmp/justclash/mihomo.sock" {
		t.Fatalf("unexpected external-controller-unix: %v", doc["external-controller-unix"])
	}
	if doc["global-ua"] != "Mihomo/v1.19.10" {
		t.Fatalf("unexpected global-ua: %v", doc["global-ua"])
	}
	rules, ok := doc["rules"].([]any)
	if !ok || len(rules) == 0 || rules[len(rules)-1] != "MATCH,DIRECT" {
		t.Fatalf("expected rules to end with MATCH,DIRECT, got %v", rules)
	}
}

func TestGenerateFullScenario(t *testing.T) {
	const input = `
config main 'settings'
    option ipv6_enabled '1'
    option nft_quic_mode 'DROP IN CORE'

config proxy 'proxy'
    option controller_bind_interface 'br-lan'
    option api_tls '1'
    option api_password 'secret-pw'
    option use_dashboard '1'
    option dashboard_repo 'zashboard'
    option global_ua '__justclash__'
    option geodata_mode '1'
    option tproxy_port '7893'
    option dns_listen_port '7894'
    option fake_ip_range '198.18.0.1/16'
    option fake_ip_range6 '2001:2::1/48'
    list hosts 'a.example/1.1.1.1'
    list hosts 'a.example/1.0.0.1'
    list nameserver_policy '+.ads.test/https://custom.example/dns'
    list fake_ip_exclude_domains 'lan'
    list fake_ip_exclude_domains 'excluded.example'
    list direct_nameserver '1.1.1.1'

config block_rules 'block_rules'
    option enabled '1'
    list enabled_blocklist 'google-ads'
    list additional_domain_blockroute 'ads.test'
    list additional_destip_blockroute '203.0.113.0/24'

config direct_rules 'direct_rules'
    option enabled '1'
    list enabled_list 'category-ru'
    list additional_domain_direct 'local.ru'
    list additional_domain_direct 'excluded.example'
    list additional_destip_direct '198.51.100.0/24'

config inbound
    option enabled '1'
    option name 'http-in'
    option type 'http'
    option port '8081'
    list authentication 'u:p'
    option exit_rule 'group-a'

config proxy_provider
    option enabled '1'
    option name 'sub1'
    option subscription 'https://sub.example/list'
    option header_hwid 'real'
    option header_user_agent '__random__'
    option header_authorization 'Bearer tok'
    option header_age_public_key 'age1xyz'
    option override_routing_mark '0x100'
    option health_check '1'

config proxy_group
    option enabled '1'
    option name 'group-a'
    option group_type 'url-test'
    option tolerance '50'
    list providers 'sub1'
    list enabled_list 'cloudflare-ipcidr'
    list additional_srcip_route '10.0.0.10/32'
    list additional_udp_dst_port_route '443'

config proxies
    option enabled '1'
    option name 'node1'
    option mode 'uri'
    option proxy_link_uri 'vless://11111111-1111-1111-1111-111111111111@vpn.example:443?security=reality&pbk=PUBKEY&sni=cdn.example'
    option use_proxy_for_list_update '1'
    list enabled_list 'telegram-ipcidr'
    list additional_destip_route '192.0.2.0/24'

config proxies
    option enabled '1'
    option name 'obj-node'
    option mode 'object'
    option proxy_link_object '{"type":"direct","big_id":9007199254740993}'
`

	cfg, err := uci.ParseString(input)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Generate(context.Background(), cfg, packagedOpts(t))
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	doc := res.Config

	// Verify TLS + dashboard + geodata.
	if doc.ExternalControllerTLS != "192.168.1.1:9090" || doc.TLS == nil {
		t.Fatalf("unexpected TLS config: endpoint=%q tls=%+v", doc.ExternalControllerTLS, doc.TLS)
	}
	if !doc.GeodataMode || doc.GeoAutoUpdate == nil || doc.GeoXURL == nil {
		t.Fatal("expected geodata fields to be populated")
	}

	// Verify listeners (tproxy-v4, tproxy-v6, http-in without udp).
	if len(doc.Listeners) != 3 || doc.Listeners[2].UDP {
		t.Fatalf("unexpected listeners: %+v", doc.Listeners)
	}

	// Verify DNS policy precedence (block policy before custom) and direct-nameserver.
	if doc.DNS.FakeIPRange6 != "2001:2::1/48" || !doc.DNS.DirectNameserverFollowPolicy {
		t.Fatalf("unexpected DNS config: %+v", doc.DNS)
	}
	if !slices.Equal(doc.DNS.NameserverPolicy["rule-set:google-ads"], StringOrList{"rcode://success"}) ||
		!slices.Equal(doc.DNS.NameserverPolicy["+.ads.test"], StringOrList{"rcode://success"}) {
		t.Fatalf("unexpected block nameserver-policy: %#v", doc.DNS.NameserverPolicy)
	}
	if !slices.Equal(doc.Hosts["a.example"], StringOrList{"1.1.1.1", "1.0.0.1"}) {
		t.Fatalf("unexpected hosts: %#v", doc.Hosts)
	}

	// Verify fake-ip-filter excludes 'excluded.example' from fake-ip and ends with MATCH,real-ip.
	filter := doc.DNS.FakeIPFilter
	if !slices.Contains(filter, "DOMAIN-SUFFIX,excluded.example,real-ip") ||
		slices.Contains(filter, "DOMAIN-SUFFIX,excluded.example,fake-ip") ||
		filter[len(filter)-1] != "MATCH,real-ip" {
		t.Fatalf("unexpected fake-ip-filter: %v", filter)
	}

	// Verify rule ordering: QUIC drop -> IN-NAME -> ... -> MATCH,DIRECT.
	if doc.Rules[0] != "AND,((NETWORK,udp),(DST-PORT,443)),REJECT-DROP" {
		t.Fatalf("expected QUIC drop first, got %q", doc.Rules[0])
	}
	if doc.Rules[2] != "IN-NAME,http-in,group-a" {
		t.Fatalf("expected IN-NAME rule after QUIC drops, got %q", doc.Rules[2])
	}
	if !slices.Contains(doc.Rules, "RULE-SET,cloudflare-ipcidr,group-a,no-resolve") {
		t.Fatalf("expected ipcidr ruleset with no-resolve: %v", doc.Rules)
	}
	if !slices.Contains(doc.Rules, "RULE-SET,telegram-ipcidr,node1,no-resolve") {
		t.Fatalf("expected non-resolve ipcidr ruleset with no-resolve: %v", doc.Rules)
	}

	// Verify provider headers, health-check, and group tolerance.
	sub1 := doc.ProxyProviders["sub1"]
	if sub1.Header["x-hwid"][0] != "hw123" || sub1.Header["User-Agent"][0] != "TestUA/1.0" || sub1.Header["Authorization"][0] != "Bearer tok" {
		t.Fatalf("unexpected provider headers: %#v", sub1.Header)
	}
	if sub1.HealthCheck == nil || !sub1.HealthCheck.Enable {
		t.Fatalf("expected health-check enabled: %+v", sub1.HealthCheck)
	}
	if doc.ProxyGroups[0].Tolerance == nil || *doc.ProxyGroups[0].Tolerance != 50 {
		t.Fatalf("unexpected group tolerance: %+v", doc.ProxyGroups[0])
	}

	// Verify sidecar caches.
	if !slices.Equal(res.ActiveStaticSourceIPs, []string{"10.0.0.10/32"}) {
		t.Fatalf("unexpected ActiveStaticSourceIPs: %v", res.ActiveStaticSourceIPs)
	}
	if !slices.Equal(res.ActiveStaticIPs, []string{"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24"}) {
		t.Fatalf("unexpected ActiveStaticIPs: %v", res.ActiveStaticIPs)
	}
	if len(res.ActiveIPCIDRRulesets) != 2 || res.ActiveIPCIDRRulesets[0].Name != "cloudflare-ipcidr" || res.ActiveIPCIDRRulesets[1].Name != "telegram-ipcidr" {
		t.Fatalf("unexpected ActiveIPCIDRRulesets: %+v", res.ActiveIPCIDRRulesets)
	}

	// Verify object proxy got name injected and kept exact large integer precision.
	if len(doc.Proxies) != 2 {
		t.Fatalf("unexpected proxies count: %d", len(doc.Proxies))
	}
	if !bytes.Contains(doc.Proxies[1], []byte(`"name":"obj-node"`)) ||
		!bytes.Contains(doc.Proxies[1], []byte(`"big_id":9007199254740993`)) {
		t.Fatalf("unexpected object proxy JSON: %s", doc.Proxies[1])
	}
	// Verify StringOrList marshals single value as string and multiple values as array.
	compact, err := MarshalConfig(res)
	if err != nil {
		t.Fatalf("MarshalConfig failed: %v", err)
	}
	if !bytes.Contains(compact, []byte(`"+.ads.test":"rcode://success"`)) {
		t.Fatalf("expected single StringOrList value serialized as string")
	}
	if !bytes.Contains(compact, []byte(`"a.example":["1.1.1.1","1.0.0.1"]`)) {
		t.Fatalf("expected multi StringOrList value serialized as array")
	}
	tg := doc.RuleProviders["telegram-ipcidr"]
	if tg.Path != "/tmp/justclash/rules/telegram-ipcidr.list" || tg.Proxy != "node1" {
		t.Fatalf("unexpected telegram-ipcidr provider: %+v", tg)
	}
}

func TestBuildRulesetBundleOrderAndScheme(t *testing.T) {
	st := &buildState{
		opts:           Options{RulesWorkdirPath: "/tmp/rules"},
		ipcidrRulesets: make(map[IPCIDRRulesetRef]struct{}),
	}
	catalog := []config.RulesetEntry{
		{ID: "first-in-catalog", Type: "ipcidr", Format: "text", URL: "https://example.com/first.list"},
		{ID: "second-in-catalog", Type: "ipcidr", Format: "text", URL: "HTTPS://example.com/second.list"},
		{ID: "dup-id", Type: "domain", Format: "mrs", URL: "http://example.com/keep.mrs"},
		{ID: "dup-id", Type: "domain", Format: "mrs", URL: "http://example.com/skip.mrs"},
	}
	indexed := st.indexRulesetCatalog(catalog)
	if len(st.warnings) != 1 || !strings.Contains(st.warnings[0], "dup-id") {
		t.Fatalf("expected single duplicate catalog warning, got %v", st.warnings)
	}
	if indexed["dup-id"].URL != "http://example.com/keep.mrs" {
		t.Fatalf("expected first duplicate entry to win, got %+v", indexed["dup-id"])
	}

	bundle := st.buildRulesetBundle(
		indexed,
		[]string{"second-in-catalog", "first-in-catalog", "unknown-id", "second-in-catalog"},
		"group-a",
		"DIRECT",
		3600,
		1024,
		"all",
	)
	wantRules := []string{
		"RULE-SET,second-in-catalog,group-a,no-resolve",
		"RULE-SET,first-in-catalog,group-a,no-resolve",
	}
	if !slices.Equal(bundle.ipRules, wantRules) {
		t.Fatalf("expected rules in enabledList order with no-resolve, got %v", bundle.ipRules)
	}
	if rp := bundle.ruleProviders["second-in-catalog"]; rp.Type != "http" {
		t.Fatalf("expected case-insensitive HTTPS scheme to create http provider, got %+v", rp)
	}
	wantWarnings := []string{
		"skip duplicated ruleset: dup-id",
		"skip unknown ruleset: unknown-id",
		"skip duplicated ruleset: second-in-catalog",
	}
	if !slices.Equal(st.warnings, wantWarnings) {
		t.Fatalf("unexpected warnings: got %v, want %v", st.warnings, wantWarnings)
	}
}
