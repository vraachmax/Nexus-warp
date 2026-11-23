#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
python3 scripts/package-desktop.py
staging=$(mktemp -d)
trap 'rm -rf "$staging"' EXIT
unzip -q release/NEXUS-Desktop-Windows-x64.zip -d "$staging/bundle"
cp packaging/desktop-installer.nsi "$staging/"
makensis -V2 "$staging/desktop-installer.nsi"
cp "$staging/NEXUS-Desktop-Setup-x64.exe" release/
