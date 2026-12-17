#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
relay=$(go run ./Tools/release relay-flags "$@")
out=build
flags=(-O)
identity="${SIGN_IDENTITY:--}"
if [[ "${1:-}" == --dev ]]; then
  out=build/dev/macos
  flags=(-Onone -g)
  identity=-
fi
app="$out/spark-sharkode.app"
bin="$app/Contents/MacOS"
mkdir -p "$bin" "$app/Contents/Resources"
export MACOSX_DEPLOYMENT_TARGET=14.0
go build -ldflags="$relay" -trimpath -buildmode=c-archive -o "$out/libSpark.a" ./Apple
swiftc "${flags[@]}" -parse-as-library -swift-version 5 -target "$(uname -m)-apple-macos14.0" \
  -import-objc-header "$out/libSpark.h" Shared/*.swift Mac/*.swift Phone/Controller.swift \
  "$out/libSpark.a" -framework Security -framework SystemConfiguration -framework CoreFoundation -lresolv \
  -o "$bin/spark-sharkode"
cp Mac/Info.plist "$app/Contents/"
plist="$app/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$(go run ./Tools/release version)" "$plist"
plutil -replace CFBundleVersion -string "$(go run ./Tools/release build-code)" "$plist"
if [[ "${1:-}" == --dev ]]; then
  plutil -replace CFBundleIdentifier -string app.spark-sharkode.desktop.dev "$plist"
  plutil -replace CFBundleDisplayName -string "spark-sharkode Dev" "$plist"
fi
codesign --force --sign "$identity" "$app"
echo "$app"
