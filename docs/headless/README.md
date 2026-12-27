# Headless Administration (SSH / CLI / UCI)

[Documentation](../README.md)

LuCI is completely optional. You can install only `justclash-<version>-linux-<arch>.{ipk,apk}` (without `luci-app-justclash`) and manage everything over SSH.

> **Design focus:** The `justclash config` CLI is built primarily for **end-user simplicity, scripting, and day-to-day management of outbounds (`proxy`/`provider`/`group`), routing rules, rulesets, and `inbound` listeners**. Lower-level global settings (`settings`, `proxy` DNS/TLS/firewall options) remain editable directly via `uci` (or in LuCI). When integrating frequent checks or lifecycle actions (`rpcd`, `cron`, monitoring) against a running daemon, prefer [Socket Management](sockets.md) (`control.sock` / `mihomo.sock`) or [`ubus`](ubus.md) instead of spawning extra Go processes.

## What's in This Section

| Guide | What it covers |
| :--- | :--- |
| [CLI Reference](cli.md) | Complete `justclash` command tree (service, runtime, config, cert, resources, diag, logs, debug) |
| [UCI Reference](uci.md) | Every section and option in `/etc/config/justclash`, defaults, validation, and sensitive fields |
| [Recipes](recipes.md) | Copy-pasteable SSH setups: first outbound, subscriptions, multi-WAN, custom JSON rulesets, blocking, geodata, inbounds, guests, exclusions, and `fwmark` handoff |
| [Maintenance & TLS](maintenance-and-tls.md) | Backups, restore, reset, core/data updates, dashboard switching, cron scheduling, controller TLS, and `sysupgrade` |
| [Socket Management](sockets.md) | `control.sock` HTTP endpoints, `mihomo.sock` runtime access, permissions, `curl` examples, and fallbacks |
| [Automation & Scheduling](automation.md) | Managed cron jobs (`justclash schedule`), interface comparison, scripting recipes, and unattended `service.sh` usage |
| [`ubus` / `rpcd` API](ubus.md) | Programmatic RPC interface exposed by `justclash` |

## How Commands Behave While the Service Is Running

Editing config files does **not** automatically reload the running orchestrator (its watchers only track active `ipcidr/text` ruleset files and controller interface IP changes). Each command group behaves differently against a live service:

| Command group | Talks to | Takes effect immediately? | Notes |
| :--- | :--- | :---: | :--- |
| `justclash config ...` / `uci set` | Files on disk (`flock`, mode `0600`) | No | Run `justclash reload` or `service justclash reload` to apply changes |
| `justclash reload` / `service justclash reload` | Orchestrator (`/tmp/justclash/control.sock`) | Yes | Reconciles only changed layers (`dnsmasq`, `routing`, `nftables`, `core_process`). `service justclash reload` falls back to `stop` + `start` if the socket is absent |
| `justclash repair` | Orchestrator (`/tmp/justclash/control.sock`) | Yes | Reapplies policy routing, `nftables`, and `dnsmasq` without restarting Mihomo |
| `justclash runtime ...` | Mihomo (`/tmp/justclash/mihomo.sock`) | Yes | Live-only control (node switch, rule toggle, cache flush, delays, logs). Does not edit `/etc/config/justclash` (node persistence depends on `profile_store_selected`) |
| `resources core update` / `cert ...` | Files on disk | No | Running Mihomo keeps using the old binary/certs until `service justclash restart` |
| `resources data update` | `/etc/justclash/*.json` | No | Picked up on the next `reload` or `restart` |
| `schedule sync` | Crontab | Yes | Updates cron jobs and restarts `cron` if enabled |
| `diag`, `logs`, `version` | Read-only | — | Safe to run anytime without interrupting traffic |

## Day-to-Day Service Commands

Use OpenWrt's service commands for normal lifecycle control:

```sh
service justclash start     # Start procd-managed orchestrator + Mihomo
service justclash stop      # Stop Mihomo and clean up nftables, routing & dnsmasq
service justclash restart   # Full stop and start
service justclash reload    # Reconcile config over control.sock (no full restart when possible)
service justclash enable    # Start at boot
service justclash disable   # Disable boot startup
service justclash status    # Show procd status
```

> When `/tmp/justclash/control.sock` is present, `service justclash reload` sends `POST /reload` via `curl --unix-socket` to reconcile only changed layers (`dnsmasq`, `routing`, `nftables`, `core_process`) without spawning a second Go process. If the socket is absent, it falls back to `stop` and `start`.

## Minimal Headless Workflow

```sh
# 1. Install the Mihomo core (if installed manually without service.sh)
justclash resources core update

# 2. Add an outbound and assign a test domain
justclash config proxy add --name First_Outbound --url '<CONNECTION_URI>'
justclash config route add --target proxy --name First_Outbound --domain example.com

# 3. Validate, enable on boot, and start
justclash config validate
service justclash enable
service justclash start

# 4. Inspect live state
justclash diag orchestrator
justclash runtime proxy list
justclash logs service 50
```

See [Recipes](recipes.md) for complete setups including groups, subscriptions, rulesets, multi-WAN, and guest networks.

## Key Shared Guides

- [Getting Started (Installation)](../getting-started.md)
- [Architecture & Lifecycle](../architecture.md)
- [Security & Access](../security.md)
- [Troubleshooting](../troubleshooting.md)
