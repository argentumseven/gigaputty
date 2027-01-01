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

**Compare** or **Ctrl+F8** opens or resumes the comparison. **Back to
workspace** restores the terminal layout. Selecting a workspace tab goes
directly there. **Show terminal** docks the active terminal beside the
comparison when there is enough room. Use the two menus beneath it to
switch workspaces and sessions. **Maximize** fills the window with Compare
again. Click in the comparison to read it without sending keystrokes to
the device.

### Compare two live sessions

1. Connect both terminals and leave each at an idle command prompt.
   Choose **Compare**. For a new command run over an existing comparison,
   choose **Sessions…** in the comparison toolbar.
2. Choose the **workspace** and then the **session** on each side.
   The two sessions may share a workspace. Changing a workspace clears
   that side’s target. Reconnecting requires selecting the session again.
3. Open **Choose commands…**. Use **Add preset** to search by platform,
   task or command. Click a command or group to append it to the draft.
   You can edit the draft or paste your own commands, one per line.
   Nothing runs when you add a preset. Check that the commands work on
   your devices and software versions.
   - For two Linux servers, try `cat /etc/hosts` followed by `ip route show`.
   - **Platform** starts on **Auto** when Compare recognizes the platform.
     With **Same on both**, the filter defaults to **All platforms** if the
     two sessions differ or either is unknown. Compare uses the existing
     session detection and sends no probes.
   - Choose **Different on each side** for independent filters. For example,
     search for **BGP summary** on Cisco IOS and Juniper Junos. Put matching
     commands on the same line number. Compare shows the original output
     from each device.
   - To override detection, choose **All platforms** or a specific platform.
     After you add a preset, the picker remembers the choice for that draft.
     Choose **Auto** to follow detection again. Changing the target or
     selecting a reconnected session resets its filter and keeps your commands.
4. Check the destinations and every command. **Run and compare** sends
   real input to the two terminals. Use read-only commands with no
   passwords or interactive questions. The runner waits for the prompts
   between pairs and labels results by command number. Each side accepts
   up to 32 commands. An error leaves the previous comparison intact.
   **Stop** skips the remaining commands. Check both sessions because a
   command already sent can keep running.

### Refresh live results

Choose **Refresh…** to review the original devices and commands. Use
**Both sides**, **Left only** or **Right only**, then choose **All commands**
or one numbered command. Right-clicking a result line and choosing
**Refresh command 2…**, for example, opens the review with that command
selected. Check both previews before clicking the refresh button.

For example, run `cat hosts` and `cat routes` in two SSH sessions. If only
the second server's routes have changed, choose **Right only** and
**Command 2**. Only `cat routes` runs on the right. Both copies of
`hosts` and the left routes remain as captured. After a partial refresh,
different blocks can represent different points in time.

Ignored lines move with unchanged blocks. A changed block loses its old
line markers so new data stays visible. A capture error or cancellation
leaves the previous comparison intact. **Undo** restores the snapshots.
Neither operation can reverse commands on a device. A reconnected session
requires a new review through **Sessions…**.

### Compare text you already have

- **Quick comparison.** Select text in a terminal, right-click and choose
  **Compare selection on left**. With an empty comparison, you stay in
  the terminal. Select the other text in any session and choose **Compare
  selection on right**. The diff opens directly. Either side can go first.
  A **Replace** label means a side already has text. Use the **+** in
  Compare to start fresh. No commands, clipboard or temporary files are
  needed for these actions.
- **Previous output.** With no selection, **Save and compare** in the
  terminal menu takes the output under the pointer. **Recent** lets you pick an earlier response
  still in scrollback. The two source headers let you replace either side.
- **Replace a side.** With both sides filled, wait for the prompt in the
  docked terminal. Choose **Use last output…** or select text and choose
  **Use selection…**. Pick **Replace left** or **Replace right**. This
  replaces that entire side with a snapshot and sends no commands. The
  opposite side can still refresh its live results. **Undo** restores
  the previous snapshot and its refresh options.
- **Save a copy.** Right-click in a terminal to save a selection. **Save and
  compare** has the output under the pointer and the scrollback. In Compare, right-click a line or range, or use
  the download icon to save either source or the differences in the
  current view. Choose a new file name outside your protected profile.
  Exports are unencrypted. Whole sources include ignored lines.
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

File comparisons initially ignore recognized configuration timestamps and
byte counts. Live command runs and fresh quick comparisons start unfiltered.
Check **Filters** before relying on a match.
Terminal selections and recent outputs depend on the rendered text,
line wrapping and available scrollback. Live runs capture the response as
it arrives and depend on recognizable prompts and pagination. For a large or paginated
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
