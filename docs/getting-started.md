# Getting Started

[Documentation](README.md)

This guide covers installing JustClash on OpenWrt `24.x` (OPKG / `.ipk`) or `25.x` (APK / `.apk`). Once installed, continue with either the [LuCI first setup](luci/first-setup.md) or the [Headless guide](headless/README.md).

## Requirements

- OpenWrt `24.x` (`opkg`) or `25.x` (`apk`) with internet and SSH access.
- At least **33 MiB** free in `/overlay`, plus free RAM in `/tmp` for downloading the Mihomo core archive.
- A connection link (URI), Mihomo JSON outbound, or subscription URL of your own (JustClash does not ship servers or subscriptions).

Review [Security and Access](security.md) before running the installer.

## Option 1: Online Installer (Recommended)

Connect to your router over SSH and run (requires process substitution `<()`, supported by `bash`/`zsh` and modern BusyBox `ash` with `ASH_BASH_COMPAT`):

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

Choose **Install or update JustClash** (when running without `install`) and follow the prompts. The installer:

1. Detects `opkg` or `apk` and maps your OpenWrt `DISTRIB_ARCH` to one of the 16 static Go release builds.
2. Downloads matching `justclash`, `luci-app-justclash`, and your chosen language package (`en` built-in, `ru`, or `zh_Hans`), verifying `SHA256SUMS`.
3. Downloads the default slim Mihomo core from `SaltyMonkey/justclash-core-slim` (you can switch to upstream Mihomo or a custom HTTPS source later).

In interactive mode, the installer asks which LuCI translation package to install; automated runs install the English LuCI package.

## Option 2: Manual Installation from a Release

Download files from the **same release** on [GitHub Releases](https://github.com/SaltyMonkey/justclash-go/releases):

- `justclash-<version>-linux-<arch>.{ipk,apk}` — static Go orchestrator for your CPU (packaged with `PKGARCH:=all`)
- `luci-app-justclash-<version>.{ipk,apk}` — optional web interface (omit for headless routers)
- `luci-i18n-justclash-{ru,zh}-<version>.{ipk,apk}` — optional UI translation
- `SHA256SUMS` — checksum manifest

Verify checksums in the directory containing the downloaded files:

```sh
sha256sum -c SHA256SUMS --ignore-missing
```

Then install the packages with your router's package manager:

- **OpenWrt 25.x (APK):**

  ```sh
  apk add --allow-untrusted ./justclash-<version>-linux-<arch>.apk ./luci-app-justclash-<version>.apk
  ```

- **OpenWrt 24.x (OPKG):**

  ```sh
  opkg install ./justclash-<version>-linux-<arch>.ipk ./luci-app-justclash-<version>.ipk
  ```

Package installation automatically runs `justclash config init` (generating a random `api_password` and setting `0600` permissions on sensitive files) and attempts to prepare controller TLS PEM files from `uhttpd` when missing.

### Install the Mihomo Core

The Mihomo binary is separate from the JustClash package. After a manual install, download it over SSH:

```sh
justclash resources core update
```

Or in LuCI, open **Services → JustClash → Status** and click **Update core**.

## What Next?

- **Using a browser?** Refresh LuCI, open **Services → JustClash**, and follow [LuCI First Setup](luci/first-setup.md).
- **No LuCI / SSH only?** Jump to [Headless Quick Overview](headless/README.md) and [Recipes](headless/recipes.md).
- **Want to understand the internals first?** Read [Architecture & Lifecycle](architecture.md).
