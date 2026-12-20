#!/usr/bin/env bash
# Bundle the Linux x64 services, embedded pages and installation files only.
set -euo pipefail
cd "$(dirname "$0")/../.."
mkdir -p build
stage=$(mktemp -d build/relay.XXXXXXXX)
trap 'rm -rf "$stage"' EXIT

export GOOS=linux GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -o "$stage/relay" ./Cloud
go build -trimpath -o "$stage/stun" ./Cloud/cmd/stun
cp Tools/deploy/{http.conf,https.conf,install.sh,spark-sharkode.service,spark-stun.service,spark-renew.service,spark-renew.timer} "$stage/"
(
  cd "$stage"
  if command -v sha256sum >/dev/null; then
    sha256sum ./* > SHA256SUMS
  else
    shasum -a 256 ./* > SHA256SUMS
  fi
  COPYFILE_DISABLE=1 tar --format=ustar -czf ../open-desktop-relay.tar.gz ./*
)
