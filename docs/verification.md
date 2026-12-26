# Verification and equipment coverage

The results below describe local development checks. A cross-compile checks
types, platform APIs and linking for the named packages. It cannot exercise
the OS, WebView, serial driver or physical cable. The maintainer reports hands-on testing with Cisco and
Juniper equipment. Model numbers, firmware, connection types and individual
results were not recorded here. The automated checks below used simulations
for those devices.

| Platform or workflow | Evidence | Still to verify |
| --- | --- | --- |
| Linux amd64 | Native GTK 3 and WebKitGTK 4.1 archive opened before and after a move under Xvfb on Debian 13, local Bash PTYs, loopback OpenSSH, Go tests with race detection, Chromium with the development bridge, GNOME Keyring 48 in an isolated D-Bus session | Other distributions and desktop sessions, hardware graphics, file pickers, USB media and desktop login integration |
| Windows | Cross-packaged x64 and ARM64 archives with pinned WebView2. CI checks both runtime signatures and runs the x64 UI | Windows CI results, native ARM64 launch, Windows 10 NTFS permissions, Credential Manager, ConPTY, DPI and USB devices |
| macOS | Cross-compiled amd64 and arm64 app and transport tests with cgo off. CI includes native shell and build jobs | Native WebKit, Keychain, IOKit enumeration and driver behavior on Apple hardware. Without cgo only port names are available |
| Serial consoles | Linux pseudo-terminal with real termios RTS/CTS flag readback. Windows DCB and Darwin termios paths compiled | Physical CTS pause and resume, RTS, DTR, break, XON/XOFF, adapter removal and reattachment on each OS |
| Switches, routers and terminal servers | Simulated slow consoles, line loss, delayed or absent echo, wrapping, prompts, paging and rejection. Imported profiles and login commands use fixtures | Real IOS, Junos, VRP, other CLIs and boot loaders. Verify prompts, line editing and pacing per device |
| SSH, certificates and security keys | Loopback SSH, test certificates, software security key, PuTTYgen 0.83 key file interoperability | Physical FIDO2 and PIV keys, external X.509 SSH daemon, PuTTY peer and privileged telnet daemon tests |
| Self-hosted CLI controls | Chromium, the development bridge and a real Bash PTY verified button input, partial commands and broadcast blocking. Linux llama-cli b13717 loaded a synthetic GGUF and handled file input, regeneration, clear and exit through the UI | Real Hermes Agent, Ollama and LM Studio installations, other llama.cpp versions, audio and vision models, terminal redraw during generation and model quality |
| Automation | Terraform 1.12.2 using local built-in resources, Ansible Core 2.18.20 with two local inventory aliases, simulated runners and HTTP responses | Real controllers, provider accounts, remote filesystem permissions and cleanup after network loss |
| Files and storage | Temporary profiles, test credential stores, locked vault, rollback, stale writes, damaged files, sync preview, conflict and undo | OS store failures on user machines, shared drive semantics, full disk and real power loss between files |
| Scale | Synthetic 4,000-row refresh with 200 tab objects and 3,000-row inventory edits. Mixed sizes and concurrent xterm parsers | Interactive latency on target machines, sustained input from real equipment and hundreds of live network peers |

The command references are the [Hermes Agent registry](https://github.com/NousResearch/hermes-agent/blob/main/hermes_cli/commands.py),
[Ollama interactive commands](https://github.com/ollama/ollama/blob/main/cmd/interactive.go),
[llama.cpp CLI](https://github.com/ggml-org/llama.cpp/blob/b13717/tools/cli/cli-context.cpp)
and [LM Studio CLI guide](https://github.com/lmstudio-ai/lms/blob/main/README.md).

## Repeat the checks

Use the Go and Node versions in the repository and the Linux packages in
[the build workflow](../.github/workflows/build.yml). Start in the project
root. These checks use the working tree and temporary profiles. They need
a functional local PTY, OpenSSH, a Chromium executable, strace and the
software FIDO test dependencies. Set `CHROME` if needed.

```sh
(cd frontend && npm ci --no-audit --no-fund && npm ls --all &&
 npm run build -- --emptyOutDir false && npm test)
go run ./internal/gen
git diff --exit-code -- frontend/src/api.ts
test -z "$(gofmt -l assets.go cmd internal)"
go mod verify
sh test/upstream.sh
go vet -tags webkit2_41 ./...
GP_FIDO=1 go test -count=1 -timeout 20m -tags webkit2_41 ./...
GP_FIDO=1 go test -race -p 2 -parallel 2 -count=1 -timeout 20m -tags webkit2_41 ./...
go test -run '^$' -fuzz '^FuzzMigration$' -fuzztime 15s ./internal/importer
build=$(mktemp -d)
go build -tags desktop,production,webkit2_41 -o "$build/gigaputty" ./cmd/gigaputty
npm ci --prefix test/window --ignore-scripts --no-audit --no-fund
go build -o "$build/devserver" ./cmd/devserver
node test/window/linux.mjs "$build/devserver"
```

The Linux window test uses a local read loop for CLI buttons by default.
To include the real llama.cpp check, set `GP_LLAMA_CLI` and `GP_LLAMA_GGUF`
to absolute paths for a compatible executable and a small local text model
before running the Node command. The test uses CPU inference in offline mode,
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
This exercises creation, reopening, passphrase binding, reset and deletion
of the test entry. On Linux a private session bus and disposable profile keep
the test separate from a user's login keyring.

## Testing portable archives

Build with [the packager](../internal/pack/main.go) and keep each runtime with its
executable. The [Linux window check](../test/window/portable.sh) uses Xvfb,
D-Bus, xauth and xdotool. From a Linux build machine run

```sh
xvfb-run -a dbus-run-session -- sh test/window/portable.sh dist/*-linux-amd64.tar.gz
```

The check unpacks into a temporary path with spaces and brackets and starts
from another working directory without `LD_LIBRARY_PATH`. It checks the
loader's GTK, JavaScriptCore and WebKit paths, saves a sidebar change with
Alt+S, moves the folder and verifies that the next Alt+S reverses the same
setting. It checks selected legacy home paths for writes. This does not
establish compatibility with all desktop graphics, sandbox or driver setups.

The Windows packager checks hashes, paths and the PE architecture of the
fixed runtime. The [Windows signature check](../test/window/verify-runtime.ps1)
uses Authenticode on both builds. The [Windows window test](../test/window/run.mjs)
checks that the shipped x64 program uses its own runtime and a sibling
profile with outbound firewall rules in place. Only the separate test
executable allows browser automation.

For a cold-start check on target hardware, disconnect networking, use a
fresh account without development packages, verify the checksum and extract
to a writable local drive. Start a local shell, change a setting, quit, move
the entire folder and restart. Repeat with a passphrase vault, a saved
workspace and a scheduled inventory. Confirm the vault unlocks, tabs wait
for Connect, schedules start paused and only the expected profile changes.

## What the offline checks see

- [Linux](../test/window/linux.mjs) traces the server and its descendants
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
  In a separate Debian 13 run, strace followed the native archive check and
  its children through both launches, a sidebar change and relocation.
  It observed no IPv4 or IPv6 socket creation or resolver calls in those
  steps. To repeat, insert `strace -f -qq -e trace=socket,connect,sendto,sendmsg,sendmmsg -o /path/to/trace`
  after `dbus-run-session --` in the Linux command above and inspect the trace.
  There is no equivalent macOS network trace here. These tests only cover
  the observed processes, actions and time window.
  Connecting a saved profile, enabling scheduled inventory refresh, using a
  remote directory or running a command can intentionally generate traffic.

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
test, to succeed. Earlier downloadable artifacts are inputs to validation.
Require the aggregate check in branch protection to enforce it when merging.
Repository settings and hosted runner results are external to this checkout.

`sh test/upstream.sh` compares the recorded bases of [xssh](../internal/xssh/FORK.md)
and [webview2](../internal/webview2/FORK.md) with go.mod and checks their
licenses exist. CI uses `--updates` to check newer upstream module tags and
emit notices. A maintainer still needs to review diffs and advisories. The
application never runs this command.

See also the [workflow comparison](workflows.md) and [user guide](../README.md).
