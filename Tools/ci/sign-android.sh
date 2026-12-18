#!/usr/bin/env bash
# Run only after the unsigned APK has been built, with the release secrets scoped to this step.
set -euo pipefail
: "${ANDROID_KEYSTORE_BASE64:?Missing ANDROID_KEYSTORE_BASE64}"
: "${ANDROID_KEYSTORE_PASSWORD:?Missing ANDROID_KEYSTORE_PASSWORD}"
: "${ANDROID_KEY_ALIAS:?Missing ANDROID_KEY_ALIAS}"
export ANDROID_KEY_PASSWORD="${ANDROID_KEY_PASSWORD:-$ANDROID_KEYSTORE_PASSWORD}"

tools="$ANDROID_HOME/build-tools/35.0.0"
unsigned=build/packages/android-arm64.unsigned.apk
signed=build/packages/android-arm64.apk
umask 077
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '%s' "$ANDROID_KEYSTORE_BASE64" | base64 -d > "$tmp/release.keystore"
unset ANDROID_KEYSTORE_BASE64
"$tools/apksigner" sign --ks "$tmp/release.keystore" --ks-key-alias "$ANDROID_KEY_ALIAS" \
  --ks-pass env:ANDROID_KEYSTORE_PASSWORD --key-pass env:ANDROID_KEY_PASSWORD \
  --v4-signing-enabled false --out "$tmp/signed.apk" "$unsigned"
unset ANDROID_KEY_PASSWORD ANDROID_KEYSTORE_PASSWORD
"$tools/apksigner" verify --verbose "$tmp/signed.apk"
"$tools/zipalign" -c -P 16 4 "$tmp/signed.apk"
mv "$tmp/signed.apk" "$signed"
