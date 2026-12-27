package openwrt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	dnsmasq "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/dnsmasq"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// InspectDNSMasqState reports whether JustClash manages each DNSMasq section.
func InspectDNSMasqState(dhcpConfigPath string) string {
	if dhcpConfigPath == "" {
		dhcpConfigPath = filepath.Join(paths.EtcConfigDir, dnsmasq.DefaultPackage)
	}
	cfg, err := uci.ParseFile(dhcpConfigPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Sprintf("%s (absent)\n", dhcpConfigPath)
		}
		return fmt.Sprintf("error reading %s: %v\n", dhcpConfigPath, err)
	}
	sections := cfg.SectionsByType("dnsmasq")
	if len(sections) == 0 {
		return "(no dnsmasq sections found)\n"
	}

	var b strings.Builder
	appliedKey := dnsmasq.DefaultPrefix + "_applied"
	serverKey := dnsmasq.DefaultPrefix + "_applied_server"
	anonIdx := 0
	for i := range sections {
		sec := &sections[i]
		label := dnsmasq.DefaultPackage + "." + sec.Name
		if sec.Anonymous {
			label = fmt.Sprintf("%s.@dnsmasq[%d]", dnsmasq.DefaultPackage, anonIdx)
			anonIdx++
		}
		applied := sec.GetTrimmedOr(appliedKey, "0")
		if applied == "1" {
			upstream := sec.GetTrimmedOr(serverKey, "-")
			fmt.Fprintf(&b, "  %s: applied=1 (upstream=%s)\n", label, upstream)
		} else {
			fmt.Fprintf(&b, "  %s: applied=%s\n", label, applied)
		}
	}
	return b.String()
}
