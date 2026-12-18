#!/usr/bin/env bash
# Both signers are compiled before this step with the versions embedded in the installers.
set -euo pipefail
: "${SPARK_SHARKODE_PUBLISHER_KEY:?Missing SPARK_SHARKODE_PUBLISHER_KEY}"
umask 077
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export SPARK_SHARKODE_SIGNING_KEY="$tmp/publisher.key"
printf '%s\n' "$SPARK_SHARKODE_PUBLISHER_KEY" > "$SPARK_SHARKODE_SIGNING_KEY"
unset SPARK_SHARKODE_PUBLISHER_KEY

mkdir build/signed
for file in windows-amd64.exe darwin-arm64.dmg darwin-amd64.dmg android-arm64.apk; do
  version=$VERSION
  signer="$RUNNER_TEMP/sign-desktop"
  if [[ $file == android-arm64.apk ]]; then
    version=$ANDROID_VERSION
    signer="$RUNNER_TEMP/sign-android"
  fi
  package="build/signed/spark-sharkode-$version-$file"
  cp "build/packages/$file" "$package"
  "$signer" sign -target "${file%.*}" -file "$package" -out "$package.json" -notes "$NOTES"
  jq -e --arg v "$version" '.version == $v' "$package.json" >/dev/null
done
(cd build/signed && sha256sum spark-sharkode-* > SHA256SUMS)
