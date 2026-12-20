#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
if ! cmp -s package-lock.json node_modules/.spark-lock || [[ ! -x node_modules/.bin/react-native ]]; then
  npm ci --prefer-offline --no-audit --no-fund
  cp package-lock.json node_modules/.spark-lock
fi
