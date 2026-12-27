# JustClash Documentation

JustClash is a Go-powered OpenWrt traffic orchestration service and optional LuCI interface for the **Mihomo** core. Pick the path that matches how you manage your router:

| Path | Best for | Start here |
| :--- | :--- | :--- |
| **LuCI (Web UI)** | Configuring and monitoring JustClash from a browser | [LuCI documentation](luci/README.md) · [First setup](luci/first-setup.md) |
| **Headless (SSH / CLI)** | Automation, scripts, UCI management, or routers without LuCI | [Headless documentation](headless/README.md) · [CLI reference](headless/cli.md) |

> [!WARNING]
> Before installing, read [Security and Access](security.md) — especially controller exposure, TLS requirements, credentials, and third-party resource risks.

## Shared Guides

These apply whether you use LuCI or manage everything over SSH:

| Topic | Document |
| :--- | :--- |
| Install packages and the Mihomo core | [Getting started](getting-started.md) |
| How traffic interception, `nftables`, `dnsmasq`, and the Go orchestrator work | [Architecture & Lifecycle](architecture.md) |
| Controller access, TLS, credentials, and external resource risks | [Security & Access](security.md) |
| Boot issues, WAN wait, NTP, port conflicts, and diagnostics order | [Troubleshooting](troubleshooting.md) |

## Quick Links

- **LuCI guides**
  - [Overview & page availability](luci/README.md)
  - [First setup in LuCI](luci/first-setup.md)
  - [Routing, providers, groups, rulesets, blocking, geodata & inbounds](luci/routing-and-rules.md)
  - [DNS, Fake-IP, exclusions, guest networks & fwmark handoff](luci/dns-and-exclusions.md)
  - [Maintenance, backups, dashboard switching & controller TLS](luci/maintenance-and-tls.md)
- **Headless guides**
  - [Headless overview & service lifecycle](headless/README.md)
  - [CLI reference (`justclash`)](headless/cli.md)
  - [UCI configuration reference (`/etc/config/justclash`)](headless/uci.md)
  - [Recipes (outbounds, subscriptions, multi-WAN, rulesets, guests, fwmark)](headless/recipes.md)
  - [Maintenance, backups, cron & controller TLS](headless/maintenance-and-tls.md)
  - [Unix socket management (`control.sock` & `mihomo.sock`)](headless/sockets.md)
  - [Automation & scheduling (cron, scripting, unattended install)](headless/automation.md)
  - [`ubus` / `rpcd` API reference (`justclash`)](headless/ubus.md)

## Conventions

- Shell placeholders like `<OUTBOUND_NAME>` or `<GUEST_BRIDGE>` must be replaced with your own values.
- Never paste raw `/etc/config/justclash`, generated `config.json`, or logs into public issues without reviewing them for secrets, private URLs, and topology.
- For shared troubleshooting, prefer `justclash diag orchestrator`, `justclash diag nft` (without `--unsafe`), and `justclash diag routes`, and redact anything private before posting.
