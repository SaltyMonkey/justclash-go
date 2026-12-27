package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// ValidateFile parses and validates the UCI configuration file at configPath.
func ValidateFile(configPath string) ([]string, error) {
	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		return nil, err
	}
	return Validate(cfg), nil
}

type validationSections struct {
	settings    *uci.Section
	proxy       *uci.Section
	blockRules  *uci.Section
	directRules *uci.Section

	providers []*uci.Section
	inbounds  []*uci.Section
	proxies   []*uci.Section
	groups    []*uci.Section
}

func collectValidationSections(cfg *uci.Config) validationSections {
	var s validationSections
	for i := range cfg.Sections {
		sec := &cfg.Sections[i]
		// Match Config.Section's first named occurrence independently of type.
		if !sec.Anonymous {
			switch {
			case sec.Name == "settings" && s.settings == nil:
				s.settings = sec
			case sec.Name == "proxy" && s.proxy == nil:
				s.proxy = sec
			case sec.Name == "block_rules" && s.blockRules == nil:
				s.blockRules = sec
			case sec.Name == "direct_rules" && s.directRules == nil:
				s.directRules = sec
			}
		}

		switch sec.Type {
		case "proxy_provider":
			s.providers = append(s.providers, sec)
		case "inbound":
			s.inbounds = append(s.inbounds, sec)
		case "proxies":
			s.proxies = append(s.proxies, sec)
		case "proxy_group":
			s.groups = append(s.groups, sec)
		}
	}
	return s
}

// Validate checks all supported JustClash UCI sections and returns a list of validation errors.
func Validate(cfg *uci.Config) []string {
	var v validator
	if cfg == nil {
		return []string{"UCI configuration is nil"}
	}

	s := collectValidationSections(cfg)
	if s.settings != nil {
		v.validateMain(s.settings)
	} else {
		v.add("missing required section: main 'settings'")
	}

	if s.proxy != nil {
		v.validateProxy(s.proxy)
	} else {
		v.add("missing required section: proxy 'proxy'")
	}

	if s.blockRules != nil {
		v.validateBlockRules(s.blockRules)
	}
	if s.directRules != nil {
		v.validateDirectRules(s.directRules)
	}
	for _, sec := range s.providers {
		v.validateProxyProvider(sec)
	}
	for _, sec := range s.inbounds {
		v.validateInbound(sec)
	}
	for _, sec := range s.proxies {
		v.validateProxies(sec)
	}
	for _, sec := range s.groups {
		v.validateProxyGroup(sec)
	}

	v.checkUniqueNames(s.inbounds, "inbound")
	v.checkUniqueNames(s.providers, "proxy_provider")
	// TODO Check for provider name collisions when Mihomo creates an
	// implicit provider for a group with explicit proxies.
	outboundSecs := append(s.proxies, s.groups...)
	v.checkUniqueNames(outboundSecs, "proxies/proxy_group")
	v.checkReservedNames(outboundSecs, "proxies/proxy_group")
	v.checkPortCollisions(&s)

	return v.errs
}

// ParseRoutingMark parses a positive 31-bit decimal or 0x-prefixed hex routing mark.
func ParseRoutingMark(value string) (uint32, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, errors.New("empty routing mark")
	}

	var parsed uint64
	var err error
	if strings.HasPrefix(value, "0x") || strings.HasPrefix(value, "0X") {
		hexPart := value[2:]
		if hexPart == "" {
			return 0, fmt.Errorf("invalid hex routing mark %q", value)
		}
		parsed, err = strconv.ParseUint(hexPart, 16, 32)
	} else {
		for i := range len(value) {
			if value[i] < '0' || value[i] > '9' {
				return 0, fmt.Errorf("invalid routing mark %q", value)
			}
		}
		parsed, err = strconv.ParseUint(value, 10, 32)
	}
	if err != nil || parsed < 1 || parsed > 2147483647 {
		return 0, fmt.Errorf("routing mark %q must be between 1 and 2147483647", value)
	}
	return uint32(parsed), nil
}

// ValidateRoutingMarkBits checks range and ensures reserved JustClash fwmark bits 0x4/0x80 are unset.
func ValidateRoutingMarkBits(value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	mark, err := ParseRoutingMark(value)
	if err != nil {
		return err
	}
	reserved := uint32(defaults.NFTableFwmarkFinal | defaults.NFTableFwmarkProxy)
	if mark&reserved != 0 {
		return fmt.Errorf("routing mark %q overlaps reserved "+constants.DisplayName+" flags 0x4/0x80", value)
	}
	return nil
}

type validator struct {
	errs []string
}

func (v *validator) add(format string, args ...any) {
	v.errs = append(v.errs, fmt.Sprintf(format, args...))
}

func (v *validator) checkOpt(sec *uci.Section, label, key string, fn func(string) error) {
	val, ok := sec.Get(key)
	if !ok || val == "" {
		return
	}
	if err := fn(val); err != nil {
		v.add("invalid option %s.%s: %v", label, key, err)
	}
}

func (v *validator) checkList(sec *uci.Section, label, key string, fn func(string) error) {
	for _, item := range sec.GetList(key) {
		if err := fn(item); err != nil {
			v.add("invalid list entry %s.%s=%q: %v", label, key, item, err)
		}
	}
}

// Some UCI options allow either a single whitespace-delimited option or a list (e.g. tproxy_input_interfaces).
func (v *validator) checkListOrFields(sec *uci.Section, label, key string, fn func(string) error) {
	for _, tok := range sec.GetListOrFields(key) {
		if err := fn(tok); err != nil {
			v.add("invalid option %s.%s (%q): %v", label, key, tok, err)
		}
	}
}

func (v *validator) checkUniqueNames(sections []*uci.Section, scope string) {
	seen := make(map[string]struct{}, len(sections))
	for _, sec := range sections {
		name := strings.TrimSpace(sec.GetOr("name", ""))
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			v.add("duplicate name %q in %s sections", name, scope)
			continue
		}
		seen[name] = struct{}{}
	}
}

var reservedOutboundNames = map[string]struct{}{
	"DIRECT":      {},
	"REJECT":      {},
	"REJECT-DROP": {},
	"PASS":        {},
	"PASS-RULE":   {},
	"COMPATIBLE":  {},
	"GLOBAL":      {},
}

func (v *validator) checkReservedNames(sections []*uci.Section, scope string) {
	for _, sec := range sections {
		name := strings.TrimSpace(sec.GetOr("name", ""))
		if name == "" {
			continue
		}
		if _, reserved := reservedOutboundNames[strings.ToUpper(name)]; reserved {
			v.add("reserved Mihomo name %q is not allowed in %s sections", name, scope)
		}
	}
}

func (v *validator) checkPortCollisions(s *validationSections) {
	used := make(map[int]string)
	register := func(port int, owner string) {
		if port < 1 || port > 65535 {
			return
		}
		if prev, dup := used[port]; dup {
			v.add("port collision: %s conflicts with %s on port %d", owner, prev, port)
			return
		}
		used[port] = owner
	}

	nftApply := s.settings != nil && s.settings.GetBoolOr("nft_apply_changes", defaults.NFTApplyChanges)
	if s.proxy != nil {
		register(s.proxy.GetIntOr("dns_listen_port", defaults.DNSListenPort), "proxy.dns_listen_port")
		if nftApply {
			register(s.proxy.GetIntOr("tproxy_port", defaults.TProxyPort), "proxy.tproxy_port")
		}
	}
	register(defaults.ExternalControllerPort, "external-controller")

	for _, sec := range s.inbounds {
		if !sec.GetBoolOr("enabled", true) {
			continue
		}
		name := strings.TrimSpace(sec.GetOr("name", ""))
		if name == "" {
			continue
		}
		register(sec.GetIntOr("port", defaults.InboundPort), fmt.Sprintf("inbound %q", name))
	}
}
