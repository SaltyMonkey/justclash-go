package resources

import (
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// LoadBaseURL reads settings.mihomo_rulesets_files_download_url from configPath,
// falling back to defaults.MihomoRulesetsURL.
func LoadBaseURL(configPath string) string {
	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		return defaults.MihomoRulesetsURL
	}
	settings, ok := cfg.Section("settings")
	if !ok {
		return defaults.MihomoRulesetsURL
	}
	if v := strings.TrimSpace(settings.GetOr("mihomo_rulesets_files_download_url", "")); v != "" {
		return v
	}
	return defaults.MihomoRulesetsURL
}
