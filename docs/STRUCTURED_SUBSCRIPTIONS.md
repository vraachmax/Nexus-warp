# Structured subscription import

The existing HTTPS downloader now sends decoded Xray and sing-box JSON to a bounded allowlisted outbound converter. Only individual VLESS/Trojan nodes with compatible TCP, WebSocket or gRPC and TLS/Reality are converted to the existing Mihomo share-link representation. Provider DNS, routing, inbounds and executable configuration are never loaded into an engine. Unsupported outbound fields, insecure TLS, chains and unsupported transports reject the outbound. Valid entries can coexist with skipped ones; diagnostics count skipped records (including direct/freedom entries). Base64 wrapped JSON is supported. This is intentionally a subset, not native Xray/sing-box execution or full Happ parity. JSON format detection and legacy metadata-only preview remain separate from actual connection evidence.

References: https://xtls.github.io/en/config/outbounds/vless.html ; https://sing-box.sagernet.org/configuration/outbound/vless/ ; https://wiki.metacubex.one/en/config/proxies/vless/

Tests cover synthetic examples, Base64, rejection of unsupported security options, and conversion to the existing engine model. No real server connection is tested. The approved WPF XAML is unchanged.
