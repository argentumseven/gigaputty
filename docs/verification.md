# Verification and equipment coverage

The results below describe local development checks. A cross-compile checks
types, platform APIs and linking for the named packages. It cannot exercise
the OS, display driver, serial driver or physical cable. The maintainer reports hands-on testing with Cisco and
Juniper equipment. Model numbers, firmware, connection types and individual
results were not recorded here. The automated checks below used simulations
for those devices.

| Platform or workflow | Evidence | Still to verify |
| --- | --- | --- |
| Linux amd64 | Packaged Gio window opened before and after a move under Xvfb on Debian 13. Local Bash PTYs, loopback OpenSSH, Go tests with race detection, side-by-side window captures. Earlier checks covered GNOME Keyring 48 in an isolated D-Bus session | Other distributions, Wayland desktops, hardware graphics, USB media and desktop login integration |
| Windows | Cross-packaged x64 and ARM64 archives with the native renderer. The CI workflow checks both binaries and runs the x64 window | Hosted CI results, native ARM64 launch, Credential Manager, ConPTY, DPI and USB devices |
| macOS | Native shell tests and Apple silicon packaging are configured in CI | Building and running this GUI on a Mac, Keychain, IOKit enumeration and driver behavior on Apple hardware |
| Serial consoles | Linux pseudo-terminal with real termios RTS/CTS flag readback. Windows DCB and Darwin termios paths compiled | Physical CTS pause and resume, RTS, DTR, break, XON/XOFF, adapter removal and reattachment on each OS |
| Switches, routers and terminal servers | Simulated slow consoles, line loss, delayed or absent echo, wrapping, prompts, paging and rejection. Imported profiles and login commands use fixtures | Real IOS, Junos, VRP, other CLIs and boot loaders. Verify prompts, line editing and pacing per device |
| SSH, certificates and security keys | Loopback SSH, a changed host key on OpenSSH 10.0 with slow answers, jump hosts, several tabs and an old key in `~/.ssh/known_hosts`, test certificates, software security key, PuTTYgen 0.83 key file interoperability | Physical FIDO2 and PIV keys, external X.509 SSH daemon, PuTTY peer and privileged telnet daemon tests |
| Self-hosted CLI controls | Native terminal tests with a real PTY verified button input, partial commands and broadcast blocking. Linux llama-cli b13717 loaded a synthetic GGUF and handled file input and regeneration via the native button handlers | Real Hermes Agent, Ollama and LM Studio installations, other llama.cpp versions, audio and vision models, terminal redraw during generation and model quality |
| Automation | Terraform 1.12.2 using local built-in resources, Ansible Core 2.18.20 and 2.21.7 with two local inventory aliases, host selection and check-mode approval tests, AWX cancellation status tests, simulated runners and HTTP responses | Real controllers, provider accounts, remote filesystem permissions and cleanup after network loss |
| Kubernetes | k3s 1.37.4 in a container, through SSH to a server and with `kubectl` on this computer: shells, logs through rollouts, restarts and scaling, containers that crashed, ran out of memory or failed before the start, ports, hostile log text, the end of shells with their tab and the right-click menu on lists, events and log lines of `kubectl`. Reasons for pods that are not ready, the last change of a deployment, secrets, files of a container with 3 MB up and down, and a shell beside an image without one. Accounts with a configuration of their own, with rights in one namespace only, with `sudo` with and without a password, and behind `su`, and a cluster that does not answer. A stand-in for `kubectl` in the automated tests | Live EKS and AKS clusters, sign-in through `aws` and `kubelogin`, large clusters, Windows containers and WSL |
| Terminal menu | Real OpenSSH servers with real `ls`, `find`, `grep`, `du`, `ss`, `netstat` and `lsof` output: downloads also of names with blanks, quotes and accents, links, and tunnels to services of the server, also where the server limits them. Real Docker with `ps`, `compose ps`, `stats` and tables of an own format. A shell and the logs of a container of Docker 29 and of Podman 4.9, and nothing left in it after the tile closed or the connection broke, also with fish, tcsh and BusyBox as the shell of the account. The same as another user, in containers with Debian 9 to 13, Ubuntu 18.04, 24.04, 25.10 and 26.04, Rocky Linux 8 and 9, Oracle Linux 9, CentOS 7, Fedora, openSUSE, Arch Linux and Alpine 3.21: `su`, `su -`, `su -c`, `su` to an ordinary user and a script that becomes root, and where the system has it `sudo`, `sudo -i`, `sudo -s`, `sudo su -`, `sudo -u` and `sudo` for `docker` alone, both the classic `sudo` and the new one of Ubuntu. `doas` on Ubuntu. Prompts of bash, zsh with Oh My Zsh and the one of Kali, Starship and fish, and systems in German, French and Japanese. Sign-in of the second tile with passwords, keys, one-time codes and jump hosts. The vendor list was compared with the IEEE listing that Ubuntu ships. On Debian 9 and Ubuntu 18.04 a shell behind `su` does not follow the size of its tile | Output of nerdctl, `su` on BSD and macOS, services that listen only on IPv6, and menus on real switches and routers |
| File transfers and HTTPS | Destination confinement, symlink rejection, partial file verification, no-replace collisions, OpenSSH SCP round trip, a simulated single-channel switch, TFTP upload and download through the Files pane and loopback HTTPS with authentication, GET, PUT and certificate checks | Device-specific SCP paths, boot loader TFTP and certificate trust on actual switches |
| Scripts | First runs of Python and JavaScript templates against a simulated switch, output without a trailing newline, stderr and confirmed deletion in the native interface | Timing of production login banners and prompts, locally installed Python interpreters on Windows and macOS |
| Profile encryption | Named user sign-in, independent settings, idle sign-out, deleting a profile, wrong passphrases, vault migration, interrupted conversion, tampering, key rotation, local copy rejection, portable sign-in without a keyring, transfer and re-encryption, button and note persistence, protected sync undo, scripts, log append, playback and export | Independent security review, native Windows and macOS operation, power loss during conversion and cleanup of external copies |
| Files and storage | Temporary profiles, test credential stores, locked vault, rollback, stale writes, damaged files, sync preview, conflict and undo | OS store failures on user machines, shared drive semantics, full disk and real power loss between files |
| Scale | Synthetic 4,000-row refresh with 200 tab objects and 3,000-row inventory edits. Native layout tests cover all eight themes, small windows and fractional scaling. The older xterm tests exercise the development fixture | Interactive latency on target machines, sustained input from real equipment and hundreds of live network peers |

The command references are the [Hermes Agent registry](https://github.com/NousResearch/hermes-agent/blob/main/hermes_cli/commands.py),
[Ollama interactive commands](https://github.com/ollama/ollama/blob/main/cmd/interactive.go),
[llama.cpp CLI](https://github.com/ggml-org/llama.cpp/blob/b13717/tools/cli/cli-context.cpp)
and [LM Studio CLI guide](https://github.com/lmstudio-ai/lms/blob/main/README.md).

## Terminal and dialog checks

The native renderer tests type and erase commands at Bash, PowerShell,
cmd, IOS and Junos prompts. They check that the prompt keeps its color
while matching is pending, that ANSI attributes survive, and that a
modifier key alone leaves the selection and scroll position intact.
The dialog tests send pointer events through Gio at two display scales
and check window bounds, nested pickers, draft preservation and reduced
motion. The button bar tests check pointer movement in both directions,
wheel scrolling and keyboard selection at 100%, 125% and 200% scaling.
A separate test checks headings, disabled choices and separators.

For a visual check, type a command slowly and then hold Backspace in a
local shell. Watch the prompt, the newest character and the cursor.
Repeat on a remote connection with delayed echo. Switch **Light** and
**Dark**, then change themes and verify the native title bar on Windows.
Move and resize **New session**, open **Protocol**, and press **Esc**.
Check that the draft and position are unchanged.

## Profile security checks

Use a disposable folder and synthetic secrets. Create one user with a
passphrase and another with insecure sign-in. Give each a distinct theme,
button and idle timeout. Search the raw files for both names and the
synthetic credentials. Switch users and check that the correct settings
return. A wrong passphrase must leave the workspace closed. Let the
shorter timeout expire, watch the countdown, then sign in as the other user.

Turn on **Open this profile when GigaPuTTY starts** for the insecure user.
Restart and check that its workspace opens without a question. **Switch
user…** must show the sign-in window. Set a master passphrase for that user,
restart and check that the sign-in window is back.

In a STIG profile check that Files offers SFTP and SCP. Test that both
TFTP operations, all servers, terminal file transfers, broadcast, CSV export
and settings sync are rejected. For an older test SSH device with a trusted
host key, check that normal connection fails. Request maintenance in Quick
connect and decline the prompt before testing one-time approval. Check that
the exception is visible, file transfer is unavailable and reconnect fails
without another request. Verify that machine policy disabling obsolete
encryption also removes the option. Use disposable credentials.

Rename a local and a portable user from **Profile security**. Confirm that
the active workspace stays open and the profile folder stays in place.
Check the new local name at sign-in and the unchanged portable ID. A wrong
portable passphrase must leave the old name intact. Reopen both profiles
and verify the settings and stored credentials.

Copy a local user folder to another location. Confirm it cannot open even with the
correct passphrase. Delete the copy and confirm the original still works.
Delete one original profile. Verify deletion of hidden files and the local key
and confirm the other user and external symlink targets are unaffected.
Also create a portable user. Exit, move the user folder and open it with
a different home directory and no keyring. Verify its ID, passphrase and
settings. Export a user, import it under a new name and check the saved
credentials and managed logs. Confirm the destination cannot decrypt the
original records, the original still opens after deleting the destination,
and damaged encrypted records leave no partially imported user.
Never use a production profile as a fixture for deletion or recovery.

```sh
go test -tags novulkan -count=1 -run 'Test(RenameProfile|Portable|Profile|Instance|Reset|SeparateUsers|OriginalProfile|LocalUser|PerUser|SecurityPresets|StrictTimeout|SecureLock)' ./internal/vault ./internal/app ./internal/desktop ./internal/history
```

## Repeat the checks

Use the Go toolchain in `go.mod` and Linux packages in
[the build workflow](../.github/workflows/build.yml). Start in the project
root. Tests need a functional local PTY, OpenSSH and the software FIDO test
dependencies. They use temporary profiles.

```sh
go run ./internal/gen
git diff --exit-code -- frontend/src/api.ts
test -z "$(gofmt -l assets.go frontend/assets.go cmd internal)"
go mod verify
sh test/upstream.sh
go vet -tags novulkan ./...
GP_FIDO=1 go test -count=1 -timeout 20m -tags novulkan ./...
GP_FIDO=1 go test -race -p 2 -parallel 2 -count=1 -timeout 20m -tags novulkan ./...
go test -run '^$' -fuzz '^FuzzMigration$' -fuzztime 15s ./internal/importer
build=$(mktemp -d)
go build -tags novulkan -o "$build/gigaputty" ./cmd/gigaputty
```

The legacy development fixture has a separate compatibility suite.
It needs Node 22, Chromium, a local PTY and strace. Set `CHROME` if needed.
Only the development server embeds these assets.

```sh
(cd frontend && npm ci --no-audit --no-fund && npm ls --all &&
 npm run build -- --emptyOutDir false && npm test)
build=$(mktemp -d)
npm ci --prefix test/window --ignore-scripts --no-audit --no-fund
go build -o "$build/devserver" ./cmd/devserver
node test/window/linux.mjs "$build/devserver"
```

The native button tests use a local read loop by default.
To include the real llama.cpp check, set `GP_LLAMA_CLI` and `GP_LLAMA_GGUF`
to absolute paths for a compatible executable and a small local text model
before running `go test -tags novulkan -count=1 ./internal/desktop`. The test uses CPU inference in offline mode,
a temporary file and a one-token generation limit. It expects the b13717
English CLI messages. The development run used a tiny, single-layer model
with zero weights to test the controls.

Optional tests read absolute paths from `GP_PUTTYGEN`, `GP_TERRAFORM` and
`GP_ANSIBLE` (the ansible-playbook executable). Terraform and Ansible execute
real local commands in test directories. Use an isolated test account and
check the skip list with `go test -v`. An opt-in test that skips supplies no
evidence about that device or service.

For the system store test use a dedicated account or isolated desktop
session with a usable credential store. Run
`GP_KEYRING=1 go test -race -count=1 -run '^TestSystemStore$' ./internal/vault`.
This exercises creation, reopening, passphrase binding, and deletion
of the test entry. On Linux a private session bus and disposable profile keep
the test separate from a user's login keyring.

## Testing portable archives

Build with [the packager](../internal/pack/main.go) and keep the complete archive
together. The [Linux window check](../test/window/portable.sh) uses Xvfb,
D-Bus, strace, xauth and xdotool. From a Linux build machine run

```sh
xvfb-run -a dbus-run-session -- sh test/window/portable.sh dist/*-linux-amd64.tar.gz
```

The check unpacks into a temporary path with spaces and brackets and starts
from another working directory without `LD_LIBRARY_PATH`. It checks the
loader's EGL, keyboard and Wayland library paths, toggles the sidebar
with Alt+S, uses Alt+T to open a real shell and verifies a file written by
the shell. It relocates the program, points it back to the original
profile and verifies encrypted state writes. Both Linux tests use a private
D-Bus session with a disposable Secret Service keyring. Install
`gnome-keyring` for these tests. The home folder should contain only the
keyring and shell history in the archive test.

The [system package check](../test/window/packages.sh) compares the extracted
DEB and RPM payloads, checks the desktop launcher and icon, and starts both
launchers under Xvfb with separate per-user settings. This was exercised on
Debian 13. Testing on Fedora and RHEL desktops is still needed.

```sh
bash build/linux-packages.sh dist/*-linux-amd64.tar.gz
xvfb-run -a dbus-run-session -- bash test/window/packages.sh dist/*.deb dist/*.rpm dist/*-linux-amd64.tar.gz
```

The [Windows window test](../test/window/native.ps1) checks the processor
architecture and software inventories of both binaries. It starts the x64
program with a disposable profile, sends the sidebar and local shell
shortcuts, verifies the shell process and checks for a clean exit.
[The sampler](../test/window/measure.ps1) checks cold starts and sockets.

For a cold-start check on target hardware, disconnect networking, use a
fresh account without development packages, verify the checksum and extract
to a writable local drive. Create a local user, start a shell, change a
setting, quit and restart. Repeat with a saved workspace and scheduled
inventory. Confirm tabs wait for Connect, schedules start paused and only
the expected profile changes. Test a computer without local key storage.
Portable users should still open with their passphrase. For local users,
verify the app offers a temporary workspace and leaves stored records sealed.

## What the offline checks see

- [Native Linux](../test/window/portable.sh) traces connect and send calls
  with strace across the application and its children. The Debian 13
  archive test observed no IPv4 or IPv6 destinations during either launch,
  local shell use or shutdown.
- [The development fixture](../test/window/linux.mjs) traces the server and its descendants
  from startup with strace. It checks IPv4 and IPv6 socket addresses on
  connection and send calls, including UDP, port 53 on loopback and the
  systemd resolver socket. It separately checks page requests and WebSockets
  against the loopback origin. The test starts with an empty profile,
  reloads a saved SSH tab and scheduled inventory, opens Automation and
  waits past the first inventory timer. It checks for unsolicited connection
  and preview calls, visits settings and encrypted sync, opens private local
  shells and counts terminal output and acknowledgements by tab.
- [Windows](../test/window/measure.ps1) samples the application process tree
  and fails in quiet mode for observed non-loopback TCP connections. UDP
  bindings are counted without inferring where packets went. It leaves the
  system DNS cache alone. Short-lived connections and DNS through OS services
  can escape sampling.
- The development bridge check excludes Chromium's own background services.
  There is no equivalent macOS network trace here. These tests only cover
  the observed processes, actions and time window. Connecting a saved
  profile, enabling scheduled inventory refresh, using a remote directory
  or running a command can intentionally generate traffic.

## Hardware checklist

Use a spare device and a fully wired cable. Record OS and driver version,
adapter model, USB IDs, firmware, wiring, baud, framing and observed result.
Keep addresses, console output, passwords and hardware serial numbers out of
public logs.

1. Verify the named adapter at 9600 and 115200 8N1. Unplug and reconnect it.
   Confirm which port is selected if its device name changes.
2. Select RTS/CTS. Hold CTS inactive, send more than the adapter buffer and
   check the wire stops. Restore CTS and compare the received bytes. Check
   RTS under load and independent DTR on a safe test fixture.
3. Repeat with no flow control and with XON/XOFF. Check pause, resume and
   closure during a pause. Send break only where safe. Some devices reset
   when modem lines change.
4. Use a read-only command on each CLI. Test a wrapped line, an unexpected
   message, paging, loss of echo, cancellation and reconnect. Verify a
   stopped or queued operation cannot reach a replacement device.

The serial package currently has no public native handle accessor. The
transport checks the pinned implementation's type and numeric handle via
reflection before sharing the port, sets the native mode and reads it back.
Retest when changing the serial dependency. Unsupported layouts or refused
flags produce an error.

## CI and upstream maintenance

The `validation` job requires all seven prerequisites, including the window
test, to succeed. The Mac runs its shell and security key tests before packaging
on the same runner. A cancelled or skipped job blocks validation and appears
by name in its annotations. If GitHub cannot assign a runner, retry the
cancelled job so its dependent checks also run. Downloadable artifacts are
inputs to validation.
Require the aggregate check in branch protection to enforce it when merging.
Repository settings and hosted runner results are external to this checkout.

`sh test/upstream.sh` checks the recorded base of [xssh](../internal/xssh/FORK.md)
against `go.mod` and checks its license. CI uses `--updates` to check
newer upstream module tags and emit notices. A maintainer still needs to review diffs and advisories. The
application never runs this command.

See also the [workflow comparison](workflows.md) and [user guide](../README.md).
