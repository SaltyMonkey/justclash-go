package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestAppendUniqueTrimmed(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		current, values, want []string
	}{
		{"empty", nil, []string{" ", ""}, nil},
		{"new", nil, []string{" B ", "A", "B", "", " A ", "C,D"}, []string{"B", "A", "C,D"}},
		{"single", []string{"B"}, []string{" A "}, []string{"B", "A"}},
		{"duplicate", []string{"B"}, []string{" B "}, []string{"B"}},
		{"blank", []string{"B"}, []string{" "}, []string{"B"}},
		{"existing", []string{" B ", "A", "A"}, []string{" A ", "C", "B", " C "}, []string{" B ", "A", "A", "C", "B"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := appendUniqueTrimmed(tc.current, tc.values)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestApplyListDelta(t *testing.T) {
	original := []string{"B", "A", "untouched"}
	sec := uci.Section{Lists: map[string][]string{"items": original[:2]}}
	applyListDelta(&sec, "items", []string{" C ", "B", "", "D", "C"}, false)
	if got := sec.GetList("items"); !slices.Equal(got, []string{"B", "A", "C", "D"}) {
		t.Fatalf("after add: %q", got)
	}
	if original[2] != "untouched" {
		t.Fatal("addition overwrote the original backing array")
	}
	applyListDelta(&sec, "items", []string{" A ", "D", "A"}, true)
	if got := sec.GetList("items"); !slices.Equal(got, []string{"B", "C"}) {
		t.Fatalf("after removal: %q", got)
	}
}

func BenchmarkApplyListDelta(b *testing.B) {
	items := make([]string, 5001)
	for i := range items {
		items[i] = fmt.Sprintf("item%04d", i)
	}
	for _, n := range []int{100, 1000, 5000} {
		b.Run(fmt.Sprintf("Add%d", n), func(b *testing.B) {
			benchmarkListAddition(b, nil, items[:n])
		})
	}
	b.Run("AddOneTo5000", func(b *testing.B) {
		benchmarkListAddition(b, items[:5000], items[5000:])
	})
}

func benchmarkListAddition(b *testing.B, current, delta []string) {
	sec := uci.Section{Lists: make(map[string][]string)}
	b.ReportAllocs()
	for b.Loop() {
		sec.Lists["items"] = current
		applyListDelta(&sec, "items", delta, false)
	}
}

func TestUpdateAndListRoutes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	content := `
config main 'settings'
    option ipv6_enabled '0'

config proxy 'proxy'
    option tproxy_port '7893'
    option dns_listen_port '7894'

config proxies
    option name 'eu1'
    option enabled '1'
    option mode 'uri'
    option proxy_link_uri 'direct://'

config proxy_group
    option name 'streaming'
    option enabled '1'
    option group_type 'select'
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	// Add rules to group (with duplicate value to verify deduplication).
	if err := UpdateRoutes(path, RouteGroup, "streaming", RouteRuleSet{
		Domains:  []string{"example.com", "example.com", "video.example"},
		Rulesets: []string{"my-sites"},
		DestIPs:  []string{"1.2.3.0/24"},
		SrcIPs:   []string{"192.168.1.10/32"},
		TCPPorts: []string{"443"},
		UDPPorts: []string{"10000-20000"},
		Geosites: []string{"youtube"},
		GeoIPs:   []string{"us"},
	}, false); err != nil {
		t.Fatalf("UpdateRoutes add group failed: %v", err)
	}

	got, err := ListRoutes(path, RouteGroup, "streaming")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Domains, []string{"example.com", "video.example"}) ||
		!slices.Equal(got.Rulesets, []string{"my-sites"}) ||
		!slices.Equal(got.DestIPs, []string{"1.2.3.0/24"}) ||
		!slices.Equal(got.SrcIPs, []string{"192.168.1.10/32"}) ||
		!slices.Equal(got.TCPPorts, []string{"443"}) ||
		!slices.Equal(got.UDPPorts, []string{"10000-20000"}) ||
		!slices.Equal(got.Geosites, []string{"youtube"}) ||
		!slices.Equal(got.GeoIPs, []string{"us"}) {
		t.Fatalf("unexpected group routes: %+v", got)
	}

	// Remove one domain and verify others remain.
	if err := UpdateRoutes(path, RouteGroup, "streaming", RouteRuleSet{
		Domains: []string{"example.com"},
	}, true); err != nil {
		t.Fatalf("UpdateRoutes remove group domain failed: %v", err)
	}
	got, err = ListRoutes(path, RouteGroup, "streaming")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Domains, []string{"video.example"}) {
		t.Fatalf("domains after remove = %v, want [video.example]", got.Domains)
	}

	// Add rules to missing direct_rules and block_rules singletons (should auto-create enabled='1').
	if err := UpdateRoutes(path, RouteDirect, "", RouteRuleSet{
		Domains:  []string{"direct.example"},
		Rulesets: []string{"ru-direct"},
	}, false); err != nil {
		t.Fatalf("UpdateRoutes direct failed: %v", err)
	}
	if err := UpdateRoutes(path, RouteBlock, "", RouteRuleSet{
		Domains:  []string{"ads.example"},
		Rulesets: []string{"ads-list"},
		DestIPs:  []string{"203.0.113.0/24"},
	}, false); err != nil {
		t.Fatalf("UpdateRoutes block failed: %v", err)
	}

	cfg, err := uci.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sec, ok := cfg.Section("direct_rules"); !ok || sec.GetOr("enabled", "") != "1" {
		t.Fatalf("expected direct_rules singleton with enabled=1, got %+v (ok=%v)", sec, ok)
	}
	if sec, ok := cfg.Section("block_rules"); !ok || sec.GetOr("enabled", "") != "1" {
		t.Fatalf("expected block_rules singleton with enabled=1, got %+v (ok=%v)", sec, ok)
	}

	blockRoutes, err := ListRoutes(path, RouteBlock, "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(blockRoutes.Rulesets, []string{"ads-list"}) || !slices.Equal(blockRoutes.DestIPs, []string{"203.0.113.0/24"}) {
		t.Fatalf("unexpected block routes: %+v", blockRoutes)
	}

	// Reject unsupported flags on singleton targets, missing --name, and invalid CIDR without modifying file.
	beforeRaw, _ := os.ReadFile(path)
	for _, tc := range []struct {
		target RouteTarget
		name   string
		rules  RouteRuleSet
	}{
		{RouteDirect, "", RouteRuleSet{SrcIPs: []string{"192.168.1.1/32"}}},
		{RouteBlock, "", RouteRuleSet{TCPPorts: []string{"443"}}},
		{RouteBlock, "unexpected", RouteRuleSet{Domains: []string{"x.com"}}},
		{RouteProxy, "", RouteRuleSet{Domains: []string{"x.com"}}},
		{RouteProxy, "eu1", RouteRuleSet{DestIPs: []string{"not-a-cidr"}}},
		{RouteProxy, "eu1", RouteRuleSet{}},
	} {
		if err := UpdateRoutes(path, tc.target, tc.name, tc.rules, false); err == nil {
			t.Fatalf("expected error for target=%s name=%q rules=%+v", tc.target, tc.name, tc.rules)
		}
	}
	afterRaw, _ := os.ReadFile(path)
	if string(afterRaw) != string(beforeRaw) {
		t.Fatal("config file changed after rejected UpdateRoutes calls")
	}
}
