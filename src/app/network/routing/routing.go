package routing

import (
	"errors"
	"fmt"
	"net"
	"syscall"

	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
)

// Config controls policy routing rules and local tproxy routes installed by JustClash.
type Config struct {
	RoutingMark uint32
	RouteTable  int
	Priority    int
	IPv6Enabled bool
}

// Cleanup removes all IPv4 and IPv6 fwmark policy-routing rules matching mark/mark -> routeTable.
func Cleanup(mgr internalnetlink.Manager, routingMark uint32, routeTable int) error {
	if mgr == nil {
		return errors.New("netlink manager is nil")
	}
	cfg := Config{RoutingMark: routingMark, RouteTable: routeTable}.WithDefaults()
	return cleanupRules(mgr, cfg)
}

func cleanupRules(mgr internalnetlink.Manager, cfg Config) error {
	for _, family := range []int{syscall.AF_INET, syscall.AF_INET6} {
		rules, err := mgr.ListRules(family)
		if err != nil {
			if family == syscall.AF_INET6 && errors.Is(err, syscall.EAFNOSUPPORT) {
				continue
			}
			return err
		}
		for _, r := range rules {
			if r.Table != cfg.RouteTable || r.Mark != cfg.RoutingMark || r.Mask == nil || *r.Mask != cfg.RoutingMark {
				continue
			}
			r.Family = family
			if err := mgr.DelRule(r); err != nil && !isNotFoundErr(err) {
				return err
			}
		}
	}
	return nil
}

// Apply resets JustClash fwmark rules and installs IPv4 (and optionally IPv6) policy rules
// and local loopback routes for TProxy delivery.
func Apply(mgr internalnetlink.Manager, cfg Config) error {
	if mgr == nil {
		return errors.New("netlink manager is nil")
	}
	cfg = cfg.WithDefaults()

	loIndex, err := mgr.LinkIndexByName("lo")
	if err != nil {
		return fmt.Errorf("resolve loopback interface: %w", err)
	}
	if err := cleanupRules(mgr, cfg); err != nil {
		return err
	}

	mask := cfg.RoutingMark
	v4Rule := internalnetlink.Rule{
		Family:   syscall.AF_INET,
		Priority: cfg.Priority,
		Table:    cfg.RouteTable,
		Mark:     cfg.RoutingMark,
		Mask:     &mask,
	}
	if err := mgr.AddRule(v4Rule); err != nil {
		return err
	}

	routes, err := mgr.ListRoutes(cfg.RouteTable)
	if err != nil {
		return err
	}
	if !hasLocalDefaultRoute(routes, loIndex, cfg.RouteTable, false) {
		v4Route := internalnetlink.Route{
			Family:    syscall.AF_INET,
			Type:      syscall.RTN_LOCAL,
			Dst:       defaultIPv4Net(),
			LinkIndex: loIndex,
			Table:     cfg.RouteTable,
		}
		if err := mgr.AddRoute(v4Route); err != nil && !errors.Is(err, syscall.EEXIST) {
			return err
		}
	}

	if cfg.IPv6Enabled {
		v6Mask := cfg.RoutingMark
		v6Rule := internalnetlink.Rule{
			Family:   syscall.AF_INET6,
			Priority: cfg.Priority,
			Table:    cfg.RouteTable,
			Mark:     cfg.RoutingMark,
			Mask:     &v6Mask,
		}
		if err := mgr.AddRule(v6Rule); err != nil {
			return err
		}
		if !hasLocalDefaultRoute(routes, loIndex, cfg.RouteTable, true) {
			v6Route := internalnetlink.Route{
				Family:    syscall.AF_INET6,
				Type:      syscall.RTN_LOCAL,
				Dst:       defaultIPv6Net(),
				LinkIndex: loIndex,
				Table:     cfg.RouteTable,
			}
			if err := mgr.AddRoute(v6Route); err != nil && !errors.Is(err, syscall.EEXIST) {
				return err
			}
		}
	}
	return nil
}

// Remove deletes matching fwmark policy rules and flushes all routes in routeTable.
func Remove(mgr internalnetlink.Manager, routingMark uint32, routeTable int) error {
	if mgr == nil {
		return errors.New("netlink manager is nil")
	}
	cfg := Config{RoutingMark: routingMark, RouteTable: routeTable}.WithDefaults()

	if err := cleanupRules(mgr, cfg); err != nil {
		return err
	}
	routes, err := mgr.ListRoutes(cfg.RouteTable)
	if err != nil {
		if errors.Is(err, syscall.EAFNOSUPPORT) {
			return nil
		}
		return err
	}
	for _, r := range routes {
		if r.Table != cfg.RouteTable {
			continue
		}
		if err := mgr.DelRoute(r); err != nil && !isNotFoundErr(err) {
			return err
		}
	}
	return nil
}

func hasLocalDefaultRoute(routes []internalnetlink.Route, loIndex, table int, ipv6 bool) bool {
	for _, r := range routes {
		if r.Table != table || r.LinkIndex != loIndex || r.Type != syscall.RTN_LOCAL {
			continue
		}
		if ipv6 {
			if r.Family == syscall.AF_INET6 && isDefaultNet(r.Dst, true) {
				return true
			}
			continue
		}
		if (r.Family == 0 || r.Family == syscall.AF_INET) && isDefaultNet(r.Dst, false) {
			return true
		}
	}
	return false
}

func isDefaultNet(n *net.IPNet, ipv6 bool) bool {
	if n == nil {
		return true
	}
	ones, bits := n.Mask.Size()
	if ipv6 {
		return ones == 0 && bits == 128
	}
	return ones == 0 && bits == 32
}

func defaultIPv4Net() *net.IPNet {
	return &net.IPNet{
		IP:   net.IPv4zero.To4(),
		Mask: net.CIDRMask(0, 32),
	}
}

func defaultIPv6Net() *net.IPNet {
	return &net.IPNet{
		IP:   net.IPv6zero,
		Mask: net.CIDRMask(0, 128),
	}
}

func isNotFoundErr(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ESRCH)
}
