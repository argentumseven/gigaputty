#!/usr/bin/env bash
# Keep stable asset names for links under /releases/latest/download/.
set -euo pipefail
[[ $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Expected a vMAJOR.MINOR.PATCH tag" >&2; exit 1; }
test -s "docs/releases/$1.md"
prefix="gigaputty-${1#v}"
mkdir release
for target in windows-amd64.zip windows-arm64.zip darwin-arm64.zip \
              linux-amd64.tar.gz linux-amd64.deb linux-x86_64.rpm; do
    (cd artifacts && sha256sum -c "$prefix-$target.sha256")
    cp "artifacts/$prefix-$target" "release/gigaputty-$target"
done
cd release
for file in GigaPuTTY.exe LICENSE LICENSES.txt; do
    unzip -p gigaputty-windows-amd64.zip "$prefix-windows-amd64/$file" > "$file"
    test -s "$file"
done
cmp ../LICENSE LICENSE
sha256sum GigaPuTTY.exe LICENSE LICENSES.txt gigaputty-* > SHA256SUMS.txt
sha256sum -c SHA256SUMS.txt
