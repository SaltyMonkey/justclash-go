package nftables

import (
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
)

func TestPrefixPipeline(t *testing.T) {
	start := netip.IPv6Unspecified().Next().Next()
	input := []string{start.Next().String(), start.String(), "invalid", start.String()}
	want := netip.PrefixFrom(start, 127)
	merged, err := rulesets.ParseIPs(input, 6)
	if err != nil || len(merged) != 1 || merged[0] != want {
		t.Fatal("unexpected prefix merge result")
	}
	path := filepath.Join(t.TempDir(), "sample")
	content := start.String() + " # first\r\n" + start.Next().String() + " // second\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	v4, v6, err := rulesets.ReadCIDRFile(path, true)
	if err != nil || len(v4) != 0 || !slices.Equal(v6, merged) {
		t.Fatal("CIDR reader returned different prefixes")
	}
	var out bytes.Buffer
	writer := &scriptWriter{w: &out}
	writePrefixes(writer, []netip.Prefix{want, netip.PrefixFrom(start.Next(), 127)})
	if writer.err != nil || out.String() != want.String()+", "+want.String() {
		t.Fatal("prefix rendering changed masking or separators")
	}
}

func TestSanitizeSetName(t *testing.T) {
	if got := SanitizeSetName("my-list.v1/ru"); got != "my_d_listv1ru" {
		t.Fatalf("SanitizeSetName() = %q, want %q", got, "my_d_listv1ru")
	}
}

func TestParseIPsMACsPortsAndUIDs(t *testing.T) {
	v4, err := rulesets.ParseIPs([]string{"10.0.0.1", "10.0.0.0/31", "2001:db8::1", "bad-ip"}, 4)
	if err != nil {
		t.Fatalf("ParseIPs v4 failed: %v", err)
	}
	if len(v4) != 1 || v4[0].String() != "10.0.0.0/31" {
		t.Fatalf("unexpected merged v4 prefixes: %v", v4)
	}

	v6, err := rulesets.ParseIPs([]string{"10.0.0.1", "2001:db8::/64", "2001:db8::1"}, 6)
	if err != nil {
		t.Fatalf("ParseIPs v6 failed: %v", err)
	}
	if len(v6) != 1 || v6[0].String() != "2001:db8::/64" {
		t.Fatalf("unexpected merged v6 prefixes: %v", v6)
	}

	macs := ParseMACs([]string{"aa:bb:cc:dd:ee:ff", "AA:BB:CC:DD:EE:FF", "invalid", "00:11:22:33:44:55:66:77"})
	if len(macs) != 1 || macs[0].String() != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("unexpected MACs: %v", macs)
	}

	ports := ParsePorts([]string{"0", "443", "443", "65536", "8443", "abc"})
	if !slices.Equal(ports, []uint16{443, 8443}) {
		t.Fatalf("unexpected ports: %v", ports)
	}

	uids, warns := ResolveSkuidExclusions([]string{"0", "1000", "0", "nonexistent_user_jc_test"})
	if !slices.Equal(uids, []uint32{0, 1000}) || len(warns) != 1 {
		t.Fatalf("unexpected uids=%v warns=%v", uids, warns)
	}
}

func TestRenderTableAndSetScripts(t *testing.T) {
	dir := t.TempDir()
	rsPath := filepath.Join(dir, "sample.list")
	if err := os.WriteFile(rsPath, []byte("1.1.1.0/24\n2606:4700::/32\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tableName, replaceScript, warns, err := renderReplaceScript(Config{
		TableName:                   "justclash_test",
		ApplyChanges:                true,
		IPv6Enabled:                 true,
		TProxyPort:                  7893,
		FakeIPRange:                 "198.18.0.1/22",
		FakeIPRange6:                "2001:2::1/48",
		InputInterfaces:             []string{"br-lan", "wg0"},
		DNSMode:                     "HIJACK",
		QUICMode:                    "DROP",
		DoTMode:                     "DROP",
		DoTQUICMode:                 "DROP",
		DoHMode:                     "DROP",
		NTPMode:                     "DROP",
		NTPModeRouter:               "DIRECT",
		ExcludedHijackDNSPort:       5353,
		ExcludedHijackDNSInterfaces: []string{"br-lan"},
		ExcludedMACs:                []string{"aa:bb:cc:dd:ee:ff"},
		ExcludedIPs:                 []string{"192.168.1.50", "fd00::50"},
		ExcludedPorts:               []string{"6881", "51413"},
		ExcludedPortsRouter:         []string{"22"},
		ExcludedUIDs:                []string{"0"},
		ProxyRoutingMarks:           []uint32{0x10},
		ProviderRoutingMarks:        []uint32{0x20},
		DoHIPv4:                     []string{"8.8.8.8"},
		DoHIPv6:                     []string{"2001:4860:4860::8888"},
		RulesWorkdirPath:            dir,
		StaticIPs:                   []string{"93.184.216.34"},
		StaticSourceIPs:             []string{"192.168.1.100"},
		Rulesets:                    []rulesets.Ref{{Name: "sample-rs", Source: rsPath}},
	})
	if err != nil {
		t.Fatalf("renderReplaceScript failed: %v", err)
	}
	if tableName != "justclash_test" || len(warns) != 0 {
		t.Fatalf("unexpected tableName=%q warns=%v", tableName, warns)
	}
	for _, want := range []string{
		"table inet justclash_test\ndelete table inet justclash_test\ntable inet justclash_test {",
		"0.0.0.0/8",
		"224.0.0.0/3",
		`elements = { "br-lan", "wg0" }`,
		"chain dns_hijack {",
		"type nat hook prerouting priority -151; policy accept;",
		"redirect to :5353",
		"iifname != @inbound_interfaces return",
		"fib daddr type { local, broadcast, anycast, multicast } return",
		"ip daddr @fake_ips icmp type echo-request reject with icmpx type admin-prohibited comment \"Reject ping to Fake-IP\"",
		"ip6 daddr @fake_ip6s icmpv6 type echo-request reject with icmpx type admin-prohibited comment \"Reject ping to Fake-IP6\"",
		"ip daddr @fake_ips icmp type echo-request reject with icmpx type admin-prohibited comment \"Reject router ping to Fake-IP\"",
		"ip6 daddr @fake_ip6s icmpv6 type echo-request reject with icmpx type admin-prohibited comment \"Reject router ping to Fake-IP6\"",
		"ip daddr @fake_ips meta l4proto { tcp, udp } meta mark set 0x00000004 tproxy ip to 127.0.0.1:7893 accept",
		"ip6 daddr @fake_ip6s meta l4proto { tcp, udp } meta mark set 0x00000004 tproxy ip6 to [::1]:7893 accept",
		"ether saddr aa:bb:cc:dd:ee:ff return",
		"th dport { 6881, 51413 } return",
		"th dport 22 return",
		"meta skuid 0 return",
		"meta mark & 0x00000010 == 0x00000010 return",
		"meta mark & 0x00000020 == 0x00000020 return",
		"udp dport { 443, 8443 } reject with icmpx type port-unreachable",
		"udp dport { 853, 784, 8853 } reject with icmpx type port-unreachable",
		"tcp dport 853 reject with tcp reset",
		"ip daddr @doh_ips th dport 443 reject with icmpx type admin-prohibited",
		"ip6 daddr @doh_ip6s th dport 443 reject with icmpx type admin-prohibited",
		"udp dport 123 drop",
		"udp dport 123 return",
		"set ruleset_sample_d_rs {",
		"elements = { 1.1.1.0/24 }",
		"set ruleset6_sample_d_rs {",
		"elements = { 2606:4700::/32 }",
	} {
		if !strings.Contains(replaceScript, want) {
			t.Errorf("rendered script missing %q:\n%s", want, replaceScript)
		}
	}

	if _, _, err := RenderTable(Config{
		TableName:       "bad;name",
		ApplyChanges:    true,
		TProxyPort:      7893,
		FakeIPRange:     "198.18.0.1/22",
		InputInterfaces: []string{"br-lan"},
	}); err == nil {
		t.Fatal("expected error for invalid table name")
	}
	if _, _, err := RenderTable(Config{
		ApplyChanges:    true,
		TProxyPort:      7893,
		FakeIPRange:     "198.18.0.1/22",
		InputInterfaces: []string{`br"lan`},
	}); err == nil {
		t.Fatal("expected error for invalid interface name")
	}

	// Forwarded IPv6 reject chain is rendered only when IPv6Enabled is false and RejectForwardedIPv6 is true.
	fwdScript, _, err := RenderTable(Config{
		TableName:           "justclash_v6reject",
		ApplyChanges:        true,
		IPv6Enabled:         false,
		RejectForwardedIPv6: true,
		DNSMode:             "DROP",
		TProxyPort:          7893,
		FakeIPRange:         "198.18.0.1/22",
		InputInterfaces:     []string{"br-lan"},
		ExcludedMACs:        []string{"aa:bb:cc:dd:ee:ff"},
		ExcludedIPs:         []string{"fd00::50"},
	})
	if err != nil {
		t.Fatalf("RenderTable(RejectForwardedIPv6) failed: %v", err)
	}
	for _, want := range []string{
		"th dport 53 reject with icmpx type admin-prohibited",
		"set private_ip6s {",
		"chain forward_ipv6_reject {",
		"type filter hook forward priority filter; policy accept;",
		"meta nfproto != ipv6 return",
		`iifname != "br-lan" return`,
		"ip6 daddr @private_ip6s return",
		"ether saddr aa:bb:cc:dd:ee:ff return",
		"ip6 saddr { fd00::50/128 } return",
		"reject with icmpv6 type admin-prohibited",
	} {
		if !strings.Contains(fwdScript, want) {
			t.Errorf("forward_ipv6_reject script missing %q:\n%s", want, fwdScript)
		}
	}
	if strings.Contains(replaceScript, "chain forward_ipv6_reject {") {
		t.Errorf("forward_ipv6_reject must not be emitted when IPv6Enabled is true")
	}
	if strings.Contains(fwdScript, "icmpv6 type echo-request") {
		t.Errorf("Fake-IP6 ICMP reject must not be emitted when IPv6Enabled is false")
	}

	setScript := renderSetReplaceScript("justclash_test", setUpdate{name: "ruleset_empty"})
	if setScript != "flush set inet justclash_test ruleset_empty\n" {
		t.Fatalf("unexpected empty set script: %q", setScript)
	}
}

func TestStreamedRulesetsKeepValidAndWarnOnCorrupt(t *testing.T) {
	dir := t.TempDir()
	goodPath := filepath.Join(dir, "good.list")
	badPath := filepath.Join(dir, "bad.list")
	if err := os.WriteFile(goodPath, []byte("2.2.2.0/24\n2606:4700::/32\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badPath, []byte(strings.Repeat("a", policy.MaxCIDRScanTokenBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}

	_, script, warns, err := renderReplaceScript(Config{
		TableName:        "justclash_stream_test",
		ApplyChanges:     true,
		IPv6Enabled:      false,
		TProxyPort:       7893,
		FakeIPRange:      "198.18.0.1/22",
		InputInterfaces:  []string{"br-lan"},
		RulesWorkdirPath: dir,
		Rulesets: []rulesets.Ref{
			{Name: "bad", Source: badPath},
			{Name: "good", Source: goodPath},
			{Name: "missing", Source: filepath.Join(dir, "missing.list")},
		},
	})
	if err != nil {
		t.Fatalf("renderReplaceScript failed: %v", err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "failed to preload bad") {
		t.Fatalf("unexpected warnings: %v", warns)
	}
	for _, want := range []string{
		"set ruleset_bad {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t}",
		"set ruleset_good {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t\telements = { 2.2.2.0/24 }\n\t}",
		"set ruleset_missing {\n\t\ttype ipv4_addr\n\t\tflags interval\n\t}",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "ruleset6_") {
		t.Errorf("expected no IPv6 ruleset sets when IPv6Enabled is false:\n%s", script)
	}
}

func TestExcludedDNSRedirectsIPv6WhenIPv6Disabled(t *testing.T) {
	script, warns, err := RenderTable(Config{
		TableName:                   "justclash_dns_excl_v6",
		ApplyChanges:                true,
		IPv6Enabled:                 false,
		RejectForwardedIPv6:         false,
		DNSMode:                     "HIJACK",
		TProxyPort:                  7893,
		FakeIPRange:                 "198.18.0.1/22",
		InputInterfaces:             []string{"br-lan"},
		ExcludedHijackDNSPort:       5053,
		ExcludedHijackDNSInterfaces: []string{"br-guest"},
		ExcludedMACs:                []string{"aa:bb:cc:dd:ee:ff"},
		ExcludedIPs:                 []string{"192.168.1.50", "fd00::50"},
	})
	if err != nil {
		t.Fatalf("RenderTable failed: %v", err)
	}
	if len(warns) != 0 {
		t.Fatalf("unexpected warnings: %v", warns)
	}

	hijackStart := strings.Index(script, "\tchain dns_hijack {")
	clientsStart := strings.Index(script, "\tchain dns_clients {")
	excludedStart := strings.Index(script, "\tchain dns_excluded {")
	if hijackStart < 0 || clientsStart <= hijackStart || excludedStart <= clientsStart {
		t.Fatalf("DNS chains missing or out of order:\n%s", script)
	}

	hijackChain := script[hijackStart:clientsStart]
	clientsChain := script[clientsStart:excludedStart]

	if strings.Contains(hijackChain, "meta nfproto ipv6 return") {
		t.Errorf("dns_hijack must not skip IPv6 before dns_excluded:\n%s", hijackChain)
	}
	if !strings.Contains(hijackChain, "iifname @dns_redirect_interfaces meta l4proto { tcp, udp } th dport 53 goto dns_excluded") {
		t.Errorf("dns_hijack missing extra interface redirect:\n%s", hijackChain)
	}

	macIdx := strings.Index(clientsChain, "ether saddr aa:bb:cc:dd:ee:ff goto dns_excluded")
	ip4Idx := strings.Index(clientsChain, "ip saddr { 192.168.1.50/32 } goto dns_excluded")
	ip6Idx := strings.Index(clientsChain, "ip6 saddr { fd00::50/128 } goto dns_excluded")
	v6RetIdx := strings.Index(clientsChain, "meta nfproto ipv6 return")
	hijackIdx := strings.Index(clientsChain, "redirect to :53 ")

	if macIdx < 0 || ip4Idx < 0 || ip6Idx < 0 || v6RetIdx < 0 || hijackIdx < 0 {
		t.Fatalf("dns_clients missing expected rules:\n%s", clientsChain)
	}
	if macIdx > v6RetIdx || ip4Idx > v6RetIdx || ip6Idx > v6RetIdx || v6RetIdx > hijackIdx {
		t.Errorf("expected excluded rules before IPv6 return and IPv6 return before HIJACK redirect:\n%s", clientsChain)
	}
	if !strings.Contains(script[excludedStart:], "redirect to :5053") {
		t.Errorf("dns_excluded missing redirect to :5053:\n%s", script[excludedStart:])
	}
}
