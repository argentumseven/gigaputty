#!/usr/bin/env bash
# Build both system packages from the same portable archive, without root.
set -euo pipefail
export LC_ALL=C
umask 022
if [[ $# != 1 || ! $1 =~ ^(.*\/)?gigaputty-([0-9]+\.[0-9]+\.[0-9]+)-linux-amd64\.tar\.gz$ || $(uname -m) != x86_64 ]]; then
    echo "Usage on x86-64 Linux: $0 dist/gigaputty-VERSION-linux-amd64.tar.gz" >&2
    exit 2
fi
version=${BASH_REMATCH[2]}
dist=$(dirname "$(realpath "$1")")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
src="$tmp/portable"
root="$tmp/payload"
mkdir -p "$src" "$root/usr/lib/gigaputty" "$root/usr/share/doc/gigaputty"
# A previously launched unpacked copy might contain user data.
tar -xzf "$1" --strip-components=1 -C "$src"
test "$("$src/gigaputty" -version)" = "$version"
install -Dm755 build/gigaputty.sh "$root/usr/bin/gigaputty"
install -Dm644 "$src/gigaputty.desktop" "$root/usr/share/applications/gigaputty.desktop"
install -Dm644 "$src/gigaputty.png" "$root/usr/share/pixmaps/gigaputty.png"
doc="$root/usr/share/doc/gigaputty"
install -m644 "$src"/{README.md,LICENSE,LICENSES.txt,sbom.cdx.json} "$doc/"
{
    echo "GigaPuTTY is licensed under the Apache License, Version 2.0."
    echo "See LICENSES.txt for third-party copyright notices and licenses."
    cat "$src/LICENSE"
} > "$doc/copyright"
mv "$src"/{gigaputty,lib} "$root/usr/lib/gigaputty/"
chmod -R a+rX,go-w "$root"
# The private library bundle includes everything except the desktop drivers
# and glibc. Derive the minimum glibc from the actual ELF symbol versions.
glibc=$(cd "$root/usr/lib/gigaputty" && readelf -V gigaputty lib/*.so.* |
    grep -oE 'GLIBC_[0-9.]+' | cut -d_ -f2 | sort -Vu | tail -1)
[[ $glibc =~ ^[0-9]+\.[0-9]+(\.[0-9]+)?$ ]]

rpm="gigaputty-$version-linux-x86_64.rpm"
deb="gigaputty-$version-linux-amd64.deb"
rpmbuild --define "_topdir $tmp" --define "_tmppath $tmp" --define "_dbpath $tmp/db" \
    --define "app_version $version" --define "min_glibc $glibc" \
    -bb build/gigaputty.spec
cp "$tmp/RPMS/x86_64/gigaputty-$version-1.x86_64.rpm" "$dist/$rpm"

size=$(du -sk "$root/usr" | cut -f1)
mkdir "$root/DEBIAN"
cat > "$root/DEBIAN/control" <<EOF
Package: gigaputty
Version: $version-1
Architecture: amd64
Section: net
Priority: optional
Maintainer: argentumseven <argentumseven@users.noreply.github.com>
Homepage: https://github.com/argentumseven/gigaputty
Installed-Size: $size
Depends: libc6 (>= $glibc)
Description: Native terminal and file transfer client
 GigaPuTTY supports SSH, Telnet and serial sessions, tiled terminals,
 configurable buttons and file transfers.
EOF
dpkg-deb --build --root-owner-group -Zxz -z5 "$root" "$dist/$deb"
cd "$dist"
for file in "$deb" "$rpm"; do
    sha256sum "$file" > "$file.sha256"
done
