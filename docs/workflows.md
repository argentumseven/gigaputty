# Workflow review

This comparison used public project documentation. The two WinGet
descriptions are secondary sources. The review identifies
useful workflows. It does not establish vendor compatibility or feature parity.
The other products were not installed or benchmarked.

| Reference | Workflow reviewed | GigaPuTTY choice |
| --- | --- | --- |
| [Tether](https://github.com/WhileEndless/Tether/blob/main/README.md) | Reattaching a remote shell through tmux | Opt in to a server-side tmux command. This requires tmux and uses a single named session. The UI does not mirror the remote pane tree |
| [OpenCRT](https://github.com/kaphonui/OpenCRT/blob/main/README.md) | Search, select and connect from the keyboard | Direct addresses in quick connect, saved sessions in the palette and sidebar |
| [MobaXterm in WinGet](https://github.com/microsoft/winget-pkgs/blob/master/manifests/m/Mobatek/MobaXterm/26.7.0.5580/Mobatek.MobaXterm.locale.en-US.yaml) | Tabbed administration with SSH tools and highlighting | Open file and rule dialogs from the terminal toolbar. Hide unused tool groups in Settings |
| [WindTerm](https://github.com/kingToolbox/WindTerm/blob/master/README.md) | Serial consoles, split views and remote shells | Driver-level handshaking, adapter details, checked paste and existing tiling controls |
| [Tabby](https://github.com/Eugeny/tabby/blob/master/README.md) | Split panes and remembering sessions | Keep tile and workspace controls. Restore eligible connections using saved IDs or restricted address fields |
| [Termius in WinGet](https://github.com/microsoft/winget-pkgs/blob/master/manifests/t/Termius/Termius/10.4.1/Termius.Termius.locale.en-US.yaml) | Split views and sending to several hosts | Explicit destination selection and production review for pastes and macros. A reconnect removes a recipient |
| [XPipe](https://github.com/xpipe-io/xpipe/blob/master/README.md) | Portable connection collections and vault synchronization | Encrypted file exchange with preview, conflict checks and undo. Keep credentials local |
| [Termix](https://github.com/Termix-SSH/Termix/blob/main/README.md) | Quick connect, snippets and a command palette | Reuse Alt+X, snippets and button bars. Private quick connect avoids saving one-off access |
| [SelfCmd](https://github.com/Rocky-Works/selfcmd-releases/blob/main/README.md) | SSH management and automation | Reuse an eligible authenticated SSH connection for administration tools. Review privileged output triggers and restrict scripting through policy |

## Two practical workflows

**Network equipment.** Choose the network layout in Settings, import a small
batch of PuTTY, OpenSSH or CSV sessions, then check each destination
and its production flag. Duplicate a session to edit a separate copy. Review any shared login and sign-in steps before saving. Pick the
appropriate vendor paging command and use the button bar that matches the
device. Capture a baseline with a read-only command. Run the same capture
after a change to compare results. Configuration output can contain secrets.

**Server administration.** Select the server layout and open a test host
with Alt+Q. Use Ctrl+1 or Ctrl+2 for another tile. Alt+A opens a second
connection. To compare two hosts, drag a name from the bar above the tiles
beside the other tile. A tool can reuse an open SSH client when the saved ID and
configuration still match. Temporary, deleted and pending tabs are excluded.
Changing the saved profile can require reopening the tool connection.
Enable tmux reattachment only on hosts where the command is available.
Sessions using the same account and tmux name can see the same remote shell.

For keyboard shortcuts, safe paste modes, storage and recovery see the
[README](../README.md). For test limitations see [verification](verification.md).

## Compare files and command output

GigaPuTTY keeps the comparison in memory. **Compare** or
**Ctrl+F8** opens the panel. Click the terminal to continue typing there.
Click in the comparison to read it without sending keystrokes to the device.

- **Two servers.** Run `cat /etc/hosts` on the first server and choose
  **Set baseline** below the terminal or in its context menu. Use the
  session selector below the terminal to switch servers. Run the command
  on the second server and choose **Compare with baseline**. If both
  commands have run already, **Recent** lets you choose outputs that are
  still in scrollback. The two source headers let you replace either side.
- **Before and after.** Set the baseline before you make your change.
  Run the command again and compare. **Follow** listens for future runs
  of the same command at the same prompt in the second session. You run
  each command yourself. Follow stays active when the panel is hidden.
  It stops on disconnect or swap. It requires recognizable command echoes
  and prompts, and is unavailable for excerpts, private sessions, STIG
  and sessions with command history disabled.
- **Two files.** Drag two local text files together from your file manager
  onto the workspace or the Compare panel. The first file delivered by the
  file manager goes on the left, the second on the right. Check the names
  and use the center arrows to swap them if needed. You can also choose
  **Compare files** in the toolbar or command palette and select **Open**.
- **One file at a time.** With Compare open, drop a file on the highlighted
  side. Either side can go first. A single drop when Compare is closed starts
  a new baseline. To mix files with command output, use the other side’s
  source menu. **Open file** works across folders. **Paste** previews the
  clipboard as read-only text. Dropping a file never sends it to the device.
  A failed pair leaves both sides intact. **Undo** restores replaced snapshots.
- **Excerpts.** Select terminal text before taking each snapshot. Excerpts
  captured inside recognized outputs retain the original line numbers.
  Use the scope menu to return to the full outputs or focus a configuration
  section. In Compare, drag over lines or Shift-click to select a range,
  then right-click and choose **Focus selection**.

Click a line number on either side to ignore it. Its violet dot stays
visible while the other lines realign. Click again to restore it. Right-click
a paired row to ignore both lines. Click the ignored count to review and
restore exclusions. A new capture starts with no ignored lines on that side.
The arrows move between changes. **All lines** also shows unchanged blocks.

**Filters** initially ignores recognized configuration timestamps and byte
counts. Review spacing and pattern filters before relying on a match.
Terminal captures use rendered text and depend on the device prompt,
wrapping, pagination and available scrollback. For a large or paginated
output, open the original text files instead. Compare accepts nonempty
UTF-8 text up to 8 MiB, 100,000 lines and 16 KiB per line. It rejects
control characters and hidden formatting that could disguise a difference.

**Copy selected lines** skips ignored lines and folded blocks.
**Copy diff** previews changes in the current view. Manually ignored lines
are listed by number. A pattern filter can still leave sensitive data in
a changed line. Check the preview before sending text to the clipboard.
**New** starts another comparison and can be undone. **Clear comparison**
discards the snapshots and undo history. It leaves the terminal scrollback,
original files and system clipboard alone.
