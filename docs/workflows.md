# Workflow review

This comparison used public project documentation. The SecureCRT integration
and the two WinGet descriptions are secondary sources. The review identifies
useful workflows. It does not establish vendor compatibility or feature parity.
The other products were not installed or benchmarked.

| Reference | Workflow reviewed | GigaPuTTY choice |
| --- | --- | --- |
| [SecureCRT community tools](https://github.com/jamiecaesar/securecrt-tools/blob/master/README.rst) | Session organization and collecting router configurations | Name SecureCRT in the migration picker. Review imported folders and steps, then reuse configuration capture and comparison |
| [Tether](https://github.com/WhileEndless/Tether/blob/main/README.md) | Reattaching a remote shell through tmux | Opt in to a server-side tmux command. This requires tmux and uses a single named session. The UI does not mirror the remote pane tree |
| [OpenCRT](https://github.com/kaphonui/OpenCRT/blob/main/README.md) | Search, select and connect from the keyboard | Arrow keys and Enter in quick connect, plus indexed folder and session lookup |
| [MobaXterm in WinGet](https://github.com/microsoft/winget-pkgs/blob/master/manifests/m/Mobatek/MobaXterm/26.7.0.5580/Mobatek.MobaXterm.locale.en-US.yaml) | Tabbed administration with SSH tools and highlighting | Keep file panes and rule sets together with the terminal. Hide unused tool groups in Settings |
| [WindTerm](https://github.com/kingToolbox/WindTerm/blob/master/README.md) | Serial consoles, split views and remote shells | Driver-level handshaking, adapter details, checked paste and existing tiling controls |
| [Tabby](https://github.com/Eugeny/tabby/blob/master/README.md) | Split panes and remembering sessions | Keep tile and workspace controls. Restore eligible connections using saved IDs or restricted address fields |
| [Termius in WinGet](https://github.com/microsoft/winget-pkgs/blob/master/manifests/t/Termius/Termius/10.4.1/Termius.Termius.locale.en-US.yaml) | Split views and sending to several hosts | Visible membership, production review and results per destination for pastes and macros. A reconnect removes a recipient |
| [XPipe](https://github.com/xpipe-io/xpipe/blob/master/README.md) | Portable connection collections and vault synchronization | Encrypted file exchange with preview, conflict checks and undo. Keep credentials local |
| [Termix](https://github.com/Termix-SSH/Termix/blob/main/README.md) | Quick connect, snippets and a command palette | Reuse Alt+X, snippets and button bars. Private quick connect avoids saving one-off access |
| [SelfCmd](https://github.com/Rocky-Works/selfcmd-releases/blob/main/README.md) | SSH management and automation | Reuse an eligible authenticated SSH connection for administration tools. Review privileged output triggers and restrict scripting through policy |

## Two practical workflows

**Network equipment.** Choose the network layout in Settings, import a small
batch of PuTTY, SecureCRT or OpenSSH sessions, then check each destination
and its production flag. Use **Copy as a new session** to edit a separate
profile. Review any shared login and sign-in steps before saving. Pick the
appropriate vendor paging command and use the button bar that matches the
device. Capture a baseline with a read-only command. Run the same capture
after a change to compare results. Configuration output can contain secrets.

**Server administration.** Select the server layout and open a test host
with Alt+Q. Use Ctrl+1 or Ctrl+2 for another tile. Alt+A opens a second
connection. A tool can reuse an open SSH client when the saved ID and
configuration still match. Temporary, deleted and pending tabs are excluded.
Changing the saved profile can require reopening the tool connection.
Enable tmux reattachment only on hosts where the command is available.
Sessions using the same account and tmux name can see the same remote shell.

For keyboard shortcuts, safe paste modes, storage and recovery see the
[README](../README.md). For test limitations see [verification](verification.md).
