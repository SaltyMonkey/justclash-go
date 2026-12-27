# Architecture & Lifecycle

[Documentation](README.md)

JustClash connects OpenWrt's **UCI** configuration with the **Mihomo** runtime through a single static Go orchestrator binary (`/usr/bin/justclash`) managed by `procd`.

## Big Picture

```mermaid
flowchart LR
    UCI["UCI (/etc/config/justclash)"] --> Orch["justclash (procd Go orchestrator)"]
    Cron["cron (justclash schedule)"] <-->|"control.sock"| Orch
    RPC["rpcd / ubus (justclash)"] <-->|"control.sock & mihomo.sock"| Orch
    Orch --> Cfg["/tmp/justclash/config.json"]
    Orch --> State["/tmp/justclash/state.json"]
    Orch --> Net["nftables (fw4) & policy routing"]
    Orch --> DNS["dnsmasq hooks"]
    Orch --> Watch["ruleset (fsnotify), controller IP & interface link (netlink) watchers"]
    Watch -.->|"live set update / reload"| Orch
    Cfg --> Core["Mihomo core"]
    Orch <-->|"control.sock (0600)"| Ctrl["status / config/*/redacted / reload / core/restart / repair / bypass / backup / data / stop"]
    Orch <-->|"mihomo.sock (health & hot-reload)"| Core
    Core <-->|"HTTP(S) & WebSocket API"| LuCI["LuCI (13 CSR pages)"]
    Core <-->|"mihomo.sock"| CLI["justclash runtime CLI"]
    Core --> Providers["Proxy & rule providers"]
```

The orchestrator owns the full lifecycle:

1. Opens `/tmp/justclash/control.sock` (`0600`) early so `status` and `stop` work during boot delays and startup.
2. Loads and validates `/etc/config/justclash` (and built-in/user ruleset JSON catalogs).
3. Runs preflight checks (required tools, core binary, port collisions, conflicting services).
4. Generates or reuses `/tmp/justclash/config.json` (plus `/tmp/justclash/state.json` layer fingerprints) and syncs managed cron jobs (`justclash schedule`).
5. Applies `nftables` (`inet justclash_tproxy`), IPv4 (and optional IPv6) policy routing (table `100`), and managed `dnsmasq` forwarding.
6. Starts and supervises the Mihomo process (clearing inherited `GOGC`/`GOMEMLIMIT`/`GOMAXPROCS` caps) with `30s` health checks over `mihomo.sock` and automatic restarts.
7. Runs the `fsnotify` watcher for active `ipcidr/text` ruleset files (updating `nftables` sets in place), the netlink `controllerIPWatcher` (filtered by `LinkIndex`) for `controller_bind_interface` IP changes, and the netlink `interfaceLinkWatcher` (`LinkSubscribe`, log and event history only — no reload) for configured interface `up`/`down`/`missing` transitions.
8. Handles live control actions over `/tmp/justclash/control.sock`: `status`, `config/{service,mihomo}/redacted`, `reload`, `core/restart`, `repair`, `bypass/on`, `bypass/off`, `backup`, `data/update` (async), and `stop` (see [Sockets](headless/sockets.md) and [Automation](headless/automation.md)).
9. Cleans up `nftables`, routing rules, `dnsmasq`, and both sockets on stop.

## Traffic Interception (TProxy, Not TUN)

JustClash uses `fw4`/`nftables`, policy routing, and **TProxy** — it does **not** create a virtual TUN interface.

```mermaid
flowchart LR
    Client["Selected client"] --> DNS["dnsmasq → Mihomo DNS"]
    DNS --> Match{"nftables match"}
    Match -->|"Fake-IP, IP set, or source rule"| Core["Mihomo core"]
    Match -->|"No match"| Kernel["Direct kernel routing"]
    Core --> Rules["Block → Direct → Groups → Outbounds"]
    Rules -->|"No match"| Direct["Mihomo MATCH,DIRECT"]
```

JustClash intercepts eligible TCP/UDP traffic that matches any of:

- Configured **Fake-IP** ranges (`198.18.0.1/16`, plus `2001:2::1/48` when IPv6 is enabled).
- Active **`ipcidr/text`** rulesets loaded into `nftables` sets.
- Manually configured destination addresses or source-address rules.

Everything else stays on OpenWrt's normal kernel routing path. Binary rulesets (`mrs`) and GeoIP databases do **not** populate `nftables` sets — for raw-address interception without Fake-IP, use an active `ipcidr/text` ruleset. ICMP `echo-request` (`ping`) targeting Fake-IP ranges is rejected with `icmpx type admin-prohibited` so packets do not leak to WAN or time out.

### Three Kinds of "Direct"

| Path | Who handles the packet | How egress is chosen |
| :--- | :--- | :--- |
| Outside Mihomo | OpenWrt kernel | Normal system routes and external PBR |
| Built-in `DIRECT` | Mihomo | Core defaults and system routes |
| Named `direct://` outbound | Mihomo | That outbound's own `interface_name`, `ip_version`, and optional `routing_mark` |

Mihomo's own outbound sockets carry internal mark `0x80` (`128`) so they do not loop back into interception. TProxy interception uses `0x4` (`4`).

### DNS and Traffic Must Agree

| Client setup | DNS answer | Traffic path |
| :--- | :--- | :--- |
| Intercepted client | Fake-IP allowed | Must enter JustClash |
| Fully bypassed client | Real IP addresses | Must stay outside JustClash |
| Domain excluded from Fake-IP | Real IP address | Needs an IP or source match to enter Mihomo |

If a bypassed client receives a Fake-IP answer, raw IP traffic still works while domain-based connections break.

### IPv6

When `ipv6_enabled='1'` and the router has a usable IPv6 WAN, JustClash sets up IPv6 `nftables` rules, policy routing, IPv6 sets for `ipcidr/text` rulesets, and IPv6 Fake-IP. When disabled or unavailable, IPv6 is not governed by the IPv4 rules — test IPv4 and IPv6 separately.

## Configuration Lifecycle & Reloads

Saved UCI settings, generated runtime config, and live Mihomo state are separate layers:

- Editing UCI (or saving in LuCI without applying) does **not** change running traffic.
- `service justclash reload` sends `POST /reload` to `/tmp/justclash/control.sock` via `curl --unix-socket` when the orchestrator is running, reconciling only changed layers (`dnsmasq`, `routing`, `nftables`, `core_process`) without spawning a second Go process. If the socket is absent, the init script falls back to `stop` and `start`.
- `justclash repair` reapplies policy routing, `nftables`, and `dnsmasq` without restarting Mihomo.
- Live node selection (`runtime proxy select` or LuCI **Nodes**) updates the running core immediately; persistence across restarts depends on `profile_store_selected`.

### Generated Config Cache (`/tmp/justclash/config.json`)

The orchestrator caches the generated config in RAM alongside fingerprints in `/tmp/justclash/state.json`. It regenerates when files are missing or inputs change:

- generation-relevant UCI settings;
- the JustClash package version;
- the resolved controller bind address;
- built-in and user ruleset JSON catalogs.

When fingerprints match, Mihomo still validates the cached config before starting. A router reboot clears `/tmp/justclash/`, triggering fresh generation. Do **not** edit `/tmp/justclash/config.json` directly — changes will be overwritten.

### Validation Rules

During initialization, missing/empty options with declared schema defaults are filled **in memory** (without rewriting `/etc/config/justclash`). Invalid non-empty values are **never** silently replaced — they abort startup, including in disabled sections.

## Runtime Files & Memory Tuning

| Path | Purpose |
| :--- | :--- |
| `/etc/config/justclash` | Main UCI config (`0600`, conffile) |
| `/etc/justclash/rulesets.json`, `block.rulesets.json` | Built-in ruleset catalogs |
| `/etc/justclash/user.rulesets.json`, `user.block.rulesets.json` | User ruleset catalogs (`0600`, conffiles) |
| `/etc/justclash/doh.json`, `user_agents.json` | Built-in DoH endpoint and User-Agent catalogs |
| `/etc/justclash/api-cert.pem`, `api-key.pem` | Default controller TLS cert and key (`0600`) |
| `/tmp/justclash/config.json` | Generated Mihomo runtime config (RAM) |
| `/tmp/justclash/state.json` | Layer fingerprints and cached set state (RAM) |
| `/tmp/justclash/control.sock` | Orchestrator Unix control socket (`0600`) — see [Sockets](headless/sockets.md) |
| `/tmp/justclash/mihomo.sock` | Mihomo Unix controller socket (inside `0700` dir) — health checks, hot-reload, `runtime` CLI, `rpcd versions` |

The init script runs the Go orchestrator under `procd` with `GOGC=50`, `GOMEMLIMIT=16MiB`, and `GOMAXPROCS=1`. When starting Mihomo, the orchestrator clears those inherited variables and applies Mihomo's separate UCI settings (`mihomo_gogc`, `mihomo_mem_limit`, `mihomo_gomaxprocs`).

## `dnsmasq` Backup & Recovery

When `dnsmasq_apply_changes='1'`, JustClash backs up the affected `dnsmasq` section's options (`justclash_server`, `justclash_noresolv`, `justclash_cachesize`, `justclash_dnsforwardmax`, `*_present` flags, `justclash_applied_server`, and `justclash_applied`) inside `/etc/config/dhcp`.

- Zone-specific `server` rules (e.g., `/local/`, `/corp.example/`) are preserved; only general and catch-all servers are redirected to Mihomo's DNS listener.
- Clean `stop` restores the saved options and sets `justclash_applied='0'`, even if you changed `dns_listen_port` or turned off `dnsmasq_apply_changes` after startup.
- Do **not** manually delete `justclash_*` recovery options in `dhcp` — they are needed to restore your original DNS setup.
- Always run `service justclash stop` before an OpenWrt `sysupgrade` so `dhcp` does not keep pointing at a missing DNS listener after reboot.
