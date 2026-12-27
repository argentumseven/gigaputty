# Source inside an isolated dbus-run-session with a throwaway HOME.
# Never create a test credential in the desktop user's login keyring.
test "$HOME" = "$tmp/home"
test "$XDG_RUNTIME_DIR" = "$tmp/run"
unset GNOME_KEYRING_CONTROL GNOME_KEYRING_PID
keyring_error() {
    echo "::error title=Temporary test keyring::$1" >&2
    cat "$tmp/keyring.log" >&2
    exit 1
}
printf "%s" "disposable CI session" | gnome-keyring-daemon --foreground --unlock --components=secrets >"$tmp/keyring.log" 2>&1 &
keyring_pid=$!
# Calling ReadAlias before our unlocked daemon owns the bus name can
# auto-start a second, locked daemon on desktops with D-Bus activation.
gdbus wait --session --timeout 15 org.freedesktop.secrets || keyring_error "Secret Service did not start"
kill -0 "$keyring_pid" || keyring_error "Secret Service stopped during startup"
timeout 15 sh -c '
    until gdbus call --session --dest org.freedesktop.secrets --object-path /org/freedesktop/secrets --method org.freedesktop.Secret.Service.ReadAlias default | grep -q /collection/; do
        sleep .2
    done
' || keyring_error "The disposable keyring did not become available"
