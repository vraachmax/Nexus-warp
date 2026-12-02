# Windows TUN recovery and protection
2026-11-30: before activation the service journals only the relative, strictly validated NEXUS runtime path and owner/engine. It requires successful node HTTPS probe and best-route samples for IPv4 and IPv6. These samples do not transmit packets or prove full route coverage. A host with IPv6 disabled is conservatively refused in this first version. On service start after a crash or on unexpected child exit, recovery checks the named adapter and common default/split-default routes, removes only the owned runtime directory, and clears the journal if checks pass. It never resets all networking or deletes another VPN's routes. Unresolved recovery blocks new sessions and can be retried by explicit disconnect. DNS and arbitrary routes are not restored or verified yet. During a live tunnel the journal remains on disk. The code is not a kill switch.
Next gate: dedicated Windows Filtering Platform policy independent of engine lifetime; pre-arm before changing routes, explicit endpoint-only allowance and system DNS/bootstrap policy, allow TUN traffic, test no physical egress after forced engine and service termination, sleep, network change, IPv6, restart and explicit authorized recovery/uninstall. Never globally change firewall defaults as a shortcut. Fail closed on incomplete filter installation. Test only in disposable Windows until manual recovery is verified.
Real provider acceptance needs authorized test subscriptions and controlled remote endpoints; CI currently only proves local route-limited fixture traffic. Do not include production credentials in the repository or logs.

## First WFP gate
The native C++ fixture uses Windows SDK Fwpm* APIs, a fixed isolated sublayer and persistent ALE connect filters in a non-dynamic session. Both rules are installed and removed transactionally. It blocks only local loopback destination port 51993, never real internet or global firewall settings. The disposable Windows Python test compares baseline TCP on IPv4/IPv6, verifies an unaffected control port, kills the owner process, checks the block persists, then removes only fixture objects and confirms connectivity. This is not the production policy and not shipped in the installer. No claim about UDP, established flows, reboot, DNS or physical egress. Production must use explicit endpoint and TUN interface exceptions and a complete policy in atomic transactions, plus authorized recovery. Reference: https://learn.microsoft.com/en-us/windows/win32/fwp/object-management and https://learn.microsoft.com/en-us/windows/win32/fwp/ale-re-authorization.

## Next WFP policy gate and runtime route monitoring
The native candidate in native/wfp-guard/policy.cpp builds an ALE deny-by-default policy with soft permits for loopback, exact verified executable identity + numeric endpoint + port, and a specific TUN interface LUID. Persistent objects are installed atomically. The unscoped planner is deliberately NOT reachable from the fixture CLI or installed on the user's PC. CI exercises the same filter builder only on two isolated loopback destination ports, tests the approved executable on correct/wrong port, a different executable on both ports, both IP families, owner termination and transactional removal. This is not a full-host, inbound, established-flow, packet-layer, DHCP, DNS or reboot proof. Production requires independently scoped packet-level protection, endpoint pinning, controlled bootstrap and a tested emergency rollback before enablement. See Microsoft's filtering conditions and arbitration documentation. In addition the running TUN session now samples local best-route state every 10 seconds, marks stale or unhealthy samples inactive in IPC, never sends extra internet probes and does not silently stop/fallback. Full traffic verification and the system-wide Kill Switch are still open.

Session journal v2 stores a SHA-256 digest of ordered resolver addresses grouped by Ethernet or Wi-Fi adapter GUID (including virtual Ethernet uplinks). Explicit disconnect and service recovery re-read these settings after checking the adapter and routes. A mismatch retains the journal for a retry. A genuine DHCP or adapter inventory change can also require investigation. This comparison does not verify DNS packet routing, other interface types, NRPT, or restore addresses. Older v1 journals retain their prior recovery behavior. On machines without matching adapters the inventory is empty.

### Experimental protected connection through the native controller
The authenticated VPN TUN operation `connect-protected` takes the same sourceID, nodeID and consent as connect. The preview accepts numeric Xray TCP endpoints and numeric Mihomo Hysteria2 UDP endpoints. Service startup records guard intent before arming WFP and launching the core. It commits TUN LUID permits after both route samples pass. Engine failure, service stop and restart retain the guard journal. An owner-authorized disconnect checks adapter, routes and DNS before clearing NEXUS filters. Administrators can stop the controller and run the installed native/NexusWfpGuard.exe clear locally for emergency release. Uninstall performs scoped cleanup before deleting that tool. CLI status reports the number of registered NEXUS filters.

This operation is opt-in via IPC. The default UI connection retains its previous behavior. ALE connect filtering alone does not establish protection for all existing flows, packet forwarding, interface changes, reboot or DNS leakage. The controller continues to report killSwitch=false pending full validation.

01.12.2026: the protected Windows test uses a local Trojan/TLS peer with a fresh certificate. A VLESS/Trojan TLS share link may specify a single SHA-256 certificate fingerprint in pcs (hex, optionally colon-separated). NEXUS passes that pin to the selected engine. The client keeps its usual trust configuration for links without a pin. The controlled HTTPS origin still requires Windows certificate verification.

### Protected sessions after a route change

Every ten seconds the controller checks the adapter and the selected Windows routes to the IPv4 and IPv6 probes. If a check fails in a protected session, the controller revokes the two TUN interface permits and stops the selected core. Its exit handler retries revocation. The persistent base policy and owner journal stay in place until an authorized disconnect. After a real change of network, a changed physical DNS digest may still require owner or administrator recovery as described above.

The Windows integration test covers ordinary core termination and an IPv4 route conflict injected on a disposable runner. It checks TCP and UDP DNS sockets bound to the physical IPv4 interface. A lack of DNS replies on these sockets measures application-visible connectivity. Establishing that no DNS queries leave a physical adapter also requires an independent packet capture.

If the controller cannot read an owner journal, it checks the persistent NEXUS WFP objects before accepting a new connection. Surviving filters trigger revocation of interface permits and block new connections. A regular disconnect cannot release an ownerless policy. For a missing journal, administrative cleanup followed by a disconnect retries the check. A damaged journal still requires investigation.

### Opt-in IPv6 DNS egress test

The hosted Windows workflow exercises IPv4 DNS and IPv6 tunnel payloads. Direct IPv6 DNS needs a separate reachable peer and is **pending live validation**. Use an elevated disposable Windows x64 VM and a second host on an isolated dual-stack test network. Assign the peer an IPv6 ULA (for example `fd42:4e58:1::53`) and allow TCP and UDP port 53 from the Windows VM. Keep ordinary IPv4 routing available for the existing route-monitor fixture. The test only sends DNS queries to the configured ULA. Its local Trojan/Hysteria2 peers and HTTPS origin are created by the test.

Run the fixture on the second host with permission to bind port 53.

```sh
python3 scripts/tests/guard-dns6-peer.py fd42:4e58:1::53
```

On Windows use PowerShell in the repository. Set `$bin` to the absolute path of the extracted preview's `native` directory. It must contain the packaged Xray, Mihomo, Wintun and NexusWfpGuard binaries. Use a disposable VM with console access. The timer only clears NEXUS-owned filters on that VM if the suite is interrupted.

```powershell
$guard = Join-Path $bin 'NexusWfpGuard.exe'
if ((& $guard status) -ne '0') { throw 'Expected a clean test VM' }
$exe = Join-Path $bin 'protected-ipv6.test.exe'
$core = (Get-FileHash (Join-Path $bin 'xray.exe')).Hash.ToLowerInvariant()
$dll = (Get-FileHash (Join-Path $bin 'wintun.dll')).Hash.ToLowerInvariant()
go test -c -ldflags "-X nexus-connect.xrayCoreHash=$core -X nexus-connect.xrayWintunHash=$dll" -o $exe .
if ($LASTEXITCODE) { throw 'Test build failed' }
$env:NEXUS_GUARD_LIVE = '1'
$env:NEXUS_GUARD_DNS6_PEER = 'fd42:4e58:1::53'
$rollback = Start-Process powershell.exe -ArgumentList "-NoProfile -Command `"Start-Sleep 380; & '$guard' clear`"" -PassThru
try {
    & $exe '-test.v' '-test.run=^TestProtectedIPv6DNS$' '-test.timeout=350s'
    if ($LASTEXITCODE) { throw 'IPv6 DNS test failed' }
} finally {
    & $guard clear
    if ($LASTEXITCODE -eq 0 -and !$rollback.HasExited) { $rollback.Kill() }
}
```

Both engines use new sockets and sockets opened before protection. The test pins each socket to the outgoing IPv6 interface with Winsock `IPV6_UNICAST_IF` and verifies replies before arming and after owner release. It expects no answers while protected, after forced core exit and after the route monitor stops the core. The route-loss case changes only the existing IPv4 monitor probe route. On the external fixture, `before` and `after` queries must appear for both transports in each scenario. Any `active` or `stopped` query in the fixture log indicates outbound DNS and fails acceptance, even if Windows received no reply.
