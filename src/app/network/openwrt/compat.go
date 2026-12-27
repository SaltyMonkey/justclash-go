package openwrt

import (
	"errors"
	"os"
	"strings"
)

// CompatFixes runs once before the initial apply to avoid filtering bridged traffic twice.
func (m *Manager) CompatFixes() {
	changed, err := disableBridgeHooks(
		"/proc/sys/net/bridge/bridge-nf-call-iptables",
		"/proc/sys/net/bridge/bridge-nf-call-ip6tables",
	)
	if err != nil {
		m.log.Warnf("Could not disable bridge netfilter hooks: %v", err)
	} else if changed {
		m.log.Info("Disabled bridge netfilter hooks (bridge-nf-call-iptables/ip6tables)")
	}
}

func disableBridgeHooks(ipv4Path, ipv6Path string) (bool, error) {
	var changed bool
	var errs []error
	for _, path := range []string{ipv4Path, ipv6Path} {
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if strings.TrimSpace(string(raw)) != "1" {
			continue
		}
		if err := os.WriteFile(path, []byte("0"), 0o644); err != nil {
			errs = append(errs, err)
			continue
		}
		changed = true
	}
	return changed, errors.Join(errs...)
}
