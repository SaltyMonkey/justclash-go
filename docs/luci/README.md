# LuCI Web Interface Guide

[Documentation](../README.md)

After installing `justclash` and `luci-app-justclash` (see [Getting Started](../getting-started.md)), refresh LuCI and open **Services → Justclash**.

Optional UI translation packages are available for Russian (`luci-i18n-justclash-ru`) and Simplified Chinese (`luci-i18n-justclash-zh`).

## Guides in This Section

| Guide | What it covers |
| :--- | :--- |
| [First Setup](first-setup.md) | Configure traffic interception, DNS, and your first outbound or subscription |
| [Routing & Rules](routing-and-rules.md) | Proxies (URI/JSON/`direct://`), bulk import, chaining, providers, groups, multi-WAN, custom rulesets, blocking, geodata, and inbounds |
| [DNS & Exclusions](dns-and-exclusions.md) | Upstreams, Fake-IP, sniffer, client/router exclusions, guest networks, and `fwmark` handoff |
| [Maintenance & TLS](maintenance-and-tls.md) | Updates, backups, dashboard switching, `sysupgrade`, and controller TLS for HTTPS LuCI |

## All 13 Pages & Availability

JustClash has two kinds of pages: **configuration/service pages** (always work via `rpcd`) and **live monitoring pages** (connect directly from your browser to Mihomo's controller API / WebSockets).

| Menu path | Works while stopped | What it does |
| :--- | :---: | :--- |
| **Status** | Controls only | Start/stop, restart / restart core, bypass, autostart; updates (`Update built-in data` / `Update core` / `Update active rulesets`), cache flush (`Fake-IP` / `DNS`), diagnostics (`safe` / `unsafe`), config viewer (`redacted` / `unsafe`). Live traffic, memory, rules, and connection count require a running core. |
| **Monitor → Nodes** | Opens empty | Active groups/providers, switch nodes, run manual delay tests with selectable **Test URL** |
| **Monitor → Connections** | Opens empty | View live connections and close individual or all connections |
| **Monitor → Rules** | Opens empty | Inspect active runtime rules and toggle them on/off |
| **Monitor → Rule Providers** | Opens empty | Inspect loaded rule providers and trigger manual updates |
| **Logs → Service logs** | Yes | Recent JustClash system log entries via `rpcd` (400 lines) — first place to check startup errors |
| **Logs → Realtime logs** | Opens empty | Live Mihomo log stream via WebSocket |
| **Setup → Service** | Yes | Boot options, `nftables`/traffic rules, scheduling, external resource URLs, storage, core env |
| **Setup → Proxy** | Yes | Core behavior, TProxy port, controller/API/TLS, web dashboard, sniffer, internal NTP, geodata |
| **Setup → DNS** | Yes | DNS listen port, upstreams, `nameserver_policy`, static hosts, Fake-IP ranges & exceptions |
| **Setup → Routing** | Yes | Saved outbounds (**Proxies**), **Proxy providers**, **Proxy groups**, **Block overrides**, and **Direct** rules |
| **Setup → Rulesets** | Yes | Custom routing and blocking JSON catalogs (`user.rulesets.json`, `user.block.rulesets.json`) |
| **Setup → Inbounds** | Yes | Explicit HTTP, SOCKS, and Mixed listeners and their routing targets |

> **Save vs Save & Apply:** editing a row updates the pending form; **Save** stores UCI changes without reloading; **Save & Apply** commits and reloads JustClash. On **Setup → Rulesets**, saving writes the JSON catalog files — reload from **Status** (or Save & Apply on **Routing**) to activate changes.

## When Live Pages Fail

If **Setup** and **Service logs** work, but **Nodes**, **Connections**, **Rules**, or **Realtime logs** are empty or show errors:

1. **Mihomo isn't running:** open **Status**, start JustClash, and check **Logs → Service logs** if it stops again.
2. **LuCI is opened over HTTPS:** browsers block plain HTTP/WS controller requests (mixed content). Set up [Controller TLS](maintenance-and-tls.md#controller-tls).
3. **API password mismatch:** check **Setup → Proxy → Controller/API settings**, apply changes, and reload the browser tab.
4. **Controller unreachable or blocked:** your browser talks **directly** to port `9090` (not through `rpcd`). Check `controller_bind_interface` and firewall rules on your trusted network.
5. **Permission issues:** remember `luci-app-justclash` is designed for trusted administrators only (see [Security and Access](../security.md#luci-access-model-trusted-administrators-only)).

On **Status**, **Kernel → Connections** polls Mihomo's slim `/connections/count` endpoint every 3 seconds without downloading the full connection list; rules refresh once per minute.

## Status → Overview Widget

`luci-app-justclash` also installs a lightweight include widget at `view/status/include/10a_justclash.js` (placed directly under **System** on **Status → Overview**). It polls `justclash.status` only (with cached one-shot calls for `justclash.versions` and `session.access`), showing state, uptime (plus core uptime when it diverges), restarts (only when `> 0`), package/core versions, RSS breakdown, last reload timestamp/error, quick links (**Status**, **Nodes**, **Connections**, **Logs**), and permission-gated **Start/Stop**, **Restart core**, and **Bypass** controls.
