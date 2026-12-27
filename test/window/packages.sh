#!/usr/bin/env bash
# Exercise both installed launchers as a normal user under Xvfb.
set -euo pipefail
tmp=$(mktemp -d)
pid=
cleanup() {
    if [ -n "${keyring_pid:-}" ]; then kill "$keyring_pid" 2>/dev/null || true; fi
    if [[ -n $pid ]]; then kill "$pid" 2>/dev/null || true; fi
    if [[ -f $tmp/window.log ]]; then cat "$tmp/window.log"; fi
    rm -rf "$tmp"
}
trap cleanup EXIT
export HOME="$tmp/home" XDG_RUNTIME_DIR="$tmp/run" LIBGL_ALWAYS_SOFTWARE=1
mkdir -m 700 "$HOME" "$XDG_RUNTIME_DIR" "$tmp/rpm" "$tmp/portable"
unset GIGAPUTTY_HOME XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME
. "$(dirname "$0")/keyring.sh"
version=$(dpkg-deb -f "$1" Version)
test "$(dpkg-deb -f "$1" Architecture)" = amd64
test "$(rpm -qp --dbpath "$tmp/db" --qf '%{VERSION}-%{RELEASE}.%{ARCH}' "$2")" = "$version.x86_64"
test "$(rpm -qp --dbpath "$tmp/db" --qf '%{LICENSE}' "$2")" = Apache-2.0
rpmkeys --dbpath "$tmp/db" --checksig --nosignature "$2"
dpkg-deb -x "$1" "$tmp/deb"
rpm2cpio "$2" | (cd "$tmp/rpm" && cpio -id --quiet --no-absolute-filenames)
tar -C "$tmp/portable" -xzf "$3" --strip-components=1
diff -r "$tmp/deb/usr" "$tmp/rpm/usr"

for type in deb rpm; do
    usr="$tmp/$type/usr"
    desktop-file-validate "$usr/share/applications/gigaputty.desktop"
    cmp "$tmp/portable/gigaputty.png" "$usr/share/pixmaps/gigaputty.png"
    cmp "$tmp/portable/gigaputty" "$usr/lib/gigaputty/gigaputty"
    cmp LICENSE "$usr/share/doc/gigaputty/LICENSE"
    cmp "$tmp/portable/LICENSES.txt" "$usr/share/doc/gigaputty/LICENSES.txt"
    diff -r "$tmp/portable/lib" "$usr/lib/gigaputty/lib"
    test "$(env -u LD_LIBRARY_PATH "$usr/bin/gigaputty" -version)" = "${version%-1}"
    if [[ $type == rpm ]]; then export XDG_CONFIG_HOME="$tmp/custom settings"; fi
    profile="${XDG_CONFIG_HOME:-$HOME/.config}/gigaputty"
    mkdir -p "$profile"
    touch "$profile/.profile-unprotected"
    env -u LD_LIBRARY_PATH "$usr/bin/gigaputty" > "$tmp/window.log" 2>&1 &
    pid=$!
    wid=$(timeout 30 xdotool search --sync --onlyvisible --name '^GigaPuTTY$' | head -1)
    xdotool windowfocus --sync "$wid"
    sleep 2
    xdotool key Return
    timeout 20 bash -c 'until test -s "$1/profile.key"; do sleep .1; done' bash "$profile"
    sleep 2
    xdotool key --clearmodifiers alt+s
    timeout 10 bash -c 'until test -s "$1/state.json"; do sleep .1; done' bash "$profile"
    grep -aq "^GigaPuTTY sealed file " "$profile/state.json"
    xdotool key --clearmodifiers alt+F4
    timeout 15 tail --pid="$pid" -f /dev/null
    wait "$pid"
    pid=
    test ! -e "$usr/lib/gigaputty/gigaputty-data"
    echo "$type opened with a per-user profile."
done
