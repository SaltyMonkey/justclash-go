package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// RouteTarget identifies which UCI section holds a set of routing rules.
type RouteTarget string

const (
	RouteProxy  RouteTarget = "proxy"
	RouteGroup  RouteTarget = "group"
	RouteDirect RouteTarget = "direct"
	RouteBlock  RouteTarget = "block"
)

// RouteRuleSet groups all rule-list fields managed by "justclash config route".
type RouteRuleSet struct {
	Domains  []string
	Rulesets []string
	DestIPs  []string
	SrcIPs   []string
	TCPPorts []string
	UDPPorts []string
	Geosites []string
	GeoIPs   []string
}

// IsEmpty reports whether no rule values were provided.
func (r RouteRuleSet) IsEmpty() bool {
	return len(r.Domains) == 0 &&
		len(r.Rulesets) == 0 &&
		len(r.DestIPs) == 0 &&
		len(r.SrcIPs) == 0 &&
		len(r.TCPPorts) == 0 &&
		len(r.UDPPorts) == 0 &&
		len(r.Geosites) == 0 &&
		len(r.GeoIPs) == 0
}

type routeFieldKeys struct {
	domain  string
	ruleset string
	destIP  string
	srcIP   string
	tcpPort string
	udpPort string
	geosite string
	geoIP   string
}

func ParseRouteTarget(raw string) (RouteTarget, error) {
	switch RouteTarget(strings.ToLower(strings.TrimSpace(raw))) {
	case RouteProxy:
		return RouteProxy, nil
	case RouteGroup:
		return RouteGroup, nil
	case RouteDirect:
		return RouteDirect, nil
	case RouteBlock:
		return RouteBlock, nil
	default:
		return "", fmt.Errorf("invalid route target %q (expected proxy, group, direct, or block)", raw)
	}
}

func keysForRouteTarget(target RouteTarget) (routeFieldKeys, error) {
	switch target {
	case RouteProxy, RouteGroup:
		return routeFieldKeys{
			domain:  "additional_domain_route",
			ruleset: "enabled_list",
			destIP:  "additional_destip_route",
			srcIP:   "additional_srcip_route",
			tcpPort: "additional_tcp_dst_port_route",
			udpPort: "additional_udp_dst_port_route",
			geosite: "enabled_geosite_list",
			geoIP:   "enabled_geoip_list",
		}, nil
	case RouteDirect:
		return routeFieldKeys{
			domain:  "additional_domain_direct",
			ruleset: "enabled_list",
			destIP:  "additional_destip_direct",
			geosite: "enabled_geosite_list",
			geoIP:   "enabled_geoip_list",
		}, nil
	case RouteBlock:
		return routeFieldKeys{
			domain:  "additional_domain_blockroute",
			ruleset: "enabled_blocklist",
			destIP:  "additional_destip_blockroute",
			geosite: "enabled_geosite_blocklist",
			geoIP:   "enabled_geoip_blocklist",
		}, nil
	default:
		return routeFieldKeys{}, fmt.Errorf("unsupported route target %q", target)
	}
}

func readRouteRuleSet(sec *uci.Section, keys routeFieldKeys) RouteRuleSet {
	read := func(key string) []string {
		if key == "" {
			return nil
		}
		return sec.GetList(key)
	}
	return RouteRuleSet{
		Domains:  read(keys.domain),
		Rulesets: read(keys.ruleset),
		DestIPs:  read(keys.destIP),
		SrcIPs:   read(keys.srcIP),
		TCPPorts: read(keys.tcpPort),
		UDPPorts: read(keys.udpPort),
		Geosites: read(keys.geosite),
		GeoIPs:   read(keys.geoIP),
	}
}

func findRouteSectionIndex(cfg *uci.Config, target RouteTarget, name string, createSingleton bool) (int, error) {
	name = strings.TrimSpace(name)
	switch target {
	case RouteProxy:
		if name == "" {
			return -1, errors.New("--name is required for target proxy")
		}
		return findUniqueEntryIndex(cfg, EntryProxy, name)
	case RouteGroup:
		if name == "" {
			return -1, errors.New("--name is required for target group")
		}
		return findUniqueEntryIndex(cfg, EntryGroup, name)
	case RouteDirect, RouteBlock:
		if name != "" {
			return -1, fmt.Errorf("--name is not valid for singleton target %s", target)
		}
		secName := "direct_rules"
		if target == RouteBlock {
			secName = "block_rules"
		}
		for i := range cfg.Sections {
			if cfg.Sections[i].Name == secName {
				return i, nil
			}
		}
		if !createSingleton {
			return -1, fmt.Errorf("section %s not found", secName)
		}
		sec := uci.Section{
			Type: secName,
			Name: secName,
		}
		sec.Set("enabled", "1")
		cfg.Sections = append(cfg.Sections, sec)
		return len(cfg.Sections) - 1, nil
	default:
		return -1, fmt.Errorf("unsupported route target %q", target)
	}
}

// ListRoutes returns the rule lists attached to target (and name for proxy/group).
func ListRoutes(configPath string, target RouteTarget, name string) (RouteRuleSet, error) {
	keys, err := keysForRouteTarget(target)
	if err != nil {
		return RouteRuleSet{}, err
	}
	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		return RouteRuleSet{}, err
	}
	idx, err := findRouteSectionIndex(cfg, target, name, false)
	if err != nil {
		if (target == RouteDirect || target == RouteBlock) && strings.Contains(err.Error(), "not found") {
			return RouteRuleSet{}, nil
		}
		return RouteRuleSet{}, err
	}
	return readRouteRuleSet(&cfg.Sections[idx], keys), nil
}

// UpdateRoutes adds or removes rule values on target (under flock), validates the resulting config,
// and ensures 0600 permissions on configPath.
func UpdateRoutes(configPath string, target RouteTarget, name string, rules RouteRuleSet, remove bool) error {
	keys, err := keysForRouteTarget(target)
	if err != nil {
		return err
	}
	if rules.IsEmpty() {
		return errors.New("specify at least one rule flag (--domain, --ruleset, --dest-ip, --src-ip, --tcp-port, --udp-port, --geosite, or --geoip)")
	}

	applyField := func(sec *uci.Section, flagName, key string, values []string) error {
		if len(values) == 0 {
			return nil
		}
		if key == "" {
			return fmt.Errorf("--%s is not supported for target %s", flagName, target)
		}
		applyListDelta(sec, key, values, remove)
		return nil
	}

	if _, err := uci.Edit(configPath, func(cfg *uci.Config) error {
		idx, findErr := findRouteSectionIndex(cfg, target, name, !remove)
		if findErr != nil {
			return findErr
		}
		sec := &cfg.Sections[idx]
		for _, field := range []struct {
			flag   string
			key    string
			values []string
		}{
			{"domain", keys.domain, rules.Domains},
			{"ruleset", keys.ruleset, rules.Rulesets},
			{"dest-ip", keys.destIP, rules.DestIPs},
			{"src-ip", keys.srcIP, rules.SrcIPs},
			{"tcp-port", keys.tcpPort, rules.TCPPorts},
			{"udp-port", keys.udpPort, rules.UDPPorts},
			{"geosite", keys.geosite, rules.Geosites},
			{"geoip", keys.geoIP, rules.GeoIPs},
		} {
			if err := applyField(sec, field.flag, field.key, field.values); err != nil {
				return err
			}
		}
		if valErrs := Validate(cfg); len(valErrs) > 0 {
			return fmt.Errorf("validation failed: %s", strings.Join(valErrs, "; "))
		}
		return nil
	}); err != nil {
		return err
	}
	return SecurePermissions(configPath)
}

func applyListDelta(sec *uci.Section, key string, delta []string, remove bool) {
	if len(delta) == 0 {
		return
	}
	current := sec.GetList(key)
	if remove {
		toDrop := make(map[string]struct{}, len(delta))
		for _, item := range delta {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				toDrop[trimmed] = struct{}{}
			}
		}
		if len(toDrop) == 0 {
			return
		}
		next := make([]string, 0, len(current))
		for _, existing := range current {
			if _, drop := toDrop[existing]; !drop {
				next = append(next, existing)
			}
		}
		sec.SetList(key, next)
		return
	}
	sec.SetList(key, appendUniqueTrimmed(current, delta))
}

func appendUniqueTrimmed(current, values []string) []string {
	if len(values) == 0 {
		return current
	}
	next := make([]string, len(current), len(current)+len(values))
	copy(next, current)

	// A single lookup hardly needs an index of the entire list.
	if len(values) == 1 {
		if value := strings.TrimSpace(values[0]); value != "" && !slices.Contains(current, value) {
			next = append(next, value)
		}
		return next
	}

	seen := make(map[string]struct{}, cap(next))
	for _, value := range current {
		seen[value] = struct{}{}
	}
	for _, item := range values {
		value := strings.TrimSpace(item)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		next = append(next, value)
	}
	return next
}
