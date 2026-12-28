# `ubus` / `rpcd` API Reference

[Headless](README.md) · [Documentation](../README.md) · [Sockets](sockets.md) · [Automation](automation.md)

The `justclash` package installs `/usr/libexec/rpcd/justclash`, registering the `justclash` `ubus` object through `rpcd` (available even without `luci-app-justclash`).

Live state and control methods talk to `/tmp/justclash/control.sock` via `curl --unix-socket` without spawning the Go CLI binary. Proxy/connection/rule data still uses Mihomo's separate controller API (or `justclash runtime ...` locally).

## Inspect the Object

```sh
ubus list justclash
ubus -v list justclash
```

## Methods

| Method | Request JSON | ACL class | What it executes |
| :--- | :--- | :--- | :--- |
| `status` | `{}` | Read | `GET /status` over `control.sock` + `/proc/<pid>/status` (`VmRSS`) + `/etc/rc.d/S??justclash` (fallback: `/etc/init.d/justclash running`) |
| `versions` | `{}` | Read | Package version baked at build time; core version from `mihomo.sock /version` or `/usr/bin/mihomo -v` |
| `diag` | `{}` | Read | `justclash diag full` |
| `config_show_redacted` | `{ "target": "mihomo" \| "service" }` | Read | `GET /config/{mihomo,service}/redacted` over `control.sock` (fallback: `justclash config show {mihomo,service}`, secrets redacted) |
| `logs` | `{ "lines": 40 }` | Read | `logread -e justclash \| tail -n <lines>` |
| `start` | `{}` | Write | `/etc/init.d/justclash start` |
| `stop` | `{}` | Write | `/etc/init.d/justclash stop` |
| `restart` | `{}` | Write | `/etc/init.d/justclash restart` |
| `core_restart` | `{}` | Write | `POST /core/restart` over `control.sock` (restarts only Mihomo) |
| `reload` | `{}` | Write | `POST /reload` over `control.sock` |
| `repair` | `{}` | Write | `POST /repair` over `control.sock` |
| `bypass` | `{ "enabled": true \| false }` | Write | `POST /bypass/on` or `POST /bypass/off` over `control.sock` |
| `backup` | `{}` | Write | `POST /backup` over `control.sock` (fallback: `justclash config backup --dir <uci> --keep <uci>`) |
| `enable` | `{}` | Write | `/etc/init.d/justclash enable` |
| `disable` | `{}` | Write | `/etc/init.d/justclash disable` |
| `diag_unsafe` | `{}` | Write | `justclash diag full --unsafe` |
| `config_show_raw` | `{ "target": "mihomo" \| "service" }` | Write | Reads `/tmp/justclash/config.json` or `/etc/config/justclash` directly |
| `resources_update` | `{ "target": "core" \| "data" }` | Write | For `data`: `POST /data/update` over `control.sock` (async, fallback: `justclash resources data update`); for `core`: `justclash resources core update` |

`diag_unsafe` and `config_show_raw` are separated from `diag` and `config_show_redacted` because `rpcd` ACLs gate methods, not individual parameter values. For the hardware identifier alone over SSH, run `justclash diag hwid` (it is also included in `diag full --unsafe`).

## Examples

```sh
ubus call justclash status
ubus call justclash versions
ubus call justclash reload
ubus call justclash repair
ubus call justclash bypass '{ "enabled": true }'
ubus call justclash bypass '{ "enabled": false }'
ubus call justclash backup
ubus call justclash config_show_redacted '{ "target": "service" }'
ubus call justclash logs '{ "lines": 40 }'
ubus call justclash restart
ubus call justclash core_restart
ubus call justclash resources_update '{ "target": "data" }'
```

## Response Formats

`status`:

```json
{
  "code": 0,
  "running": true,
  "enabled": true,
  "state": "running",
  "bypassed": false,
  "uptime_seconds": 120,
  "restarts": 0,
  "orchestrator_rss_kb": 8192,
  "mihomo_rss_kb": 34816
}
```

When present, `last_reload_at` and `last_reload_error` are included as string fields. When the orchestrator is stopped, `state` is `"stopped"`, `bypassed` is `false`, and counters/RSS are `0`.

`versions`:

```json
{
  "code": 0,
  "package_version": "1.0.0_rc2",
  "core_version": "v1.19.x"
}
```

All other methods return:

```json
{
  "code": 0,
  "stdout": "..."
}
```

Always check the application-level `code` field — a successful `ubus` transport call does not guarantee the underlying command returned `0`.

## Access Control & Sensitive Output

- LuCI ACL file: `/usr/share/rpcd/acl.d/luci-app-justclash.json`.
- `diag` runs `justclash diag full` (without `--unsafe`), which omits HWID, individual `nftables` set elements, and raw rule expressions, **but still includes** system info, local ports, `dnsmasq` state, safe config flags, cron schedules, and routes — review before sharing. `diag_unsafe` (`write` ACL) adds `--unsafe` (HWID, set elements, and terse rule expressions).
- `config_show_raw` exposes raw credentials and private URLs (for `mihomo`, it returns the raw `/tmp/justclash/config.json` file directly); `logs` can contain domains, IPs, and endpoints.
