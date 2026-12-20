"""Compile the controller test with owned destinations, never a shipping binary."""
import json
from pathlib import Path
import sys

repo = Path(__file__).resolve().parents[2]
stage = Path(sys.argv[1]).resolve(strict=True)
installed = len(sys.argv) == 3 and sys.argv[2] == "--installed"
if len(sys.argv) != (3 if installed else 2):
    raise SystemExit("invalid overlay arguments")
prefix = "installed-" if installed else ""
ipv4, ipv6 = "198.18.253.17", "fd23:4e58:53::17"
replacements = {
    "vpn_tun.go": [
        ('return probeTunURL(ctx,s,"https://www.gstatic.com/generate_204")', "return privateVLESSHealth(ctx,s)"),
    ],
    "vpn_xray.go": [
        ('"gateway":[]string{"198.18.0.1/30","fdfe:dcba:9876::1/126"}',
         '"gateway":[]string{"198.18.253.21/30","fd23:4e58:53::21/126"}'),
        ('"dns":[]string{"1.1.1.1","2606:4700:4700::1111"}', f'"dns":[]string{{"{ipv4}","{ipv6}"}}'),
        ('"autoSystemRoutingTable":[]string{"0.0.0.0/0","::/0"}',
         f'"autoSystemRoutingTable":[]string{{"{ipv4}/32","{ipv6}/128"}}'),
        ('tr:=&http.Transport{Proxy:http.ProxyURL(proxy),DisableKeepAlives:true}',
         'tr:=&http.Transport{Proxy:http.ProxyURL(proxy),DisableKeepAlives:true,TLSClientConfig:privateVLESSProbeTLS()}'),
    ],
    "vpn_tun_routes_windows.go": [
        ("(ViaNexus '1.1.1.1')", f"(ViaNexus '{ipv4}')"),
        ("(ViaNexus '2606:4700:4700::1111')", f"(ViaNexus '{ipv6}')"),
    ],
}

overlay = {}
for name, changes in replacements.items():
    source = repo / name
    contents = source.read_text(encoding="utf-8")
    for before, after in changes:
        if contents.count(before) != 1:
            raise SystemExit(f"private fixture no longer matches controller source: {name}")
        if installed:
            after = after.replace("privateVLESSHealth", "installedFixtureHealth").replace("privateVLESSProbeTLS", "installedFixtureTLS")
        contents = contents.replace(before, after)
    destination = stage / (prefix + name)
    destination.write_text(contents, encoding="utf-8")
    overlay[str(source)] = str(destination)
(stage / (prefix + "overlay.json")).write_text(json.dumps({"Replace": overlay}), encoding="utf-8")
