#!/bin/sh
# xvfb-run -a dbus-run-session -- sh test/window/portable.sh dist/*.tar.gz
set -eu
tmp=$(mktemp -d)
pid=
cleanup() {
  if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; fi
  if [ -f "$tmp/window.log" ]; then cat "$tmp/window.log"; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
export HOME="$tmp/home" XDG_RUNTIME_DIR="$tmp/run"
unset GIGAPUTTY_HOME XDG_CACHE_HOME XDG_CONFIG_HOME XDG_DATA_HOME GSETTINGS_SCHEMA_DIR
mkdir -m 700 "$HOME" "$XDG_RUNTIME_DIR"
folder="$tmp/first copy [1]"
mkdir "$folder"
tar -xzf "$1" -C "$folder" --strip-components=1
cd "$tmp"

start() {
  profile="$folder/gigaputty-data"
  test -f "$folder/lib/libfido2.so.1"
  env -u LD_LIBRARY_PATH ldd "$folder/gigaputty" > libraries
  for lib in libEGL libxkbcommon-x11 libwayland-client; do
    grep -F "=> $folder/lib/$lib.so" libraries
  done
  if grep -Eiq 'not found|webkit|javascriptcore|gtk-' libraries; then cat libraries; exit 1; fi
  test ! -e "$folder/lib/wk"
  export SHELL=/bin/bash LIBGL_ALWAYS_SOFTWARE=1
  env -u LD_LIBRARY_PATH setsid strace -D -f -qq -e trace=connect,sendto,sendmsg,sendmmsg -o "$tmp/network" "$folder/gigaputty" >> window.log 2>&1 &
  pid=$!
  wid=$(timeout 30 xdotool search --sync --onlyvisible --name '^GigaPuTTY$' | head -1)
  test -n "$wid"
  xdotool windowfocus --sync "$wid"
  # Drive a real native window and check the saved preference after moving it.
  sleep 3
  xdotool key --clearmodifiers alt+s
  python3 - "$profile/state.json" "$1" <<'PY'
import json
from pathlib import Path
import sys
import time

path = Path(sys.argv[1])
for _ in range(100):
    if path.exists() and json.loads(path.read_text()).get("window", {}).get("panels", {}).get("side") == (sys.argv[2] == "shown"):
        break
    time.sleep(.1)
else:
    raise SystemExit(f"Sidebar did not become {sys.argv[2]} in {path}")
PY
  xdotool key --clearmodifiers alt+t
  sleep 2
  xdotool type --delay 30 "echo $1 > '$tmp/marker'"
  xdotool key Return
  timeout 10 sh -c 'until grep -qx "$1" marker 2>/dev/null; do sleep .1; done' sh "$1"
  # With a shell open, the same window asks. Esc keeps it, and the shell too.
  xdotool key --clearmodifiers alt+F4
  sleep 1
  test "$(xdotool search --onlyvisible --name '^GigaPuTTY$')" = "$wid"
  xdotool key Escape
  sleep 1
  xdotool type --delay 30 "echo still $1 > '$tmp/marker'"
  xdotool key Return
  timeout 10 sh -c 'until grep -qx "still $1" marker 2>/dev/null; do sleep .1; done' sh "$1"
  xdotool type --delay 30 'exit'
  xdotool key Return
  sleep 1
  xdotool key --clearmodifiers alt+F4
  timeout 15 tail --pid="$pid" -f /dev/null
  wait "$pid"
  pid=
  if grep -E 'sa_family=AF_INET6?' network; then
    echo "Unexpected IP traffic on offline startup or while using the local shell" >&2
    exit 1
  fi
  test ! -e "$profile/webview"
  test ! -e "$tmp/gigaputty-data"
  # Nothing is left outside of the folder. The history belongs to the shell.
  left=$(find "$HOME" -type f ! -name .bash_history)
  if [ -n "$left" ]; then echo "Files in the home folder: $left" >&2; exit 1; fi
}

start hidden
mv "$folder" "$tmp/another copy"
folder="$tmp/another copy"
start shown
echo "Portable window loaded its own libraries and kept settings after a move."
