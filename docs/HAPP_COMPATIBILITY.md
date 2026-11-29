# Happ compatibility acceptance
Target: every provider-authorized subscription usable in Happ should be usable in NEXUS. This is NOT a claim of current parity.
Happ uses Xray. The pinned Mihomo backend now maps basic VLESS XHTTP/SplitHTTP and HTTPUpgrade from ordinary share links and supported structured documents. XHTTP path, host and mode are preserved; unsupported extra parameters are rejected rather than silently discarded. No provider routing is executed. Advanced XHTTP options and native Xray remain open.
Happ Crypt links conceal provider configuration by design. They require an official supported export, integration or provider-issued standard subscription. No private key extraction, spoofed Happ identity or access-control bypass. A third-party client cannot promise acceptance by a provider which restricts access to Happ.
Acceptance: test each format and transport on a controlled endpoint, verify installed engine config parsing, authenticate and transfer traffic through the selected node, compare with Happ on authorized subscriptions, test renewal/device limits, and record failures. TUN and DNS/IPv6 testing are separate. No design changes.
Official references:
https://www.happ.su/main/dev-docs/crypto-link
https://www.happ.su/main/dev-docs/examples-of-links-and-parameters
https://wiki.metacubex.one/en/config/proxies/transport/

## Xray integration step
Pinned stable Xray v26.10.31, archive digest recorded in package-desktop.py; executable hash embedded in the controller at build time. Native Xray TUN configs are generated from the same canonical catalog node, not provider routes. Installed smoke test validates XHTTP and HTTPUpgrade via `xray run -test -config`. Activation is deliberately gated: the packaged engine does not yet replace Mihomo at runtime. Source/license notice accompanies binaries. Reference: https://xtls.github.io/en/config/inbounds/tun.html and https://github.com/XTLS/Xray-core/tree/v26.10.31. No UI changes.

## Runtime verification gate
The Windows package also ships the upstream Wintun DLL from the pinned archive, embeds its SHA-256 into the controller, and includes its license. A disposable Windows runner now tests actual Xray TUN with a single /32 benchmark destination, a loopback HTTP fixture and a TEST-ONLY freedom redirect. It checks actual bytes, adapter/route creation, graceful console shutdown, removal and unchanged default routes. This is not a production VPN, remote authentication, DNS leak or full default-route test. Xray runtime remains gated in the product until this test passes. Original design unchanged.
