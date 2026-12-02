"""Answer NEXUS test queries on an isolated IPv6 peer without forwarding."""

import argparse
import ipaddress
import re
import socket
import socketserver
import struct
import threading
from contextlib import ExitStack

QUESTION = re.compile(rb"([\x01-\x3f])(nx-ipv6-[a-z-]+)\x10[0-9a-f]{16}\x07invalid\0\0\x01\0\x01")


def reply(query, transport):
    if len(query) < 12 or query[2:12] != b"\x01\0\0\x01" + bytes(6):
        return None
    match = QUESTION.fullmatch(query[12:])
    if not match or match[1][0] != len(match[2]) or not match[2].endswith(b"-" + transport.encode()):
        return None
    print(match[2].decode("ascii"), flush=True)
    # NXDOMAIN with the original transaction ID and question.
    return query[:2] + b"\x81\x83" + query[4:]


class UDPHandler(socketserver.BaseRequestHandler):
    def handle(self):
        query, sock = self.request
        answer = reply(query, "udp")
        if answer:
            sock.sendto(answer, self.client_address)


class TCPHandler(socketserver.StreamRequestHandler):
    def handle(self):
        self.connection.settimeout(180)
        try:
            while len(size := self.rfile.read(2)) == 2:
                length = struct.unpack("!H", size)[0]
                if length > 512:
                    return
                answer = reply(self.rfile.read(length), "tcp")
                if not answer:
                    return
                self.wfile.write(struct.pack("!H", len(answer)) + answer)
        except (ConnectionError, TimeoutError):
            return


class UDPServer(socketserver.ThreadingUDPServer):
    address_family = socket.AF_INET6
    daemon_threads = True


class TCPServer(socketserver.ThreadingTCPServer):
    address_family = socket.AF_INET6
    daemon_threads = True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("address", type=ipaddress.IPv6Address)
    args = parser.parse_args()
    if args.address not in ipaddress.IPv6Network("fd00::/8"):
        parser.error("bind to a ULA on an isolated test network")
    endpoint = (str(args.address), 53)
    with ExitStack() as stack:
        udp = stack.enter_context(UDPServer(endpoint, UDPHandler))
        tcp = stack.enter_context(TCPServer(endpoint, TCPHandler))
        thread = threading.Thread(target=udp.serve_forever)
        thread.start()
        try:
            print(f"Fixture listening on [{args.address}]:53 (TCP and UDP)", flush=True)
            tcp.serve_forever()
        except KeyboardInterrupt:
            pass
        finally:
            udp.shutdown()
            thread.join()


if __name__ == "__main__":
    main()
