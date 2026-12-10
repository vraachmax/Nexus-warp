"""Regenerate the NSIS bitmaps with CairoSVG and Pillow from the approved WPF wordmark."""
from io import BytesIO
from pathlib import Path
import xml.etree.ElementTree as ET

import cairosvg
from PIL import Image

directory = Path(__file__).resolve().parent
xaml = ET.parse(directory.parent.parent / "native" / "MainWindow.xaml")
ns = {"w": "http://schemas.microsoft.com/winfx/2006/xaml/presentation"}
logo = next(canvas for canvas in xaml.findall(".//w:Viewbox/w:Canvas", ns)
            if canvas.get("Width") == "512" and canvas.get("Height") == "171")
wordmark = "".join(f'<path d="{path.get("Data")}" fill="{path.get("Fill")}"/>'
                   for path in logo.findall("w:Path", ns))
accent = ('<path d="M0 279 C52 269 78 212 164 169 L164 206 C90 251 69 291 0 310 Z" fill="#103744"/>'
          '<path d="M0 279 C52 269 78 212 164 169" fill="none" stroke="#12D6DA" opacity=".66"/>')

for name, width, height, graphic in [
    ("rail", 164, 314, f'{accent}<g transform="translate(9 112) scale(.284)">{wordmark}</g>'),
    ("header", 150, 57, f'<g transform="translate(8 6) scale(.262)">{wordmark}</g>'),
]:
    svg = (f'<svg xmlns="http://www.w3.org/2000/svg" width="{width * 2}" height="{height * 2}" '
           f'viewBox="0 0 {width} {height}"><rect width="{width}" height="{height}" fill="#0E1B25"/>'
           f'{graphic}</svg>')
    raster = cairosvg.svg2png(bytestring=svg.encode())
    with Image.open(BytesIO(raster)) as image:
        image.convert("RGB").save(directory / (name + ".bmp"))
