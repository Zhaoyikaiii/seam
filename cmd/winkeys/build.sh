#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
set -euo pipefail
cd "$(dirname "$0")"
export MACOSX_DEPLOYMENT_TARGET=13.0
out="${1:-../../bin/winkeys}"
app="$out/WinKeys.app"
mkdir -p "$app/Contents/MacOS"
cp Info.plist "$app/Contents/Info.plist"
xcrun swiftc -swift-version 5 -O -o "$app/Contents/MacOS/WinKeys" ./*.swift
codesign --force --sign "${SIGN_ID:--}" "$app"
codesign --verify --strict "$app"
"$app/Contents/MacOS/WinKeys" --self-test
ditto -c -k --sequesterRsrc --keepParent "$app" "$out/WinKeys.zip"
