# Profiles, passphrases and security presets

This guide shows how to set up profiles and what each choice protects. The
devices in the pictures are simulated and their names are invented. See the
[README](../README.md#where-things-are-kept) for storage, recovery and deletion,
and [security notes](security.md) for the design and its limits.

## Which kind of profile

| You want | Choose | What it costs |
| --- | --- | --- |
| No questions at the start on a computer that only you use | A profile without a passphrase that opens at the start | Anyone at your unlocked computer can use its saved passwords |
| Saved passwords that stay closed when someone else sits down | A profile with a master passphrase | You enter it at the start and after an idle sign-out |
| The same setup on a USB drive or another computer | A portable profile | The passphrase is the only protection of a lost drive |
| Work under restrictions modeled on a DISA STIG | A passphrase and the STIG hardening preset | No saved passwords, scripts, logs or local shells. Buttons work |

Saved data is encrypted in every case. The difference is what it takes to
open them. Each profile has its own connections, credentials, buttons,
settings and preset, so one computer can have a protected profile for
production and an open one for the lab.

## Create a profile

<img src="images/profile-create.png" width="640" alt="The dialog for a new profile: a name, a security preset, an optional passphrase with a list of what it needs, and a hint that a networking term is easier to guess">

1. Enter a name. Any name works. It is a label for the sign-in list and is
   never sent to a device. Your account name is filled in.
2. Choose a [security preset](#security-presets). **Default** changes nothing.
3. Enter a master passphrase twice, or leave both fields empty. STIG hardening
   needs a passphrase.
4. Click **Create user**.

## Choose a profile

The sign-in window lists every profile of this computer at the left, with its
name and its security preset.

<img src="images/profile-list.png" width="720" alt="The sign-in window: five profiles at the left with their names and security presets, and the passphrase field for the chosen one">

| Icon | Meaning |
| --- | --- |
| Green shield | STIG hardening |
| Closed lock | Opens with a passphrase |
| Open lock | Opens without a passphrase |

Click a profile, or use the arrow keys while the passphrase field is empty.
**New user…** below the list creates another one. **Delete profile…** deletes the
selected one with its key and everything in it, after you type `DELETE`. It does
not need the passphrase, so anybody who can start GigaPuTTY under your account can
do it. Nobody can undo it.

<img src="images/profile-delete.png" width="640" alt="The question before a profile is deleted, with its name, its folder and a field for the word DELETE">

Anyone who can start GigaPuTTY under your account on this computer sees this
list. On the disk, names and presets are encrypted.

A **portable** profile is listed by name once you have opened it on this
computer. Before that the list shows only an ID, because nothing in the folder
can be read without its passphrase. The name and preset are kept in the key
storage of your account, such as Windows Credential Manager. The
[README](../README.md#portable-profiles) says how to remove them from a
computer that is not yours.

## Open without a passphrase

Leave the passphrase empty and GigaPuTTY asks once whether you mean it.

<img src="images/profile-without-passphrase.png" width="720" alt="The question before a profile without a passphrase is created, with the switch to open it at the start">

With **Open this profile when GigaPuTTY starts** the sign-in window does not
appear anymore. One profile at a time can have this. You can change it at
sign-in or in **Settings → Profile security**.

<img src="images/profile-sign-in.png" width="720" alt="The sign-in window with a profile that needs no passphrase and opens at the start">

The other profiles are still there. Use **Switch user…** in **Profile
security** or in the command palette (**Alt+X**), or start the program with
`-profile-setup`. Setting a passphrase later turns this off.

## What a new passphrase needs

- At least 15 characters
- An uppercase letter and a lowercase letter
- A number
- A symbol. A space is allowed, but does not count as one

Words, names and dates are allowed. The rule is the same for every profile, so
a new passphrase is always good enough for STIG hardening.

The dialog marks each point while you type. If the passphrase looks easy to
guess, it says why. That is a hint and blocks nothing.

- **The rules do not make a passphrase strong.** `Password123456!` meets them.
  For a portable profile, a few unrelated words with a number and a symbol
  are a much better choice: anyone who has the files can guess without limit.
- **There is no way to recover a forgotten one.**

## Idle sign-out

A profile with a passphrase signs out after 15 minutes without input. Change
the time in **Profile security**, or choose **Never**. A countdown says how
many connections will end. Move the mouse or press a key to stay.

![A countdown above the terminal: signing out in 8 seconds, one connection ends with it](images/profile-idle.png)

Output of a device does not count as input. Afterwards the sign-in window says
when it happened and how many connections it ended, also if the window was minimized.

<img src="images/profile-signed-out.png" width="720" alt="The sign-in window with the time of the sign-out and one ended connection">

**Lock now** (**Ctrl+Shift+L**) hides the workspace and keeps its connections
open. With STIG hardening it signs out.

## Profile security

Click the badge with the name of your profile at the top, or open **Settings →
Profile security**. Rename, switch, export and delete are here, as are the
idle time and the passphrase.

![The settings for profile security: user, preset, idle time, lock and passphrase](images/profile-security.png)

## Security presets

**Default** changes nothing. **Custom** lets you turn off single features.
**STIG hardening** applies a fixed set of restrictions.

Choose one when you create the profile. It is in force from the first moment:

<img src="images/profile-create-stig.png" width="720" alt="The dialog for a new profile with STIG hardening: what it restricts, and a passphrase that is not optional">

Or change it later with **Profile security → Change security preset…**.
Applying a preset reopens the workspace and ends its connections.

<img src="images/profile-stig.png" width="680" alt="The STIG hardening preset with its restrictions">

A profile without a master passphrase needs one before STIG hardening: choose
**Set master passphrase…** in **Profile security**.

**Buttons.** They work with STIG hardening too. In every preset a button never has
a password in it and never sends a saved one. If there is one in the text, the
editor marks it, and the button is neither saved nor sent. Press **Enable** and type
the password in the terminal when the device asks.

<img src="images/profile-stig-buttons.png" width="720" alt="The button editor: the text of a button has a password in it, which is marked and will not be saved">

The [README](../README.md#passwords-in-buttons) has the details.

**Host keys with STIG hardening.** An unknown device is refused, and there is no
question to accept its key. Before the first connection, verify the key and do
one of these:

- Add it to `.ssh/known_hosts` in your home folder, the file that OpenSSH uses.
- Trust the authority that signs the keys of your devices: **Settings → Known
  hosts → Add authority**.

The preset does not make a system compliant. The
[control mapping](security.md#disa-references-and-limits) lists what it covers
and what is left to you.

## Why these passphrase rules

The length and the kinds of characters are those of the DISA application STIG.
They are the same for every preset, so a profile can change to STIG hardening
later without a new passphrase. The
[security notes](security.md#passphrase-rules-and-their-sources) explain what
DISA and NIST documents say about this and where they disagree.
