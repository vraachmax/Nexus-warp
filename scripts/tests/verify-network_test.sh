#!/usr/bin/env bash
# Stubbed tests: do NOT make real network requests.
set -euo pipefail
script="$(cd "$(dirname "$0")/.." && pwd)/verify-wireguard.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
cat > "$tmp/bin/wg" <<'WG'
#!/usr/bin/env bash
if [[ "$1" != show ]]; then exit 2; fi
if [[ "$2" == interfaces ]]; then echo wgtest; exit 0; fi
if [[ "$2" == wgtest && "$3" == latest-handshakes ]]; then
  if [[ -n "$(printenv TEST_STALE 2>/dev/null || true)" ]]; then
    echo 'public 1'
  else
    printf 'public %s\n' "$(date +%s)"
  fi
  exit 0
fi
exit 2
WG
cat > "$tmp/bin/ip" <<'IP'
#!/usr/bin/env bash
if [[ "$1" == -4 ]]; then
  printf '1.1.1.1 dev %s src 10.77.0.2\n' "$(printenv TEST_V4 2>/dev/null || echo wgtest)"; exit 0
fi
if [[ "$1" == -6 ]]; then
  if [[ -n "$(printenv TEST_NO_V6 2>/dev/null || true)" ]]; then exit 2; fi
  printf '2606:4700:4700::1111 dev %s\n' "$(printenv TEST_V6 2>/dev/null || echo wgtest)"; exit 0
fi
exit 2
IP
cat > "$tmp/bin/curl" <<'CURL'
#!/usr/bin/env bash
[[ -z "$(printenv TEST_CURL_FAIL 2>/dev/null || true)" ]]
CURL
chmod +x "$tmp/bin/"*
export PATH="$tmp/bin:$PATH"
bash "$script" wgtest > "$tmp/normal"
grep -q 'NOT TESTED: external internet' "$tmp/normal"
TEST_NO_V6=1 bash "$script" wgtest >/dev/null
bash "$script" wgtest --active-probe >/dev/null
if TEST_STALE=1 bash "$script" wgtest >/dev/null 2>&1; then echo 'FAIL: stale handshake allowed' >&2; exit 1; fi
if TEST_V4=eth0 bash "$script" wgtest >/dev/null 2>&1; then echo 'FAIL: IPv4 bypass allowed' >&2; exit 1; fi
if TEST_V6=eth0 bash "$script" wgtest >/dev/null 2>&1; then echo 'FAIL: IPv6 bypass allowed' >&2; exit 1; fi
if TEST_CURL_FAIL=1 bash "$script" wgtest --active-probe >/dev/null 2>&1; then echo 'FAIL: failed HTTPS ignored' >&2; exit 1; fi
if bash "$script" ../bad >/dev/null 2>&1; then echo 'FAIL: unsafe interface accepted' >&2; exit 1; fi
echo 'PASS: stubbed network probe scenarios (no real network)'
