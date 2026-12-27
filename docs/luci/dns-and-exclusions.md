# DNS, Fake-IP, Exclusions & Guest Networks (LuCI)

[LuCI Guide](README.md) · [Documentation](../README.md)

DNS answers and traffic interception must match: clients that receive **Fake-IP** addresses must enter Mihomo, while bypassed clients must receive **real IP addresses**.

## DNS & Fake-IP (**Setup → DNS**)

Keep the shipped defaults for your first working setup.

| Field | Role |
| :--- | :--- |
| **Default nameservers** | Bootstrap IP-based resolvers used to resolve upstream DNS hostnames |
| **Proxy nameservers** | Resolvers used for outbound/provider server hostnames |
| **Nameservers** | Normal upstreams when no policy matches |
| **Direct nameservers** | Optional upstreams for direct outbounds |
| **Hosts mapping** | Static `<DOMAIN>/<IP>` entries (multiline editor, one per line) |
| **Nameserver policy** | Domain-specific `<MATCHER>/<UPSTREAM>` DNS routing (does not route website traffic by itself) |
| **Force real IP rules** | Domain suffixes/wildcards excluded from Fake-IP |
| **Respect routing rules** | Off by default; turn on to route upstream DNS through Mihomo rules (set Proxy nameservers too) |

Fake-IP generation order:
1. **Force real IP rules**
2. Domain matches from **Direct**, **Proxy groups**, and **Proxies**
3. Final real-IP fallback for unmatched domains

Remember **Setup → Proxy → Excluded from sniffer domains** only skips protocol sniffing for already-intercepted traffic — it does **not** force real DNS answers or bypass `nftables`.

### Client DNS Policy (**Setup → Service → Traffic rules**)

With **Create nftables** enabled, **Client DNS traffic** controls port 53 queries from **Client traffic interfaces**:
- **By rules** — follow normal routing.
- **Drop** — block external TCP/UDP port 53 queries.
- **Hijack** — redirect external port 53 queries to the router's DNS on port 53.

---

## Traffic Exclusions (**Setup → Service → Traffic rules**)

Excluded traffic stays completely in OpenWrt's kernel path (invisible to **Connections** and Mihomo rules). Use a **Direct** rule instead if you still want visibility in Mihomo.

| Control | Scope | Notes |
| :--- | :--- | :--- |
| **Router socket owner exclusions** | Router processes | Best way to exempt a local daemon without port collisions |
| **Router port exclusions** | Router TCP/UDP ports/ranges | Matches source and destination ports |
| **Client port exclusions** | Client firewall rules | TCP/UDP source and destination ports (default includes `6881`) |
| **Client MAC exclusions** | Directly connected clients | Works only on the same L2 bridge/Wi-Fi segment |
| **Client IP exclusions** | Forwarded clients | IPv4/IPv6 addresses or CIDRs (reserve static DHCP leases first) |

### Keeping DNS Working for Bypassed Clients

If an IP/MAC-excluded client still sends DNS queries to the router, it could receive Fake-IP answers and lose domain connectivity. To prevent that:

1. Run a separate real-IP DNS resolver on the router on an alternate port.
2. Under **Setup → Service → Traffic rules**, set **Bypassed DNS redirect port** to that port (requires **Create nftables**).

---

## Guest Networks

Always use the OpenWrt **bridge/device name** (not the firewall-zone name).

| Design | Guest bridge in **Client traffic interfaces** | DNS setup |
| :--- | :---: | :--- |
| Same policy as LAN | Yes | Router DNS (Fake-IP path) |
| Fully direct guest | No | Advertise a real-IP resolver in guest DHCP |
| Direct guest + dedicated router resolver | No | Put guest bridge in **Additional DNS redirect interfaces** and set **Bypassed DNS redirect port** |

> Never leave a direct guest client receiving Fake-IP answers — raw IPs will work while domain names fail.

---

## Hand Off to Another Service (`fwmark`)

To let Mihomo select traffic and pass it to another local router service (like a second TProxy daemon or tunnel):

1. Configure the receiving service to match an unused mark leaving bits `0x4` and `0x80` clear (e.g., `0x1000000`), handle router-originated sockets, and exclude its own outbound sockets to avoid loops.
2. Under **Setup → Routing → Proxies**, add an enabled entry:
   - **Mode**: `uri`
   - **Link**: `direct://`
   - **Routing mark**: `0x1000000`
3. Assign rules (or a group containing it) and click **Save & Apply**.

JustClash automatically adds bit-mask return rules for configured marks in its `output` chain.
