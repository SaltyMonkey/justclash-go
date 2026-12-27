package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// FilteredUCIHash hashes only UCI sections and options that affect the generated Mihomo config.json,
// ignoring runtime-only settings such as wait_for_wan, cron, GOGC/GOMEMLIMIT, and most nft_* flags.
func FilteredUCIHash(cfg *uci.Config) (string, error) {
	if cfg == nil {
		return "", errors.New("UCI configuration is nil")
	}
	h := sha256.New()
	for i := range cfg.Sections {
		sec := &cfg.Sections[i]
		_, _ = fmt.Fprintf(h, "[%s:%s:%t]\n", sec.Type, sec.Name, sec.Anonymous)
		keys := make([]string, 0, len(sec.Options)+len(sec.Lists))
		seen := make(map[string]struct{}, len(sec.Options)+len(sec.Lists))
		for k := range sec.Options {
			if isIgnoredForConfigHash(sec, k) {
				continue
			}
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
		for k := range sec.Lists {
			if isIgnoredForConfigHash(sec, k) {
				continue
			}
			if _, dup := seen[k]; !dup {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, k := range keys {
			if v, ok := sec.Options[k]; ok {
				_, _ = fmt.Fprintf(h, "o:%s=%q\n", k, v)
			}
			if list, ok := sec.Lists[k]; ok {
				_, _ = fmt.Fprintf(h, "l:%s=%q\n", k, list)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func isIgnoredForConfigHash(sec *uci.Section, key string) bool {
	if sec.Type != "main" || sec.Name != "settings" {
		return false
	}
	switch key {
	case "ipv6_enabled", "nft_quic_mode",
		"mihomo_geoip_url", "mihomo_geosite_url",
		"mihomo_dashboard_zashboard_url", "mihomo_dashboard_metacubexd_url", "mihomo_dashboard_yacd_meta_url":
		return false
	default:
		return true
	}
}
