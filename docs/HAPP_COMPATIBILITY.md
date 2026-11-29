# Happ compatibility acceptance
Target: every provider-authorized subscription usable in Happ should be usable in NEXUS. This is NOT a claim of current parity.
Happ uses Xray. The pinned Mihomo backend now maps basic VLESS XHTTP/SplitHTTP and HTTPUpgrade from ordinary share links and supported structured documents. XHTTP path, host and mode are preserved; unsupported extra parameters are rejected rather than silently discarded. No provider routing is executed. Advanced XHTTP options and native Xray remain open.
Happ Crypt links conceal provider configuration by design. They require an official supported export, integration or provider-issued standard subscription. No private key extraction, spoofed Happ identity or access-control bypass. A third-party client cannot promise acceptance by a provider which restricts access to Happ.
Acceptance: test each format and transport on a controlled endpoint, verify installed engine config parsing, authenticate and transfer traffic through the selected node, compare with Happ on authorized subscriptions, test renewal/device limits, and record failures. TUN and DNS/IPv6 testing are separate. No design changes.
Official references:
https://www.happ.su/main/dev-docs/crypto-link
https://www.happ.su/main/dev-docs/examples-of-links-and-parameters
https://wiki.metacubex.one/en/config/proxies/transport/
