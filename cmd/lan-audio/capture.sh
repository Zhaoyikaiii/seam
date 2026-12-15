#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
set -eu
cd "$(dirname "$0")"
d=$(mktemp -d "${TMPDIR:-/tmp}/seam-stream.XXXXXX")
trap 'rm -f "$d/pcm"; rmdir "$d"' EXIT
mkfifo -m 600 "$d/pcm"
open -n "$PWD/SeamAudio.app" --args "$d/pcm" "$1"
cat "$d/pcm"
