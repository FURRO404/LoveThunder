#!/bin/sh
# Cross-build release binaries into dist/. Needs only Go (modules are vendored, no cgo).
set -eu
cd "$(dirname "$0")/.."
VERSION="${VERSION:-$(git describe --tags --always 2>/dev/null || echo dev)}"
LD="-s -w -X lovethunder/internal/app.Version=$VERSION"
mkdir -p dist
export CGO_ENABLED=0
GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "$LD" -o dist/lovethunder-linux-amd64 ./cmd/lovethunder
GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags "$LD" -o dist/lovethunder-linux-arm64 ./cmd/lovethunder
# windowsgui: no console window; it runs in the tray and you use the panel
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LD -H=windowsgui" -o dist/LoveThunder.exe ./cmd/lovethunder
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LD" -o dist/LoveThunder-console.exe ./cmd/lovethunder
ls -l dist
