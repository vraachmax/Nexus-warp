# Subscription compatibility — release gates

Goal: independent native VPN Hub plus AI Space, shared subscription catalog. Compatibility is validated by successful authorized provider import and a real connection, not a detected URL scheme.

Implemented in this change: mixed plain/base64 share links, BOM, wrapped labels, same-origin HTTPS redirects, multiple validated DNS addresses, HTTP status diagnostics, numeric quota/expiry metadata, Xray JSON recognition (inspection only).
Not yet implemented: executable Xray JSON adapter with strict validation, provider-authorized HWID registration and documented request options, cross-origin redirect approval, Clash/Mihomo YAML and sing-box JSON import, additional transports such as XHTTP, Windows TUN service, provider-approved Happ encrypted imports. Never silently impersonate a device or ignore provider restrictions. Do not send subscription URLs to third-party converters.
Test matrix: ordinary HTTPS, expired/denied, mixed unsupported entries, encoded bodies, JSON arrays, same-origin redirects, blocked private destinations, provider-authorized device registration, malformed configs, all supported protocol handshakes and Windows TUN. Test with authorized real subscriptions before release.

## Device registration
Implemented opt-in X-HWID / X-Device-OS / X-Device-Model with a random persistent seed and provider-origin scoped ID. The NEXUS client identifies itself as NEXUS, not Happ. A provider may reject it or require explicit client authorization; no existing device slot or identity is copied. Never send this data to other origins. The current UI requires the user to opt in again after restarting; persistence of that preference is pending.

## Happ proprietary encrypted format
Official reference: https://github.com/HappDev/happ_su/blob/main/dev-docs/crypto-link.md. The public API encrypts links; the private keys are embedded in Happ. No supported third-party decrypt/import API was found. An authorized provider-issued ordinary subscription or official integration is needed for direct import. Existing Happ handoff is not standalone compatibility.
