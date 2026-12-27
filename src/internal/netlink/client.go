package netlink

import (
	"fmt"
	"syscall"

	nl "github.com/vishvananda/netlink"
)

// Client wraps a vishvananda/netlink handle.
type Client struct {
	handle *nl.Handle
}

var _ Manager = (*Client)(nil)

// New opens a NETLINK_ROUTE handle for the current network namespace.
func New() (*Client, error) {
	// Open only NETLINK_ROUTE; default nl.NewHandle() also opens NETLINK_XFRM/etc.,
	// which OpenWrt kernels commonly omit (returning EPROTONOSUPPORT).
	handle, err := nl.NewHandle(syscall.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("open netlink handle: %w", err)
	}
	return &Client{handle: handle}, nil
}

// Handle returns the underlying vishvananda/netlink handle.
func (c *Client) Handle() *nl.Handle {
	return c.handle
}

// Close releases the underlying netlink socket.
func (c *Client) Close() {
	if c.handle != nil {
		c.handle.Close()
	}
}

// LinkIndexByName resolves an interface name to its kernel index.
func (c *Client) LinkIndexByName(name string) (int, error) {
	link, err := c.handle.LinkByName(name)
	if err != nil {
		return 0, fmt.Errorf("lookup link %q: %w", name, err)
	}
	return link.Attrs().Index, nil
}

// ListRoutes returns routes from the specified routing table across IPv4 and IPv6.
func (c *Client) ListRoutes(table int) ([]Route, error) {
	filter := &nl.Route{Table: table}
	routes, err := c.handle.RouteListFiltered(nl.FAMILY_ALL, filter, nl.RT_FILTER_TABLE)
	if err != nil {
		return nil, fmt.Errorf("list routes for table %d: %w", table, err)
	}

	result := make([]Route, 0, len(routes))
	for _, r := range routes {
		result = append(result, Route{
			Family:    r.Family,
			Type:      r.Type,
			Scope:     uint8(r.Scope),
			Dst:       r.Dst,
			Gw:        r.Gw,
			LinkIndex: r.LinkIndex,
			Table:     r.Table,
			Priority:  r.Priority,
		})
	}
	return result, nil
}

// AddRoute inserts a kernel route entry.
func (c *Client) AddRoute(r Route) error {
	route := toNLRoute(r)
	if err := c.handle.RouteAdd(route); err != nil {
		return fmt.Errorf("add route table %d: %w", r.Table, err)
	}
	return nil
}

// DelRoute deletes a kernel route entry.
func (c *Client) DelRoute(r Route) error {
	route := toNLRoute(r)
	if err := c.handle.RouteDel(route); err != nil {
		return fmt.Errorf("delete route table %d: %w", r.Table, err)
	}
	return nil
}

// ListRules returns policy-routing rules for the given address family (e.g. AF_INET, AF_INET6).
func (c *Client) ListRules(family int) ([]Rule, error) {
	rules, err := c.handle.RuleList(family)
	if err != nil {
		return nil, fmt.Errorf("list ip rules for family %d: %w", family, err)
	}

	result := make([]Rule, 0, len(rules))
	for _, r := range rules {
		result = append(result, Rule{
			Family:   r.Family,
			Priority: r.Priority,
			Table:    r.Table,
			Mark:     r.Mark,
			Mask:     r.Mask,
			Src:      r.Src,
			Dst:      r.Dst,
		})
	}
	return result, nil
}

// AddRule inserts a kernel policy-routing rule.
func (c *Client) AddRule(r Rule) error {
	rule := toNLRule(r)
	if err := c.handle.RuleAdd(rule); err != nil {
		return fmt.Errorf("add ip rule table %d priority %d: %w", r.Table, r.Priority, err)
	}
	return nil
}

// DelRule deletes a kernel policy-routing rule.
func (c *Client) DelRule(r Rule) error {
	rule := toNLRule(r)
	if err := c.handle.RuleDel(rule); err != nil {
		return fmt.Errorf("delete ip rule table %d priority %d: %w", r.Table, r.Priority, err)
	}
	return nil
}

func toNLRoute(r Route) *nl.Route {
	scope := nl.Scope(r.Scope)
	if r.Scope == 0 && r.Type == syscall.RTN_LOCAL {
		scope = nl.SCOPE_HOST
	}
	return &nl.Route{
		Family:    r.Family,
		Type:      r.Type,
		Scope:     scope,
		Dst:       r.Dst,
		Gw:        r.Gw,
		LinkIndex: r.LinkIndex,
		Table:     r.Table,
		Priority:  r.Priority,
	}
}

func toNLRule(r Rule) *nl.Rule {
	rule := nl.NewRule()
	rule.Family = r.Family
	if r.Priority > 0 {
		rule.Priority = r.Priority
	}
	rule.Table = r.Table
	rule.Mark = r.Mark
	if r.Mask != nil {
		mask := *r.Mask
		rule.Mask = &mask
	}
	rule.Src = r.Src
	rule.Dst = r.Dst
	return rule
}
