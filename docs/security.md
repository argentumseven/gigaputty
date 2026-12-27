# Local user security

Each GigaPuTTY user owns a separate data folder, hybrid encryption key,
vault, preferences and security preset. Switching users shuts down the
previous backend. The picker authenticates local display names without
opening the per-user data key. A protected local user needs both a
computer-held secret and a master passphrase. Insecure sign-in uses the
local secret alone. Local keys are scoped to the original location.

One user with insecure sign-in can be opened when the program starts. The
file `local-users/start` holds the name of that user's folder. It is compared
with the folders that exist and has no effect for a user with a passphrase or
a portable user. Changing it can only open a user that the sign-in window
would open as well.

A portable user can sign in on another computer with just the folder and
master passphrase. The sign-in screen shows a public ID until the name can
be decrypted. The portable envelope uses the same Argon2id cost as local
passphrases with a new random 256-bit salt. The mode, ID and encrypted name
are authenticated. No local credential service is needed. The passphrase
is the sole defense if the folder is stolen. Choose a long, unique one.

Export and import create a new user folder, generate new profile, vault,
log and command-history keys and re-encrypt managed records. The destination
key is committed last. Current credentials saved through the vault travel
with it. Secrets held only for this session stay behind. Only export to
a private destination. Close active sessions before exporting. An export
includes saved records and cannot guarantee a consistent snapshot while
background writers are running. System policies on the destination still
apply. A password change or reset cannot revoke a portable backup.
See [portable profiles](../README.md#portable-profiles).

App users share the computer's security context. An untrusted program
running under that sign-in can reach local key storage, damage files,
or inspect an unlocked process. A passphrase improves protection against
offline access. Anyone at sign-in can deliberately erase a selected user.
Do not share the same system login between mutually untrusted people.

## Internal presets

Administrator policy is the floor for every profile. Changing the local
preset restarts the workspace. Default uses normal settings. Custom adds
the restrictions chosen in Profile security. STIG hardening applies a
fixed set including every feature restriction supported by machine policy.

| Control | STIG hardening behavior |
| --- | --- |
| Access | Requires a qualifying master passphrase. Manual lock or 10 minutes of inactivity signs out, including when minimized. |
| Credentials | Blocks the stored vault, including login and enable passwords, proxy secrets and automation tokens. Leaves earlier encrypted entries intact. Temporary logins expire on sign-out. |
| Connections | Direct SSH-2, SFTP, SCP and serial consoles. Requires a trusted SSH host. Blocks proxies, jump hosts, SSH agent use, forwarding, automatic login steps, custom keepalive text and automatic reconnect. |
| Transfers | Blocks FTP, FTPS, TFTP and X/Y/ZMODEM, including remote requests to start ZMODEM. Only modern SSH connections can share a file channel. |
| Tools | Disables local shells, all local servers, automatic actions, command buttons, scripts, automation, the local API, browser launches, automatic key installation and broadcast typing. |
| Data | Disables local echo, workspace restoration, device history retrieval, command history, session logging, recording, configuration capture, CSV and profile export and settings sync. Requires confirmation before paste. New and converted SSH private keys require a qualifying passphrase. |

### One-time maintenance

The **Quick connect** SSH checkbox permits a single request to negotiate
older SSH-2 algorithms, subject to administrator policy. Users must opt in
before the attempt, then explicitly approve the listed algorithms if modern
negotiation fails. There is no permanent approval. A failed attempt consumes
the request. SSH-1 and small group overrides remain blocked. The device needs
a previously trusted key, and the normal host key check still runs before
authentication. A weak connection cannot be used for SCP or SFTP.

Treat this as an exception to the modern encryption requirement. Use it only
for planned work on trusted networks. End the session immediately afterward.
Set **oldEncryption** to disabled in administrator policy to prohibit exceptions.
The preset governs GigaPuTTY operations. It cannot restrict what a remote
device does with a command typed into its shell. Manual clipboard use,
files explicitly downloaded over SSH and external programs need separate
controls. A serial cable provides no cryptographic protection.

These rules apply to this user. A different user can have a different
preset. A user who can sign in can change their own preset. Use
[administrator policy](../README.md#rules-of-an-administrator) for
restrictions that must apply to everyone. Protect the application, its
storage and the local key service with system access controls. The app
cannot detect deletion or rollback of a whole policy record.

**Temporary credentials only** covers the password vault and saved
command history. Usernames, notes, login scripts and button text are still
profile data. They may contain literal secrets. Keep them out of those
fields, use credential placeholders and review external log destinations.
Encrypted storage cannot stop a device recording a command that you send.

## DISA references and limits

The reference used for this implementation is the Application Security
and Development STIG V6R4 dated October 1, 2025
([archived checklist copy](https://github.com/squinky86/STIGQter/blob/0b87f8f76569b019f2ed78b4505f23cfe6e6425f/site/web/stigs/U_ASD_STIG_V6R4_Manual-xccdf.html)).
Check the applicable release and tailoring with your authorizing official
and the [DISA library](https://www.cyber.mil/stigs/downloads/).
The current official edition was unavailable for verification during
development. This mapping covers selected requirements. The preset makes
no certification or authorization claim.

| Rules | What the checklist addresses | Implementation and remaining work |
| --- | --- | --- |
| V-222389, V-222390 | End inactive nonprivileged sessions after 15 minutes and administrative sessions after 10 minutes | GigaPuTTY applies 10 minutes to everyone in this preset. A terminal can become privileged after connection. |
| V-222444 | Keep sensitive data out of application logs | Disables session logs and recordings. Review audit metadata, device logging, external tools and any existing logs separately. |
| V-222523 through V-222528 | Multifactor authentication and PIV acceptance and verification where applicable | Local user sign-in does not implement CAC, PIV or other MFA. Support for a token on a remote SSH connection does not establish local MFA. |
| V-222536 through V-222541, V-222544 through V-222546 | Length, character classes, password changes, lifetime and history | Enforces at least 15 characters with uppercase, lowercase, a digit and a symbol. Words and names are allowed. Common or compromised passwords get a hint and are not refused. Does not enforce an eight-character change, one-day minimum, 60-day maximum or five-generation history. |
| V-222542, V-222543 | Cryptographic representations of application passwords and protected transmission | GigaPuTTY stores no copy of the user's master passphrase. It uses Argon2id for key protection. The restriction on stored outbound client credentials is a conservative local choice. Serial links and remote equipment need separate assessment. |
| V-222570 through V-222572, V-222588 | Validated cryptographic modules and approved integrity protection at rest | Hybrid HPKE and authenticated records protect data. FIPS validation of the deployed modules, signing, approval and rollback protection remain unresolved. |

A deployment review must also cover identity provisioning, least privilege,
audit generation and retention, remote device configuration, clipboard,
backups, swap and crash handling. The post-quantum component of profile
encryption does not establish compliance or guarantee an SSH peer uses
post-quantum key exchange.
