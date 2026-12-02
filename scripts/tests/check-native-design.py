#!/usr/bin/env python3
"""Prevent accidental visual shell changes during engine work."""
import hashlib
import json
from pathlib import Path

root = Path(__file__).resolve().parents[2]
lock = json.loads((root / "docs/native-design-lock.json").read_text(encoding="utf-8"))
for relative, expected in lock["locked_xaml_git_blobs"].items():
    data = (root / relative).read_bytes().replace(b"\r\n", b"\n")
    actual = hashlib.sha1(f"blob {len(data)}\0".encode() + data).hexdigest()
    if actual != expected:
        raise SystemExit(f"Unapproved design change: {relative}. Update only after owner approval and reference review.")
print("PASS: frozen native visual shell")
