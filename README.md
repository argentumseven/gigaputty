# GigaPuTTY

A terminal for people who look after networks, Linux and Windows: SSH, telnet,
serial and more in tiles, output colored by rules, and buttons that do work.

GigaPuTTY is a separate project. It is not affiliated with PuTTY or its
developers, and not endorsed by them.

## Offline use

Fonts, themes, rules and help ship with the app. GigaPuTTY has no telemetry or
automatic update client. A fresh profile can run a local shell without an
Internet connection. Saved tabs can reconnect at startup when restoration is
enabled. A configured inventory with a positive refresh interval can poll while
the app is idle. Disable its schedule to refresh manually. Hiding its button
leaves the schedule in effect.

Scripts, local programs, system services, shared folders and the WebView2
Runtime have their own network behavior. Windows can update the runtime.
The [verification matrix](docs/verification.md) describes the traffic tests
and their limits.

## Working in a terminal

- Press **Alt+Q** to focus quick connect. Enter `ops@switch:2222` or
  `ssh://ops@[2001:db8::1]:22`. Use the arrows and Enter to open a result.
  Enter passwords only at a credential prompt.
- **Alt+X** searches the palette for commands, button bars, sessions, snippets and
  workspaces. **Alt+A** opens another connection. A duplicate of a private
  tab stays private and may ask for credentials again.
- Under **Settings → Layout and tools**, choose Network equipment, Server
  administration or All tools. Hiding automation and servers changes the
  interface. Stop running services before hiding their controls.
- Check the destination and production indicator before sending. A peer
  address is shown when the transport reports one. For the full details in
  a narrow tile, select the address or use **Alt+X → Connection details**.
  Through a jump host, proxy or tunnel the peer may be an intermediate address.
  Editing a saved destination leaves a live tab on its original connection.
  A pending change needs a manual reconnect. Check its details first.
- In a session's steps, choose a paging command for Cisco IOS, Junos or Huawei
  VRP. Review the expected prompt before saving. On an SSH server with tmux
  installed, enable the reattach option to run `tmux new -A -s main` instead
  of the normal shell. Detach with the server's tmux prefix and `d`.
  Remote processes persist according to the server's configuration.
- Use **Save the configuration** from the palette to capture a device's
  response. For example, capture `show running-config` from a privileged
  Cisco prompt. Compare with the previous capture using the same commands.
  Protect these files as carefully as credentials.

The [workflow notes](docs/workflows.md) describe the equipment and server
layouts, connection reuse and the public references used for this review.

## Self-hosted AI controls

Open a local shell or SSH to a host you manage. Press **Alt+X** and search for
a button bar by name, or use the bar menu under **Self-hosted AI**. Pick the
program at the prompt. For example, a Hermes model running in `ollama run`
takes the **Ollama chat** buttons. **Hermes Agent** has its own commands.

| At this prompt | Choose this bar | Examples |
| --- | --- | --- |
| Shell | **AI tools (shell)** | List installed or loaded models in Ollama or LM Studio. Prepare `hermes`, `ollama run` or `llama-cli -m` |
| `hermes` | **Hermes Agent** | Check status or context, choose a model, browse sessions, inspect tools and skills |
| `ollama run` | **Ollama chat** | Inspect model settings, load a model, adjust parameters, toggle generation statistics |
| `llama-cli` | **llama.cpp chat** | Regenerate a reply, interrupt generation, add a file on that host or clear the conversation |

Start with an empty input line. A **pencil** types the command without Enter.
Complete or review it in the terminal, then press Enter yourself. **Interrupt**
sends Ctrl+C immediately and can exit an idle CLI. Hover for the exact keys.
The supplied controls are disabled while that terminal is broadcasting.

Changing bars sends nothing. Pin a bar in the menu for a dedicated saved
session. Choose **Fits the device** to go back to the usual device controls.
GigaPuTTY leaves output formatting to the CLI and your existing terminal rules.
It does not add a model service or forward terminal output to a provider.

Use an installed model and check your CLI’s own provider, tool, logging and
download settings. Ollama can fetch a missing model. A program may keep
history even when the GigaPuTTY tab is private. Commands vary by version.
See the [verification notes](docs/verification.md) for tested behavior.

## Install

**Windows 10 and 11, Server 2019 and later.** Unpack the folder anywhere and
start `GigaPuTTY.exe`. It needs no administrator.

The window is drawn with Microsoft Edge WebView2, which Windows 11 and most
installations of Windows 10 have. If it is missing, bring one of these from a
computer with a connection:

- the *Evergreen Standalone Installer* from Microsoft, which installs offline, or
- the *Fixed Version* from Microsoft, unpacked into a folder named `webview2`
  next to `GigaPuTTY.exe`. This needs no installation.

**Linux.** It needs GTK 3 and WebKitGTK 4.1 from your distribution, named
`libwebkit2gtk-4.1-0` on Debian and Ubuntu and `webkit2gtk4.1` on Fedora.

**macOS.** Move `GigaPuTTY.app` to Applications.

The programs carry no signature of a publisher, so Windows and macOS warn at the
first start of a downloaded copy. Compare the archive with its `.sha256` file
before you unpack it. A matching checksum helps detect corruption. Verify
the source of the download separately. `sbom.cdx.json` lists components and
versions. See `LICENSES.txt` for their licenses.

## Where things are kept

Settings shows the active configuration directory at the bottom. Defaults are

- Windows: `%AppData%\GigaPuTTY`
- Linux: `~/.config/GigaPuTTY`
- macOS: `~/Library/Application Support/GigaPuTTY`

An existing `gigaputty-data` directory next to the executable overrides the
default. `GIGAPUTTY_HOME` takes precedence over both. Logs, explicit exports,
system credentials and tools can use other locations.

Passwords are only saved when you say so, in `vault.json`. It is encrypted with
a passphrase, with a key in the credential store of the system, or with both.

**Settings → Storage** shows app-managed storage and cleanup options.
These limits apply to the corresponding app data.

| What | Limit |
| --- | --- |
| Logs of sessions | none, or deleted after a time that you choose in *Logs* |
| Saved configurations | they are yours, in the folder that you choose |
| Activity log of other tools | 4 MB, then the oldest goes |
| Reports of crashes | up to five legacy reports. Raw panic dumps are no longer copied into new reports |
| Recently opened | the last 30 sessions, and 30 addresses that are not saved, without passwords |
| Known hosts, authorities, passwords, sessions | until removed. A session owns its own secrets. A shared login can have several users |
| Files of the web view, on Windows | its cache is limited, and it can be emptied |
| Outputs kept to compare them | in memory only, the last 20, until the program ends |
| Commands of devices | in memory until close, or encrypted on disk until purged when enabled |
| Command history of a device | not kept: it is asked from the device, and gone when the pane closes |

**Trust and recovery.** The vault protects passwords. Ordinary session JSON,
inventory caches, login steps, snippets, buttons, SSH configuration and notes
can be read by anyone who can read the profile. Use credential references and keep
literal passwords out of those fields. Activity logs contain action type, time,
general source, failure status and limited result metadata such as counts.
Old activity files and legacy state can still contain sensitive data.
Review and clear them before sharing a profile. Saved workspaces use saved
IDs or a limited address and serial description for eligible unsaved tabs.
Saved session IDs resolve the saved configuration on restore.

If settings conflict, review the reloaded values before editing again. Damaged
JSON is kept on read or update failure. Close other windows, back up the
directory, then repair the named file or move it aside and restore a known
good copy. A passphrase cannot recover a missing system key from a bound
vault. Do not delete the vault to resolve a lock. Unlock it to remove or
duplicate credentials. A reported keyring cleanup error may require removing
the named obsolete entry from the operating system's credential manager.

**Private sessions.** Choose Private session in quick connect or the session
editor. It excludes the tab from recent connections, workspace restore,
app command history, automatic and manual logging, and macro recording.
It does not save new credentials. An explicitly selected shared login or
SSH key can still use an existing credential.
Temporary credentials stay scoped to the tab, including reconnects, and are
dropped on close. Connect without saving also scopes new credentials to the
tab. Choose private mode for the additional logging and history restrictions.
The local API omits private tabs. Output remains visible in scrollback.
Host trust decisions, explicit captures and exports, scripts, remote history,
shell startup files, the clipboard, OS memory and backups can leave records.

**Automation and Terraform.** Treat remote output as untrusted. Scripts can
read and write files with your account's privileges. Run only trusted scripts,
macros and inventory commands. A matching output trigger can send fixed text.
Dynamic replies, scripts and production sends through these triggers require
approval. Review agent forwarding and certificate prompts separately.
Only enable the loopback API with the capabilities a caller needs. Protect
its bearer token and rotate it if exposed. Stop file servers when done and
limit the shared folder and listening address.

Run output can contain secrets. The app holds it in memory. Remote controllers
have their own retention policies. A local CLI plan lives under
`.terraform/gigaputty/plan-…` in its working directory. Its path is recorded
in `pending-plans` until cleanup. Startup retries abandoned local files and
skips owners that may still be running. For a reported cleanup failure,
verify no operation is active, inspect the marker and remove only the matching
abandoned file. Remote CLI plans may need manual cleanup after a crash.
Use a private working directory and appropriate Windows ACLs.

## Import and encrypted sync

1. Open **Alt+X → Import sessions**. Choose the SecureCRT configuration
   folder or exported XML, PuTTY on this computer or exported `.reg`, or
   OpenSSH. For example, this entry in `~/.ssh/config` gives a named target.

   ```sshconfig
   Host lab-router
       HostName 192.0.2.14
       User ops
       Port 2222
   ```

2. Inspect the preview and warnings. Recheck host fingerprints, paths,
   forwarded ports, jump hosts, production flags and login steps. Supply
   credentials separately. CSV is plain text. Export omits notes by default.
   Select the separate export-with-notes command only after reviewing notes.
   Open untrusted CSV as text to avoid spreadsheet formula evaluation.
3. For an offline exchange, use **Settings → Encrypted sync → Export**.
   Enter and repeat a strong file passphrase, choose a local or shared
   `.gpsync` file, review and write it. Existing snapshots require the same
   passphrase. On the other computer, select Import, review and apply.
   For large lists use Search, Previous and Next to inspect changes and
   conflicts. Search only filters the view. Apply includes all changes.
   No account, file watcher or hosted service is involved.

Snapshots use Argon2id and authenticated XChaCha20-Poly1305 via the existing
vault libraries. They contain eligible saved session definitions, folders,
custom themes and highlighting sets, supported custom buttons, appearance
and font size. Inventory entries, local commands, SSH keys, proxy and jump
profiles, authentication steps, credentials, notes, histories and logs stay
local. Sending macros requires a separate opt-in on each side. Names, tags,
patterns and selected macros can themselves contain sensitive text.
Use only trusted snapshots.

Import adds definitions and keeps existing IDs when they conflict. It can
update display preferences. There is no automatic deletion or two-way merge.
An intervening file change can require a fresh preview. Undo is available
while you stay on the review page, for up to ten minutes from preview. A new
preview, vault lock or exit also ends that opportunity. Rollback checks the
affected files and refuses to overwrite newer changes. Individual file replacements are atomic. A machine failure
between files can require restoring a backup. Keep a separate backup before
bulk imports.

## Command history

`Ctrl+F5` opens a pane that searches the commands of a session. Detected commands
can include the user, privilege level and configuration context, such as
`interface Gi1/0/3`, so a search for `shut 1/0/3` finds that shutdown. One click
goes to its output. Selecting a command places it at the prompt for review.

*This session* has the commands that were typed since the session was opened. They
are remembered for devices that keep no history or have it turned off, on SSH,
telnet and serial lines alike. Linux and Windows have a longer list of their own,
so for a shell only those are here whose output is still in the window. *On the
device* types a command such as `show history` into the session when you press
the button, never by itself. It opens no other connection.

How long they are kept is chosen in the settings, for one session or for all:

- **Until the session is closed.** This is the default. They are encrypted in
  memory (XChaCha20-Poly1305) with a key for each session. The app skips saving
  this history to disk. A reconnect keeps it. Closing the tab drops the key.
- **Between sessions.** They are also saved on disk, encrypted with ML-KEM-1024
  and P-384 together, HKDF-SHA384 and AES-256-GCM (RFC 9180). The key is in the vault, so reading them
  needs the vault. This is for saved sessions, and asks for a vault if there is
  none.
- **Not at all.** The app skips collecting command history for that tab.

*Purge* clears application history for the same saved session across this
window's tabs. You can also clear the visible output. It cannot erase copies
made by scripts, external programs, other computers or the device itself.
Scrollback is readable in process memory. Hibernation, crash dumps, swap and
backups can retain sensitive data. Encrypt the disk and restrict profile access.

Device history normally appears in its own pane. If the request fails to
finish, the terminal may show the partial reply. Copying text puts it on the
system clipboard.

## Consoles

Select the correct adapter, speed, parity, stop bits and data bits. Port
selectors refresh while visible and show product, USB ID and serial number
when available. Recheck the adapter after reconnecting. An OS may reuse a
device name. Hardware RTS/CTS uses the native driver and takes control of RTS.
XON/XOFF and no flow control remain available. A driver can report successful
configuration even on a cable without handshake wires.

Choose the paste mode in settings, the session or the paste preview.

| Mode | Behavior |
| --- | --- |
| Strict | Wait for a complete echo before automatic Enter. A bare Enter, ambiguous redraws, missing text or hidden input need a decision or stop the operation. |
| Best effort | Allow some redraws and whitespace changes. An incomplete echo can prompt for a retry. Some password prompts and full-screen programs have no observable echo. |
| Fixed delay | Pace input by configured delays, using a default line delay when none is set. Delivery is unverified. |
| All at once | Send in chunks without echo verification. Use only where the receiver can keep up. |

**Alt+G** selects broadcast destinations. Production devices start unchecked.
Each broadcast paste has a review. Check the endpoint before retrying.
A reconnect removes the target. A retry can repeat earlier lines or a whole
macro, so check device state first. Ordinary tabs retain retry text in memory
for up to five minutes in the results panel. Private tabs omit retry text.
Dismiss results and close open reviews to clear them. Raw keystrokes have
no device acceptance report. Stop a job from its progress indicator. During checked paste,
`Ctrl+C` stops the sender. Retrying an uncertain line first sends `Ctrl+U`,
which has different meanings on different devices.

Echo confirms only what came back. Submission means Enter was written.
A prompt is not proof of success. Explicit OK replies and recognized error
messages inform the result, but devices vary. A timeout or disconnection
after submission leaves an uncertain result. Verify the device directly
before repeating a change.

## Host verification

Verify a new or changed SSH host key or TLS certificate through a trusted
channel before accepting it. Telnet over TLS and FTPS default to TLS 1.2 or
later. For old equipment, obsolete TLS and accepting any certificate are
separate per-session choices. The administrator can disable these exceptions.
Avoid cleartext protocols on untrusted networks.

## Certificates and smart cards

X.509 certificates work in both directions, as written in RFC 6187.

**You to a server.** The session names a certificate: from the store of Windows,
where those of smart cards and YubiKeys (PIV) are, or a PEM file next to a key
file. The private key stays where it is. A session can insist on the certificate,
or also offer the plain key. A login that many sessions share can name one too.

The reader belongs to the computer on which GigaPuTTY runs, and Windows talks to
the card. The server receives the public certificate and the signature. The
reader stays on the client. If GigaPuTTY itself runs on a remote desktop, the smart card
redirection of that remote desktop has to be on. On Linux and macOS a card works
through a key agent that holds it, for example after `ssh-add -s` with the
library of the card.

**A server to you.** Settings, *Certificates* has the authorities that you trust.
A server passes without a question when the chain to such an authority, the
names, dates and purpose meet the configured checks. Supply authorities in
PEM, DER or P7B and keep local revocation lists current. Revocation checks
depend on the lists and policy you configure. Review the issuer, host and
fingerprint when a certificate cannot be validated.

The algorithms are `x509v3-ecdsa-sha2-nistp256`, `-nistp384`, `-nistp521`,
`x509v3-rsa2048-sha256`, and `x509v3-ssh-rsa` with old devices. There is no
standard for Ed25519 certificates in SSH.

## Security keys

Keys on a FIDO2 or U2F security key, such as a YubiKey, work without a key
agent. Settings, *SSH keys* makes one, and files made by
`ssh-keygen -t ed25519-sk` or `-t ecdsa-sk` work as they are. The private key
stays in the device. A file only names it.

- `ed25519-sk` is the better choice. Devices that do not know it take `ecdsa-sk`.
- Use *Ask for the PIN* to request user verification. Device and server policies
  determine PIN and touch prompts. GigaPuTTY does not store that PIN.
- `id_ed25519_sk` and `id_ecdsa_sk` in `~/.ssh` are found by themselves. A
  session can name other files. When the device is not at hand, the other keys
  and the password are still tried.
- The server needs OpenSSH 8.2 or something else that knows these keys.

Windows 10 1903 and later can show a system window for the PIN and touch.
Linux and macOS need the library `libfido2`
(`libfido2-1` on Debian and Ubuntu, `libfido2` on Fedora and in Homebrew). Only
these keys need it. A Linux system also has to let you use the device, which the
package takes care of on most.

## Python scripts

Scripts in JavaScript need nothing else. Scripts in Python use the Python of the
computer, and libraries that you add from a folder of `.whl` files. The window
*Python and libraries* shows the command that fills such a folder on a computer
with a connection.

## Rules of an administrator

An administrator can turn features off for everyone on a computer. Users cannot
change that. If the rules cannot be read, everything in this list is off.

| Name | Turns off |
| --- | --- |
| `insecureProtocols` | telnet, rlogin, raw, FTP without TLS, SSH 1 including fallback, TFTP transfers and cleartext embedded servers |
| `oldEncryption` | obsolete encryption in SSH and TLS, whatever a session says |
| `savedPasswords` | saving passwords, and commands between sessions |
| `commandHistory` | remembering the commands of a session |
| `localShells` | shells on this computer |
| `scripts` | all scripts |
| `python` | scripts in Python |
| `libraries` | adding libraries for Python |
| `servers` | TFTP, FTP, SCP, HTTP and syslog servers on this computer |
| `automation` | connections to other tools |
| `localAPI` | the interface for other programs on this computer |

On Windows these are DWORD values of `0` below
`HKEY_LOCAL_MACHINE\SOFTWARE\Policies\GigaPuTTY`, so a group policy can set them.
Elsewhere they are in `/etc/gigaputty/policy.json`, which must belong to root and
be writable by nobody else:

```json
{ "off": ["insecureProtocols", "oldEncryption"] }
```

## Build

Go and Node.js, in the versions named in `go.mod` and
`.github/workflows/build.yml`:

```sh
go run ./internal/pack -os windows
```

The archive is in `dist`. Windows supports cross-compilation. Use native
builders for Linux and macOS.
