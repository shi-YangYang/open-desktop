#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
bash Tools/build-mac.sh
work=$(mktemp -d)
trap 'find "$work" -depth -delete' EXIT
mkdir "$work/disk"
ditto build/open-desktop.app "$work/disk/Open Desktop.app"
ln -s /Applications "$work/disk/Applications"
hdiutil create -quiet -fs HFS+ -format UDZO -volname "Open Desktop" -srcfolder "$work/disk" "$work/client.dmg"
mv "$work/client.dmg" build/open-desktop.dmg
echo build/open-desktop.dmg
