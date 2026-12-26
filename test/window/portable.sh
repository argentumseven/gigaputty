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
  for lib in libgtk-3 libwebkit2gtk-4.1 libjavascriptcoregtk-4.1; do
    grep -F "=> $folder/lib/$lib.so" libraries
  done
  env -u LD_LIBRARY_PATH setsid "$folder/gigaputty" >> window.log 2>&1 &
  pid=$!
  wid=$(timeout 30 xdotool search --sync --onlyvisible --name '^GigaPuTTY$' | head -1)
  test -n "$wid"
  xdotool windowfocus --sync "$wid"
  # Drive a real UI preference through WebKit, Go and the profile store.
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
  kill -INT "$pid"
  timeout 15 tail --pid="$pid" -f /dev/null
  wait "$pid"
  # The renderer can still be flushing its graphics cache after GTK exits.
  # Wait for the entire test session before moving or removing the profile.
  session=$pid
  pid=
  timeout 15 sh -c 'while ps -s "$1" -o stat= | grep -q "^[^Z]"; do sleep .1; done' sh "$session"
  test ! -e "$tmp/gigaputty-data"
  test ! -e "$HOME/.config/GigaPuTTY"
  test ! -e "$HOME/.local/share/gigaputty"
  test ! -e "$HOME/.cache/gigaputty"
}

start hidden
mv "$folder" "$tmp/another copy"
folder="$tmp/another copy"
start shown
echo "Portable window loaded its own libraries and kept settings after a move."
