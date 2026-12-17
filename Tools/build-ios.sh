#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
relay=$(go run ./Tools/release relay-flags "$@")
mkdir -p build/ios
printf 'MARKETING_VERSION = %s\nCURRENT_PROJECT_VERSION = %s\n' "$(go run ./Tools/release version)" "$(go run ./Tools/release build-code)" > build/ios/Release.xcconfig
sdk=$(xcrun --sdk iphoneos --show-sdk-path)
export CC="$(xcrun --sdk iphoneos --find clang)"
export CGO_CFLAGS="-isysroot $sdk -arch arm64 -miphoneos-version-min=17.0"
export CGO_LDFLAGS="$CGO_CFLAGS"
GOOS=ios GOARCH=arm64 CGO_ENABLED=1 go build -ldflags="$relay" -buildmode=c-archive -trimpath -o build/ios/libSpark.a ./Apple
xcodegen generate --spec project.yml
echo 'Open spark-sharkode.xcodeproj and select the signing team for a physical device.'
