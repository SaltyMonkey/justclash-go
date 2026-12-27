package core

import (
	"fmt"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// LoadSourceConfig reads Mihomo update settings from configPath with built-in defaults.
func LoadSourceConfig(configPath string) SourceConfig {
	cfg := SourceConfig{
		SourceType: defaults.MihomoSourceCore,
		Channel:    defaults.MihomoUpdateChannel,
		Repository: defaults.MihomoGitHubRepo,
	}

	parsed, err := uci.ParseFile(configPath)
	if err != nil {
		return cfg
	}
	settings, ok := parsed.Section("settings")
	if !ok {
		return cfg
	}
	if v := strings.TrimSpace(settings.GetOr("mihomo_core_source_type", "")); v != "" {
		cfg.SourceType = v
	}
	cfg.CustomURL = strings.TrimSpace(settings.GetOr("mihomo_custom_core_url", ""))
	if v := strings.TrimSpace(settings.GetOr("mihomo_github_channel", "")); v != "" {
		cfg.Channel = v
	}
	if v := strings.TrimSpace(settings.GetOr("mihomo_github_repo", "")); v != "" {
		cfg.Repository = v
	}
	return cfg
}

// DetectArch maps an OpenWrt OPENWRT_ARCH string to the Mihomo release arch label.
func DetectArch(openwrtArch string) (string, error) {
	switch {
	case strings.HasPrefix(openwrtArch, "aarch64_"):
		return "arm64", nil
	case strings.HasPrefix(openwrtArch, "mips_"):
		if strings.Contains(openwrtArch, "hardfloat") {
			return "mips-hardfloat", nil
		}
		return "mips-softfloat", nil
	case strings.HasPrefix(openwrtArch, "mipsel_"):
		if strings.Contains(openwrtArch, "hardfloat") {
			return "mipsle-hardfloat", nil
		}
		return "mipsle-softfloat", nil
	case strings.HasPrefix(openwrtArch, "mips64_"):
		return "mips64", nil
	case strings.HasPrefix(openwrtArch, "mips64el_"):
		return "mips64le", nil
	case openwrtArch == "x86_64":
		return "amd64", nil
	case strings.HasPrefix(openwrtArch, "i386_"):
		return "386", nil
	case strings.HasPrefix(openwrtArch, "riscv64_"):
		return "riscv64", nil
	case strings.HasPrefix(openwrtArch, "loongarch64_"):
		return "loong64-abi2", nil
	case strings.Contains(openwrtArch, "_neon-vfp"):
		return "armv7", nil
	case strings.Contains(openwrtArch, "_neon") || strings.Contains(openwrtArch, "_vfp"):
		return "armv6", nil
	case strings.HasPrefix(openwrtArch, "arm_"):
		return "armv5", nil
	default:
		return "", fmt.Errorf("unsupported OpenWrt architecture: %q", openwrtArch)
	}
}
