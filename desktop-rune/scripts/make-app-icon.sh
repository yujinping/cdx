#!/usr/bin/env bash
# Regenerate the macOS app icon (ICNS) from the standard Apple-style 1024px source.
# Source: public/icon-macos-1024.png (1024 canvas, 824 content, rounded corners, transparent).
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/.." && pwd)"
src="$root/../public/icon-macos-1024.png"
out_dir="$root/crates/cdx-ui/assets"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

if [ ! -f "$src" ]; then
  echo "icon source not found: $src" >&2
  exit 1
fi

iconset="$work/AppIcon.iconset"
mkdir -p "$iconset" "$out_dir"

for size in 16 32 128 256 512; do
  sips -z "$size" "$size" "$src" --out "$iconset/icon_${size}x${size}.png" >/dev/null
  sips -z "$((size * 2))" "$((size * 2))" "$src" --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
done

iconutil -c icns "$iconset" -o "$out_dir/AppIcon.icns"
echo "wrote $out_dir/AppIcon.icns"
