# Profiles, passphrases and security presets

This guide shows how to set up profiles and what each choice protects. The
devices in the pictures are simulated and their names are invented. See the
[README](../README.md#where-things-are-kept) for storage, recovery and reset,
and [security notes](security.md) for the design and its limits.

## Which kind of profile

| You want | Choose | What it costs |
| --- | --- | --- |
| No questions at the start on a computer that only you use | A profile without a passphrase that opens at the start | Anyone at your unlocked computer can use its saved passwords |
| Saved passwords that stay closed when someone else sits down | A profile with a master passphrase | You enter it at the start and after an idle sign-out |
| The same setup on a USB drive or another computer | A portable profile | The passphrase is the only protection of a lost drive |
| Work under restrictions modeled on a DISA STIG | A passphrase and the STIG hardening preset | No saved passwords, buttons, scripts, logs or local shells |

Saved data is encrypted in every case. The difference is what it takes to
open them. Each profile has its own connections, credentials, buttons,
settings and preset, so one computer can have a protected profile for
production and an open one for the lab.

## Create a profile

<img src="images/profile-create.png" width="640" alt="The dialog for a new profile: a name, an optional passphrase with a list of what it needs, and a hint that a networking term is easier to guess">

1. Enter a name. Any name works. It is a label for the sign-in list and is
   never sent to a device. Your account name is filled in.
2. Enter a master passphrase twice, or leave both fields empty.
3. Click **Create user**.

## Open without a passphrase

Leave the passphrase empty and GigaPuTTY asks once whether you mean it.

<img src="images/profile-without-passphrase.png" width="640" alt="The question before a profile without a passphrase is created, with the switch to open it at the start">

With **Open this profile when GigaPuTTY starts** the sign-in window does not
appear anymore. One profile at a time can have this. You can change it at
sign-in or in **Settings → Profile security**.

<img src="images/profile-sign-in.png" width="640" alt="The sign-in window with a profile that needs no passphrase and opens at the start">

The other profiles are still there. Use **Switch user…** in **Profile
security** or in the command palette (**Alt+X**), or start the program with
`-profile-setup`. Setting a passphrase later turns this off.

## What a new passphrase needs

| | Normal | STIG hardening |
| --- | --- | --- |
| Length | 12 characters | 15 characters |
| Uppercase letter | yes | yes |
| Lowercase letter | yes | yes |
| Number | yes | yes |
| Symbol, a space is none | yes | yes |
| Words, names, dates | allowed | allowed |

The dialog marks each point while you type. If the passphrase looks easy to
guess, it says why. That is a hint and blocks nothing.

- **Existing passphrases keep working.** The rules apply when you set or
  change one.
- **The rules do not make a passphrase strong.** `Password123!` meets them.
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

<img src="images/profile-signed-out.png" width="640" alt="The sign-in window with the time of the sign-out and one ended connection">

**Lock now** (**Ctrl+Shift+L**) hides the workspace and keeps its connections
open. With STIG hardening it signs out.

## Profile security

Click the badge with the name of your profile at the top, or open **Settings →
Profile security**. Rename, switch, export and reset are here, as are the
idle time and the passphrase.

![The settings for profile security: user, preset, idle time, lock and passphrase](images/profile-security.png)

## Security presets

**Default** changes nothing. **Custom** lets you turn off single features.
**STIG hardening** applies a fixed set of restrictions.

<img src="images/profile-stig.png" width="680" alt="The STIG hardening preset with its restrictions, and the note that the passphrase is too short for it">

In this picture the passphrase has 14 characters, so the preset cannot be
applied yet. Choose **Change master passphrase…** first. Applying a preset
reopens the workspace and ends its connections.

The preset does not make a system compliant. The
[control mapping](security.md#disa-references-and-limits) lists what it covers
and what is left to you.

## Why these passphrase rules

Up to v0.1.7, GigaPuTTY refused a passphrase when common words, names, dates or
patterns made it easy to guess by its own estimate, and did not ask for kinds
of characters. Now it asks for those, and the estimate is only a hint. The
[security notes](security.md#passphrase-rules-and-their-sources) explain what
DISA and NIST documents say about this and where they disagree.
