# UCI Configuration Reference

[Headless](README.md) · [Documentation](../README.md)

JustClash stores its settings in `/etc/config/justclash` (mode `0600`). Back up the file before editing by hand, then validate and reload:

```sh
justclash config backup
# ... edit with uci set / add_list / del_list ...
uci commit justclash
justclash config validate
service justclash reload
```

> Missing/empty options with declared schema defaults are filled **in memory** during validation — `/etc/config/justclash` is not rewritten. Invalid non-empty values fail startup, **including inside disabled sections**.

## Section Types

| Type | Count | Purpose |
| :--- | :--- | :--- |
| `main settings` | Singleton (`settings`) | Boot, `nftables`, `dnsmasq`, core updates, scheduling, storage |
| `proxy proxy` | Singleton (`proxy`) | Mihomo runtime, controller API/TLS, DNS, Fake-IP, sniffer, geodata |
| `proxies` | 0+ named/anonymous | Individual outbound definitions |
| `proxy_provider` | 0+ named/anonymous | Subscription sources |
| `proxy_group` | 0+ named/anonymous | `select`, `fallback`, `url-test`, `load-balance` groups |
| `block_rules block_rules` | Singleton (`block_rules`) | Domain/IP blocking and blocklist providers |
| `direct_rules direct_rules` | Singleton (`direct_rules`) | Rules targeting built-in `DIRECT` |
| `inbound` | 0+ anonymous | Explicit `mixed`/`socks`/`http` listeners (`inbound_<name>`) |

---

## `main settings`

### Startup, Storage & Core Environment

| Option | Type | Default / Notes |
| :--- | :--- | :--- |
| `wait_for_wan` | bool | Wait for a default route on boot (`0`) |
| `wait_for_wan_max` | uint | Max seconds to wait for WAN (`90`) |
| `delayed_boot` | bool | Fixed delay during boot (`0`) |
| `delayed_boot_value` | uint | Delay in seconds (`10`) |
| `mihomo_persistent_ext_rules` | bool | Keep downloaded external rules across reboot (`0`) |
| `mihomo_persistent_cache` | bool | Keep Mihomo cache/profile DB across reboot (`0`) |
| `mihomo_mem_limit` | uint | Mihomo `GOMEMLIMIT` (`0` = unset) |
| `mihomo_gogc` | uint | Mihomo `GOGC` (`50`) |
| `mihomo_gomaxprocs` | uint | Mihomo `GOMAXPROCS` (`0` = unset) |
| `mihomo_disable_system_ca` | bool | Pass `DISABLE_SYSTEM_CA=1` to Mihomo (`0`) |
| `mihomo_disable_embed_ca` | bool | Pass `DISABLE_EMBED_CA=1` to Mihomo (`0`) |

### Traffic Interception (`nftables` & `dnsmasq`)

| Option | Type | Default / Notes |
| :--- | :--- | :--- |
| `ipv6_enabled` | bool | IPv6 interception, sets, and Fake-IP when WAN IPv6 is usable (`0`) |
| `nft_ipv6_reject_forwarded` | bool | Reject forwarded IPv6 traffic (`0`) |
| `dnsmasq_apply_changes` | bool | Manage `dnsmasq` forwarding to Mihomo DNS (`1`) |
| `nft_apply_changes` | bool | Manage `nftables` rules and policy routing (`1`) |
| `tproxy_input_interfaces` | list | Client bridge/device names to intercept (`br-lan`) |
| `pbr_priority` | uint | Policy-routing rule priority (`169`) |
| `nft_skuid_exclude_router` | list | Bypass router sockets owned by listed users/UIDs |
| `nft_ports_exclude_router` | list | Bypass router TCP/UDP source/destination ports or ranges |
| `nft_ports_exclude` | list | Bypass client firewall rules by TCP/UDP port or range (default list includes `6881`) |
| `nft_mac_exclude` | list | Bypass directly visible clients by source MAC |
| `nft_ips_exclude` | list | Bypass clients by IPv4/IPv6 address or CIDR |
| `nft_excluded_hijack_dns_port` | port | Router DNS port for redirecting excluded clients and extra interfaces (requires `nft_apply_changes='1'`) |
| `nft_excluded_hijack_dns_interfaces` | list | Extra device names redirected to `nft_excluded_hijack_dns_port` (outside `tproxy_input_interfaces`) |
| `nft_quic_mode` | choice | `DROP` (default, blocks client UDP 443/8443 in `nftables`), `DROP IN CORE` (`REJECT-DROP` in Mihomo rules), or `BY RULES` |
| `nft_dns_mode` | choice | `BY RULES` (default), `DROP`, or `HIJACK` (redirect port 53 to router port 53) |
| `nft_dot_mode` | choice | `BY RULES` (default) or `DROP` |
| `nft_doh_mode` | choice | `BY RULES` (default) or `DROP` |
| `nft_dot_quic_mode` | choice | `BY RULES` (default) or `DROP` |
| `nft_ntp_mode` | choice | Client NTP policy (`BY RULES` default) |
| `nft_ntp_mode_router` | choice | Router NTP policy (`BY RULES` default) |

### Scheduling & External Sources

| Option | Type | Notes |
| :--- | :--- | :--- |
| `mihomo_core_source_type` | choice | `github` (default) or custom source |
| `mihomo_github_repo` | `owner/repo` | Default: `SaltyMonkey/justclash-core-slim` |
| `mihomo_github_channel` | choice | `stable` (default) or prerelease |
| `mihomo_custom_core_url` | HTTPS URL | Base URL with `version.txt`, `mihomo-linux-<arch>-<ver>.gz`, and `checksums.txt` |
| `mihomo_rulesets_files_download_url` | HTTPS URL | Ruleset catalog source |
| `mihomo_dashboard_zashboard_url` | HTTPS `.zip` URL | Zashboard archive URL |
| `mihomo_dashboard_metacubexd_url` | HTTPS `.zip` URL | MetaCubeXD archive URL |
| `mihomo_dashboard_yacd_meta_url` | HTTPS `.zip` URL | Yacd-meta archive URL |
| `mihomo_geosite_url`, `mihomo_geoip_url` | HTTPS URL | Geodata database URLs |
| `mihomo_autorestart`, `mihomo_cron_autorestart_string` | bool, cron | Scheduled restart (`0 5 * * 0`) |
| `mihomo_service_data_autoupdate`, `mihomo_cron_service_data_update_string` | bool, cron | Scheduled catalog refresh (`0 4 * * 0`) |
| `mihomo_scheduled_work`, `mihomo_cron_scheduled_work_start_string`, `mihomo_cron_scheduled_work_stop_string` | bool, cron | Start/stop window (`0 5 * * *` / `0 23 * * *`) |
| `mihomo_scheduled_bypass`, `mihomo_cron_scheduled_bypass_on_string`, `mihomo_cron_scheduled_bypass_off_string` | bool, cron | Bypass on/off window without stopping Mihomo (`0 23 * * *` / `0 5 * * *`) |
| `config_autobackup`, `config_cron_backup_string`, `config_backup_dir`, `config_backup_keep` | bool, cron, path, uint | Automated config backups (`/tmp`, keep `5`) |

Each `*_cron_*` string takes five space-separated fields containing only `*` or a single integer (no `*/N`, ranges, or comma lists).

---

## `proxy proxy`

### Runtime, Controller & TLS

| Option | Type | Notes |
| :--- | :--- | :--- |
| `log_level` | choice | Mihomo log level (`warning` default) |
| `interface_name` | device | Optional default outbound device |
| `tproxy_port` | port | Internal TProxy port (`7893`) |
| `controller_bind_interface` | device or `-` | Linux network device name (`br-lan`); `-` listens on `127.0.0.1:<port>` |
| `use_dashboard` | bool | Serve local dashboard from `/etc/justclash/dashboard` (`0`) |
| `dashboard_repo` | choice | `metacubexd` (default), `zashboard`, or `yacd-meta` |
| `api_password` | secret | Generated by `justclash config init` |
| `api_tls` | bool | Enable HTTPS/WSS on controller (`0`) |
| `api_tls_cert`, `api_tls_key` | abs path | PEM cert/key (`/etc/justclash/api-cert.pem`, `/etc/justclash/api-key.pem`) |
| `unified_delay`, `tcp_concurrent`, `etag_support` | bool | Default `1` |
| `global_ua` | string | Default `__mihomo__` (see [User-Agents](../security.md#contour-5-outbound-downloads-providers--user-agents)) |
| `keep_alive_idle`, `keep_alive_interval` | uint | TCP keep-alive seconds (`15` / `15`) |
| `profile_store_selected`, `profile_store_fake_ip` | bool | Persist selected node & Fake-IP cache (`1` / `1`) |

### DNS, Fake-IP, Geodata, Sniffer & Core NTP

| Option | Type | Notes |
| :--- | :--- | :--- |
| `dns_listen_port` | port | Default config ships `7894` (code fallback `1053`) |
| `dns_cache_max_size` | uint | Default `8192` |
| `respect_rules` | bool | Route DNS upstreams via Mihomo rules (`0`) |
| `use_system_hosts` | bool | Import router `/etc/hosts` (`0`) |
| `hosts` | list | `<DOMAIN>/<IP>` static mappings |
| `default_nameserver` | list | Bootstrap resolvers (IP-based) |
| `nameserver` | list | Normal upstream resolvers |
| `direct_nameserver` | list | Optional upstreams for direct outbounds |
| `proxy_server_nameserver` | list | Resolvers for proxy/provider hostnames |
| `nameserver_policy` | list | `<MATCHER>/<UPSTREAM>` domain-specific DNS policy |
| `fake_ip_range`, `fake_ip_range6` | CIDR | Default `198.18.0.1/16`, `2001:2::1/48` |
| `fake_ip_ttl` | uint | Default `10` |
| `fake_ip_exclude_domains` | list | Domains that always get real IPs |
| `geodata_mode`, `geodata_autoupdate`, `geodata_autoupdate_interval` | bool, bool, uint | Enable/update Geosite & GeoIP (`0`, `0`, `24` h) |
| `sniffer_enable`, `sniffer_parse_pure_ip`, `sniffer_override_destination` | bool | Defaults `1`, `1`, `0` |
| `sniffer_exclude_domain`, `sniffer_force_domain` | list | Domain sniff filters |
| `sniffer_skip_src_address`, `sniffer_skip_dst_address` | list | Address sniff exclusions |
| `core_ntp_enabled`, `core_ntp_server`, `core_ntp_port`, `core_ntp_interval`, `core_ntp_write_system` | mixed | Mihomo internal NTP (`1`, `194.190.168.1`, `123`, `60`, `1`) |

---

## `proxies` (Outbounds)

| Option | Notes |
| :--- | :--- |
| `enabled`, `name` | Enable toggle and unique name (letters, digits, `-`, `_`, max 64 chars) |
| `mode` | `uri` (link or `direct://`) or `object` (Mihomo JSON object) |
| `proxy_link_uri` | One proxy URI per section. Supports `direct://`, `socks://`, `socks5://`, `socks5h://`, `socks5+resolve://`, `http://`, `https://` and other proxy schemes. REALITY supports `support-x25519mlkem768=false`. |
| `proxy_link_object` | Raw Mihomo outbound JSON (put `interface-name`, `routing-mark`, `ip-version`, `dialer-proxy` inside JSON) |
| `interface_name`, `ip_version` | URI mode only: outgoing Linux device name; `dual`, `ipv4`, `ipv6`, `ipv4-prefer`, or `ipv6-prefer` |
| `routing_mark` | URI mode only: decimal or `0x` hex (`1`–`2147483647`), must keep bits `0x4` and `0x80` clear |
| `dialer_proxy` | URI mode only: chain connection through another outbound or group |
| `enabled_list`, `use_proxy_for_list_update`, `list_update_interval`, `size_limit` | Assigned ruleset IDs and download settings |
| `additional_domain_route`, `enabled_geosite_list` | Extra domain suffixes and Geosite categories |
| `additional_tcp_dst_port_route`, `additional_udp_dst_port_route` | Destination ports or ranges (`0–65535`) |
| `additional_destip_route`, `enabled_geoip_list`, `additional_srcip_route` | Destination/source IP or CIDR rules |

A Mieru URI can contain repeated `port` and `protocol` parameters. JustClash pairs them in order and uses the first pair with a warning when several are present. A port range counts as one port parameter. Mismatched counts or an invalid first pair cause an error.

For VLESS, VMess and Trojan, the URI parser rejects unsupported transports, unsupported gRPC modes, nonempty REALITY `pqv` and active FinalMask settings. When generating a configuration, JustClash skips a rejected URI and reports a warning. The `config proxy add` and `config proxy set` commands reject invalid links before saving them.

---

## `proxy_provider` (Subscriptions)

| Group | Options |
| :--- | :--- |
| Source | `enabled`, `name`, `subscription`, `update_interval` (`3600`), `size_limit` |
| Download path | `proxy` (outbound/group used to fetch the subscription; must not depend on itself) |
| Overrides | `override_dialer_proxy`, `override_interface_name`, `override_routing_mark`, `override_ip_version`, `override_reality_mlkem768` |
| Headers & encryption | `header_hwid` (`real`/`spoofed`/`-`), `header_hwid_custom`, `header_os_custom`, `header_os_version_custom`, `header_device_model_custom`, `header_authorization`, `header_user_agent` (`__mihomo__`), `age_private_key`, `header_age_public_key` |
| Health check | `health_check`, `health_check_url`, `health_check_expected_status` (`200/204`), `health_check_interval`, `health_check_timeout`, `health_check_lazy` |
| Filters | `filter`, `exclude_filter`, `exclude_type` |

---

## `proxy_group`

| Group | Options |
| :--- | :--- |
| Identity | `enabled`, `name`, `group_type` (`select`, `fallback`, `url-test`, `load-balance`) |
| Members | `proxies` (outbound/group names), `providers` (provider names) |
| Behavior | `default_selected` (`select`), `strategy` (`consistent-hashing`, `round-robin`, `sticky-sessions`, `least-connections`, `time-rotation`) |
| Health check | `check_url`, `expected_status` (`200/204`), `check_interval`, `check_timeout`, `max_failed_times`, `lazy`, `tolerance` |
| Filters | `filter`, `exclude_filter`, `exclude_type` |
| Routing | Same rule options as `proxies` (`enabled_list`, `use_proxy_group_for_list_update`, `list_update_interval`, `size_limit`, domain/port/destip/srcip/geosite/geoip) |

---

## `block_rules`, `direct_rules`, and `inbound`

| Section | Options |
| :--- | :--- |
| `block_rules` | `enabled`, `enabled_blocklist`, `enabled_geosite_blocklist`, `enabled_geoip_blocklist`, `proxy` (download outbound — **not** `REJECT`), `list_update_interval`, `size_limit`, `additional_domain_blockroute`, `additional_destip_blockroute` |
| `direct_rules` | `enabled`, `enabled_list`, `enabled_geosite_list`, `enabled_geoip_list`, `proxy`, `list_update_interval` (`172800`), `size_limit`, `additional_domain_direct`, `additional_destip_direct` |
| `inbound` | `enabled`, `type` (`mixed`/`socks`/`http`), `name` (listener becomes `inbound_<name>`), `port`, `authentication` (`user:pass` list), `exit_rule` (`BY RULES`, `DIRECT`, `REJECT`, or outbound/group name) |

Unmatched connections fall through to `MATCH,DIRECT`.

## Sensitive Fields

Treat `api_password`, inbound `authentication`, `proxy_link_uri`, credential-bearing `proxy_link_object`, `subscription`, `header_authorization`, `age_private_key`, and private URLs/topology as secrets. Use `justclash config show service` (redacted) when inspecting output that might be shared.
