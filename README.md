# GigaPuTTY

A terminal for people who look after networks, Linux and Windows: SSH, telnet,
serial and more in tiles, output colored by rules, and buttons that do work.

GigaPuTTY is a separate project. It is not affiliated with PuTTY or its
developers, and not endorsed by them.

<!-- web -->
![Three connections in tiles: a switch, a firewall and a server, with the session list on the left and a button bar below](docs/images/tiles.png)

## Download

| System | Download |
| --- | --- |
| Windows 10 or 11, x64 | [Portable EXE](https://github.com/argentumseven/gigaputty/releases/latest/download/GigaPuTTY.exe) · [ZIP with documentation](https://github.com/argentumseven/gigaputty/releases/latest/download/gigaputty-windows-amd64.zip) |
| Windows on ARM64 | [Portable ZIP](https://github.com/argentumseven/gigaputty/releases/latest/download/gigaputty-windows-arm64.zip) |
| Linux x64, Ubuntu 24.04+ or Debian 13+ | [Debian package (.deb)](https://github.com/argentumseven/gigaputty/releases/latest/download/gigaputty-linux-amd64.deb) |
| Linux x64, recent Fedora or RHEL 10 | [RPM package (.rpm)](https://github.com/argentumseven/gigaputty/releases/latest/download/gigaputty-linux-x86_64.rpm) |
| Linux x64, portable | [Archive (.tar.gz)](https://github.com/argentumseven/gigaputty/releases/latest/download/gigaputty-linux-amd64.tar.gz) |
| macOS, Apple silicon | [App (.zip)](https://github.com/argentumseven/gigaputty/releases/latest/download/gigaputty-darwin-arm64.zip) |

[Latest release and change notes](https://github.com/argentumseven/gigaputty/releases/latest) ·
[SHA-256 checksums](https://github.com/argentumseven/gigaputty/releases/latest/download/SHA256SUMS.txt) ·
[Apache 2.0 license](LICENSE) ·
[Windows component licenses](https://github.com/argentumseven/gigaputty/releases/latest/download/LICENSES.txt)

To hear about new versions, choose **Watch → Custom → Releases** on this repository.
The app never checks for updates. See [Install](#install) for requirements and verification.

## How it works

The devices in these pictures are simulated. Their names and addresses are
invented.

### Connect and arrange

Double-click a session, or press **Alt+Q** and type an address. Every connection
gets a tile. Drag tiles by their header, or pick a layout at the top. **Alt+Z**
fills the window with one of them. Devices in production and critical ones are
marked.

### Colored output

![The output of a switch, with states, addresses, interfaces and log messages in color, and the highlighting pane beside it](docs/images/highlighting.png)

The program recognizes the system and colors its output: faults red, warnings
yellow, what works green. There are rules for network equipment of many vendors,
firewalls, Linux and Windows. The slider sets how thorough they are. Change every
rule and color, or load your own `.ini` sets.

### Buttons and macros

![The editor for buttons: a macro asks for a MAC address, finds its port and shows that interface](docs/images/buttons.png)

The bar below the terminal fits the connected device. A button can send a command,
ask for a value, wait for output, pick a value from it and act on it. The editor
shows a macro as bubbles to click and tries it on sample output.

### Command history

![The history of a session beside the terminal, with the configuration level of every command](docs/images/history.png)

**Ctrl+F5** shows which commands were typed, when, and at which configuration
level. They are encrypted in memory and gone when the session closes, unless you
choose otherwise.

### Files

#### From an open session

Press **Ctrl+F1** to open **Files** beside the terminal. **This computer** shows
your local folders at the top. Under **Remote device**, choose a **Protocol**.
For SFTP, click **Browse files** to use the current SSH connection.

![Files beside a switch terminal, with local folders above the remote files and the protocol menu open](docs/images/files-session.png)

#### From Quick connect

Press **Alt+Q**, choose **SFTP, files only** and enter `ops@core-sw-01`.
You can also type `sftp://ops@core-sw-01` directly. This opens a dedicated
file tab without starting a shell. In a wide tab, select a remote file on
the right and click **Download** to copy it into the local folder on the left.

![A dedicated SFTP tab showing startup-config downloaded from the remote device into the local backups folder](docs/images/files.png)

Choose **SCP, files only** to copy a single file by path. Quick connect
also supports **FTP over TLS** and **FTP**.
See [Files on a device](#files-on-a-device) for transfer options. To run
a local file server, open **Servers**.

### Light and dark

![The same three connections in the light theme](docs/images/light.png)

One click switches. There are several themes for the window, and all colors can be
changed.
<!-- /web -->

## Offline use

**First launch works offline.** There is no account, automatic update client or telemetry.
The desktop draws the window and terminal natively with Gio and a Go
terminal emulator. The themes, icons, fonts, quick guide and rules are local.
No browser or web runtime is required. Keep portable folders together when moving them.

Restored tabs wait for **Connect** or Enter. Opening Automation leaves saved
connections idle. Choose **Refresh now** to contact an inventory. Configured
intervals start paused each time. Turn on **Run scheduled refreshes until exit**
in Automation to resume them. Hiding the tool leaves an enabled schedule
running.

Local shells and serial consoles work without Internet access. SSH and other
network connections still need a route to the target. Scripts, tools you run,
shared drives and OS services have their own network behavior. See the
[verification matrix](docs/verification.md) for the traffic checks and their
limits.

## Working in a terminal

- Press **Alt+Q** to focus quick connect. Enter `ops@switch:2222` or
  `ssh://ops@[2001:db8::1]:22`. Press Enter to connect. Enter passwords
  only at a credential prompt.
- **Alt+X** searches the palette for commands, button bars, sessions, snippets and
  workspaces. **Alt+A** opens another connection. A duplicate of a private
  tab stays private and may ask for credentials again.
- **Alt+T** starts a local shell. **Ctrl+1** splits right and **Ctrl+2**
  splits below. **Alt+Z** switches between one terminal and all tiles.
  Use **Alt+C** to copy and **Alt+V** to paste. Ctrl+Shift+C and Ctrl+Shift+V
  work too. **Alt+E** searches output. The menu at the left of the button bar
  selects a bar for the current tab. **Alt+F4** closes the program.
- **Tab** goes through the fields and buttons of a window, and Space or Enter
  uses them. Every shortcut can be changed under **Settings → Shortcuts**.
- Under **Settings → Layout and tools**, choose Network equipment, Server
  administration or All tools. Hiding automation and servers changes the
  interface. Stop running services before hiding their controls.
- Check the destination and production indicator before sending. A peer
  address is shown when the transport reports one. For the full details in
  a narrow tile, use **Alt+X → Connection details**.
  Through a jump host, proxy or tunnel the peer may be an intermediate address.
  Editing a saved destination leaves a live tab on its original connection.
  A pending change needs a manual reconnect. Check its details first.
- Click the lock in a session header or choose **Alt+X → Connection security**
  to inspect the negotiated key exchange, traffic cipher, integrity protection
  and server fingerprint. **Post-quantum key exchange** describes how SSH
  established the session keys. The host key and traffic cipher are listed
  separately. Choose **Copy details** or **Copy fingerprint** to copy anything.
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

Drag a dialog by its title bar. In **New session**, **Settings** and other
large editors, drag the lower-right corner to resize or double-click the
title bar to maximize and restore. **Esc** dismisses the top dialog.
**Less movement** under **Settings → Layout and tools** turns off transitions.

Window colors and terminal light or dark preferences are independent.
On Windows 11 the native title bar follows the toolbar colors. Compatible
Windows 10 builds and X11 window managers can follow the light or dark
preference. Wayland decorations depend on the compositor.

Drag the header of a tile to move it: to an edge of another tile to split
there, or to its middle to stack them as tabs. The layouts in the toolbar
arrange all tiles at once. The palette also has the editor for themes and
colors, the comparison of outputs and the replay of recorded sessions.

## SSH tunneling

An SSH tunnel carries TCP connections while an SSH session stays open. Your
browser or other client keeps running on your computer. The SSH server must
allow tunneling. Many switches only offer a command shell.

Suppose a jump host can reach a device web interface that your computer
cannot reach directly.

1. Connect to the jump host over SSH. In its tab, choose **Alt+X → SSH tunneling**.
2. Choose **Local tunnel**. Enter `10.0.0.5` as the destination, `443` as the
   service port and `8443` as the local port. Keep **Only this computer**
   selected and choose **Start tunnel**.
3. Connect your client to `127.0.0.1:8443`. For HTTPS, use a client or local
   hostname mapping that preserves the device's certificate name. Keep
   certificate verification enabled. SSH protects the hop to the jump host.
   HTTPS protects the connection through to the web service.
4. Choose **Stop** or disconnect. Saving a tunnel with a session starts it
   again on future connections.

| Type | Who listens | Who connects to the destination |
| --- | --- | --- |
| Local tunnel | Your computer | SSH server |
| Remote tunnel | SSH server | Your computer |
| SOCKS proxy | Your computer | SSH server, for each destination requested by a client configured to use the proxy |

The default listener uses loopback (`127.0.0.1`). Other processes on that
machine can use the port. Opening it to everyone can give other machines
access through your session. A remote listener also depends on the SSH
server's binding policy. For SOCKS, configure the intended client explicitly
and enable proxy DNS there if needed.

## Files on a device

Open **Files** (Ctrl+F1). **This computer** shows your local folders at the
top. Choose a **Protocol** under **Remote device** below. In wide tabs the
local folders are on the left and the remote device is on the right.
Selecting a method sends nothing to the device. The terminal stays open.

* **SFTP** browses folders over SSH. Choose **Browse files** to reuse the
  terminal connection or **Separate connection** to sign in again.
* **SCP** copies one file by path, such as `flash:image.bin`. Choose **Upload**
  or **Download**. For a device that permits one SSH channel, use a separate
  connection. **Quick connect** also accepts `scp://user@host:22` and opens
  a files-only tab without requesting a shell or SFTP.
* **FTP over TLS** and **FTP** open a separate tab with its own sign-in.
  Use port 21 for explicit TLS or 990 for implicit TLS.
* **TFTP** sends or receives a named file over UDP. Enter the server address
  with an optional port. The default is 69. If the device initiates the copy,
  start TFTP under **Servers on this computer** instead.
* **XMODEM**, **YMODEM** and **ZMODEM** transfer through an open terminal,
  including a serial console. Start the other end on the device first.

Plain FTP exposes credentials and data. TFTP has no encryption or authentication.
Use them only on a trusted network.

**Server passwords.** Generated transfer commands leave passwords out of
URLs so terminal history and macros do not capture them. Copy the password
separately from the running server and supply it at the client's password
prompt. A client that cannot prompt may need separate credential setup.

## HTTPS file server

In **Servers on this computer**, choose **HTTPS** and select a folder and
listening address. The suggested port is 8443. Downloads use GET. Enable
**Accept files from devices** to allow PUT. Set a username and password to
require sign-in. With a blank username anyone who can reach the server can
access the shared files.

A temporary certificate and key are generated locally at each start. Use
**Save certificate** to export the public certificate and compare its SHA-256
fingerprint on the client. For a persistent identity, choose **Use my own
certificate** and supply a PEM certificate chain and matching unencrypted
PEM key outside the shared folder. Use an address covered by the certificate.

## Self-hosted AI controls

Open a local shell or SSH to a host you manage. Press **Alt+X** and search for
a button bar by name, or use the menu at the left of the bar. Pick the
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

**Portable builds.** Save the Windows EXE in a private folder where you can
write files and run programs. For archives, extract the entire folder there.
Avoid shared drives, read-only media and protected application directories.

- **Windows x64 and ARM64.** On Windows 10 or 11, run `GigaPuTTY.exe`.
- **Linux x86-64 archive.** Keep executable permissions intact and run
  `./gigaputty`. Keep the supplied `lib` directory beside the executable.
- **macOS Apple silicon.** Open `GigaPuTTY.app` in a writable folder.
  Keep the profile next to the app bundle.

**Linux system packages.** Choose one package for your distribution. From
the download folder, run the corresponding command.

| Distribution | Install or upgrade |
| --- | --- |
| Ubuntu 24.04+ or Debian 13+ | `sudo apt install ./gigaputty-linux-amd64.deb` |
| Recent Fedora or RHEL 10 | `sudo dnf install ./gigaputty-linux-x86_64.rpm` |

Launch **GigaPuTTY** from the applications menu or run `gigaputty` as your
regular user. Both packages include the same private libraries as the archive.
All Linux builds require a recent glibc desktop, X11 or Wayland, and working
EGL graphics drivers. Minimal servers, musl and older glibc versions are
outside this target.

Python scripts, external automation tools and AI command lines require
their own programs, libraries and models. Bring these separately if you
use them. Hardware still needs OS drivers and permissions.

**Verify a release.** Compare your file's SHA-256 hash with `SHA256SUMS.txt`.
To verify GitHub's signed build provenance with a recent GitHub CLI, run
`gh attestation verify GigaPuTTY.exe --repo argentumseven/gigaputty`, replacing
the filename as needed. Windows and macOS may warn on first launch because
the builds have no verified publisher certificate. Archives include
`sbom.cdx.json` and `LICENSES.txt`. Linux packages install these files in
`/usr/share/doc/gigaputty`.

## License

GigaPuTTY's original code is licensed under the [Apache License, Version 2.0](LICENSE).
You may use, modify and redistribute it commercially under those terms.
The license includes an express patent grant from contributors.
When redistributing GigaPuTTY, include the license, keep applicable notices
and identify files you changed.

Builds after v0.1.5 include the full text offline in **Settings → License**
and in `LICENSE` alongside the packaged README. Third-party code, fonts
and libraries keep their own licenses. See `LICENSES.txt` in the distribution
and the notices alongside those components in the source tree.

## Where things are kept

Portable builds create `gigaputty-data` next to the program. The DEB and RPM
launchers use `$XDG_CONFIG_HOME/gigaputty` or `~/.config/gigaputty` by default.
Reinstalling or removing a package leaves these personal settings in place.
One window at a time can use a profile. **Settings**
shows the active folder at the bottom. An explicit `-dir` takes precedence
over `GIGAPUTTY_HOME`, which overrides the default. A write failure stops
startup. New default logs and configuration captures are tracked relative
to the profile so they still open after a move.

**Moving or upgrading.** Close all windows and back up the profile. Move
the whole folder to another compatible computer, or copy `gigaputty-data`
into a fresh build for its platform. New passwords saved in an encrypted
profile move with it. A standalone vault bound to a system key needs that
key on the original computer. Review key files, explicit paths, agents and
trust settings on the new machine.
Absolute paths, exports and system credentials stay external.

**Earlier versions.** The new default leaves previous profiles untouched.
To keep using one, close the app and copy the contents of the old profile
into an empty `gigaputty-data` folder, or point `-dir` at it. Check
`%AppData%\GigaPuTTY` on Windows, `~/.config/GigaPuTTY` on Linux
(or the configured XDG directory), and `~/Library/Application Support/GigaPuTTY`
on macOS. Protect the whole profile like a backup.

### Protecting your profile

Starting with **v0.1.2**, GigaPuTTY offers a master passphrase the first time
you open a new or existing profile. Back up an existing profile securely
before conversion. Choose **Encrypt profile** with a long, unique passphrase
of at least 12 characters. This works offline, including on a portable drive.

**One unlock.** Your master passphrase opens the workspace and saved passwords
together. Choose **Save password** when connecting. There is no second setup
prompt in an encrypted profile.

| How you want to open GigaPuTTY | What to choose |
| --- | --- |
| No startup passphrase or workspace timeout | **Continue without encryption…**, then **Use unencrypted profile**. GigaPuTTY remembers the choice. |
| Master passphrase at startup, no automatic lock | **Encrypt profile**, then **Settings → Profile security → Lock GigaPuTTY after inactivity → Never**. |
| Master passphrase at startup and after inactivity | **Encrypt profile**. The default is 15 minutes. Choose 1, 5, 15, 30 or 60 minutes in **Profile security**. |

**Lock now.** Press **Ctrl+Shift+L** (**Cmd+Shift+L** on macOS) or click the
shield in the top bar and choose **Lock now**. This works even with **Never** selected. The lock hides
all tabs and dialogs, blocks saved password lookups and rejects new local
API requests. Enter the current master passphrase to resume. Terminal output
doesn't reset the timer. Existing SSH sessions, transfers, servers and
running jobs can continue. A job that needs a new credential may have to wait
or fail. GigaPuTTY retains the profile key in memory to keep working. Quit
the app to close the profile and release the key. Use your operating system's
screen lock to protect other windows and the system clipboard.

**Choosing a new passphrase.** The profile and standalone vault check length,
strength and confirmation while you type. Spaces count. Uppercase letters,
numbers and symbols are optional. Try four or five unrelated words or use a
password manager to generate a unique password.

The offline strength checker recognizes common passwords, names, networking
terms, dates, keyboard patterns, sequences and repeated text. An entry with
no detected pattern can pass at 12 characters if the checker gives it its
highest rating. When it detects a pattern, it requires an estimate of at least
100 trillion guesses. For entries over 100 UTF-8 bytes it checks the beginning
and, if necessary, the end. Encryption uses the entire passphrase. The check
applies when setting or changing a passphrase. It never blocks an existing
passphrase from unlocking your data.

The **Profile encrypted** shield in the top bar means the master passphrase
protects your profile on disk. On smaller windows only the shield appears.
Click it to open **Profile security**. The lock in each session header
describes that connection's network protection.

If you choose **Continue without encryption**, read the warnings and confirm.
GigaPuTTY remembers that choice. To enable protection later, click **Profile
unencrypted** in the bottom bar or open **Settings → Profile security → Set
master passphrase**. Save any edits first. The workspace closes and setup
reopens. The same settings page lets you change a master passphrase.

**What someone with a copy of an unprotected profile can read**

- Button labels, commands and macros, snippets, triggers, scripts, login steps
  and automation settings can contain passwords or tokens.
- Sessions, usernames, notes, recent addresses, inventory, host records and
  highlighting rules can reveal network and customer information.
- Logs, recordings, configuration captures and activity logs can reveal
  commands, output and credentials. Local SCP server keys can be copied.
- A shared folder, a backup, an old disk image or a lost USB drive can expose
  the same data. The separate password vault protects only entries saved in it.

**What encryption covers.** GigaPuTTY converts its existing profile records,
including the items above, then protects new writes. This includes files
under `logs/` and `configurations/` and `.py` and `.js` files under `scripts/`.
Keep unrelated files outside those folders. New session logs, recordings
and configuration captures are encrypted even when saved elsewhere. Earlier
external files are left alone. Choose a new name for any readable log you
previously appended to. Use the player, Compare and the script editor while
unlocked. **Settings → Profile security → Export readable copy** makes a new
unencrypted log, recording, configuration or script outside the profile.

The app uses Go's hybrid HPKE implementation with ML-KEM-1024 and P-384,
HKDF-SHA384 and AES-256-GCM. Session logs use a wrapped random key and
authenticated XChaCha20-Poly1305 records. Argon2id (256 MiB, three passes,
four lanes) derives the key that protects the profile private key with
XChaCha20-Poly1305. The post-quantum component cannot compensate for a weak
passphrase. Authentication detects altered records. It cannot detect a full
rollback to a previous copy or removal of complete trailing log records.

**Backups and recovery.** Keep the passphrase separately and back up the
whole closed profile, including `profile.key`. Neither can be recovered from
the other. If conversion stops, keep the folder intact, fix the reported
problem and unlock with the same passphrase to resume. Move the whole folder
together. Keep the names and locations of individual encrypted files. Older
builds cannot open the converted profile. Changing the passphrase rewraps the
same key. Someone with an earlier key file and its old passphrase can still
read data encrypted under that key.

**Limits.** File names, sizes and timestamps remain visible. Encryption cannot
erase old copies, filesystem snapshots or backups, protect the unlocked
process, or cover clipboard history, swap, crash dumps, shell history, CSV
and other deliberate exports, downloads, file shares, external scripts, Python
environments or files written by other tools. Protect private SSH key files
with their own passphrases. Use full-disk encryption as well. Prefer credential
references or prompts to embedding passwords in commands. A terminal or
remote device may record what you send.

**Saved passwords.** When you choose to keep a credential, GigaPuTTY seals
it in `vault.json`. In an encrypted profile, the profile key protects the
random vault key. GigaPuTTY never stores the master passphrase. The new
vault format needs this version or later. If you opt out of profile
encryption, passwords still require a standalone vault protected by a
passphrase, an operating system credential store key, or both.

**Separate password vaults.** In an unencrypted profile, a standalone vault
can still use the system credential store without a vault passphrase. If
you choose a vault passphrase, its timeout is under **Settings → Passwords**
and can be set to **Never**. It only affects the vault.

If you have a separate vault, back up the full profile and keep any system
key it uses. Before enabling profile encryption, move the standalone
`vault.json` out of the folder with the app closed. An older encrypted
profile with a separate vault keeps the file intact. Use the original
version with a backup if you need those credentials or the command history
they protect. Once you have what you need, use **Settings → Passwords →
Delete all passwords…** to clear that vault, its saved command history and
any associated system key. Backups that need that system key will lose access
to those passwords. Save credentials again to protect them with the master
passphrase.

**Factory reset.** Choose **Start fresh…** at the startup prompt. From an
open workspace, use **Settings → Profile security → Start fresh…** to return
to startup. If you opted out of encryption, `-profile-setup` also shows that
screen. Review the profile folder and its contents, type `RESET` exactly
and click **Erase profile**. You'll return to first-run setup. Choosing
encryption creates a new key.

Anyone with access to the startup prompt can erase the profile without the
master passphrase. Reset never unlocks the old data. To keep the old files,
close GigaPuTTY and rename the profile folder, or launch it with `-dir`
pointing to a new empty folder.

**This cannot be undone.** Reset deletes the profile key, saved passwords,
sessions, buttons, settings, host trust records, local server keys and the
contents of the listed folders, including scripts, logs, configurations,
command history, the local Python environment and files in `shared/`.
Other files at the top level, external folders, backups and operating system
credentials stay in place. Encrypted files outside the profile still need
the original key and passphrase. Back up the whole profile first if you need
any of that data. Reset uses ordinary file deletion and cannot guarantee
forensic erasure. If interrupted, choose **Start fresh…** again to finish
the reset.

**Settings → Storage** shows what is kept, how large it is, and empties it.
To remove the local profile, close the program and delete its folder.
Backups and earlier copies can remain.

| What | Limit |
| --- | --- |
| Logs of sessions | none, or deleted after a time that you choose in *Logs* |
| Saved configurations | they are yours, in the folder that you choose |
| Activity log of other tools | 4 MB, then the oldest goes |
| Reports of crashes | up to five legacy reports. Raw panic dumps are no longer copied into new reports |
| Recently opened | the last 30 sessions, and 30 addresses that are not saved, without passwords |
| Known hosts, authorities, passwords, sessions | until removed. A session owns its own secrets. A shared login can have several users |
| Cache of the window | the list of installed fonts and, on Linux, what the graphics driver prepares. Made again when it is needed. The browser cache of earlier versions is removed at the start |
| Commands of devices | in memory until close, or encrypted on disk until purged when enabled |
| Command history of a device | not kept: it is asked from the device, and gone when the pane closes |

**Trust and recovery.** Activity logs contain action type, time,
general source, failure status and limited result metadata such as counts.
Old activity files and legacy state can still contain sensitive data.
Review and clear them before sharing a profile. Saved workspaces use saved
IDs or a limited address and serial description for eligible unsaved tabs.
Saved session IDs resolve the saved configuration on restore.

If settings conflict, review the reloaded values before editing again. Damaged
Profile data is kept on read or update failure. Close other windows, back up the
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

1. Open **Alt+X → Import sessions**. Choose a folder with one `.ini` file per
   session, an XML settings export, PuTTY on this computer or its exported
   `.reg`, or OpenSSH. For example, this entry in `~/.ssh/config` gives a named target.

   ```sshconfig
   Host lab-router
       HostName 192.0.2.14
       User ops
       Port 2222
   ```

2. Inspect the preview and warnings. Recheck host fingerprints, paths,
   SSH tunnels, jump hosts, production flags and login steps. Supply
   credentials separately. CSV is plain text. Export omits notes by default.
   Open untrusted CSV as text to avoid spreadsheet formula evaluation.
3. For an offline exchange, use **Settings → Encrypted sync → Export**.
   Enter and repeat a strong file passphrase, choose a local or shared
   `.gpsync` file, review and write it. Existing snapshots require the same
   passphrase. On the other computer, select Import, review and apply.
   Inspect the full list of changes and conflicts before applying.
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
in the confirmation dialog, for up to ten minutes from preview. A new
preview, vault lock or exit also ends that opportunity. Rollback checks the
affected files and refuses to overwrite newer changes. Individual file replacements are atomic. A machine failure
between files can require restoring a backup. Keep a separate backup before
bulk imports.

## Command history

**Ctrl+F5** searches command history. Detected commands can include the
user, privilege level and configuration context. Select one to insert it at
the prompt for review. **Ask the device** shows a command to
review and send through the current connection. No separate connection is
opened. Retention depends on the session and application settings.

- **Until the session is closed.** This is the default. They are encrypted in
  memory (XChaCha20-Poly1305) with a key for each session. The app skips saving
  this history to disk. A reconnect keeps it. Closing the tab drops the key.
- **Between sessions.** They are also saved on disk, encrypted with ML-KEM-1024
  and P-384 together, HKDF-SHA384 and AES-256-GCM (RFC 9180). This option
  is for saved sessions. The history key unlocks with your encrypted profile.
  Unencrypted profiles use the standalone password vault for that key.
- **Not at all.** The app skips collecting command history for that tab.

The trash button of the pane purges the commands of a session, and **Settings →
Terminal → Purge all** those of every session. You can also clear the visible output. It cannot erase copies
made by scripts, external programs, other computers or the device itself.
Scrollback is readable in process memory. Hibernation, crash dumps, swap and
backups can retain sensitive data. Encrypt the disk and restrict profile access.

The terminal may show a partial reply if a history request fails.
Copying text puts it on the system clipboard.

## Consoles

Select the correct adapter, speed, parity, stop bits and data bits. Port
selectors list product, USB ID and serial number when available.
Reopen the serial console list to rescan. Recheck the adapter after reconnecting. An OS may reuse a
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

**Alt+G** types into several sessions at once and asks which. Sessions that are
marked as production start unchecked.
Review the destinations before sending a paste. A reconnect removes the
target. Escape stops broadcasting when the terminal has focus.
Raw keystrokes have no device acceptance report. The status bar shows a
transfer or macro that is running, and stops it. Retrying an uncertain line can send `Ctrl+U`,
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

**A server to you.** Open **Settings → Certificates** to review trusted authorities.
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
agent. Make one under **Settings → SSH keys**. Files made by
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
All Linux builds include `libfido2`. Linux must also allow access to the
device. Check the system's udev rules if a key is inaccessible. On macOS,
these keys require `libfido2` from Homebrew or MacPorts.

## Scripts

Choose **Run** in the script editor to save and run on the selected terminal.
The Output pane shows printed text and the latest run status. Choose
**Delete script…** in the footer or right-click a script in the list to
permanently remove it from the scripts folder. Check buttons and triggers
that use it before confirming.

Use the built-in editor to save scripts in a protected library. Python source
and local imports there travel through a pipe to the interpreter. No readable
source file or Python bytecode cache is needed. Scripts saved to a custom
folder outside the profile remain available to external editors in plain text.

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
| `servers` | TFTP, FTP, SCP/SFTP, HTTP, HTTPS and syslog servers on this computer |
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

Use the Go toolchain in `go.mod`. The desktop builds from Go and the
checked-in fonts and artwork. On Linux install the X11, Wayland, xkbcommon,
EGL and GLES development packages listed in the
[build workflow](.github/workflows/build.yml). Windows builds support
cross-compilation. Run Linux and macOS packaging on their respective systems.

```sh
go build -tags novulkan ./cmd/gigaputty
go run ./internal/pack -os windows -arch amd64
go run ./internal/pack -os windows -arch arm64
go run ./internal/pack -os linux -arch amd64
go run ./internal/pack -os darwin -arch arm64
```

The packager writes archives, checksums and unpacked copies under `dist`.
It refuses to overwrite a profile. Move a used copy out before rebuilding.
Linux packaging uses Python 3, dpkg and patchelf to stage shared libraries
and the corresponding notices. To also build a DEB and RPM, install the
`rpm` and `binutils` build tools on x86-64 Debian or Ubuntu. Run
`bash build/linux-packages.sh dist/gigaputty-0.1.5-linux-amd64.tar.gz` with
the archive you just built. For an offline rebuild, populate the Go
module cache and install the platform build tools first. For example, run
`GOTOOLCHAIN=local GOPROXY=off go run ./internal/pack -os windows -arch amd64`.
These build inputs are unnecessary on the computer running the archive.

The earlier web interface remains a development and compatibility fixture
for `cmd/devserver`. Its Node tooling, browser tests and web assets are
separate from the native executable and portable archives.

## Publishing a release

For a new version, add change notes under `docs/releases/vX.Y.Z.md`, update
the default build version and push the matching `vX.Y.Z` tag on the reviewed
commit. The [build workflow](.github/workflows/build.yml) checks the platform
builds and native windows before publishing. GitHub Actions signs the build
provenance using its short-lived identity. No private signing key is needed.
Ordinary branch pushes run validation without publishing a release.
