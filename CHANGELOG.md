## [1.0.0_rc2] - 2026-12-28

Reliability and supervision update over `1.0.0_rc1`. Fully compatible with `1.0.0_rc1` configurations — no config migration is required.

### Added
- **Sudoku v2 (`tsudoku://`) URI support**: Added support for `tsudoku://` links and Sudoku v2 `sudoku://` links (including links with host taken from `httpht`, `udp`, `padding-rate`, `conns`, and `low-entropy` options, plus warnings when unsupported path prefixes are stripped for Mihomo `v1.19.36`). LuCI now accepts `tsudoku://` and hostless `sudoku://`/`tsudoku://` links on import.
- **Expanded conflict warnings in preflight checks**: Added `aether`, `podkop`, `tachyon`, `forkop`, `passwall2`, `sing-box`, `nikki`, and `netshift` to the list of detected conflicting services (non-blocking warnings).
- **Automatic retry backoff for background recovery and checks**: Added staged retry delays for initial port-occupancy checks (`250 ms` → `500 ms` → `1 s`), Mihomo restarts (`1 s` → `3 s` → `10 s`), ruleset/IP/interface watchers (`1 s` → `3 s` → `10 s` → `30 s` → `1 m` → `5 m` → `15 m` → `1 h`), and LuCI live-stream reconnects (`1 s` → `2 s` → `5 s` → `10 s`, resetting once connected).

### Changed
- **More resilient Mihomo supervision**: Health checks no longer block the main service loop, manual restarts and config reloads reset the restart retry budget and health check timer, and startup port checks fail faster when a port is already occupied.
- **LuCI `Routing` layout**: Widened the `Rules` summary column from `18%` to `24%` across routing tables for better readability.
- **Documentation & version bump**: Updated `README.md`, `README.ru.md`, and `docs/getting-started.md` with prerelease installation (`--version`) and `/tmp/service.sh` fallback instructions, BusyBox `ash` compatibility notes, and recovery behavior summaries. Bumped package version and doc examples to `1.0.0_rc2`.

### Fixed
- **Unlimited restarts on a hung Mihomo API socket**: Previously, a core that hung from startup could repeatedly reset its restart counter and loop forever instead of stopping at the retry limit. Now, a hung core only resets the restart budget if it previously answered a health check during that run.
- **Silent stops in IP and interface watchers**: Watchers now log errors, automatically resubscribe with backoff after netlink interruptions, and immediately re-check current state.
- **Ruleset watcher recovery**: Live ruleset file watching now automatically restarts with backoff after unexpected errors and resyncs active ruleset files, including when the working directory changes during backoff.
- **Stability & test reliability**: Expanded automated test coverage across URI parsing, preflight checks, watchers, and core recovery, and fixed flaky test checks.

## [1.0.0_rc1] - 2026-12-27

First release candidate of **JustClash Go** — a complete rewrite of the legacy shell-based **`justclash-owrt` (`0.160.0_rc1`)** into a static, zero-CGO Go orchestrator and CLI (`207` Go files / `35,614` lines, including `67` test files / `11,270` lines), while shrinking the shell footprint from `53` scripts (`10,733` lines) to `4` OpenWrt integration scripts (`2,186` lines: `service.sh`, `init.d/justclash`, `99-justclash`, `rpcd/justclash`). Moving execution from fork-heavy shell pipelines to a single in-process Go binary with cached config reuse, `encoding/json/v2` streaming, and `ubus`-native `rpcd` makes startup, reloads, diagnostics, and status polling dramatically faster (orders-of-magnitude fewer subprocess spawns on OpenWrt routers).

### At a Glance: `sh` (`justclash-owrt 0.160.0_rc1`) → `Go` (`justclash-go 1.0.0_rc1`)

| Area | Legacy `sh` (`justclash-owrt`) | New `Go` (`justclash-go`) |
| :--- | :--- | :--- |
| **Core engine** | `justclash.sh` + 52 shell scripts under `/usr/lib/justclash/` (`10,733` lines) | Single static `CGO_ENABLED=0` Go binary (`justclash`), `140` prod `.go` files (`24,344` lines) |
| **Runtime deps** | 15 packages (incl. `coreutils-base64`, `jq-full`, `openssl-util`, `inotifywait`, `libinotifytools`) | 10 packages (dropped `coreutils-base64`, `jq-full`, `openssl-util`, `inotifywait`, `libinotifytools`) |
| **Process model** | One-shot shell runner; no daemon control API, health loop, or crash recovery | Persistent Go orchestrator under `procd` (`GOGC=50`, `GOMEMLIMIT=16MiB`, `GOMAXPROCS=1`) with Unix control socket |
| **Live control** | None (full restart required for changes) | `/tmp/justclash/control.sock` (`12` endpoints): live `reload`, `repair`, `core/restart`, `bypass`, `backup`, `data/update`, redacted config |
| **Reloads & forks** | Full restart & subprocess chains on actions/status polls | Dramatically fewer reloads and forks: incremental layer hashing (`dns`/`routing`/`firewall`/`core_process`), in-place `fsnotify` `nftables` set updates, `control.sock`, and `ubus`-based `rpcd status` |
| **Speed & startup** | Slow shell startup & runtime (`awk`/`sed`/`jq`/`openssl`/`base64`/`curl` forks on every step) | **Much faster startup and runtime**: single in-process Go binary, cached config reuse (`config_reused: true`), `encoding/json/v2` streaming (`−37%` time / `−39%` memory / `−84%` allocs on `RedactMihomoConfig`, `−34%` memory on `FormatNFTablesJSON`), `O(selected)` ruleset index, and zero-alloc Go `1.27` iterators |
| **Diagnostics** | `diagnostics.sh` spawning `awk`/`sed`/`jq`/`ip`/`curl` pipelines | Fast in-process Go `diag` over `/proc/net`, netlink, and a single shared `nftables` snapshot, with topology redaction and order-preserving redacted config |
| **Crash recovery** | None (no Mihomo health probe or auto-restart loop) | Periodic health checks + up to **3 automatic restarts** (`1 s` → `3 s` → `10 s`), reset after `30 s` healthy uptime |
| **Ruleset watching** | External `inotifywait` process | Native `fsnotify` watcher (`250 ms` debounce, in-place `nftables` set updates, `FreeOSMemory` at `>= 64 KiB`) |
| **Controller & interfaces** | Static at startup | Netlink `controllerIPWatcher` (filtered by `LinkIndex`) updating controller bind live (incl. `api_tls=1`), plus `interfaceLinkWatcher` (`LinkSubscribe`, log & event history only) |
| **Data catalogs** | `*.rulesets.txt`, hardcoded `doh.sh` & `user_agents.sh` | Validated JSON (`rulesets.json`, `block.rulesets.json`, `doh.json`, `user_agents.json`) with staged atomic publish & inline SHA-256 |
| **State & telemetry** | Flat shell state | Layer hashes (`dns`, `routing`, `firewall`, `core_process`), `64`-entry ring buffer (`23` event types), sanitized `last_exit.json` |
| **CLI** | `justclash.sh` (service, `check`, `cert`, `config validate/show/reset`, `logs`, `resources`) | Cobra `justclash` (5 groups + `debug`): adds `reload`/`repair`/`bypass`, full `runtime`, `config` CRUD/reorder/`backup`/`restore`, `schedule list/remove`, `events`, `debug` |
| **`rpcd` / `ubus`** | `justclash-core` (`16` methods) | `justclash` (`18` methods), lightweight `ubus` running check, direct `logread \| tail`, `45 s` aligned timeouts |
| **New service options** | No scheduled backup/bypass; `ntpd_start` option | Adds `config_autobackup` (`dir`, `keep`, `cron`), `mihomo_scheduled_bypass` (`on`/`off` cron), and `nft_ipv6_reject_forwarded`; removes `ntpd_start` |
| **LuCI UI** | 13 CSR pages, no charts, no Overview widget | Redesigned `Status` (`24.8` → `44.8 KiB`: KPI cards, combo actions, live `uPlot` charts, Core/Orch RSS & uptime, config modals), new `Status → Overview` widget (`10a_justclash.js`), unified `0.25rem` / `color-mix()` badges, `nodes.js` glow |
| **Packaging** | Single arch-independent shell package | Static Go packages for **16 CPU architectures** × `.ipk` (OpenWrt `24.x`) and `.apk` (OpenWrt `25.x`) + `SHA256SUMS` |
| **Tests & CI** | `26` test scripts (`3,938` lines), `shfmt.yml` + `release.yml` | `67` Go test files (`11,270` lines), `checks.yml` (`vet`, `test`, `test -race`, build, ESLint 10, `sh -n`, `bash -n`, `ShellCheck`), `govulncheck.yml` |

### Breaking & Migration Changes (vs `sh`)

- **Version jump**: `0.160.0_rc1` → `1.0.0_rc1` across `src/app/constants/identity.go`, `justclash/Makefile`, `luci-app-justclash/Makefile`, `docs/headless/automation.md`, and `docs/headless/ubus.md`.
- **Renamed identifiers & paths**:
  - CLI binary: `justclash.sh` → `justclash`.
  - `rpcd`/`ubus` object: `justclash-core` → `justclash`.
  - Migration script: `99-justclash-migrate-config` → `99-justclash`.
  - Ruleset catalogs: `rulesets.txt`, `block.rulesets.txt`, `user.rulesets.txt`, `user.block.rulesets.txt` → `rulesets.json`, `block.rulesets.json`, `user.rulesets.json`, `user.block.rulesets.json`.
  - Repository: `SaltyMonkey/justclash-go` (default slim Mihomo core: `SaltyMonkey/justclash-core-slim`).
- **Removed legacy components & subcommands**:
  - Dropped runtime shell dependencies: `coreutils-base64`, `jq-full`, `openssl-util`, `inotifywait`, `libinotifytools`.
  - Removed `ntpd.sh` (NTP is now configured via Mihomo's built-in `ntp:` block and `nftables` UDP 123 modes).
  - Renamed `check` → `diag`; removed `check dns-proxy`, `check dns-external`, and the `logs system` alias.
  - Replaced standalone `rpcd` methods `core_check`, `hardware_id`, `check`, `config_show`, and `config_show_unsafe` with `diag`, `diag_unsafe`, `config_show_redacted`, `config_show_raw`, plus new `core_restart`, `reload`, `repair`, `bypass`, and `backup` methods.
- **State schema**: Runtime hashes in `/tmp/justclash/state.json` moved to `layers.dns`, `layers.routing`, `layers.firewall`, and `layers.core_process`.
- **Upgrade migrations (`99-justclash`)**: Keeps compatibility from `v0.90.13_rc4`:
  - Sets `header_hwid=-` on existing `proxy_provider` sections lacking `header_hwid` so upgrades never silently enable device identity headers.
  - Migrates legacy `REJECT` firewall modes to `DROP`, `nft_dns_udp_mode` → `nft_dns_mode`, `nft_ipv6_drop_forwarded` → `nft_ipv6_reject_forwarded`.
  - Maps legacy OpenWrt logical `controller_bind_interface` names (e.g., `lan`) to Linux device names (e.g., `br-lan`), skipping `"-"` (`127.0.0.1`).
  - Removes retired sections/options (`mixed_port_rules`, `final_rules`, `use_mixed_port`, `routing_mode`, `skip_environment_checks`, `ntpd_start`, `nft_apply_changes_router`, `fake_ip_exclude_{rulesets,geosites}`).
  - Strips retired `:resolve` suffixes from `enabled_list` (`direct_rules`, `proxy_group`, `proxies`) and `enabled_blocklist` (`block_rules`), preserving order and deduplicating.
  - Replaces obsolete lowercase `cdn.jsdelivr.net/gh/saltymonkey/mrs-parsed-data` default URL while keeping custom user URLs.
- **Go API & strictness**: Callers of `src/app/uri` must use `uri.Parse` (protocol-specific parsers are now private). Stricter validation rejects oversized URIs (`> 8192` bytes), control chars, non-exact `direct://...`, malformed percent encoding, invalid `user*.rulesets.json` values (`null`, `[null]`, wrong types), and trailing JSON tokens.

### Added (New in Go Rewrite vs `sh`)

#### Orchestration, Recovery & Telemetry
- **Unix control socket (`/tmp/justclash/control.sock`)**: `GET /status`, `GET /events`, `GET /config/service/redacted`, `GET /config/mihomo/redacted`, `POST /reload`, `POST /repair`, `POST /core/restart`, `POST /bypass/on`, `POST /bypass/off`, `POST /backup`, `POST /data/update` (`202 Accepted`), and `POST /stop`.
- **Mihomo supervision & auto-recovery** (`src/app/orchestrator/core_supervisor.go`): Periodic health monitoring (3 consecutive failed/hung probes trigger recovery), `defaults.CoreRestartRetries = 4` under `procd` (initial start + **3 automatic restarts** with `1 s`, `3 s`, `10 s` backoff; counter resets after `30 s` healthy uptime), superseded-start handling, and immediate `core_start_failure` exit on unlaunchable binaries. Foreground mode stays single-shot (`maxAttempts = 1`).
- **Incremental reconcile & layer hashing**: Independently hashes `dns`, `routing`, `firewall`, and `core_process` so unchanged layers are skipped on reload.
- **Netlink controller IP & interface link watchers** (`controller_watch.go`, `link_watch.go`): `controllerIPWatcher` watches `LinkIndex`-filtered IP changes with debounce and updates Mihomo's controller bind address live (including `api_tls=1`); `"-"` (`BindUnspecified`) stops the watcher and binds to `127.0.0.1`. `interfaceLinkWatcher` subscribes to `LinkSubscribe` (`1500 ms` debounce) for configured interfaces (incl. `mode='object'` `interface-name`) and records `up`/`down`/`missing` transitions to logs and `/events` without reloading. Both share unified `watcher installed:` / `Updated` / `Stopped` and `->` state-change log formatting.
- **Structured events & exit telemetry**: In-memory ring buffer (`64` entries) of `23` typed lifecycle events (incl. `interface.{up,down,missing}`; metadata only, no raw error strings or secrets) and `/tmp/justclash/last_exit.json`.
- **Network failure rollback**: On midway apply failures (occupied DNS/TProxy port, `ErrUpstreamAlreadyActive`, `nftables.Apply` or `dnsmasq.Update` failure), cleans up JustClash `nftables`/routing rules, restores `dnsmasq`, and stops cleanly.

#### Decoupled Architecture & Networking
- **Platform-neutral `network.Manager` interface** (`CompatFixes`, `Apply`, `StopWatcher`, `Cleanup`) with OpenWrt backend isolated under `src/app/network/openwrt/`, shared `routing/` and `rulesets/` packages, `platform_openwrt.go` groupings across domain packages, and OpenWrt diagnostics under `src/app/diag/openwrt/`.
- **Native `fsnotify` ruleset watcher**: Replaces `inotifywait`, monitoring `/tmp/justclash/rules` and parent dirs of absolute local `ipcidr/text` rulesets, debouncing writes (`250 ms`), merging IPv4/IPv6 prefixes via `netipx.IPSetBuilder`, updating `nftables` sets in place, and calling `debug.FreeOSMemory()` after updates `>= 64 KiB`.
- **Atomic `dnsmasq` transactions**: `uci batch` with separate `commit`, backup/restore on stop, external-modification guard (`ErrModifiedExternally`), and multi-section support.
- **Single-source CLI/LuCI defaults**: Embedded `src/app/constants/defaults/cli_defaults.json` validated against Go defaults (`cli_defaults_test.go`) and copied into LuCI during packaging.
- **Edge-only env parsing**: `ENV_JUSTCLASH_*` variables are read only in `src/cmd/` and passed explicitly into `orchestrator.Options` and logging.

#### CLI, Config, Backup, Streaming & Downloads
- **New `live control` CLI commands**: `reload`, `repair`, `bypass`.
- **New `runtime` CLI suite**: `proxy {list,select,reset,delay}`, `connections {list,count}`, `close-connection`, `memory`, `traffic`, `providers`, `update-providers`, `update-provider`, `rules`, `rule`, `logs`.
- **New headless `config` management**: `config init`, `config backup` / `config restore` (`tar.gz`, mode `0600`, strict JSON validation and rollback on partial failure), `config {proxy,provider,group,inbound} {add,set,show,list,enable,disable,remove,reorder}`, `config route {list,add,remove}`, and `config ruleset {list,add,remove}`. Route/group list flags support both repeated flags and CSV-quoted comma-separated lists preserving input order.
- **New `schedule` commands**: `schedule list` and `schedule remove` alongside `schedule sync`.
- **New `events` & `debug` commands**: `events`, `debug watch`, and `debug parse {uri,provider,group}`.
- **`encoding/json/v2` + streaming redacted config viewer**: Migrated `src/` off `encoding/json` v1 to Go `1.27` built-in `encoding/json/v2` and `encoding/json/jsontext` (`json.Deterministic(true)`, `omitzero`). `config show mihomo` / `GET /config/mihomo/redacted` streams JSON via `jsontext.NewDecoder` / `NewEncoder` preserving key order, number precision, and unescaped HTML characters without allocating full `map[string]any` trees, rejecting empty input or trailing tokens. Verified on `router-test` (`linux/arm64`): `−64 KiB` stripped binary, `RedactMihomoConfig` `−37%` time / `−39%` memory / `−84%` allocs, `FormatNFTablesJSON` `−34%` memory.
- **Go `1.27` modernization**: Adopted `cmp.Or`, `errors.AsType[T]`, `slices.Sorted(maps.Keys(...))`, `new(val)` instead of `ptr[T]`, zero-alloc `strings.Lines` / `SplitSeq` / `FieldsSeq` / `EqualFold` & `bytes.Lines`, and `t.Context()`.
- **Optional `https-dns-proxy` (Yandex DoH) in `service.sh`**: Added `--with-https-dns-proxy` flag and interactive menu option `8` to install and pre-seed injection-free `/etc/config/https-dns-proxy` (`listen_addr '::'`, port `5053`, Yandex DoH, no `dnsmasq`/firewall injections, cleans leftover notrack file, checks port conflicts, and does not add `nobody` to `nft_skuid_exclude_router`).
- **Inline SHA-256 downloads**: `httpclient.Client.DownloadToFileSHA256` (`io.TeeReader`) hashes downloaded Mihomo core archives and JSON catalogs during download without re-reading them from `tmpfs`.
- **Native Go crypto/TLS & URI engine**: Replaces `openssl-util` and `coreutils-base64`; supports `direct`, `socks`/`socks5`/`socks5h`/`socks5+resolve`, `http`, `https`, `sudoku`, `ssh`, `mierus`, `hysteria2`/`hy2`, `trojan`, `ss`, `vmess`, and `vless` (XHTTP, XMUX, REALITY, gRPC, WS early data, wrappers).

#### LuCI, Packaging, CI & Documentation
- **Redesigned `Status` page (`pages/status.js` + `lib/status_charts.js` + `lib/status_runtime.js`)**: KPI cards, combo action buttons, live `uPlot` traffic, Core/Orchestrator memory, and connections charts, separate Core vs Orchestrator uptime/RSS, restart counter, reload error alert, and redacted/raw config viewer modals.
- **`Status → Overview` widget (`status/include/10a_justclash.js`)**: Status badge (`Running`/`Starting`/`Stopping`/`Stopped` at native `1em` font size with color dot), `cbi-section-actions` controls (`Start`/`Stop`, `Restart`, `Restart core`, `Enable/Disable bypass`), uptime, restarts, package/core versions, RSS memory, reload timestamp/error, and quick navigation links.
- **New `Service` tab options (`pages/service.js`)**: Scheduled config backups (`config_autobackup`, `config_backup_dir`, `config_backup_keep`, `config_cron_backup_string`), scheduled bypass window (`mihomo_scheduled_bypass`, `mihomo_cron_scheduled_bypass_on_string`, `mihomo_cron_scheduled_bypass_off_string`), and `nft_ipv6_reject_forwarded`.
- **`Routing` `Rules` summary column (`pages/routing.js`)**: Added a shared right-aligned `Rules` column (`18%`) to `proxies`, `proxy_group`, `block_rules`, and `direct_rules` with breakdown chips (`Rulesets: N`, `Geo: N`, `Domains: N`, `IP: N`, `Ports: N`), details modal (`ui.showModal`, added missing `"require ui";`), `Unknown` badge for missing catalog IDs, dynamic `cbi-section-actions` width sync for `block_rules`/`direct_rules`, and `po/` translations (`en`/`ru`/`zh_Hans`).
- **Fast in-process diagnostics (`src/app/diag/`)**: Replaces shell `diagnostics.sh` subprocess chains with native Go checks over `/proc/net`, netlink, and a single shared `nftables` table snapshot.
- **16-architecture `.ipk`/`.apk` releases**: `386`, `amd64`, `arm64`, `armv5`, `armv6`, `armv7`, `loong64`, `mips-hardfloat`, `mips-softfloat`, `mips64`, `mips64le`, `mipsle-hardfloat`, `mipsle-softfloat`, `ppc64le`, `riscv64`, `s390x` with `PKGARCH:=all`, `RSTRIP:=:`, `STRIP:=:`, `SHA256SUMS`, `keep.d` preserving `api-{cert,key}.pem`, `justclash.bak`, and `/usr/bin/mihomo`, and APK `CONFLICTS` patching in `Docker-compose.yml`.
- **CI workflows**: `checks.yml` (`go vet`, `go test`, `go test -race` with `CGO_ENABLED=1`, static `CGO_ENABLED=0` build, ESLint 10, `sh -n`, `bash -n`, `ShellCheck`), `govulncheck.yml`, `ci.yml`, and `release.yml`.
- **Expanded documentation**: Bilingual `README.md`/`README.ru.md`, `CONTRIBUTING.md`/`CONTRIBUTING.ru.md`, `AGENTS.md` (with live OpenWrt testing guide and known quirks), `SECURITY.md`, `DISCLAIMER.md`, and split `docs/{luci,headless}/` guides.

### Changed (Refinements Over Legacy Behavior)

- **`rpcd` efficiency & alignment**: Replaced `/etc/init.d/justclash running` with `ubus -S call service list` + `jshn.sh` parsing in `is_service_running()`, simplified `logread -e justclash` to a direct `logread | tail` pipe (no full log buffering in shell memory), aligned control POST timeout to `45 s`, and initialized `svc_instances`/`svc_type` for clean ShellCheck (`SC2154`).
- **LuCI visual consistency**:
  - Unified all badge `border-radius` values to `0.25rem` across `nodes`, `routing`, `inbounds`, `connections`, `rules`, `rule_providers`, `rulesets`, `realtime_logs`, and `service_logs`.
  - Replaced hardcoded `rgba(...)` badge colors in `rulesets`, `realtime_logs`, and `service_logs` with `color-mix(in srgb, var(...))`.
  - Scoped subtle `box-shadow` glow solely to `nodes.js` (active/hover/focus node cards, group action buttons, provider cards, group badges).
  - Simplified `proxy_provider` `Type` column in `routing.js` to always display `HTTP` (removing the unused `LOCAL` display fallback and scheme label).
  - Updated `controller_bind_interface` description in `proxy.js` and `po/` files from "all available addresses" to `127.0.0.1` to match actual runtime behavior.
  - Updated `translation-sync.sh` to include `10a_justclash.js` and added missing `"Failed to restart the service."` translations (`.pot`, `ru`, `zh_Hans`).
- **README & docs accuracy**: Reorganized `## Features` in `README.md` and `README.ru.md` by functional area, split `nftables` (`doh.json`), `dnsmasq`, and Mihomo DNS into separate rows, removed the nonexistent `NTP readiness` claim, clarified JSON runtime config generation, updated recovery docs to 3 restarts (`1 s`, `3 s`, `10 s`), renamed the UPX matrix column to `Optional UPX` / `Опциональный UPX`, and documented `interfaceLinkWatcher`, `interface.{up,down,missing}` events, and `no-resolve`-only `ipcidr` rulesets.

### Hardening & Bugfixes in `1.0.0_rc1`

- **Proxy URI parser hardening**:
  - Enforced the `8192`-byte URI length limit (matching LuCI) and rejected decoded ASCII control characters (`\r`, `\n`, `\x00`) across `server`, `sni`, `host`, `path`, `headers`, and `EarlyDataHeaderName`.
  - Required exact `direct://` (rejecting `direct://anything`).
  - Propagated `percentDecode` errors for wrapper and credential parameters (`shadow-tls-password`, `restls-password`, `jls-password`, `obfs-password`, `certificate`, `privateKey`, `sid`, `ech`, SSH password/private-key) instead of silently dropping them.
  - Errors identify the protocol without echoing input values; VLESS, VMess, and Trojan imports decode percent-encoded security modes and reject unknown security modes, missing REALITY keys, and malformed percent encoding in key/encryption parameters.
  - VLESS XHTTP imports reject malformed extra JSON, invalid download settings, unsupported modes, and `stream-one` with `downloadSettings`; accept both `password` and `publicKey` in REALITY settings; honor explicit TLS/cert-verify overrides (clearing inherited REALITY); keep large numeric values in decimal form for XHTTP/XMUX ranges.
  - Legacy VMess profiles retain REALITY parameters; WebSocket early-data extraction preserves empty values, repeated keys, and encoding.
- **`dnsmasq` UCI runner**: Removed `-q` from `uci batch` and moved `commit` outside batch execution so errors (which exit `0` inside `uci batch`) are detected; made `parseUCIShow` quote-aware (`scanUCIShowRHS`) and ignored options outside `dnsmasq` sections (preventing crashes on multiline quoted values in unrelated `/etc/config/dhcp` sections); detached `(*uciTx).revert` via `context.WithoutCancel` + timeout so `/tmp/.uci/dhcp` is still cleaned up after cancellation.
- **Rulesets watcher timer race**: Stopped removed timers in `SetRefs` and checked `rw.closed || rw.timers[ref.Name] != t` in callbacks so stale timers cannot delete replacement timers or fire after removal.
- **Bridge netfilter hooks**: `disableBridgeHooks` now checks and disables IPv4 and IPv6 sysctl hooks independently instead of returning early when IPv4 is already `"0"`.
- **Backup restore validation**: Switched `user*.rulesets.json` validation from `[]json.RawMessage` to `[]*RulesetEntry` (rejecting `null`, `[null]`, and invalid element types) and fixed `TestRestoreRollsBackOnPartialFailure` (dangling symlink) to exercise real Linux rollback.
- **Logging, process & memory hygiene**: Moved error checks (`error`, `erro[`, `erro `) ahead of `warn` in `classifyFallback`, removed bare `"erro"` substring matching, trimmed `\r\n` before boundary truncation in `readBoundedLine`, updated `process.StopMatching` to signal all matching PIDs and return `errors.Join(errs...)`, cloned `State` strings in `procnet`, added `CloseIdleConnections()` cleanup on HTTP downloads, bounded `StreamLogs`/`readUnixFirstJSONLine`, stopped `status_charts.js` from rebuilding empty `uPlot` charts every `3 s` while stopped, and cleared `logEntries.length = 0` in `realtime_logs.js` `cleanup()`.
- **Ruleset catalog indexing & `:resolve` removal**: Indexed `routingRulesets` / `blockRulesets` once by ID (`O(selected)` lookup preserving UCI `enabledList` order), added `skip unknown ruleset` and duplicate warnings (removing the early `len(catalog) == 0` return), switched HTTP/HTTPS scheme checks to case-insensitive `strings.EqualFold`, retired `:resolve` (always emitting `no-resolve` for `ipcidr`, removing duplicate dropdown items in `routing.js` and unused `.po` strings, with UCI cleanup in `99-justclash`).
- **IPv6 DNS redirect for excluded clients**: Moved `meta nfproto ipv6 return` from `dns_hijack` into `dns_clients` before `DNSMode == "HIJACK"` and extended `excludedIP6` parsing when `ExcludedHijackDNSPort > 0`.
- **Terminal color detection**: Updated `shouldUseColor` so empty `NO_COLOR=""` no longer disables color (`no-color.org`) and `TERM=dumb` disables ANSI escapes.
- **Schedule & test fixes**: Tightened `ValidateBackupDir` (rejecting `# * ? [ ] ~`) and `ValidateCron` (rejecting `0`/`00` for day-of-month and month); fixed stale assertions in `logging_test.go`, `orchestrator_test.go` (incl. `TestControlStopDuringStartup` using `markRunning`), and `diag_test.go`; added tests for `shouldUseColor`, excluded IPv6 DNS redirect, `indexRulesetCatalog` / `buildRulesetBundle`, `collectWatchedInterfaces` / `interfaceLinkWatcher`, `recoverCore`, hung `CheckHealth`, `controllerIPWatcher` (`api_tls=1`), and midway `reconcile` rollback.
