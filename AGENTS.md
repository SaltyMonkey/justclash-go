# AGENTS.md

Instructions for AI coding agents working in **JustClash** (`github.com/SaltyMonkey/justclash-go`), a Go-powered OpenWrt traffic orchestration service and native LuCI CSR interface for Mihomo.

## Repository Overview

- **Canonical repository**: `SaltyMonkey/justclash-go` (note: local checkout folder may be named `justclash-go-owrt`).
- **Go module**: `github.com/SaltyMonkey/justclash-go/src` in `src/` (Go `1.27`, static `CGO_ENABLED=0` Linux builds).
- **Packaging targets**: OpenWrt `24.x` (OPKG / `.ipk`, SDK `openwrt/sdk:x86-64-24.10.0`) and OpenWrt `25.x` (APK / `.apk`, SDK `openwrt/sdk:x86-64-25.12.4`).
- **Workspace note**: This checkout may not have a `.git` directory; use filesystem commands rather than assuming `git` works.
- **Formatting baseline** (`.editorconfig`): UTF-8, LF line endings, trim trailing whitespace; 4 spaces for general files, tabs (width 4) for `*.go`.

## Directory Map

| Path | Responsibility |
| :--- | :--- |
| `src/` | Go module root (`main.go`, `go.mod`, `go.sum`). Run Go commands with `go -C src ...` (or `working-directory: src`). |
| `src/cmd/` | Cobra CLI (`root.go` defines 5 groups: `service`, `control`, `config`, `resources`, `diag`). Entry point for `ENV_JUSTCLASH_*` env parsing. |
| `src/app/` | Domain packages: `cert`, `config`, `constants`, `core`, `diag`, `generator`, `logs`, `network`, `orchestrator`, `preflight`, `resources`, `schedule`, `sysinfo`, `uri`, `workdir`. |
| `src/cmd/platform_openwrt.go` | Registers the `cert uhttpd` subcommand. Shared certificate commands live in `cert.go`. |
| `src/app/constants/` | identity.go holds version and program identity. defaults/ holds service, network and CLI defaults. paths/ holds file paths. policy/ holds application limits and timeouts. Keep internal packages independent of app policy. |
| `src/app/diag/` | Shared reports call `platform_openwrt.go` for platform diagnostics. The `openwrt/` subpackage handles nftables and DNSMasq. Preserve the shared table snapshot and caller context. |
| `src/app/network/` | `Manager` exposes `CompatFixes`, `Apply`, `StopWatcher` and `Cleanup`. The OpenWrt implementation owns routing, firewall, ruleset updates and DNSMasq. Shared packages include `routing` and `rulesets`. Apply, cleanup and diagnostics use `routing.Config.WithDefaults()` for unset routing parameters. |
| `src/app/resources/` | Stages and publishes catalog updates. The `doh` and `useragent` subpackages own their catalog formats and provide `LoadFile` and `ValidateFile`. The generator calls `useragent.PickRandom` on its cached list. |
| `src/app/orchestrator/` | Service orchestrator split by responsibility: `orchestrator.go` (lifecycle/loop), `reconcile.go`, `core_supervisor.go`, `platform_openwrt.go` (retry budget), `watchers.go`, `controller_watch.go`, `control.go` (Unix socket API), `status.go`, `spec.go`, `system.go`. |
| `src/internal/` | Shared low-level helpers: `fsutil`, `httpclient`, `ipset`, `jsonutil`, `logging`, `netlink`, `process`, `procnet`, `uci`, `unixhttp`, `watcher`. |
| `justclash/` | OpenWrt package `Makefile` (`PKGARCH:=all`, `RSTRIP:=:`, `STRIP:=:`), `files/etc/init.d/justclash` (`procd`), `files/usr/libexec/rpcd/justclash` (`ubus` backend), `files/etc/config/justclash`, `files/etc/justclash/*.json`, `files/etc/uci-defaults/99-justclash`. |
| `luci-app-justclash/` | LuCI CSR frontend (`htdocs/luci-static/resources/view/justclash/{common.js,api/,components/,lib/,pages/}`), `root/usr/share/rpcd/acl.d/luci-app-justclash.json`, ESLint 10 (`package.json`, `eslint.config.mjs`), i18n (`po/templates/`, `po/ru/`, `po/zh_Hans/`, `translation-sync.sh`). |
| `service.sh` | Online installer, package manager detection (`opkg`/`apk`), CPU arch mapping (`detect_justclash_arch()`), `SHA256SUMS` verification, and Mihomo core installer. |
| `docs/` | User documentation split into shared guides, `docs/luci/`, and `docs/headless/` (`cli.md`, `uci.md`, `recipes.md`, `maintenance-and-tls.md`, `ubus.md`). |
| `README.md` / `README.ru.md` | Bilingual repository landing pages with top-level language switcher. |
| `.github/workflows/` | `ci.yml` and `release.yml` call `checks.yml` for Go vet/test/build, LuCI ESLint, shell syntax and ShellCheck. `govulncheck.yml` runs separately on manual dispatch. Release builds for 16 architectures, IPK/APK packaging and publication require successful checks and version validation. |
| `Dockerfile-ipk`, `Dockerfile-apk`, `Docker-compose.yml` | Local containerized Go + OpenWrt SDK build definitions. |

## Critical Cross-File Invariants

1. **Keep version synchronized in 2 places** (and matching `^[0-9]+\.[0-9]+\.[0-9]+(_rc[0-9]+)?$`):
   - `justclash/Makefile` (`PKG_VERSION:=...`)
   - `luci-app-justclash/Makefile` (`PKG_VERSION:=...`)
   - `.github/workflows/release.yml` (`check-version`) fails the release if either diverges or differs from the target version. Versions containing `_rc` are published as prereleases.
   - `src/app/constants/identity.go` keeps `var Version = "dev"` as the source default; releases, `justclash/Makefile`, Dockerfiles, and `Docker-compose.yml` inject the version (or `dev-YYYY-MM-DD` when `PKG_VERSION` is empty in Docker builds) via `-ldflags`.
2. **Single source of truth for CLI defaults**:
   - `src/app/constants/defaults/cli_defaults.json` is tested against Go defaults by `src/app/constants/defaults/cli_defaults_test.go`.
   - Packaging (`luci-app-justclash/Makefile` and `Docker-compose.yml`) copies `src/app/constants/defaults/cli_defaults.json` into `htdocs/luci-static/resources/view/justclash/cli_defaults.json`. Do not maintain a second copy.
3. **Reuse shared Go helpers — do not reimplement them**:
   - Unix socket HTTP client/streaming: `src/internal/unixhttp` (do not add ad-hoc Unix `http.Client` helpers in `app/`).
   - `/proc/net/{tcp,tcp6,udp,udp6}` parsing: `src/internal/procnet`.
   - Ruleset catalog schema & loading (`rulesets.json`): `config.ReadRulesetsFile` / `config.LoadRulesetCatalog`.
   - DoH catalog schema (`doh.json`): `doh.Data` / `doh.LoadFile`.
   - `routing-mark` extraction from `proxy_link_object`: `config.ExtractProxyObjectRoutingMark`.
   - Orchestrator `/status` and Mihomo `/version` probes: `orchestrator.GetStatus` and `core.ReadRuntimeVersion`.
4. **Environment variables stay at the CLI edge**:
   - Read `ENV_JUSTCLASH_*` (`ENV_JUSTCLASH_RUN_CONTEXT`, `ENV_JUSTCLASH_WAIT_WAN_MAX`, `ENV_JUSTCLASH_BOOT_DELAY`) only in `src/cmd/` (`helpers.go`, `start.go`, `root.go`).
   - Pass them explicitly into `orchestrator.Options` and `logging.InitDefaultWithContext(...)`. Do not add `os.Getenv("ENV_JUSTCLASH_...")` inside `app/` or `internal/`.
5. **`nftables.Config` hash contract**:
   - Runtime state stores network hashes under `layers.dns`, `layers.routing` and `layers.firewall`.
   - `src/app/network/openwrt/spec.go` hashes embedded `nftables.Config` directly with sorted, sanitized ruleset names. The orchestrator adds the core process hash.
   - Fields that must not trigger nftables layer reloads carry `json:"-"` tags in `src/app/network/openwrt/nftables/types.go`.
6. **Runtime paths, sockets, and permissions**:
   - Keep paths in `src/app/constants/paths/files.go` and `src/app/constants/paths/platform_openwrt.go` (`/tmp/justclash/{config.json,state.json,mihomo.sock,control.sock}`, `/etc/justclash/*`, `/etc/config/justclash`) aligned with `justclash/files/etc/init.d/justclash`, `justclash/files/usr/libexec/rpcd/justclash`, and `justclash/Makefile`.
   - Sensitive files (`/etc/config/justclash`, `/etc/justclash/user.rulesets.json`, `/etc/justclash/user.block.rulesets.json`) are listed in `conffiles` and installed with mode `0600`.
7. **Multi-arch release matrix parity**:
   - All 16 static targets in `.github/workflows/release.yml` (`386`, `amd64`, `arm64`, `armv5`, `armv6`, `armv7`, `loong64`, `mips-hardfloat`, `mips-softfloat`, `mips64`, `mips64le`, `mipsle-hardfloat`, `mipsle-softfloat`, `ppc64le`, `riscv64`, `s390x`) must match `detect_justclash_arch()` and download globs in `service.sh`.
   - Release asset naming: `justclash-${VERSION}-linux-${arch}.{ipk,apk}`, `luci-app-justclash-${VERSION}.{ipk,apk}`, `luci-i18n-justclash-{ru,zh}-${VERSION}.{ipk,apk}`, plus `SHA256SUMS`.
   - Keep `PKGARCH:=all`, `RSTRIP:=:`, and `STRIP:=:` in `justclash/Makefile` so prebuilt static Go binaries are repacked without foreign-arch stripping.
8. **Repository & CLI naming**:
   - Always use `SaltyMonkey/justclash-go` (never `justclash-go-owrt` or legacy `saltymonkey/justclash`).
   - The Go CLI binary is `justclash` (not legacy `justclash.sh`).
   - Default slim Mihomo core repo is `SaltyMonkey/justclash-core-slim`.
9. **Bilingual README & LuCI i18n parity**:
   - When updating `README.md` (features, install URLs, CLI overview, architectures, badges, screenshots, links), apply the matching update to `README.ru.md` and verify internal heading anchors and local links in both files.
   - Keep `luci-app-justclash/po/` translations (`en` built-in, `ru`, `zh_Hans`) aligned when changing user-facing LuCI strings.
10. **`proxy_provider` `override_*` parity**:
    - Adding or changing an `override_*` option spans `src/app/generator/{schema,outbounds}.go`, `src/app/config/{sections,entries}.go`, `src/cmd/config_entries.go`, `luci-app-justclash/htdocs/luci-static/resources/view/justclash/pages/routing.js`, and `luci-app-justclash/po/`.
    - Store optional unset overrides (such as `override_tfo`) by omitting the UCI key (`rmempty = true`) rather than setting `""`.

## Go Guidelines

- Files named `platform_openwrt.go` group platform code within each package. The filename alone adds no Go build constraint. This also applies to `config/fingerprint_openwrt.go`.
- Use `schedule.LoadSettings` for file-based schedule and backup settings. Use `schedule.SettingsFromConfig` when reconcile already has a parsed configuration.
- Keep the inbound `exit_rule` default in `defaults.InboundExitRule` across validation, CLI defaults and generation. Firewall modes use `defaults.NFTMode`.
- Keep the OpenWrt retry policy in `orchestrator.Options.coreRestartAttempts`. The supervisor owns backoff and recovery. In `internal/logging`, `platform_openwrt.go` selects console output and `syslog.go` implements the syslog sink.
- Keep UCI filtering in `config.FilteredUCIHash` and the platform fingerprint prefix in `workdir/platform_openwrt.go`. Preserve the legacy `uci` label and field order when refactoring.
- Keep `CGO_ENABLED=0` compatibility for all Linux targets (no cgo dependencies).
- Keep `src/app/orchestrator` cohesive — add or update files within the existing package split rather than fragmenting into unnecessary new packages.
- Maintain strict validation and atomic file writes where config/state/UCI files are touched.
- Do not blindly run `gofmt -w` on unrelated untouched files; pre-existing column-alignment diffs exist in a few files.
- When changing defaults under `src/app/constants/`, check whether `src/app/constants/defaults/cli_defaults.json` and `cli_defaults_test.go` must be updated too.
- In `Docker-compose.yml`, keep `- PKG_VERSION` without a fallback placeholder so an empty env var triggers the `dev-YYYY-MM-DD` `-ldflags` branch instead of injecting a dummy version.

## OpenWrt, `init.d` & `rpcd` Guidelines

- **`justclash/files/etc/init.d/justclash`**:
  - Uses `USE_PROCD=1`, sets `GOGC=50`, `GOMEMLIMIT=16MiB`, `GOMAXPROCS=1`, and `ENV_JUSTCLASH_RUN_CONTEXT=procd`.
  - `reload_service` sends `POST /reload` to `/tmp/justclash/control.sock` via `curl --unix-socket` when the socket exists, otherwise falls back to `stop` / `start`.
- **`justclash/files/usr/libexec/rpcd/justclash`**:
  - POSIX `sh` (`dash`/`ash` compatible). Build and parse JSON through `/usr/share/libubox/jshn.sh` — never via shell string interpolation.
  - LuCI polls `status` every `3000 ms` (`lib/status_runtime.js`). Keep `emit_status()` lightweight and avoid unnecessary `fork/exec` (especially spawning the full Go binary on every poll on low-end MIPS/ARM routers).
- **RPC ACL**:
  - `luci-app-justclash/root/usr/share/rpcd/acl.d/luci-app-justclash.json` controls all permitted `ubus` methods, UCI configs, and file reads/writes. Adding a new `ubus` method or file path requires updating this ACL; enriching an existing method's response (e.g., `justclash.status`) does not.
- **APK conflicts**:
  - `Docker-compose.yml` patches `include/package-pack.mk` to emit `addprefix !,$(CONFLICTS)` for APK builds because `apk` has no separate `conflicts` field.
- **`service.sh`**:
  - POSIX `sh` / `dash`-compatible syntax (`# shellcheck shell=dash`), `LF` line endings (never `CRLF`).
  - Preserves `user.rulesets.json` and `user.block.rulesets.json` (not legacy `.txt`) during cleanup/updates.
  - Uses `SHA256SUMS` verification and fails if required package matches are missing.

## LuCI Frontend Guidelines

- All views live under `luci-app-justclash/htdocs/luci-static/resources/view/justclash/` as zero-build LuCI CSR scripts (`"use strict";`, `"require ..."`) — no bundler, no external runtime CDN dependencies.
- **ESLint 10** (`luci-app-justclash/eslint.config.mjs`):
  - `ecmaVersion: 11` (ES2020), `sourceType: "script"`.
  - Browser, LuCI, and module globals are explicitly listed in `eslint.config.mjs`; declare any new bare global/alias there.
  - If vendoring a minified third-party library into `htdocs/`, exclude it in `eslint.config.mjs` (or keep UI code dependency-free).
- **Styling**:
  - Stick to native LuCI classes (`.cbi-map`, `.cbi-section`, `.cbi-button`) and CSS variables (`--border-color-medium`, `--background-color-medium`, `--background-color-high`, `--text-color-medium`, `--success-color-*`, `--error-color-*`).
  - Preserve dark mode (`:root[data-darkmode="true"]`) and responsive breakpoints.
- **Polling & WebSocket lifecycle**:
  - Use `lib/status_runtime.js` / `lib/socket.js` patterns.
  - Guard DOM updates and reconnects with `document.body.contains(...)`, pause polling/WebSockets on `document.hidden`, and only reconnect WebSockets while the service is running.
  - Clean up timers, WebSockets, and event listeners on unmount / `beforeunload`.
- **Pages (13 views)**: `status`, `nodes`, `connections`, `rules`, `rule_providers`, `routing`, `rulesets`, `dns`, `proxy`, `inbounds`, `service`, `service_logs`, `realtime_logs`.
- **`common.js` presets**: `pages/proxy.js` indexes `common.defaultUaPresets[1]` for the default (`"__mihomo__"`) — update it if reordering `defaultUaPresets`, and keep `pages/routing.js` iterating without `.reverse()`. Keep `defaultBootstrapDnsServers` IP-only (no hostnames); `defaultDnsServers` is ordered `UDP → DoT → DoH`.

## Verification Commands

### CI checks (run from repo root)

```sh
# Go (matches .github/workflows/checks.yml)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C src vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C src test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C src build -trimpath -gcflags="all=-l" -o /tmp/justclash .

# Go vulnerability scan (requires access to the Go vulnerability database)
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
(cd src && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 govulncheck ./...)

# LuCI ESLint (Node 22 in CI)
npm --prefix luci-app-justclash ci
npm --prefix luci-app-justclash run lint

# Shell syntax and ShellCheck
sh -n service.sh
sh -n justclash/files/usr/libexec/rpcd/justclash
sh -n justclash/files/etc/init.d/justclash
sh -n justclash/files/etc/uci-defaults/99-justclash
bash -n luci-app-justclash/translation-sync.sh
shellcheck service.sh justclash/files/usr/libexec/rpcd/justclash \
    justclash/files/etc/init.d/justclash justclash/files/etc/uci-defaults/99-justclash \
    luci-app-justclash/translation-sync.sh
```

### Windows development environment notes

- Several Go packages are Linux-only (`syscall.Kill`, `syscall.Stat_t`, `NETLINK_ROUTE`, `syslog.Writer`), so `go -C src test ./...` will not run natively on Windows.
- Verify Go changes on Windows with:
  1. Cross-check: `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go -C src vet ./...` and `go -C src build ./...`
  2. With the Linux target variables still set, compile tests using `go -C src test -c -o <output-directory> <packages>`. Compile `./app/diag/openwrt` separately from the other packages with a distinct output filename. It shares the default `openwrt.test` name with `./app/network/openwrt`. Restore the native target before running Windows tests.
  3. Run portable Windows tests: `go -C src test ./app/constants/... ./app/logs ./app/network/rulesets ./app/uri ./app/resources/doh ./app/resources/useragent ./internal/ipset ./internal/jsonutil ./internal/procnet ./internal/watcher` (and `./internal/unixhttp` where Unix socket bind is permitted)
- Always report explicitly which checks ran and which Linux-only/Docker checks could not be executed. Do not claim unrun tests passed.

### Testing on a live OpenWrt router (optional)

- Compile stripped static test binaries for the router's Go arch (`GOOS=linux GOARCH=<arch> CGO_ENABLED=0 go -C src test -c -ldflags="-s -w" -o <pkg>.test ./<pkg>`), upload with `scp -O` (Dropbear on OpenWrt 25.x has no `sftp-server`), run one binary at a time under `/tmp` to avoid exhausting `tmpfs`, and delete temporary files afterward.
- Five packages (`app/config`, `app/generator`, `app/resources`, `app/resources/doh`, `app/resources/useragent`, `internal/uci`) include tests that read repository fixtures under `justclash/files/` relative to each package directory; those specific tests need the matching repo files when run outside the source tree.
- For service/network changes on a test router, check: `sh -n` on BusyBox `ash`, `ubus call justclash status` (stopped, starting, running), `fw4 reload`, `/etc/init.d/dnsmasq restart`, `kill -9` on `mihomo` only (orchestrator restarts it), fault rollback (`ErrUpstreamAlreadyActive`, invalid `justclash_applied`, occupied DNS port), and `rpcd` ACL access via `ubus call session`.
- Before replacing `/usr/bin/justclash` or `rpcd`, back up existing files and verify whether the target uses `justclash` or a legacy `justclash-core` rpcd object name.

### Before finishing a task

- Verify relative links and heading anchors if you edited `README.md`, `README.ru.md`, or `docs/`.
- Verify `LF` line endings (`CRLF=0`) on modified shell scripts (`service.sh`, `init.d`, `rpcd`, `uci-defaults`).
- Re-check version consistency across `justclash/Makefile` and `luci-app-justclash/Makefile` if touching release metadata.

## Known Quirks & Existing Gaps

Do not "fix" these unless the task specifically asks for it; keep them in mind when debugging or editing nearby code:

- OpenWrt's `uci batch` always exits `0` and keeps executing subsequent lines after a sub-command fails, and `-q` suppresses stderr errors. Keep `commit` outside `uci batch` and treat non-empty combined output as an error (`src/app/network/openwrt/dnsmasq/uci_runner.go`).
- OpenWrt's `libuci` deletes an option on `uci set key=''` instead of storing an empty string (confirmed live on OpenWrt 25.12.5). `fakeRunner` in `src/app/network/openwrt/dnsmasq/dnsmasq_test.go` preserves `""`, so it masks this behavior.
- In `src/app/config/backup_test.go`, `TestRestoreRollsBackOnPartialFailure` uses a dangling symlink (not a regular file) for `blocker` so `os.Stat` returns `ENOENT` and `os.MkdirAll` fails after the first write, exercising the real `rollback()` branch on Linux.
- OpenWrt 25.x Dropbear ships without `sftp-server`; use legacy `scp -O` when copying files.
- All 6 `proxy_provider` `override_*` options are synced with CLI (`entries.go` / `cmd/config_entries.go`), whereas non-override provider fields (`size_limit`, `filter`, `exclude_filter`, `exclude_type`, `age_private_key`, `header_age_public_key`, `header_authorization`, `header_*_custom`, `health_check*`) remain LuCI / `uci set` only.

