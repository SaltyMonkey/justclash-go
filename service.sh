#!/bin/sh
# Ash isn't supported properly in spellcheck static analyzer
# Using debian based version signature (kind of similar)
# shellcheck shell=dash
MIHOMO_GITHUB_REPO="SaltyMonkey/justclash-core-slim"
JUSTCLASH_RELEASE_URL_API="https://api.github.com/repos/SaltyMonkey/justclash-go/releases/latest"
JUSTCLASH_CUSTOM_VERSION=""

CURL_CONNECT_TIMEOUT=15
CURL_MIN_SPEED_LIMIT_BYTES=5000
CURL_MIN_SPEED_TIMEOUT=15
NSLOOKUP_TIMEOUT=5

CHECK_SPACE=1
AUTOMATED=0
CORE_ATOMIC=0
INSTALL_HTTPS_DNS_PROXY=0

HTTPS_DNS_PROXY_PORT=5053
HTTPS_DNS_PROXY_CONFIG="/etc/config/https-dns-proxy"
HTTPS_DNS_PROXY_INIT="/etc/init.d/https-dns-proxy"
HTTPS_DNS_PROXY_NOTRACK_FILE="/usr/share/nftables.d/ruleset-post/20-https-dns-proxy-notrack.nft"
HTTPS_DNS_PROXY_USER="nobody"
HTTPS_DNS_PROXY_GROUP="nogroup"
HTTPS_DNS_PROXY_RESOLVER_URL="https://common.dot.dns.yandex.net/dns-query"
HTTPS_DNS_PROXY_BOOTSTRAP_DNS="77.88.8.8,77.88.8.1,2a02:6b8::feed:ff,2a02:6b8:0:1::feed:ff"

URL_GITHUB="github.com"
MIN_SPACE=33792 # KiB: 33 MiB of free storage for all architectures.
VERSION_NUMBER_PATTERN='v?[0-9]+\.[0-9]+\.[0-9]+(_rc[0-9]{1,2})?'
NO_DATA_STRING="N/A"
CORE_BIN_NAME="mihomo"
CORE_PATH="/usr/bin/${CORE_BIN_NAME}"
TMP_DOWNLOAD_PATH=$(mktemp -d /tmp/justclash.downloads.XXXXXX)

cleanup() {
    [ -n "$TMP_DOWNLOAD_PATH" ] && [ -d "$TMP_DOWNLOAD_PATH" ] && rm -rf "$TMP_DOWNLOAD_PATH"
}
trap cleanup EXIT INT TERM

log() {
    local level="$1" message="$2" color output_fd=1 timestamp
    local status="${3:-}" status_start="" status_end=""
    case "$level" in
    info) color="1;32" ;;
    warn)
        color="1;33"
        output_fd=2
        ;;
    err | error)
        color="1;31"
        output_fd=2
        ;;
    *) return 1 ;;
    esac

    timestamp=$(date '+%Y-%m-%d %H:%M:%S')
    if [ -t "$output_fd" ]; then
        if [ -n "$status" ]; then
            status_start=" \033[${color}m"
            status_end="\033[0m"
        fi
        printf '\033[90m%s\033[0m \033[%sm%s:\033[0m %s%b%s%b\n' \
            "$timestamp" "$color" "$level" "$message" "$status_start" "$status" "$status_end" >&"$output_fd"
    else
        printf '%s %s: %s%s\n' "$timestamp" "$level" "$message" "${status:+ $status}" >&"$output_fd"
    fi
}

print_color() {
    local color output_fd=1
    case "$1" in
    bold_green) color="1;32" ;;
    gray) color="90" ;;
    red)
        color="0;31"
        output_fd=2
        ;;
    *) return 1 ;;
    esac
    if [ -t "$output_fd" ]; then
        printf '\033[%sm%s\033[0m\n' "$color" "$2" >&"$output_fd"
    else
        printf '%s\n' "$2" >&"$output_fd"
    fi
}

print_check_result() {
    if [ "$1" -eq 0 ]; then
        log info "$2:" OK
    else
        log err "$2:" FAIL
    fi
}

clear_screen() {
    if [ -t 1 ]; then
        printf '\033c'
    fi
}

check_dns() {
    local domain="${1}"
    local resolver="$2"
    local ip

    if [ -n "$resolver" ]; then
        ip=$(nslookup -timeout="$NSLOOKUP_TIMEOUT" "$domain" "$resolver" 2>/dev/null | awk '/^Address: / {print $2}' | tail -n1)
    else
        ip=$(nslookup -timeout="$NSLOOKUP_TIMEOUT" "$domain" 2>/dev/null | awk '/^Address: / {print $2}' | tail -n1)
    fi

    if [ -n "$ip" ]; then
        echo "${ip}"
        return 0
    else
        return 1
    fi
}

get_os_arch() {
    # shellcheck disable=SC1091
    (. /etc/openwrt_release 2>/dev/null && echo "${DISTRIB_ARCH:-$NO_DATA_STRING}") || echo "${NO_DATA_STRING}"
}

get_os_version() {
    # shellcheck disable=SC1091
    (. /etc/os-release 2>/dev/null && echo "${VERSION:-$VERSION_ID}") || echo "${NO_DATA_STRING}"
}

info_device() {
    [ -f /tmp/sysinfo/model ] && cat /tmp/sysinfo/model || echo "${NO_DATA_STRING}"
}

get_overlay_free_kib() {
    df -Pk /overlay 2>/dev/null | awk 'NR == 2 && $4 ~ /^[0-9]+$/ { print $4 }'
}

info_ram() {
    awk '
        /^MemTotal:/ { total = $2 }
        /^MemFree:/ { free = $2 }
        END {
            if (total <= 0) exit 1
            if (free == "") printf "%d MiB total\n", total / 1024
            else printf "%d MiB free / %d MiB total\n", free / 1024, total / 1024
        }
    ' /proc/meminfo 2>/dev/null || printf '%s\n' "$NO_DATA_STRING"
}

info_mihomo() {
    if [ ! -x "$CORE_PATH" ]; then
        echo "$NO_DATA_STRING"
    else
        "$CORE_PATH" -v 2>/dev/null | head -n1 | awk '{ print $3 }'
    fi
}

is_bin_installed() {
    command -v "$1" >/dev/null 2>&1
}

banner() {
    local model openwrt arch free_space ram
    model=$(info_device)
    openwrt=$(get_os_version)
    arch=$(get_os_arch)
    free_space=$(get_overlay_free_kib)
    if [ -n "$free_space" ]; then
        free_space="$((free_space / 1024)) MiB"
    fi
    ram=$(info_ram)
    print_color bold_green "JustClash Setup"
    print_color gray "System: $openwrt"
    print_color gray "Device model: $model"
    print_color gray "Architecture: $arch"
    print_color gray "Free space (/overlay): ${free_space:-$NO_DATA_STRING}"
    print_color gray "RAM: $ram"
    printf '\n'
}

pkg_is_installed() {
    local pkg="$1"

    [ -n "$pkg" ] || return 1

    if is_bin_installed apk; then
        apk info -e "$pkg" >/dev/null
    else
        opkg list-installed | awk -v p="$pkg" '$1 == p { found=1; exit } END { exit !found }'
    fi
}

pkg_remove() {
    local pkg="$1"

    [ -n "$pkg" ] || return 1

    if is_bin_installed apk; then
        apk del "$pkg"
    else
        opkg remove --force-depends "$pkg"
    fi
}

pkg_list_update() {
    if is_bin_installed apk; then
        apk update
    else
        opkg update
    fi
}

pkg_install() {
    [ -n "${1:-}" ] || return 1

    if is_bin_installed apk; then
        apk add "$@"
    else
        opkg install --force-reinstall "$@"
    fi
}

pkg_install_local() {
    [ -n "${1:-}" ] || return 1

    if is_bin_installed apk; then
        apk add --allow-untrusted "$@"
    else
        opkg install --force-reinstall "$@"
    fi
}

diagnostic_tools() {
    local ii_nft ii_logread ii_opkg ii_apk

    is_bin_installed nft
    ii_nft=$?
    is_bin_installed logread
    ii_logread=$?
    is_bin_installed opkg
    ii_opkg=$?
    is_bin_installed apk
    ii_apk=$?

    log info "[Checking toolchain]"
    print_check_result "$ii_apk" "apk command"
    print_check_result "$ii_opkg" "opkg command"
    print_check_result "$ii_nft" "nft command"
    print_check_result "$ii_logread" "logread command"

    if [ "$ii_nft" -ne 0 ] || [ "$ii_logread" -ne 0 ]; then
        log error "One or more required basic tools (nft, logread) are not available."
        log warn "This may indicate unsupported, incorrect, or custom OpenWrt firmware."
        log warn "Please verify your firmware and/or install the necessary packages."
        exit 1
    fi

    if [ "$ii_apk" -eq 1 ] && [ "$ii_opkg" -eq 1 ]; then
        log error "All package managers are missing."
        log warn "This may indicate unsupported, incorrect, or broken OpenWrt firmware."
        log warn "Please verify your firmware and/or install the necessary packages."
        exit 1
    fi
}

diagnostic_net() {
    local domain resolved_ip github_failed=0

    log info "[Resolving simple test]"
    for domain in "$URL_GITHUB" google.com; do
        if resolved_ip=$(check_dns "$domain"); then
            print_check_result 0 "$domain ($resolved_ip)"
        else
            print_check_result 1 "$domain"
            if [ "$domain" = "$URL_GITHUB" ]; then
                github_failed=1
            fi
        fi
    done

    if [ "$github_failed" -eq 1 ]; then
        log warn "Possible causes: DNS misconfiguration in OpenWrt, ISP issues, or the domain ${URL_GITHUB} is blocked."
        log warn "Please check your DNS settings and restart this script, or install JustClash manually."
        exit 1
    fi
}

sync_time() {
    local ntpd_pid i=0

    if ! is_bin_installed ntpd; then
        log warn "ntpd not found; skipping system time synchronization."
        return 0
    fi

    log info "[Synchronizing system time]"
    ntpd -q -n \
        -p 194.190.168.1 \
        -p 89.109.251.22 \
        -p 89.109.251.23 \
        -p 216.239.35.4 \
        -p 216.239.35.8 >/dev/null 2>&1 &
    ntpd_pid=$!

    while kill -0 "$ntpd_pid" 2>/dev/null && [ "$i" -lt 15 ]; do
        sleep 1
        i=$((i + 1))
    done

    if kill -0 "$ntpd_pid" 2>/dev/null; then
        kill "$ntpd_pid" 2>/dev/null || true
        wait "$ntpd_pid" 2>/dev/null || true
        log warn "NTP sync timed out; continuing with current clock ($(date '+%Y-%m-%d %H:%M:%S'))."
        return 0
    fi

    if wait "$ntpd_pid"; then
        log info "System time synchronized ($(date '+%Y-%m-%d %H:%M:%S'))."
    else
        log warn "NTP sync failed; continuing with current clock ($(date '+%Y-%m-%d %H:%M:%S'))."
    fi
}

diagnostic_mem() {
    local mode="${1:-}" overlay_space
    log info "[Checking free storage space]"
    overlay_space=$(get_overlay_free_kib)
    if [ -z "$overlay_space" ]; then
        print_check_result 1 "Free storage"
        log error "Could not determine free storage space on /overlay."
        [ "$mode" = check ] || exit 1
        return 1
    fi
    if [ "$overlay_space" -lt "$MIN_SPACE" ]; then
        print_check_result 1 "Free storage"
        log error "Available space: ${overlay_space} KiB; required: ${MIN_SPACE} KiB ($((MIN_SPACE / 1024)) MiB)."
        log error "Installation cannot proceed due to insufficient space."
        [ "$mode" = check ] || exit 1
        return 1
    else
        print_check_result 0 "Free storage"
    fi
}

diagnostic_conflict() {
    local pkg_name="$1" mode="$2" answer

    if pkg_is_installed "$pkg_name"; then
        log err "$pkg_name:" FOUND
        log warn "You should remove it before installing JustClash."
        if [ "$mode" = check ]; then
            return 1
        fi
        if [ "$AUTOMATED" -eq 1 ]; then
            log info "Removing conflicting package $pkg_name..."
        else
            print_color red "Do you want to remove $pkg_name? yes/no"
            read -r answer
            case "$answer" in
            [Yy] | [Yy][Ee][Ss]) ;;
            *)
                echo "Exiting."
                exit 1
                ;;
            esac
        fi
        if ! pkg_remove "$pkg_name" || pkg_is_installed "$pkg_name"; then
            log error "Failed to remove conflicting package: $pkg_name."
            return 1
        fi
    else
        log info "$pkg_name:" "NOT FOUND"
    fi
}

diagnostic_conflicts() {
    local mode="$1" pkg_name result=0

    log info "[Checking conflicting packages]"

    for pkg_name in \
        luci-app-podkop-exp podkop-exp podkop \
        luci-app-forkop forkop \
        luci-app-ssclash mihomo \
        sing-box-tiny sing-box \
        luci-app-passwall luci-app-passwall2 \
        dns-failsafe-proxy \
        luci-app-netshift netshift \
        luci-app-nikki nikki \
        luci-app-tachyon tachyon \
        banip; do
        if ! diagnostic_conflict "$pkg_name" "$mode"; then
            [ "$mode" = check ] || return 1
            result=1
        fi
    done

    return "$result"
}

detect_arch() {
    local arch_raw="$1"

    case "$arch_raw" in
    aarch64_*) echo "arm64" ;;
    mips_*)
        if [ "${arch_raw#*hardfloat}" != "$arch_raw" ]; then
            echo "mips-hardfloat"
        else
            echo "mips-softfloat"
        fi
        ;;
    mipsel_*)
        if [ "${arch_raw#*hardfloat}" != "$arch_raw" ]; then
            echo "mipsle-hardfloat"
        else
            echo "mipsle-softfloat"
        fi
        ;;
    mips64_*) echo "mips64" ;;
    mips64el_*) echo "mips64le" ;;
    x86_64) echo "amd64" ;;
    i386_*) echo "386" ;;
    riscv64_*) echo "riscv64" ;;
    loongarch64_*) echo "loong64-abi2" ;;
    *_neon-vfp*) echo "armv7" ;;
    *_neon* | *_vfp*) echo "armv6" ;;
    arm_*) echo "armv5" ;;
    *) return 1 ;;
    esac
}

# Map OpenWrt DISTRIB_ARCH to JustClash package architecture labels.
detect_justclash_arch() {
    local arch_raw="$1"

    case "$arch_raw" in
    loongarch64_*) echo "loong64" ;;
    powerpc64le_* | ppc64le*) echo "ppc64le" ;;
    s390x*) echo "s390x" ;;
    *) detect_arch "$arch_raw" ;;
    esac
}

core_update() {
    local requested_version="${1:-}" cur_ver selected_ver version_txt_url
    local check_url release_json arch os_arch
    local asset_name digest expected_sha256
    check_url="https://api.github.com/repos/${MIHOMO_GITHUB_REPO}/releases/latest"

    if [ -n "$requested_version" ]; then
        check_url="${check_url%/latest}/tags/v${requested_version#v}"
    fi

    log info "[Checking the Mihomo release (${requested_version:-latest stable})]"
    release_json=$(curl --connect-timeout "$CURL_CONNECT_TIMEOUT" \
        --speed-limit "$CURL_MIN_SPEED_LIMIT_BYTES" \
        --speed-time "$CURL_MIN_SPEED_TIMEOUT" \
        --proto '=https' --proto-redir '=https' -fsL -- "$check_url") || {
        log error "Failed to fetch the selected Mihomo release."
        return 1
    }

    version_txt_url=$(printf '%s' "$release_json" |
        jq -r '.assets[] | select(.name == "version.txt") | (.browser_download_url // empty)') || {
        log error "Failed to read the Mihomo release metadata."
        return 1
    }

    if [ -z "$version_txt_url" ]; then
        log error "Release asset version.txt was not found."
        log warn "This may be caused by a GitHub API rate limit or a missing release. Please check manually."
        return 1
    fi

    selected_ver=$(curl --connect-timeout "$CURL_CONNECT_TIMEOUT" \
        --speed-limit "$CURL_MIN_SPEED_LIMIT_BYTES" \
        --speed-time "$CURL_MIN_SPEED_TIMEOUT" \
        --proto '=https' --proto-redir '=https' -fsL -- "$version_txt_url") || {
        log error "Failed to download version.txt."
        return 1
    }
    selected_ver=$(printf '%s' "$selected_ver" | sed -n 1p | tr -d '\r')

    if ! printf '%s\n' "$selected_ver" | grep -Eq "^${VERSION_NUMBER_PATTERN}$"; then
        log error "The selected Mihomo release has an invalid version.txt."
        return 1
    fi
    if [ -n "$requested_version" ] && [ "${selected_ver#v}" != "${requested_version#v}" ]; then
        log error "Mihomo release metadata does not match the requested version."
        return 1
    fi

    cur_ver=$(info_mihomo)
    if [ "$cur_ver" != "$NO_DATA_STRING" ]; then
        log info "Current Mihomo version: ${cur_ver:-$NO_DATA_STRING}"
        log info "Selected Mihomo version: $selected_ver"
        if [ "${cur_ver#v}" = "${selected_ver#v}" ]; then
            log info "Mihomo is already up-to-date."
            return 0
        fi
    fi

    os_arch=$(get_os_arch)
    arch=$(detect_arch "$os_arch") || {
        log error "Unsupported OpenWrt architecture: ${os_arch:-unknown}"
        return 1
    }

    asset_name="mihomo-linux-${arch}-${selected_ver}.gz"
    digest=$(printf '%s' "$release_json" | jq -r --arg name "$asset_name" \
        '.assets[] | select(.name == $name) | (.digest // empty)') || return 1

    case "$digest" in
    sha256:*)
        expected_sha256="${digest#sha256:}"
        ;;
    *)
        log error "Release asset digest is missing or unsupported: $asset_name"
        return 1
        ;;
    esac

    if ! printf '%s' "$expected_sha256" | grep -qiE '^[0-9a-f]{64}$'; then
        log error "Release asset sha256 digest is invalid: $asset_name"
        return 1
    fi
    expected_sha256=$(printf '%s' "$expected_sha256" | tr 'A-F' 'a-f')

    if [ "$cur_ver" = "$NO_DATA_STRING" ] || [ -z "$cur_ver" ]; then
        log info "Installing Mihomo $selected_ver."
    else
        log info "Replacing Mihomo $cur_ver with $selected_ver."
    fi

    if ! core_download "$version_txt_url" "$selected_ver" "$expected_sha256" "$arch"; then
        log error "Core update failed."
        return 1
    fi

    return 0
}

core_download() {
    local file_name base_url param_version version_txt_url download_url arch
    local expected_sha256 actual_sha256 tmp_archive_path core_dir tmp_bin_path
    version_txt_url="$1"
    param_version="$2"
    expected_sha256="$3"
    arch="$4"

    mkdir -p "$TMP_DOWNLOAD_PATH" || return 1
    tmp_archive_path=$(mktemp "${TMP_DOWNLOAD_PATH}/mihomo.XXXXXX") || return 1

    file_name="mihomo-linux-${arch}-${param_version}.gz"
    base_url="${version_txt_url%/*}"
    download_url="${base_url}/${file_name}"

    log info "[Downloading Mihomo binary]"
    curl --connect-timeout "$CURL_CONNECT_TIMEOUT" \
        --speed-limit "$CURL_MIN_SPEED_LIMIT_BYTES" \
        --speed-time "$CURL_MIN_SPEED_TIMEOUT" \
        --proto '=https' --proto-redir '=https' \
        --progress-bar -f -L -o "$tmp_archive_path" -- "$download_url" || {
        log error "Failed to download the Mihomo archive."
        rm -f "$tmp_archive_path"
        return 1
    }

    actual_sha256=$(sha256sum "$tmp_archive_path" 2>/dev/null | awk '{print $1}')
    if [ -z "$actual_sha256" ] || [ "$actual_sha256" != "$expected_sha256" ]; then
        rm -f "$tmp_archive_path"
        log error "SHA256 verification failed for Mihomo archive version $param_version."
        return 1
    fi

    log info "SHA256 verification passed for Mihomo archive version $param_version"

    if ! gzip -t "$tmp_archive_path" 2>/dev/null; then
        rm -f "$tmp_archive_path"
        log error "Invalid Mihomo gzip archive."
        return 1
    fi
    if [ "$CORE_ATOMIC" -eq 1 ]; then
        core_dir="${CORE_PATH%/*}"
        tmp_bin_path=$(mktemp "${core_dir}/.${CORE_BIN_NAME}.XXXXXX") || {
            rm -f "$tmp_archive_path"
            log error "Failed to create temporary Mihomo binary."
            return 1
        }
        log info "Extracting atomically to $CORE_PATH"
        if ! gunzip -c "$tmp_archive_path" >"$tmp_bin_path"; then
            rm -f "$tmp_bin_path" "$tmp_archive_path"
            log error "Failed to extract the Mihomo archive."
            return 1
        fi
        if ! chmod 755 "$tmp_bin_path"; then
            rm -f "$tmp_bin_path" "$tmp_archive_path"
            log error "Failed to install the Mihomo binary."
            return 1
        fi
        sync
        if ! mv -f "$tmp_bin_path" "$CORE_PATH"; then
            rm -f "$tmp_bin_path" "$tmp_archive_path"
            log error "Failed to replace the Mihomo binary atomically."
            return 1
        fi
    else
        if [ -x "$CORE_PATH" ]; then
            log info "Removing current Mihomo binary after archive verification..."
            if ! core_remove; then
                rm -f "$tmp_archive_path"
                return 1
            fi
        fi
        log info "Extracting to $CORE_PATH"
        if ! gunzip -c "$tmp_archive_path" >"$CORE_PATH"; then
            rm -f "$tmp_archive_path"
            log error "Failed to extract the Mihomo archive."
            return 1
        fi
        if ! chmod 755 "$CORE_PATH"; then
            rm -f "$tmp_archive_path"
            log error "Failed to install the Mihomo binary."
            return 1
        fi
    fi

    log info "Mihomo installed at $CORE_PATH"

    log info "Cleaning up temporary files"
    if ! rm -f "$tmp_archive_path"; then
        log warn "Failed to clean up temporary file: $tmp_archive_path"
    fi
    return 0
}

core_remove() {
    if [ ! -x "$CORE_PATH" ]; then
        log error "Mihomo is not installed."
        return 1
    else
        if rm -f "$CORE_PATH"; then
            log info "Mihomo is removed."
            return 0
        else
            log error "Failed to remove Mihomo binary: $CORE_PATH"
            return 1
        fi
    fi
}

packages_install() {
    local apk_file
    local ipk_file

    log info "[Installing JustClash packages]"
    pkg_list_update

    if is_bin_installed apk; then
        for apk_file in "$TMP_DOWNLOAD_PATH"/*.apk; do
            if [ -f "$apk_file" ]; then
                log info "Installing $apk_file"
                pkg_install_local "$apk_file" || {
                    log error "Failed to install $apk_file"
                    exit 1
                }
            fi
        done
        log info "All new .apk packages installed."
    else
        for ipk_file in "$TMP_DOWNLOAD_PATH"/*.ipk; do
            if [ -f "$ipk_file" ]; then
                log info "Installing $ipk_file"
                pkg_install_local "$ipk_file" || {
                    log error "Failed to install $ipk_file"
                    exit 1
                }
            fi
        done
        log info "All new .ipk packages installed."
    fi
}

justclash_packages_remove() {
    local package
    log info "[Checking installed JustClash packages]"

    for package in luci-i18n-justclash-ru luci-i18n-justclash-zh-cn luci-i18n-justclash-zh-hans luci-app-justclash justclash; do
        if pkg_is_installed "$package"; then
            log info "Removing $package..."
            if ! pkg_remove "$package" || pkg_is_installed "$package"; then
                log err "Failed to remove $package."
                return 1
            fi
        fi
    done
}

justclash_release_json_get() {
    local release_url="$JUSTCLASH_RELEASE_URL_API"

    if [ -n "$JUSTCLASH_CUSTOM_VERSION" ]; then
        release_url="${release_url%/latest}/tags/v${JUSTCLASH_CUSTOM_VERSION}"
    fi

    curl --connect-timeout "$CURL_CONNECT_TIMEOUT" \
        --speed-limit "$CURL_MIN_SPEED_LIMIT_BYTES" \
        --speed-time "$CURL_MIN_SPEED_TIMEOUT" \
        --proto '=https' --proto-redir '=https' -fsL -- "$release_url"
}

verify_package_sha256() {
    local sha_file="$1" target_path="$2" file_name="$3"
    local expected_sha actual_sha

    expected_sha=$(awk -v f="$file_name" '
        $2 == f || $2 == "*" f { sha = $1; count++ }
        END { if (count == 1) print sha; else exit 1 }
    ' "$sha_file") || {
        log error "Checksum entry missing or duplicated for $file_name."
        return 1
    }
    if ! printf '%s\n' "$expected_sha" | grep -qiE '^[0-9a-f]{64}$'; then
        log error "Invalid SHA256 checksum for $file_name."
        return 1
    fi
    expected_sha=$(printf '%s' "$expected_sha" | tr 'A-F' 'a-f')
    actual_sha=$(sha256sum "$target_path" 2>/dev/null | awk '{print $1}')
    if [ -z "$actual_sha" ] || [ "$actual_sha" != "$expected_sha" ]; then
        log error "SHA256 verification failed for $file_name."
        return 1
    fi
    log info "SHA256 verification passed for $file_name"
}

packages_download() {
    local install_lang="$1"
    local download_failed=0 jc_matched=0 luci_matched=0 lang_matched=0
    local file package_file pkg_ext release_json release_label urls sha_url sha_file
    local os_arch jc_arch
    if [ -z "$JUSTCLASH_RELEASE_URL_API" ] || [ -z "$TMP_DOWNLOAD_PATH" ]; then
        log error "Package download source or temporary directory is missing."
        return 1
    fi

    os_arch=$(get_os_arch)
    jc_arch=$(detect_justclash_arch "$os_arch") || {
        log error "Unsupported OpenWrt architecture for JustClash: ${os_arch:-unknown}"
        return 1
    }

    log info "[Downloading JustClash packages (linux-${jc_arch})]"
    mkdir -p "$TMP_DOWNLOAD_PATH"
    release_label="${JUSTCLASH_CUSTOM_VERSION:-latest}"

    release_json=$(justclash_release_json_get) || {
        log error "Failed to fetch JustClash release information (release: $release_label)."
        return 1
    }
    if [ -z "$release_json" ]; then
        log error "No JustClash release found: $release_label."
        return 1
    fi

    if is_bin_installed apk; then
        pkg_ext="apk"
    else
        pkg_ext="ipk"
    fi

    sha_url=$(printf '%s' "$release_json" | jq -r '
        if type == "object" and (.assets | type) == "array" then
            .assets[]
            | select(type == "object" and .name == "SHA256SUMS")
            | .browser_download_url
            | select(
                type == "string"
                and startswith("https://")
                and ((contains(" ") or contains("\t") or contains("\n") or contains("\r") or contains("?") or contains("#")) | not)
            )
        else
            error("Invalid release metadata")
        end
    ') || {
        log error "Failed to read JustClash SHA256SUMS metadata."
        return 1
    }
    if [ -z "$sha_url" ]; then
        log error "SHA256SUMS asset not found in the selected release."
        return 1
    fi

    sha_file="$TMP_DOWNLOAD_PATH/SHA256SUMS"
    log info "Downloading SHA256SUMS"
    curl --connect-timeout "$CURL_CONNECT_TIMEOUT" \
        --speed-limit "$CURL_MIN_SPEED_LIMIT_BYTES" \
        --speed-time "$CURL_MIN_SPEED_TIMEOUT" \
        --proto '=https' --proto-redir '=https' \
        -fsL -o "$sha_file" -- "$sha_url" || {
        log error "Failed to download SHA256SUMS"
        return 1
    }

    log info "Fetching .${pkg_ext} links from JustClash release (release: $release_label, arch: linux-${jc_arch})"
    # shellcheck disable=SC2016
    urls=$(printf '%s' "$release_json" | jq -r --arg ext ".${pkg_ext}" '
        if type == "object" and (.assets | type) == "array" then
            .assets[]
            | select(type == "object")
            | .browser_download_url
            | select(
                type == "string"
                and startswith("https://")
                and endswith($ext)
                and ((contains(" ") or contains("\t") or contains("\n") or contains("\r") or contains("?") or contains("#")) | not)
            )
        else
            error("Invalid release metadata")
        end
    ') || {
        log error "Failed to read JustClash release metadata."
        return 1
    }

    if [ -z "$urls" ]; then
        log error "No .${pkg_ext} files found in the selected release."
        return 1
    fi

    while IFS= read -r file; do
        [ -n "$file" ] || continue
        package_file=$(basename "$file")
        case "$package_file" in
        "justclash-"*"-linux-${jc_arch}.${pkg_ext}")
            jc_matched=1
            ;;
        "luci-app-justclash-"*."$pkg_ext")
            luci_matched=1
            ;;
        "luci-i18n-justclash-ru-"*."$pkg_ext")
            [ "$install_lang" = "ru" ] || continue
            lang_matched=1
            ;;
        "luci-i18n-justclash-zh"*."$pkg_ext")
            [ "$install_lang" = "zh-cn" ] || continue
            lang_matched=1
            ;;
        *)
            continue
            ;;
        esac

        log info "Downloading $package_file"
        if ! curl --connect-timeout "$CURL_CONNECT_TIMEOUT" \
            --speed-limit "$CURL_MIN_SPEED_LIMIT_BYTES" \
            --speed-time "$CURL_MIN_SPEED_TIMEOUT" \
            --proto '=https' --proto-redir '=https' \
            -fsL -o "$TMP_DOWNLOAD_PATH/$package_file" -- "$file"; then
            log error "Failed to download $package_file"
            download_failed=1
            continue
        fi
        if ! verify_package_sha256 "$sha_file" "$TMP_DOWNLOAD_PATH/$package_file" "$package_file"; then
            rm -f "$TMP_DOWNLOAD_PATH/$package_file"
            download_failed=1
        fi
    done <<EOF
$urls
EOF

    rm -f "$sha_file"

    if [ "$jc_matched" -eq 0 ]; then
        log error "No matching justclash package found for linux-${jc_arch} (.${pkg_ext})."
        return 1
    fi
    if [ "$luci_matched" -eq 0 ]; then
        log error "No matching luci-app-justclash package found (.${pkg_ext})."
        return 1
    fi
    if [ "$install_lang" != "none" ] && [ "$lang_matched" -eq 0 ]; then
        log error "No matching translation package found for ${install_lang} (.${pkg_ext})."
        return 1
    fi
    [ "$download_failed" -eq 0 ] || return 1
    log info "All files saved to $TMP_DOWNLOAD_PATH"
}

install_translation_interactive() {
    print_color bold_green "Select translation to install:"
    echo "1. English (Default, no extra package)"
    echo "2. Russian (RU)"
    echo "3. Simplified Chinese (ZH-CN)"

    while true; do
        printf "Enter your choice [1-3]: "
        if ! read -r choice; then
            printf "\n" >&2
            return 1
        fi
        case "$choice" in
        1) return 0 ;;
        2) return 2 ;;
        3) return 3 ;;
        *) echo "Invalid choice. Please enter 1, 2, or 3." >&2 ;;
        esac
    done
}

install_packages() {
    sync_time
    pkg_list_update || return 1

    log info "[Installing required packages]"
    log info "Removing standard jq to prevent conflicts..."
    pkg_remove jq >/dev/null 2>&1 || true

    log info "Installing jq-full"
    pkg_install jq-full || return 1

    log info "Installing curl"
    pkg_install curl || return 1
}

https_dns_proxy_confirm_interactive() {
    local answer
    printf "Install and configure https-dns-proxy (Yandex DoH, port %s, no dnsmasq/firewall injection)? [y/N]: " "$HTTPS_DNS_PROXY_PORT"
    if ! read -r answer; then
        printf "\n" >&2
        return 1
    fi
    case "$answer" in
    [Yy] | [Yy][Ee][Ss]) return 0 ;;
    *) return 1 ;;
    esac
}

write_https_dns_proxy_config() {
    local resolver_url="$1" bootstrap_dns="$2" listen_addr="$3" listen_port="$4"
    local config_dir="${HTTPS_DNS_PROXY_CONFIG%/*}" tmp_cfg backup_cfg

    mkdir -p "$config_dir" || return 1
    if [ -f "$HTTPS_DNS_PROXY_CONFIG" ]; then
        backup_cfg="${HTTPS_DNS_PROXY_CONFIG}.justclash.bak"
        if cp -p "$HTTPS_DNS_PROXY_CONFIG" "$backup_cfg"; then
            log info "Backed up existing $HTTPS_DNS_PROXY_CONFIG to $backup_cfg"
        else
            log warn "Failed to back up $HTTPS_DNS_PROXY_CONFIG; aborting overwrite."
            return 1
        fi
    fi

    tmp_cfg=$(mktemp "${config_dir}/.https-dns-proxy.XXXXXX") || return 1
    cat >"$tmp_cfg" <<EOF
config main 'config'
	option canary_domains_icloud '0'
	option canary_domains_mozilla '0'
	option dnsmasq_config_update '-'
	option force_dns '0'
	option notrack_dns '0'
	option procd_trigger_wan6 '0'
	option heartbeat_domain '-'
	option user '${HTTPS_DNS_PROXY_USER}'
	option group '${HTTPS_DNS_PROXY_GROUP}'
	option listen_addr '${listen_addr}'
	option force_ip_family 'auto'

config https-dns-proxy
	option bootstrap_dns '${bootstrap_dns}'
	option resolver_url '${resolver_url}'
	option listen_addr '${listen_addr}'
	option listen_port '${listen_port}'
EOF
    if ! chmod 644 "$tmp_cfg" || ! mv -f "$tmp_cfg" "$HTTPS_DNS_PROXY_CONFIG"; then
        rm -f "$tmp_cfg"
        log error "Failed to write $HTTPS_DNS_PROXY_CONFIG."
        return 1
    fi
    log info "Wrote injection-free $HTTPS_DNS_PROXY_CONFIG (${listen_addr}:${listen_port})"
}

configure_justclash_bypass_dns() {
    local listen_port="$1"
    local nft_apply tproxy_port dns_port

    if ! is_bin_installed uci || [ ! -f /etc/config/justclash ]; then
        log warn "JustClash UCI config was not found. Configure bypass DNS manually after installing JustClash:"
        log warn "  uci set justclash.settings.nft_excluded_hijack_dns_port='${listen_port}'"
        log warn "  uci commit justclash && /etc/init.d/justclash reload"
        return 0
    fi

    tproxy_port=$(uci -q get justclash.proxy.tproxy_port || true)
    dns_port=$(uci -q get justclash.proxy.dns_listen_port || true)
    if [ "$tproxy_port" = "$listen_port" ] || [ "$dns_port" = "$listen_port" ]; then
        log error "Port ${listen_port} conflicts with JustClash tproxy_port/dns_listen_port."
        return 1
    fi

    uci set "justclash.settings.nft_excluded_hijack_dns_port=${listen_port}" || return 1
    uci commit justclash || return 1
    log info "Configured JustClash bypass DNS (port ${listen_port})."

    nft_apply=$(uci -q get justclash.settings.nft_apply_changes || true)
    if [ "$nft_apply" = "0" ]; then
        log warn "JustClash nft_apply_changes is '0'; bypass DNS redirect requires nft_apply_changes='1'."
    fi

    if [ -x /etc/init.d/justclash ] && /etc/init.d/justclash running >/dev/null 2>&1; then
        log info "Reloading JustClash to apply bypass DNS settings..."
        /etc/init.d/justclash reload || log warn "Failed to reload JustClash; reload it manually."
    fi
}

setup_https_dns_proxy() {
    local skip_pkg_update="${1:-0}"
    local listen_addr="::" tproxy_port dns_port was_installed=0 had_config=0

    if is_bin_installed uci && [ -f /etc/config/justclash ]; then
        tproxy_port=$(uci -q get justclash.proxy.tproxy_port || true)
        dns_port=$(uci -q get justclash.proxy.dns_listen_port || true)
        if [ "$tproxy_port" = "$HTTPS_DNS_PROXY_PORT" ] || [ "$dns_port" = "$HTTPS_DNS_PROXY_PORT" ]; then
            log error "Port ${HTTPS_DNS_PROXY_PORT} conflicts with JustClash tproxy_port/dns_listen_port."
            return 1
        fi
    fi

    if [ -r /proc/sys/net/ipv6/bindv6only ] && [ "$(cat /proc/sys/net/ipv6/bindv6only 2>/dev/null)" = "1" ]; then
        log warn "net.ipv6.bindv6only=1; '::' will accept IPv6 only (set bindv6only=0 or listen_addr='0.0.0.0' for IPv4)."
    fi

    log info "[Setting up https-dns-proxy (Yandex DoH, ${listen_addr}:${HTTPS_DNS_PROXY_PORT})]"
    if pkg_is_installed https-dns-proxy; then
        was_installed=1
        log info "https-dns-proxy is already installed."
        if [ -x "$HTTPS_DNS_PROXY_INIT" ]; then
            # Stop existing instance first so it restores /etc/config/dhcp and removes any prior notrack table.
            "$HTTPS_DNS_PROXY_INIT" stop >/dev/null 2>&1 || true
        fi
    fi

    [ -f "$HTTPS_DNS_PROXY_CONFIG" ] && had_config=1
    # Pre-seed the injection-free config before installing so opkg/apk keep it and postinst never touches dnsmasq or fw4.
    write_https_dns_proxy_config "$HTTPS_DNS_PROXY_RESOLVER_URL" "$HTTPS_DNS_PROXY_BOOTSTRAP_DNS" "$listen_addr" "$HTTPS_DNS_PROXY_PORT" || return 1

    if [ "$was_installed" -eq 0 ]; then
        if [ "$skip_pkg_update" -ne 1 ] && ! pkg_list_update; then
            [ "$had_config" -eq 1 ] || rm -f "$HTTPS_DNS_PROXY_CONFIG"
            return 1
        fi
        if ! pkg_install https-dns-proxy; then
            [ "$had_config" -eq 1 ] || rm -f "$HTTPS_DNS_PROXY_CONFIG"
            log error "Failed to install https-dns-proxy."
            return 1
        fi
        rm -f "${HTTPS_DNS_PROXY_CONFIG}-opkg" "${HTTPS_DNS_PROXY_CONFIG}.apk-new"
    fi

    if [ -e "$HTTPS_DNS_PROXY_NOTRACK_FILE" ]; then
        rm -f "$HTTPS_DNS_PROXY_NOTRACK_FILE"
    fi

    configure_justclash_bypass_dns "$HTTPS_DNS_PROXY_PORT" || return 1

    if [ ! -x "$HTTPS_DNS_PROXY_INIT" ]; then
        log error "Init script not found: $HTTPS_DNS_PROXY_INIT"
        return 1
    fi
    "$HTTPS_DNS_PROXY_INIT" enable || {
        log error "Failed to enable https-dns-proxy."
        return 1
    }
    "$HTTPS_DNS_PROXY_INIT" start || {
        log error "Failed to start https-dns-proxy."
        return 1
    }
    log info "https-dns-proxy is enabled and started (${listen_addr}:${HTTPS_DNS_PROXY_PORT})."
}

install_service() {
    local install_lang="none" want_hdp=0
    mkdir -p "$TMP_DOWNLOAD_PATH" || return 1

    diagnostic_tools
    diagnostic_net
    if [ "$CHECK_SPACE" -eq 1 ]; then
        diagnostic_mem
    fi
    if [ "$AUTOMATED" -ne 1 ]; then
        install_translation_interactive
        case "$?" in
        0) ;;
        2) install_lang="ru" ;;
        3) install_lang="zh-cn" ;;
        *) return 1 ;;
        esac
        if [ "$INSTALL_HTTPS_DNS_PROXY" -eq 1 ]; then
            want_hdp=1
        elif https_dns_proxy_confirm_interactive; then
            want_hdp=1
        fi
    elif [ "$INSTALL_HTTPS_DNS_PROXY" -eq 1 ]; then
        want_hdp=1
    fi

    diagnostic_conflicts install || return 1
    install_packages || return 1
    core_update || return 1
    packages_download "$install_lang" || return 1
    packages_install
    if [ "$want_hdp" -eq 1 ]; then
        setup_https_dns_proxy 1 || return 1
    fi
}

install_local_packages() {
    local source_path="$1" extension package

    case "$source_path" in
    /*) ;;
    *) source_path="./$source_path" ;;
    esac

    if is_bin_installed apk; then
        extension=apk
    elif is_bin_installed opkg; then
        extension=ipk
    else
        log err "No package manager is available."
        return 1
    fi

    set --
    if [ -d "$source_path" ]; then
        for package in "$source_path"/*."$extension"; do
            if [ -f "$package" ]; then
                set -- "$@" "$package"
            fi
        done
    elif [ -f "$source_path" ]; then
        case "$source_path" in
        *."$extension") set -- "$source_path" ;;
        esac
    else
        log err "Local package path is missing or invalid: $source_path"
        return 1
    fi

    if [ "$#" -eq 0 ]; then
        log err "Expected .${extension} packages at $source_path."
        return 1
    fi
    for package; do
        if [ ! -r "$package" ]; then
            log err "Cannot read package: $package"
            return 1
        fi
    done

    diagnostic_conflicts install || return 1
    log info "[Installing local packages]"
    pkg_install_local "$@" || return 1
    if [ "$INSTALL_HTTPS_DNS_PROXY" -eq 1 ]; then
        setup_https_dns_proxy 0 || return 1
    fi
}

uninstall_service() {
    local installed=0
    if pkg_is_installed justclash || pkg_is_installed luci-app-justclash; then
        installed=1
    fi
    justclash_packages_remove || return 1
    if [ "$installed" -eq 0 ]; then
        log info "Cleaning up known JustClash files and directories."
        rm -rf /usr/bin/justclash /tmp/justclash /etc/init.d/justclash || return 1
    fi
    if [ -x "$CORE_PATH" ]; then
        core_remove
    fi
}

cleanup_service() {
    local backup path saved result=0
    local init_script=/etc/init.d/justclash
    local service_dir=/etc/justclash

    log info "[Cleaning up JustClash]"
    if ! is_bin_installed apk && ! is_bin_installed opkg; then
        log err "No package manager is available."
        return 1
    fi

    if [ -x "$init_script" ]; then
        log info "Stopping JustClash..."
        if ! "$init_script" stop && "$init_script" running; then
            log err "JustClash is still running."
            return 1
        fi
        if ! "$init_script" disable; then
            log err "Failed to disable JustClash."
            return 1
        fi
    fi

    set -- /etc/config/justclash "$service_dir/user.rulesets.json" "$service_dir/user.block.rulesets.json"
    backup=$(mktemp -d /tmp/justclash.cleanup.XXXXXX) || {
        log err "Failed to create a configuration backup for cleanup."
        return 1
    }
    for path; do
        if [ -e "$path" ] && ! cp -p "$path" "$backup/${path##*/}"; then
            log err "Failed to back up $path."
            rm -rf -- "$backup"
            return 1
        fi
    done

    justclash_packages_remove || result=1

    for path; do
        saved="$backup/${path##*/}"
        if [ -f "$saved" ] && [ ! -e "$path" ]; then
            if ! { mkdir -p "${path%/*}" && cp -p "$saved" "$path"; }; then
                log err "Failed to restore $path. The backup is in $backup."
                return 1
            fi
        fi
    done
    rm -rf -- "$backup" || return 1
    [ "$result" -eq 0 ] || return 1

    if [ -d "$service_dir" ] && [ ! -L "$service_dir" ]; then
        for path in "$service_dir"/* "$service_dir"/.[!.]* "$service_dir"/..?*; do
            case "$path" in
            "$service_dir/user.rulesets.json" | "$service_dir/user.block.rulesets.json") continue ;;
            esac
            rm -rf -- "$path" || return 1
        done
        rmdir "$service_dir" 2>/dev/null || :
    fi

    rm -rf -- /tmp/justclash /usr/bin/justclash /www/luci-static/resources/view/justclash || return 1
    rm -f -- "$CORE_PATH" "$init_script" /etc/rc.d/[SK][0-9][0-9]justclash \
        /usr/libexec/rpcd/justclash \
        /etc/uci-defaults/99-justclash /lib/upgrade/keep.d/justclash /etc/config/justclash.apk-new /etc/config/justclash-opkg \
        /usr/share/luci/menu.d/luci-app-justclash.json /usr/share/rpcd/acl.d/luci-app-justclash.json \
        /usr/lib/lua/luci/i18n/justclash.*.lmo || return 1
    log info "JustClash cleanup complete. Configuration kept."
}

diagnostic() {
    local result=0
    diagnostic_tools
    diagnostic_net
    diagnostic_mem check || result=1
    diagnostic_conflicts check || result=1
    return "$result"
}

print_menu() {
    printf '%s\n' \
        '  1. Install or update JustClash' \
        '  2. Uninstall JustClash' \
        '  3. Update Mihomo' \
        '  4. Remove Mihomo' \
        '  5. Run diagnostics' \
        '  6. Cleanup JustClash (keep configuration)' \
        '  7. Sync system time (NTP)' \
        '  8. Install & configure https-dns-proxy (bypass DNS)' \
        '  0. Exit' \
        ''
}

run() {
    local choice
    clear_screen
    banner
    while true; do
        print_menu
        printf "Enter your choice [0-8]: "
        if ! read -r choice; then
            printf "\n"
            exit 0
        fi
        case "$choice" in
        1)
            log info "[Installing JustClash]"
            install_service
            ;;
        2)
            log info "[Uninstalling JustClash]"
            uninstall_service
            ;;
        3)
            log info "[Updating the Mihomo core]"
            install_packages && core_update
            ;;
        4)
            log info "[Removing the Mihomo core]"
            core_remove
            ;;
        5)
            log info "[Starting diagnostics]"
            diagnostic
            ;;
        6)
            cleanup_service
            ;;
        7)
            sync_time
            ;;
        8)
            setup_https_dns_proxy 0
            ;;
        0)
            echo "Exiting..."
            exit 0
            ;;
        *)
            echo "Invalid option. Please enter a number between 0 and 8."
            ;;
        esac
        printf "\n"
    done
}

print_usage() {
    cat <<'EOF'
Usage: sh service.sh [command] [options]

  (no command)        Open the interactive menu
  install             Install or update JustClash and prepare the stable Mihomo core
  install local PATH  Install a local package file or all matching packages in a directory
  core update         Install or update the Mihomo core
  check               Run installer diagnostics without removing packages
  -h, --help          Show this help

Options:
  -v, --version VERSION   Select a release for online install or core update
                          Format: [v]X.Y.Z[_rcN], with one or two digits for N
  -y, --yes               Run install without prompts
  -S, --skip-space-check  Skip the free-space check for online install or core update
      --atomic            Replace the Mihomo binary atomically via a temp file and rename
      --with-https-dns-proxy
                          Install and configure https-dns-proxy (Yandex DoH, port 5053)
  -s, --silent            Hide stdout; requires --yes for install
EOF
}

usage_error() {
    printf '%s\nRun sh service.sh --help for usage.\n' "$1" >&2
    exit 2
}

main() {
    local action="${1:-}" version="" install_path="" silent=0

    if [ "$#" -eq 0 ]; then
        run
        return $?
    fi

    shift
    case "$action" in
    install)
        if [ "${1:-}" = local ]; then
            action=install_local
            shift
        fi
        ;;
    check) ;;
    core)
        [ "${1:-}" = update ] || usage_error "Expected core update."
        shift
        ;;
    -h | --help)
        [ "$#" -eq 0 ] || usage_error "--help takes no arguments."
        print_usage
        return $?
        ;;
    *) usage_error "Unknown command." ;;
    esac

    while [ "$#" -gt 0 ]; do
        case "$1" in
        -v | --version)
            case "$action" in
            install | core) ;;
            *) usage_error "--version requires online install or core update." ;;
            esac
            [ "$#" -ge 2 ] || usage_error "--version requires a version."
            version="$2"
            case "$version" in
            *[!0123456789._rcv]*) usage_error "Invalid version format." ;;
            esac
            printf '%s\n' "$version" | grep -Eq "^${VERSION_NUMBER_PATTERN}$" || usage_error "Invalid version format."
            shift
            ;;
        -y | --yes)
            case "$action" in
            install | install_local) ;;
            *) usage_error "--yes is only supported with install." ;;
            esac
            AUTOMATED=1
            ;;
        -S | --skip-space-check)
            case "$action" in
            install | core) ;;
            *) usage_error "--skip-space-check requires online install or core update." ;;
            esac
            CHECK_SPACE=0
            ;;
        --atomic)
            case "$action" in
            install | core) ;;
            *) usage_error "--atomic requires online install or core update." ;;
            esac
            CORE_ATOMIC=1
            ;;
        --with-https-dns-proxy)
            case "$action" in
            install | install_local) ;;
            *) usage_error "--with-https-dns-proxy is only supported with install." ;;
            esac
            INSTALL_HTTPS_DNS_PROXY=1
            ;;
        -s | --silent) silent=1 ;;
        -* | '') usage_error "Unknown option or extra argument." ;;
        *)
            [ "$action" = install_local ] && [ -z "$install_path" ] || usage_error "Unknown option or extra argument."
            install_path="$1"
            ;;
        esac
        shift
    done

    if [ "$action" = install_local ] && [ -z "$install_path" ]; then
        usage_error "install local requires a path to a package or directory."
    fi

    if [ "$silent" -eq 1 ]; then
        case "$action" in
        install | install_local)
            [ "$AUTOMATED" -eq 1 ] || usage_error "--silent requires --yes with install."
            ;;
        esac
        exec >/dev/null
    fi

    case "$action" in
    install)
        JUSTCLASH_CUSTOM_VERSION="${version#v}"
        if [ "$AUTOMATED" -eq 1 ]; then
            log info "[Starting automated installation]"
            log info "Device model: $(info_device)"
            log info "Architecture: $(get_os_arch)"
            install_service </dev/null
        else
            install_service
        fi
        ;;
    install_local)
        if [ "$AUTOMATED" -eq 1 ]; then
            install_local_packages "$install_path" </dev/null
        else
            install_local_packages "$install_path"
        fi
        ;;
    core)
        log info "[Starting Mihomo core update]"
        diagnostic_tools
        diagnostic_net
        if [ "$CHECK_SPACE" -eq 1 ]; then
            diagnostic_mem
        fi
        install_packages </dev/null || return 1
        core_update "$version" </dev/null
        ;;
    check) diagnostic ;;
    esac
}

main "$@"
