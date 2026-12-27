package config

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	uri "github.com/SaltyMonkey/justclash-go/src/app/uri"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// EntryKind identifies a repeatable UCI section type managed via CLI.
type EntryKind string

const (
	EntryProxy    EntryKind = "proxies"
	EntryProvider EntryKind = "proxy_provider"
	EntryGroup    EntryKind = "proxy_group"
	EntryInbound  EntryKind = "inbound"
)

// EntrySummary describes a configured proxy, provider, group, or inbound without exposing secrets.
type EntrySummary struct {
	Name    string
	Enabled bool
	Detail  string
	Ref     string
}

// EntryInput holds the base and optional fields accepted by AddEntry.
type EntryInput struct {
	Warn                func(string) `json:"-"`
	Name                string
	URL                 string   // proxy_link_uri for EntryProxy, subscription for EntryProvider.
	JSON                string   // proxy_link_object for EntryProxy (mode=object).
	InterfaceName       string   // Optional outgoing device for URI EntryProxy.
	RoutingMark         string   // Optional routing mark for URI EntryProxy.
	IPVersion           string   // Optional ip_version for URI EntryProxy.
	DialerProxy         string   // Optional dialer_proxy for URI EntryProxy.
	Proxy               string   // Optional download outbound for EntryProvider.
	UpdateInterval      string   // Optional update_interval for EntryProvider.
	HeaderHWID          string   // Optional header_hwid for EntryProvider.
	HeaderUserAgent     string   // Optional header_user_agent for EntryProvider.
	OverrideInterface   string   // Optional override_interface_name for EntryProvider.
	OverrideRoutingMark string   // Optional override_routing_mark for EntryProvider.
	OverrideIPVersion       string   // Optional override_ip_version for EntryProvider.
	OverrideTFO             string   // Optional override_tfo (enable, disable) for EntryProvider.
	OverrideRealityMLKEM768 string   // Optional override_reality_mlkem768 (0, 1) for EntryProvider.
	OverrideDialerProxy     string   // Optional override_dialer_proxy for EntryProvider.
	GroupType           string   // Optional group_type for EntryGroup.
	Strategy            string   // Optional load-balance strategy for EntryGroup.
	DefaultSelected     string   // Optional default_selected for select EntryGroup.
	Proxies             []string // Optional member outbound/group names for EntryGroup.
	Providers           []string // Optional member provider names for EntryGroup.
	Type                string   // Optional override for EntryInbound (mixed, socks, http).
	Port                int      // Optional override for EntryInbound (1-65535).
	ExitRule            string   // Optional override for EntryInbound.
	Authentication      []string // Optional user:pass list for EntryInbound.
}

// EntryPatch updates selected fields on an existing proxy, provider, group, or inbound.
// Nil scalar pointers leave options untouched; empty strings clear optional scalar fields.
type EntryPatch struct {
	Warn                func(string) `json:"-"`
	URL                 *string
	JSON                *string
	InterfaceName       *string
	RoutingMark         *string
	IPVersion           *string
	DialerProxy         *string
	Proxy               *string
	UpdateInterval      *string
	HeaderHWID          *string
	HeaderUserAgent     *string
	OverrideInterface   *string
	OverrideRoutingMark *string
	OverrideIPVersion       *string
	OverrideTFO             *string
	OverrideRealityMLKEM768 *string
	OverrideDialerProxy     *string
	GroupType           *string
	Strategy            *string
	DefaultSelected     *string
	AddProxies          []string
	RemoveProxies       []string
	AddProviders        []string
	RemoveProviders     []string
	Type                *string
	Port                *int
	ExitRule            *string
	AddAuth             []string
	RemoveAuth          []string
	ClearAuth           bool
}

// EntryKV is a single redacted key-value row returned by ShowEntry.
type EntryKV struct {
	Key   string
	Value string
}

// EntryDetail holds a redacted view of a single proxy, provider, group, or inbound.
type EntryDetail struct {
	Kind      EntryKind
	Name      string
	Enabled   bool
	Ref       string
	Fields    []EntryKV
	Proxies   []string
	Providers []string
	Routes    RouteRuleSet
}

// DefaultEntryOptions returns LuCI-matching defaults from app/constants/defaults for kind.
func DefaultEntryOptions(kind EntryKind) []defaults.OptionKV {
	switch kind {
	case EntryProxy:
		return defaults.ProxyOptions
	case EntryProvider:
		return defaults.ProviderOptions
	case EntryGroup:
		return defaults.GroupOptions
	case EntryInbound:
		return defaults.InboundOptions
	default:
		return nil
	}
}

func setOptionKV(opts []defaults.OptionKV, key, value string) []defaults.OptionKV {
	for i := range opts {
		if opts[i].Key == key {
			opts[i].Value = value
			return opts
		}
	}
	return append(opts, defaults.OptionKV{Key: key, Value: value})
}

// BuildDefaultEntrySection constructs an anonymous UCI section populated with LuCI defaults
// and validated base input fields without touching any file.
func BuildDefaultEntrySection(kind EntryKind, input EntryInput) (uci.Section, []defaults.OptionKV, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return uci.Section{}, nil, errors.New("entry name is required")
	}
	rawURL := strings.TrimSpace(input.URL)

	optionsForEntry := DefaultEntryOptions(kind)
	if len(optionsForEntry) == 0 {
		return uci.Section{}, nil, fmt.Errorf("unsupported entry kind %q", kind)
	}

	opts := make([]defaults.OptionKV, 0, len(optionsForEntry)+2)
	opts = append(opts, optionsForEntry...)
	opts = append(opts, defaults.OptionKV{Key: "name", Value: name})

	switch kind {
	case EntryProxy:
		rawJSON := strings.TrimSpace(input.JSON)
		if rawURL != "" && rawJSON != "" {
			return uci.Section{}, nil, errors.New("cannot specify both --url and --json")
		}
		if rawJSON != "" {
			if input.InterfaceName != "" || input.RoutingMark != "" || input.IPVersion != "" || input.DialerProxy != "" {
				return uci.Section{}, nil, errors.New("--interface, --routing-mark, --ip-version, and --dialer-proxy apply only to URI mode; set them inside the JSON object")
			}
			if _, _, err := ExtractProxyObjectRoutingMark(rawJSON); err != nil {
				return uci.Section{}, nil, fmt.Errorf("invalid proxy JSON object: %w", err)
			}
			opts = setOptionKV(opts, "mode", "object")
			opts = append(opts, defaults.OptionKV{Key: "proxy_link_object", Value: rawJSON})
		} else {
			if rawURL == "" {
				return uci.Section{}, nil, errors.New("proxy URI (--url) or JSON object (--json) is required")
			}
			if _, err := uri.Parse(rawURL, uri.Options{Name: name, Warn: input.Warn}); err != nil {
				return uci.Section{}, nil, fmt.Errorf("invalid proxy URI: %w", err)
			}
			opts = append(opts, defaults.OptionKV{Key: "proxy_link_uri", Value: rawURL})
			opts = applyOptionalOptionKV(opts, "interface_name", input.InterfaceName)
			opts = applyOptionalOptionKV(opts, "routing_mark", input.RoutingMark)
			opts = applyOptionalOptionKV(opts, "ip_version", input.IPVersion)
			opts = applyOptionalOptionKV(opts, "dialer_proxy", input.DialerProxy)
		}
	case EntryProvider:
		if rawURL == "" {
			return uci.Section{}, nil, errors.New("provider subscription URL (--url) is required")
		}
		opts = append(opts, defaults.OptionKV{Key: "subscription", Value: rawURL})
		opts = applyOptionalOptionKV(opts, "proxy", input.Proxy)
		opts = applyOptionalOptionKV(opts, "update_interval", input.UpdateInterval)
		opts = applyOptionalOptionKV(opts, "header_hwid", input.HeaderHWID)
		opts = applyOptionalOptionKV(opts, "header_user_agent", input.HeaderUserAgent)
		opts = applyOptionalOptionKV(opts, "override_interface_name", input.OverrideInterface)
		opts = applyOptionalOptionKV(opts, "override_routing_mark", input.OverrideRoutingMark)
		opts = applyOptionalOptionKV(opts, "override_ip_version", input.OverrideIPVersion)
		opts = applyOptionalOptionKV(opts, "override_tfo", input.OverrideTFO)
		opts = applyOptionalOptionKV(opts, "override_reality_mlkem768", input.OverrideRealityMLKEM768)
		opts = applyOptionalOptionKV(opts, "override_dialer_proxy", input.OverrideDialerProxy)
	case EntryGroup:
		if rawURL != "" {
			return uci.Section{}, nil, errors.New("--url is not supported for group entries")
		}
		opts = applyOptionalOptionKV(opts, "group_type", input.GroupType)
		opts = applyOptionalOptionKV(opts, "strategy", input.Strategy)
		opts = applyOptionalOptionKV(opts, "default_selected", input.DefaultSelected)
	case EntryInbound:
		if rawURL != "" {
			return uci.Section{}, nil, errors.New("--url is not supported for inbound entries")
		}
		if input.Port == 0 {
			return uci.Section{}, nil, errors.New("inbound port (--port) is required")
		}
		opts = setOptionKV(opts, "port", strconv.Itoa(input.Port))
		if typ := strings.TrimSpace(input.Type); typ != "" {
			opts = setOptionKV(opts, "type", typ)
		}
		if exitRule := strings.TrimSpace(input.ExitRule); exitRule != "" {
			opts = setOptionKV(opts, "exit_rule", exitRule)
		}
	}

	sec := uci.Section{
		Type:      string(kind),
		Anonymous: true,
	}
	for _, opt := range opts {
		sec.Set(opt.Key, opt.Value)
	}
	if kind == EntryGroup {
		if proxies := appendUniqueTrimmed(nil, input.Proxies); len(proxies) > 0 {
			sec.SetList("proxies", proxies)
		}
		if providers := appendUniqueTrimmed(nil, input.Providers); len(providers) > 0 {
			sec.SetList("providers", providers)
		}
	}
	if kind == EntryInbound && len(input.Authentication) > 0 {
		if auth := appendUniqueTrimmed(nil, input.Authentication); len(auth) > 0 {
			sec.SetList("authentication", auth)
		}
	}
	return sec, opts, nil
}

func applyOptionalOptionKV(opts []defaults.OptionKV, key, value string) []defaults.OptionKV {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		return setOptionKV(opts, key, trimmed)
	}
	return opts
}

// AddEntry validates a new proxy, provider, group, or inbound section with LuCI defaults
// and writes it directly to configPath via uci.Edit (under flock) with 0600 permissions.
func AddEntry(configPath string, kind EntryKind, input EntryInput) (string, error) {
	newSec, _, err := BuildDefaultEntrySection(kind, input)
	if err != nil {
		return "", err
	}

	var ref string
	if _, err := uci.Edit(configPath, func(cfg *uci.Config) error {
		kindIdx := 0
		for i := range cfg.Sections {
			if cfg.Sections[i].Type == string(kind) {
				kindIdx++
			}
		}
		ref = fmt.Sprintf("@%s[%d]", kind, kindIdx)
		cfg.Sections = append(cfg.Sections, newSec)
		if valErrs := Validate(cfg); len(valErrs) > 0 {
			return fmt.Errorf("validation failed: %s", strings.Join(valErrs, "; "))
		}
		return nil
	}); err != nil {
		return "", err
	}
	if err := SecurePermissions(configPath); err != nil {
		return "", err
	}
	return ref, nil
}

// ListEntries returns redacted summaries of all sections matching kind in configPath.
func ListEntries(configPath string, kind EntryKind) ([]EntrySummary, error) {
	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		return nil, err
	}
	return ListEntriesFromConfig(cfg, kind), nil
}

// ListEntriesFromConfig returns redacted summaries of all sections matching kind in cfg.
func ListEntriesFromConfig(cfg *uci.Config, kind EntryKind) []EntrySummary {
	sections := cfg.SectionsByType(string(kind))
	out := make([]EntrySummary, 0, len(sections))
	for i := range sections {
		sec := &sections[i]
		name := strings.TrimSpace(sec.GetOr("name", ""))
		if name == "" {
			name = "<unnamed>"
		}
		out = append(out, EntrySummary{
			Name:    name,
			Enabled: sec.GetBoolOr("enabled", true),
			Detail:  describeEntry(kind, sec),
			Ref:     sectionRef(kind, sec, i),
		})
	}
	return out
}

// RemoveEntry deletes the section whose option name matches name via uci.Edit (under flock),
// ensures 0600 permissions on configPath, and returns non-fatal warnings for dangling references.
func RemoveEntry(configPath string, kind EntryKind, name string) ([]string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("entry name must not be empty")
	}

	var warnings []string
	if _, err := uci.Edit(configPath, func(cfg *uci.Config) error {
		warnings = nil
		idx, err := findUniqueEntryIndex(cfg, kind, name)
		if err != nil {
			return err
		}
		warnings = collectReferenceWarnings(cfg, kind, name)
		cfg.Sections = append(cfg.Sections[:idx], cfg.Sections[idx+1:]...)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := SecurePermissions(configPath); err != nil {
		return nil, err
	}
	return warnings, nil
}

// SetEntryEnabled enables or disables the matching section via uci.Edit (under flock)
// and ensures 0600 permissions on configPath.
func SetEntryEnabled(configPath string, kind EntryKind, name string, enabled bool) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("entry name must not be empty")
	}

	val := "0"
	if enabled {
		val = "1"
	}
	if _, err := uci.Edit(configPath, func(cfg *uci.Config) error {
		idx, err := findUniqueEntryIndex(cfg, kind, name)
		if err != nil {
			return err
		}
		cfg.Sections[idx].Set("enabled", val)
		return nil
	}); err != nil {
		return err
	}
	return SecurePermissions(configPath)
}

// UpdateEntry modifies selected fields on the matching section via uci.Edit (under flock),
// validates the full config before saving, and enforces 0600 permissions on configPath.
func UpdateEntry(configPath string, kind EntryKind, name string, patch EntryPatch) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("entry name must not be empty")
	}

	if _, err := uci.Edit(configPath, func(cfg *uci.Config) error {
		idx, err := findUniqueEntryIndex(cfg, kind, name)
		if err != nil {
			return err
		}
		if err := applyEntryPatch(&cfg.Sections[idx], kind, name, patch); err != nil {
			return err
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

func applyOptionalPatch(sec *uci.Section, key string, val *string) {
	if val == nil {
		return
	}
	trimmed := strings.TrimSpace(*val)
	if trimmed == "" {
		sec.Delete(key)
		return
	}
	sec.Set(key, trimmed)
}

func applyEntryPatch(sec *uci.Section, kind EntryKind, name string, patch EntryPatch) error {
	switch kind {
	case EntryProxy:
		if patch.URL != nil && patch.JSON != nil {
			return errors.New("cannot specify both --url and --json")
		}
		if patch.JSON != nil {
			if patch.InterfaceName != nil || patch.RoutingMark != nil || patch.IPVersion != nil || patch.DialerProxy != nil {
				return errors.New("--interface, --routing-mark, --ip-version, and --dialer-proxy apply only to URI mode; set them inside the JSON object")
			}
			rawJSON := strings.TrimSpace(*patch.JSON)
			if rawJSON == "" {
				return errors.New("--json value must not be empty")
			}
			if _, _, err := ExtractProxyObjectRoutingMark(rawJSON); err != nil {
				return fmt.Errorf("invalid proxy JSON object: %w", err)
			}
			sec.Set("mode", "object")
			sec.Set("proxy_link_object", rawJSON)
			sec.Delete("proxy_link_uri")
			return nil
		}
		if patch.URL != nil {
			rawURL := strings.TrimSpace(*patch.URL)
			if rawURL == "" {
				return errors.New("--url value must not be empty")
			}
			if _, err := uri.Parse(rawURL, uri.Options{Name: name, Warn: patch.Warn}); err != nil {
				return fmt.Errorf("invalid proxy URI: %w", err)
			}
			sec.Set("mode", "uri")
			sec.Set("proxy_link_uri", rawURL)
			sec.Delete("proxy_link_object")
		} else if sec.GetTrimmedOr("mode", "uri") == "object" {
			if patch.InterfaceName != nil || patch.RoutingMark != nil || patch.IPVersion != nil || patch.DialerProxy != nil {
				return errors.New("--interface, --routing-mark, --ip-version, and --dialer-proxy apply only to URI mode; edit proxy JSON instead")
			}
		}
		applyOptionalPatch(sec, "interface_name", patch.InterfaceName)
		applyOptionalPatch(sec, "routing_mark", patch.RoutingMark)
		applyOptionalPatch(sec, "ip_version", patch.IPVersion)
		applyOptionalPatch(sec, "dialer_proxy", patch.DialerProxy)
		return nil

	case EntryProvider:
		if patch.URL != nil {
			rawURL := strings.TrimSpace(*patch.URL)
			if rawURL == "" {
				return errors.New("--url value must not be empty")
			}
			sec.Set("subscription", rawURL)
		}
		applyOptionalPatch(sec, "proxy", patch.Proxy)
		applyOptionalPatch(sec, "update_interval", patch.UpdateInterval)
		applyOptionalPatch(sec, "header_hwid", patch.HeaderHWID)
		applyOptionalPatch(sec, "header_user_agent", patch.HeaderUserAgent)
		applyOptionalPatch(sec, "override_interface_name", patch.OverrideInterface)
		applyOptionalPatch(sec, "override_routing_mark", patch.OverrideRoutingMark)
		applyOptionalPatch(sec, "override_ip_version", patch.OverrideIPVersion)
		applyOptionalPatch(sec, "override_tfo", patch.OverrideTFO)
		applyOptionalPatch(sec, "override_reality_mlkem768", patch.OverrideRealityMLKEM768)
		applyOptionalPatch(sec, "override_dialer_proxy", patch.OverrideDialerProxy)
		return nil

	case EntryGroup:
		applyOptionalPatch(sec, "group_type", patch.GroupType)
		applyOptionalPatch(sec, "strategy", patch.Strategy)
		applyOptionalPatch(sec, "default_selected", patch.DefaultSelected)
		applyListDelta(sec, "proxies", patch.AddProxies, false)
		applyListDelta(sec, "proxies", patch.RemoveProxies, true)
		applyListDelta(sec, "providers", patch.AddProviders, false)
		applyListDelta(sec, "providers", patch.RemoveProviders, true)
		return nil

	case EntryInbound:
		if patch.ClearAuth && (len(patch.AddAuth) > 0 || len(patch.RemoveAuth) > 0) {
			return errors.New("cannot combine --clear-auth with --add-auth or --remove-auth")
		}
		applyOptionalPatch(sec, "type", patch.Type)
		if patch.Port != nil {
			sec.Set("port", strconv.Itoa(*patch.Port))
		}
		applyOptionalPatch(sec, "exit_rule", patch.ExitRule)
		if patch.ClearAuth {
			sec.Delete("authentication")
		} else {
			applyListDelta(sec, "authentication", patch.AddAuth, false)
			applyListDelta(sec, "authentication", patch.RemoveAuth, true)
		}
		return nil

	default:
		return fmt.Errorf("unsupported entry kind %q", kind)
	}
}

// ShowEntry returns a redacted detail view for the section matching kind and name.
func ShowEntry(configPath string, kind EntryKind, name string) (EntryDetail, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return EntryDetail{}, errors.New("entry name must not be empty")
	}
	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		return EntryDetail{}, err
	}
	idx, err := findUniqueEntryIndex(cfg, kind, name)
	if err != nil {
		return EntryDetail{}, err
	}
	sec := &cfg.Sections[idx]
	kindIdx := 0
	for i := 0; i < idx; i++ {
		if cfg.Sections[i].Type == string(kind) {
			kindIdx++
		}
	}
	detail := EntryDetail{
		Kind:    kind,
		Name:    name,
		Enabled: sec.GetBoolOr("enabled", true),
		Ref:     sectionRef(kind, sec, kindIdx),
	}
	addField := func(key, value string) {
		if value != "" {
			detail.Fields = append(detail.Fields, EntryKV{Key: key, Value: value})
		}
	}
	switch kind {
	case EntryProxy:
		mode := sec.GetTrimmedOr("mode", "uri")
		addField("mode", mode)
		addField("summary", describeEntry(kind, sec))
		if mode == "uri" {
			addField("interface_name", sec.GetTrimmedOr("interface_name", ""))
			addField("routing_mark", sec.GetTrimmedOr("routing_mark", ""))
			addField("ip_version", sec.GetTrimmedOr("ip_version", ""))
			addField("dialer_proxy", sec.GetTrimmedOr("dialer_proxy", ""))
		}
		keys, _ := keysForRouteTarget(RouteProxy)
		detail.Routes = readRouteRuleSet(sec, keys)
	case EntryProvider:
		addField("source", describeEntry(kind, sec))
		addField("proxy", sec.GetTrimmedOr("proxy", ""))
		addField("update_interval", sec.GetTrimmedOr("update_interval", ""))
		addField("header_hwid", sec.GetTrimmedOr("header_hwid", ""))
		addField("header_user_agent", sec.GetTrimmedOr("header_user_agent", ""))
		addField("override_interface_name", sec.GetTrimmedOr("override_interface_name", ""))
		addField("override_routing_mark", sec.GetTrimmedOr("override_routing_mark", ""))
		addField("override_ip_version", sec.GetTrimmedOr("override_ip_version", ""))
		addField("override_tfo", sec.GetTrimmedOr("override_tfo", ""))
		addField("override_reality_mlkem768", sec.GetTrimmedOr("override_reality_mlkem768", ""))
		addField("override_dialer_proxy", sec.GetTrimmedOr("override_dialer_proxy", ""))
		if sec.GetTrimmedOr("header_authorization", "") != "" {
			addField("header_authorization", "<redacted>")
		}
	case EntryGroup:
		addField("group_type", sec.GetTrimmedOr("group_type", ""))
		addField("strategy", sec.GetTrimmedOr("strategy", ""))
		addField("default_selected", sec.GetTrimmedOr("default_selected", ""))
		detail.Proxies = sec.GetList("proxies")
		detail.Providers = sec.GetList("providers")
		keys, _ := keysForRouteTarget(RouteGroup)
		detail.Routes = readRouteRuleSet(sec, keys)
	case EntryInbound:
		addField("type", sec.GetTrimmedOr("type", "mixed"))
		addField("port", sec.GetTrimmedOr("port", strconv.Itoa(defaults.InboundPort)))
		addField("exit_rule", sec.GetTrimmedOr("exit_rule", defaults.InboundExitRule))
		addField("auth_users", strconv.Itoa(len(sec.GetList("authentication"))))
	}
	return detail, nil
}

// ReorderEntries reorders all sections of kind (EntryProxy or EntryGroup) in place
// according to either 1-based ids or unique names. Exactly one of ids or names must
// be provided and must contain every section of kind exactly once.
func ReorderEntries(configPath string, kind EntryKind, ids []int, names []string) error {
	if kind != EntryProxy && kind != EntryGroup {
		return fmt.Errorf("reordering is only supported for %s and %s", EntryProxy, EntryGroup)
	}
	if (len(ids) > 0) == (len(names) > 0) {
		return errors.New("specify exactly one of --ids or --names")
	}

	if _, err := uci.Edit(configPath, func(cfg *uci.Config) error {
		var slots []int
		for i := range cfg.Sections {
			if cfg.Sections[i].Type == string(kind) {
				slots = append(slots, i)
			}
		}
		if len(slots) == 0 {
			return fmt.Errorf("no %s entries found", kind)
		}

		reordered := make([]uci.Section, len(slots))
		if len(ids) > 0 {
			if len(ids) != len(slots) {
				return fmt.Errorf("expected %d ID(s) to match existing %s entries, got %d", len(slots), kind, len(ids))
			}
			seen := make(map[int]struct{}, len(slots))
			for pos, id := range ids {
				if id < 1 || id > len(slots) {
					return fmt.Errorf("index %d out of range (1..%d)", id, len(slots))
				}
				if _, dup := seen[id]; dup {
					return fmt.Errorf("duplicate index %d", id)
				}
				seen[id] = struct{}{}
				reordered[pos] = cfg.Sections[slots[id-1]]
			}
		} else {
			if len(names) != len(slots) {
				return fmt.Errorf("expected %d name(s) to match existing %s entries, got %d", len(slots), kind, len(names))
			}
			byName := make(map[string]uci.Section, len(slots))
			for _, slot := range slots {
				sec := cfg.Sections[slot]
				secName := strings.TrimSpace(sec.GetOr("name", ""))
				if secName == "" {
					return fmt.Errorf("cannot reorder by --names: unnamed %s section exists (use --ids)", kind)
				}
				if _, dup := byName[secName]; dup {
					return fmt.Errorf("cannot reorder by --names: duplicate %s name %q (use --ids)", kind, secName)
				}
				byName[secName] = sec
			}
			seen := make(map[string]struct{}, len(slots))
			for pos, rawName := range names {
				name := strings.TrimSpace(rawName)
				sec, ok := byName[name]
				if !ok {
					return fmt.Errorf("%s entry %q not found", kind, name)
				}
				if _, dup := seen[name]; dup {
					return fmt.Errorf("duplicate %s name %q", kind, name)
				}
				seen[name] = struct{}{}
				reordered[pos] = sec
			}
		}

		for i, slot := range slots {
			cfg.Sections[slot] = reordered[i]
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

func findUniqueEntryIndex(cfg *uci.Config, kind EntryKind, name string) (int, error) {
	match := -1
	for i := range cfg.Sections {
		sec := &cfg.Sections[i]
		if sec.Type != string(kind) {
			continue
		}
		if strings.TrimSpace(sec.GetOr("name", "")) != name {
			continue
		}
		if match >= 0 {
			return -1, fmt.Errorf("multiple %s sections share name %q; fix duplicates before modifying", kind, name)
		}
		match = i
	}
	if match < 0 {
		return -1, fmt.Errorf("%s entry %q not found", kind, name)
	}
	return match, nil
}

func sectionRef(kind EntryKind, sec *uci.Section, index int) string {
	if !sec.Anonymous && sec.Name != "" {
		return sec.Name
	}
	return fmt.Sprintf("@%s[%d]", kind, index)
}

func describeEntry(kind EntryKind, sec *uci.Section) string {
	switch kind {
	case EntryProxy:
		mode := sec.GetTrimmedOr("mode", "uri")
		if mode == "object" {
			return "object"
		}
		rawURI := strings.TrimSpace(sec.GetOr("proxy_link_uri", ""))
		if scheme, _, ok := strings.Cut(rawURI, "://"); ok && scheme != "" {
			return fmt.Sprintf("uri (%s://)", strings.ToLower(scheme))
		}
		return "uri"

	case EntryProvider:
		rawURL := strings.TrimSpace(sec.GetOr("subscription", ""))
		if rawURL == "" {
			return "-"
		}
		u, err := url.Parse(rawURL)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return "<invalid url>"
		}
		return u.Scheme + "://" + u.Host

	case EntryGroup:
		groupType := sec.GetTrimmedOr("group_type", "-")
		proxies := len(sec.GetListOrFields("proxies"))
		providers := len(sec.GetListOrFields("providers"))
		return fmt.Sprintf("%s (proxies:%d, providers:%d)", groupType, proxies, providers)

	case EntryInbound:
		typ := sec.GetTrimmedOr("type", "mixed")
		port := sec.GetTrimmedOr("port", strconv.Itoa(defaults.InboundPort))
		exitRule := sec.GetTrimmedOr("exit_rule", defaults.InboundExitRule)
		if authCount := len(sec.GetList("authentication")); authCount > 0 {
			return fmt.Sprintf("%s :%s -> %s (auth:%d)", typ, port, exitRule, authCount)
		}
		return fmt.Sprintf("%s :%s -> %s", typ, port, exitRule)

	default:
		return "-"
	}
}

func collectReferenceWarnings(cfg *uci.Config, removedKind EntryKind, name string) []string {
	var warnings []string
	checkOpt := func(secType string, sec *uci.Section, key string) {
		if strings.TrimSpace(sec.GetOr(key, "")) != name {
			return
		}
		warnings = append(warnings, fmt.Sprintf("%s %q still references %q in %s", secType, sectionLabel(sec), name, key))
	}
	checkList := func(secType string, sec *uci.Section, key string) {
		if !slices.Contains(sec.GetListOrFields(key), name) {
			return
		}
		warnings = append(warnings, fmt.Sprintf("%s %q still references %q in %s", secType, sectionLabel(sec), name, key))
	}

	for _, sec := range cfg.SectionsByType("proxy_group") {
		if removedKind == EntryGroup && strings.TrimSpace(sec.GetOr("name", "")) == name {
			continue
		}
		if removedKind == EntryProvider {
			checkList("proxy_group", &sec, "providers")
		} else {
			checkList("proxy_group", &sec, "proxies")
		}
	}
	for _, sec := range cfg.SectionsByType("proxies") {
		if removedKind == EntryProxy && strings.TrimSpace(sec.GetOr("name", "")) == name {
			continue
		}
		checkOpt("proxies", &sec, "dialer_proxy")
	}
	for _, sec := range cfg.SectionsByType("proxy_provider") {
		if removedKind == EntryProvider && strings.TrimSpace(sec.GetOr("name", "")) == name {
			continue
		}
		checkOpt("proxy_provider", &sec, "override_dialer_proxy")
		checkOpt("proxy_provider", &sec, "proxy")
	}
	for _, secName := range []string{"block_rules", "direct_rules"} {
		if sec, ok := cfg.Section(secName); ok {
			checkOpt(secName, sec, "proxy")
		}
	}
	for _, sec := range cfg.SectionsByType("inbound") {
		if removedKind == EntryInbound && strings.TrimSpace(sec.GetOr("name", "")) == name {
			continue
		}
		checkOpt("inbound", &sec, "exit_rule")
	}
	return warnings
}

func sectionLabel(sec *uci.Section) string {
	if name := strings.TrimSpace(sec.GetOr("name", "")); name != "" {
		return name
	}
	if !sec.Anonymous && sec.Name != "" {
		return sec.Name
	}
	return "<unnamed>"
}
