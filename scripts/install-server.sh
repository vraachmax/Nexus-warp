#!/usr/bin/env bash
# Run ON YOUR OWN Ubuntu/Debian VPS as root with a locally copied server config.
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo "Usage: sudo bash install-server.sh /path/to/nexus1-server.conf eth0" >&2
  exit 2
fi
CONFIG=$1
WAN=$2
if [[ $EUID -ne 0 ]]; then echo "Run as root (sudo)." >&2; exit 1; fi
if [[ ! "$WAN" =~ ^[a-zA-Z0-9_.-]{1,15}$ ]]; then echo "Invalid WAN interface." >&2; exit 2; fi
if [[ ! -f "$CONFIG" || -L "$CONFIG" ]]; then echo "Not a regular config file." >&2; exit 2; fi
if [[ -e /etc/wireguard/wg0.conf ]]; then
  echo "Refusing to overwrite /etc/wireguard/wg0.conf. Manually migrate if needed." >&2
  exit 1
fi
if ! grep -q '^Address = 10\.77\.0\.1/24$' "$CONFIG"; then echo "Not a NEXUS server config." >&2; exit 2; fi
if grep -Eiq '^[[:space:]]*(PreUp|PostUp|PreDown|PostDown)[[:space:]]*=' "$CONFIG"; then
  echo "Unexpected shell-capable directives. Refusing to install." >&2; exit 2
fi
for cmd in wg wg-quick iptables ip sysctl systemctl awk; do
  if ! command -v "$cmd" >/dev/null; then echo "Missing required command: $cmd" >&2; exit 1; fi
done
if ! ip link show dev "$WAN" >/dev/null 2>&1; then echo "Outbound interface does not exist: $WAN" >&2; exit 2; fi

# Hooks are generated from fixed commands, not accepted from user input.
# They persist after reboot because wg-quick executes them each time it starts.
UP="iptables -A FORWARD -i %i -o $WAN -j ACCEPT; iptables -A FORWARD -i $WAN -o %i -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT; iptables -t nat -A POSTROUTING -s 10.77.0.0/24 -o $WAN -j MASQUERADE"
DOWN="iptables -D FORWARD -i %i -o $WAN -j ACCEPT; iptables -D FORWARD -i $WAN -o %i -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT; iptables -t nat -D POSTROUTING -s 10.77.0.0/24 -o $WAN -j MASQUERADE"
install -d -m 700 /etc/wireguard
TMP=$(mktemp /etc/wireguard/.nexus-wg0.XXXXXX)
trap 'rm -f "$TMP"' EXIT
chmod 600 "$TMP"
awk -v up="$UP" -v down="$DOWN" '
  /^\[Peer\]$/ && !done { print "PostUp = " up; print "PostDown = " down; print ""; done=1 }
  {print}
' "$CONFIG" > "$TMP"
if ! grep -q '^PostUp = ' "$TMP"; then echo "Invalid configuration (missing [Peer])." >&2; exit 2; fi
mv "$TMP" /etc/wireguard/wg0.conf
trap - EXIT
printf 'net.ipv4.ip_forward=1\n' >/etc/sysctl.d/99-nexus-connect-forward.conf
sysctl -w net.ipv4.ip_forward=1
systemctl enable --now wg-quick@wg0
wg show wg0
cat <<'MSG'

NEXUS WireGuard server installed.
Next: allow UDP 51820 (or your configured ListenPort) in the VPS provider firewall
and in your local firewall. Ensure IP forwarding rules are permitted.
IPv6 tunnelling is NOT configured; the sample client routes ::/0 into an
unroutable tunnel, intentionally dropping IPv6 instead of leaking it.
MSG
