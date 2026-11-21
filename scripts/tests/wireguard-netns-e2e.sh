#!/usr/bin/env bash
# Integration test on a privileged disposable Linux VM. Not a leak certification.
set -Eeuo pipefail
if [[ $(id -u) -ne 0 ]]; then echo 'ERROR: requires root privileges' >&2; exit 1; fi
for cmd in ip wg ping curl python3; do
  command -v "$cmd" >/dev/null || { echo "ERROR: missing $cmd" >&2; exit 1; }
done
root=$(mktemp -d)
ns_c="nxclient-$$"
ns_s="nxserver-$$"
veth_c="nxc-$$"
veth_s="nxs-$$"
http_pid=''
cleanup() {
  set +e
  if [[ -n "$http_pid" ]]; then kill "$http_pid" 2>/dev/null || true; wait "$http_pid" 2>/dev/null || true; fi
  ip netns delete "$ns_c" >/dev/null 2>&1 || true
  ip netns delete "$ns_s" >/dev/null 2>&1 || true
  rm -rf -- "$root"
}
trap cleanup EXIT
umask 077
ip netns add "$ns_c"
ip netns add "$ns_s"
ip link add "$veth_c" type veth peer name "$veth_s"
ip link set "$veth_c" netns "$ns_c"
ip link set "$veth_s" netns "$ns_s"
ip -n "$ns_c" link set lo up
ip -n "$ns_s" link set lo up
ip -n "$ns_c" addr add 172.31.251.1/30 dev "$veth_c"
ip -n "$ns_s" addr add 172.31.251.2/30 dev "$veth_s"
ip -n "$ns_c" link set "$veth_c" up
ip -n "$ns_s" link set "$veth_s" up
ip -n "$ns_c" link add wg0 type wireguard
ip -n "$ns_s" link add wg0 type wireguard
echo "PHASE: generate ephemeral peer keys"
wg genkey > "$root/client.key"
wg genkey > "$root/server.key"
client_pub=$(wg pubkey < "$root/client.key")
server_pub=$(wg pubkey < "$root/server.key")
echo "PHASE: set client peer key"
ip netns exec "$ns_c" sh -c 'printf "Namespace uid=%s\n" "$(id -u)"; stat -c "Key mode=%a owner=%u" "$1"; head -c 0 "$1" && echo "Key path read test OK"' sh "$root/client.key"
if ! ip netns exec "$ns_c" strace -f -e trace=openat -o "$root/wg-open.log" \
  wg set wg0 listen-port 51820 private-key /dev/stdin \
  peer "$server_pub" allowed-ips 0.0.0.0/0 endpoint 172.31.251.2:51821 < "$root/client.key"; then
  echo "DEBUG: wg open failures (paths and errno only, no secret bytes)"
  grep -E 'EACCES|EPERM' "$root/wg-open.log" | tail -12 || true
  exit 1
fi
echo "PHASE: set server peer key"
ip netns exec "$ns_s" wg set wg0 listen-port 51821 private-key /dev/stdin \
  peer "$client_pub" allowed-ips 10.200.0.2/32 < "$root/server.key"
echo "PHASE: configure tunnel interfaces"
ip -n "$ns_c" addr add 10.200.0.2/30 dev wg0
ip -n "$ns_s" addr add 10.200.0.1/30 dev wg0
ip -n "$ns_c" link set wg0 up
ip -n "$ns_s" link set wg0 up
ip -n "$ns_s" addr add 203.0.113.77/32 dev lo
ip -n "$ns_c" route add default dev wg0
ip netns exec "$ns_c" ping -q -c 3 -W 2 10.200.0.1 >/dev/null
ip netns exec "$ns_c" ping -q -c 3 -W 2 203.0.113.77 >/dev/null
printf 'NEXUS_ISOLATED_TUNNEL_OK\n' > "$root/test.txt"
ip netns exec "$ns_s" python3 -m http.server 18765 --bind 203.0.113.77 --directory "$root" > "$root/http.log" 2>&1 &
http_pid=$!
response=''
for attempt in 1 2 3 4 5; do
  response=$(ip netns exec "$ns_c" curl -sS --noproxy '*' --connect-timeout 2 --max-time 3 http://203.0.113.77:18765/test.txt 2>/dev/null) && break
  sleep 1
done
[[ "$response" == 'NEXUS_ISOLATED_TUNNEL_OK' ]] || { echo 'FAIL: HTTP did not cross WireGuard' >&2; exit 1; }
echo 'PASS: real WireGuard handshake + ICMP and HTTP data transfer inside 2 Linux namespaces'
ip netns exec "$ns_c" bash scripts/verify-wireguard.sh wg0
ip -n "$ns_c" route replace default via 172.31.251.2 dev "$veth_c"
if ip netns exec "$ns_c" bash scripts/verify-wireguard.sh wg0 > "$root/leak4.log" 2>&1; then
  echo 'FAIL: IPv4 bypass was not detected' >&2; exit 1
fi
ip -n "$ns_c" route replace default dev wg0
echo 'PASS: diagnostic rejects simulated IPv4 bypass'
ip -n "$ns_c" -6 addr add 2001:db8:251::1/64 dev "$veth_c"
ip -n "$ns_s" -6 addr add 2001:db8:251::2/64 dev "$veth_s"
ip -n "$ns_c" -6 route add default via 2001:db8:251::2 dev "$veth_c"
if ip netns exec "$ns_c" bash scripts/verify-wireguard.sh wg0 > "$root/leak6.log" 2>&1; then
  echo 'FAIL: IPv6 bypass was not detected' >&2; exit 1
fi
ip -n "$ns_c" -6 route del default
echo 'PASS: diagnostic rejects simulated IPv6 bypass'
ip -n "$ns_c" link set wg0 down
if ip netns exec "$ns_c" curl -sS --noproxy '*' --connect-timeout 2 --max-time 3 \
  http://203.0.113.77:18765/test.txt > "$root/down.log" 2>&1; then
  echo 'FAIL: HTTP succeeded after WireGuard shutdown' >&2; exit 1
fi
echo 'PASS: isolated route loses connectivity after tunnel shutdown (not a host kill switch)'
echo 'NOT TESTED: real external VPS, host DNS resolver path, live IPv6 internet, production failover, commercial VPN privacy'
