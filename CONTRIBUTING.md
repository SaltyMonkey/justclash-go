# Contributing to JustClash

<p><strong>English</strong> · <a href="CONTRIBUTING.ru.md">Русский</a></p>

Bug reports, fixes, translations and documentation improvements are welcome. If a change affects routing, DNS or existing configurations, consider opening an issue first to discuss the expected behavior and upgrade path.

## Report a bug

Check [Troubleshooting](docs/troubleshooting.md) and search existing issues. If you can reproduce the problem, include the following details.

- JustClash and Mihomo versions, OpenWrt release, device architecture and package manager (`opkg` or `apk`).
- Whether you used LuCI or the CLI, and whether the problem followed a fresh install, an upgrade or a configuration change.
- The smallest set of steps that reproduces the problem, what you expected and what actually happened.
- For network issues, whether DNS and connectivity recover after stopping JustClash.

**Review diagnostic output before posting it.** Remove credentials, subscription links, addresses, domains and device identifiers. Use synthetic values in examples and tests. Keep full configurations, backups and private keys out of public issues and pull requests. See [Security and Access](docs/security.md) for sensitive files and data.

If you suspect a vulnerability, follow the [private reporting instructions](SECURITY.md#report-a-vulnerability). Keep reproduction details private while arranging disclosure with the maintainer.

## Start a change

**IPK support is being phased out.** We keep IPK packaging for compatibility with older OpenWrt releases and plan to remove it in a future release. We no longer accept IPK-specific fixes. Please target APK for new packaging work.

Fork the repository, create a branch from `main` and keep each pull request focused on one change. The [architecture guide](docs/architecture.md) explains how the components fit together.

| Area | Where to work |
| --- | --- |
| CLI and service | [src/cmd](src/cmd), [src/app](src/app) and [src/internal](src/internal) |
| OpenWrt integration | [justclash/files](justclash/files) for init, UCI defaults and rpcd |
| LuCI | [Views and components](luci-app-justclash/htdocs/luci-static/resources/view/justclash) and [translations](luci-app-justclash/po) |
| Installer and packaging | [service.sh](service.sh), [justclash/Makefile](justclash/Makefile) and [luci-app-justclash/Makefile](luci-app-justclash/Makefile) |
| Documentation | [Shared guides](docs/README.md), [LuCI](docs/luci/README.md) and [headless usage](docs/headless/README.md) |

Follow [.editorconfig](.editorconfig) and format the Go files you change with `gofmt`. Keep the [English](README.md) and [Russian](README.ru.md) READMEs in sync when changing either one.

## Run local checks

Run the relevant checks from the repository root. Pull requests and releases share the [same checks](.github/workflows/checks.yml).

### Go

Use the Go version declared in [src/go.mod](src/go.mod). Run the full suite on Linux, including through WSL 2 on Windows. Some packages use Linux-specific system calls. A cross-build alone cannot exercise them.

```sh
CGO_ENABLED=0 go -C src vet ./...
CGO_ENABLED=0 go -C src test ./...
CGO_ENABLED=0 go -C src build -trimpath -gcflags="all=-l" -o /dev/null .
```

CI runs on Linux amd64. For local tests, leave `GOOS` and `GOARCH` unset so Go builds test binaries for your machine.

The [Go vulnerability scan](.github/workflows/govulncheck.yml) can be run manually from the Actions tab. To scan locally, make sure your Go binary directory is on `PATH` and you can reach the Go vulnerability database.

```sh
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
(cd src && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 govulncheck ./...)
```

For a bug fix, add a regression test that fails before the fix. For example, run `go -C src test ./app/orchestrator` while working on service recovery. Keep the service buildable with cgo disabled.

When changing CLI defaults, update [cli_defaults.json](src/app/constants/defaults/cli_defaults.json) alongside the Go defaults. Packaging copies that file into LuCI.

### LuCI and translations

Use Node.js 22 and npm to run ESLint.

```sh
npm --prefix luci-app-justclash ci
npm --prefix luci-app-justclash run lint
```

Wrap user-facing strings in LuCI's `_()` helper. When English strings change, install GNU gettext and regenerate the catalogs with Bash.

```sh
(cd luci-app-justclash && bash translation-sync.sh)
```

Review the generated template and update the Russian and Simplified Chinese translations in `po/ru` and `po/zh_Hans`. For visible UI changes, check both light and dark themes.

### Shell scripts

The installer and router scripts run under POSIX `sh`. The translation helper uses Bash. Keep LF line endings and run ShellCheck on all five scripts.

```sh
sh -n service.sh
sh -n justclash/files/etc/init.d/justclash
sh -n justclash/files/etc/uci-defaults/99-justclash
sh -n justclash/files/usr/libexec/rpcd/justclash
bash -n luci-app-justclash/translation-sync.sh
shellcheck service.sh justclash/files/etc/init.d/justclash \
    justclash/files/etc/uci-defaults/99-justclash \
    justclash/files/usr/libexec/rpcd/justclash \
    luci-app-justclash/translation-sync.sh
```

## Test on OpenWrt

For packaging or runtime changes, [Docker Compose](Docker-compose.yml) can build packages locally. Choose the builder for your OpenWrt release.

| Target | Command | Output |
| --- | --- | --- |
| OpenWrt 24.x (legacy IPK) | `docker compose -f Docker-compose.yml up ipk-builder` | `output/ipk/` |
| OpenWrt 25.x | `docker compose -f Docker-compose.yml up apk-builder` | `output/apk/` |

The default Go target is `amd64`. Check the [supported architectures](README.md#supported-architectures) and set the appropriate Go target variables for your router. For example, to build IPK packages for ARMv7, run `GOARCH=arm GOARM=7 docker compose -f Docker-compose.yml up ipk-builder`.

For changes to traffic interception or service recovery, use a test router or VM where you can regain access if networking fails.

1. Record the initial DNS and routing behavior with JustClash stopped.
2. Start the service and verify DNS resolution and traffic routing.
3. Reload the configuration and exercise the behavior you changed.
4. Stop the service and compare DNS and routing with the initial state.

If you cannot run the full Go test suite on your host (for example, on Windows), you can cross-compile individual test binaries for your router's architecture with `CGO_ENABLED=0 GOOS=linux GOARCH=<arch> go -C src test -c -ldflags="-s -w"`, copy them with `scp -O` when the router has no `sftp-server`, and run them under `/tmp` (note that a few tests read files from `../../../justclash/files/`). For recovery changes, also test `fw4 reload`, `/etc/init.d/dnsmasq restart`, killing only `mihomo`, and rollback when startup fails (such as an occupied DNS port or an existing conflicting `dnsmasq` upstream).

## Submit a pull request

- Target `main`, explain the problem and the expected behavior, and link any related issue.
- List the checks you ran, the environments you tested and anything you could not verify. Include redacted screenshots for visible UI changes.
- For user-facing changes, add a short entry under `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md).
- Review the diff for unrelated files, generated packages and sensitive data before pushing.
