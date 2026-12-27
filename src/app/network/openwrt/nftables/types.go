package nftables

import (
	"fmt"
	"net"
	"os/user"
	"regexp"
	"strconv"
	"strings"

	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
)

const maxIfNameLen = 15 // IFNAMSIZ (16) minus trailing NUL

// DefaultPrivateIPv4 lists reserved/private IPv4 prefixes bypassed by JustClash.
var DefaultPrivateIPv4 = []string{
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"192.168.0.0/16",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
}

// DefaultPrivateIPv6 lists reserved/private IPv6 prefixes bypassed by JustClash.
var DefaultPrivateIPv6 = []string{
	"::1/128",
	"fc00::/7",
	"fe80::/10",
	"ff00::/8",
}

// Config defines all inputs needed to construct the JustClash inet nftables table.
type Config struct {
	TableName                   string
	ApplyChanges                bool
	IPv6Enabled                 bool
	RejectForwardedIPv6         bool
	TProxyPort                  uint16
	FakeIPRange                 string
	FakeIPRange6                string
	InputInterfaces             []string
	DNSMode                     string
	QUICMode                    string
	DoTMode                     string
	DoTQUICMode                 string
	DoHMode                     string
	NTPMode                     string
	NTPModeRouter               string
	ExcludedHijackDNSPort       uint16
	ExcludedHijackDNSInterfaces []string
	ExcludedMACs                []string
	ExcludedIPs                 []string
	ExcludedPorts               []string
	ExcludedPortsRouter         []string
	ExcludedUIDs                []string
	ProxyRoutingMarks           []uint32
	ProviderRoutingMarks        []uint32
	DoHIPv4                     []string
	DoHIPv6                     []string
	RulesWorkdirPath            string         `json:"-"`
	StaticIPs                   []string       `json:"-"`
	StaticSourceIPs             []string       `json:"-"`
	Rulesets                    []rulesets.Ref `json:"-"`
}

var (
	identPattern    = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	nonIdentPattern = regexp.MustCompile(`[^A-Za-z0-9_]+`)
	ifNamePattern   = regexp.MustCompile(`^[A-Za-z0-9_.:@-]+$`)
)

// SanitizeSetName converts a ruleset name into a safe nftables set suffix.
// Dashes become "_d_" and all other non-[a-zA-Z0-9_] characters are removed.
func SanitizeSetName(name string) string {
	return nonIdentPattern.ReplaceAllString(strings.ReplaceAll(name, "-", "_d_"), "")
}

// ParseMACs filters tokens to valid 6-byte Ethernet MAC addresses.
func ParseMACs(tokens []string) []net.HardwareAddr {
	var out []net.HardwareAddr
	seen := make(map[string]struct{})
	for _, raw := range tokens {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		mac, err := net.ParseMAC(tok)
		if err != nil || len(mac) != 6 {
			continue
		}
		key := mac.String()
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, mac)
	}
	return out
}

// ParsePorts filters tokens to valid TCP/UDP port numbers (1..65535), deduplicated.
func ParsePorts(tokens []string) []uint16 {
	var out []uint16
	seen := make(map[uint16]struct{})
	for _, raw := range tokens {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		n, err := strconv.Atoi(tok)
		if err != nil || n < 1 || n > 65535 {
			continue
		}
		port := uint16(n)
		if _, dup := seen[port]; dup {
			continue
		}
		seen[port] = struct{}{}
		out = append(out, port)
	}
	return out
}

// ResolveSkuidExclusions converts numeric UIDs or usernames to uint32 UIDs and returns warnings for unresolved entries.
func ResolveSkuidExclusions(tokens []string) ([]uint32, []string) {
	var out []uint32
	var warnings []string
	seen := make(map[uint32]struct{})
	add := func(uid uint32) {
		if _, dup := seen[uid]; dup {
			return
		}
		seen[uid] = struct{}{}
		out = append(out, uid)
	}
	for _, raw := range tokens {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		if n, err := strconv.ParseUint(tok, 10, 32); err == nil {
			add(uint32(n))
			continue
		}
		u, err := user.Lookup(tok)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skip router socket owner exclusion due to unresolved user/UID: %s", tok))
			continue
		}
		n, err := strconv.ParseUint(u.Uid, 10, 32)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skip router socket owner exclusion due to invalid UID for %s: %s", tok, u.Uid))
			continue
		}
		add(uint32(n))
	}
	return out, warnings
}
