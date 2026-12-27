#!/bin/sh
# xvfb-run -a dbus-run-session -- sh test/window/portable.sh dist/*.tar.gz
set -eu
tmp=$(mktemp -d)
pid=
cleanup() {
  if [ -n "${keyring_pid:-}" ]; then kill "$keyring_pid" 2>/dev/null || true; fi
  if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; fi
  if [ -f "$tmp/window.log" ]; then cat "$tmp/window.log"; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
export HOME="$tmp/home" XDG_RUNTIME_DIR="$tmp/run"
unset GIGAPUTTY_HOME XDG_CACHE_HOME XDG_CONFIG_HOME XDG_DATA_HOME GSETTINGS_SCHEMA_DIR
mkdir -m 700 "$HOME" "$XDG_RUNTIME_DIR"
. "$(dirname "$0")/keyring.sh"
folder="$tmp/first copy [1]"
mkdir "$folder"
tar -xzf "$1" -C "$folder" --strip-components=1
cd "$tmp"

start() {
  profile="${GIGAPUTTY_HOME:-$folder/gigaputty-data}"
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
  # Select the existing no-passphrase user. Changing the sidebar must
  # produce a new sealed state record even on the second launch.
  sleep 3
  xdotool key Return
  timeout 20 sh -c 'until test -s "$1/profile.key"; do sleep .1; done' sh "$profile"
  sleep 2
  if [ -e "$profile/state.json" ]; then cp "$profile/state.json" "$tmp/before"; else : > "$tmp/before"; fi
  xdotool key --clearmodifiers alt+s
  timeout 15 sh -c 'until test -s "$1/state.json" && ! cmp -s "$1/state.json" "$2/before"; do sleep .2; done' sh "$profile" "$tmp"
  grep -aq "^GigaPuTTY sealed file " "$profile/state.json"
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
  # The shell owns its history and Secret Service owns its keyring.
  left=$(find "$HOME" -type f ! -name .bash_history ! -path "$HOME/.local/share/keyrings/*")
  if [ -n "$left" ]; then echo "Files in the home folder: $left" >&2; exit 1; fi
}

# Exercise migration, locked input and unlock in the original location.
secure="$tmp/protected"
mkdir -m 700 "$secure"
echo '{"items":[],"test":"stored-canary-90327"}' > "$secure/snippets.json"
# All kinds of characters, as a new passphrase needs.
pass=$(python3 -c 'import secrets; print("Aa1-" + secrets.token_hex(16))')
for mode in setup unlock; do
  echo "Encrypted profile $mode: waiting for the startup window."
  env -u LD_LIBRARY_PATH LIBGL_ALWAYS_SOFTWARE=1 "$folder/gigaputty" -dir "$secure" >> window.log 2>&1 &
  pid=$!
  wid=$(timeout 30 xdotool search --sync --onlyvisible --name '^GigaPuTTY$' | head -1)
  test -n "$wid"
  xdotool windowfocus --sync "$wid"
  sleep 2
  # Under Xvfb the startup window stays at its initial size until the
  # backend attaches and restores the workspace frame.
  geometry=$(xdotool getwindowgeometry --shell "$wid" | grep -E '^(WIDTH|HEIGHT)=')
  if [ "$mode" = setup ]; then
    xdotool key Return # Set up the existing profile
    sleep .7
    xdotool type --delay 25 "$pass"
    sleep .3
    xdotool key Tab
    sleep .3
  fi
  xdotool type --delay 25 "$pass"
  sleep .3
  xdotool key Return
  echo "Encrypted profile $mode: checking the protected files."
  timeout 30 sh -c 'until test -s "$1/profile.key" && ! grep -aq stored-canary-90327 "$1/snippets.json"; do sleep .2; done' sh "$secure"
  # The key and converted files already exist on the second launch.
  # Wait for the actual transition before sending workspace shortcuts.
  echo "Encrypted profile $mode: waiting for the workspace."
  timeout 30 sh -c 'while [ "$(xdotool getwindowgeometry --shell "$1" | grep -E "^(WIDTH|HEIGHT)=")" = "$2" ]; do sleep .2; done' sh "$wid" "$geometry"
  xdotool windowfocus --sync "$wid"
  # Resizing is requested before the first workspace frame installs its
  # shortcuts. Give software rendering a chance to finish that frame.
  sleep 2
  if [ "$mode" = unlock ]; then
    echo "Checking the workspace lock and resume shortcut."
    xdotool key --clearmodifiers ctrl+shift+l
    sleep 1
    cp "$secure/state.json" "$tmp/locked"
    xdotool key Escape
    xdotool key --clearmodifiers alt+s
    sleep 1
    cmp "$secure/state.json" "$tmp/locked"
    xdotool type --delay 25 "$pass"
    xdotool key Return
    sleep 3
  fi
  if [ -s "$secure/state.json" ]; then cp "$secure/state.json" "$tmp/before"; else : > "$tmp/before"; fi
  echo "Encrypted profile $mode: checking encrypted settings."
  xdotool key --clearmodifiers alt+s
  timeout 20 sh -c 'until test -s "$1/state.json" && ! cmp -s "$1/state.json" "$2/before"; do sleep .2; done' sh "$secure" "$tmp"
  grep -aq "^GigaPuTTY sealed file " "$secure/state.json"
  # The settings write completes inside the shortcut handler. Let the
  # following frame consume Alt+S's release before the next Alt chord.
  sleep 1
  echo "Encrypted profile $mode: closing the window."
  xdotool key --clearmodifiers --delay 50 alt+F4
  timeout 15 tail --pid="$pid" -f /dev/null
  wait "$pid"
  pid=
done
unset pass
echo "Encrypted profile converted and unlocked in place."
mkdir -p "$folder/gigaputty-data"
touch "$folder/gigaputty-data/.profile-unprotected"
start hidden
export GIGAPUTTY_HOME="$folder/gigaputty-data"
mkdir "$tmp/another copy"
mv "$folder/gigaputty" "$folder/lib" "$tmp/another copy/"
folder="$tmp/another copy"
start shown
echo "Portable program moved and reopened the original encrypted profile."
