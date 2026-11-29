"""Disposable Windows CI only. No internet, no production filter installation."""
import socket
import subprocess
import sys
import time
from pathlib import Path

PORT = 51993

def status(exe, expected):
    result = subprocess.run([str(exe), "status"], capture_output=True, text=True, timeout=20)
    if result.returncode != (0 if expected == 2 else 3) or result.stdout.strip() != str(expected):
        raise RuntimeError("Unexpected WFP status: " + str(result.returncode))

def can_connect(family, address, port):
    with socket.socket(family, socket.SOCK_STREAM) as conn:
        conn.settimeout(2)
        try:
            conn.connect((address, port))
            return True
        except OSError:
            return False

def main(exe):
    exe = Path(exe).resolve(strict=True)
    status(exe, 0)
    listeners = []
    proc = None
    # Separate control port proves that the fixture did not disable all loopback.
    try:
        for family, address in [(socket.AF_INET, "127.0.0.1"), (socket.AF_INET6, "::1")]:
            for port in [PORT, 0]:
                s = socket.socket(family, socket.SOCK_STREAM)
                if family == socket.AF_INET6:
                    s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
                s.bind((address, port))
                s.listen(16)
                listeners.append((s, family, address, s.getsockname()[1], port == PORT))
        for _, family, address, port, _ in listeners:
            assert can_connect(family, address, port), "baseline TCP unavailable"
        proc = subprocess.Popen([str(exe), "arm-hold"], stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, text=True)
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline:
            if proc.poll() is not None:
                raise RuntimeError("WFP arm failed")
            check = subprocess.run([str(exe), "status"], capture_output=True, timeout=10)
            if check.returncode == 0:
                break
            time.sleep(.25)
        else:
            raise RuntimeError("WFP arm timeout")
        status(exe, 2)
        for _, family, address, port, blocked in listeners:
            assert can_connect(family, address, port) != blocked, "WFP policy mismatch"
        proc.kill()
        proc.wait(timeout=10)
        proc = None
        status(exe, 2)
        for _, family, address, port, blocked in listeners:
            assert can_connect(family, address, port) != blocked, "Policy did not survive crash"
        print("PASS: WFP IPv4/IPv6 TCP block survived forced owner-process termination")
    finally:
        if proc is not None and proc.poll() is None:
            proc.kill()
            proc.wait(timeout=10)
        subprocess.run([str(exe), "clear"], check=True, timeout=20)
        status(exe, 0)
        for _, family, address, port, _ in listeners:
            assert can_connect(family, address, port), "Connectivity not restored"
        for s, *_ in listeners:
            s.close()
    print("PASS: transactional removal of NEXUS fixture filters restored connectivity")

if __name__ == "__main__":
    main(sys.argv[1])
