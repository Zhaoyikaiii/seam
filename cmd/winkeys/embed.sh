#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
set -euo pipefail
app="$(cd "${1:?pass the path to Seam.app}" && pwd -P)"
[[ -x "$app/Contents/MacOS/Seam" && "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")" == app.seam.desktop ]]
cd "$(dirname "$0")"
export MACOSX_DEPLOYMENT_TARGET=13.0
frameworks="$app/Contents/Frameworks"
mkdir -p "$frameworks"
lib="$frameworks/libSeamWinKeys.dylib"
tmp="$(mktemp -d)"
trap 'rm -f "$tmp/WinKeysTests"; rmdir "$tmp"' EXIT
# Run the same rule tests as the standalone target. Only the library ships.
xcrun swiftc -swift-version 5 -o "$tmp/WinKeysTests" ./*.swift
"$tmp/WinKeysTests" --self-test
xcrun swiftc -swift-version 5 -O -D SEAM_EMBEDDED -parse-as-library -emit-library \
    -module-name SeamWinKeys -Xlinker -install_name -Xlinker @rpath/libSeamWinKeys.dylib \
    -o "$lib" Embedded.swift Keyboard.swift MacActions.swift Mapping.swift Panel.swift Rules.swift StageManager.swift
codesign --force --sign "${SIGN_ID:--}" "$lib"
codesign --verify --strict "$lib"
if [[ -d "$app/Contents/Helpers/WinKeys.app" ]]; then
    # A local incremental build might still contain the previous nested app.
    mv "$app/Contents/Helpers/WinKeys.app" "$(mktemp -d)/WinKeys.app"
fi
codesign --force --sign "${SIGN_ID:--}" --entitlements ../seam/entitlements.plist "$app"
codesign --verify --deep --strict "$app"
