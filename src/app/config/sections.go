package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	schedule "github.com/SaltyMonkey/justclash-go/src/app/schedule"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func (v *validator) validateMain(sec *uci.Section) {
	const label = "main"
	for _, k := range []string{
		"ipv6_enabled",
		"nft_ipv6_reject_forwarded",
		"wait_for_wan",
		"delayed_boot",
		"nft_apply_changes",
		"dnsmasq_apply_changes",
		"mihomo_persistent_ext_rules",
		"mihomo_persistent_cache",
		"mihomo_autorestart",
		"mihomo_service_data_autoupdate",
		"mihomo_scheduled_work",
		"mihomo_scheduled_bypass",
		"config_autobackup",
		"mihomo_disable_system_ca",
		"mihomo_disable_embed_ca",
	} {
		v.checkOpt(sec, label, k, checkFlag)
	}
	for _, k := range []string{
		"wait_for_wan_max",
		"delayed_boot_value",
		"mihomo_mem_limit",
		"mihomo_gogc",
		"mihomo_gomaxprocs",
	} {
		v.checkOpt(sec, label, k, checkUint)
	}
	v.checkOpt(sec, label, "pbr_priority", func(s string) error { return checkIntRange(s, 1, 32766) })
	v.checkOpt(sec, label, "config_backup_dir", schedule.ValidateBackupDir)
	v.checkOpt(sec, label, "config_backup_keep", func(s string) error { return checkIntRange(s, 1, 100) })
	v.checkListOrFields(sec, label, "tproxy_input_interfaces", checkNetwork)
	v.checkListOrFields(sec, label, "nft_ports_exclude", checkPort)
	v.checkListOrFields(sec, label, "nft_ports_exclude_router", checkPort)
	v.checkListOrFields(sec, label, "nft_mac_exclude", checkMAC)
	v.checkListOrFields(sec, label, "nft_ips_exclude", checkIPOrCIDR)
	v.checkListOrFields(sec, label, "nft_skuid_exclude_router", checkUIDOrUser)
	v.checkOpt(sec, label, "nft_quic_mode", checkEnum("BY RULES", "DROP", "DROP IN CORE"))
	v.checkOpt(sec, label, "nft_dot_mode", checkEnum("BY RULES", "DROP"))
	v.checkOpt(sec, label, "nft_dot_quic_mode", checkEnum("BY RULES", "DROP"))
	v.checkOpt(sec, label, "nft_doh_mode", checkEnum("BY RULES", "DROP"))
	v.checkOpt(sec, label, "nft_dns_mode", checkEnum("BY RULES", "DROP", "HIJACK"))
	v.checkOpt(sec, label, "nft_excluded_hijack_dns_port", checkPort)
	v.checkListOrFields(sec, label, "nft_excluded_hijack_dns_interfaces", checkNetwork)
	v.checkOpt(sec, label, "nft_ntp_mode", checkEnum("BY RULES", "DROP", "DIRECT"))
	v.checkOpt(sec, label, "nft_ntp_mode_router", checkEnum("BY RULES", "DROP", "DIRECT"))
	v.checkOpt(sec, label, "mihomo_core_source_type", checkEnum("github", "custom"))
	v.checkOpt(sec, label, "mihomo_github_channel", checkEnum("stable", "alpha"))
	v.checkOpt(sec, label, "mihomo_custom_core_url", checkHTTPSURL)
	if sec.GetOr("mihomo_core_source_type", "") == "custom" && strings.TrimSpace(sec.GetOr("mihomo_custom_core_url", "")) == "" {
		v.add("missing required option %s.mihomo_custom_core_url when mihomo_core_source_type=custom", label)
	}
	for _, k := range []string{
		"mihomo_cron_autorestart_string",
		"mihomo_cron_service_data_update_string",
		"mihomo_cron_scheduled_work_start_string",
		"mihomo_cron_scheduled_work_stop_string",
		"mihomo_cron_scheduled_bypass_on_string",
		"mihomo_cron_scheduled_bypass_off_string",
		"config_cron_backup_string",
	} {
		v.checkOpt(sec, label, k, checkCron)
	}
	v.checkOpt(sec, label, "mihomo_github_repo", checkGitHubRepo)
	v.checkOpt(sec, label, "mihomo_rulesets_files_download_url", checkHTTPSURL)
	v.checkOpt(sec, label, "mihomo_geosite_url", checkHTTPSURL)
	v.checkOpt(sec, label, "mihomo_geoip_url", checkHTTPSURL)
	for _, k := range []string{
		"mihomo_dashboard_zashboard_url",
		"mihomo_dashboard_metacubexd_url",
		"mihomo_dashboard_yacd_meta_url",
	} {
		v.checkOpt(sec, label, k, checkHTTPSZipURL)
	}
}

func (v *validator) validateProxy(sec *uci.Section) {
	const label = "proxy"
	for _, k := range []string{
		"use_dashboard",
		"api_tls",
		"core_ntp_enabled",
		"geodata_autoupdate",
		"geodata_mode",
		"unified_delay",
		"tcp_concurrent",
		"etag_support",
		"use_system_hosts",
		"profile_store_selected",
		"profile_store_fake_ip",
		"core_ntp_write_system",
		"sniffer_enable",
		"sniffer_parse_pure_ip",
		"sniffer_override_destination",
		"respect_rules",
	} {
		v.checkOpt(sec, label, k, checkFlag)
	}
	for _, k := range []string{
		"keep_alive_idle",
		"keep_alive_interval",
		"core_ntp_interval",
		"dns_cache_max_size",
		"fake_ip_ttl",
		"geodata_autoupdate_interval",
	} {
		v.checkOpt(sec, label, k, checkUint)
	}
	for _, k := range []string{"tproxy_port", "dns_listen_port", "core_ntp_port"} {
		v.checkOpt(sec, label, k, checkPort)
	}
	v.checkOpt(sec, label, "controller_bind_interface", func(s string) error {
		if s == defaults.BindUnspecified {
			return nil
		}
		return checkNetwork(s)
	})
	v.checkOpt(sec, label, "dashboard_repo", checkEnum("metacubexd", "yacd-meta", "zashboard"))
	v.checkOpt(sec, label, "log_level", checkEnum("silent", "error", "warning", "info", "debug"))
	v.checkOpt(sec, label, "core_ntp_server", checkHostOrIP)
	v.checkOpt(sec, label, "interface_name", checkNetwork)
	v.checkOpt(sec, label, "api_tls_cert", checkAbsPath)
	v.checkOpt(sec, label, "api_tls_key", checkAbsPath)
	v.checkOpt(sec, label, "fake_ip_range", checkCIDR4)
	v.checkOpt(sec, label, "fake_ip_range6", checkCIDR6)
	v.checkList(sec, label, "hosts", checkSlashPair)
	v.checkList(sec, label, "nameserver_policy", checkSlashPair)
	for _, k := range []string{"default_nameserver", "nameserver", "proxy_server_nameserver", "direct_nameserver"} {
		v.checkList(sec, label, k, checkNoWhitespace)
	}
	for _, k := range []string{"fake_ip_exclude_domains", "sniffer_exclude_domain", "sniffer_force_domain"} {
		v.checkList(sec, label, k, checkNonEmpty)
	}
	v.checkList(sec, label, "sniffer_skip_src_address", checkIPOrCIDR)
	v.checkList(sec, label, "sniffer_skip_dst_address", checkIPOrCIDR)
}

func (v *validator) validateBlockRules(sec *uci.Section) {
	const label = "block_rules"
	v.checkOpt(sec, label, "enabled", checkFlag)
	v.checkOpt(sec, label, "list_update_interval", checkUint)
	v.checkOpt(sec, label, "size_limit", checkUint)
	v.checkOpt(sec, label, "proxy", checkName)
	v.checkList(sec, label, "enabled_blocklist", checkNonEmpty)
	v.checkList(sec, label, "enabled_geosite_blocklist", checkNonEmpty)
	v.checkList(sec, label, "enabled_geoip_blocklist", checkNonEmpty)
	v.checkList(sec, label, "additional_domain_blockroute", checkNonEmpty)
	v.checkList(sec, label, "additional_destip_blockroute", checkCIDR)
}

func (v *validator) validateDirectRules(sec *uci.Section) {
	const label = "direct_rules"
	v.checkOpt(sec, label, "enabled", checkFlag)
	v.checkOpt(sec, label, "list_update_interval", checkUint)
	v.checkOpt(sec, label, "size_limit", checkUint)
	v.checkOpt(sec, label, "proxy", checkName)
	v.checkList(sec, label, "enabled_list", checkNonEmpty)
	v.checkList(sec, label, "enabled_geosite_list", checkNonEmpty)
	v.checkList(sec, label, "enabled_geoip_list", checkNonEmpty)
	v.checkList(sec, label, "additional_domain_direct", checkNonEmpty)
	v.checkList(sec, label, "additional_destip_direct", checkCIDR)
}

func (v *validator) validateInbound(sec *uci.Section) {
	const label = "inbound"
	v.checkOpt(sec, label, "type", checkEnum("mixed", "socks", "http"))
	v.checkOpt(sec, label, "enabled", checkFlag)
	v.checkOpt(sec, label, "name", func(s string) error {
		if len(s) > 64 {
			return errors.New("exceeds 64 characters")
		}
		return nil
	})
	v.checkOpt(sec, label, "port", checkPort)
	v.checkOpt(sec, label, "exit_rule", func(s string) error {
		if s == defaults.InboundExitRule {
			return nil
		}
		return checkName(s)
	})
	v.checkList(sec, label, "authentication", checkAuthPair)
}

func (v *validator) validateProxyProvider(sec *uci.Section) {
	const label = "proxy_provider"
	v.checkOpt(sec, label, "enabled", checkBool)
	v.checkOpt(sec, label, "name", checkName)
	v.checkOpt(sec, label, "subscription", checkHTTPURL)
	v.checkOpt(sec, label, "override_dialer_proxy", checkName)
	v.checkOpt(sec, label, "override_interface_name", checkNetwork)
	v.checkOpt(sec, label, "override_routing_mark", ValidateRoutingMarkBits)
	v.checkOpt(sec, label, "override_ip_version", checkEnum("dual", "ipv4", "ipv6", "ipv4-prefer", "ipv6-prefer"))
	v.checkOpt(sec, label, "override_tfo", checkEnum("disable", "enable"))
	v.checkOpt(sec, label, "override_reality_mlkem768", checkBool)
	v.checkOpt(sec, label, "update_interval", checkUint)
	v.checkOpt(sec, label, "size_limit", checkUint)
	v.checkOpt(sec, label, "proxy", checkName)
	v.checkOpt(sec, label, "header_hwid", checkEnum("-", "real", "spoofed"))
	v.checkOpt(sec, label, "age_private_key", func(s string) error {
		if !strings.HasPrefix(s, "AGE-SECRET-KEY") {
			return errors.New("must start with AGE-SECRET-KEY")
		}
		return nil
	})
	v.checkOpt(sec, label, "header_age_public_key", func(s string) error {
		if !strings.HasPrefix(s, "age1") {
			return errors.New("must start with age1")
		}
		return nil
	})
	v.checkOpt(sec, label, "health_check", checkBool)
	v.checkOpt(sec, label, "health_check_url", checkHTTPURL)
	v.checkOpt(sec, label, "health_check_expected_status", checkHTTPStatus)
	v.checkOpt(sec, label, "health_check_interval", func(s string) error { return checkIntRange(s, 1, 31536000) })
	v.checkOpt(sec, label, "health_check_timeout", func(s string) error { return checkIntRange(s, 100, 60000) })
	v.checkOpt(sec, label, "health_check_lazy", checkBool)
}

func (v *validator) validateProxies(sec *uci.Section) {
	const label = "proxies"
	v.checkOpt(sec, label, "enabled", checkBool)
	v.checkOpt(sec, label, "name", checkName)
	v.checkOpt(sec, label, "mode", checkEnum("object", "uri"))
	v.checkOpt(sec, label, "dialer_proxy", checkName)
	v.checkOpt(sec, label, "interface_name", checkNetwork)
	v.checkOpt(sec, label, "ip_version", checkEnum("dual", "ipv4", "ipv6", "ipv4-prefer", "ipv6-prefer"))
	v.checkList(sec, label, "enabled_list", checkNonEmpty)
	v.checkOpt(sec, label, "use_proxy_for_list_update", checkBool)
	v.checkOpt(sec, label, "list_update_interval", checkUint)
	v.checkOpt(sec, label, "size_limit", checkUint)
	v.checkList(sec, label, "enabled_geosite_list", checkNonEmpty)
	v.checkList(sec, label, "enabled_geoip_list", checkNonEmpty)
	v.checkList(sec, label, "additional_udp_dst_port_route", checkPortRange)
	v.checkList(sec, label, "additional_tcp_dst_port_route", checkPortRange)
	v.checkList(sec, label, "additional_domain_route", checkNonEmpty)
	v.checkList(sec, label, "additional_destip_route", checkCIDR)
	v.checkList(sec, label, "additional_srcip_route", checkCIDR)

	if sec.GetOr("mode", "uri") == "object" {
		markStr, found, err := ExtractProxyObjectRoutingMark(sec.GetOr("proxy_link_object", ""))
		if err != nil {
			v.add("invalid option %s.proxy_link_object: %v", label, err)
			return
		}
		if found {
			if err := ValidateRoutingMarkBits(markStr); err != nil {
				v.add("invalid %s.proxy_link_object routing-mark: %v", label, err)
			}
		}
		return
	}
	v.checkOpt(sec, label, "routing_mark", ValidateRoutingMarkBits)
}

// ExtractProxyObjectRoutingMark parses a JSON proxy object and extracts its routing-mark value.
// When rawObj is empty or has no non-null routing-mark field, found is false and err is nil.
func ExtractProxyObjectRoutingMark(rawObj string) (string, bool, error) {
	rawObj = strings.TrimSpace(rawObj)
	if rawObj == "" {
		return "", false, nil
	}
	obj, err := jsonutil.Decode[map[string]jsontext.Value]([]byte(rawObj))
	if err != nil {
		return "", false, err
	}
	if obj == nil {
		return "", false, errors.New("expected JSON object, got null")
	}
	rawMark, exists := obj["routing-mark"]
	if !exists {
		return "", false, nil
	}
	trimmed := strings.TrimSpace(string(rawMark))
	if trimmed == "" || trimmed == "null" {
		return "", false, nil
	}
	var markStr string
	if err := json.Unmarshal(rawMark, &markStr); err != nil {
		markStr = trimmed
	}
	return markStr, true, nil
}

func (v *validator) validateProxyGroup(sec *uci.Section) {
	const label = "proxy_group"
	v.checkOpt(sec, label, "enabled", checkBool)
	v.checkOpt(sec, label, "name", checkName)
	v.checkOpt(sec, label, "group_type", checkEnum("select", "fallback", "load-balance", "url-test"))
	v.checkOpt(sec, label, "strategy", checkEnum("consistent-hashing", "round-robin", "sticky-sessions", "least-connections", "time-rotation"))
	v.checkList(sec, label, "proxies", checkName)
	v.checkList(sec, label, "providers", checkName)
	v.checkOpt(sec, label, "check_url", checkHTTPURL)
	v.checkOpt(sec, label, "expected_status", checkHTTPStatus)
	v.checkOpt(sec, label, "check_interval", func(s string) error { return checkIntRange(s, 1, 31536000) })
	v.checkOpt(sec, label, "check_timeout", func(s string) error { return checkIntRange(s, 100, 60000) })
	v.checkOpt(sec, label, "max_failed_times", func(s string) error { return checkIntRange(s, 1, 100) })
	v.checkOpt(sec, label, "lazy", checkBool)
	v.checkOpt(sec, label, "tolerance", func(s string) error { return checkIntRange(s, 0, 10000) })
	v.checkList(sec, label, "enabled_list", checkNonEmpty)
	v.checkOpt(sec, label, "use_proxy_group_for_list_update", checkBool)
	v.checkOpt(sec, label, "list_update_interval", checkUint)
	v.checkOpt(sec, label, "size_limit", checkUint)
	v.checkList(sec, label, "enabled_geosite_list", checkNonEmpty)
	v.checkList(sec, label, "enabled_geoip_list", checkNonEmpty)
	v.checkList(sec, label, "additional_udp_dst_port_route", checkPortRange)
	v.checkList(sec, label, "additional_tcp_dst_port_route", checkPortRange)
	v.checkList(sec, label, "additional_domain_route", checkNonEmpty)
	v.checkList(sec, label, "additional_destip_route", checkCIDR)
	v.checkList(sec, label, "additional_srcip_route", checkCIDR)
}
