#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
# CI builds without any signing materials. Never fall back to a debug key for that output.
unsigned=false
if [[ "${1:-}" == --unsigned ]]; then
  [[ $# == 1 ]] || { echo "--unsigned 不能和开发参数一起使用" >&2; exit 1; }
  unsigned=true
  shift
fi
relay=$(go run ./Tools/release relay-flags "$@")
B="${BUILD_TOOLS:-${ANDROID_HOME:?}/build-tools/35.0.0}"
J="${ANDROID_JAR:-$ANDROID_HOME/platforms/android-35/android.jar}"
: "${ANDROID_NDK_HOME:?Set ANDROID_NDK_HOME to the installed NDK}"
out=build
cache="$PWD/build/android"
if [[ "${1:-}" == --dev ]]; then
  out=build/dev/android
  cache="$PWD/$out"
fi
mkdir -p "$cache/bin"
D=$(mktemp -d)
trap 'find "$D" -depth -delete' EXIT
mkdir -p "$D"/{classes,dex,lib/arm64-v8a}
manifest=Android/AndroidManifest.xml
keystore="$HOME/.android/debug.keystore"
jar="$cache/core-3.5.3.jar"
if [[ "${1:-}" == --dev ]]; then
  # Keep Java class names unchanged while giving the debug app its own data and provider.
  sed -e 's/package="app\.spark_sharkode\.mobile"/package="app.spark_sharkode.mobile.dev"/' \
      -e 's/android:name="\./android:name="app.spark_sharkode.mobile./g' \
      -e 's/\.mobile\.update"/.mobile.dev.update"/' \
      -e 's/android:label="spark-sharkode"/android:label="spark-sharkode Dev"/' \
      "$manifest" > "$D/AndroidManifest.xml"
  manifest="$D/AndroidManifest.xml"
  if [[ -s "$PWD/build/android/core-3.5.3.jar" ]]; then
    jar="$PWD/build/android/core-3.5.3.jar"
  fi
  if [[ -f "$cache/debug.keystore" || ! -f "$keystore" ]]; then
    keystore="$cache/debug.keystore"
    if [[ ! -f "$keystore" ]]; then
      keytool -genkeypair -keystore "$keystore" -storepass android -keypass android \
        -alias androiddebugkey -dname "CN=Android Debug,O=Android,C=US" \
        -keyalg RSA -keysize 2048 -validity 10000
    fi
  fi
fi
if [[ ! -s "$jar" ]]; then
  curl -fsSL https://repo.maven.apache.org/maven2/com/google/zxing/core/3.5.3/core-3.5.3.jar -o "$D/core.jar"
  mv "$D/core.jar" "$jar"
fi
echo "8d8064c1636fdaef7189dd9055c7d59950a8940a12f2293956446ec3c109fd82  $jar" | shasum -a256 -c -
GOBIN="$cache/bin" go install golang.org/x/mobile/cmd/{gomobile,gobind}
export PATH="$cache/bin:$PATH"
# The upstream Android interface enumerator (anet) needs access to net.zoneCache.
gomobile bind -target=android/arm64 -androidapi 28 -ldflags="-checklinkname=0 -s -w $relay" -o "$cache/session.aar" ./Session
unzip -p "$cache/session.aar" classes.jar > "$D/session.jar"
unzip -p "$cache/session.aar" jni/arm64-v8a/libgojni.so > "$D/lib/arm64-v8a/libgojni.so"
"$B/aapt2" link -I "$J" --version-code "$(go run ./Tools/release build-code)" --version-name "$(go run ./Tools/release version)" --manifest "$manifest" -o "$D/app.zip"
javac -encoding UTF-8 --release 8 -classpath "$J:$D/session.jar:$jar" -d "$D/classes" Android/src/app/spark_sharkode/mobile/*.java
jar cf "$D/classes.jar" -C "$D/classes" .
"$B/d8" --min-api 28 --lib "$J" --output "$D/dex" "$D/classes.jar" "$D/session.jar" "$jar"
(cd "$D" && zip -q app.zip lib/arm64-v8a/libgojni.so)
zip -jq "$D/app.zip" "$D"/dex/classes*.dex
"$B/zipalign" -f -P 16 4 "$D/app.zip" "$D/aligned.apk"
if [[ "$unsigned" == true ]]; then
  mv "$D/aligned.apk" "$out/spark-sharkode-unsigned.apk"
  echo "$out/spark-sharkode-unsigned.apk"
  exit 0
fi
apk="$out/spark-sharkode.apk"
"$B/apksigner" sign --ks "$keystore" --ks-pass pass:android --out "$apk" "$D/aligned.apk"
"$B/apksigner" verify "$apk"
echo "$apk"
