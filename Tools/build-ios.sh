#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
relay=$(go run ./Tools/release relay-flags "$@")
sdk=$(xcrun --sdk iphoneos --show-sdk-path)
command -v pod >/dev/null || { echo "请先安装 CocoaPods" >&2; exit 1; }
bash Mobile/prepare.sh
mkdir -p build/ios/assets
printf 'MARKETING_VERSION = %s\nCURRENT_PROJECT_VERSION = %s\n' "$(go run ./Tools/release version)" "$(go run ./Tools/release build-code)" > build/ios/Release.xcconfig
npm --prefix Mobile run bundle:ios
(
  export CC="$(xcrun --sdk iphoneos --find clang)"
  export CGO_CFLAGS="-isysroot $sdk -arch arm64 -miphoneos-version-min=17.0"
  export CGO_LDFLAGS="$CGO_CFLAGS"
  GOOS=ios GOARCH=arm64 CGO_ENABLED=1 go build -ldflags="$relay" -buildmode=c-archive -trimpath -o build/ios/libSpark.a ./Apple
)
xcodegen generate --spec Mobile/ios/project.yml
(cd Mobile/ios && pod install)
echo 'Open Mobile/ios/spark-sharkode.xcworkspace to select a signing team and device.'
