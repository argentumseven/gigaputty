# GigaPuTTY

A terminal for people who look after networks, Linux and Windows: SSH, telnet,
serial and more in tiles, output colored by rules, and buttons that do work.

## No network needed

The program contacts only what you connect to. It looks for no updates, sends
nothing about its use, and downloads nothing. Fonts, rules, themes and help are
inside.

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
| `savedPasswords` | saving passwords |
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
