# Routing, Rulesets, Blocking, Geodata & Inbounds (LuCI)

[LuCI Guide](README.md) · [Documentation](../README.md)

Everything related to connection paths and traffic policy lives under **Services → Justclash → Setup → Routing**, **Rulesets**, and **Inbounds**.

## How Routing Components Fit Together

| Tab in Setup → Routing | Role |
| :--- | :--- |
| **Proxies** | Individual outbounds (URI link, Mihomo JSON object, or `direct://`) |
| **Proxy providers** | Remote subscriptions that feed nodes into groups |
| **Proxy groups** | Sets of outbounds/providers (`select`, `fallback`, `url-test`, `load-balance`) |
| **Block overrides** | Domain (empty DNS answer) and IP (`REJECT`) blocking |
| **Direct** | Rules routed through Mihomo's built-in `DIRECT` action |

```mermaid
flowchart LR
    Rule["Domain / Ruleset / Port / IP rule"] --> Group["Proxy group"]
    Rule --> Outbound["Single outbound"]
    Group --> Outbound
    Group --> Nodes["Subscription nodes"]
    Provider["Proxy provider"] -.-> Nodes
```

Deleting an outbound or group in LuCI automatically cleans up references in groups, resets matching inbound routes to `BY RULES`, and resets download paths to `DIRECT`.

---

## Outbounds (**Proxies**)

- **URI mode (`uri`)** accepts a single proxy link such as `vless://`, `vmess://`, `trojan://` or `direct://`.
    - SOCKS accepts `socks://`, `socks5://`, `socks5h://` and `socks5+resolve://`. Only the last form enables `resolve-destination`.
    - `http://` and `https://` specify HTTP CONNECT proxies. Use the proxy address with an optional port and no subscription path. HTTPS enables TLS with certificate verification.
    - SOCKS and HTTP accept plain or Base64-encoded user information. Percent-encode reserved URI characters.
    - A Mieru port range uses one proxy. If a link contains multiple port and protocol pairs, JustClash uses the first pair and issues a warning. Create separate entries to use the other pairs.
  - **Bind to interface**: Linux device name (not logical OpenWrt network name).
  - **Connect through** (`dialer_proxy`): chain this outbound through another outbound or group (e.g., set **Connect through** on `Exit` to `Transit` for router → `Transit` → `Exit` → destination).
  - **Routing mark**: optional kernel mark (`0x1`–`0x7fffffff`, keeping bits `0x4` and `0x80` clear) — see [fwmark handoff](dns-and-exclusions.md#hand-off-to-another-service-fwmark).
  - **Reality links**: X25519-MLKEM768 is enabled by default for VLESS/VMess/Trojan Reality; add `support-x25519mlkem768=false` in the URI query to disable it.
- **Object mode (`object`)**: paste a Mihomo JSON outbound object. Put `interface-name`, `ip-version`, `routing-mark`, and `dialer-proxy` directly inside the JSON (the separate URI fields do not override JSON).
- **Bulk import**: use **Add proxies in bulk (URI)** or **Add proxies in bulk (JSON)** above the table to add up to 32 entries at once, review them, then **Save & Apply**.

### Multi-WAN & Failover with `direct://`

1. Make sure both WAN or VPN devices already work in OpenWrt.
2. Create two `uri` entries with **Link** = `direct://` (e.g., `Direct_WAN_A`, `Direct_WAN_B`) and set **Bind to interface** to each outgoing device.
3. Add a **Proxy group**:
   - **`fallback`** — primary/backup failover (first healthy member wins; existing TCP sessions do not migrate across WANs).
   - **`url-test`** — lowest measured delay within the configured tolerance.
   - **`load-balance`** — spread connections (`consistent-hashing`, `round-robin`, `sticky-sessions`, `least-connections`, or `time-rotation`).

---

## Subscriptions (**Proxy providers**)

- **Get subscription with** selects the outbound used to **download** the subscription itself (not the traffic path for websites).
- **Override** applies `interface-name`, `ip-version`, `routing-mark`, `dialer-proxy`, and Reality MLKEM768 (`override_reality_mlkem768`, default enabled) to imported nodes.
- **Security / headers**:
  - `header_hwid` defaults to `real` (sends router identity headers), supports `spoofed` (uses only custom fields with no fallback), or **Disable** (`-`).
  - `header_user_agent` defaults to `__mihomo__` (`Mihomo/<core-version>`).

---

## Custom Rulesets (**Setup → Rulesets**)

A ruleset entry defines a **source** only — it becomes active when referenced by an outbound, group, **Direct**, or **Block overrides**.

1. Open **Setup → Rulesets**, choose the **routing** or **blocking** catalog, and add a row.
2. Set a display name, unique ID, content type (`domain` or `ipcidr`), and HTTPS URL or absolute local file path (optional `Authorization` header supported).
   - For `domain`, LuCI auto-picks format from extension (`.txt`/`.list`/`.lst` → `text`, `.yaml`/`.yml` → `yaml`, otherwise `mrs`).
   - For `ipcidr`, LuCI requires `.txt`/`.list`/`.lst` (`text`) — these also populate `nftables` sets for raw-IP interception.
3. Click **Save** (writes `/etc/justclash/user.rulesets.json` or `user.block.rulesets.json` with mode `0600`).
4. Assign the ID in **Setup → Routing**, then click **Save & Apply** (or reload on **Status**).

For `ipcidr` rulesets, Mihomo checks already-known destination IPs (`no-resolve`) without extra DNS lookups.

---

## Blocking (**Setup → Routing → Block overrides**)

> **Important:** **Download through** chooses which outbound fetches the blocklist files — do **not** set it to `REJECT`.

- Domain blocklists, Geosite block categories, and manual domain suffixes emit empty DNS responses (requires clients to use JustClash DNS).
- IP blocklists, GeoIP block categories, and manual IPv4 CIDRs emit high-priority `REJECT` rules.
- Manual blocked IPv4 addresses are added to `nftables` interception automatically; for provider-based raw IP blocking, use `ipcidr/text` lists.

---

## Geodata (**Setup → Proxy → GeoData settings**)

Choose **Rulesets** on low-RAM routers (loads only what you select). Enable **Geodata mode** if you need combined `geosite.dat` / `geoip.dat` categories:

1. Check baseline RAM on **Status** first.
2. Enable Geodata and optionally auto-update (hours).
3. Source URLs can be edited under **Setup → Service → External resources**.
4. Select categories in **Setup → Routing** and compare memory after restart.

Remember binary GeoIP does **not** populate `nftables` sets — pair it with an active `ipcidr/text` ruleset if you need raw-IP interception without Fake-IP.

---

## Explicit Inbounds (**Setup → Inbounds**)

Use **Inbounds** for applications that explicitly connect to an HTTP, SOCKS, or Mixed proxy listener.

1. Restrict the port in **Network → Firewall** (`input`, TCP + UDP for `mixed`/`socks`, **both IPv4 and IPv6**) — inbounds listen on `0.0.0.0:<port>` (dual-stack may also accept IPv6), and JustClash does **not** create firewall rules for them.
2. Add a row: choose type (`mixed`, `socks`, or `http`), name (listener becomes `inbound_<NAME>`), port, and **Send traffic to** (`BY RULES`, `DIRECT`, `REJECT`, or an outbound/group).
3. Add **Authentication** (`user:pass`) entries in the modal form. Leaving the list empty allows unauthenticated proxy access and logs a warning.
4. Enable the row and click **Save & Apply**.

Rule order inside Mihomo: `DROP IN CORE` QUIC rules → fixed inbound rules → IP block rules → `Direct` rules → group rules → outbound rules → `MATCH,DIRECT`.
