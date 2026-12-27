package defaults

import (
	"strconv"
	"testing"
)

func lookupOption(opts []OptionKV, key string) (string, bool) {
	for _, opt := range opts {
		if opt.Key == key {
			return opt.Value, true
		}
	}
	return "", false
}

func TestEmbeddedCLIDefaults(t *testing.T) {
	checks := []struct {
		section string
		opts    []OptionKV
		key     string
		want    string
	}{
		{"proxy", ProxyOptions, "list_update_interval", strconv.Itoa(RulesetInterval)},
		{"proxy", ProxyOptions, "size_limit", strconv.Itoa(SizeLimitBytes)},
		{"provider", ProviderOptions, "proxy", Proxy},
		{"provider", ProviderOptions, "update_interval", strconv.Itoa(ProviderUpdateInterval)},
		{"provider", ProviderOptions, "size_limit", strconv.Itoa(SizeLimitBytes)},
		{"provider", ProviderOptions, "health_check_url", HealthCheckURL},
		{"provider", ProviderOptions, "health_check_expected_status", HealthCheckResult},
		{"provider", ProviderOptions, "health_check_interval", strconv.Itoa(HealthCheckInterval)},
		{"provider", ProviderOptions, "health_check_timeout", strconv.Itoa(HealthCheckTimeout)},
		{"group", GroupOptions, "max_failed_times", strconv.Itoa(HealthCheckMaxFailed)},
		{"group", GroupOptions, "check_url", HealthCheckURL},
		{"group", GroupOptions, "expected_status", HealthCheckResult},
		{"group", GroupOptions, "check_interval", strconv.Itoa(GroupHealthCheckInterval)},
		{"group", GroupOptions, "check_timeout", strconv.Itoa(HealthCheckTimeout)},
		{"group", GroupOptions, "list_update_interval", strconv.Itoa(RulesetInterval)},
		{"group", GroupOptions, "size_limit", strconv.Itoa(SizeLimitBytes)},
	}
	for _, tc := range checks {
		if v, ok := lookupOption(tc.opts, tc.key); !ok || v != tc.want {
			t.Errorf("%s.%s = (%q, %v), want %q", tc.section, tc.key, v, ok, tc.want)
		}
	}
}
