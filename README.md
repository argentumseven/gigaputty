# GigaPuTTY

A terminal for people who look after networks, Linux and Windows: SSH, telnet,
serial and more in tiles, output colored by rules, and buttons that do work.

GigaPuTTY is a separate project. It is not affiliated with PuTTY or its
developers, and not endorsed by them.

## No network needed

The program contacts only what you connect to. It looks for no updates, sends
nothing about its use, and downloads nothing. Fonts, rules, themes and help are
inside.

On Windows the window is drawn by a web view, which is a whole browser and would
look for updates of its own parts. It is started without a way to any network:
no name and no address leads anywhere for it. Every build starts the finished
program on Windows and fails when it or its web view contacts anything. The
WebView2 Runtime itself belongs to Windows and is updated by Windows.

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
before you unpack it. `sbom.cdx.json`
lists every part of the program with its version, and `LICENSES.txt` has their
licenses.

## Where things are kept

Settings, sessions, rules and the vault are in one folder. Settings shows it at
the bottom:

- Windows: `%AppData%\GigaPuTTY`
- Linux: `~/.config/GigaPuTTY`
- macOS: `~/Library/Application Support/GigaPuTTY`

For a portable copy, make a folder named `gigaputty-data` next to the program.
Then everything stays in there.

Passwords are only saved when you say so, in `vault.json`. It is encrypted with
a passphrase, with a key in the credential store of the system, or with both.

Settings, *Storage* lists all that is kept, with its size and how long it stays:

| What | Limit |
| --- | --- |
| Logs of sessions | none, or deleted after a time that you choose in *Logs* |
| Saved configurations | they are yours, in the folder that you choose |
| Activity log of other tools | 4 MB, then the oldest goes |
| Reports of crashes | the last five |
| Recently opened | the last 30 sessions, and 30 addresses that are not saved, without passwords |
| Known hosts, authorities, passwords, sessions | until you remove them; a password goes with its session |
| Files of the web view, on Windows | its cache is limited, and it can be emptied |
| Outputs kept to compare them | in memory only, the last 20, until the program ends |
| Commands of devices | in memory until the session is closed; on disk, encrypted, only when you choose that, until you purge them |
| Command history of a device | not kept: it is asked from the device, and gone when the pane closes |

What a playbook or a plan returned is only kept in memory until the program ends,
because it may have anything in it. Runs of a controller or a Terraform server
are read from there. A plan that was made on the command line waits in a file for
its owner alone, which is removed when the plan is applied or discarded, or when
the program ends.

Revocation lists, key files and downloads are yours. They are used where they
are, and no copy is made. To remove every trace, delete the folder above and the
one with the logs.

## Command history

`Ctrl+F5` opens a pane that searches the commands of a session. Every command
comes with its user, its level and its place in the configuration, such as
`interface Gi1/0/3`, so a search for `shut 1/0/3` finds that shutdown. One click
goes to its output. Nothing is run from there: a command is only put at the
prompt.

*This session* has the commands that were typed since the session was opened. They
are remembered for devices that keep no history or have it turned off, on SSH,
telnet and serial lines alike. Linux and Windows have a longer list of their own,
so for a shell only those are here whose output is still in the window. *On the
device* types a command such as `show history` into the session when you press
the button, never by itself. It opens no other connection.

How long they are kept is chosen in the settings, for one session or for all:

- **Until the session is closed.** This is the default. They are encrypted in
  memory (XChaCha20-Poly1305) with a key of their own for each session, and never
  on disk. A reconnect keeps them. Closing the session destroys them with the key.
- **Between sessions.** They are also saved on disk, encrypted with ML-KEM-1024
  and P-384 together, HKDF-SHA384 and AES-256-GCM (RFC 9180), so a quantum
  computer does not open them either. The key is in the vault, so reading them
  needs the vault. This is for saved sessions, and asks for a vault if there is
  none.
- **Not at all.** Nothing is remembered.

*Purge* destroys the commands of a session at once, in memory and on disk, and
the output in the window too if you want that. Scripts and other programs have no
way to read them.

What this cannot do: the output in the window has the commands in it as well, and
that is not encrypted in memory. The key is in the memory of the same program.
The system is asked to keep it out of the swap file, and on Linux out of crash
dumps. A computer that hibernates writes all of its memory to disk, so encrypt that disk.
A deleted file can leave traces on an SSD or in a backup, which nobody can read
without the key.

A history often has passwords and keys in it. The answer of the device appears
only in the pane: not in the terminal, the log of the session, scripts, or any
file. Two things are outside of the program: the device may write down that it
was asked, and what you copy is in the clipboard.

If an answer does not end, it is stopped, and what came is shown in the terminal
so that you see what the device is doing. It still stays out of the log.

## Consoles

A serial line, or the port of a terminal server, loses characters when a text
comes faster than the device takes it: letters go missing, or two lines become
one. So a longer text goes to a console with care. A line is only sent off when
all of it has come back as it was sent, and the next one when the device is ready
for it. This works for commands, certificates and keys, and for macros and
scripts as well as for pasting.

- When a line does not come back whole, Enter is not sent, and you see what was
  sent and what came. You can erase it and send it again, send it off as it is,
  or stop.
- At the end it says whether all lines came back, and which ones the device has
  refused. A device that shows nothing of what it gets is sent the text slowly,
  and then it says that nobody knows whether it arrived.
- Keys do not get through meanwhile, because they would end up in the middle of a
  line. `Ctrl+C` stops it.
- When a command takes long, it waits up to 30 seconds for the next prompt.

The settings and every session have a choice of their own: with care, with fixed
pauses, or all at once. The window before a paste has it too.

## Certificates and smart cards

X.509 certificates work in both directions, as written in RFC 6187.

**You to a server.** The session names a certificate: from the store of Windows,
where those of smart cards and YubiKeys (PIV) are, or a PEM file next to a key
file. The private key stays where it is. A session can insist on the certificate,
or also offer the plain key. A login that many sessions share can name one too.

The reader belongs to the computer on which GigaPuTTY runs, and Windows talks to
the card. Nothing of USB goes to the server, which only gets a signature that
the card has made. If GigaPuTTY itself runs on a remote desktop, the smart card
redirection of that remote desktop has to be on. On Linux and macOS a card works
through a key agent that holds it, for example after `ssh-add -s` with the
library of the card.

**A server to you.** Settings, *Certificates* has the authorities that you trust.
A server passes without a question when the chain to such an authority, the
names, the dates and the purpose are right. Everything is checked with files on
this computer: authorities in PEM, DER or P7B, and revocation lists in a file or
a folder that something else keeps up to date. A revoked certificate is refused.
When the lists cannot be read, or one is required and none is current, no
certificate is trusted.

The algorithms are `x509v3-ecdsa-sha2-nistp256`, `-nistp384`, `-nistp521`,
`x509v3-rsa2048-sha256`, and `x509v3-ssh-rsa` with old devices. There is no
standard for Ed25519 certificates in SSH.

## Security keys

Keys on a FIDO2 or U2F security key, such as a YubiKey, work without a key
agent. Settings, *SSH keys* makes one, and files made by
`ssh-keygen -t ed25519-sk` or `-t ecdsa-sk` work as they are. The private key
stays in the device. A file only names it.

- `ed25519-sk` is the better choice. Devices that do not know it take `ecdsa-sk`.
- With *Ask for the PIN* every use needs the PIN and a touch, and servers can
  insist on both. The PIN is never saved.
- `id_ed25519_sk` and `id_ecdsa_sk` in `~/.ssh` are found by themselves. A
  session can name other files. When the device is not at hand, the other keys
  and the password are still tried.
- The server needs OpenSSH 8.2 or something else that knows these keys.

Windows 10 1903 and later has all that it takes, and shows its own window for
the PIN and the touch. Linux and macOS need the library `libfido2`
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
| `insecureProtocols` | telnet, rlogin, raw, FTP without TLS and SSH 1 |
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

The archive is in `dist`. Windows can be built from every system, Linux and macOS
need their own.
