package netlink

import "net"

// Route summarizes a kernel route entry.
type Route struct {
	Family    int
	Type      int
	Scope     uint8
	Dst       *net.IPNet
	Gw        net.IP
	LinkIndex int
	Table     int
	Priority  int
}

// Rule summarizes a kernel policy-routing rule.
type Rule struct {
	Family   int
	Priority int
	Table    int
	Mark     uint32
	Mask     *uint32
	Src      *net.IPNet
	Dst      *net.IPNet
}

// Manager defines the netlink operations used by JustClash.
type Manager interface {
	LinkIndexByName(name string) (int, error)
	ListRoutes(table int) ([]Route, error)
	AddRoute(r Route) error
	DelRoute(r Route) error
	ListRules(family int) ([]Rule, error)
	AddRule(r Rule) error
	DelRule(r Rule) error
	Close()
}
