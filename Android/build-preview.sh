#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${ANDROID_HOME:?Set ANDROID_HOME to your Android SDK}"
: "${ANDROID_NDK_HOME:?Set ANDROID_NDK_HOME to an installed NDK}"
dev=false
signed=true
case "${1-}" in
  --dev) dev=true; out=build/dev/android; cache="$out"; suffix=release ;;
  --unsigned) signed=false; out=build; cache=build/android; suffix=release-unsigned; shift ;;
  "") out=build; cache=build/android; suffix=release ;;
  *) echo '用法：Android/build-preview.sh [--dev | --unsigned]' >&2; exit 2;;
esac
if [[ $# -gt 1 || ( "$dev" == false && $# -ne 0 ) ]]; then
  echo '不能同时使用开发版和未签名构建参数' >&2
  exit 2
fi
relay=$(go run ./Tools/release relay-flags "$@")
mkdir -p "$cache/bin"
bash Mobile/prepare.sh
GOBIN="$PWD/$cache/bin" go install golang.org/x/mobile/cmd/{gomobile,gobind}
export PATH="$PWD/$cache/bin:$PATH"
# The upstream Android interface enumerator (anet) needs access to net.zoneCache.
gomobile bind -target=android/arm64 -androidapi 28 -ldflags="-checklinkname=0 -s -w $relay" \
  -o "$cache/session.aar" ./Session
gradle=Mobile/android
"$gradle/gradlew" -p "$gradle" :app:assembleRelease --console=plain \
  "-PsparkDev=$dev" "-PsparkSigned=$signed" "-PsparkCode=$(go run ./Tools/release build-code)" \
  "-PsparkVersion=$(go run ./Tools/release version)"
artifact="$gradle/app/build/outputs/apk/release/app-$suffix.apk"
if [[ "$signed" == true ]]; then
  apk="$out/spark-sharkode.apk"
  "$ANDROID_HOME/build-tools/37.0.0/apksigner" verify "$artifact"
else
  apk="$out/spark-sharkode-unsigned.apk"
fi
cp "$artifact" "$apk"
echo "$apk"
