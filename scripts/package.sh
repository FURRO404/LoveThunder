#!/bin/sh
# Pack the Linux binaries from dist/ (scripts/build.sh) into tarballs with checksums.
set -eu
cd "$(dirname "$0")/.."
VERSION="$(sh scripts/version.sh)"
for arch in amd64 arm64; do
	name="lovethunder-$VERSION-linux-$arch"
	tmp="dist/$name"
	rm -rf "$tmp" && mkdir -p "$tmp"
	install -m755 "dist/lovethunder-linux-$arch" "$tmp/lovethunder"
	cp README.md LICENSE packaging/linux/io.github.lovethunder.LoveThunder.desktop \
		packaging/linux/io.github.lovethunder.LoveThunder.svg "$tmp/"
	tar -C dist -czf "dist/$name.tar.gz" "$name"
	rm -rf "$tmp"
done
(cd dist && sha256sum lovethunder-*.tar.gz > SHA256SUMS-linux && cat SHA256SUMS-linux)
