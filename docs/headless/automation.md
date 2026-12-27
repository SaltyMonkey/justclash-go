# Automation & Scheduling

[Headless](README.md) · [Sockets](sockets.md) · [`ubus` API](ubus.md) · [CLI](cli.md)

JustClash provides two layers of automation: built-in cron scheduling synchronized from UCI (`justclash schedule`), and script-friendly local interfaces (`control.sock`, `ubus`, `justclash` CLI, and non-interactive `service.sh`).

---

## Choosing the Right Interface

As a rule of thumb: **end users** should stick to `service justclash ...` and the `justclash` CLI (simple, consistent, and works offline where supported). **Developers and automated integrations** (`init.d`, `rpcd`, `cron`, polling/monitoring scripts) should talk directly to `control.sock` or `mihomo.sock` while the orchestrator is running instead of repeatedly spawning the Go binary (saving CPU, startup latency, and extra `RssAnon` RAM on routers), falling back to the CLI only when the socket is absent.

| Interface | Best for | Spawns Go CLI? | Works when stopped? |
| :--- | :--- | :---: | :---: |
| `/tmp/justclash/control.sock` | Local shell/cron scripts, `reload`, `repair`, `core/restart`, `bypass`, `backup`, async `data/update`, `status` | No | No |
| `ubus call justclash ...` | Home Assistant / remote automation / OpenWrt RPC scripts using `rpcd` ACLs | Only for `diag`, `config_show_redacted` (fallback), `core` update | Partially (`status`, `versions`, `start`, `enable`, `disable`, `backup`, `data` update) |
| `justclash` CLI | Editing outbounds/routes/rulesets/inbounds, `config validate`, `schedule`, `cert`, `runtime`, `diag` | Yes | Yes (except `reload`, `repair`, `bypass`, `runtime`) |
| `uci` | Global `settings` / `proxy` options (DNS, TLS, firewall, cron schedules) | No | Yes |
| `/tmp/justclash/mihomo.sock` | Direct Mihomo runtime queries (delays, cache flush, connections, NDJSON logs) | No | No |

---

## Built-In Cron Jobs (`justclash schedule`)

When the orchestrator starts or reloads, it automatically calls `schedule.Sync(...)` to reconcile JustClash's entries in `/etc/crontabs/root`. You can also manage them manually:

```sh
justclash schedule list     # Show managed JustClash cron lines
justclash schedule sync     # Apply UCI schedule settings to /etc/crontabs/root
justclash schedule remove   # Remove all JustClash-managed cron lines
```

Unrelated user entries in `/etc/crontabs/root` are preserved. When `/etc/crontabs/root` changes, JustClash restarts `/etc/init.d/cron` only if `cron` is enabled.

### Managed Jobs

All options live in the `settings` section of `/etc/config/justclash`:

| Job | Enable option | Cron option(s) | Default schedule(s) | Command executed |
| :--- | :--- | :--- | :--- | :--- |
| Core autorestart | `mihomo_autorestart` | `mihomo_cron_autorestart_string` | `0 5 * * 0` | If `control.sock` exists, runs `/etc/init.d/justclash restart` (full restart, resets Mihomo memory) |
| Service data update | `mihomo_service_data_autoupdate` | `mihomo_cron_service_data_update_string` | `0 4 * * 0` | `POST /data/update` via `control.sock` (fallback: `justclash resources data update`) |
| Scheduled work (start) | `mihomo_scheduled_work` | `mihomo_cron_scheduled_work_start_string` | `0 5 * * *` | If `control.sock` is absent, runs `/etc/init.d/justclash start` |
| Scheduled work (stop) | `mihomo_scheduled_work` | `mihomo_cron_scheduled_work_stop_string` | `0 23 * * *` | If `control.sock` exists, runs `/etc/init.d/justclash stop` |
| Scheduled bypass (on) | `mihomo_scheduled_bypass` | `mihomo_cron_scheduled_bypass_on_string` | `0 23 * * *` | If `control.sock` exists, `POST /bypass/on` (pauses interception without stopping Mihomo) |
| Scheduled bypass (off) | `mihomo_scheduled_bypass` | `mihomo_cron_scheduled_bypass_off_string` | `0 5 * * *` | If `control.sock` exists, `POST /bypass/off` (restores interception) |
| Config backup | `config_autobackup` | `config_cron_backup_string` (+ `config_backup_dir`, `config_backup_keep`) | `0 3 * * 0` (`/tmp`, keep `5`) | `POST /backup` via `control.sock` (fallback: `justclash config backup --dir <dir> --keep <keep>`) |

> **Cron syntax restriction:** Each schedule expression accepts 5 fields where each field is either `*` or a single integer (for example `0 5 * * 0`). Step syntax (`*/6`), ranges (`1-5`), and comma lists (`1,3,5`) are rejected.
>
> **Backup directory restriction:** `config_backup_dir` must be an absolute path without `..`, whitespace, control characters, or shell metacharacters. Remember `/tmp` is volatile RAM — point `config_backup_dir` at persistent storage if backups must survive reboots.

### Example: Enable Scheduled Bypass & Weekly Backup

```sh
uci set justclash.settings.mihomo_scheduled_bypass='1'
uci set justclash.settings.mihomo_cron_scheduled_bypass_on_string='0 23 * * *'
uci set justclash.settings.mihomo_cron_scheduled_bypass_off_string='0 7 * * *'
uci set justclash.settings.config_autobackup='1'
uci set justclash.settings.config_backup_dir='/etc/justclash/backups'
uci set justclash.settings.config_backup_keep='5'
uci commit justclash
justclash schedule sync
justclash schedule list
```

---

## Scripting Recipes

### Safe Config Change, Validate & Reload

```sh
justclash config route add --target group --name Main_Group --domain example.com &&
    justclash config validate &&
    justclash reload
```

If `config validate` fails, the running service is untouched. `justclash reload` talks to `/tmp/justclash/control.sock` and reconciles only the layers whose fingerprints changed.

### Temporary Bypass Toggle

```sh
# Pause interception without stopping Mihomo (keeps cache and providers warm)
justclash bypass on
# or via ubus:
ubus call justclash bypass '{ "enabled": true }'

# Resume interception
justclash bypass off
```

### Automated Core Update

```sh
# Non-atomic by default (verifies SHA-256 + full gzip before removing old binary; saves /overlay space)
# Restart only Mihomo without tearing down nftables, routing, or dnsmasq:
justclash resources core update && ubus call justclash core_restart
# (or via control.sock: curl --unix-socket /tmp/justclash/control.sock -fsS -m 45 -X POST http://localhost/core/restart)

# Atomic temp-file + rename replacement (requires free space for two copies of mihomo)
justclash resources core update --atomic && service justclash restart
```

### Lightweight Status Check (Zero Go Spawn)

```sh
curl --unix-socket /tmp/justclash/control.sock -fsS -m 2 http://localhost/status
# or via ubus:
ubus call justclash status
```

### Unattended Installer (`service.sh`)

```sh
# Non-interactive install (English LuCI package, fails if prompts are needed)
sh service.sh install --yes --silent

# Pin a specific release version
sh service.sh install --yes --version 1.0.0_rc1

# Update only the Mihomo core (skip free-space check, or use atomic replacement)
sh service.sh core update --skip-space-check
sh service.sh core update --atomic

# Install local .ipk or .apk files from a directory
sh service.sh install local --yes /tmp/justclash-pkgs

# Also install and configure injection-free https-dns-proxy (Yandex DoH, :: on port 5053)
# for bypassed clients' DNS
sh service.sh install --yes --with-https-dns-proxy
```

### Custom OpenWrt Hooks (`cron` / `hotplug.d`)

JustClash intentionally does not ship a separate `hooks.d` runner. For custom actions (notifications, extra firewall rules, interface events), use OpenWrt's standard `/etc/crontabs/root` or `/etc/hotplug.d/` scripts and invoke `control.sock` or `ubus call justclash ...`.
