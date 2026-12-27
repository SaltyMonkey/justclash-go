# Troubleshooting

[Documentation](README.md)

Start with the **first error** in the service log (`justclash logs service 100` or **Logs → Service logs** in LuCI). Most failures come from invalid UCI values, a missing core, occupied ports, late WAN startup, or an incorrect system clock.

## Symptom Matrix

| Symptom | First thing to check | Usual fix |
| :--- | :--- | :--- |
| Works after manual restart, fails on reboot | Default route readiness at boot | Enable `wait_for_wan` (`wait_for_wan_max`) |
| WAN is up at boot, but DNS/routes are still settling | Neighboring OpenWrt services | Set a small `delayed_boot` (`delayed_boot_value`) |
| HTTPS downloads fail right after boot | Router system date/time | Check OpenWrt `sysntpd` and Mihomo `core_ntp_enabled` |
| Config validation fails | Exact section & option in service log | Fix the reported field (even in disabled sections) |
| Port validation fails | Active listeners on the router | Change the conflicting port or stop the other daemon |
| Mihomo binary missing | `justclash version core` | Run `justclash resources core update` |
| LuCI opens, but Monitor/Realtime logs are empty | Core status, `api_password`, TLS | See [LuCI troubleshooting](luci/README.md#when-live-pages-fail) |
| Website keeps bypassing Mihomo | DNS answer (Fake-IP vs real IP) + `nftables` | Verify client uses router DNS and check `diag nft` |
| Bypassed client loses domain access | Client receiving Fake-IP | Give bypassed client real-IP DNS (see [LuCI](luci/dns-and-exclusions.md) / [Headless](headless/recipes.md)) |

## Boot Readiness Options

These options are applied by `/etc/init.d/justclash` on `boot` (manual restarts do **not** replay the boot delays — verify changes with a reboot):

- **`wait_for_wan`** (`wait_for_wan_max`, default `90` s): waits for an active default route. Useful for PPPoE, LTE/5G, or slow DHCP uplinks.
- **`delayed_boot`** (`delayed_boot_value`, default `10` s): adds a short fixed delay after boot when routes exist but other services are still starting.

For clock synchronization on routers without an RTC, rely on OpenWrt's built-in `sysntpd` and Mihomo's internal `core_ntp_*` client (enabled by default in `justclash.proxy`).

In LuCI: **Services → JustClash → Setup → Service → Startup**.

Via SSH:

```sh
uci set justclash.settings.wait_for_wan='1'
uci set justclash.settings.wait_for_wan_max='90'
uci commit justclash
```

## Recommended Diagnostic Order

1. **Service status & logs:**

   ```sh
   service justclash status
   justclash logs service 100
   ```

2. **Config validation:**

   ```sh
   justclash config validate
   ```

   Remember: disabled `proxies`, `proxy_provider`, `proxy_group`, and `inbound` sections are still validated.

3. **Orchestrator, sockets, and Mihomo state:**

   ```sh
   justclash diag orchestrator
   ```

4. **Firewall and policy routing:**

   ```sh
   justclash diag nft
   justclash diag routes
   ```

   Add `--unsafe` to `diag nft` only locally when you need to inspect individual elements inside named sets.

5. **Full snapshot (local review):**

   ```sh
   justclash diag full
   ```

   Includes system/versions/RAM/storage, orchestrator/Mihomo status, process RSS & uptime, socket metadata, listening ports, `dnsmasq` state, config validation & safe flags, cron schedules, `nftables`, and routes. Pass `--unsafe` locally to also include `HWID`, `nftables` set elements, and terse rule expressions. **Review before sharing.**

6. **Recover network rules without restarting Mihomo:**

   ```sh
   justclash repair
   ```

## DNS Stuck After Crash or Interrupted Stop

JustClash stores its `dnsmasq` backup in `/etc/config/dhcp` (`justclash_applied` and `justclash_*` fields). Run:

```sh
service justclash stop
```

Even when Mihomo is not running, `stop` cleans up `nftables`, policy routing, and restores `dnsmasq` from the saved snapshot. Do **not** delete the `justclash_*` recovery options manually.

## Resetting Only as a Last Resort

Don't wipe your config just because startup failed — fix the reported option or restore a backup first. If you truly need defaults:

```sh
justclash config reset
service justclash restart
```

The previous config is saved to `/etc/config/justclash.bak`, and a new `api_password` will be generated on the next restart/init.
