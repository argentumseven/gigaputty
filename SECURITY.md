# GigaPuTTY security

GigaPuTTY runs locally. It needs no online account and has no telemetry or
automatic update client. This guide covers the native desktop application in
[v0.1.20](https://github.com/argentumseven/gigaputty/releases/tag/v0.1.20).
Restored tabs wait for you to connect. Inventory schedules start paused
and can continue in the background once enabled. External programs and
operating system services have their own [network behavior](README.md#offline-use).

**Before connecting to production**, use a private operating system account,
set a unique master passphrase and an idle timeout, and verify the device's
identity through a separate trusted channel. Review the actual destination
before sending a command. A production label is a warning you configure.

[Report a vulnerability](#reporting-a-vulnerability) ·
[Post-quantum encryption](#post-quantum-encryption) ·
[Check an SSH session](#checking-the-ssh-key-exchange) ·
[Verify a download](#verifying-a-download) ·
[Profiles](#profiles-and-access) ·
[Stored data](#what-is-encrypted) ·
[Connections](#connections-and-trust) ·
[Terminal privacy](#terminal-privacy) ·
[Local services](#file-transfers-and-local-servers) ·
[Automation](#scripts-and-automation) ·
[Hardening](#hardening-and-administrator-policy)

## Reporting a vulnerability

**Keep security details out of public issues, pull requests and discussions.**
In the repository's [Security tab](https://github.com/argentumseven/gigaputty/security),
use **Report a vulnerability** if available. If that option is missing,
[open a public issue requesting private contact](https://github.com/argentumseven/gigaputty/issues/new)
with only this message and wait for a private channel.

> I would like to report a security issue privately. How can I contact the maintainer?

In private, include the version or commit, download source, operating system,
affected feature, relevant security preset, expected and observed behavior,
impact and minimal steps using dummy data. Redact addresses, account names
and device identifiers. Never attach a real profile, `profile.key`, private
keys, tokens, credentials, configuration backups or raw terminal recordings.
If a secret was exposed, revoke or rotate it at its source immediately.

## Post-quantum encryption

**GigaPuTTY uses hybrid post-quantum encryption for managed profile data
by default. SSH negotiates protection separately for each connection.**
A command button saved for an older switch gets the same protection on
disk as one saved for a new server. When you press the button, the device
and the selected protocol determine how the command travels over the wire.

| Where | What provides protection | What you control |
| --- | --- | --- |
| A managed file such as `buttons.json` | ML-KEM-1024 and P-384 establish key material. AES-256-GCM encrypts and authenticates the contents. | Choose who can unlock the profile. The device needs no post-quantum support. |
| A saved login or enable password | The profile protects the vault key with the same hybrid scheme. XChaCha20-Poly1305 encrypts each credential. | Choose whether to save it. Restrict access to the unlocked workspace and every portable backup. |
| A live SSH-2 connection | The default client prefers a hybrid exchange when the server supports one. Classical exchanges are also allowed. | [Inspect the negotiated exchange](#checking-the-ssh-key-exchange) or [require a hybrid for a session](#requiring-a-hybrid-exchange). |
| A settings sync file (`.gpsync`) | Argon2id and XChaCha20-Poly1305 protect this separate export. It has no ML-KEM layer. | Choose a strong file passphrase and protect each copy. |

### How a saved button is encrypted

1. **Create the profile.** GigaPuTTY generates an independent hybrid
   key pair for each user. The public key can encrypt records. Reading
   them requires the corresponding private key, stored in protected form
   in `profile.key`.
2. **Save the button.** GigaPuTTY seals the button file using Go's Hybrid
   Public Key Encryption (HPKE) implementation. Each write uses a fresh
   encryption context. The hybrid key encapsulation mechanism combines
   **ML-KEM-1024**, the post-quantum component, with **ECDH on P-384**,
   the classical component. Both contribute to one shared secret.
3. **Protect the contents.** HPKE uses **HKDF-SHA-384** to derive key
   material for **AES-256-GCM**. The file contains the encapsulated key
   material and authenticated ciphertext. The file's purpose, usually
   its relative path, is part of the encryption context. A copy of
   `buttons.json` substituted for `sessions.json` fails to open.
4. **Read the button.** Once you unlock the profile, GigaPuTTY uses the
   private key to recover the record key and checks the authentication tag
   before using the plaintext. The command is readable in the editor and
   can appear in terminal output, device logs and clipboard history.

The hybrid design aims to keep a shared secret confidential if one
component remains secure. It helps protect data someone copies today and
retains for future decryption. Anyone who obtains the profile's private
key can still read matching records, including older copies.

[NIST FIPS 203](https://csrc.nist.gov/pubs/fips/203/final) specifies ML-KEM.
[RFC 9180](https://www.rfc-editor.org/rfc/rfc9180.html) describes the HPKE
framework. Go's [`MLKEM1024P384`](https://pkg.go.dev/crypto/hpke#MLKEM1024P384)
implements the hybrid pairing described in `draft-ietf-hpke-pq`.
Using these components does not establish FIPS validation for GigaPuTTY.

### What unlocks the private key

GigaPuTTY generates the profile key independently of the passphrase.
Where a master passphrase is used, **Argon2id** derives a 256-bit wrapping
key with a random 32-byte salt, 256 MiB of memory, three passes and four
lanes. **XChaCha20-Poly1305** encrypts the private key and authenticates
the associated metadata. GigaPuTTY does not save the master passphrase.

| Sign-in mode | How GigaPuTTY opens `profile.key` |
| --- | --- |
| Protected local | A random 256-bit secret from the OS credential store opens the outer layer, bound to this profile instance and folder. The passphrase-derived key opens the inner layer. |
| Insecure local | The OS secret opens the private key directly. Another person using the same OS account can open GigaPuTTY and use the saved credentials. |
| Portable | The passphrase-derived key opens the private key without an OS secret. A stolen copy is protected only by the strength of that passphrase and the cost of Argon2id. |

**Changing the passphrase** protects the same private key under a new
wrapping key. For local users the app also replaces the OS secret.
**Exporting a portable profile** creates fresh keys and re-encrypts the
managed records. Neither action invalidates an earlier portable copy.
If credentials were exposed, rotate them on the systems that accept them.

### What happens when you save an enable password

The session stores the device details. The password goes into the vault.

1. On the first save, GigaPuTTY creates a separate random 256-bit vault
   key and seals it with the profile's hybrid public key under a dedicated
   label. It also seals the entire `vault.json` file as a profile record.
2. The vault encrypts each password and the entry list separately with
   **XChaCha20-Poly1305**. Each encryption uses a fresh random 192-bit nonce.
   The entry name is authenticated, so a login password cannot simply be
   swapped into the enable password slot. Entries are padded to multiples
   of 64 bytes and the list to multiples of 4 KiB to obscure exact lengths.
3. When policy permits credential use, GigaPuTTY opens the vault with the
   profile key and decrypts the requested entry. Other passwords can stay
   encrypted. There is no separate vault passphrase for a current profile.

The same design covers saved proxy passwords, one-time code seeds and
automation credentials. Text typed into a note or button follows the
same encryption process as other profile documents. A password there is visible to
anyone able to read that document in the app.

A connection can read a saved password only while the session still names
the server, account, proxy and jump hosts that the connection was made for.
The check runs each time a password is read or saved.

For implementation details, see [profile encryption](internal/vault/profile.go),
[local and portable key storage](internal/vault/instance.go) and
[vault entries](internal/vault/vault.go).

## Verifying a download

Use the [official releases](https://github.com/argentumseven/gigaputty/releases).
Compare the file's SHA-256 digest with the same release's `SHA256SUMS.txt`.
For stronger assurance, verify GitHub's signed build provenance against the
repository and the intended tag. For the v0.1.20 Windows executable, run
the following with a recent GitHub CLI.

```sh
gh attestation verify GigaPuTTY.exe --repo argentumseven/gigaputty --source-ref refs/tags/v0.1.20 --deny-self-hosted-runners
```

Substitute your asset name and tag. Stop if verification fails. Provenance
identifies the build source and workflow. Windows and macOS can still warn
about the lack of a verified publisher certificate. Archives and Linux
packages include a component inventory (`sbom.cdx.json`) and licenses.

The [release workflow](.github/workflows/build.yml) checks the tag against
`main`, requires validation, verifies platform checksums and attests the
assets before publishing. The [repository protections](docs/publishing.md)
cover branch and tag rules, immutable releases and dependency alerts.
The [SSH fork](internal/xssh/FORK.md) needs separate review when upstream
publishes a fix. Choose **Watch → Custom → Releases** on GitHub to hear
about updates. Install fixes manually.

## Profiles and access

Each profile has separate encryption keys, credentials, settings, sessions,
SSH trust records, history and security controls. **All three sign-in
choices encrypt managed data on disk.** They differ in who can unlock it.

| Profile | What opens it | Default idle sign-out |
| --- | --- | --- |
| Protected local | The original account's secret for that folder **and** the master passphrase | 15 minutes |
| Insecure local | The same local secret alone. Anyone using that account can open the profile and use its saved credentials. It can open automatically. | Never |
| Portable | The folder and master passphrase on any compatible computer | 15 minutes |

**A portable executable can still have a local profile.** Local profiles
use Windows Credential Manager, macOS Keychain or Linux Secret Service.
Copying the app and folder leaves the local secret behind. Losing that
secret or moving the folder can permanently prevent access, even with
the passphrase. If local key protection fails, a **Temporary workspace**
uses an in-memory key and cannot be reopened after exit. Files written
outside it can survive.

For a **portable profile**, the passphrase alone protects a stolen copy.
The portable ID is public. Computers where you sign in can remember the
display name and preset in the account's key store.

Under **Settings → Profile security**, add a passphrase or change the idle
timeout, including **Never** where allowed. New passphrases require at least
15 characters, uppercase and lowercase letters, a digit and a symbol.
Spaces are allowed but do not count as symbols. Guessability advice is
offline and advisory. Sign-in also unlocks the vault when policy permits.

- **Lock now** hides a protected workspace, clears temporary logins and
  blocks interaction, credential access and new local API requests. The
  profile key stays in memory. Sessions and transfers can continue.
- **Switch user** or idle sign-out closes the workspace, stops connections,
  servers, transfers and jobs, and releases the profile key. The timer
  runs while minimized or locked. Incoming terminal output cannot keep
  a user signed in. STIG hardening also signs out on manual lock.

Use separate OS accounts for people who do not trust one another. Someone
using the same account can see local profile names and presets at sign-in
and delete profiles. Software running with your privileges may access
local key storage, change files or inspect an unlocked process.

## What is encrypted

| Data | Protection and limits |
| --- | --- |
| Usernames, addresses, notes, buttons, macros, snippets, login steps, automation definitions and managed scripts | Encrypted profile records. An unlocked user can read literal secrets placed in these fields. |
| Saved login, enable and proxy passwords, one-time code seeds and automation credentials | The profile protects a separate random vault key. The vault encrypts its index and individual entries with XChaCha20-Poly1305. |
| Temporary credentials | Used in memory. Closing the tab, locking or signing out clears temporary logins. A reconnect can reuse them. |
| Session logs, recordings and configuration captures | New files written by these features are encrypted, including at custom destinations. Older external files and **Export readable copy** can be plaintext. |
| Downloads, CSV files, external scripts and keys, shell history, server shares, syslog files and external tool data | Outside profile encryption. Protect them separately, including their backups. |

### Logs and command history

**Streaming logs and recordings** can grow for hours. GigaPuTTY generates
a random 256-bit key for a new stream and seals that key once with the
profile's hybrid public key. GigaPuTTY encrypts up to 64 KiB at a time
with XChaCha20-Poly1305. Each [log record](internal/vault/profile_stream.go)
authenticates its byte offset, so moving it within the stream
invalidates the tag. Removing complete records from the end can leave a
valid shorter log.

Opening an existing encrypted log for append
checks its records first. Normal playback, export and append reject a
partial final record. **Export readable copy** can offer recovery if at
least one record verified and the next length or body ended early. An
incomplete record alone cannot establish the cause. A complete record
that fails authentication, an invalid length or a damaged key header
prevents recovery. Recovery leaves the original unchanged and creates a
separate, clearly marked **plaintext** transcript outside the profile.
It can contain secrets and raw terminal control sequences. Treat it as
untrusted text. STIG mode disables readable export and recovery.

**Saved command history** uses a separate ML-KEM-1024 and P-384 key pair.
The [private history key](internal/app/commands.go) lives in the vault.
The public key can seal new [history records](internal/history/saved.go)
without opening old ones. Each record uses HKDF-SHA-384 and AES-256-GCM
with the saved session ID in the encryption context. The default
[in-memory history](#terminal-privacy) uses a short-lived key per tab.

### Limits of local encryption

Authentication detects changes to protected bytes. It cannot detect every
rollback or file deletion. Filenames, sizes and timestamps can remain
visible. GigaPuTTY requests locked memory for keys and wipes key pages
on release. Check [memory warnings](docs/security.md#memory-protection).
Use full-disk encryption and restrict access to swap, crash dumps and
backups. Runtime copies, child processes and terminal buffers can hold
readable data.

### Backups, sync and deletion

- **Before moving a local profile**, finish transfers and close sessions.
  [Export a portable profile](README.md#portable-profiles) to a private
  location and test it. Export creates independent keys and includes saved
  credentials, trust records, scripts and managed history. Changing a local
  passphrase can invalidate old local key files. No recovery service exists.
- **Encrypted sync** shares selected settings in a [separate file format](internal/vault/portable.go).
  Each `.gpsync` file uses a fresh 32-byte salt, Argon2id (64 MiB, three
  passes, four lanes) and XChaCha20-Poly1305. It is independent of the
  profile key. Vault credentials, keys, login steps, notes, logs and
  histories stay behind. Macros require opt-in on both sides.
  Review names, destinations and commands before
  [importing](README.md#import-and-encrypted-sync).
- **Delete profile** at sign-in requires typing `DELETE` and no previous
  passphrase. It removes the selected profile's keys and directory contents,
  including unrelated files inside. Use a dedicated [storage folder](README.md#where-things-are-kept).
  Deletion cannot scrub old media blocks or backups. Neither deletion nor a
  passphrase change revokes independent portable copies. Rotate credentials
  if a copy may have been exposed.

## Connections and trust

### Checking the SSH key exchange

Click the lock or **Post-quantum key exchange** in the session header, or
choose **Alt+X → Connection security**. Check **Key exchange** for this
connection. A warning about weak algorithms takes priority over the
post-quantum label. The dialog still shows the negotiated methods.
**Copy details** and **Copy fingerprint** are separate actions.

Here is a connection observed with a local test server supporting both
ML-KEM and classical key exchange.

| Field | Example value | What it tells you |
| --- | --- | --- |
| Key exchange | `mlkem768x25519-sha256` | ML-KEM-768 and X25519 both contributed to the SSH session keys. This is the post-quantum part. |
| Host key | `ssh-ed25519` | The server signed the exchange using a classical Ed25519 key. Verify its SHA-256 fingerprint independently. |
| Cipher | `chacha20-poly1305@openssh.com` | This symmetric cipher protects terminal text and other traffic on this SSH connection. |
| Integrity | Built into the cipher (AEAD) | The cipher authenticates each packet. No separate message authentication code is required. |

A second test with a classical-only server showed `curve25519-sha256`
with the **same host key algorithm and traffic cipher**. That session was
encrypted and used classical key exchange. A fingerprint, a strong cipher
or an encrypted profile alone cannot tell you which exchange ran.

#### Supported hybrid exchanges

The standard build offers these SSH-2 names in the following preference
order before classical exchanges. The first mutually supported method on
the client's list wins. The two sntrup761 names select the same method.

| Key exchange shown in the dialog | Post-quantum component | Classical component |
| --- | --- | --- |
| `mlkem768x25519-sha256` | ML-KEM-768 | X25519 |
| `sntrup761x25519-sha512` | Streamlined NTRU Prime 761 | X25519 |
| `sntrup761x25519-sha512@openssh.com` | Streamlined NTRU Prime 761 | X25519 |
| `mlkem1024nistp384-sha384` | ML-KEM-1024 | P-384 |
| `mlkem768nistp256-sha256` | ML-KEM-768 | P-256 |

Hybrid exchange helps protect recorded SSH traffic against future quantum
decryption. It leaves server authentication and user authentication as
separate decisions. Verify the host even when the session shows the
post-quantum label. Either endpoint can read the connected terminal.

### Requiring a hybrid exchange

**Standard** and **Modern** both permit classical SSH-2 key exchange.
**STIG hardening** enforces the Modern list and overrides saved custom
choices. Its normal SSH policy permits a modern classical exchange.

For a saved SSH session outside STIG hardening, use the following steps
if your policy requires a hybrid exchange.

1. Edit the session and open **Encryption → My own choice**.
2. Under **Key exchange**, leave only the acceptable entries marked
   **post-quantum** checked. Keep at least one. Moving a method to the top
   only changes preference while other methods remain checked.
3. Save and reconnect. Check **Connection security** again. In a local
   test with only `mlkem768x25519-sha256` selected, the client connected
   to a compatible server and refused a classical-only server before
   sending login credentials.

SFTP and SCP channels that share an SSH connection inherit its protection.
A separate file connection or jump host negotiates independently. Check
each connection. The SSH indicator makes no claim about TLS, the service
beyond a tunnel, or files saved on either computer.

See the [SSH preference list](internal/xssh/algos_ext.go),
[session choices](internal/transport/algos.go),
[connection setup](internal/transport/ssh.go) and
[security dialog](internal/desktop/security.go).

### Verifying and revoking SSH keys

1. Before accepting a new or changed key, compare its full SHA-256
   fingerprint with one obtained independently from the device owner or
   console. **Settings → Known hosts** displays and copies the full value.
   Verify each jump host and the final target. For SSH certificates,
   **Fingerprint** identifies the device public key. Connection security
   lists the certificate fingerprint separately.
   A changed key is never accepted with one click. You state that the change
   is expected, and the answer has to name the key that was on screen. The
   app cannot know whether you checked the device. An old key in
   `~/.ssh/known_hosts` stays trusted until you remove it there, and the dialog
   says so. STIG hardening refuses changed keys.
2. **Trust and connect** saves a key in this profile. **Just this once**,
   external OpenSSH trust and certificate validation show the device key
   while connected without creating a new trust entry. A deliberate
   revocation of that key persists in the profile.
3. **Saved keys → Delete** removes one trust entry. For a compromised key, **Revoke**
   removes all local grants for that key and blocks it at every address in
   this profile, including certificates signed by a revoked SSH authority.
   **Forget all** removes all saved server entries, optionally including
   SSH authorities. It preserves blocks. Disconnect existing sessions and
   tunnels separately. Other profiles and backups have their own trust.
4. **Revocation list** is local to the active profile. Importing or pasting
   entries requires review and confirmation. Verify the source of every
   block list. Fingerprint-only blocks require v0.1.15 or later. A plain
   text export contains selected public fingerprints without notes or
   host names. It can still identify devices and is disabled in STIG mode.
5. An **SSH connection blocked** dialog identifies the source. Choose
   **Review block** and verify the key independently. If the block was a
   mistake, **Remove block** requires confirmation. Reconnect manually.
   Removed grants stay removed, but other trust sources can still accept
   the key. Resolve blocks from `~/.ssh/known_hosts` in that file.
   See [revocation scope](docs/security.md#ssh-host-key-revocation).

For [X.509 host certificates](README.md#certificates-and-smart-cards),
review the authority, identity, validity and purpose. Maintain local
revocation lists under **Settings → Certificates** and choose **Reload lists**
after replacement. Coverage depends on the lists and policy configured.

Protect private key files with their own passphrases and permissions.
[Hardware security keys](README.md#security-keys) and smart cards can keep
private keys on the device. Check fallback login methods if hardware use
is mandatory. Remote SSH authentication does not add a second factor to
GigaPuTTY sign-in.

### Protocols and tunneling

- The standard SSH setting permits some older integrity algorithms for
  compatibility. Prefer **Modern**. Avoid SSH-1 and legacy algorithms.
  Telnet over TLS and FTPS default to TLS 1.2 or later. Keep certificate
  verification enabled. Accepting any certificate defeats peer verification.
- Plain Telnet, rlogin, raw TCP, FTP and HTTP provide no transport
  encryption. TFTP also lacks authentication. Serial and X/Y/ZMODEM
  provide no cryptographic protection of their own.
- [SSH tunnels](README.md#ssh-tunneling) protect the SSH hop. Keep HTTPS
  or other end-to-end protection for the destination service. Bind
  listeners to loopback unless sharing is intentional. Other local processes
  can use them. Saved tunnels can restart on reconnect. Forwarding an agent
  lets a remote host request signatures. X11 forwarding grants access to a
  local display. Enable either only for trusted hosts.

## Terminal privacy

- [Command history](README.md#command-history-1) defaults to in-memory
  encryption with a per-tab XChaCha20-Poly1305 key. Closing the tab drops
  the key. **Between sessions** saves filtered history on disk using hybrid
  HPKE with a separate history key. **Not at all** disables collection.
  **COMMAND HIDDEN** and shortened labels suppress sensitive or uncertain
  text in the list. A jump can still reveal the original line until it
  leaves scrollback. Filtering cannot distinguish a secret that looks
  exactly like a valid command. It does not redact logs or device history.
- A **Private session** skips recent connections, workspace restore, app
  history, logging, macro recording and saving new credentials. The local
  API omits private tabs. Existing shared logins and keys can still work.
  Scrollback, host trust decisions, deliberate exports, shell history,
  scripts and remote audit trails can outlive the interaction.
- [Terminal macros](README.md#passwords-in-buttons) reject recognized
  password patterns and cannot type saved passwords. Use `{{?!Label}}`
  for a hidden answer to a recognized password prompt. A malicious device
  can imitate that prompt. Verify the host first. Telnet and serial
  login steps can send saved credentials over an unencrypted link.
- [Compare](docs/workflows.md#compare-files-and-command-output) keeps
  read-only snapshots and undo history in memory. Captures can contain
  credentials and can outlive the original scrollback. Hiding the panel
  keeps the comparison available. Use **Clear comparison** to discard it.
  Ignoring a line only changes the comparison. Review any text you copy.
  Terminal selections, file drops, **Replace left**, **Replace right** and
  opening Compare send no commands.
- **Run and compare** sends the reviewed command
  lines to the two selected connections. Commands run with each session’s
  existing privileges and can modify a device. Presets are editable.
  Never include credentials. Shell history, session logs and remote auditing
  can record the commands or output. Prompt detection is heuristic. The
  runner can advance recognized pagers and stops on recognized login or
  confirmation questions. Stopping cannot undo a command already sent.
  Disabling automation blocks these runs. STIG hardening also blocks them.
- **Refresh…** runs the reviewed commands again on the chosen side or
  sides, with the same restrictions and production confirmation. Compare
  retains the command list and response boundaries in memory separately
  from device text. A line printed by a device cannot define a command to
  rerun. Reconnecting requires a new session selection. **Undo** affects
  local snapshots only.
- **Save selection as…** and related output
  actions create a new unencrypted file. An export can contain credentials
  and remains on disk after a profile lock or reset. Saving a whole source
  includes lines hidden from the diff. STIG hardening blocks these exports.
- Remote terminal output has no direct access to the system clipboard.
  Copying text yourself exposes it to other programs and clipboard history.
  Paste removes control sequences and certain invisible characters. The
  [editable preview](README.md#terminal-paste) warns about any line break by
  default, including a single trailing Enter. Automatic Enter is off by
  default. Enabling it can submit a single command without a preview.
  Production line breaks (including an automatic Enter), broadcasts and
  filtered text always require review. STIG hardening forces review and
  disables automatic Enter. Check the command, target and broadcast
  recipients before sending.

## File transfers and local servers

[Files](README.md#files-on-a-device) connects to another device.
**Servers on this computer** opens a listener. Prefer authenticated SSH
transfers. SFTP and FTP folder copies skip symbolic links, stage downloads
and verify staged uploads before renaming. Verify vendor signatures or
hashes independently before installing firmware.

**Remote editor.** An edit is bound to its
connection. With OpenSSH atomic rename, the editor verifies a private
staging folder and file, checks the replacement bytes and the original
contents and metadata, then requests a single rename. It checks owner,
group and Unix mode. SFTP cannot guarantee preservation of custom ACLs,
security labels or hard links. Use a trusted directory with no concurrent
writers. A change between the last check and rename is still possible.
A disconnect can leave an unencrypted temporary file on the server or
make the final outcome uncertain. Inspect the server before retrying.

An in-place save requires explicit confirmation when atomic replacement
or private staging is unavailable. After confirmation, the editor checks
the original again. On SFTP it checks the contents, owner and permissions
through the same open file handle it writes to. FTP and FTPS only support
separate reads and writes by path. On all three protocols, a failed
in-place write can leave an empty or partial file. STIG mode blocks this
option. GigaPuTTY never creates a sibling backup of the original or
automatically retries a failed write by truncating the original.

Use a dedicated share, restrict the listening address and firewall, and
leave uploads and replacement disabled unless needed. Stop the server
when done. Hiding the tool leaves the listener running.

| Service | Exposure and controls |
| --- | --- |
| SCP/SFTP | Requires a username and password. The server offers file transfer only. Legacy SSH is limited to a specific listening address, one device IP and at most 15 minutes. |
| [HTTPS](README.md#https-file-server) | Verify the temporary certificate fingerprint each start or supply your own chain and protect its unencrypted PEM key outside the share. A blank username permits anonymous access even over HTTPS. |
| HTTP, FTP and TFTP | Cleartext. HTTP and FTP can permit anonymous access. Use only on an isolated maintenance network. |
| Syslog | Treat incoming messages as untrusted. Saved logs are plaintext, rotating up to five 50 MiB files per sender. Restrict the folder and monitor total disk use. |

The default file receive allowance is 10 GiB per server run. Connection
limits and temporary blocks after repeated failed sign-ins reduce abuse.
Several clients sharing a source IP can be affected together.

## Scripts and automation

Treat remote output, imported profiles and automation inputs as untrusted.

- **Scripts and shells.** Review [scripts](README.md#scripts), Python
  packages and inventory commands before running them. They can access
  files with your privileges. Elevated shells can change the whole machine.
  [Self-hosted AI controls](README.md#self-hosted-ai-controls) send terminal
  commands. The CLI controls its own providers, downloads and retention.
- **Production checks.** For unsaved network
  tabs, the client compares host, effective port, protocol, proxy and
  SSH jump path against saved production sessions. This is a warning
  heuristic. A match proves neither identity nor ownership, and aliases
  or different routes can miss a device. Edited classifications refresh
  open tabs. The local API retains broader host-based approvals.
- **Triggers.** Matching output can cause a fixed reply. Dynamic replies,
  scripts and production sends through triggers require approval. A device
  can influence what appears on screen and which triggers fire. Private
  tabs skip reply and script triggers.
- **Local shells.** Each output-triggered reply,
  triggered script and **After sign-in** step requires a separate decision
  for that shell connection. A macro may send several commands. **Show
  saved macro** displays the saved template, which can contain sensitive
  literals. It does not substitute credentials or other runtime values.
  Declining a sign-in step stops the sequence. Global and session keepalives
  never send text to a local shell. These checks do not restrict shell
  startup files, program arguments or commands you run yourself.
- **Web requests.** A button can launch a request with its own saved token
  or password. Review the destination and any fields filled from terminal
  selections. Use HTTPS. The app blocks recognized secrets over remote
  plain HTTP, but permits HTTP to localhost and loopback addresses. Check
  which program owns that listener. Keep secrets out of URLs and previews.
- **Local API.** Off by default, it listens on `127.0.0.1` and requires a
  bearer token. The app shows a new token once and stores its SHA-256 hash.
  Grant only the needed session, output, input and file permissions. The
  API asks before acting on production targets. Reading production output
  requires separate approval. Reconnecting, changing classification or
  rotating the token ends that grant. Rotate exposed tokens immediately
  and disable the API when idle.
- **External automation.** Ansible check mode can still change devices.
  Review host limits, delegation and controller job status. Cancellation
  cannot undo work already completed. Terraform plans and run output may
  contain secrets. Secure the working directory and check for abandoned
  plans and retained controller logs.
- **Kubernetes.** `kubectl` uses the rights of the account that runs it,
  on the SSH server or on this computer. GigaPuTTY reads no kubeconfig and
  stores none. A kubeconfig can name programs that `kubectl` starts, so use
  only files you trust. Give the account the rights it needs instead of
  `cluster-admin`. Logs are text from the cluster: GigaPuTTY
  keeps their colors and drops every other control sequence, and a pod cannot
  write a line in another pod's name. In a shell, output reaches the terminal
  as it does over SSH. Closing a shell tab sends a hangup to what it started in
  the pod. If the connection breaks first, that shell can stay. An opened port
  listens on a loopback address, where other programs on this computer can use it.
- **Kubernetes names in a terminal.** Output can show any text, also names made
  up to be clicked. The right-click menu takes only names, a namespace, a
  context and the web address of an ingress from it, and never a program or a
  kubeconfig. The address of a node comes from the cluster. Nothing runs
  until you choose an entry. Then `kubectl` looks the name up with the rights of
  the session, and the tile opens only if the cluster has it. Of the programs, a
  command line can only choose between the usual ones, such as `k3s kubectl` or
  `sudo kubectl`.
- **Other names in a terminal.** The same menu reads addresses, paths, ports and
  containers. It offers nothing by itself beyond the entries, types nothing into the
  terminal and has no entry that changes something on a server. A new connection
  checks the host key like any other.
- **Containers from output.** A tile runs `docker exec` or `docker logs`, or the same
  of `podman` or `nerdctl`, as the command of an SSH connection of its own. Only the
  name of the container comes from the screen, and only if it has nothing but
  letters, digits, dots, dashes and underscores. The password of the first tab is
  used again for the same server and stays in memory. Passwords of jump hosts are
  read when it connects, and a jump host that leads elsewhere by then gets none.
  When the tile closes or the connection breaks, the server ends the shell in the
  container and what it started. If `sudo` allows an account only `docker` and wants
  a password for it, the shell can stay. A session that logs by itself logs these
  tiles too. STIG hardening turns them off.
- **Tiles as another user.** To run as the same user, a tile repeats the steps from
  the sign-in to that user with `su`, `sudo` or `doas`. GigaPuTTY reads them from the
  prompts and commands on screen. Of each step it keeps only the program, the name of
  the user and whether it was a login shell, in the memory of the tab until it closes
  or reconnects. It also keeps whether `KUBECONFIG` was set by hand, but not to what.
  It keeps neither the command nor a password. A server can show a false prompt, and
  then a tile asks for a password on the same server that showed it. A password or
  passphrase that you typed for a jump host or a key in the first tab goes to the new
  one in memory only. So does a server key that you accepted once, for its first
  connection and only for the same key at the same address.
  The command of a tile is never saved with the workspace or the recent connections.
- **Files from output.** The folder comes from the prompt and from the window
  title that the shell sets, so a server decides which of its own files an entry
  means. The title is used for nothing else.
- **Ports from output.** A click leads a port of this computer to the port that the
  text names. The entry names the machine if it is not the server itself. The port
  listens on a loopback address, where other programs on this computer can use it
  until the session ends. The connection is made by the server, with the same limits
  as any tunnel. STIG hardening turns this off.
- **Cookies and tunnels.** A browser sends the cookies of a host to all of its ports.
  Behind `localhost`, a server would get those of every web app on this computer. So
  each server, and each service of a cluster, gets a loopback address of its own, such
  as `127.83.12.9`. macOS has only `127.0.0.1`, where this protection is missing. Your
  own entries under **SSH tunneling** listen where you say.
- **Vendors of MAC addresses** come from a list inside the program. Nothing is sent.
- **Configuration of `kubectl`.** With the first lookup from a tab, GigaPuTTY starts
  the account's own shell on the server once and asks for its `KUBECONFIG`. The start
  file of that shell runs then, as in a new terminal. Only the path is kept, in memory.
- **Secrets of a cluster.** **Show the values** reads them with the rights of the
  session. They are in the memory of that window only, in no terminal, log,
  history or file, and it drops them when it closes. **Copy** puts one on the
  clipboard, where other programs can read it.
- **Files of a container.** They pass through `kubectl exec`. Names are quoted,
  and the content of a file never reaches the shell that lists folders. Each
  upload is compared with the size that arrived, because `kubectl` can lose the
  end of its input without an error.
- **Shell beside a container.** `kubectl debug` writes what is typed and shown
  there to the log of the temporary container. The window says so before it
  opens. Use an image from a registry you trust.
- **CLI output.** A successful process exit with an inherited output pipe may produce a
  warning after a playbook or apply. Check the actual device state before
  retrying. Incomplete inventory, host verification and plan output still
  fail the corresponding checks.

## Hardening and administrator policy

Choose a preset in **Settings → Profile security**. Changing presets closes
the workspace. Existing encrypted records can remain after access is disabled.

- **Default** uses normal settings. **Custom** adds selected restrictions.
  **Temporary credentials only** blocks the stored vault and command history.
  Names, notes, buttons and other profile settings can still be saved.
- **STIG hardening** requires a qualifying passphrase and enforces sign-out
  after ten minutes. It limits connections to direct SSH-2, SFTP, SCP and
  serial, requires pretrusted SSH hosts and enforces paste confirmation.
  It blocks saved credentials, legacy file protocols, forwarding, local
  shells and servers, scripts, automation, API access, broadcast input,
  logging, recording, profile export and settings sync. Command collection
  and device history queries are disabled. Up to 40 recent hidden jump
  locations can remain in terminal memory.
- **One-time maintenance** can permit older SSH-2 algorithms for a pretrusted
  host and port. Request it explicitly in Quick connect. Modern negotiation
  runs first. Review the proposed algorithms before approving one attempt.
  Host verification still applies. A weak session permits terminal use
  only. Disable `oldEncryption` in machine policy to prohibit this exception.

Users can change their own preset. [Administrator policy](README.md#rules-of-an-administrator)
adds restrictions for every profile via `HKLM\SOFTWARE\Policies\GigaPuTTY`
on Windows or root-owned `/etc/gigaputty/policy.json` on Linux and macOS.
An absent policy adds no restrictions. A policy read error disables all
features governed by that policy.

STIG hardening covers selected controls. It carries no claim of DoD
authorization, complete STIG compliance or FIPS validation. Review the
[control mapping and limitations](docs/security.md#disa-references-and-limits)
and [verification coverage](docs/verification.md) against your deployment.
