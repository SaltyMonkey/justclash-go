<div align="center">

<p><strong>English</strong> · <a href="README.ru.md">Русский</a></p>

<img src=".github/assets/logo.png" alt="JustClash logo" width="220"/>

# JustClash

**Go-powered OpenWrt traffic orchestration service and native LuCI interface for Mihomo**

Manage transparent routing, DNS, outbounds, rulesets, and the full Mihomo lifecycle directly from OpenWrt — no third-party dashboard required.

<p>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPL--2.0-2563eb?style=flat-square" alt="License: GPL-2.0"/></a>
  <a href="https://openwrt.org"><img src="https://img.shields.io/badge/OpenWrt-24.x%20IPK%20%7C%2025.x%20APK-10b981?style=flat-square" alt="OpenWrt 24.x and 25.x"/></a>
  <a href="src/go.mod"><img src="https://img.shields.io/badge/Go-1.27-00add8?style=flat-square&amp;logo=go&amp;logoColor=white" alt="Go 1.27"/></a>
  <a href="#supported-architectures"><img src="https://img.shields.io/badge/Targets-16%20arches-64748b?style=flat-square" alt="16 architectures"/></a>
</p>

<p>
  <a href="https://github.com/SaltyMonkey/justclash-go/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/SaltyMonkey/justclash-go/ci.yml?branch=main&amp;style=flat-square&amp;label=CI" alt="CI status"/></a>
  <a href="https://github.com/SaltyMonkey/justclash-go/releases/latest"><img src="https://img.shields.io/github/v/release/SaltyMonkey/justclash-go?filter=%21%2A_rc%2A&amp;sort=date&amp;display_name=tag&amp;style=flat-square&amp;label=Release" alt="Latest release"/></a>
  <a href="https://github.com/SaltyMonkey/justclash-go/releases"><img src="https://img.shields.io/github/v/release/SaltyMonkey/justclash-go?include_prereleases&amp;filter=%2A_rc%2A&amp;sort=date&amp;display_name=tag&amp;style=flat-square&amp;label=RC&amp;color=f97316" alt="Latest RC release"/></a>
  <a href="https://github.com/MetaCubeX/mihomo/releases/latest"><img src="https://img.shields.io/github/v/release/MetaCubeX/mihomo?sort=date&amp;display_name=tag&amp;style=flat-square&amp;label=Mihomo&amp;color=7c3aed" alt="Latest Mihomo release"/></a>
</p>

<p>
  <a href="#features">Features</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#cli-overview">CLI</a> ·
  <a href="#supported-architectures">Architectures</a> ·
  <a href="#documentation">Docs</a> ·
  <a href="DISCLAIMER.md">Disclaimer</a>
</p>

</div>

---

> [!IMPORTANT]
> JustClash manages local routing and runtime configuration on your router. It does **not** provide remote servers, subscriptions, access credentials, or preconfigured external routing destinations.

> [!WARNING]
> Before installing, review [Security and access](docs/security.md) (administrator access, controller TLS, inbound exposure, credential handling, and external resource risks).
>
> Installation and updates download third-party software and data (Mihomo core, dashboards, rulesets, geodata, and user-configured subscriptions). HTTPS and checksum checks reduce transport and integrity risks, but do not guarantee the safety of third-party content.

> [!CAUTION]
> **Disclaimer / Отказ от ответственности** — This non-commercial educational and technical research project is provided **“AS IS”**. Read the full bilingual [Disclaimer / Отказ от ответственности](DISCLAIMER.md) before use.

## Overview

JustClash bridges OpenWrt's native **UCI** configuration with the **Mihomo** runtime through a lightweight static **Go orchestrator** (`justclash`). On startup and reload, it validates configuration, runs preflight checks, compiles runtime config (JSON), configures **nftables** (`fw4`), policy routing, and **dnsmasq**, supervises the Mihomo process, and exposes live control over a local Unix socket.

You can run it with the native **LuCI** web interface or completely headless via `service`, `uci`, `ubus`, and the `justclash` CLI — the headless CLI is built for scripting and focuses primarily on managing outbounds, inbounds, routing rules, and live runtime control.

> Saved settings and service controls remain available while Mihomo is stopped; live data (nodes, rules, connections, realtime logs) requires a reachable core API. See [LuCI Page Availability](docs/luci/README.md).

## Features

| Area | Capability | Details |
| :--- | :--- | :--- |
| **Core & Lifecycle** | Static Go orchestrator | Single static binary (`CGO_ENABLED=0`) under `procd` supervision with live reload, repair, and Unix control socket (`/tmp/justclash/control.sock`) |
| | Health checks & recovery | Preflight checks (port-occupancy backoff: `250 ms` → `500 ms` → `1 s`), WAN wait, delayed startup, and non-blocking `30 s` Mihomo health monitoring. Under `procd`, attempts up to 3 automatic restarts per failure sequence (`1 s`, `3 s`, then `10 s`), resetting after 30 s of uptime on crashes, after a successful `GET /version` check on socket hangs, or on manual restart/config reload |
| | Rollback & cleanup | On network-apply failure or shutdown, removes JustClash `nftables`/routing rules and restores prior `dnsmasq` settings (traffic may bypass the proxy afterward) |
| **Traffic & DNS** | Selective `nftables` (`fw4`) | TProxy + policy routing for Fake-IP, configured addresses/sources, client interfaces, exclusions, DoH/DoT/DoQ/QUIC/NTP rules (`doh.json`), and live `fsnotify` updates for `ipcidr/text` rulesets |
| | Managed `dnsmasq` | Atomic UCI forwarding setup with backup/restore on stop and external-change protection |
| | Mihomo DNS | Fake-IP, static `hosts`, upstream lists, `nameserver_policy`, and optional `/etc/hosts` import |
| **Routing & Policy** | Flexible outbounds & rules | URI links, JSON outbounds, proxy chaining, `direct://` fwmark handoff, HTTP proxy providers, local & remote rule providers/rulesets, blocking lists, and geodata |
| **Web & CLI** | Native LuCI interface | 13 CSR pages (Status with live charts, Nodes, Connections, Rules, Rule providers, Routing, Rulesets, DNS, Proxy, Inbounds, Service, Service logs, Realtime logs) plus a `Status → Overview` widget; WebSocket reconnect backoff (`1 s` → `2 s` → `5 s` → `10 s`) |
| | Headless CLI & `ubus` | Optional LuCI; script-friendly CLI for outbounds, inbounds, routing rules, and live control, plus UCI, `/etc/init.d/justclash`, and `ubus` (`justclash`) |
| **Operations** | Scheduling, backup & resources | `cron` sync (`justclash schedule`), `backup`/`restore` with JSON validation and rollback, and core/catalog updates with streaming SHA-256 verification |
| | Diagnostics & safe views | `diag` reports with topology redaction, order-preserving streaming redacted config view, socket/port/nftables/route checks, and system/realtime logs |
| **Security** | Auth & controller TLS | Authenticated controller API plus `justclash cert` to import `uhttpd` certificates or generate self-signed SAN certificates |
| **Distribution** | Packaging & localization | OpenWrt `24.x` (`.ipk`) and `25.x` (`.apk`) packages across 16 CPU architectures with `SHA256SUMS`; optional UI translations for **English** (built-in), **Russian** (`ru`), and **Simplified Chinese** (`zh_Hans`) |

## Quick Start

### Online Installer (recommended)

Connect to your OpenWrt router over SSH and run (requires process substitution `<()`, supported by `bash`/`zsh` and modern BusyBox `ash` with `ASH_BASH_COMPAT`):

```sh
sh <(wget -qO- 'https://raw.githubusercontent.com/SaltyMonkey/justclash-go/refs/heads/main/service.sh')
```

> [!NOTE]
> By default, `service.sh` fetches the latest **stable** release (`/releases/latest`) and skips prereleases (`*_rc*`). To install a prerelease or pin a specific version (add `--yes` for an unattended English install):
>
> ```sh
> sh <(wget -qO- 'https://raw.githubusercontent.com/SaltyMonkey/justclash-go/refs/heads/main/service.sh') install --version 1.0.0_rc2
> ```
>
> If your shell lacks `<()`, download it to `/tmp/service.sh` first:
>
> ```sh
> wget -qO /tmp/service.sh 'https://raw.githubusercontent.com/SaltyMonkey/justclash-go/refs/heads/main/service.sh'
> sh /tmp/service.sh install --version 1.0.0_rc2
> ```

The installer:
1. Detects your package manager (`opkg` / `apk`) and router CPU architecture (matching one of the 16 Go target builds).
2. Downloads matching `justclash`, `luci-app-justclash`, and optional language packages, verifying `SHA256SUMS`.
3. Installs the slim Mihomo core (`SaltyMonkey/justclash-core-slim`) by default (editable in LuCI).

In interactive mode it asks which translation package to install; automated runs install the English LuCI package. When finished, refresh LuCI and open **Services → JustClash**.

### Manual Installation

Download files from the **same release** on the [Releases](https://github.com/SaltyMonkey/justclash-go/releases) page:

- `justclash-<version>-linux-<arch>.{ipk,apk}` — static Go orchestrator matching your router CPU (packaged with `PKGARCH:=all`)
- `luci-app-justclash-<version>.{ipk,apk}` — optional LuCI interface
- `luci-i18n-justclash-{ru,zh}-<version>.{ipk,apk}` — optional UI translations
- `SHA256SUMS` — checksum manifest

After manual package installation, fetch the Mihomo core from **Services → JustClash → Status → Update core** or via SSH:

```sh
justclash resources core update
```

### First Setup

1. Follow [Getting Started](docs/getting-started.md) to install the packages and Mihomo core.
2. Read [Architecture & Lifecycle](docs/architecture.md) to understand which connections enter Mihomo.
3. Continue with either the [LuCI guide](docs/luci/first-setup.md) or the [Headless guide](docs/headless/README.md).

## Architecture

```mermaid
flowchart LR
    UCI["UCI & LuCI settings"] --> Orch["justclash (procd Go orchestrator)"]
    Cron["cron (justclash schedule)"] <-->|"control.sock"| Orch
    RPC["rpcd / ubus (justclash)"] <-->|"control.sock & mihomo.sock"| Orch
    Orch --> Config["/tmp/justclash/config.json"]
    Orch --> Net["nftables (fw4) & policy routing"]
    Orch --> DNS["dnsmasq hooks"]
    Orch <-->|"control.sock (0600)"| Ctrl["status / config/*/redacted / reload / core/restart / repair / bypass / backup / data / stop"]
    Orch <-->|"mihomo.sock"| Core["Mihomo core"]
    Config --> Core
    Core <-->|"HTTP(S) / WebSocket API"| UI["LuCI (13 CSR pages)"]
    Core <-->|"mihomo.sock"| CLI["justclash runtime CLI"]
    Core --> Providers["Proxy & rule providers"]
```

The orchestrator owns the full runtime lifecycle: configuration validation, preflight checks, `/tmp/justclash/config.json` generation, cron sync (`justclash schedule`), firewall/routing/DNS state management, ruleset (`fsnotify`), controller IP (`netlink`), and interface link (`netlink`) watchers with automatic recovery/resubscription backoff (`1 s` → `1 h`) and immediate resync, Mihomo supervision, Unix socket control, and clean teardown on stop. More details: [Architecture & Lifecycle](docs/architecture.md), [Sockets](docs/headless/sockets.md), and [Automation](docs/headless/automation.md).

## Screenshots

<p align="center">
  <img src=".github/assets/screenshots/status.png" alt="JustClash status dashboard" width="900"/>
</p>

<details>
<summary><b>More screenshots (Nodes, Routing, Connections, Rulesets, Logs)</b></summary>

<br/>

| Nodes | Routing |
| :---: | :---: |
| ![Node selection](.github/assets/screenshots/nodes.png) | ![Routing configuration](.github/assets/screenshots/routing.png) |

| Connections | Rulesets |
| :---: | :---: |
| ![Active connections](.github/assets/screenshots/connections.png) | ![Ruleset configuration](.github/assets/screenshots/rulesets.png) |

| Service logs | Realtime logs |
| :---: | :---: |
| ![Service logs](.github/assets/screenshots/service_logs.png) | ![Realtime logs](.github/assets/screenshots/realtime_logs.png) |

</details>

## CLI Overview

Use OpenWrt's service commands for normal lifecycle management:

```sh
service justclash start | stop | restart | reload | enable | disable | status
```

The `justclash` binary organizes direct commands into five groups:

| Group | Commands | Purpose |
| :--- | :--- | :--- |
| **Service Management** | `start`, `stop`, `runtime`, `schedule`, `version` | Orchestrator lifecycle, live Mihomo control, cron sync, and version info |
| **Live Control** | `reload`, `repair`, `bypass` | Actions over `control.sock` (require a running orchestrator) |
| **Configuration** | `config`, `cert` | Config initialization/entries/routes/rulesets and controller TLS certificates |
| **Resources** | `resources` | Check, update, or remove Mihomo core and refresh built-in data/catalogs |
| **Diagnostics & Logs** | `diag`, `logs`, `debug` | Runtime inspection, safe diagnostic reports, and service log access |

Run `justclash --help` on the router for exact flags and subcommands. For RPC access, see the [ubus API reference](docs/headless/ubus.md).

## Supported Architectures

Release builds compile static Linux binaries (`CGO_ENABLED=0`) for all 16 targets below and pack each into both `.ipk` (OpenWrt 24.x) and `.apk` (OpenWrt 25.x) packages.

<details>
<summary><b>View all 16 release targets</b></summary>

<br/>

| Release target | `GOARCH` | Extra Go env | Optional UPX |
| :--- | :--- | :--- | :---: |
| `386` | `386` | — | Yes |
| `amd64` | `amd64` | — | Yes |
| `arm64` | `arm64` | — | Yes |
| `armv5` | `arm` | `GOARM=5` | Yes |
| `armv6` | `arm` | `GOARM=6` | Yes |
| `armv7` | `arm` | `GOARM=7` | Yes |
| `loong64` | `loong64` | — | No |
| `mips-hardfloat` | `mips` | `GOMIPS=hardfloat` | Yes |
| `mips-softfloat` | `mips` | `GOMIPS=softfloat` | Yes |
| `mips64` | `mips64` | `GOMIPS64=hardfloat` | No |
| `mips64le` | `mips64le` | `GOMIPS64=hardfloat` | No |
| `mipsle-hardfloat` | `mipsle` | `GOMIPS=hardfloat` | Yes |
| `mipsle-softfloat` | `mipsle` | `GOMIPS=softfloat` | Yes |
| `ppc64le` | `ppc64le` | — | No |
| `riscv64` | `riscv64` | — | No |
| `s390x` | `s390x` | — | No |

> Release builds ship uncompressed binaries by default so Linux can demand-page them from flash instead of unpacking the entire executable into anonymous RAM. Optional UPX compression (`upx --best --lzma` + `upx -t`) remains available via `use_upx=true` (`workflow_dispatch`) or `USE_UPX=1` for the targets marked **Yes** above.

</details>

## Project Layout

| Path | Description |
| :--- | :--- |
| `src/` | Go module (`cmd/`, `app/`, `internal/`) implementing the orchestrator, compiler, nftables/routing/dnsmasq hooks, diagnostics, and CLI |
| `justclash/` | OpenWrt package definition, `procd` init script, `rpcd` backend (`justclash`), default UCI config, and built-in JSON catalogs |
| `luci-app-justclash/` | LuCI CSR frontend (13 views), RPC/Mihomo API clients, ESLint config, and `en` / `ru` / `zh_Hans` translations |
| `service.sh` | Online installer, architecture detector, checksum verifier, and core updater |
| `docs/` | Shared, `luci/`, and `headless/` user documentation and references |
| `.github/workflows/` | CI checks (`go vet/test/build`, LuCI ESLint) and multi-arch IPK/APK release pipeline |

## Documentation

| Topic | Guide |
| :--- | :--- |
| Documentation index | [docs/README.md](docs/README.md) |
| Installation & core setup | [Getting started](docs/getting-started.md) |
| Architecture, interception & lifecycle | [Architecture & Lifecycle](docs/architecture.md) |
| Security & external resources | [Security and access](docs/security.md) |
| Startup & general troubleshooting | [Troubleshooting](docs/troubleshooting.md) |
| **LuCI (Web UI)** | [Overview](docs/luci/README.md) · [First setup](docs/luci/first-setup.md) · [Routing & rules](docs/luci/routing-and-rules.md) · [DNS & exclusions](docs/luci/dns-and-exclusions.md) · [Maintenance & TLS](docs/luci/maintenance-and-tls.md) |
| **Headless (SSH / CLI)** | [Overview](docs/headless/README.md) · [CLI](docs/headless/cli.md) · [UCI](docs/headless/uci.md) · [Recipes](docs/headless/recipes.md) · [Maintenance & TLS](docs/headless/maintenance-and-tls.md) · [Sockets](docs/headless/sockets.md) · [Automation](docs/headless/automation.md) · [ubus API](docs/headless/ubus.md) |

## Compatibility & License

- **OpenWrt**: **24.x** (OPKG / `.ipk`) and **25.x** (APK / `.apk`).
- **License**: Licensed under the [GPL-2.0 License](LICENSE).
