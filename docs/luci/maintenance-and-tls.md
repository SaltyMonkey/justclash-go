# Maintenance, Backups & Controller TLS (LuCI)

[LuCI Guide](README.md) · [Security](../security.md)

## Updates (**Status → Maintenance**)

Package versions, the Mihomo binary, and downloaded ruleset catalogs update independently:

- **Update core**: downloads the core archive over HTTPS, verifies SHA-256 and gzip integrity before removing the old binary, and extracts in place. **A running service keeps using the previous binary until you click Restart** (then reload **Status** to verify the new version).
- **Update built-in data**: refreshes the built-in JSON ruleset catalogs and service data.
- **Update active rulesets**: asks the running Mihomo core to refresh active rule providers.
- **Clear Fake-IP cache** / **Clear DNS cache**: flushes runtime caches on the running core.

To change the core repository (default slim `SaltyMonkey/justclash-core-slim`, upstream `MetaCubeX/mihomo`, or custom HTTPS URL), open **Setup → Service → External resources**.

## Switching the Web Dashboard

Open **Setup → Proxy → Controller/API settings** to pick `MetaCubeXD`, `Zashboard`, or `YACD-meta`.

All three extract into `/etc/justclash/dashboard`, and Mihomo skips downloading if that directory is already non-empty. To switch an already-downloaded panel:

1. Over SSH, empty the directory: `rm -rf /etc/justclash/dashboard/*`
2. Select the new **Web dashboard** in LuCI and click **Save & Apply**.
3. Restart JustClash from **Status** and reopen the dashboard.

## Diagnostics & Config Inspection (**Status**)

- **Run diagnostics** (dropdown): runs `justclash diag full` via `rpcd` (without `--unsafe`, so it omits HWID, individual `nftables` set elements, and raw rule expressions, but **still contains** system info, ports, routes, safe config flags, cron schedules, and `dnsmasq` state — review before sharing). Switching the dropdown to **Run diagnostics unsafe** runs `diag full --unsafe` (adds HWID, set elements, and terse rule expressions) with a `Dangerous action!` warning when `write` ACL is granted.
- **Show Mihomo config** (dropdown): opens generated `/tmp/justclash/config.json` with known secrets masked (uses `GET /config/mihomo/redacted` over `control.sock`, with CLI fallback when stopped). Switching the dropdown to **Show Mihomo config unsafe** opens the unredacted file with a `Dangerous action!` warning and **Copy to clipboard** when `write` ACL is granted.
- **Show service config** (dropdown): opens `/etc/config/justclash` with known secrets masked (uses `GET /config/service/redacted` over `control.sock`, with CLI fallback when stopped). Switching the dropdown to **Show service config unsafe** opens the unredacted file with a `Dangerous action!` warning and **Copy to clipboard** when `write` ACL is granted.

To inspect unredacted files directly over SSH, run `justclash config show mihomo --unsafe` or `justclash config show service --unsafe`.

## Backups & OpenWrt Firmware Upgrades

Backups are managed via CLI (or automated cron under **Setup → Service**):

```sh
justclash config backup --dir /etc/justclash/backups --keep 5
```

Copy backups off `/tmp` (RAM) to safe storage — they contain `api_password`, proxy URIs, subscriptions, auth headers, and private keys.

**Before `sysupgrade` / Attended Sysupgrade:**

1. Open **Status** and click **Stop**.
2. Confirm normal DNS still works on your LAN.
3. Run the firmware upgrade.

Stopping cleanly restores `/etc/config/dhcp` so the upgraded router doesn't boot pointing `dnsmasq` at a missing Mihomo listener.

## Controller TLS

If you access LuCI over **HTTPS**, browsers block plain HTTP/WS requests to Mihomo on port `9090` (mixed content). You need valid **PEM**-encoded certificate and key files for the controller.

1. Prepare PEM files over SSH (installation auto-runs `justclash cert uhttpd` if files are missing):

   ```sh
   # Copy & convert uhttpd certificate/key (repeat after renewing uhttpd cert)
   justclash cert uhttpd

   # Or generate a dedicated self-signed ECDSA cert with SANs
   justclash cert generate 'DNS:<ROUTER_HOSTNAME>' 'IP:<ROUTER_ADDRESS>'
   ```

2. Open **Setup → Proxy → Controller/API settings**.
3. Enable **API TLS**, confirm paths (`/etc/justclash/api-cert.pem` and `/etc/justclash/api-key.pem`).
4. Click **Save & Apply**, then restart JustClash from **Status**.

### Browser Trust & Log Noise

- The certificate hostname/IP SAN must match the exact hostname/IP you use to open LuCI.
- Accepting a self-signed certificate via a browser exception can cause rejected WebSocket retries before succeeding. JustClash filters the exact `remote error: tls: unknown certificate` log noise — if live pages stay empty, check the browser's Network/Console errors and SAN entries even when **Service logs** looks quiet.
- If using a **reverse proxy**, forward WebSocket upgrades on the controller port and disable/redact query-string logging (browser WebSockets pass the controller password as a query parameter).

To roll back to plain HTTP on a trusted LAN, disable **API TLS**, **Save & Apply**, and restart JustClash.
