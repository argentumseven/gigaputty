# Local user security

The [security guide](../SECURITY.md) explains
[post-quantum profile encryption](../SECURITY.md#post-quantum-encryption),
[SSH key exchange](../SECURITY.md#checking-the-ssh-key-exchange) and how
to report a vulnerability. The [profile guide](profiles.md) shows the
dialogs. These notes cover local users, SSH revocation and STIG controls.

Each GigaPuTTY user owns a separate data folder, hybrid encryption key,
vault, preferences and security preset. Switching users shuts down the
previous backend. The picker authenticates local display names and the name of
each security preset without opening the per-user data key. Both are only for
the list: the preset that counts is stored inside the profile, and opening the
profile corrects the copy. Anyone who can start GigaPuTTY under the same
computer account can read the list. A protected local user needs both a
computer-held secret and a master passphrase. Insecure sign-in uses the
local secret alone. Local keys are scoped to the original location.

One user with insecure sign-in can be opened when the program starts. The
file `local-users/start` holds the name of that user's folder. It is compared
with the folders that exist and has no effect for a user with a passphrase or
a portable user. Changing it can only open a user that the sign-in window
would open as well.

A portable user can sign in on another computer with just the folder and
master passphrase. The sign-in screen shows a public ID until the name and the
preset can be decrypted. A computer where the profile was opened then keeps
both in the key storage of the account, for the list only. They are found by
the public ID, are not authenticated and unlock nothing. Deleting the profile
there removes them, and so does a new passphrase for the old ID. Without key
storage the list stays with the ID. The portable envelope uses the same Argon2id cost as local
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
apply. Changing the passphrase or deleting the profile cannot revoke a portable backup.
See [portable profiles](../README.md#portable-profiles).

App users share the computer's security context. An untrusted program
running under that sign-in can reach local key storage, damage files,
or inspect an unlocked process. A passphrase improves protection against
offline access. Anyone at sign-in can deliberately erase a selected user.
Do not share the same system login between mutually untrusted people.

## Memory protection

GigaPuTTY requests locked memory for key pages and wipes those pages when
released. The operating system can refuse a lock, for example when the
account reaches its memory locking limit. A failure to allocate or protect
a page raises a warning at startup or in **Settings → Profile security**.
The warning stays visible there until the process exits. Check the system's
memory limits, swap protection and crash dump settings before handling
sensitive credentials. These controls cannot guarantee that every temporary
copy made by the runtime, a library or a child process stays out of swap.

## SSH host key revocation

Each user has a separate list of trusted and revoked SSH public keys. Under
**Settings → Known hosts**, verify the SHA-256 fingerprint independently.
**Saved keys → Delete** removes just the selected grant. **Revoke** removes every local
grant for the same key, including other addresses and SSH signing authority
entries. The encrypted profile records a UTC time and optional reason.
Keep secrets out of that note. Changes are committed together. If the
reviewed list has changed in another window, refresh and review it again.

In **Revocation list**, **Import file** and **Paste keys** accept one
OpenSSH public key, full `SHA256:` fingerprint or `known_hosts` entry per
line. Use UTF-8 text up to 1 MiB, 2,048 entries and 16 KiB per line.
Unmarked host keys and SSH authority entries start unchecked. Review the
selection and affected grants before confirming. File comments are ignored.
An export contains only selected public fingerprints, one per line.

When the public key is available, GigaPuTTY saves a standard OpenSSH
`@revoked` record. A fingerprint without a matching saved key uses a
GigaPuTTY-specific record in the encrypted profile. Older releases and
external OpenSSH tools cannot enforce fingerprint-only blocks. Use
v0.1.15 or later in every window that opens the profile.

A block applies to new SSH handshakes at every address in this profile,
including a host using that key in a certificate and OpenSSH certificates
signed by a blocked authority. It takes precedence over trust in the system
`known_hosts` file. Disconnect existing sessions and tunnels separately.
The app rechecks the reviewed keys before accepting a pending prompt.

A failed attempt shows **SSH connection blocked** with a full, copyable
fingerprint. Use **Review block** for the exact profile entry. If you closed
the popup, select **Block details** on the disconnected session. A block
from `~/.ssh/known_hosts` cannot be removed in the profile. If both sources
block the key, both must be addressed. The app will not retry automatically.

**Forget all** covers all saved server entries even when filters are active.
It preserves revocations and only includes SSH authorities if you opt in.
**Remove block** requires confirmation.
It does not recreate deleted entries. An independent trust source can accept
the key immediately. This control cannot change another user's trust files
or a previously exported backup. Manage X.509 revocation lists separately
under **Settings → Certificates**. **Reload lists** rereads the local files,
even if their size and modification time stayed the same.

## Internal presets

Administrator policy is the floor for every profile. Changing the local
preset restarts the workspace. Default uses normal settings. Custom adds
the restrictions chosen in Profile security. STIG hardening applies a
fixed set including every feature restriction supported by machine policy.
It forces the Modern SSH algorithm list even if the saved session has a
custom list. Modern allows both hybrid and classical key exchange.

| Control | STIG hardening behavior |
| --- | --- |
| Access | Requires a qualifying master passphrase. Manual lock or 10 minutes of inactivity signs out, including when minimized. |
| Credentials | Blocks the stored vault, including login and enable passwords, proxy secrets and automation tokens. Leaves earlier encrypted entries intact. Temporary logins expire on sign-out. |
| Connections | Direct SSH-2, SFTP, SCP and serial consoles. Requires a trusted SSH host. Blocks proxies, jump hosts, SSH agent use, forwarding, automatic login steps, custom keepalive text and automatic reconnect. |
| Transfers | Blocks FTP, FTPS, TFTP and X/Y/ZMODEM, including remote requests to start ZMODEM. Only modern SSH connections can share a file channel. |
| Tools | Disables local shells, all local servers, automatic actions, scripts, automation, the local API, browser launches, automatic key installation and broadcast typing. |
| Buttons, macros, snippets | Work when a user starts them. Several sessions at once always need a confirmation. They cannot retrieve saved passwords. Keep literal secrets out of the text in every preset. |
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
fields and review external log destinations.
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
| [V-222554](https://www.stigviewer.com/stigs/application_security_and_development/2025-09-09/finding/V-222554) | Do not display passwords as clear text | Password fields are masked and cannot be copied. Terminal macros cannot type saved passwords. They send a hidden answer only to a recognized prompt that hides input. |
| [V-222642](https://www.stigviewer.com/stigs/application_security_and_development/2025-09-09/finding/V-222642) | No authentication data embedded in code, scripts, configuration or similar files | Every preset blocks saving or sending recognized password patterns in buttons, macros and snippets. The check covers common commands, options, URLs and answers to a password question. It cannot recognize every password, so review your own buttons. |
| V-222570 through V-222572, V-222588 | Validated cryptographic modules and approved integrity protection at rest | Hybrid HPKE and authenticated records protect data. FIPS validation of the deployed modules, signing, approval and rollback protection remain unresolved. |

### Passphrase rules and their sources

The rule for a new master passphrase is a length and four kinds of
characters. Words and names are allowed. The sources do not agree on this:

| Source | What it asks for | What GigaPuTTY does |
| --- | --- | --- |
| Application Security and Development STIG, [V-222536](https://www.stigviewer.com/stigs/application_security_and_development/2025-09-09/finding/V-222536) to V-222540 | 15 characters with an uppercase letter, a lowercase letter, a number and a special character | Enforced for every new passphrase, whatever the preset |
| The same STIG, [V-222541](https://www.stigviewer.com/stigs/application_security_and_development/2025-09-09/finding/V-222541) and [V-222546](https://www.stigviewer.com/stigs/application_security_and_development/2025-09-09/finding/V-222546) | Eight changed characters, no reuse of the last five | Not enforced. No old passphrase or its hash is kept to compare with |
| Red Hat Enterprise Linux 9 STIG, [V-258110](https://www.stigviewer.com/stigs/red_hat_enterprise_linux_9/2025-05-14/finding/V-258110) | No dictionary words | A hint. This rule is for the accounts of that system |
| Web Server SRG, [V-264348](https://www.stigviewer.com/stigs/web_server_security_requirements_guide/2025-09-10/finding/V-264348) | New passwords are checked against a list of common, expected or compromised ones | A hint |
| [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b/passwords) | A list of blocked passwords and no rules about kinds of characters | The opposite choice, in favor of the STIG |

The rules found in the application STIG do not mention dictionary words. The
complete checklist was not available for a search, so this is no proof that
none of its rules does. If an assessor asks for a list of blocked passwords,
the hint does not meet that.

Rules about characters are easy to check and say little about guessing. The
hint comes from an offline estimate of the guesses that a passphrase takes. It
never contains any part of the passphrase. Argon2id slows down every guess,
and the key of a local profile also needs the secret that this computer keeps.
A portable profile has no such secret. Choose a long passphrase for it.

### What remains outside

A deployment review must also cover identity provisioning, least privilege,
audit generation and retention, remote device configuration, clipboard,
backups, swap and crash handling. The post-quantum component of profile
encryption does not establish compliance or guarantee an SSH peer uses
post-quantum key exchange.
