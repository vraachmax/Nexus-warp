# NEXUS Connect — architecture and roadmap

```text
Browser localhost only
       │  HTTP + short-lived in-process random API token
       ▼
Go local controller (single process)
 ├─ Strict WireGuard configuration parser/serializer
 ├─ crypto/ecdh X25519 profile & key generation
 ├─ 0600 local profile store
 ├─ Linux backend: wg-quick up/down + wg show diagnostics
 └─ embedded offline web dashboard
       │
       ▼
WireGuard OS tunnel ── encrypted UDP ── YOUR Linux VPS (wg0 + NAT)
                                         │
                                         └── internet

Future: Tauri desktop shell / Android GUI / OpenWrt device agent
        consume a versioned controller API; separate unprivileged GUI
        from a restricted privileged networking service.
```

## Design decisions
- **Go standard library**: small auditable codebase, low runtime overhead, easy Linux/ARM cross-compilation.
- **WireGuard instead of custom cryptography**: safer, mature, available on OpenWrt. No proprietary encrypted protocol is being invented.
- **Local-only first**: no user database, no central server controlling every client, no payment/telemetry collection.
- **Bring-your-own VPS**: the MVP doesn't operate residential proxies, shared exit nodes, or third-party IP pools.
- **Key safety**: shell-capable directives rejected on client import, profile names/path constrained, keys never included in status API, all browser strings inserted using `textContent`.

## Roadmap with acceptance gates

### M0 / implemented and tested locally
- Config generator/import; local API/dashboard; one peer; `wg-quick` backend.
- `go test ./...`, `go vet ./...`, compile release binaries, curl HTTP checks.
- Cannot verify true end-to-end tunnel here without root networking privileges and a real VPS.

### M1 / cross-platform client
- Separate privileged networking service and UI. macOS Network Extension and Windows WireGuard tunnel-service integration, with platform-specific signed builds.
- Add integration tests, real networking handshake, up/down state, IPv6/DNS and DNS leak tests, secure key storage.
- Add robust kill-switch, multi-profile selection and reconnection with transparent failure modes.

### M2 / device
- OpenWrt support and ARM64 hardware validation; onboard via pairing QR/secure local channel.
- Router DNS settings, LAN routing, per-device policies, watchdog, signed OTA updates, rollback.
- Benchmarks on 1GB or less RAM, high-load traffic and prolonged reconnection.

### M3 / productisation
- Multiple peers and key rotation, multi-server fleet, server hardening, subscription billing only after a viable business model and legal review.
- Independent penetration test, privacy policy, threat model and regional compliance review.

## Production blockers
The `wg-quick` process currently runs with elevated privileges and also serves HTTP; this needs privilege separation. The system has no global kill-switch, fail-closed DNS certification, secure OS credential store, automatic key rotation, or formal end-to-end network test. Do not position MVP 0.2 as a finished privacy appliance.

## M0.2 / Browser Privacy Shield independent of VPN

```text
Any user + Any VPN (or no VPN)
            │
            ▼
Chromium MV3 extension `extension/privacy-shield`
  ├─ User toggle → chrome.privacy.network.webRTCIPHandlingPolicy
  ├─ User toggle → chrome.contentSettings.location (ordinary profile)
  ├─ Local inspection → timezone, language, effective content setting
  └─ Optional click + browser grant → HTTPS ipwho.is public IP/country probe
```

This is not a VPN, IP spoofing, time-zone spoofing or guarantee against location inference. It cannot protect native applications or stop account and server-side anti-abuse checks. Chrome desktop is the primary target. No user browsing data are sent to NEXUS.

The extension does not share permissions or private keys with the local Go controller. The website dashboard's signal diagnostics are read-only and scoped to its own origin; browser permission states on other origins can differ.


## M0.3 Desktop Shield (new, separate opt-in)

```
Go local dashboard /api/desktop-shield (capability report only)
   |
   +--> Linux CLI nexus-shield --launch -> bubblewrap (deny-by-default)
   |       empty home/env/IPC, no host /etc, workspace ro, network offline
   |       --online permits host network, NO VPN route guarantee
   +--> Windows CLI windows-template -> protected Windows Sandbox .wsb
   |       no host folder, no clipboard, camera, mic, printer, GPU; offline
   +--> macOS: isolation implementation NOT present; docs for separate VM
```

No process injection, screen monitoring, location spoofing, permission revocation,
network interception or global firewall configuration. Running an untrusted app
outside the sandbox bypasses NEXUS entirely. MCP child processes can be isolated
via stdio wrapper on Linux, but MCP hosts retain their own host privileges.
Read `docs/DESKTOP_SHIELD_RU.md` and run the Linux sandbox negative tests before
positioning this as a security product.

## M0.4 / Protected AI Workspace CLI (Linux prototype)

```text
Host project --local filtered copy--> Bundle: project/ + private-home/
                                         |  source never mounted
                                         v
                                 bwrap whole CLI process
                                 |       |          |
                           Claude CLI   Bash     local MCP
                                 |          (same OS boundary)
                          explicit host network option (not private VPN!)
                                         |
                                 workspace-changes
                                         |
                              user reviews and copies changes manually
```

The copy excludes known sensitive filenames, build folders and symlinks, but this
is NOT a complete secret/geo-data scanner. No host networking privacy is implied
by copying a project. Windows/macOS VM launchers, separate egress gateway,
MCP capability broker and safe export remain future tasks. See
`docs/PROTECTED_AI_WORKSPACE_RU.md` for threat model and commands.
