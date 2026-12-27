package defaults

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
)

//go:embed cli_defaults.json
var cliDefaultsJSON []byte

// OptionKV holds a default UCI option key/value pair written in deterministic order.
type OptionKV struct {
	Key   string
	Value string
}

type cliDefaultsSchema struct {
	Proxy    map[string]string `json:"proxy"`
	Provider map[string]string `json:"provider"`
	Group    map[string]string `json:"group"`
}

var (
	proxyDefaultOrder = []string{
		"enabled",
		"mode",
		"ip_version",
		"use_proxy_for_list_update",
		"list_update_interval",
		"size_limit",
	}
	providerDefaultOrder = []string{
		"enabled",
		"proxy",
		"override_ip_version",
		"override_reality_mlkem768",
		"update_interval",
		"size_limit",
		"header_hwid",
		"header_user_agent",
		"health_check",
		"health_check_url",
		"health_check_expected_status",
		"health_check_interval",
		"health_check_timeout",
		"health_check_lazy",
	}
	groupDefaultOrder = []string{
		"enabled",
		"group_type",
		"max_failed_times",
		"check_url",
		"expected_status",
		"check_interval",
		"check_timeout",
		"lazy",
		"use_proxy_group_for_list_update",
		"list_update_interval",
		"size_limit",
	}

	// ProxyOptions is loaded from embedded cli_defaults.json for proxies sections.
	ProxyOptions []OptionKV
	// ProviderOptions is loaded from embedded cli_defaults.json for proxy_provider sections.
	ProviderOptions []OptionKV
	// GroupOptions is loaded from embedded cli_defaults.json for proxy_group sections.
	GroupOptions []OptionKV
	// InboundOptions mirrors luci-app-justclash pages/inbounds.js defaults for inbound sections.
	InboundOptions = []OptionKV{
		{Key: "enabled", Value: "1"},
		{Key: "type", Value: "mixed"},
		{Key: "exit_rule", Value: InboundExitRule},
	}
)

func init() {
	var raw cliDefaultsSchema
	if err := json.Unmarshal(cliDefaultsJSON, &raw); err != nil {
		panic(fmt.Sprintf("decode embedded cli_defaults.json: %v", err))
	}
	ProxyOptions = buildOrderedOptions("proxy", raw.Proxy, proxyDefaultOrder)
	ProviderOptions = buildOrderedOptions("provider", raw.Provider, providerDefaultOrder)
	GroupOptions = buildOrderedOptions("group", raw.Group, groupDefaultOrder)
}

func buildOrderedOptions(section string, values map[string]string, order []string) []OptionKV {
	if len(values) != len(order) {
		panic(fmt.Sprintf("cli_defaults.json %s has %d keys, expected %d", section, len(values), len(order)))
	}
	out := make([]OptionKV, 0, len(order))
	for _, key := range order {
		val, ok := values[key]
		if !ok {
			panic(fmt.Sprintf("cli_defaults.json %s missing key %q", section, key))
		}
		out = append(out, OptionKV{Key: key, Value: val})
	}
	return out
}
