#!/usr/bin/env bash
# NEXUS P0 verifier: passive by default. Never claims full leak protection.
set -euo pipefail

usage() {
  echo 'Usage: bash scripts/verify-wireguard.sh IFACE [--active-probe]'
  echo 'Passive: checks handshake and local IPv4/IPv6 routes; no outside requests.'
  echo 'Active: explicitly contacts https://1.1.1.1/ via WG interface; Cloudflare sees exit IP.'
  echo 'DNS resolver path, IPv6 packet leaks and kill-switch remain unverified.'
}
if [[ $# -eq 1 && ( "$1" == "--help" || "$1" == "-h" ) ]]; then usage; exit 0; fi
if (( $# < 1 || $# > 2 )); then usage >&2; exit 2; fi
iface=$1
if [[ ! "$iface" =~ ^[a-zA-Z0-9_.-]{1,15}$ ]]; then
  echo 'FAIL: invalid interface name' >&2; exit 2
fi
active=false
if (( $# == 2 )); then
  if [[ "$2" != '--active-probe' ]]; then usage >&2; exit 2; fi
  active=true
fi
for cmd in wg ip date; do
  command -v "$cmd" >/dev/null || { echo "BLOCKED: missing command $cmd" >&2; exit 3; }
done
if [[ "$active" == true ]]; then
  command -v curl >/dev/null || { echo 'BLOCKED: missing curl' >&2; exit 3; }
fi
interfaces=$(wg show interfaces 2>/dev/null) || { echo 'BLOCKED: unable to inspect WG interfaces' >&2; exit 3; }
if ! grep -qx -- "$iface" <<< "$(tr ' ' '\n' <<< "$interfaces")"; then
  echo 'FAIL: tunnel interface is not active' >&2; exit 1
fi
hs=$(wg show "$iface" latest-handshakes 2>/dev/null) || { echo 'BLOCKED: unable to inspect handshakes' >&2; exit 3; }
now=$(date +%s)
recent=false
while read -r peer epoch extra; do
  if [[ -z "$extra" && "$epoch" =~ ^[0-9]+$ ]]; then
    if (( epoch > 0 && epoch <= now + 5 && now - epoch <= 180 )); then recent=true; break; fi
  fi
done <<< "$hs"
if [[ "$recent" != true ]]; then
  echo 'FAIL: no peer handshake within 180s' >&2; exit 1
fi
echo 'PASS: recent peer handshake (not proof of working internet)'

route_dev() {
  local output part prev=''
  output=$(ip "$1" route get "$2" 2>/dev/null) || return 1
  for part in $output; do
    if [[ "$prev" == dev ]]; then printf '%s' "$part"; return 0; fi
    prev=$part
  done
  return 1
}
v4=$(route_dev -4 1.1.1.1) || { echo 'FAIL: IPv4 diagnostic route unavailable' >&2; exit 1; }
if [[ "$v4" != "$iface" ]]; then echo 'FAIL: IPv4 route bypasses tunnel' >&2; exit 1; fi
echo 'PASS: diagnostic IPv4 route selects tunnel'
if v6=$(route_dev -6 2606:4700:4700::1111); then
  if [[ "$v6" != "$iface" ]]; then echo 'FAIL: IPv6 route bypasses tunnel' >&2; exit 1; fi
  echo 'PASS: diagnostic IPv6 route selects tunnel (connectivity unverified)'
else
  echo 'PASS: no IPv6 route to diagnostic address'
fi
if [[ "$active" == true ]]; then
  echo 'NOTICE: optional HTTPS probe sends VPN exit IP to Cloudflare'
  if ! curl --noproxy '*' --proxy '' --interface "if!$iface" \
    --connect-timeout 8 --max-time 15 --fail --silent --show-error \
    --output /dev/null -4 https://1.1.1.1/; then
    echo 'FAIL: HTTPS connectivity over chosen interface failed' >&2; exit 1
  fi
  echo 'PASS: external HTTPS over named interface'
else
  echo 'NOT TESTED: external internet connectivity (opt in with --active-probe)'
fi
echo 'NOT TESTED: DNS resolver path, IPv6 capture, failover and kill switch'
echo 'RESULT: smoke checks passed, privacy protection NOT certified'
