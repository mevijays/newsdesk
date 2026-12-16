#!/bin/sh
# Redraws the app icons from packaging/icons/*.svg. Needs rsvg-convert (librsvg)
# and Python with Pillow. The results are committed, so releases do not need these.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

mkdir "$work/NewsDesk.iconset"
for z in 16 32 128 256 512; do
	rsvg-convert -w $z -h $z "$root/packaging/icons/icon-mac.svg" -o "$work/NewsDesk.iconset/icon_${z}x${z}.png"
	rsvg-convert -w $((z * 2)) -h $((z * 2)) "$root/packaging/icons/icon-mac.svg" -o "$work/NewsDesk.iconset/icon_${z}x${z}@2x.png"
done
iconutil -c icns "$work/NewsDesk.iconset" -o "$root/packaging/macos/NewsDesk.icns"

for z in 16 24 32 48 64 128 256; do
	rsvg-convert -w $z -h $z "$root/packaging/icons/icon-windows.svg" -o "$work/w$z.png"
done
python3 -I - "$work" "$root/packaging/windows/NewsDesk.ico" <<'P'
import sys
from PIL import Image
work, out = sys.argv[1], sys.argv[2]
sizes = (16, 24, 32, 48, 64, 128)
Image.open(f"{work}/w256.png").save(out, sizes=[(z, z) for z in sizes + (256,)],
    append_images=[Image.open(f"{work}/w{z}.png") for z in sizes])
P
