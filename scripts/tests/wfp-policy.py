"""Verify exact process + endpoint exception against a scoped WFP deny policy.
Disposable Windows CI; fixture never installs the unscoped production policy.
"""
import socket
import subprocess
import sys
import time
from pathlib import Path

PORTS=(51994,51995)

def run(exe,*args):
    return subprocess.run([str(exe),*args],capture_output=True,timeout=12)

def status(exe,n):
    r=run(exe,"status")
    if r.returncode != (0 if n==6 else 3) or r.stdout.strip()!=str(n).encode():
        raise RuntimeError(f"Unexpected filter status {r.returncode}: {r.stderr!r}")

def connect(family,address,port):
    with socket.socket(family,socket.SOCK_STREAM) as s:
        s.settimeout(2)
        try:
            s.connect((address,port))
            return True
        except OSError:
            return False

def verify(exe,listeners,armed):
    for _,family,address,port in listeners:
        af="4" if family==socket.AF_INET else "6"
        if port in PORTS:
            mode="allow" if port==PORTS[0] else "deny"
            result=run(exe,"connect",af,mode)
            expected=not armed or mode=="allow"
            if result.returncode!=(0 if expected else 3):
                raise RuntimeError(f"Approved app {af}/{mode}: unexpected {result.returncode}")
        # The Python process is deliberately NOT the permitted app.
        expected=not armed or port not in PORTS
        if connect(family,address,port)!=expected:
            raise RuntimeError(f"Unapproved app {af}/{port}: policy mismatch")

def main(exe):
    exe=Path(exe).resolve(strict=True)
    status(exe,0)
    listeners=[]
    owner=None
    armed=False
    try:
        for family,address in [(socket.AF_INET,"127.0.0.1"),(socket.AF_INET6,"::1")]:
            for port in (*PORTS,0):
                s=socket.socket(family,socket.SOCK_STREAM)
                if family==socket.AF_INET6:
                    s.setsockopt(socket.IPPROTO_IPV6,socket.IPV6_V6ONLY,1)
                s.bind((address,port))
                s.listen(64)
                listeners.append((s,family,address,s.getsockname()[1]))
        verify(exe,listeners,False)
        owner=subprocess.Popen([str(exe),"arm-hold"],stdout=subprocess.PIPE,stderr=subprocess.PIPE)
        armed=True
        deadline=time.monotonic()+30
        while time.monotonic()<deadline:
            if owner.poll() is not None:
                raise RuntimeError(f"WFP owner exited: {owner.communicate()[1]!r}")
            if run(exe,"status").returncode==0:
                break
            time.sleep(.25)
        else:
            raise RuntimeError("WFP arming timeout")
        status(exe,6)
        verify(exe,listeners,True)
        owner.kill()
        owner.wait(timeout=10)
        owner=None
        status(exe,6)
        verify(exe,listeners,True)
        print("PASS: IPv4/IPv6 exact executable + endpoint permit; wrong app and wrong port blocked after owner crash")
    finally:
        if owner is not None and owner.poll() is None:
            owner.kill()
            owner.wait(timeout=10)
        if armed:
            result=run(exe,"clear")
            if result.returncode!=0:
                raise RuntimeError(f"Scoped filter cleanup failed: {result.stderr!r}")
            status(exe,0)
            verify(exe,listeners,False)
        for s,*_ in listeners:
            s.close()
    print("PASS: exact WFP objects removed; all fixture connections restored")

if __name__=="__main__":
    main(sys.argv[1])
