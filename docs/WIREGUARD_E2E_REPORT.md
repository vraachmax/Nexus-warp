# WireGuard P0 evidence · 2026-11-22

## Confirmed
- Added unit tests for WireGuard handshake health: never/recent/stale/future/malformed/multiple peers.
- The UI distinguishes active interface from confirmed recent key exchange.
- Green "protected" indicator is intentionally disabled until actual routing, DNS, IPv6 and failure-state tests can support it.

## Not verified
- No real VPS handshake. This environment has no WireGuard tools, CAP_NET_ADMIN or /dev/net/tun.
- No real DNS/IPv6 leak, kill-switch or failover certification. Linux wg-quick may restore regular routes on VPN disconnect.

## Next
Use a disposable Linux VPS and Linux client. Validate actual WireGuard handshake, egress routing, DNS resolver path, IPv6 handling, failure mode, reconnect and OS versions. Never upload private configs or raw IP logs. Track in [Issue #1](https://github.com/vraachmax/Nexus-warp/issues/1). 

## New: reproducible local route probe
Run **only after setting up your own test server and connecting the tunnel**:
```bash
sudo bash scripts/verify-wireguard.sh YOUR_INTERFACE
sudo bash scripts/verify-wireguard.sh YOUR_INTERFACE --active-probe
```
The passive command reads local WireGuard/routing state only. The active command explicitly connects to Cloudflare at IP `1.1.1.1` via the named interface (no DNS lookup; Cloudflare sees your VPN exit IP). It does **not** prove DNS/IPv6 leak safety. The CI test `scripts/tests/verify-network_test.sh` uses local stub commands with no real network.
