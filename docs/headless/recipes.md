# Headless Recipes

[Headless](README.md) · [CLI](cli.md) · [UCI](uci.md)

Copy-pasteable SSH configurations for common scenarios. Always finish edits with `uci commit justclash`, `justclash config validate`, and `service justclash reload` (or `restart`).

## 1. First Outbound and Test Domain

```sh
justclash config proxy add --name First_Outbound --url '<CONNECTION_URI>'
justclash config route add --target proxy --name First_Outbound --domain example.com
justclash config validate
service justclash reload
```

Check that it appears and works:

```sh
justclash config proxy show First_Outbound
justclash runtime proxy list
justclash runtime proxy delay First_Outbound
```

## 2. Subscription Provider + Selector Group

```sh
justclash config provider add --name MySub --url '<SUBSCRIPTION_URL>'
justclash config group add --name Streaming --type select --provider MySub
justclash config route add --target group --name Streaming --domain example.com
service justclash reload
```

Switch nodes live:

```sh
justclash runtime proxy list
justclash runtime proxy select Streaming '<NODE_NAME>'
```

> If the subscription server itself is only reachable through an existing working outbound, run `justclash config provider set MySub --proxy '<WORKING_OUTBOUND>'`. Never point a provider at a group that depends solely on that same provider.

## 3. Chain Two Outbounds (`dialer_proxy`)

Route `Exit` through `Transit` (order: router → `Transit` → `Exit` → destination):

```sh
justclash config proxy add --name Transit --url '<TRANSIT_URI>'
justclash config proxy add --name Exit --url '<EXIT_URI>' --dialer-proxy Transit
service justclash reload
```

For raw Mihomo JSON outbounds (`mode=object`), use `--json` instead of `--url` and place `dialer-proxy`, `interface-name`, `routing-mark`, or `ip-version` inside the JSON object.

## 4. Custom User Ruleset (JSON Catalog)

User catalogs live in `/etc/justclash/user.rulesets.json` and `/etc/justclash/user.block.rulesets.json` (mode `0600`). Use `justclash config ruleset` for atomic updates:

```sh
# Routing ruleset (domain, MRS)
justclash config ruleset add \
    --id my-domains \
    --name 'My Domains' \
    --type domain \
    --url 'https://example.com/domains.mrs'

# IP-CIDR text ruleset (also populates nftables sets for raw-IP interception)
justclash config ruleset add \
    --id my-cidrs \
    --name 'My CIDRs' \
    --type ipcidr \
    --url 'https://example.com/cidrs.list'

# Private blocking ruleset with Authorization header
justclash config ruleset add --block \
    --id my-block \
    --name 'My Blocklist' \
    --type domain \
    --url 'https://example.com/block.mrs' \
    --auth 'Bearer <TOKEN>'

# Inspect (auth headers are redacted)
justclash config ruleset list
justclash config ruleset list --block
```

Adding a catalog entry does **not** activate it. Reference its ID in `enabled_list` (outbound/group/`direct_rules`) or `enabled_blocklist` (`block_rules`), then reload:

```sh
justclash config route add --target group --name Streaming --ruleset my-domains
service justclash reload
```

## 5. Blocking Rules

```sh
justclash config route add --target block \
    --ruleset '<BLOCKLIST_ID>' \
    --domain ads.example.com \
    --dest-ip 203.0.113.0/24
service justclash reload
```

If you need a custom download outbound for blocklists, set `uci set justclash.block_rules.proxy='<OUTBOUND>' && uci commit justclash` (download path, **not** `REJECT`).

Domains are answered with empty DNS records; IP rules emit high-priority `REJECT` rules.

## 6. Geodata Mode (Geosite / GeoIP)

Higher RAM usage than selective rulesets, but convenient if you rely on Geosite/GeoIP categories:

```sh
uci set justclash.proxy.geodata_mode='1'
uci set justclash.proxy.geodata_autoupdate='1'
uci set justclash.proxy.geodata_autoupdate_interval='24'
uci commit justclash
justclash config route add --target proxy --name First_Outbound --geosite youtube
service justclash reload
justclash runtime memory
```

> GeoIP does not populate `nftables` sets. For raw IP connections without Fake-IP, also attach an active `ipcidr/text` ruleset.

## 7. Multi-WAN Failover with `direct://`

Make sure both WAN devices already work in OpenWrt, then create named `direct://` outbounds bound to each device and group them:

```sh
justclash config proxy add --name Direct_WAN_A --url 'direct://' --interface '<WAN_A_DEVICE>' --ip-version dual
justclash config proxy add --name Direct_WAN_B --url 'direct://' --interface '<WAN_B_DEVICE>' --ip-version dual
justclash config group add --name WAN_Failover --type fallback --proxy Direct_WAN_A --proxy Direct_WAN_B
service justclash reload
```

For load balancing, pass `--type load-balance --strategy <strategy>` (or update later with `justclash config group set WAN_Failover --type load-balance --strategy round-robin`).

## 8. Hand Off Selected Traffic to Another Service (`fwmark`)

Set an unused mark leaving bits `0x4` and `0x80` clear (for example `0x1000000`):

```sh
justclash config proxy add --name Next_Service --url 'direct://' --routing-mark 0x1000000
service justclash reload
```

JustClash automatically adds matching bit-mask return rules (`(mark & 0x1000000) == 0x1000000`) to its output chain. The receiving service must handle locally generated sockets carrying that mark and avoid interception loops.

## 9. Explicit HTTP / SOCKS / Mixed Inbound

Restrict the port in OpenWrt's firewall (`input`, IPv4 + IPv6, TCP + UDP) **before** enabling:

```sh
justclash config inbound add \
    --name local-mixed \
    --type mixed \
    --port 7890 \
    --exit-rule 'BY RULES' \
    --auth 'user1:<STRONG_PASSWORD>'
service justclash reload
```

Listener name inside Mihomo rules is `inbound_local-mixed`.

## 10. Guest Network & Traffic Exclusions

**Intercepted guest** (same policy as LAN):

```sh
uci add_list justclash.settings.tproxy_input_interfaces='<GUEST_BRIDGE>'
uci commit justclash
service justclash reload
```

**Fully direct guest** (remove from interception **and** advertise a real-IP DNS resolver in guest DHCP):

```sh
uci del_list justclash.settings.tproxy_input_interfaces='<GUEST_BRIDGE>'
uci commit justclash
service justclash reload
```

**Bypass specific router services or LAN clients:**

```sh
uci add_list justclash.settings.nft_skuid_exclude_router='<USER_OR_UID>'
uci add_list justclash.settings.nft_ports_exclude_router='<PORT_OR_RANGE>'
uci add_list justclash.settings.nft_mac_exclude='<CLIENT_MAC>'
uci add_list justclash.settings.nft_ips_exclude='<CLIENT_IP_OR_CIDR>'
uci add_list justclash.settings.nft_ports_exclude='<PORT_OR_RANGE>'
uci commit justclash
service justclash reload
```

> Bypassed clients must receive **real IP addresses** from DNS. If they still query the router, configure a separate real-IP resolver on port `<PORT>` and set `nft_excluded_hijack_dns_port='<PORT>'` (plus `nft_excluded_hijack_dns_interfaces` for extra bridges). You can install and configure an injection-free `https-dns-proxy` instance on port `5053` (`listen_addr '::'`, `dnsmasq_config_update '-'`, `force_dns '0'`, `notrack_dns '0'`, canary domains disabled) via `service.sh` menu option `8` or `--with-https-dns-proxy` (Yandex DoH).
