"""Windows-only route-limited live Xray TUN fixture. No public endpoint,
no production credentials, no default route changes. Run only in disposable CI.
"""
from contextlib import ExitStack
import ctypes
from ctypes import wintypes
import http.client
import http.server
import json
import os
from pathlib import Path
import secrets
import socket
import socketserver
import signal
import subprocess
import sys
import tempfile
import threading
import time

NAME = "NexusXRAYTest"
TARGET = "198.18.253.17"
PREFIX = TARGET + "/32"
GATEWAY = "198.18.253.21/30"

def ps(command):
    exe = Path(os.environ["SystemRoot"]) / "System32/WindowsPowerShell/v1.0/powershell.exe"
    return subprocess.check_output([str(exe), "-NoProfile", "-NonInteractive",
                                    "-Command", "$ErrorActionPreference='Stop'; " + command],
                                   text=True, timeout=30).strip()

def default_routes():
    return ps("Get-NetRoute | Where-Object DestinationPrefix -in '0.0.0.0/0','::/0' | Sort-Object InterfaceIndex,DestinationPrefix,NextHop | Select-Object InterfaceIndex,DestinationPrefix,NextHop,RouteMetric | ConvertTo-Json -Compress")

def test_routes():
    return int(ps(f"@(Get-NetRoute -DestinationPrefix '{PREFIX}' -ErrorAction SilentlyContinue).Count"))

def own_adapters():
    return int(ps(f"@(Get-NetAdapter -Name '{NAME}' -ErrorAction SilentlyContinue | Where-Object Status -eq 'Up').Count"))

def stop_child(child):
    # A separate console is created for the child. This test process is a
    # console Python, so use a tiny fresh GUI-less helper to attach and signal.
    if child.poll() is not None:
        return child.returncode == 0
    helper = subprocess.run([sys.executable, __file__, "--signal-child", str(child.pid)],
                            creationflags=subprocess.CREATE_NO_WINDOW, timeout=8)
    if helper.returncode == 0:
        try:
            return child.wait(timeout=15) == 0
        except subprocess.TimeoutExpired:
            pass
    child.kill()
    child.wait(timeout=10)
    return False

def signal_child(pid):
    k = ctypes.WinDLL("kernel32", use_last_error=True)
    k.FreeConsole()
    if not k.AttachConsole(wintypes.DWORD(pid)):
        return 2
    try:
        if not k.SetConsoleCtrlHandler(None, True):
            return 3
        if not k.GenerateConsoleCtrlEvent(0, 0):  # dedicated child console only
            return 4
        time.sleep(0.5)
        return 0
    finally:
        k.FreeConsole()

def main(core, crash=False):
    if os.name != "nt":
        raise RuntimeError("Windows runner required")
    core = Path(core).resolve(strict=True)
    mihomo = core.name.lower() == "mihomo.exe"
    assert core.with_name("wintun.dll").is_file(), "packaged Wintun missing"
    if test_routes() or own_adapters():
        raise RuntimeError("fixture route or adapter already exists; abort")
    baseline = default_routes()
    token = secrets.token_hex(24)
    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            self.end_headers()
            self.wfile.write(token.encode())
        def log_message(self, *args):
            pass
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    worker = threading.Thread(target=server.serve_forever, daemon=True)
    worker.start()
    # Xray redirects both transports to the same loopback port. Require a
    # fresh challenge response so a local UDP send alone cannot pass.
    class Echo(socketserver.BaseRequestHandler):
        def handle(self):
            data, listener = self.request
            listener.sendto(data, self.client_address)
    udp_server = socketserver.UDPServer(server.server_address, Echo)
    threading.Thread(target=udp_server.serve_forever, daemon=True).start()
    child = None
    graceful = False
    try:
        with tempfile.TemporaryDirectory(prefix="nexus-tun-") as tmp, ExitStack() as stack:
            # The only route points to a reserved benchmark address. Freedom
            # redirect is TEST ONLY: proof packets reach Xray and the local HTTP
            # fixture, never a production config or remote subscription.
            config = {
                "log":{"loglevel":"warning"},
                "inbounds":[{"tag":"test-tun","protocol":"tun","settings":{
                    "name":NAME,"desc":"NEXUS test","mtu":1500,
                    "gateway":[GATEWAY],"autoSystemRoutingTable":[PREFIX],
                    "autoOutboundsInterface":"auto"}}],
                "outbounds":[{"tag":"fixture","protocol":"freedom","settings":{
                    "redirect":f"127.0.0.1:{server.server_port}"}}],
                "routing":{"rules":[{"type":"field","inboundTag":["test-tun"],"outboundTag":"fixture"}]}
            }
            if mihomo:
                with socket.socket() as reservation:
                    reservation.bind(("127.0.0.1", 0))
                    proxy_port = reservation.getsockname()[1]
                upstream_path = Path(tmp) / "upstream.json"
                upstream_path.write_text(json.dumps({
                    "inbounds": [{"listen": "127.0.0.1", "port": proxy_port, "protocol": "socks",
                                  "settings": {"auth": "noauth", "udp": True, "ip": "127.0.0.1"}}],
                    "outbounds": config["outbounds"],
                }), encoding="utf-8")
                upstream = subprocess.Popen([str(core.with_name("xray.exe")), "run", "-config", str(upstream_path)])
                stack.callback(upstream.wait, 10)
                stack.callback(upstream.kill)
                config = {
                    "mode": "rule", "ipv6": False,
                    "tun": {"enable": True, "device": NAME, "stack": "mixed", "auto-route": True,
                            "auto-detect-interface": True, "route-address": [PREFIX],
                            "inet4-address": [GATEWAY]},
                    "proxies": [{"name": "fixture", "type": "socks5", "server": "127.0.0.1",
                                 "port": proxy_port, "udp": True}],
                    "rules": ["MATCH,fixture"],
                }
            # Apply the rules and domain detection from the actual desktop generator.
            engine_name = "mihomo" if mihomo else "xray"
            policy = json.loads((Path(os.environ["NEXUS_SPLIT_FIXTURE_DIR"]) / (engine_name + ".json")).read_text())
            direct_token = secrets.token_hex(24)
            class DirectHandler(Handler):
                def do_GET(self):
                    self.send_response(200)
                    self.end_headers()
                    self.wfile.write(direct_token.encode())
            direct = stack.enter_context(http.server.ThreadingHTTPServer(("127.0.0.1", 0), DirectHandler))
            threading.Thread(target=direct.serve_forever, daemon=True).start()
            stack.callback(direct.shutdown)
            host = "nested.fixture.ru"
            if mihomo:
                config["proxies"][0]["name"] = "Nexus tunnel"
                config.update(rules=policy["rules"], sniffer=policy["sniffer"], hosts={host: "127.0.0.1"})
            else:
                config["inbounds"][0].update(tag="nexus-tun", sniffing=policy["inbounds"][0]["sniffing"])
                config["outbounds"][0]["tag"] = "nexus-out"
                # Use the engine's static DNS mapping for the isolated direct origin.
                direct_out = policy["outbounds"][1]
                direct_out["settings"] = {"domainStrategy": "UseIPv4"}
                config["outbounds"].append(direct_out)
                config.update(routing=policy["routing"], dns={"hosts": {host: "127.0.0.1"}})
            path = Path(tmp) / "config.json"
            path.write_text(json.dumps(config), encoding="utf-8")
            args = ["-d", tmp, "-f", str(path)] if mihomo else ["run", "-config", str(path)]
            check = ["-t", *args] if mihomo else ["run", "-test", "-config", str(path)]
            subprocess.run([str(core), *check], check=True, timeout=20)
            with (Path(tmp) / "engine.log").open("wb") as log:
                child = subprocess.Popen([str(core), *args],
                    cwd=str(core.parent), stdout=log, stderr=subprocess.STDOUT,
                    creationflags=subprocess.CREATE_NEW_CONSOLE)
                try:
                    deadline = time.monotonic() + 45
                    received = False
                    while time.monotonic() < deadline:
                        if child.poll() is not None:
                            raise RuntimeError("Engine exited before fixture traffic")
                        if test_routes() == 1 and own_adapters() == 1:
                            if default_routes() != baseline:
                                raise RuntimeError("Default routes changed")
                            try:
                                conn = http.client.HTTPConnection(TARGET, 18080, timeout=2)
                                try:
                                    conn.request("GET", "/nexus-tun-fixture")
                                    response = conn.getresponse()
                                    received = response.status == 200 and response.read(256).decode() == token
                                finally:
                                    conn.close()
                            except (OSError, http.client.HTTPException):
                                pass
                            if received:
                                break
                        time.sleep(0.5)
                    if not received:
                        raise RuntimeError("TUN did not carry fixture traffic")
                    for name, expected in [(host, direct_token), ("example.com", token),
                                           ("fixture.ru.example.com", token), (TARGET, token)]:
                        conn = http.client.HTTPConnection(TARGET, direct.server_port, timeout=5)
                        try:
                            conn.request("GET", "/", headers={"Host": name})
                            reply = conn.getresponse()
                            if reply.status != 200 or reply.read(256).decode() != expected:
                                raise RuntimeError(f"Incorrect {engine_name} TUN route for {name}")
                        finally:
                            conn.close()
                    print(f"PASS: {engine_name} TUN .ru direct, other domains and IP via selected peer")
                    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as probe:
                        probe.settimeout(5)
                        probe.connect((TARGET, 18080))
                        challenge = secrets.token_bytes(32)
                        probe.send(challenge)
                        if probe.recv(256) != challenge:
                            raise RuntimeError("Unexpected UDP response through TUN")
                    print("PASS: actual Windows TUN adapter, limited route, HTTP and UDP round trips")
                finally:
                    if crash:
                        child.kill()
                        child.wait(timeout=10)
                        graceful = True  # intentional forced termination, not graceful
                    else:
                        graceful = stop_child(child)
                    child = None
    finally:
        if child is not None:
            stop_child(child)
        udp_server.shutdown()
        udp_server.server_close()
        server.shutdown()
        server.server_close()
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline and (test_routes() or own_adapters()):
            time.sleep(0.5)
        if test_routes() or own_adapters():
            raise RuntimeError("Engine left a fixture route or active adapter")
        if default_routes() != baseline:
            raise RuntimeError("Default routes not restored")
    if not graceful:
        raise RuntimeError("Graceful console signal shutdown failed")
    print("PASS: Engine forced crash cleanup, unchanged default routes" if crash else "PASS: Engine graceful shutdown, fixture route cleanup, unchanged default routes")

if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--signal-child":
        sys.exit(signal_child(int(sys.argv[2])))
    main(sys.argv[1], "--crash" in sys.argv[2:])
