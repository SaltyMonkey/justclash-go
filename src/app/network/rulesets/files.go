package rulesets

import (
	"bufio"
	"bytes"
	"fmt"
	"net/netip"
	"os"
	"strings"

	netipx "go4.org/netipx"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
)

// ParseIPs extracts valid IP addresses or CIDRs of the requested family (4 or 6)
// and merges overlapping or adjacent blocks.
func ParseIPs(tokens []string, family int) ([]netip.Prefix, error) {
	if family != 4 && family != 6 {
		return nil, fmt.Errorf("unsupported IP family %d", family)
	}
	var builder netipx.IPSetBuilder
	found := false
	for _, raw := range tokens {
		tok := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if tok == "" {
			continue
		}
		p, ok := parsePrefixOrAddr(tok)
		if !ok {
			continue
		}
		if (family == 4 && p.Addr().Is4()) || (family == 6 && p.Addr().Is6()) {
			builder.AddPrefix(p)
			found = true
		}
	}
	if !found {
		return nil, nil
	}
	set, err := builder.IPSet()
	if err != nil {
		return nil, fmt.Errorf("merge IP prefixes: %w", err)
	}
	return set.Prefixes(), nil
}

// ReadCIDRFile streams an IP/CIDR list file directly into IPSetBuilders (no intermediate string slices),
// stripping comments (# and //), and returns merged IPv4 and IPv6 prefixes.
// IPv6 entries are skipped when includeIPv6 is false.
func ReadCIDRFile(path string, includeIPv6 bool) ([]netip.Prefix, []netip.Prefix, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open CIDR file %q: %w", path, err)
	}
	defer f.Close()

	var v4Builder, v6Builder netipx.IPSetBuilder
	hasV4, hasV6 := false, false
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 4096), policy.MaxCIDRScanTokenBytes)
	for scanner.Scan() {
		line := scanner.Bytes()
		if idx := bytes.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		if idx := bytes.Index(line, []byte("//")); idx >= 0 {
			line = line[:idx]
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		p, ok := parsePrefixOrAddr(string(line))
		if !ok {
			continue
		}
		if p.Addr().Is4() {
			v4Builder.AddPrefix(p)
			hasV4 = true
		} else if includeIPv6 && p.Addr().Is6() {
			v6Builder.AddPrefix(p)
			hasV6 = true
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, fmt.Errorf("read CIDR file %q: %w", path, err)
	}

	var v4, v6 []netip.Prefix
	if hasV4 {
		set4, err := v4Builder.IPSet()
		if err != nil {
			return nil, nil, fmt.Errorf("merge IPv4 prefixes from %q: %w", path, err)
		}
		v4 = set4.Prefixes()
	}
	if hasV6 {
		set6, err := v6Builder.IPSet()
		if err != nil {
			return nil, nil, fmt.Errorf("merge IPv6 prefixes from %q: %w", path, err)
		}
		v6 = set6.Prefixes()
	}
	return v4, v6, nil
}

func parsePrefixOrAddr(raw string) (netip.Prefix, bool) {
	if strings.ContainsRune(raw, '/') {
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			return netip.Prefix{}, false
		}
		addr := p.Addr()
		if addr.Is4In6() {
			return netip.Prefix{}, false
		}
		return p.Masked(), true
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil || addr.Is4In6() || addr.Zone() != "" {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(addr, addr.BitLen()), true
}
