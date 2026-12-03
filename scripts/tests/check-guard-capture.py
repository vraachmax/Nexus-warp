"""Check marked outbound DNS questions in Windows Packet Monitor NIC frames."""
import ipaddress
import re
import struct
import sys
from pathlib import Path


def frames(path):
    # pktmon etl2pcap emits little-endian pcapng Enhanced Packet Blocks.
    interfaces = []
    with path.open("rb") as stream:
        while header := stream.read(8):
            kind, size = struct.unpack("<II", header)
            if size < 12 or size % 4 or size > 16 * 1024 * 1024:
                raise ValueError("invalid pcapng block length")
            body = stream.read(size - 12)
            if stream.read(4) != header[4:]:
                raise ValueError("incomplete pcapng block")
            if kind == 0x0A0D0D0A:
                if body[:4] != bytes.fromhex("4d3c2b1a"):
                    raise ValueError("unsupported pcapng byte order")
                interfaces.clear()
            elif kind == 1:
                interfaces.append(struct.unpack_from("<H", body)[0])
            elif kind == 6:
                iface, _, _, length, _ = struct.unpack_from("<IIIII", body)
                if length > len(body) - 20:
                    raise ValueError("truncated packet block")
                if interfaces[iface] == 1:
                    yield body[20:20 + length]


def verify(path, mac, source):
    seen = set()
    for frame in frames(path):
        if len(frame) < 38 or frame[6:12] != mac or frame[12:14] != b"\x08\x00":
            continue
        ip = frame[14:]
        if ip[12:16] != source or ip[0] >> 4 != 4:
            continue
        segment = ip[(ip[0] & 15) * 4:]
        if segment[2:4] != b"\x00\x35" or ip[9] not in (6, 17):
            continue
        match = re.search(rb"nx-(xray|mihomo|route-loss)-(before|after|active|stopped)-(tcp|udp)\x10[0-9a-f]{16}\x07invalid\x00", segment)
        if match:
            scenario, phase, transport = (part.decode() for part in match.groups())
            if transport != ("tcp" if ip[9] == 6 else "udp"):
                raise ValueError("test DNS transport mismatch")
            if phase in ("active", "stopped"):
                raise ValueError(f"{scenario}: outbound {transport} DNS query captured during {phase}")
            seen.add((scenario, phase, transport))
    for scenario in ("xray", "mihomo", "route-loss"):
        for transport in ("tcp", "udp"):
            for phase in ("before", "after"):
                if (scenario, phase, transport) not in seen:
                    raise ValueError(f"missing outbound control: {scenario} {phase} {transport}")
    print("PASS: physical IPv4 NIC DNS controls observed for every scenario before and after protection; zero marked protected questions")


def verify_retry(path, mac):
    source = ipaddress.IPv4Address("198.19.64.1").packed
    destination = ipaddress.IPv4Address("198.19.64.2").packed
    seen = set()
    for frame in frames(path):
        if len(frame) < 42 or frame[6:12] != mac or frame[12:14] != b"\x08\x00":
            continue
        ip = frame[14:]
        if ip[0] >> 4 != 4 or ip[9] != 17 or ip[12:20] != source + destination:
            continue
        udp = ip[(ip[0] & 15) * 4:]
        if udp[2:4] != b"\x00\x35":
            continue
        question = udp[21:]
        match = re.match(rb"nx-retry-(before|during|after)-udp\x10[0-9a-f]{16}\x07invalid\x00\x00\x01\x00\x01", question)
        if match:
            seen.add(match[1].decode())
    print(f"Isolated NIC IPv4 UDP DNS questions captured: {', '.join(sorted(seen)) or 'none'}")
    if "during" in seen:
        raise ValueError("outbound IPv4 UDP DNS question captured during retry")
    missing = {"before", "after"} - seen
    if missing:
        raise ValueError(f"missing retry DNS capture controls: {', '.join(sorted(missing))}")
    print("PASS: isolated IPv4 UDP DNS capture observed both controls and zero marked questions during guarded Xray retry")


if __name__ == "__main__":
    capture = Path(sys.argv[1])
    mac = bytes.fromhex(sys.argv[2].replace("-", ""))
    if sys.argv[3] == "--retry":
        verify_retry(capture, mac)
    else:
        verify(capture, mac, ipaddress.IPv4Address(sys.argv[3]).packed)
