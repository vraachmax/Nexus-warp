# NEXUS Connect · MVP 0.2.0

Self-hosted, local-first WireGuard tunnel manager. **Actual code and a browser-based dashboard, not a screenshot.** The first target is Linux, with profile generation/import working on Windows and macOS too.

**What works**
- Generate an X25519 WireGuard client/server keypair using the Go standard library; save private configurations with restricted file permissions.
- Validate and import existing one-peer `.conf` profiles. Reject `PostUp`, `PreUp`, and other command-executing directives (all unknown directives are rejected).
- On **Linux**, start/stop tunnels using `wg-quick`, inspect interface status and latest handshake using `wg`.
- Dashboard bound to `127.0.0.1`, protected with a random in-process API token, Host/Origin checks, restrictive CSP, and no external CDN.
- Provide a server setup script for a **VPS you control**. OpenWrt hardware integration is *not yet implemented*.

**What does NOT work yet**
- No one-click native control on Windows/macOS/iOS/Android; use the official WireGuard client and import the generated config.
- No proprietary VPN protocol, distributed residential exit nodes, automatic ban prevention, guaranteed unblocking, persistent client kill switch, split tunnelling, DNS leak certification, traffic accounting, subscription billing, or device firmware.
- The sample full tunnel sends `::/0` into the IPv4-only tunnel. IPv6 traffic may fail instead of connecting. Do not assume all IPv6 leak scenarios have been tested. Do not use this for anonymity-critical activity.
- A running interface is *not* proof of a successful handshake or working Internet. Verify `wg show`, external IP, and DNS independently.

## Build and run

Install Go (the source builds with Go 1.23+; use a currently supported Go release in production). On Linux:

```bash
sudo apt update
sudo apt install -y wireguard-tools iptables
cd nexus-connect
go test ./...
go build -o nexus .
sudo ./nexus
```

Open **http://127.0.0.1:8765** in a browser on the **same computer**. Do not expose this HTTP dashboard to your LAN, internet, reverse proxy, or port forwarding. The process runs as root for `wg-quick` and must be treated as privileged software; privilege separation is on the roadmap.

Without sudo, you can still create and import profiles, but activating a tunnel fails. On systems without `resolvconf`, installing the relevant DNS integration package may be necessary because the sample client uses `DNS = 1.1.1.1` (see WireGuard wg-quick documentation). `./nexus -h` shows flags. With sudo, private files default to `/root/.config/nexus-connect`. Do not commit or share generated `.conf` files.

On macOS/Windows, execute the appropriate binary, create or import profiles, and use the official WireGuard app to activate them. The NEXUS dashboard's Connect button is currently **Linux-only**.

## Create a server on your own VPS

1. Rent or use a Linux VPS with a reachable public IP, and open the chosen UDP port in the provider's network firewall.
2. In the NEXUS dashboard, enter the VPS IP/domain, profile name, and port (default: `51820`). Click **Create keys and configs**. Client config is saved to `profiles/NAME.conf`; server config is saved to `pairs/NAME-server.conf` in the app's private data directory.
3. Transfer **only the server config** to your VPS over SSH. First create a private destination on the VPS: `ssh ubuntu@YOUR_VPS 'mkdir -p -m 700 ~/nexus-private'`. Then copy the config using `scp /PATH/TO/nexus1-server.conf ubuntu@YOUR_VPS:nexus-private/`. Run `ssh ubuntu@YOUR_VPS 'chmod 600 ~/nexus-private/nexus1-server.conf'`. The source path is shown in the app's startup log (under `/root/.config/...` if run with `sudo`, in which case copy it to a secure user-owned location first). The sample uses one client per server; do not repeatedly replace an existing server configuration.
4. On the VPS:

```bash
sudo apt update
sudo apt install -y wireguard-tools iptables
ip route get 1.1.1.1  # identify outbound interface (e.g. eth0 or ens3)
sudo bash install-server.sh ~/nexus-private/nexus1-server.conf eth0
rm -f ~/nexus-private/nexus1-server.conf  # ordinary deletion; does not securely erase SSD data
sudo wg show wg0
```

Copy `scripts/install-server.sh` onto the VPS first. This script refuses to overwrite `/etc/wireguard/wg0.conf`, installs IPv4 forwarding and NAT hooks and starts `wg-quick@wg0`. It does **not** modify your provider firewall. If UFW/nftables rules block forwarding, configure them separately. **Review the script before running it as root.**

5. On your Linux client, choose **Connect** in the dashboard. For Windows/macOS/iOS/Android, import your local `profiles/NAME.conf` into the official WireGuard application.
6. Confirm a recent handshake on both peers (`sudo wg show`). Check the public IP/DNS and test reconnection and DNS behavior yourself. An online server is required; keys alone do not create an exit node.

## Threat model and limitations

- Configurations and private keys are stored **unencrypted at rest**, protected by OS permissions (on Unix, `0600`). Use full-disk encryption on the host.
- Any process running as the same user can potentially access the local API and/or its configs. This MVP does not protect against malware on the local machine.
- The dashboard intentionally binds only to IPv4 loopback; do not run it on an untrusted multi-user machine.
- Input parsing uses a strict allowlist specifically because `wg-quick` executes `PreUp`/`PostUp` shell code if present.
- Imported profiles must be from a trusted server. A VPN operator can observe IP metadata and any unencrypted traffic passing through its server.
- VPN transport does not change a service's eligibility, account rules, or risk controls. It does not guarantee that a particular AI provider allows access from a given country.

## Quick verification

```bash
go test ./...
go vet ./...
./nexus
# separate terminal:
curl -s http://127.0.0.1:8765/api/bootstrap
```

Never publish your bootstrap token, client/server configs or private keys. See `docs/ARCHITECTURE.md` for the technical roadmap.

## NEXUS Privacy Shield · browser-only, VPN-independent

`extension/privacy-shield` is an experimental Manifest V3 Chromium extension, independent of NEXUS VPN. It provides user-initiated WebRTC proxy-only routing preference, site geolocation content setting, and an optional (explicitly requested) external IP/country probe using `ipwho.is`. No telemetry or remote NEXUS infrastructure. Learn more in `docs/PRIVACY_SHIELD_RU.md`.

These controls do **not** mask your public exit IP, spoof timezone/locale/device fingerprint, control native Claude applications, defeat account checks, or guarantee regional service access. They can interfere with WebRTC calling and site location features.

## Desktop Shield 0.3 (opt-in, experimental)

NEXUS 0.3 adds a separate `nexus-shield` command with a deny-by-default Linux
process isolation policy using system `bubblewrap` and strict Windows Sandbox
`.wsb` templates under `samples/windows/`. Neither is enabled automatically.
Mac users must currently use a separately configured VM; a macOS isolation
agent does NOT exist in this release.

Linux example (isolated CLI process, no network, no host home/credentials):

```sh
nexus-shield launch --workspace="$HOME/projects/example" -- /usr/bin/node /workspace/mcp-server.js
```

The MCP server only sees the allowed project, read-only, plus system libraries;
its network is disabled. Use `--online` explicitly only if necessary, knowing
that host network access and IP/DNS/location metadata will remain possible.
No security guarantee is made for applications that already run outside the
sandbox, have full disk access, or can make their own MCP calls. The launcher
has not yet been integration-tested on a real host with bubblewrap.

Full Russian instructions: [`docs/DESKTOP_SHIELD_RU.md`](docs/DESKTOP_SHIELD_RU.md).

## NEXUS 0.5 preview: distribution and one-click dashboard startup

The 0.5 preview opens the local browser dashboard automatically when launched; start the platform-specific `NEXUS-Connect` executable or macOS `.app` bundle. This **does not auto-connect a VPN**, install a background daemon, enable sandboxing, or bypass OS trust prompts. macOS archives are **unsigned and not notarized**. On Windows the unsigned executable may be flagged by SmartScreen. Use only if you trust the repository and verify the SHA256 file. See `packaging/START_RU.md`.

CI: `.github/workflows/build-release.yml` runs Go/JS checks, cross-compiles five packages, uploads Actions artifacts and creates a `v0.5.0-preview.1` **prerelease**. The initial source bundle under `source-import/` is for bootstrapping the repository into ordinary source files. Built ZIPs belong in Releases, not git history.
