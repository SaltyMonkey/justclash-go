# Maintenance, Backups & Controller TLS (Headless)

[Headless](README.md) · [CLI](cli.md) · [Security](../security.md)

## Backups, Restore & Reset

The package tracks these `conffiles` (mode `0600`):

- `/etc/config/justclash`
- `/etc/justclash/user.rulesets.json`
- `/etc/justclash/user.block.rulesets.json`

Use the built-in CLI backup helper:

```sh
# Save versioned archive to /tmp (RAM-backed!)
justclash config backup

# Save to persistent storage and keep only the 5 newest archives
justclash config backup --dir /etc/justclash/backups --keep 5

# Save to an explicit file path
justclash config backup /root/justclash-backup.tar.gz

# Restore (defaults to latest archive in /tmp; add --yes for scripts)
justclash config restore /root/justclash-backup.tar.gz
service justclash restart
```

> [!CAUTION]
> Backups contain `api_password`, proxy URIs, subscriptions, auth headers, and private data. Keep them private and copy `/tmp` backups off volatile RAM storage.

To reset `/etc/config/justclash` back to defaults (saving the previous file to `/etc/config/justclash.bak`):

```sh
justclash config reset --yes
justclash config init
service justclash restart
```

## Updating Packages, Core & Service Data

These lifecycles are independent:

```sh
# Check installed versions
justclash version package
justclash version core

# Check & update Mihomo core (HTTPS + SHA-256 + gzip verified before replacing)
justclash resources core check
justclash resources core update
service justclash restart   # Required for a running core to pick up the new binary

# Refresh built-in ruleset JSON catalogs and service data
justclash resources data update
service justclash reload
```

To switch between the default slim core (`SaltyMonkey/justclash-core-slim`), upstream Mihomo (`MetaCubeX/mihomo`), or a custom HTTPS source:

```sh
uci set justclash.settings.mihomo_github_repo='MetaCubeX/mihomo'
uci commit justclash
justclash resources core update
```

Custom core sources (`mihomo_core_source_type='custom'`, `mihomo_custom_core_url`) must serve `version.txt`, `mihomo-linux-<arch>-<version>.gz`, and `checksums.txt` (`sha256sum` format) over HTTPS.

## Switching the Web Dashboard

Mihomo skips downloading a dashboard if `/etc/justclash/dashboard` already contains files. To switch between `metacubexd`, `zashboard`, and `yacd-meta`:

```sh
rm -rf /etc/justclash/dashboard/*
uci set justclash.proxy.use_dashboard='1'
uci set justclash.proxy.dashboard_repo='zashboard'
uci commit justclash
service justclash restart
```

## Scheduled Jobs (Cron)

After enabling or changing `mihomo_autorestart`, `mihomo_service_data_autoupdate`, `mihomo_scheduled_work`, `mihomo_scheduled_bypass`, or `config_autobackup` in UCI:

```sh
justclash schedule sync
justclash schedule list
```

Remember each `*_cron_*` expression allows only `*` or single integers across 5 fields (no `*/N`, ranges, or commas). See [Automation & Scheduling](automation.md) for the full table of all 7 managed jobs and scripting examples.

## Controller TLS

Mihomo requires **PEM**-encoded certificate and key files (default `/etc/justclash/api-cert.pem` and `/etc/justclash/api-key.pem`).

Option A — copy and auto-convert the router's `uhttpd` certificate (from DER if needed):

```sh
justclash cert uhttpd
```

Option B — generate a dedicated self-signed ECDSA certificate with SAN entries:

```sh
justclash cert generate 'DNS:<ROUTER_HOSTNAME>' 'IP:<ROUTER_ADDRESS>'
```

Verify and enable TLS:

```sh
openssl x509 -in /etc/justclash/api-cert.pem -noout -subject -dates
openssl pkey -in /etc/justclash/api-key.pem -noout -check

uci set justclash.proxy.api_tls='1'
uci set justclash.proxy.api_tls_cert='/etc/justclash/api-cert.pem'
uci set justclash.proxy.api_tls_key='/etc/justclash/api-key.pem'
uci commit justclash
service justclash restart
```

To roll back to HTTP (trusted LAN only):

```sh
uci set justclash.proxy.api_tls='0'
uci commit justclash
service justclash restart
```

## Before an OpenWrt Firmware Upgrade (`sysupgrade`)

Always stop JustClash **before** running `sysupgrade`:

```sh
service justclash stop
```

Verify normal DNS works before upgrading. Stopping cleanly restores `/etc/config/dhcp` so the upgraded router does not boot pointing `dnsmasq` at a missing Mihomo listener.

`/lib/upgrade/keep.d/justclash` preserves `/etc/justclash/api-cert.pem`, `/etc/justclash/api-key.pem`, `/etc/config/justclash.bak`, and `/usr/bin/mihomo` (when present) across `sysupgrade`; custom `api_tls_cert` / `api_tls_key` paths must be added to `/etc/sysupgrade.conf` manually.

## Removing JustClash

```sh
service justclash stop
service justclash disable
justclash schedule remove
# OpenWrt 25.x (APK):
apk del luci-i18n-justclash-ru luci-i18n-justclash-zh-cn luci-app-justclash justclash
# OpenWrt 24.x (OPKG):
opkg remove 'luci-i18n-justclash-*' luci-app-justclash justclash
```

If you also want to remove the Mihomo binary:

```sh
justclash resources core remove --yes
```
