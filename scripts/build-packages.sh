#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
command -v go >/dev/null || { echo 'Go is required'; exit 1; }
command -v zip >/dev/null || { echo 'zip is required'; exit 1; }
command -v sha256sum >/dev/null || { echo 'sha256sum is required'; exit 1; }
mkdir -p release
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
for os in windows darwin linux; do
  for arch in amd64 arm64; do
    [[ "$os" == windows && "$arch" == arm64 ]] && continue
    dest="$tmp/$os-$arch"
    mkdir -p "$dest"
    suffix=''
    [[ "$os" == windows ]] && suffix='.exe'
    echo "Building ${os}/${arch}..."
    flags='-s -w'
    [[ "$os" == windows ]] && flags="$flags -H windowsgui"
    GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags="$flags" -o "$dest/NEXUS-Connect${suffix}" .
    GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$dest/NEXUS-Shield${suffix}" ./cmd/nexus-shield
    cp packaging/RELEASE_0.5.7_RU.md "$dest/README_RU.md"
    cp packaging/THIRD_PARTY_NOTICES.txt "$dest/THIRD_PARTY_NOTICES.txt"
    case "$os" in
      windows)
        (cd "$dest" && zip -q -9 -r "$OLDPWD/release/NEXUS-Windows-x64.zip" .)
        ;;
      darwin)
        app="$tmp/macos-$arch/NEXUS Connect.app"
        mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
        mv "$dest/NEXUS-Connect" "$app/Contents/MacOS/NEXUS-Connect"
        mv "$dest/NEXUS-Shield" "$app/Contents/Resources/NEXUS-Shield"
        cp packaging/Info.plist "$app/Contents/Info.plist"
        cp packaging/RELEASE_0.5.7_RU.md "$tmp/macos-$arch/README_RU.md"
        (cd "$tmp/macos-$arch" && zip -q -y -9 -r "$OLDPWD/release/NEXUS-macOS-$arch.zip" .)
        ;;
      linux)
        cat > "$dest/START.sh" <<'SH'
#!/usr/bin/env sh
set -eu
cd "$(dirname "$0")"
exec ./NEXUS-Connect
SH
        chmod +x "$dest/START.sh"
        (cd "$dest" && tar -czf "$OLDPWD/release/NEXUS-Linux-$arch.tar.gz" .)
        ;;
    esac
  done
done
(cd scripts/windows-sandbox && zip -q -9 -r "$OLDPWD/release/NEXUS-Windows-Sandbox-Pilot.zip" Start-NexusSandbox.cmd Start-NexusSandbox.ps1 guest-mock-agent.ps1 guest-mcp-mock.ps1 README_RU.md)
(cd scripts/windows-network && zip -q -9 -r "$OLDPWD/release/NEXUS-Windows-VPN-Pilot.zip" NEXUS-VPN-Check.cmd NEXUS-VPN-Check.ps1 README_RU.md)
(cd scripts/windows-network && zip -q -9 -r "$OLDPWD/release/NEXUS-Windows-Privacy-Check.zip" NEXUS-Privacy-Check.cmd NEXUS-Privacy-Check.ps1 PRIVACY_CHECK_RU.md)
(cd scripts/windows-network && zip -q -9 -r "$OLDPWD/release/NEXUS-Windows-DNS-Observer.zip" NEXUS-DNS-Observer.cmd NEXUS-DNS-Observer.ps1 DNS_OBSERVER_RU.md)
(cd release && sha256sum NEXUS-*.zip NEXUS-*.tar.gz > SHA256SUMS)
cat release/SHA256SUMS
