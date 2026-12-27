# Source inside an isolated dbus-run-session with a throwaway HOME.
# Never create a test credential in the desktop user's login keyring.
test "$HOME" = "$tmp/home"
printf "%s" "disposable CI session" | gnome-keyring-daemon --foreground --unlock --components=secrets >"$tmp/keyring.log" 2>&1 &
keyring_pid=$!
timeout 15 sh -c 'until gdbus call --session --dest org.freedesktop.secrets --object-path /org/freedesktop/secrets --method org.freedesktop.Secret.Service.ReadAlias default 2>/dev/null | grep -q /collection/; do sleep .1; done' || { cat "$tmp/keyring.log"; exit 1; }
