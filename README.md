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

The downloads above track the latest GitHub release. [GigaPuTTY v0.1.20](https://github.com/argentumseven/gigaputty/releases/tag/v0.1.20) fixes the [right-click menu](#what-the-menu-offers) after `su` and other ways to become another user, and [calls you when a long command ends](#when-a-long-command-ends). [v0.1.19](https://github.com/argentumseven/gigaputty/releases/tag/v0.1.19) added [Kubernetes](#kubernetes) and that menu. Its notes also cover the false positive in v0.1.17.

[Release notes](https://github.com/argentumseven/gigaputty/releases/latest) ·
[SHA-256 checksums of the release](https://github.com/argentumseven/gigaputty/releases/latest/download/SHA256SUMS.txt) ·
[Security guide and vulnerability reporting](SECURITY.md) ·
[Apache 2.0 license](LICENSE) ·
[Windows component licenses](https://github.com/argentumseven/gigaputty/releases/latest/download/LICENSES.txt)

To hear about new versions, choose **Watch → Custom → Releases** on this repository.
The app never checks for updates. See [Install](#install) for requirements and verification.

## Post-quantum encryption

**On disk**, GigaPuTTY uses ML-KEM-1024 with P-384 to protect managed
profile records, including saved sessions, command buttons and the key to
your password vault. A master passphrase controls who can open the profile.
With insecure sign-in, anyone using your OS account can use its credentials.
See [how profile encryption works](SECURITY.md#post-quantum-encryption).

**Over SSH**, the client prefers a hybrid key exchange when the server
supports it. Open **Alt+X → Connection security** and look at **Key exchange**.
For example, `mlkem768x25519-sha256` is hybrid and `curve25519-sha256` is
classical. Both can use the same traffic cipher. See
[how to check or require a hybrid exchange](SECURITY.md#checking-the-ssh-key-exchange).

## How it works

The devices in these pictures are simulated. Their names and addresses are
invented.

### Connect and arrange

Double-click a session, or press **Alt+Q** and type an address. Every connection
gets a tile of its own. When there is no room for one more, the others wait by
name in a bar above the tiles. Click a name to show it, or drag it beside a tile
to see both. Drag tiles by their header, or pick a layout at the top. **Alt+Z**
fills the window with one of them. Devices in production and critical ones are
marked.

The **PROD CHECK** badge means Quick Connect matched a
saved production endpoint or could not check the saved list. Open connection
details to see why. The extra confirmations apply to this tab. No saved
username, password or device classification is assigned by that check.

### Colored output

![The output of a switch, with states, addresses, interfaces and log messages in color, and the highlighting pane beside it](docs/images/highlighting.png)

The program recognizes the system and colors its output: faults red, warnings
yellow, what works green. There are rules for network equipment of many vendors,
firewalls, Linux with Kubernetes and containers, and Windows. The slider sets how thorough they are, for each
kind of system on its own, and your profile remembers it. Right-click
**Highlighting** at the bottom to turn the colors off everywhere or for one kind
of system. Change every rule and color, or load your own `.ini` sets.

### Buttons and macros

![The editor for buttons: a macro asks for a MAC address, finds its port and shows that interface](docs/images/buttons.png)

The bar below the terminal fits the connected device. A button can send a command,
ask for a value, wait for output, pick a value from it and act on it. The editor
shows a macro as bubbles to click and tries it on sample output.

### Command history

![Selecting show route in command history highlights its original line in a simulated Junos session](docs/images/history.png)

**Ctrl+F5** finds commands and jumps back to their output. The list hides
sensitive entries and unrecognized arguments. See [command history](#command-history-1)
for what can be copied, saved or recovered after scrollback fills up.

### Compare

![Two core switches side by side after the same three commands: a VLAN that only the first one has, a shorter list of allowed VLANs, one added line and another time server](docs/images/compare.png)

Click **Compare**, pick two connected sessions and the commands to run on both.
The differences stand side by side, down to the part of a line that changed.
**Refresh…** runs a command again after a fix. Two files, selected text and
earlier output work too. See the
[Compare guide](docs/workflows.md#compare-files-and-command-output).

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

### Profiles and sign-in

A profile keeps connections, passwords and settings apart. Give it any name. A
passphrase is optional: without one it can open by itself at the start.

![The settings for profile security: user, preset, idle time, lock and passphrase](docs/images/profile-security.png)

Before an idle sign-out ends a connection, a countdown says so.

![A countdown above the terminal: signing out in 8 seconds, one connection ends with it](docs/images/profile-idle.png)

The [profile guide](docs/profiles.md) shows every step with pictures, from the
first start to the STIG hardening preset, and explains the passphrase rules.

### Light and dark

![The same three connections in the light theme](docs/images/light.png)

One click switches. There are several themes for the window, and all colors can be
changed.
<!-- /web -->

## Offline use

**First launch works offline.** User profiles are local. No online account, automatic update client or telemetry is involved.
The desktop draws the window and terminal natively with Gio and a Go
terminal emulator. The themes, icons, fonts, quick guide and rules are local.
No browser or web runtime is required. Pick a local user for a fixed computer
or a [portable profile](#portable-profiles) for a USB drive. Both encrypt
managed data on disk.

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
  `ssh://ops@[2001:db8::1]:22`. Press Enter to connect. Lines such as
  `ssh -p 2222 ops@switch` and `telnet 10.0.0.1 2001` work too. An address
  that you have saved opens the saved session. Enter passwords only at a
  credential prompt.
- **Save as a session…** in the menu of an open connection keeps it. The name
  that the device shows in its prompt is filled in.
- **Alt+X** searches the palette for commands, button bars, sessions, snippets and
  workspaces. **Alt+A** opens another connection. A duplicate of a private
  tab stays private and may ask for credentials again.
- **Alt+T** starts a local shell. **Ctrl+1** splits right and **Ctrl+2**
  splits below. **Alt+Z** switches between one terminal and all tiles.
  Use **Alt+C** to copy and **Alt+V** to paste. Ctrl+Shift+C and Ctrl+Shift+V
  work too. **Alt+E** searches output. The menu at the left of the button bar
  selects a bar for the current tab. **Alt+F4** closes the program.
- **Run as administrator…** opens a private local tab after confirmation.
  On Windows this uses Windows PowerShell without a startup profile. An
  unelevated app needs Windows 11 24H2 or later with Sudo for Windows
  enabled in Inline mode. Windows prompts for approval. Unix systems use
  a system sudo or su login shell. Shell history and operating system
  policy still apply. Local shells have no production or criticality labels,
  except AWS Session Manager sessions from an inventory.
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
  A pending change needs a manual reconnect. Check its details first. The
  name, folder, tags, notes, production mark and criticality of your own
  sessions apply to an open tab right away while its address stays the same.
  If you change the address, sign-in, proxy or jump hosts while the session is
  still connecting, that attempt stops and you connect again. A password that
  you save with the change never goes to the address from before.
- A reconnect keeps the output of the tab and marks with a line when the old
  connection ended. **Connect again by itself when the connection breaks** in
  the session settings covers lost SSH, Telnet and raw connections. It leaves
  a session alone that you ended with `exit`, `logout` or a similar command.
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
- **Compare** or **Ctrl+F8** opens or resumes a read-only comparison.
  Drop two local text files together or drop one on either side.
  [Compare files, two SSH sessions or selected lines](docs/workflows.md#compare-files-and-command-output).
  Pick a workspace and session on each side,
  then search presets by platform, task or command. Review and edit the
  commands before running them on both sessions. [Refresh one command or
  the whole set](docs/workflows.md#refresh-live-results) on either or both
  sides. For a quick comparison,
  right-click selected terminal text and send it directly to the left or right.
  **Save selection as…** creates a separate plain-text file.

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
there, or to its middle to swap the two. Drop it on the header of another tile
only if both should share that tile as tabs. A button on the header gives each
of them a place of its own again. The layouts in the toolbar give every session
its own tile. Those that would get too small wait in the bar above, and
**Show all** in that bar brings them back. The palette also has the editor for themes and
colors, the comparison of outputs and the replay of recorded sessions.

## Terminal paste

By default, **any line break** in the clipboard opens an editable preview,
even a single Enter after one command. GigaPuTTY removes trailing line
breaks so the last command stays at the prompt. **Earlier lines can still
run.** Check the destination and edit the text before sending. **Cancel**
or **Esc** discards the paste. Edits leave the clipboard unchanged.

Under **Settings → Mouse and paste**, choose preferences for this profile.

- **Right-click in a terminal** opens the context menu by default.
  **Paste only** reads the clipboard even when text is selected.
  **Copy selection or paste** copies selected text first. In either paste mode,
  **Ctrl + right-click** opens the menu.
  The menu begins with what fits the place you click, see
  [What the menu offers](#what-the-menu-offers).
- **Middle-click** offers **Paste** (default), **Context menu** and **Do nothing**.
  For right-click paste with full menu access on the wheel button, select
  **Paste only** for right-click and **Context menu** for middle-click.
  Hold **Shift** to override a remote program that captures the mouse.
- **Paste preview** offers **Any line break (default)**, **Every paste** and
  **Off except in production**. Production line breaks, broadcasts and
  text with filtered characters still require review.
- **Press Enter at the end of every paste** is off by default. Turn it on
  to send one final Enter after keyboard and mouse pastes, with or without a
  preview. **Even a single command can run immediately.** The Enter goes
  after the closing marker when a shell uses bracketed paste. Empty input
  never submits an existing command. Inserting a command from history or
  choosing **Type it** leaves it at the prompt.

For a one-time review, choose **Paste with preview…** under **More** in the terminal menu
or the command palette. STIG hardening requires review for every paste,
keeps right-click on the menu and disables middle-click and automatic Enter.

### What the menu offers

The terminal menu looks at the text under the pointer. What fits it stands right
below **Copy** and **Paste**. Each entry opens something or answers on the spot.
The menu types no commands and changes nothing on a server.

| Right-click this | The menu offers |
| --- | --- |
| What `kubectl` printed | A shell, logs, files and more in new tiles. See [From the output of `kubectl`](#from-the-output-of-kubectl) |
| A line of `docker ps`, `podman ps`, `nerdctl ps` or `docker compose ps` | **Shell in** the container and **Follow the logs**, each in a new tile, and its published ports |
| An IP address, or the name or host of a saved session, as in a list of LLDP or CDP neighbors | Its saved session, or **Connect to** the address over SSH |
| A web address | **Open the link** and **Copy the link**. In an SSH session, a link to `localhost` opens through the connection. See [Links and ports of a server](#links-and-ports-of-a-server) |
| A listening port in the output of `ss`, `netstat` or `lsof` | That port through SSH |
| A file or folder on an SSH server or in a container, as in the output of `ls`, `find` or `grep` | **Download** and **Show in Files** |
| A MAC address | Its vendor |

Select several lines for more at once: **Vendors of** all MAC addresses in them, or
**Connect to these addresses** in a tile each, up to eight.

Other text adds nothing. **Copy this output** takes the whole answer of the command
under the pointer. Saving and comparing are under **Save and compare**, everything
else is under **More**.

The vendors come from the public list of the IEEE, which is part of the program.
Looking one up sends nothing.

Files are offered only when the folder is known, from the prompt or from the title
that most shells set. Files, ports and containers are offered only for the server of
this connection, not after another `ssh` or in a shell inside a container. Files
open with the rights of the account that signed in, also after `su -` or `sudo -i`.

A tile for a container is a connection of its own and signs in like the first one.
If you became root or another user in the terminal, the tile does the same in the
way you did: with `su`, `sudo` or `doas`. `su` and `sudo` can ask for their password
again in the new tile. It goes to the server only, and GigaPuTTY does not keep it.
Where a script or an alias made you root, the tile uses `sudo` if the server has it
and `su` if not. If it cannot tell how you became another user than root, it offers
no shell and no logs.

Listings of containers are read by their headings, so a `--format` of your own works
if it is a table with the names. File names with blanks are offered only where the
output shows where they end. In tmux, panes side by side get none of these entries.

### When a long command ends

For an upgrade or a long copy, choose **More → Tell me when the output stops** in the
right-click menu and go on with something else. When nothing has come for 10 seconds,
you hear the sound of your system and the title bar of the tile shows **Output
stopped** with the time, until you come back to it. If the tile is not on screen,
its tab or workspace is highlighted instead. If another program is in front,
the button in the Windows taskbar flashes, the icon in the macOS Dock jumps, or your
Linux desktop shows a notification. It does not name the session. Set **Bell** to
**Nothing** in the settings for no sound.

### Links and ports of a server

Jupyter, a development server or an admin page often prints a link such as
`http://localhost:8888/?token=…`. In an SSH session that is the server, not your
computer. **Open the link through SSH**, or **Ctrl** and a click on the link, leads
a local port there and opens the page in your browser. It keeps the port number
where that is possible. The same works for a port in the output of `ss`, `netstat`,
`lsof` or `docker ps`. For a port without web pages, such as a database, the local
address is copied instead.

Each server has an address of its own for that, such as `127.83.12.9`, so that it
does not get the cookies of other pages on `localhost`. A few programs answer only
to `localhost`. The development server of Django shows **Bad Request** until you add
the address to its `ALLOWED_HOSTS`. Or start a **Local tunnel** under
[SSH tunneling](#ssh-tunneling) and open it as `localhost`.

If the server cannot reach the port, GigaPuTTY says so before the browser opens.
The tunnel listens on your computer only and ends with the connection. **SSH
tunneling** lists it, where you can stop it before.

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

## Kubernetes

What runs in a cluster appears in the sidebar, with a folder for each namespace.
`kubectl` does the work. It runs on a server you reach over SSH, or on your own
computer.

1. Choose **Automation → Connection… → Kubernetes**.
2. Under **kubectl runs on**, choose the SSH session of a server that can use
   `kubectl`. Nothing else is needed. The access stays on that server, so your
   computer holds no kubeconfig for it.
3. For a cluster that your own `kubectl` knows, choose **This computer** and the
   cluster. This covers Amazon EKS and Azure AKS. `kubectl` calls `aws` and
   `kubelogin` to sign in, as it does in a terminal.
4. Choose **Connect**.

| Do this | To get this |
| --- | --- |
| Double-click a workload | A shell in a pod that runs. Closing the tab also ends the shell in the pod |
| Right-click, **Follow the logs** | The logs of all its pods, each line with the end of the pod's name. New pods join by themselves after a rollout, a restart or a change of scale |
| Right-click, **Logs before the crash** | What the container that crashed last wrote until then, and how it ended, such as out of memory. It finds the pod and the container by itself |
| Right-click, **Open a port…** | An address on your computer that leads to a service inside the cluster. It ends with its tab |
| Right-click, **Check for problems** | Why its pods are not ready, in one window. See below |
| Right-click, **What changed last** | The last two versions of the workload, side by side in Compare |
| Open the **Files** pane in a shell tab | The files of the container. Upload and download as over SFTP |

### From the output of `kubectl`

Right-click what `kubectl` printed in a terminal. The menu offers what fits the
line, and nothing where there is no Kubernetes output.

| Right-click this | The menu offers |
| --- | --- |
| A pod in a list, in events or anywhere in the text | **Shell in** a new tile, **Follow the logs** and **Files of** the container. A pod that restarted or failed also has **Logs before the crash** |
| A pod or workload that is not ready | **Why it is not ready** |
| A deployment, stateful set or daemon set | The same for one of its pods, or the logs of all of them. **What changed last** compares the last two versions |
| A service | **Open port** for each TCP port in the list |
| An ingress | Its web addresses |
| A secret | **Show the values**, decoded, each one hidden until you choose **Show** |
| A node | **Connect to** it over SSH, with its saved session if there is one |
| Several selected lines | A tile for each, up to eight |
| A line in a log tab | A shell in the pod that wrote it |

**Why it is not ready** brings together what otherwise takes `get`, `describe`,
`get events` and `logs --previous`: why a pod cannot be scheduled, which image,
config map or secret is missing, which probe fails, how a container ended and
the last lines it wrote. Pods with the same trouble are listed once. **Copy**
takes the text for a ticket.

This works in an SSH session, a local shell, WSL and a tab of a cluster. No setup
under **Connection…** is needed. GigaPuTTY looks up the name first, so a tile only
opens for something that the cluster has. If you went on to another server with
`ssh` or set `KUBECONFIG` by hand in the terminal, it asks before it opens a name
that two clusters can have.

If `kubectl` needs the password of `sudo` or of `su`, a shell and the logs still
open, and the tile asks for it. The other entries need a `kubectl` that works for
the account without a password. The message says so and what is missing.

`kubectl logs --follow` by itself stays with the pods that were there when it
started. A log tab reads up to ten pods at once. Logs and ports take no input.

Each session stays with its cluster when somebody switches the current one in a
terminal. Mark the SSH session as production and its workloads are marked too.
For k3s, choose `sudo k3s kubectl` as the program, or give the account a
kubeconfig of its own. `sudo` must not ask for a password there.

A shell and the Files pane need `sh` in the container. If an image has none, the
tile says so and offers **Open one beside it…**. `kubectl debug` then adds a
temporary container to the pod that sees the processes and files of the first
one. The image is `busybox:stable`, or the one you enter, which is remembered.
The cluster lists that container until the pod is replaced and records its
session in the log of the container, so type no passwords there. GigaPuTTY has no list of pods, no editor for manifests and no charts of a
cluster, because `kubectl` in the SSH session does that as well or better. Use it
there for a sidecar too.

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

**Editing remote text.** Choose **Edit…** for a
regular UTF-8 file up to 2 MiB. On SFTP servers with atomic replacement,
GigaPuTTY writes and verifies a temporary file, checks the original again
and replaces it. This creates a new file, which can affect hard links and
custom permissions. Avoid concurrent edits. Reopening the connection
requires reloading the file.

FTP, FTPS and some SFTP servers require **Save in place**. Make your own
backup first. A full drive or dropped connection can leave the file empty.
STIG mode blocks this option. See [remote editing risks](SECURITY.md#file-transfers-and-local-servers).

**Copying folders and files over SFTP and FTP.** Downloads start in a new
temporary file under the chosen folder. An interrupted download starts over.
Uploads can reuse a partial file only when its source, destination and metadata
match and the saved bytes match the source prefix. The client reads back the
staged file to verify its contents before renaming it. This adds network traffic
and requires read access on upload destinations. The folder copier skips
symbolic links. If you pick a link to a file for a download, you get the file.

If a server refuses to replace an existing file, the client keeps the original.
Choose another name or use **Keep both**. FTP cannot reserve a name atomically.
Avoid concurrent writers to the same FTP folder. On local filesystems without
hard links, saving without replacement may fail safely.

**Server passwords.** Generated transfer commands leave passwords out of
URLs so terminal history and macros do not capture them. Copy the password
separately from the running server and supply it at the client's password
prompt. A client that cannot prompt may need separate credential setup.

**Limits for local servers.** By default each run can receive 10 GiB.
Choose a different allowance before starting the server. Check the remaining
allowance in **Servers on this computer**. Failed sign-ins from one IP address
can temporarily block other clients sharing that address. Syslog rotates up
to five 50 MiB files per sender. Those files are plain text in the folder
you choose. Protect that folder separately.

A failure to write one sender’s file stops recording for that sender. The
shared receive limit still applies to the whole server.

**Legacy SCP.** For an older device on a trusted maintenance network, choose
a specific listening address, enable **Allow legacy SSH for one device** and
enter the device's IP address. This admits older algorithms for up to 15
minutes. Use a temporary password. The option requires permission to use
obsolete encryption. STIG hardening disables local servers entirely.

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

**Upgrading from v0.1.5 or earlier?** Close GigaPuTTY and back up the
entire data folder, including `profile.key` if present, before signing in.
Keep the folder in its original location. Opening **Original profile**
upgrades it in place. Older versions cannot open the upgraded profile.
To move a local profile later, [export a portable copy](#portable-profiles).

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
EGL graphics drivers. Local users need an unlocked Secret Service keyring.
Portable profiles work without that service. Minimal servers, musl and older glibc versions are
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

GigaPuTTY includes the full text offline in **Settings → License**
and in `LICENSE` alongside the packaged README. Third-party code, fonts
and libraries keep their own licenses. See `LICENSES.txt` in the distribution
and the notices alongside those components in the source tree.

## Where things are kept

Portable builds use `gigaputty-data` beside the program. DEB and RPM
launchers use `$XDG_CONFIG_HOME/gigaputty` or `~/.config/gigaputty`.
`-dir` overrides `GIGAPUTTY_HOME`, which overrides the default. Use a
dedicated, writable folder. One desktop window owns the storage area at
a time. The active user's folder appears in Settings.

### Local users

<!-- web -->
The [profile guide](docs/profiles.md) shows these steps with pictures.
<!-- /web -->

On first launch choose **Create user**. The name is a label for the sign-in
list and can be anything. Your account name is filled in. Choose a
[security preset](#internal-security-presets) next to it. Enter a master
passphrase twice, or leave it empty to open the profile without one after a
confirmation. STIG hardening needs a passphrase.

From then on the sign-in window lists all profiles of this computer at the left,
each with its name and security preset. A shield marks STIG hardening and an
open lock a profile without a passphrase. Click one or move with the arrow
keys, then sign in. **New user…** below the list adds another local user. A
portable profile has its name and preset there once you have opened it on this
computer. Before that the list shows its ID, as nothing else can be read
without the passphrase.

Each user has their own settings, idle timeout, connections, saved
credentials, buttons, scripts, automation, security preset, workspaces,
theme, host trust and history. The top bar identifies the active user when
space permits. Click the shield or open **Settings → Profile security**. Use
**Switch user…** there or through **Alt+X** to end the current workspace and
return to sign-in.

To change your display name in place, sign in and choose **Settings →
Profile security → Rename profile…** or find **Rename profile** with
**Alt+X**. Any name works that no other profile has. Local profiles show the
new name at the next sign-in. For a portable profile, confirm your current
passphrase to update the encrypted name. Its portable ID stays the same.
Renaming leaves the folder, saved credentials, settings and live sessions
in place.

| Sign-in choice | What opens the profile | Idle sign-out |
| --- | --- | --- |
| Master passphrase | Select the user and enter their passphrase. This also unlocks the password vault. | 15 minutes by default |
| Portable profile | Select the portable ID and enter its passphrase. Works offline without a local key service. | 15 minutes by default |
| Insecure sign-in | Select the user and choose **Open profile**. Anyone who can do that can use its saved credentials. | Never by default |
| STIG hardening in a protected profile | The selected user must have a qualifying passphrase. | 10 minutes, enforced |

**Open a profile at the start.** A profile without a passphrase can open
without the sign-in window. Turn on **Open this profile when GigaPuTTY
starts** when you create it, at sign-in or in **Profile security**. It starts
turned on for your first profile. One profile at a time can have it. **Switch
user…** and idle sign-out still lead to the sign-in window, and so does
starting GigaPuTTY with `-profile-setup`. Setting a master passphrase turns
it off.

All sign-in choices encrypt saved data. To add a passphrase to an insecure
user, choose **Set master passphrase…** in **Profile security**. Each user
can set **Sign out after inactivity** to 1, 5, 15, 30 or 60 minutes or
**Never**, subject to their security preset.

**Idle sign-out** ends connections, transfers, servers and jobs, releases
the user's key and returns to sign-in with that user selected. A countdown
appears during the last minute, or the last 15 seconds with a timeout of one
minute. Move the mouse or press a key to stay. The sign-in window then says
when and why you were signed out. Choose another user or sign back in. Unsaved edits may be lost. Terminal output does not
extend the timer. An insecure user's timeout ends the workspace but anyone
can open it again.

**Manual lock.** In a protected profile press **Ctrl+Shift+L** (**Cmd+Shift+L**
on macOS) or choose **Lock now**. This works with **Never** selected.
Ordinarily, sessions and transfers can continue while the workspace is
hidden. The idle timer keeps running through a manual lock. Interactive
input, new local API requests and credential access are
blocked, and GigaPuTTY clears temporary logins. The profile key stays in
memory for background work. Unlock with the current passphrase or use
**Switch user…** to close the workspace. STIG hardening signs out on
manual lock too.

### Portable profiles

**Run directly from a drive.** Turn on **Portable profile** when creating
a user and choose a strong master passphrase. Use a private writable drive.
Sign in once, open **Settings → Profile security** and note the short
portable ID and folder. A computer that has not opened the profile yet lists
it by this ID, because your name is encrypted. After the first sign-in it lists
the name and security preset. It keeps them in the key storage of your account
on that computer, not in the folder. After using a computer that is not yours,
delete that entry there. Its service is `GigaPuTTY` and its account is
`portable-` followed by the ID, for example `portable-664333A3`. The ID is
public and changes with the passphrase.

Quit GigaPuTTY before unplugging, moving or copying the folder. Carry the
program and `gigaputty-data` together, or put just the selected user's
folder under `local-users/` in the destination's data directory. You can
also launch GigaPuTTY with `-dir` pointing at a standalone portable folder
containing `profile.key`. Use a build for the destination platform. Avoid
simultaneous access to the same folder. A live portable profile saves
changes back to the drive.

**Move an existing user or make a backup.**

1. Save edits, finish transfers and close live connections. Choose
   **Settings → Profile security → Export portable profile…** and a private
   destination outside the profile. GigaPuTTY creates a new folder there.
2. Enter your master passphrase. The copy uses that passphrase. Insecure
   users must choose a passphrase for the copy. The original stays unchanged.
3. Move the entire exported folder. To keep it portable, use the drive
   instructions above. To bind it to the destination computer, choose
   **Import profile…** at sign-in, select the folder, choose a new local
   profile name and enter the portable passphrase. Sign in with that same
   passphrase. Check the new user before deleting any copy.

Export and import create fresh encryption keys for the profile, vault and
saved command history. Each copy includes the selected user's stored login
and enable passwords, automation credentials, buttons, scripts, managed
recordings, configuration captures, trust records, preferences and security
preset. Treat it as a credential backup. Export is unavailable when policy
blocks saved passwords or command history. Use **Encrypted sync** for
sharing selected settings with someone else.

Temporary credentials, running jobs, pending plans, file-server shares,
external files, Python environments and software installed on the computer
stay behind. Review absolute paths, tools, keys, serial ports and host
trust on the new computer. Only open profiles from a trusted source.

**Portable copies are independent.** Anyone with a copy and its passphrase
can open it. Deleting it and changing the passphrase affect only the selected folder.
Older copies of `profile.key` can still unlock matching encrypted data.
No recovery service exists. Protect the drive, the passphrase and backups.

### Protecting your profile

**Choosing a new passphrase.** A new passphrase needs at least 15 characters
with an uppercase letter, a lowercase letter, a number and a symbol. That is
also enough for STIG hardening, so you can turn it on later without changing
the passphrase. The dialogs show what is still missing while you type.

Words, names, dates and spaces are allowed. A space does not count as a
symbol. When a passphrase looks easy to guess, the dialog says why and lets
you use it. This check works offline and never shows any part of the text.

These rules apply when you set or change a passphrase and when you write a
file for encrypted sync. They are not checked when you open something.

**What stays encrypted or temporary**

| Data | Handling |
| --- | --- |
| Display names and the name of the security preset | Sealed on disk. Shown at sign-in for local users. For a portable user, a computer where it was opened keeps them in the key storage of the account. Another one shows the ID. |
| Session usernames, notes, addresses, button commands, macros, snippets, automation definitions and login steps | Encrypted in the selected user's profile. Literal secrets in commands remain visible to that user. |
| Saved login, enable and proxy passwords, one-time code seeds and automation tokens | Encrypted vault entries under a separate random key protected by this user's profile key |
| Prompted credentials used once, temporary login caches and unsaved edits | Held in memory while needed. Lock, tab closure or sign-out clears temporary logins. No guarantee of immediate removal from all process memory. |
| Command history | Configurable per user. Persistent history uses encrypted storage. |
| User exports, downloads, file-server shares, shell history and external tools | Separate files or systems. These can contain readable secrets. |

### Passwords in buttons

**Terminal macros cannot type a saved password from the vault.** Keep secrets
out of button text and selections. A literal password that passes the checks
can still appear in the editor and be sent to a device. A button that runs
a script or web request can perform other actions, including sending a
request with its own saved credentials. Review the action and destination.

- **Recognized password patterns** block saving or sending text in buttons,
  snippets, triggers and script macros. The check covers common commands,
  options and addresses such as `username bob secret …`. It cannot recognize
  every password.
- Terminal buttons have no tag to insert **saved passwords** or the **clipboard**.
- **`enable\r` is the Enable button.** Type the password in the terminal when the
  device asks. A macro can wait for you: `enable\r{{wait 60:#$}}terminal length 0\r`.
- **`{{?!Label}}`** asks you for something secret each time, with hidden input, and
  does not keep it. It is sent only when the device asks for a password and hides
  the answer. In a command, at a prompt or at a question that GigaPuTTY does not
  recognize, the macro stops and nothing is sent.

`{{password}}` and `{{enable}}` exist only in the **sign-in steps** of a session,
which answer the login of a Telnet or serial device. They follow the same rule
and are sent only to a hidden question. Over Telnet and serial lines they are not
encrypted on the way. STIG hardening turns sign-in steps off.

### Encryption on disk

GigaPuTTY converts its existing profile records,
including the items above, then protects new writes. This includes files
under `logs/` and `configurations/` and `.py` and `.js` files under `scripts/`.
Keep unrelated files outside those folders. New session logs, recordings
and configuration captures are encrypted even when saved elsewhere. Earlier
external files are left alone. Choose a new name for any readable log you
previously appended to. Use the player, Compare and the script editor while
unlocked. **Settings → Profile security → Export readable copy** makes a new
unencrypted log, recording, configuration or script outside the profile.

If an encrypted log ends partway through a
record, the same export action can save its verified entries in a separate
**incomplete** text file. The original stays untouched. Choose a new log
name to continue recording. See [recovery limits](SECURITY.md#logs-and-command-history).

For each managed document, Go's Hybrid Public Key Encryption (HPKE) combines
ML-KEM-1024 and P-384. HKDF-SHA-384 derives key material for AES-256-GCM,
which encrypts and authenticates the contents. The vault and streaming logs
use their own random keys protected by the same hybrid scheme. They use
XChaCha20-Poly1305 for individual entries and log records. Restoring a
complete older file or removing whole records from the end of a log can
go undetected.

Where a master passphrase is used, Argon2id (256 MiB, three passes, four
lanes) derives a key that protects the private profile key with
XChaCha20-Poly1305. Choose a long, unique passphrase, especially for
portable profiles.

**Local keys and recovery.** Each new local user gets an opaque subfolder
under `local-users/` and an independent randomly generated key. The private
profile key in `profile.key` is sealed with a separate, random 256-bit
secret managed by GigaPuTTY using Windows Credential Manager, macOS Keychain
or a Linux Secret Service keyring. A master passphrase adds a second
wrapping layer. GigaPuTTY never saves that passphrase. The display name and
the name of the security preset are protected separately so the chooser does
not have to unlock a workspace.

The protected secret is scoped to the original folder and local sign-in.
Copying the program and folder does not transfer it. Moving the profile or
losing the local secret can permanently block access, even with the right
passphrase. Keep the original folder in place when updating the executable.
Changing or adding a passphrase retires the previous wrapping secret.
Older local copies of `profile.key` will no longer work. Export a portable
profile before you move or delete it if you need a recoverable backup.

A program running as the same system user may be able to access local key
storage. A compromised computer or unlocked app can expose secrets. These
profiles do not sandbox untrusted scripts or other programs. For mutually
untrusted users, use separate operating system accounts and file permissions.
If persistent key protection fails, GigaPuTTY offers an isolated **Temporary
workspace…** whose key exists only in memory. Nothing from that workspace
can be reopened after exit.

**Upgrading from a single profile.** The previous folder appears as
**Original profile**. Opening it upgrades the key or converts managed
records in place. An existing separate vault may require its old passphrase
once. Back up and protect existing data first. Keep the original location and
key if conversion pauses. Earlier releases cannot open the upgraded profile.
Previously made backups may still be readable under their original protection.

**Limits.** File names, sizes and timestamps remain visible. Encryption cannot
erase old copies, filesystem snapshots or backups, protect the unlocked
process, or cover clipboard history, swap, crash dumps, shell history, CSV
and other deliberate exports, downloads, file shares, external scripts, Python
environments or files written by other tools. Protect private SSH key files
with their own passphrases. Use full-disk encryption as well. Prefer credential
references or prompts to embedding passwords in commands. A terminal or
remote device may record what you send.

**Delete a profile.** At sign-in choose the profile and **Delete profile…**.
From the workspace choose **Settings → Profile security → Delete profile…**.
Review the name and folder, type `DELETE` and click **Delete profile**.
Anyone with access to sign-in can do this without the previous password.
Deleting removes the profile from the list, its sealed key file and any local wrapping
secret for this location. It removes all user files including hidden files,
unrelated additions, logs, scripts, subfolders, private keys and local
shares inside that user's directory. The original single profile reserves
`local-users/` for the others and keeps the active window lock. Files linked
outside the folder and other users' keys and data stay in place.

Afterwards choose another profile or create one. Local copies
and external files that depend on a destroyed key may become unreadable.
Separate portable copies retain their own passphrase protection.
If the deletion is interrupted, delete the profile again to finish it. Ordinary deletion cannot scrub
backups, snapshots or old blocks on storage media.

### Internal security presets

Choose a preset when you create a user. It applies from the first workspace on.
To change it later, choose **Profile security → Change security preset…**. The
workspace closes before the new restrictions take effect. Administrator rules
always apply to every user.

- **Default** uses the user's normal settings.
- **Custom** lets that user disable features. **Temporary credentials only**
  blocks stored credentials and command history while retaining existing
  encrypted records for when the user switches back.
- **STIG hardening** enforces stricter interactive use. It requires a master
  passphrase that meets the rules above. It limits connections to SSH-2, SCP,
  SFTP and serial, requires trusted hosts for SSH (known in advance through
  `.ssh/known_hosts` in your home folder or an SSH authority) and uses modern
  algorithms by default. TFTP, FTP, FTPS, Telnet, SSH-1, raw TCP, rlogin and
  X/Y/ZMODEM are blocked. Use SFTP or SCP on a modern SSH connection for file
  transfers. Serial consoles remain available for hands-on recovery. Use a
  trusted cable and console. The preset also blocks proxies, jump hosts, SSH
  agent use and forwarding, local shells and servers, saved credentials,
  automatic login steps, scripts, automation, the API, broadcasting input,
  terminal links, session CSV export, settings sync, command recording,
  device history requests, tab restoration, logging and session recording.
  **Ctrl+F5** can still jump to recent terminal locations without reading
  command text. Pasting requires confirmation.
  Buttons, macros and snippets work when you start them. See
  [passwords in buttons](#passwords-in-buttons).

**Maintaining an older device.** For an upgrade or replacement, open
**Quick connect** with **Alt+Q**, choose **SSH** and enable **Request a
one-time SSH maintenance exception**. Use a trusted maintenance network.
The device must already have a verified host key at that address and port.
If administrator policy disables obsolete encryption, the option is unavailable.

GigaPuTTY tries modern SSH first. Only when negotiation fails does it offer
the specific older algorithms the device needs. Review the host and list,
then choose **Allow once** or **Do not connect**. The request comes before
the server proves its identity. Host key verification still runs before
authentication. Older encryption can expose passwords and traffic. A weak
connection is marked **Maintenance · weak SSH** and is for terminal use
only. Disconnect when finished. Reconnecting requires modern SSH again.
No approval is saved. SSH-1 and unencrypted protocols stay disabled.

This is a local hardening preset. DoD compliance also depends on deployment,
identity, audit and validated cryptography. See the
[control mapping and limitations](docs/security.md).

**Settings → Storage** shows what is kept, how large it is, and empties it.
Use **Delete profile…** to remove a profile and its local wrapping key.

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
macros and inventory commands. On a non-production device a matching output
trigger can send a fixed reply automatically. Dynamic replies, scripts and
production sends through triggers require approval. Review agent forwarding
and certificate prompts separately.

**Local shells.** Each triggered reply and each
**After sign-in** step asks first. **Show saved macro** reveals the template
before substitution. **Send once** approves just that macro in the named
shell. Declining a sign-in step stops the remaining steps. Private tabs skip
reply and script triggers. Network keepalives never type into local shells.

**Local API.**
Only enable the loopback API with the capabilities a caller needs. Protect
its bearer token and rotate it if exposed. Closing a production tab through the
API requires approval. Reading its output requires separate approval, which
expires on reconnect, reclassification or token rotation. Stop file servers
when done and limit the shared folder and listening address.

**Ansible check mode can change devices.** Tasks may override check mode.
Production and all-host runs require approval even in check mode. Select hosts
from the inventory. GigaPuTTY checks for group names and missing hosts before
starting a restricted run. For command-line playbooks it also checks the
output of `--list-hosts`. If the inventory is unavailable, restore access
and refresh it. Choosing all hosts broadens the scope.

Review the playbook for delegated tasks and inventory changes. A host limit
does not restrict where a task can delegate work. If AWX ignores a limit or
check mode, GigaPuTTY requests cancellation and checks the job status. Check
the job number in the controller immediately if cancellation fails or remains
unconfirmed. Even confirmed cancellation cannot undo completed tasks.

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
   Enter and repeat a file passphrase, choose a local or shared `.gpsync`
   file, review and write it. A new file follows the rules for a new
   passphrase. Replacing a file requires its present one. On the other computer, select Import, review and apply.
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

Open **Ctrl+F5 → This session**. Select a row to jump to the original
line in the terminal. **Put at the prompt** inserts a visible command for
review without pressing Enter. Repeated commands have separate locations.
Paging through output with Space, Enter or Q should leave the list unchanged.

- GigaPuTTY recognizes fixed commands shipped with the button bars and
  common network, shell and PowerShell commands. For example, `show route`
  and `show interfaces ge-0/0/1 extensive` can appear in full.
- The list omits login replies, prompt text, account names, directories and
  raw device errors. Sensitive, incomplete and unknown commands appear as
  **COMMAND HIDDEN**. Where only the verb is recognized, a label such as
  `show …` hides the arguments. Neither kind can be copied, searched by the
  hidden text, or placed at the prompt. **Copy visible commands** skips both.
- A jump can reveal whatever the terminal originally displayed. It does
  not automatically select hidden text. When the original line leaves
  scrollback, the link expires. A retained device command can still be
  reused. Shell entries expire with their output. Earlier visits and
  imported device lists have no link to this terminal.
- **STIG hardening** keeps command collection and device queries disabled.
  The native terminal can show up to 40 recent **COMMAND HIDDEN** locations
  using its existing in-memory row numbers. The trash button clears those
  locations. Private sessions and administrator policy can disable them.
- **On the device → Ask the device** fetches and filters a list over the
  current connection. Review the proposed command before sending it.
  GigaPuTTY discards interrupted responses. If the prompt never returns,
  reconnect to resume safely.

History filtering is separate from the terminal and session logging. A device
can echo sensitive text or store its own history. A secret entered as a valid
command can be indistinguishable from that command. Use **Not at all** for
sessions where no commands should be collected.

- **Until the session is closed.** This is the default. They are encrypted in
  memory (XChaCha20-Poly1305) with a key for each session. The app skips saving
  this history to disk. A reconnect keeps it. Closing the tab drops the key.
- **Between sessions.** They are also saved on disk using hybrid HPKE
  with ML-KEM-1024, P-384, HKDF-SHA-384 and AES-256-GCM. This option
  is for saved sessions. The history key unlocks with your encrypted profile.
  The temporary-credentials preset disables saved history. New saves and
  portable exports contain filtered entries. Older encrypted histories are
  filtered when read. Purge old history to remove the original records.
- **Not at all.** The app skips collecting command history for that tab.

The trash button of the pane purges the commands of a session, and **Settings →
Terminal → Purge all** those of every session. You can also clear the visible output. It cannot erase copies
made by scripts, external programs, other computers or the device itself.
Scrollback is readable in process memory. Hibernation, crash dumps, swap and
backups can retain sensitive data. Encrypt the disk and restrict profile access.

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

When a trusted key changes, the connection stops before sign-in and no
password is sent. The dialog shows the old and the new key below each other.
**Do not connect** is the default. If you replaced, reset or reinstalled the
device, or its owner confirmed the new key, switch on **I know why this key
changed**. Then choose **Replace old key** to save the new one, or **Connect
once** to leave your saved keys as they are. **How to check the new key** shows
where to find the fingerprint on the device. Nothing has to be copied or typed.

The list of saved keys is encrypted with your profile. A replacement is written
in one step, and only if the list did not change while the dialog was open.

If the server hangs up while you check, GigaPuTTY connects again without asking
about the same key twice. If several tabs ask about the same key, saving it in one of
them answers all. A tile that you open from a session with **Connect once** does
not ask again. STIG hardening refuses changed keys.

The old key can also come from your `~/.ssh/known_hosts`, which GigaPuTTY reads but
never changes. Then **Trust new key** saves the new one in your profile, and the old
one stays trusted until you remove it from that file. The dialog shows the command.

## Reviewing and blocking SSH keys

Open **Settings → Known hosts** or choose **Known hosts** from connection
security to put the current device first. Click a row to see and copy its
full SHA-256 fingerprint. Verify it with the device owner over a separate
trusted channel.

- **Saved keys** lists entries created by **Trust and connect**, imports
  and trusted SSH authorities. When a device gets a replacement key,
  **Delete** removes just the old entry, including any aliases on that row.
  Reconnecting asks you to verify the device unless another trust source
  accepts it. **Forget all** covers every saved server entry, including
  hidden results. Optionally include SSH authorities. Blocks are kept.
- **Connected only** shows one-time connections and keys verified by
  OpenSSH, SSH CA or X.509 while the session is open. There is no saved
  device entry here to delete. Manage external OpenSSH trust in your own
  `~/.ssh/known_hosts` file.
- **Revoke** blocks a key at every address in this profile. Review the
  affected entries, add an optional reason and confirm. This removes all
  local grants for that key. Blocking an SSH authority also blocks the
  certificates it signs. Close existing connections separately.
- **Revocation list** shows local blocks. Use **Paste keys** or **Import
  file** for full SHA-256 fingerprints, OpenSSH public keys or
  `known_hosts` lines, one per line. Ordinary trust entries and authorities
  start unchecked. Check the preview and confirm the keys you want to block.
  You can also block a key directly at the SSH trust prompt.

Search by host, fingerprint or reason and filter by key type. Check rows
individually or choose **Select shown**. Narrowing the filter clears hidden
selections. In the revocation list, you can copy selected fingerprints,
export them as plain text outside STIG mode, or remove selected blocks.
Fingerprint-only blocks require GigaPuTTY v0.1.15 or later.

If a revocation stops a connection, **SSH connection blocked** identifies
the device, fingerprint and source of the block. Choose **Review block** to
inspect the exact profile entry, then **Remove block** if you verified that
the block was a mistake. **Close** leaves the block in place. Reconnect
manually and verify any new trust prompt. An external `~/.ssh/known_hosts`
block has to be resolved outside GigaPuTTY.

See [SSH host key revocation](docs/security.md#ssh-host-key-revocation)
for scope and recovery.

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
depend on the lists and policy you configure. Choose **Reload lists** after
replacing a local list. Review the issuer, host and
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

`term.run(command)` waits for a recognized shell or device prompt before
sending the first command. It waits again if the prompt changes. This
helps avoid sending commands during login or at a password prompt.
For a custom prompt, first wait for the terminal to be ready with
`term.waitFor` in JavaScript or `term.wait_for` in Python. Then use
`term.run(command, prompt, seconds)`. An explicit prompt sends the command
immediately and matches the end of its output. After a timeout, check the
terminal before retrying because the command may have run.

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
`bash build/linux-packages.sh dist/gigaputty-0.1.20-linux-amd64.tar.gz` with
the archive you just built. For an offline rebuild, populate the Go
module cache and install the platform build tools first. For example, run
`GOTOOLCHAIN=local GOPROXY=off go run ./internal/pack -os windows -arch amd64`.
These build inputs are unnecessary on the computer running the archive.

The earlier web interface remains a development and compatibility fixture
for `cmd/devserver`. Its Node tooling, browser tests and web assets are
separate from the native executable and portable archives.

## Contributions

Thanks to [DragonDrew](https://github.com/DragonDrew) for
[PR #14](https://github.com/argentumseven/gigaputty/pull/14), including
per-device syslog recording, session fault isolation, Windows certificate
test cleanup, parallel build checks and regression tests. The PR also
identified issues with partial logs, remote saves, Quick Connect warnings
and automation output that informed the revised implementations.

## Publishing a release

Follow the [maintainer guide](docs/publishing.md) to validate a commit, push
it to `main` and publish a version. The [build workflow](.github/workflows/build.yml)
requires a successful build of the same commit on `main` and reruns the
platform and window checks for the tag. GitHub Actions signs the build
provenance using its short-lived identity. Branch pushes never publish a release.
