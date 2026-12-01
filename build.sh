#!/usr/bin/env bash
# Builds dist/MiruroRPC-Portable.exe and dist/MiruroRPC-Setup.exe (Windows x64).
# Works on Linux, macOS and Windows (cross-compiles; needs Go 1.24+ only).
set -euo pipefail
cd "$(dirname "$0")"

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
    -ldflags "-s -w -H windowsgui" \
    -o ../dist/MiruroRPC-Portable.exe ./cmd/mirurorpc

  # The setup embeds the app exe.
  cp ../dist/MiruroRPC-Portable.exe cmd/setup/MiruroRPC.exe
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
    -ldflags "-s -w -H windowsgui" \
    -o ../dist/MiruroRPC-Setup.exe ./cmd/setup
  rm -f cmd/setup/MiruroRPC.exe
)

echo
ls -la dist
