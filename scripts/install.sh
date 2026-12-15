#!/bin/sh
set -eu

REPO="Zhaoyikaiii/deskflow-go"
APP_NAME="Deskflow Go.app"
BIN_NAME="Deskflow Go"
INSTALL_DIR="/Applications"
VERSION="${DESKFLOW_VERSION:-}"

if [ "$(uname -s)" != "Darwin" ]; then
  echo "Error: scripts/install.sh is for macOS only." >&2
  exit 1
fi

if [ "$(uname -m)" != "arm64" ]; then
  echo "Warning: Deskflow Go releases currently target Apple Silicon (arm64). Rosetta 2 may be required." >&2
fi

if [ -z "$VERSION" ]; then
  LATEST_URL="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest")"
  TAG="${LATEST_URL##*/}"
  case "$TAG" in
    v*) ;;
    *)
      echo "Error: failed to resolve latest release tag from GitHub (got: ${LATEST_URL})." >&2
      exit 1
      ;;
  esac
  VERSION="${TAG#v}"
else
  TAG="v${VERSION#v}"
  VERSION="${VERSION#v}"
fi

ASSET="DeskflowGo-${VERSION}-macOS-arm64.zip"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading Deskflow Go ${VERSION} (${ASSET})..."
curl -fL --progress-bar "${BASE_URL}/${ASSET}" -o "${TMP_DIR}/${ASSET}"
curl -fsSL "${BASE_URL}/SHA256SUMS.txt" -o "${TMP_DIR}/SHA256SUMS.txt"

EXPECTED="$(grep "  ${ASSET}\$" "${TMP_DIR}/SHA256SUMS.txt" | awk '{print $1}')"
if [ -n "$EXPECTED" ]; then
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ASSET}" | awk '{print $1}')"
  if [ "$EXPECTED" != "$ACTUAL" ]; then
    echo "Error: SHA-256 checksum mismatch for ${ASSET}." >&2
    exit 1
  fi
  echo "Verified SHA-256 checksum."
fi

ditto -x -k "${TMP_DIR}/${ASSET}" "${TMP_DIR}/extract"

# Close any running instance before replacing the bundle.
pkill -f "${INSTALL_DIR}/${APP_NAME}/Contents/MacOS/${BIN_NAME}" 2>/dev/null || true
sleep 0.3

rm -rf "${INSTALL_DIR}/${APP_NAME}"
mv "${TMP_DIR}/extract/${APP_NAME}" "${INSTALL_DIR}/${APP_NAME}"
xattr -dr com.apple.quarantine "${INSTALL_DIR}/${APP_NAME}" 2>/dev/null || true

# Verify code signature; apply ad-hoc signature if unsigned.
if ! codesign --verify --deep --strict "${INSTALL_DIR}/${APP_NAME}" 2>/dev/null; then
  codesign --force --deep --sign - "${INSTALL_DIR}/${APP_NAME}" 2>/dev/null || true
fi

echo "Installed Deskflow Go ${VERSION} to ${INSTALL_DIR}/${APP_NAME}"
open "${INSTALL_DIR}/${APP_NAME}"
