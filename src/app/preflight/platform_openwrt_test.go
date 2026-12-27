package preflight

import (
	"slices"
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestNetworkRequirements(t *testing.T) {
	for _, tc := range []struct {
		name, dns, nft, port string
		tools                []string
		wantPort             int
	}{
		{"disabled", "0", "0", "9001", nil, 0},
		{"dns only", "1", "0", "9001", []string{"uci"}, 0},
		{"firewall only", "0", "1", "", []string{"nft"}, defaults.TProxyPort},
		{"both", "1", "1", "9001", []string{"uci", "nft"}, 9001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := &uci.Section{Options: map[string]string{
				"dnsmasq_apply_changes": tc.dns,
				"nft_apply_changes":     tc.nft,
			}}
			proxy := &uci.Section{Options: map[string]string{"tproxy_port": tc.port}}
			tools, port := NetworkRequirements(settings, proxy)
			if !slices.Equal(tools, tc.tools) || port != tc.wantPort {
				t.Fatalf("got (%v, %d), want (%v, %d)", tools, port, tc.tools, tc.wantPort)
			}
		})
	}
}
