package routing

import (
	"net"
	"syscall"
	"testing"

	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
)

type fakeManager struct {
	loIndex int
	rules   []internalnetlink.Rule
	routes  []internalnetlink.Route
	noIPv6  bool
}

func (f *fakeManager) LinkIndexByName(name string) (int, error) {
	if name == "lo" {
		return f.loIndex, nil
	}
	return 0, syscall.ENODEV
}

func (f *fakeManager) ListRoutes(table int) ([]internalnetlink.Route, error) {
	var out []internalnetlink.Route
	for _, r := range f.routes {
		if r.Table == table {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeManager) AddRoute(r internalnetlink.Route) error {
	f.routes = append(f.routes, r)
	return nil
}

func (f *fakeManager) DelRoute(r internalnetlink.Route) error {
	out := f.routes[:0]
	for _, cur := range f.routes {
		if cur.Table == r.Table && cur.Family == r.Family && cur.LinkIndex == r.LinkIndex && cur.Type == r.Type {
			continue
		}
		out = append(out, cur)
	}
	f.routes = out
	return nil
}

func (f *fakeManager) ListRules(family int) ([]internalnetlink.Rule, error) {
	if f.noIPv6 && family == syscall.AF_INET6 {
		return nil, syscall.EAFNOSUPPORT
	}
	var out []internalnetlink.Rule
	for _, r := range f.rules {
		if r.Family == family {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeManager) AddRule(r internalnetlink.Rule) error {
	f.rules = append(f.rules, r)
	return nil
}

func (f *fakeManager) DelRule(r internalnetlink.Rule) error {
	out := f.rules[:0]
	for _, cur := range f.rules {
		sameMask := cur.Mask != nil && r.Mask != nil && *cur.Mask == *r.Mask
		if cur.Family == r.Family && cur.Table == r.Table && cur.Mark == r.Mark && sameMask && cur.Priority == r.Priority {
			continue
		}
		out = append(out, cur)
	}
	f.rules = out
	return nil
}

func (f *fakeManager) Close() {}

func uint32Ptr(v uint32) *uint32 { return &v }

func TestApplyAndRemoveIPv4AndIPv6(t *testing.T) {
	mgr := &fakeManager{
		loIndex: 1,
		rules: []internalnetlink.Rule{
			// Duplicate stale rule matching mark 4/4 -> table 100 must be removed.
			{Family: syscall.AF_INET, Priority: 150, Table: 100, Mark: 4, Mask: uint32Ptr(4)},
			// Unrelated rule must stay untouched.
			{Family: syscall.AF_INET, Priority: 200, Table: 100, Mark: 8, Mask: uint32Ptr(8)},
		},
	}

	if err := Apply(mgr, Config{IPv6Enabled: true}); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if len(mgr.rules) != 3 {
		t.Fatalf("expected 3 rules (1 unrelated + v4 + v6), got %+v", mgr.rules)
	}
	if len(mgr.routes) != 2 {
		t.Fatalf("expected 2 local default routes (v4 + v6), got %+v", mgr.routes)
	}

	// Re-applying must be idempotent and not duplicate local routes.
	if err := Apply(mgr, Config{IPv6Enabled: true}); err != nil {
		t.Fatalf("second Apply failed: %v", err)
	}
	if len(mgr.rules) != 3 || len(mgr.routes) != 2 {
		t.Fatalf("expected idempotent Apply, got rules=%d routes=%d", len(mgr.rules), len(mgr.routes))
	}

	if err := Remove(mgr, 4, 100); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if len(mgr.rules) != 1 || mgr.rules[0].Mark != 8 {
		t.Fatalf("expected only unrelated rule left, got %+v", mgr.rules)
	}
	if len(mgr.routes) != 0 {
		t.Fatalf("expected table 100 routes flushed, got %+v", mgr.routes)
	}
}

func TestCleanupAndRemoveUsePlatformDefaults(t *testing.T) {
	mgr := &fakeManager{loIndex: 1}
	if err := Apply(mgr, Config{}); err != nil {
		t.Fatal(err)
	}
	if err := Apply(mgr, Config{RoutingMark: 8, RouteTable: 200}); err != nil {
		t.Fatal(err)
	}
	if err := Cleanup(mgr, 0, 0); err != nil {
		t.Fatal(err)
	}
	if len(mgr.rules) != 1 || mgr.rules[0].Mark != 8 || len(mgr.routes) != 2 {
		t.Fatal("cleanup must remove only the default rule and keep both routes")
	}
	if err := Remove(mgr, 0, 0); err != nil {
		t.Fatal(err)
	}
	if len(mgr.rules) != 1 || mgr.rules[0].Mark != 8 || len(mgr.routes) != 1 || mgr.routes[0].Table != 200 {
		t.Fatal("removing default routes must preserve the custom table and rule")
	}
}

func TestApplySkipsIPv6WhenUnsupported(t *testing.T) {
	mgr := &fakeManager{
		loIndex: 1,
		noIPv6:  true,
		routes: []internalnetlink.Route{
			{
				Family:    syscall.AF_INET,
				Type:      syscall.RTN_LOCAL,
				Dst:       &net.IPNet{IP: net.IPv4zero.To4(), Mask: net.CIDRMask(0, 32)},
				LinkIndex: 1,
				Table:     100,
			},
		},
	}
	if err := Apply(mgr, Config{IPv6Enabled: false}); err != nil {
		t.Fatalf("Apply without IPv6 failed: %v", err)
	}
	if len(mgr.rules) != 1 || mgr.rules[0].Family != syscall.AF_INET {
		t.Fatalf("expected single IPv4 rule, got %+v", mgr.rules)
	}
	if len(mgr.routes) != 1 {
		t.Fatalf("expected existing local default route reused, got %+v", mgr.routes)
	}
}
