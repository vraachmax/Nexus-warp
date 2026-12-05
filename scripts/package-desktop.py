"""Build the Windows desktop ZIP. Requires Go 1.23+, Python 3 and pycdlib."""
import hashlib
import io
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import urllib.request
from zipfile import ZipFile, ZIP_DEFLATED

import pycdlib

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "release"
OUT.mkdir(exist_ok=True)
CORE_TAG = "v1.19.34"
XRAY_TAG = "v26.10.31"
XRAY_ZIP_SHA = "2e04a9995a6f2ad1b28c0bb25c708ecb2695e43a1c9c7889c4b6ac2b48cf7a6a"
WEBVIEW_VERSION = "1.0.2903.40"


def download(url, target, checksum):
    urllib.request.urlretrieve(url, target)
    if hashlib.sha256(target.read_bytes()).hexdigest() != checksum:
        raise ValueError(f"Checksum mismatch for {target.name}")


def write_iso(stage, package):
    image = pycdlib.PyCdlib()
    image.new(interchange_level=3, vol_ident="NEXUS", joliet=3)
    image.add_directory("/BROWSERLIB", joliet_path="/BrowserLib")
    files = {}
    for name in ("Setup.cmd", "Setup.ps1", "Desktop.ps1", "Node.ps1", "Check.ps1",
                 "Browser.ps1", "Zones.json", "Autounattend.xml"):
        text = (ROOT / "desktop" / name).read_text(encoding="utf-8-sig").replace("\n", "\r\n")
        files["/" + name] = text.encode("utf-8-sig" if name.endswith(".ps1") else "utf-8")
    with ZipFile(package) as z:
        for name in ("lib/net462/Microsoft.Web.WebView2.Core.dll",
                     "lib/net462/Microsoft.Web.WebView2.Wpf.dll",
                     "runtimes/win-x64/native/WebView2Loader.dll", "LICENSE.txt"):
            files["/BrowserLib/" + Path(name).name] = z.read(name)
    guest_apps = Path(os.environ.get("NEXUS_GUEST_APPS_EXE", ROOT / "WorkspaceApps.exe"))
    files["/WorkspaceApps.exe"] = guest_apps.read_bytes()
    for index, (name, body) in enumerate(files.items()):
        iso_name = name.upper() if not name.startswith("/BrowserLib/") else f"/BROWSERLIB/FILE{index:03}.BIN"
        image.add_fp(io.BytesIO(body), len(body), iso_path=iso_name + ";1", joliet_path=name)
    path = stage / "NexusSetup.iso"
    image.write(str(path))
    image.close()
    image.open(str(path))
    for name, expected in files.items():
        output = io.BytesIO()
        image.get_file_from_iso_fp(output, joliet_path=name)
        if output.getvalue() != expected:
            raise ValueError(f"ISO verification failed for {name}")
    image.close()


with tempfile.TemporaryDirectory() as temp:
    work = Path(temp)
    stage = work / "bundle"
    stage.mkdir()
    xray = work / "xray.zip"
    download(f"https://github.com/XTLS/Xray-core/releases/download/{XRAY_TAG}/Xray-windows-64.zip", xray, XRAY_ZIP_SHA)
    with ZipFile(xray) as z:
        (stage / "xray.exe").write_bytes(z.read("xray.exe"))
        (stage / "wintun.dll").write_bytes(z.read("wintun.dll"))
    xray_hash = hashlib.sha256((stage / "xray.exe").read_bytes()).hexdigest()
    wintun_hash = hashlib.sha256((stage / "wintun.dll").read_bytes()).hexdigest()
    subprocess.run(["go", "build", "-trimpath", f"-ldflags=-s -w -H windowsgui -X main.xrayCoreHash={xray_hash} -X main.xrayWintunHash={wintun_hash}",
                    "-o", str(stage / "NEXUS-Connect.exe"), "."], cwd=ROOT,
                   env={**os.environ, "CGO_ENABLED":"0", "GOOS":"windows", "GOARCH":"amd64"}, check=True)
    core = work / "core.zip"
    download(f"https://github.com/MetaCubeX/mihomo/releases/download/{CORE_TAG}/mihomo-windows-amd64-compatible-{CORE_TAG}.zip",
             core, "cd6738d4648cc1a5f48049a1343b697ab510889d648f045c5c780fc1ab443a79")
    with ZipFile(core) as z:
        (stage / "mihomo.exe").write_bytes(z.read("mihomo-windows-amd64-compatible.exe"))
    sdk = work / "webview.zip"
    download(f"https://api.nuget.org/v3-flatcontainer/microsoft.web.webview2/{WEBVIEW_VERSION}/microsoft.web.webview2.{WEBVIEW_VERSION}.nupkg",
             sdk, "ef128016dd1e51c59178c827ed5b8aa3322c57afa8675d930f8109505542ad74")
    write_iso(stage, sdk)
    licenses = stage / "licenses"
    licenses.mkdir()
    with ZipFile(xray) as z:
        for name in z.namelist():
            if Path(name).name.lower() in ("license", "license.txt", "license-wintun", "readme.md", "readme.txt") and not name.endswith("/"):
                (licenses / ("xray-" + Path(name).name)).write_bytes(z.read(name))
    (licenses / "Xray-SOURCE.txt").write_text(f"Unmodified Xray-core {XRAY_TAG} (MPL-2.0). Source: https://github.com/XTLS/Xray-core/tree/{XRAY_TAG}\n", encoding="utf-8")
    if not any(p.name.lower().startswith("xray-license") for p in licenses.iterdir()):
        urllib.request.urlretrieve(f"https://raw.githubusercontent.com/XTLS/Xray-core/{XRAY_TAG}/LICENSE", licenses / "xray-LICENSE")
    src = licenses / "mihomo-source.zip"
    urllib.request.urlretrieve(f"https://codeload.github.com/MetaCubeX/mihomo/zip/refs/tags/{CORE_TAG}", src)
    with ZipFile(src) as z:
        (licenses / "mihomo-LICENSE").write_bytes(z.read("mihomo-1.19.34/LICENSE"))
    with ZipFile(sdk) as z:
        (licenses / "WebView2-LICENSE.txt").write_bytes(z.read("LICENSE.txt"))
    old = next((ROOT / "downloads").glob("*0.5.7*.zip"))
    with ZipFile(old) as z:
        (licenses / "THIRD_PARTY_NOTICES.txt").write_bytes(z.read("THIRD_PARTY_NOTICES.txt"))
    shutil.copyfile(ROOT / "desktop/README_RU.md", stage / "README_RU.md")
    with ZipFile(OUT / "NEXUS-Desktop-Windows-x64.zip", "w", ZIP_DEFLATED) as z:
        for file in sorted(stage.rglob("*")):
            if file.is_file():
                z.write(file, file.relative_to(stage))
