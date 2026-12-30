# Unreleased changes since v0.1.12

## Before editing files or running scripts

- The remote editor checks the connection and original file again before saving. On SFTP servers with atomic rename, it stages the replacement privately and verifies the result before renaming. Replacement can change hard links, access rules and security labels. Avoid concurrent edits.
- **Save in place** asks for confirmation when atomic replacement or private staging is unavailable. Make a backup first. An interrupted write can damage the file. STIG mode blocks in-place saves.
- JavaScript and Python scripts using `term.run(command)` wait for a recognized command prompt. For a custom shell, wait for it to be ready before passing an explicit prompt as the second argument. An explicit prompt sends the command immediately. Check the terminal before retrying a timeout.

## Connections, logging and automation

- **PROD CHECK** on an unsaved connection means it matches a saved production endpoint and route, or the saved list could not be checked. Open the connection details to see why. Verify the device independently. The check adds confirmations without copying credentials or changing saved classifications.
- A failed syslog file stops recording for that sender. Other senders can continue within the shared quota. An internal error in an SSH session can now close the affected connection while keeping other tabs open.
- If an encrypted log ends with a partial record, **Settings → Profile security → Export readable copy** can recover verified records to a separate, marked **plaintext** file. Protect the copy. The original stays unchanged. Failed authentication blocks recovery, and STIG mode disables readable export.
- Interrupted automation jobs report failures. When a successful playbook with a host recap or a successful Terraform apply leaves an output stream open, GigaPuTTY warns about missing output. Verify the device state before retrying. Incomplete input to inventory, target checks or planning still stops the operation.

## Acknowledgments

Thanks to [DragonDrew](https://github.com/DragonDrew) for [PR #14](https://github.com/argentumseven/gigaputty/pull/14). It contributed per-sender syslog handling, session fault isolation, Windows test certificate cleanup, parallel validation and regression tests. Its reports and patches also informed the revised file editor, log recovery, production checks and automation handling.
