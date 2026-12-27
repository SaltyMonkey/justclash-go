package ipset

import (
	"fmt"
	"net/netip"
	"strings"

	netipx "go4.org/netipx"
)

// MergePrefixes parses IP addresses and CIDR prefixes, merges overlaps and
// adjacent blocks, and returns the minimal covering list of canonical prefixes.
func MergePrefixes(raw []string) ([]netip.Prefix, error) {
	var builder netipx.IPSetBuilder

	for _, item := range raw {
		entry := strings.TrimSpace(item)
		if entry == "" {
			continue
		}

		if strings.ContainsRune(entry, '/') {
			prefix, err := netip.ParsePrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("parse prefix %q: %w", entry, err)
			}
			builder.AddPrefix(prefix.Masked())
			continue
		}

		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("parse address %q: %w", entry, err)
		}
		builder.Add(addr.Unmap())
	}

	set, err := builder.IPSet()
	if err != nil {
		return nil, fmt.Errorf("build ip set: %w", err)
	}
	return set.Prefixes(), nil
}

// MergeRanges merges overlapping or adjacent IP ranges into a single immutable IPSet.
func MergeRanges(ranges []netipx.IPRange) (*netipx.IPSet, error) {
	var builder netipx.IPSetBuilder
	for _, r := range ranges {
		builder.AddRange(r)
	}

	set, err := builder.IPSet()
	if err != nil {
		return nil, fmt.Errorf("build ip set from ranges: %w", err)
	}
	return set, nil
}
