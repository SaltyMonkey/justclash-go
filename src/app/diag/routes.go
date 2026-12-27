package diag

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"syscall"

	"github.com/SaltyMonkey/justclash-go/src/app/network/routing"
	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
)

// InspectRoutes returns a human-readable snapshot of JustClash fwmark policy rules
// and routes in routeTable.
func InspectRoutes(mgr internalnetlink.Manager, routeTable int, routingMark uint32) (string, error) {
	if mgr == nil {
		return "", errors.New("netlink manager is nil")
	}
	cfg := routing.Config{RouteTable: routeTable, RoutingMark: routingMark}.WithDefaults()
	routeTable, routingMark = cfg.RouteTable, cfg.RoutingMark

	var rules []internalnetlink.Rule
	var notes []string
	for _, family := range []int{syscall.AF_INET, syscall.AF_INET6} {
		list, err := mgr.ListRules(family)
		if err != nil {
			if family == syscall.AF_INET6 && errors.Is(err, syscall.EAFNOSUPPORT) {
				notes = append(notes, "ipv6 policy routing unsupported by kernel")
				continue
			}
			return "", fmt.Errorf("list %s policy rules: %w", familyLabel(family), err)
		}
		for _, r := range list {
			if r.Table != routeTable && r.Mark != routingMark {
				continue
			}
			r.Family = family
			rules = append(rules, r)
		}
	}
	slices.SortFunc(rules, func(a, b internalnetlink.Rule) int {
		if a.Family != b.Family {
			return a.Family - b.Family
		}
		return a.Priority - b.Priority
	})

	allRoutes, err := mgr.ListRoutes(routeTable)
	if err != nil && !errors.Is(err, syscall.EAFNOSUPPORT) {
		return "", fmt.Errorf("list routes in table %d: %w", routeTable, err)
	}
	var routes []internalnetlink.Route
	for _, r := range allRoutes {
		if r.Table == routeTable {
			routes = append(routes, r)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Policy routing (table %d, fwmark 0x%x):\n", routeTable, routingMark)
	for _, note := range notes {
		fmt.Fprintf(&b, "Note: %s\n", note)
	}

	fmt.Fprintf(&b, "\nRules (%d):\n", len(rules))
	if len(rules) == 0 {
		b.WriteString("  (none)\n")
	}
	for _, r := range rules {
		markStr := fmt.Sprintf("0x%x", r.Mark)
		if r.Mask != nil {
			markStr = fmt.Sprintf("0x%x/0x%x", r.Mark, *r.Mask)
		}
		fmt.Fprintf(&b, "  %s  priority=%d  fwmark=%s  table=%d\n", familyLabel(r.Family), r.Priority, markStr, r.Table)
	}

	fmt.Fprintf(&b, "\nRoutes in table %d (%d):\n", routeTable, len(routes))
	if len(routes) == 0 {
		b.WriteString("  (none)\n")
	}
	for _, r := range routes {
		dst := "default"
		if r.Dst != nil {
			dst = r.Dst.String()
		}
		dev := ifaceLabel(r.LinkIndex)
		line := fmt.Sprintf("  %s  %s  %s  dev %s", familyLabel(r.Family), routeTypeLabel(r.Type), dst, dev)
		if len(r.Gw) > 0 {
			line += "  via " + r.Gw.String()
		}
		b.WriteString(line + "\n")
	}

	return b.String(), nil
}

func familyLabel(family int) string {
	switch family {
	case syscall.AF_INET6:
		return "ipv6"
	default:
		return "ipv4"
	}
}

func routeTypeLabel(t int) string {
	switch t {
	case syscall.RTN_LOCAL:
		return "local"
	case syscall.RTN_UNICAST:
		return "unicast"
	case syscall.RTN_BLACKHOLE:
		return "blackhole"
	case syscall.RTN_UNREACHABLE:
		return "unreachable"
	case syscall.RTN_PROHIBIT:
		return "prohibit"
	default:
		return fmt.Sprintf("type=%d", t)
	}
}

func ifaceLabel(idx int) string {
	if idx <= 0 {
		return "-"
	}
	if iface, err := net.InterfaceByIndex(idx); err == nil && iface.Name != "" {
		return iface.Name
	}
	return fmt.Sprintf("#%d", idx)
}
