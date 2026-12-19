#!/usr/bin/env bash
# Package dist/cdx-desktop.dmg: universal cdx-desktop.app (with the universal
# cdx CLI embedded in Contents/MacOS/cdx) plus an /Applications shortcut.
#
# Usage: VERSION=0.16.15 ./desktop/package-dmg.sh
set -euo pipefail

cd "$(dirname "$0")"
: "${VERSION:?用法: VERSION=0.16.15 ./desktop/package-dmg.sh}"

ARCHS="amd64 arm64" BUNDLE_CDX=1 VERSION="$VERSION" ./build-app.sh

STAGING="$PWD/dist/dmg-staging"
rm -rf "$STAGING"
mkdir -p "$STAGING"
ditto "dist/cdx-desktop.app" "$STAGING/cdx-desktop.app"
ln -s /Applications "$STAGING/Applications"

DMG="$PWD/dist/cdx-desktop.dmg"
rm -f "$DMG"
hdiutil create -volname "CDX" -srcfolder "$STAGING" -ov -format UDZO "$DMG" >/dev/null
rm -rf "$STAGING"

test -s "$DMG"
echo "built: $DMG"
