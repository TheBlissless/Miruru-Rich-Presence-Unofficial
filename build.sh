#!/usr/bin/env bash
# Builds dist/MiruroRPC-Portable.exe and dist/MiruroRPC-Setup.exe (Windows x64).
# Works on Linux, macOS and Windows (cross-compiles; needs Go 1.24+ only).
set -euo pipefail
cd "$(dirname "$0")"

# VERSION is stamped into both exes; it must match the GitHub release tag
# (without the "v"), otherwise the app's updater will offer it as a new one.
# UPDATE_REPO is the "owner/name" of the GitHub repo whose Releases are the
# update feed. It MUST point at the repo that publishes these exes — a fork
# must not update itself with the upstream's releases. Empty disables the
# updater ("Check for updates…" explains how to enable it).
VERSION="1.2.5"
UPDATE_REPO="TheBlissless/Miruru-Rich-Presence-Unofficial"

# The extension manifest's version must equal VERSION: the app's updater
# compares the release tag with the extension's manifest version, and Chrome
# only applies a strictly newer one.
MANIFEST_VERSION="$(sed -n 's/.*"version": *"\([0-9][0-9.]*\)".*/\1/p' miruro-rpc-extension/manifest.json | head -1)"
if [ "$MANIFEST_VERSION" != "$VERSION" ]; then
  echo "ERROR: miruro-rpc-extension/manifest.json is version ${MANIFEST_VERSION:-not found}, but VERSION is $VERSION." >&2
  echo "       Bump them together — the updater compares the release tag with the manifest version." >&2
  exit 1
fi

LDFLAGS="-s -w -H windowsgui -X main.appVersion=$VERSION -X main.setupVersion=$VERSION"
if [ -n "$UPDATE_REPO" ]; then
  LDFLAGS="$LDFLAGS -X main.updateRepo=$UPDATE_REPO"
fi

(
  cd app

  # Embed the icon + manifest resources into the exe resources (.syso).
  go run github.com/akavel/rsrc@latest \
    -ico cmd/mirurorpc/icon.ico -manifest cmd/mirurorpc/app.manifest -arch amd64 \
    -o cmd/mirurorpc/rsrc_windows_amd64.syso
  go run github.com/akavel/rsrc@latest \
    -ico cmd/setup/icon.ico -manifest cmd/setup/setup.manifest -arch amd64 \
    -o cmd/setup/rsrc_windows_amd64.syso

  mkdir -p ../dist

  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
    -ldflags "$LDFLAGS" \
    -o ../dist/MiruroRPC-Portable.exe ./cmd/mirurorpc

  # The setup embeds the app exe.
  cp ../dist/MiruroRPC-Portable.exe cmd/setup/MiruroRPC.exe
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
    -ldflags "$LDFLAGS" \
    -o ../dist/MiruroRPC-Setup.exe ./cmd/setup
  rm -f cmd/setup/MiruroRPC.exe
)

echo
ls -la dist
