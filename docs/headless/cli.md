# CLI Reference (`justclash`)

[Headless](README.md) · [Documentation](../README.md)

The Go binary `/usr/bin/justclash` organizes commands into five groups: **Service Management**, **Live Control**, **Configuration**, **Resources**, and **Diagnostics & Logs**.

> **For end users vs. integrations:** Use the `justclash` CLI interactively over SSH for simplicity and offline operations. If you are writing scripts, `rpcd` handlers, or frequent checks against a **running** service, prefer `/tmp/justclash/control.sock` or `/tmp/justclash/mihomo.sock` (see [Socket Management](sockets.md)) instead of spawning extra Go processes — fall back to the CLI only when the socket is absent.

## Global Flag

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--config <path>` | `/etc/config/justclash` | Alternate JustClash UCI config file path |

Run `justclash --help` or `justclash <cmd> --help` on the router to inspect exact usage.

---

## Service Management

Prefer `service justclash <action>` for `procd`-managed start/stop. Direct commands talk to the orchestrator's control socket (`/tmp/justclash/control.sock`) or Mihomo's Unix socket (`/tmp/justclash/mihomo.sock`).

| Command | Aliases | Purpose |
| :--- | :--- | :--- |
| `justclash start` | `run` | Run the orchestrator in the foreground (used by `procd`) |
| `justclash stop` | — | Stop the running service and clean up runtime state |
| `justclash reload` | — | Reconcile configuration changes without unnecessary restarts *(live control)* |
| `justclash repair` | — | Reapply policy routing, `nftables`, and `dnsmasq` without restarting Mihomo *(live control)* |
| `justclash bypass on` | — | Temporarily pause `nftables`, policy routing, and `dnsmasq` while keeping Mihomo running *(live control)* |
| `justclash bypass off` | — | Restore `nftables`, policy routing, and `dnsmasq` without restarting Mihomo *(live control)* |
| `justclash version package` | — | Print the JustClash package version |
| `justclash version core` | — | Print the installed Mihomo core version |

### Cron Scheduling (`schedule`)

| Command | Purpose |
| :--- | :--- |
| `justclash schedule list` | List JustClash cron entries |
| `justclash schedule sync` | Rebuild JustClash cron jobs from `/etc/config/justclash` |
| `justclash schedule remove` | Remove all JustClash cron jobs |

Run `justclash schedule sync` after changing `mihomo_cron_*` or autobackup settings via UCI.

### Live Mihomo Control (`runtime`)

All `runtime` subcommands talk directly to Mihomo via `/tmp/justclash/mihomo.sock` (no controller password needed locally).

| Command | Flags / Args | Purpose |
| :--- | :--- | :--- |
| `runtime proxy list` | — | List proxies and selector groups with active choice and delay |
| `runtime proxy select <group> <node>` | — | Switch active member in a `select` group |
| `runtime proxy reset <group>` | — | Reset pinned selection on an automatic group |
| `runtime proxy delay <name>` | `--group`, `--url`, `--timeout` (100–60000 ms) | Measure latency for a node or every node in a group |
| `runtime connections list` | — | List active connections |
| `runtime connections count` | — | Print active connection count |
| `runtime close-connection <id>` | — | Close one connection by ID |
| `runtime close-all-connections` | — | Close all active connections |
| `runtime memory` | — | Show current Mihomo `inuse` and `oslimit` memory snapshot |
| `runtime traffic` | — | Show current upload/download traffic rate snapshot |
| `runtime providers` | — | List proxy and rule providers with status |
| `runtime update-providers` | — | Refresh all proxy and rule providers |
| `runtime update-provider <proxy\|rule> <name>` | — | Refresh one named proxy or rule provider |
| `runtime rules` | — | List active rules and their indices |
| `runtime rule enable <index>` / `disable <index>` | — | Toggle an active rule at runtime |
| `runtime flush-dns` | — | Clear Mihomo DNS cache |
| `runtime flush-fakeip` | — | Clear Mihomo Fake-IP cache |
| `runtime logs` | `--level <debug\|info\|warning\|error\|silent>` | Stream live Mihomo logs |

---

## Configuration (`config` & `cert`)

### Initialization, Inspection, Backup & Reset

| Command | Flags | Purpose |
| :--- | :--- | :--- |
| `config init` | — | Generate `api_password` (if placeholder) and apply `0600` permissions |
| `config validate` | — | Validate saved UCI config (including disabled sections) |
| `config show service` | `--unsafe` | Show UCI config (secrets redacted unless `--unsafe`) |
| `config show mihomo` | `--unsafe` | Show generated `/tmp/justclash/config.json` (redacted unless `--unsafe`) |
| `config backup [path]` | `--dir <dir>`, `--keep <N>` | Create a `tar.gz` backup of user config files (`--keep 0` disables pruning) |
| `config restore [path]` | `-y`, `--yes` | Restore from archive (defaults to latest matching backup in `/tmp`) |
| `config reset` | `-y`, `--yes` | Reset UCI config to default (saves previous file to `/etc/config/justclash.bak`) |

`--dir` and a positional backup `[path]` cannot be used together.

### Managing Outbounds, Providers, Groups & Inbounds

All four resource kinds share the same subcommand pattern:

```sh
justclash config <proxy|provider|group|inbound> add [flags]
justclash config <proxy|provider|group|inbound> set <name> [flags]
justclash config <proxy|provider|group|inbound> show <name>
justclash config <proxy|provider|group|inbound> list
justclash config <proxy|provider|group|inbound> enable <name>
justclash config <proxy|provider|group|inbound> disable <name>
justclash config <proxy|provider|group|inbound> remove <name>
justclash config <proxy|group> reorder (--ids 3,1,2 | --names c,a,b)
```

`show` prints redacted details (never exposing proxy URIs, JSON objects, subscription URLs, authorization headers, or inbound credentials). In `set`, passing an empty string (`""`) clears optional scalar options; untouched flags are left alone.

For `proxy` and `group`, `list` includes a 1-based **`#`** index column matching rule evaluation order (earlier entries take precedence). `reorder` requires **every** existing entry of that type exactly once, using either `--ids` or `--names` (mutually exclusive).

Flags for `add`:

| Resource | Flags |
| :--- | :--- |
| `proxy` | `--name` (required), `--url` (URI or `direct://`) **or** `--json` (object mode); URI-only: `--interface`, `--routing-mark`, `--ip-version`, `--dialer-proxy` |
| `provider` | `--name` (required), `--url` (required), `--proxy`, `--update-interval`, `--hwid` (`real`/`spoofed`/`-`), `--user-agent`, `--override-interface`, `--override-mark`, `--override-ip-version`, `--override-dialer-proxy` |
| `group` | `--name` (required), `--type` (`select`/`fallback`/`url-test`/`load-balance`), `--strategy`, `--default`, `--proxy`, `--provider` (both repeatable or comma-separated) |
| `inbound` | `--name` (required), `--port` (required, 1–65535), `--type` (`mixed`/`socks`/`http`, default `mixed`), `--exit-rule` (default `BY RULES`), `--auth <user:pass>` (repeatable) |

Flags for `set <name>`:

| Resource | Flags |
| :--- | :--- |
| `proxy` | `--url` (switches to URI mode), `--json` (switches to object mode), `--interface`, `--routing-mark`, `--ip-version`, `--dialer-proxy` (URI mode only) |
| `provider` | `--url`, `--proxy`, `--update-interval`, `--hwid`, `--user-agent`, `--override-interface`, `--override-mark`, `--override-ip-version`, `--override-dialer-proxy` |
| `group` | `--type`, `--strategy`, `--default`, `--add-proxy`, `--remove-proxy`, `--add-provider`, `--remove-provider` (list flags repeatable or comma-separated) |
| `inbound` | `--type`, `--port`, `--exit-rule`, `--add-auth`, `--remove-auth` (repeatable), `--clear-auth` |

Group member flags accept both forms in one command. For example, `justclash config group set Europe --add-proxy A,B --add-proxy C` adds A, B and C in that order. Existing members keep their positions. To pass a literal comma, preserve CSV double quotes inside shell quotes, as in `--add-proxy '"A,B"'`.

For inbounds, repeat `--auth`, `--add-auth` or `--remove-auth` for each entry. Commas in these values are literal.

### Managing Routing Rules (`config route`)

Manage domains, rulesets, IP/CIDR matches, ports, and geodata rules on outbounds, groups, `direct_rules`, and `block_rules` in one place:

```sh
justclash config route list   --target <proxy|group|direct|block> [--name <name>]
justclash config route add    --target <proxy|group|direct|block> [--name <name>] [rule flags]
justclash config route remove --target <proxy|group|direct|block> [--name <name>] [rule flags]
```

- `--name` is required for `proxy` and `group`, and disallowed for singleton targets `direct` and `block` (`add` creates the singleton with `enabled='1'` if absent).
- On `add` and `remove`, you can repeat any rule flag, use a comma-separated list, or combine both forms, as in `--tcp-port 80,443 --tcp-port 8000-8100`. Values are trimmed and empty entries are ignored. New rules are added once in order of first appearance.

| Flag | Supported targets |
| :--- | :--- |
| `--domain <suffix>` | `proxy`, `group`, `direct`, `block` |
| `--ruleset <id>` | `proxy`, `group`, `direct`, `block` |
| `--dest-ip <cidr>` | `proxy`, `group`, `direct`, `block` |
| `--geosite <category>` | `proxy`, `group`, `direct`, `block` |
| `--geoip <category>` | `proxy`, `group`, `direct`, `block` |
| `--src-ip <cidr>` | `proxy`, `group` |
| `--tcp-port <port\|range>` | `proxy`, `group` |
| `--udp-port <port\|range>` | `proxy`, `group` |

### Managing User Ruleset Catalogs (`config ruleset`)

Operates on `/etc/justclash/user.rulesets.json` by default; pass `--block` for `/etc/justclash/user.block.rulesets.json`. Writes are atomic with mode `0600`.

| Command | Flags | Purpose |
| :--- | :--- | :--- |
| `config ruleset list` | `--block` | List built-in and user rulesets (`auth` headers redacted) |
| `config ruleset add` | `--id`, `--name`, `--url` (required); `--type` (`domain`/`ipcidr`, default `domain`); `--auth`; `--block` | Add a custom user ruleset entry |
| `config ruleset remove <id>` | `--block` | Remove a user ruleset entry by ID |

### Controller TLS Certificates (`cert`)

| Command | Purpose |
| :--- | :--- |
| `cert uhttpd` | Copy `uhttpd` certificate and key as PEM (auto-converts DER) to `api_tls_cert` / `api_tls_key` |
| `cert generate <SAN> [SAN ...]` | Generate a self-signed ECDSA certificate (`DNS:host` or `IP:addr` SAN entries) |

Default output paths are `/etc/justclash/api-cert.pem` and `/etc/justclash/api-key.pem` (key mode `0600`).

---

## Resources (`resources`)

| Command | Flags | Purpose |
| :--- | :--- | :--- |
| `resources core check` | — | Print installed and available Mihomo versions without downloading |
| `resources core update` | `--atomic` | Verify HTTPS, SHA-256, and gzip before replacing `/usr/bin/mihomo` (removes the old binary first by default; `--atomic` writes a temp file and renames) |
| `resources core remove` | `-y`, `--yes` | Remove `/usr/bin/mihomo` |
| `resources data update` | — | Refresh built-in ruleset JSON catalogs and service data |

---

## Diagnostics & Logs (`diag`, `logs`, `debug`)

| Command | Flags | Purpose |
| :--- | :--- | :--- |
| `justclash events` | `--limit N`, `--detailed`, `--json` | Read the most recent orchestrator events in chronological order. |
| `diag orchestrator` | — | Inspect orchestrator/Mihomo PIDs, control socket status, uptime, restarts, fingerprints, and `nftables` table presence |
| `diag nft` | `--unsafe` | Inspect `inet justclash_tproxy` (`--unsafe` prints individual set elements and terse rule expressions) |
| `diag routes` | — | Inspect policy-routing rules and routes for table `100` |
| `diag hwid` | — | Print Hardware ID (sensitive device identifier — keep local) |
| `diag full` | `--unsafe` | Full runtime report (system/versions/RAM/storage, orchestrator, Mihomo, process RSS/uptime, ports, `dnsmasq`, config validation & safe flags, cron schedules, `nftables`, routes; `--unsafe` adds HWID, set elements, and terse rule expressions) |
| `logs service [N]` | alias: `logs system` | Show last `N` JustClash lines from syslog (default `40`) |
| `logs follow` | — | Stream JustClash syslog entries live |
| `debug watch <path> [path ...]` | — | Watch files/directories for filesystem change events |
| `debug parse uri` | `--name` (default `preview`), `--url` | Preview parsed proxy URI as Mihomo JSON without editing UCI |
| `debug parse provider` | `--name`, `--url` | Preview proxy provider JSON with defaults |
| `debug parse group` | `--name` | Preview proxy group JSON with defaults |

### Orchestrator events

```sh
justclash events
justclash events --limit 10 --detailed
justclash events --limit 5 --json
```

The running orchestrator keeps its latest 64 events in memory. Restarting JustClash clears the history and resets the event IDs. Restarting only Mihomo preserves the history. The command needs a running orchestrator.

The control socket accepts `GET /events` and `GET /events?limit=10`. Omitting the limit or setting it to zero returns all retained events. Positive limits select the newest entries and preserve chronological order. Negative and malformed limits are rejected.

The table displays local time. JSON uses UTC timestamps and the same envelope as the socket, with `{"events":[]}` for an empty history. Each event has `id`, `time` and `type`. Optional fields are `attempt`, `duration_ms` and a short `reason` code. For `data.updated`, the `resources` array lists only the filenames published by the successful update. The table shows these names in the `RESOURCES` column. An unchanged catalog set produces no update event. Use service logs for detailed errors.

A `core.started` event means the process was created. During automatic recovery, `core.recovered` includes the backoff time and indicates a successful process restart. API readiness is checked separately. A `core.recovery_cancelled` event with reason `core_replaced` means a different process was already started during backoff. Interface link events (`interface.up`, `interface.down`, `interface.missing`) record the interface name in `resources`; on state transitions, `reason` holds the previous state (`up`, `down`, or `missing`).

> [!CAUTION]
> Always inspect `diag full`, `diag nft --unsafe`, `diag hwid`, `config show --unsafe`, and `logs` before sharing — they can contain credentials, private URLs, domains, IP addresses, or device identifiers.

#### Reconcile timings

Use `justclash events --detailed` to see the stages of `service.started`, `reload.succeeded` and `reload.failed`. The control socket and `--json` always include available measurements in `timings`. The default table shows only the total duration.

| Stage | What the timer includes |
|---|---|
| `prepare_ms` | Waiting for the catalog lock, reading and validating settings, preflight checks and fingerprinting |
| `config_ms` | Reusing or generating the configuration, Mihomo validation when needed, snapshot creation, cron sync and persistent files |
| `core_ms` | Starting, reloading or restarting Mihomo, including a fallback restart |
| `network_ms` | Reconciling network settings and clearing bypass on success |
| `state_ms` | Saving state, updating runtime metadata, reconciling the controller IP and interface link watchers, and releasing the catalog lock |

An omitted stage did not run. A value of zero means the stage took less than one millisecond. The total is measured separately, so rounding can make it differ from the sum. Startup timings cover the initial reconcile and exclude boot delays and WAN waiting.

The table marks a reused configuration with `config (reused)`, corresponding to `config_reused: true` in JSON. Reuse can still require a core restart. On a failed reload, `reason` identifies the stage that failed, and the measurements include time spent in that stage.
