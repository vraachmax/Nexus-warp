#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
test -f release/NEXUS-Desktop-Windows-x64.zip
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/bundle"
unzip -q release/NEXUS-Desktop-Windows-x64.zip -d "$stage/bundle"
dotnet publish native/Nexus.Desktop.csproj -c Release -r win-x64 --self-contained true -p:EnableWindowsTargeting=true -o "$stage/native"
test -f "$stage/native/NEXUS-Desktop.exe"
mkdir "$stage/bundle/native"
cp -a "$stage/native/." "$stage/bundle/native/"
cp guard-build/NexusWfpGuard.exe "$stage/bundle/native/"
# Controller finds the guest ISO and Mihomo beside its executable.
mv "$stage/bundle/NEXUS-Connect.exe" "$stage/bundle/mihomo.exe" "$stage/bundle/xray.exe" "$stage/bundle/wintun.dll" "$stage/bundle/NexusSetup.iso" "$stage/bundle/native/"
cp native/README.md "$stage/bundle/README_NATIVE.md"
cp packaging/native-installer.nsi "$stage/"
mkdir "$stage/native-brand"
cp packaging/native-brand/*.bmp "$stage/native-brand/"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags '-s -w -H=windowsgui' \
  -o "$stage/NexusInstallerLaunch.exe" ./packaging/native-launch
makensis -V2 "$stage/native-installer.nsi"
cp "$stage/NEXUS-Native-Setup-x64.exe" release/
python3 - "$stage/bundle" <<'PY'
from pathlib import Path
import sys
from zipfile import ZipFile, ZIP_DEFLATED
root = Path(sys.argv[1])
with ZipFile("release/NEXUS-Native-Windows-x64.zip", "w", ZIP_DEFLATED) as z:
    for path in sorted(root.rglob("*")):
        if path.is_file():
            z.write(path, path.relative_to(root))
PY
(cd release && sha256sum NEXUS-Native-Windows-x64.zip NEXUS-Native-Setup-x64.exe > NEXUS-Native-Windows-x64.sha256)
