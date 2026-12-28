package preflight

import (
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// DefaultConflictServices returns init script paths for DPI/proxy tools known to conflict with JustClash.
func DefaultConflictServices() []string {
	return []string{
		paths.ZapretInitdPath,
		paths.Zapret2InitdPath,
		paths.ByeDPIInitdPath,
		paths.YoutubeUnblockInitPath,
		paths.B4InitdPath,
		paths.AetherInitdPath,
		paths.PodkopInitdPath,
		paths.TachyonInitdPath,
		paths.ForkopInitdPath,
		paths.Passwall2InitdPath,
		paths.SingBoxInitdPath,
		paths.NikkiInitdPath,
		paths.NetshiftInitdPath,
	}
}

// NetworkRequirements returns the tools and TProxy port to check on OpenWrt.
// A zero port skips both collision and occupancy checks.
func NetworkRequirements(settings, proxy *uci.Section) (tools []string, tproxyPort int) {
	if settings.GetBoolOr("dnsmasq_apply_changes", defaults.DNSMasqApplyChanges) {
		tools = append(tools, "uci")
	}
	if settings.GetBoolOr("nft_apply_changes", defaults.NFTApplyChanges) {
		tools = append(tools, "nft")
		tproxyPort = proxy.GetIntOr("tproxy_port", defaults.TProxyPort)
	}
	return tools, tproxyPort
}
