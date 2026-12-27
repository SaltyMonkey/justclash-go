# First Setup in LuCI

[LuCI Guide](README.md) · [Documentation](../README.md)

This walkthrough routes **one test website** through your outbound while leaving the rest of your traffic on the normal internet path. Once that works, expand your rules using [Routing & Rules](routing-and-rules.md).

## 1. Enable Traffic Interception & DNS

Open **Services → Justclash → Setup → Service → Traffic rules**:

| Setting | Value for first test |
| :--- | :--- |
| Create nftables | Enabled |
| Client traffic interfaces | Your test device's bridge (usually `br-lan`) |
| Change DNS settings at startup | Enabled |

Open **Setup → DNS** and keep the defaults for now. Make sure your test device uses the router for DNS, and temporarily turn off browser Secure DNS / phone Private DNS while testing.

Click **Save** (not Apply yet).

## 2. Add Your First Connection

Open **Services → Justclash → Setup → Routing**:

### Option A: Single Connection Link

1. Go to the **Proxies** tab and add a row.
2. Enable it and enter a name (e.g., `First_Outbound`).
3. Set **Mode** to `uri` and paste your link into **Link**.
4. Add `example.com` (or your test domain) under additional domain routes.
5. Save the row.

### Option B: Subscription (Provider)

1. Go to **Proxy providers**, add an enabled row (e.g., `MySub`), and paste your subscription URL.
2. Go to **Proxy groups**, add an enabled `select` group (e.g., `Streaming`).
3. Under **Providers**, select `MySub`.
4. Add your test domain under the group's domain routes.
5. Save the rows.

> If the subscription server is only reachable through an already working outbound, set **Get subscription with** to that outbound — not to a group that depends only on this same subscription.

## 3. Apply and Start

1. Click **Save & Apply**.
2. Open **Status** and click **Start** (and **Enable on boot** once confirmed working).
3. If using a group, open **Monitor → Nodes** and pick a node (choose a **Test URL** first if running **Test delay**).

## 4. Verify It Works

1. Open your test website from the test device.
2. Open **Monitor → Connections** and confirm the connection appears with the expected outbound/group.
3. Open **Status** and confirm traffic counters move.
4. If anything fails, check **Logs → Service logs** first, then [Troubleshooting](../troubleshooting.md).

## Next Steps

- Add more outbounds, rulesets, blocking, or multi-WAN: [Routing & Rules](routing-and-rules.md)
- Configure exclusions, guest networks, or `fwmark` handoff: [DNS & Exclusions](dns-and-exclusions.md)
- Enable controller TLS if you use HTTPS LuCI: [Maintenance & TLS](maintenance-and-tls.md#controller-tls)
