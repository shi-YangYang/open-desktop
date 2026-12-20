#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
go run ./Tools/release macos "$@"
out=build
identity="${SIGN_IDENTITY:--}"
if [[ "${1:-}" == --dev ]]; then
  out=build/dev/macos
  identity=-
fi
app="$out/spark-sharkode.app"
mkdir -p "$app/Contents/Resources"
icon="$app/Contents/Resources/spark-sharkode.icns"
png=Shared/Web/open-desktop.png
if [[ "${1:-}" != --dev || ! -s "$icon" || "$png" -nt "$icon" || "$0" -nt "$icon" ]]; then
  icons="$out/spark-sharkode.iconset"
  mkdir -p "$icons"
  for size in 16 32 128 256 512; do
    sips -z "$size" "$size" "$png" --out "$icons/icon_${size}x${size}.png" >/dev/null
    sips -z "$((size*2))" "$((size*2))" "$png" --out "$icons/icon_${size}x${size}@2x.png" >/dev/null
  done
  iconutil -c icns "$icons" -o "$icon"
fi
cp Mac/Info.plist "$app/Contents/"
plist="$app/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$(go run ./Tools/release version)" "$plist"
plutil -replace CFBundleVersion -string "$(go run ./Tools/release build-code)" "$plist"
if [[ "${1:-}" == --dev ]]; then
  plutil -replace CFBundleIdentifier -string app.spark-sharkode.desktop.dev "$plist"
  plutil -replace CFBundleDisplayName -string "Open Desktop Dev" "$plist"
fi
codesign --force --sign "$identity" "$app"
echo "$app"
