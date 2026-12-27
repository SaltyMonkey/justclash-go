package openwrt

import (
	"net/netip"
	"slices"
	"testing"

	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestBuildSpecLayerHashesAndStaticLists(t *testing.T) {
	cfg := &uci.Config{Sections: []uci.Section{
		{Name: "settings", Options: map[string]string{"nft_apply_changes": "0"}},
		{Name: "proxy"},
	}}
	in := SpecInput{
		Config: cfg, Settings: &cfg.Sections[0], Proxy: &cfg.Sections[1],
		TProxyPort: 1234, DNSListenPort: 5353,
		Rulesets: []workdir.IPCIDRRuleset{{Name: "second"}, {Name: "first"}},
	}
	_, base, err := BuildSpec(in)
	if err != nil {
		t.Fatal(err)
	}
	if base.CoreProcess != "" || base.Routing == "" || base.Firewall == "" || base.DNS == "" {
		t.Fatal("expected exactly the three network hashes")
	}

	in.StaticIPs = []string{netip.IPv4Unspecified().Next().String()}
	in.StaticSourceIPs = []string{netip.IPv6Unspecified().Next().String()}
	slices.Reverse(in.Rulesets)
	spec, updated, err := BuildSpec(in)
	if err != nil {
		t.Fatal(err)
	}
	if updated != base {
		t.Fatal("static lists or ruleset order changed a layer hash")
	}
	dst, src := spec.StaticLists()
	if !slices.Equal(dst, in.StaticIPs) || !slices.Equal(src, in.StaticSourceIPs) {
		t.Fatal("static lists for state persistence differ from input")
	}

	in.Rulesets[0].Name = "replacement"
	_, renamed, err := BuildSpec(in)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Firewall == base.Firewall || renamed.DNS != base.DNS || renamed.Routing != base.Routing {
		t.Fatal("a ruleset rename should change only the firewall hash")
	}
}

func TestCollectRoutingMarks(t *testing.T) {
	cfg, err := uci.ParseString(`
config proxies
    option enabled '1'
    option name 'u1'
    option mode 'uri'
    option routing_mark '0x100'

config proxies
    option enabled '1'
    option name 'o1'
    option mode 'object'
    option proxy_link_object '{"type":"direct","routing-mark":512}'

config proxy_provider
    option enabled '1'
    option name 'p1'
    option override_routing_mark '0x400'
`)
	if err != nil {
		t.Fatal(err)
	}
	proxyMarks := collectRoutingMarks(cfg, "proxies", "routing_mark")
	if !slices.Equal(proxyMarks, []uint32{256, 512}) {
		t.Fatalf("unexpected proxy marks: %v", proxyMarks)
	}
	providerMarks := collectRoutingMarks(cfg, "proxy_provider", "override_routing_mark")
	if !slices.Equal(providerMarks, []uint32{1024}) {
		t.Fatalf("unexpected provider marks: %v", providerMarks)
	}

}
