package generator

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

type rulesetBundle struct {
	domainRules   []string
	ipRules       []string
	ruleProviders map[string]RuleProvider
	domainNames   []string
	fakeIPRules   []string
}

type blockSectionResult struct {
	rules          []string
	ruleProviders  map[string]RuleProvider
	policyRulesets map[string]StringOrList
	policyGeoSite  map[string]StringOrList
	policySuffixes map[string]StringOrList
}

type directSectionResult struct {
	rules         []string
	ruleProviders map[string]RuleProvider
	fakeIPRules   []string
}

func (st *buildState) buildBlockSection(sec *uci.Section) blockSectionResult {
	enabled := sec.GetBoolOr("enabled", true)
	if !enabled {
		st.warnf("skip disabled section: block_rules")
		return blockSectionResult{}
	}

	enabledList := sec.GetListOrFields("enabled_blocklist")
	downloadProxy := sec.GetTrimmedOr("proxy", defaults.Proxy)
	interval := sec.GetIntOr("list_update_interval", defaults.RulesetInterval)
	sizeLimit := sec.GetIntOr("size_limit", defaults.SizeLimitBytes)
	geoSites := sec.GetListOrFields("enabled_geosite_blocklist")
	domains := sec.GetListOrFields("additional_domain_blockroute")
	destIPs := sec.GetListOrFields("additional_destip_blockroute")
	geoIPs := sec.GetListOrFields("enabled_geoip_blocklist")

	policyGeoSite := buildNameserverPolicyMap(geoSites, "geosite:", "rcode://success")
	policySuffixes := buildNameserverPolicyMap(domains, "+.", "rcode://success")

	bundle := st.buildRulesetBundle(st.blockRulesets, enabledList, "REJECT", downloadProxy, interval, sizeLimit, "block")
	policyRulesets := buildNameserverPolicyMap(bundle.domainNames, "rule-set:", "rcode://success")

	var rules []string
	for _, cidr := range destIPs {
		st.staticIPs[cidr] = struct{}{}
	}
	rules = append(rules, buildManualRules(destIPs, "IP-CIDR", "REJECT", "no-resolve")...)
	rules = append(rules, buildManualRules(geoIPs, "GEOIP", "REJECT", "no-resolve")...)
	rules = append(rules, bundle.domainRules...)

	return blockSectionResult{
		rules:          rules,
		ruleProviders:  bundle.ruleProviders,
		policyRulesets: policyRulesets,
		policyGeoSite:  policyGeoSite,
		policySuffixes: policySuffixes,
	}
}

func (st *buildState) buildDirectSection(sec *uci.Section) directSectionResult {
	enabled := sec.GetBoolOr("enabled", false)
	if !enabled {
		return directSectionResult{}
	}

	enabledList := sec.GetListOrFields("enabled_list")
	downloadProxy := sec.GetTrimmedOr("proxy", defaults.Proxy)
	interval := sec.GetIntOr("list_update_interval", defaults.RulesetInterval)
	sizeLimit := sec.GetIntOr("size_limit", 0)
	geoSites := sec.GetListOrFields("enabled_geosite_list")
	domains := sec.GetListOrFields("additional_domain_direct")
	destIPs := sec.GetListOrFields("additional_destip_direct")
	geoIPs := sec.GetListOrFields("enabled_geoip_list")

	bundle := st.buildRulesetBundle(st.routingRulesets, enabledList, defaults.Proxy, downloadProxy, interval, sizeLimit, "all")

	var rules []string
	fakeIPRules := slices.Clone(bundle.fakeIPRules)

	for _, domain := range domains {
		rules = append(rules, fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", domain, defaults.Proxy))
		if _, excluded := st.fakeIPExcluded[domain]; !excluded {
			fakeIPRules = append(fakeIPRules, fmt.Sprintf("DOMAIN-SUFFIX,%s,fake-ip", domain))
		}
	}
	for _, gs := range geoSites {
		rules = append(rules, fmt.Sprintf("GEOSITE,%s,%s", gs, defaults.Proxy))
		fakeIPRules = append(fakeIPRules, fmt.Sprintf("GEOSITE,%s,fake-ip", gs))
	}
	rules = append(rules, bundle.domainRules...)

	for _, cidr := range destIPs {
		st.staticIPs[cidr] = struct{}{}
	}
	rules = append(rules, buildManualRules(destIPs, "IP-CIDR", defaults.Proxy, "no-resolve")...)
	rules = append(rules, buildManualRules(geoIPs, "GEOIP", defaults.Proxy, "no-resolve")...)
	rules = append(rules, bundle.ipRules...)

	return directSectionResult{
		rules:         rules,
		ruleProviders: bundle.ruleProviders,
		fakeIPRules:   fakeIPRules,
	}
}

func (st *buildState) indexRulesetCatalog(catalog []config.RulesetEntry) map[string]config.RulesetEntry {
	index := make(map[string]config.RulesetEntry, len(catalog))
	for _, entry := range catalog {
		if _, dup := index[entry.ID]; dup {
			st.warnf("skip duplicated ruleset: %s", entry.ID)
			continue
		}
		index[entry.ID] = entry
	}
	return index
}

func hasHTTPScheme(s string) bool {
	return (len(s) >= 7 && strings.EqualFold(s[:7], "http://")) ||
		(len(s) >= 8 && strings.EqualFold(s[:8], "https://"))
}

func (st *buildState) buildRulesetBundle(
	catalog map[string]config.RulesetEntry,
	enabledList []string,
	targetName, downloadProxy string,
	interval, sizeLimit int,
	ruleMode string,
) rulesetBundle {
	bundle := rulesetBundle{
		ruleProviders: make(map[string]RuleProvider),
	}
	if len(enabledList) == 0 {
		return bundle
	}

	added := make(map[string]struct{}, len(enabledList))
	for _, id := range enabledList {
		entry, ok := catalog[id]
		if !ok {
			st.warnf("skip unknown ruleset: %s", id)
			continue
		}
		if _, dup := added[entry.ID]; dup {
			st.warnf("skip duplicated ruleset: %s", entry.ID)
			continue
		}
		added[entry.ID] = struct{}{}

		rule := fmt.Sprintf("RULE-SET,%s,%s", entry.ID, targetName)
		if entry.Type == "ipcidr" {
			rule += ",no-resolve"
		}

		if hasHTTPScheme(entry.URL) {
			ext := entry.Format
			if entry.Type == "ipcidr" && entry.Format == "text" {
				ext = "list"
			}
			rp := RuleProvider{
				Type:      "http",
				Path:      fmt.Sprintf("%s/%s.%s", st.opts.RulesWorkdirPath, entry.ID, ext),
				URL:       entry.URL,
				Behavior:  entry.Type,
				Format:    entry.Format,
				Proxy:     downloadProxy,
				Interval:  new(interval),
				SizeLimit: new(sizeLimit),
			}
			if auth := strings.TrimSpace(entry.Auth); auth != "" {
				rp.Header = map[string][]string{
					"Authorization": {auth},
				}
			}
			bundle.ruleProviders[entry.ID] = rp
		} else {
			bundle.ruleProviders[entry.ID] = RuleProvider{
				Type:     "file",
				Path:     entry.URL,
				Behavior: entry.Type,
				Format:   entry.Format,
			}
		}

		switch ruleMode {
		case "all":
			if entry.Type == "ipcidr" {
				bundle.ipRules = append(bundle.ipRules, rule)
				st.ipcidrRulesets[IPCIDRRulesetRef{Name: entry.ID, URL: entry.URL}] = struct{}{}
			} else {
				bundle.domainRules = append(bundle.domainRules, rule)
			}
		case "block":
			if entry.Type == "ipcidr" {
				st.ipcidrRulesets[IPCIDRRulesetRef{Name: entry.ID, URL: entry.URL}] = struct{}{}
			}
			if entry.Type != "domain" {
				bundle.domainRules = append(bundle.domainRules, rule)
			}
		}

		if entry.Type == "domain" {
			bundle.domainNames = append(bundle.domainNames, entry.ID)
			bundle.fakeIPRules = append(bundle.fakeIPRules, fmt.Sprintf("RULE-SET,%s,fake-ip", entry.ID))
		}
	}

	return bundle
}

func buildManualRules(entries []string, prefix, target, extraSuffix string) []string {
	var out []string
	for _, entry := range entries {
		if entry == "" {
			continue
		}
		if extraSuffix != "" {
			out = append(out, fmt.Sprintf("%s,%s,%s,%s", prefix, entry, target, extraSuffix))
		} else {
			out = append(out, fmt.Sprintf("%s,%s,%s", prefix, entry, target))
		}
	}
	return out
}

func buildDstPortRules(udpPorts, tcpPorts []string, target string) []string {
	var out []string
	for _, port := range udpPorts {
		if port != "" {
			out = append(out, fmt.Sprintf("AND,((NETWORK,udp),(DST-PORT,%s)),%s", port, target))
		}
	}
	for _, port := range tcpPorts {
		if port != "" {
			out = append(out, fmt.Sprintf("AND,((NETWORK,tcp),(DST-PORT,%s)),%s", port, target))
		}
	}
	return out
}

func buildFakeIPRules(entries []string, ruleType, action string) []string {
	var out []string
	for _, entry := range entries {
		if entry == "" {
			continue
		}
		rt := ruleType
		if rt == "DOMAIN-SUFFIX" && strings.ContainsRune(entry, '*') {
			rt = "DOMAIN-WILDCARD"
		}
		out = append(out, fmt.Sprintf("%s,%s,%s", rt, entry, action))
	}
	return out
}

func buildFakeIPFilter(groups ...[]string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	add := func(rule string) {
		if _, dup := seen[rule]; dup {
			return
		}
		seen[rule] = struct{}{}
		out = append(out, rule)
	}
	for _, group := range groups {
		for _, rule := range group {
			add(rule)
		}
	}
	add("MATCH,real-ip")
	return out
}

func buildNameserverPolicyMap(entries []string, prefix, nameserver string) map[string]StringOrList {
	out := make(map[string]StringOrList, len(entries))
	for _, entry := range entries {
		if entry != "" {
			out[prefix+entry] = StringOrList{nameserver}
		}
	}
	return out
}

// buildSlashMultimap parses "matcher/value" pairs, deduplicating values per matcher.
func buildSlashMultimap(entries []string) map[string]StringOrList {
	out := make(map[string]StringOrList)
	for _, entry := range entries {
		matcher, value, ok := strings.Cut(entry, "/")
		if !ok || matcher == "" || value == "" {
			continue
		}
		if !slices.Contains(out[matcher], value) {
			out[matcher] = append(out[matcher], value)
		}
	}
	return out
}

// mergeNameserverPolicies preserves first-writer precedence across policy maps.
func mergeNameserverPolicies(maps ...map[string]StringOrList) map[string]StringOrList {
	out := make(map[string]StringOrList)
	for _, m := range maps {
		for k, v := range m {
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
	}
	return out
}

func mergeRuleProviderMaps(maps ...map[string]RuleProvider) map[string]RuleProvider {
	out := make(map[string]RuleProvider)
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func mergeRules(groups ...[]string) []string {
	out := make([]string, 0)
	for _, group := range groups {
		for _, rule := range group {
			if rule != "" {
				out = append(out, rule)
			}
		}
	}
	out = append(out, "MATCH,"+defaults.Proxy)
	return out
}

func sortedKeys(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(set))
}

func sortedIPCIDRRefs(set map[IPCIDRRulesetRef]struct{}) []IPCIDRRulesetRef {
	if len(set) == 0 {
		return nil
	}
	out := make([]IPCIDRRulesetRef, 0, len(set))
	for ref := range set {
		out = append(out, ref)
	}
	slices.SortFunc(out, func(a, b IPCIDRRulesetRef) int {
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}
		return strings.Compare(a.URL, b.URL)
	})
	return out
}
