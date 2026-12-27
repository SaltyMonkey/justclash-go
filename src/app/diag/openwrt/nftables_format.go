package openwrt

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	netipx "go4.org/netipx"

	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

type nftListJSON struct {
	NFTables []struct {
		Chain *nftChainJSON `json:"chain"`
		Rule  *nftRuleJSON  `json:"rule"`
		Set   *nftSetJSON   `json:"set"`
	} `json:"nftables"`
}

type nftChainJSON struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Hook string `json:"hook"`
	Prio *int   `json:"prio"`
}

type nftRuleJSON struct {
	Chain   string `json:"chain"`
	Comment string `json:"comment"`
}

type nftSetJSON struct {
	Name  string           `json:"name"`
	Type  jsontext.Value   `json:"type"`
	Flags []string         `json:"flags"`
	Elem  []jsontext.Value `json:"elem"`
}

func formatNFTablesJSON(tableName string, data []byte, unsafe bool) (string, error) {
	parsed, err := jsonutil.Decode[nftListJSON](data)
	if err != nil {
		return "", fmt.Errorf("decode nftables JSON for table %q: %w", tableName, err)
	}

	var chains []nftChainJSON
	rulesByChain := make(map[string][]nftRuleJSON)
	var sets []nftSetJSON

	for _, item := range parsed.NFTables {
		switch {
		case item.Chain != nil:
			chains = append(chains, *item.Chain)
		case item.Rule != nil:
			rulesByChain[item.Rule.Chain] = append(rulesByChain[item.Rule.Chain], *item.Rule)
		case item.Set != nil:
			if strings.HasPrefix(item.Set.Name, "__set") {
				continue
			}
			sets = append(sets, *item.Set)
		}
	}

	slices.SortFunc(chains, func(a, b nftChainJSON) int {
		return strings.Compare(a.Name, b.Name)
	})
	slices.SortFunc(sets, func(a, b nftSetJSON) int {
		return strings.Compare(a.Name, b.Name)
	})

	var b strings.Builder
	fmt.Fprintf(&b, "Table inet %s: present\n", tableName)

	fmt.Fprintf(&b, "\nChains (%d):\n", len(chains))
	if len(chains) == 0 {
		b.WriteString("  (none)\n")
	}
	for _, c := range chains {
		rules := rulesByChain[c.Name]
		meta := formatChainMeta(c)
		if meta != "" {
			fmt.Fprintf(&b, "  %s (%s): %d rule(s)\n", c.Name, meta, len(rules))
		} else {
			fmt.Fprintf(&b, "  %s: %d rule(s)\n", c.Name, len(rules))
		}
		for i, r := range rules {
			if r.Comment != "" {
				fmt.Fprintf(&b, "    [%d] %s\n", i+1, r.Comment)
			}
		}
	}

	fmt.Fprintf(&b, "\nSets (%d):\n", len(sets))
	if len(sets) == 0 {
		b.WriteString("  (none)\n")
	}
	for _, s := range sets {
		count, entries := parseJSONSetElements(s.Elem, unsafe)
		fmt.Fprintf(&b, "  %s (%s): %d element(s)\n", s.Name, setTypeLabel(s.Type), count)
		for _, item := range entries {
			fmt.Fprintf(&b, "    - %s\n", item)
		}
	}

	return b.String(), nil
}

func formatChainMeta(c nftChainJSON) string {
	var parts []string
	if c.Type != "" {
		parts = append(parts, c.Type)
	}
	if c.Hook != "" {
		parts = append(parts, c.Hook)
	}
	if c.Prio != nil {
		parts = append(parts, fmt.Sprintf("prio=%d", *c.Prio))
	}
	return strings.Join(parts, " ")
}

func setTypeLabel(raw jsontext.Value) string {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || s == "" {
		return "unknown"
	}
	switch s {
	case "ipv4_addr":
		return "ipv4"
	case "ipv6_addr":
		return "ipv6"
	default:
		return s
	}
}

// Count expanded prefixes in both modes, but only format them for detailed output.
func parseJSONSetElements(elems []jsontext.Value, includeEntries bool) (int, []string) {
	var count int
	var out []string
	var prefixes []netip.Prefix
	for _, raw := range elems {
		if len(raw) == 0 {
			continue
		}
		// The outer decoder has already validated each raw JSON value.
		kind := raw.Kind()
		if kind == '"' || kind == 'n' { // string or null (empty string)
			if includeEntries {
				var str string
				if err := json.Unmarshal(raw, &str); err != nil {
					continue
				}
				out = append(out, str)
			}
			count++
			continue
		}
		if kind != '{' {
			continue
		}
		var obj struct {
			Prefix *struct {
				Addr string `json:"addr"`
				Len  int    `json:"len"`
			} `json:"prefix"`
			Range []string `json:"range"`
		}
		if err := json.Unmarshal(raw, &obj); err != nil {
			continue
		}
		switch {
		case obj.Prefix != nil:
			count++
			if includeEntries {
				out = append(out, fmt.Sprintf("%s/%d", obj.Prefix.Addr, obj.Prefix.Len))
			}
		case len(obj.Range) == 2:
			start, err1 := netip.ParseAddr(obj.Range[0])
			end, err2 := netip.ParseAddr(obj.Range[1])
			if err1 != nil || err2 != nil {
				count++
				if includeEntries {
					out = append(out, obj.Range[0]+"-"+obj.Range[1])
				}
				continue
			}
			prefixes = netipx.IPRangeFrom(start.Unmap(), end.Unmap()).AppendPrefixes(prefixes[:0])
			count += len(prefixes)
			if includeEntries {
				for _, p := range prefixes {
					out = append(out, p.String())
				}
			}
		}
	}
	return count, out
}
