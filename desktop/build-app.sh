#!/usr/bin/env bash
# Build dist/cdx-desktop.app: go build + vtool (minos 12.0) + icon +
# Info.plist + ad-hoc codesign. mygo's own `mygo build` refuses macOS < 13,
# so the bundle is assembled here.
#
# Env:
#   VERSION       App version written to Info.plist and --version (default: dev)
#   ARCHS         Space separated Go archs, e.g. "amd64 arm64" for a universal
#                 binary (default: host arch)
#   BUNDLE_CDX=1  Also build and embed the cdx CLI at Contents/MacOS/cdx with the
#                 same archs (cdx-app's findCDX prefers the binary next to it)
set -euo pipefail

cd "$(dirname "$0")"
ROOT="$(cd .. && pwd)"

VERSION="${VERSION:-dev}"
APP_NAME="cdx-desktop"
BUNDLE_ID="top.yujinping.cdx"
APP="$PWD/dist/${APP_NAME}.app"
CONTENTS="$APP/Contents"
ARCHS="${ARCHS:-$(go env GOARCH)}"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# build_universal OUT DIR [go build args + package...]
# Cross-compiles for every arch in $ARCHS, lipo-merges when there is more than
# one, then lowers LC_BUILD_VERSION minos to 12.0 (Go 1.27 stamps 13.0).
build_universal() {
  local out="$1" dir="$2"
  shift 2
  local bins=()
  local arch bin
  for arch in $ARCHS; do
    bin="$TMP/$(basename "$out")-$arch"
    (cd "$dir" && CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -o "$bin" "$@")
    bins+=("$bin")
  done
  local merged="$TMP/$(basename "$out")-merged"
  if [[ ${#bins[@]} -gt 1 ]]; then
    lipo -create "${bins[@]}" -output "$merged"
  else
    cp "${bins[0]}" "$merged"
  fi
  xcrun vtool -set-build-version macos 12.0 12.0 -replace -output "$out" "$merged"
  chmod 755 "$out"
}

# CFBundleVersion accepts 1-3 dot-separated integers; "dev" falls back to 0.0.0.
PLIST_VERSION="0.0.0"
if [[ "$VERSION" =~ ^[0-9]+(\.[0-9]+){0,2}$ ]]; then
  PLIST_VERSION="$VERSION"
fi

rm -rf "$APP" dist/AppIcon.iconset
mkdir -p "$CONTENTS/MacOS" "$CONTENTS/Resources"

build_universal "$CONTENTS/MacOS/cdx-app" "$PWD" -ldflags "-X main.version=$VERSION" .

if [[ "${BUNDLE_CDX:-0}" == "1" ]]; then
  build_universal "$CONTENTS/MacOS/cdx" "$ROOT" -trimpath ./cmd/cdx
  codesign --force --sign - "$CONTENTS/MacOS/cdx"
fi

# Icon from the macOS artwork (1024 canvas, 824 content, rounded transparent
# corners) -> iconset -> icns.
src_icon="$ROOT/public/icon-macos-1024.png"
if [[ ! -f "$src_icon" ]]; then
  echo "build-app.sh: 缺少图标源文件 $src_icon" >&2
  exit 1
fi
ICONSET="dist/AppIcon.iconset"
mkdir -p "$ICONSET"
while read -r px name; do
  sips -z "$px" "$px" "$src_icon" --out "$ICONSET/$name.png" >/dev/null
done <<'SIZES'
16 icon_16x16
32 icon_16x16@2x
32 icon_32x32
64 icon_32x32@2x
128 icon_128x128
256 icon_128x128@2x
256 icon_256x256
512 icon_256x256@2x
512 icon_512x512
1024 icon_512x512@2x
SIZES
iconutil -c icns "$ICONSET" -o "$CONTENTS/Resources/AppIcon.icns"
rm -rf "$ICONSET"

printf 'APPL????' > "$CONTENTS/PkgInfo"

cat > "$CONTENTS/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>zh_CN</string>
	<key>CFBundleExecutable</key>
	<string>cdx-app</string>
	<key>CFBundleIdentifier</key>
	<string>${BUNDLE_ID}</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>CDX</string>
	<key>CFBundleDisplayName</key>
	<string>CDX</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>${PLIST_VERSION}</string>
	<key>CFBundleVersion</key>
	<string>${PLIST_VERSION}</string>
	<key>CFBundleIconFile</key>
	<string>AppIcon</string>
	<key>LSMinimumSystemVersion</key>
	<string>12.0</string>
	<key>LSApplicationCategoryType</key>
	<string>public.app-category.developer-tools</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>NSPrincipalClass</key>
	<string>NSApplication</string>
</dict>
</plist>
PLIST

codesign --force --sign - "$APP"

# Self-checks: any failure aborts the build.
plutil -lint "$CONTENTS/Info.plist" >/dev/null
if ! xcrun vtool -show-build "$CONTENTS/MacOS/cdx-app" | grep -q "minos 12.0"; then
  echo "build-app.sh: minos 未降到 12.0" >&2
  exit 1
fi
if [[ "${BUNDLE_CDX:-0}" == "1" ]]; then
  test -x "$CONTENTS/MacOS/cdx"
  if ! xcrun vtool -show-build "$CONTENTS/MacOS/cdx" | grep -q "minos 12.0"; then
    echo "build-app.sh: cdx minos 未降到 12.0" >&2
    exit 1
  fi
fi
codesign --verify --strict "$APP"
test -x "$CONTENTS/MacOS/cdx-app"
test -s "$CONTENTS/Resources/AppIcon.icns"

echo "built: $APP (version $VERSION, plist $PLIST_VERSION, archs $ARCHS${BUNDLE_CDX:+, bundled cdx})"
