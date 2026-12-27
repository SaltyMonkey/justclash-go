# Unix Socket Management (`control.sock` & `mihomo.sock`)

[Headless](README.md) · [Architecture](../architecture.md) · [`ubus` API](ubus.md) · [Automation](automation.md)

JustClash uses two local Unix domain sockets inside `/tmp/justclash` (directory mode `0700`, RAM-backed `tmpfs`) to separate **orchestrator lifecycle control** from **Mihomo core runtime control**.

> **Who should use what:**
> - **End users (SSH):** use `service justclash ...` and the `justclash` CLI for simplicity — you do not need to memorize `curl --unix-socket` paths or HTTP endpoints.
> - **Developers & integrations (`init.d`, `rpcd`, `cron`, monitoring scripts):** prefer `control.sock` and `mihomo.sock` whenever the daemon is running instead of spawning another `/usr/bin/justclash` process. Avoiding extra Go process spawns saves CPU and extra anonymous RAM (`RssAnon`), prevents slow polling on low-end routers, and keeps `POST /data/update` non-blocking (`202 Accepted`). Fall back to the CLI only when the socket is absent.

| Socket | Owner | Permissions | Protocol | Primary callers |
| :--- | :--- | :--- | :--- | :--- |
| `/tmp/justclash/control.sock` | `justclash` orchestrator | `0600` | HTTP/1.1 JSON | `service justclash reload/stop`, `justclash reload/repair/bypass/stop`, `rpcd` (`ubus`), `cron` jobs, health/status scripts |
| `/tmp/justclash/mihomo.sock` | Mihomo core | Created by Mihomo inside `0700` dir | Mihomo controller HTTP/1.1 & NDJSON streams | Orchestrator health check & hot-reload, `justclash runtime ...`, `rpcd` (`versions`) |

> **Why LuCI does not use `mihomo.sock` directly:** Browsers cannot connect to Unix domain sockets. `rpcd`/`ubus` is request/response only (no WebSocket streaming for `traffic`, `memory`, `connections`, and `logs`), and standard OpenWrt `uhttpd` does not reverse-proxy WebSockets to Unix sockets. LuCI therefore uses `ubus` (`justclash`) for orchestrator operations and connects directly to Mihomo's TCP controller port for live views.

---

## Orchestrator Control Socket (`/tmp/justclash/control.sock`)

### Lifecycle

1. The orchestrator creates `/tmp/justclash` (`0700`), removes any stale socket file, binds `control.sock`, and sets mode `0600`.
2. It starts listening **before** boot delays (`wait_for_wan`, `delayed_boot`) and initial reconciliation so `GET /status` and `POST /stop` respond immediately during startup (preventing `stop` from racing into fallback cleanup).
3. On clean shutdown, the HTTP server shuts down (up to `3s`), closes the listener, and removes `/tmp/justclash/control.sock`.
4. All mutating layer operations (`reload`, `repair`, `core/restart`, `bypass/on`, `bypass/off`) are serialized behind the orchestrator mutex and return `503` while the orchestrator is still starting or stopping.

### HTTP Endpoints

| Method & Path | Timeout (`SendControl`) | Success | Error codes | What it does |
| :--- | :--- | :--- | :--- | :--- |
| `GET /status` | `2s` | `200 OK` (JSON) | `500` | Returns live `Status` snapshot (no lock on orchestrator ops) |
| `GET /config/service/redacted` | `15s` (caller) | `200 OK` (`text/plain`) | `503`, `500` | Returns `/etc/config/justclash` with sensitive fields redacted |
| `GET /config/mihomo/redacted` | `15s` (caller) | `200 OK` (`text/plain`) | `503`, `500` | Returns pretty-printed `/tmp/justclash/config.json` with sensitive fields redacted (calls `debug.FreeOSMemory()` on return) |
| `POST /reload` | `45s` | `200 OK` | `503`, `500` | Reconciles changed layers (`dnsmasq`, `routing`, `nftables`, `core_process`) and hot-reloads or restarts Mihomo as needed |
| `POST /repair` | `45s` | `200 OK` | `503`, `500` | Reapplies policy routing, `nftables`, and `dnsmasq` without restarting Mihomo; clears `bypassed` state. Fails if config has pending changes (run `reload` first) |
| `POST /core/restart` | `45s` | `200 OK` | `503`, `500` | Restarts only the Mihomo process using the active core spec without tearing down `nftables`, policy routing, or `dnsmasq` |
| `POST /bypass/on` | `45s` | `200 OK` | `503`, `500` | Stops ruleset watcher, cleans up `nftables`, policy routing, and `dnsmasq`, sets `bypassed: true` while keeping Mihomo running |
| `POST /bypass/off` | `45s` | `200 OK` | `503`, `500` | Runs `repair` to restore network interception and clears `bypassed` state |
| `POST /backup` | `15s` | `200 OK` | `503`, `409`, `500` | Creates a streaming `0600` `.tar.gz` backup using UCI `config_backup_dir` and `config_backup_keep`. Returns `409 Conflict` while another daemon backup is running. |
| `POST /data/update` | `2s` (`2m` async) | `202 Accepted` | `503`, `409`, `500` | Downloads and validates all four built-in JSON catalogs before replacing changed files. Returns `409 Conflict` if an update is already running. A failed reload is retried on the next successful update while running outside bypass mode. |
| `POST /stop` | `2s` | `202 Accepted` | — | Triggers graceful shutdown (cleans up `nftables`, routing, `dnsmasq`, stops Mihomo, removes both sockets) |

### `GET /status` Payload

```json
{
  "state": "running",
  "orchestrator_pid": 1234,
  "mihomo_pid": 1256,
  "started_at": "2026-12-23T08:00:00Z",
  "uptime_seconds": 3600,
  "core_uptime_seconds": 3590,
  "restarts": 0,
  "config_fingerprint": "...",
  "active_rulesets": ["cloudflare", "ru"],
  "last_reload_at": "2026-12-23T08:05:00Z",
  "last_reload_error": "",
  "bypassed": false
}
```

Optional fields (`config_fingerprint`, `active_rulesets`, `last_reload_at`, `last_reload_error`, `bypassed`) are omitted when empty or false.

### Direct `curl` Examples

```sh
# Query orchestrator status or redacted configs
curl --unix-socket /tmp/justclash/control.sock -fsS -m 2 http://localhost/status
curl --unix-socket /tmp/justclash/control.sock -fsS -m 15 http://localhost/config/service/redacted
curl --unix-socket /tmp/justclash/control.sock -fsS -m 15 http://localhost/config/mihomo/redacted

# Trigger layer-aware reload / network repair / Mihomo-only restart
curl --unix-socket /tmp/justclash/control.sock -fsS -m 45 -X POST http://localhost/reload
curl --unix-socket /tmp/justclash/control.sock -fsS -m 45 -X POST http://localhost/repair
curl --unix-socket /tmp/justclash/control.sock -fsS -m 45 -X POST http://localhost/core/restart

# Pause and resume interception without stopping Mihomo
curl --unix-socket /tmp/justclash/control.sock -fsS -m 45 -X POST http://localhost/bypass/on
curl --unix-socket /tmp/justclash/control.sock -fsS -m 45 -X POST http://localhost/bypass/off

# Create a backup or start async service data update
curl --unix-socket /tmp/justclash/control.sock -fsS -m 15 -X POST http://localhost/backup
curl --unix-socket /tmp/justclash/control.sock -fsS -m 2 -X POST http://localhost/data/update
```

> The hostname `http://localhost` is only required by HTTP/1.1 framing; traffic never leaves the Unix socket.

### Fallback When `control.sock` Is Absent

| Caller | Behavior without `control.sock` |
| :--- | :--- |
| `service justclash reload` | Falls back to `stop` then `start` |
| `justclash stop` | Stops matching `/usr/bin/mihomo` processes and runs direct `nftables`/routing/`dnsmasq` cleanup |
| `service justclash stop` | Calls `/usr/bin/justclash stop` with `ENV_JUSTCLASH_RUN_CONTEXT=procd` |
| `rpcd` `backup` / `resources_update` (`data`) / `config_show_redacted` | Spawns `justclash config backup` / `justclash resources data update` / `justclash config show {service,mihomo}` directly |
| Cron jobs (`Service data update`, `Config backup`) | Run CLI equivalents directly when the orchestrator is stopped |
| Cron jobs (`Core autorestart`, `Scheduled bypass`) | No-op when `[ -S /tmp/justclash/control.sock ]` is false |

---

## Mihomo Core Socket (`/tmp/justclash/mihomo.sock`)

Configured in the generated `/tmp/justclash/config.json` via `external-controller-unix`. No controller password header is required on the Unix socket because access is gated by `/tmp/justclash` (`0700`, `root`-only).

### Internal Orchestrator Calls

- **Health check:** `GET /version` every `30s` (`3s` timeout). Three consecutive failures trigger a supervised Mihomo restart.
- **Hot-reload:** `PUT /configs?force=true` with `{"path":"/tmp/justclash/config.json"}` (`15s` timeout) when only config contents changed and `core_process` settings stayed the same. If the socket reload fails, the orchestrator falls back to restarting Mihomo.
- **CLI (`justclash runtime ...`):** Lists/switches proxies, measures delays, inspects/closes connections, reads traffic/memory, updates providers, toggles rules, and streams NDJSON logs (`GET /logs`).
- **`rpcd` (`versions`):** Probes `GET /version` over `mihomo.sock` before falling back to `/usr/bin/mihomo -v`.

### Direct `curl` Examples

```sh
# Check Mihomo runtime version
curl --unix-socket /tmp/justclash/mihomo.sock -fsS -m 2 http://localhost/version

# Flush DNS or Fake-IP cache
curl --unix-socket /tmp/justclash/mihomo.sock -fsS -X POST http://localhost/cache/dns/flush
curl --unix-socket /tmp/justclash/mihomo.sock -fsS -X POST http://localhost/cache/fakeip/flush

# Stream live logs (NDJSON)
curl --unix-socket /tmp/justclash/mihomo.sock -Ns 'http://localhost/logs?level=warning'
```

## Troubleshooting Sockets

```sh
# Inspect permissions, owner, PIDs, and status via CLI
justclash diag orchestrator

# Confirm sockets exist inside mode-0700 /tmp/justclash
ls -ld /tmp/justclash
ls -l /tmp/justclash/*.sock
```

If `/tmp/justclash/control.sock` is stale after an abrupt crash (`SIGKILL`), the next `service justclash start` removes and recreates it automatically. Inside the Go codebase, all Unix socket HTTP requests and NDJSON streams share `src/internal/unixhttp`.
