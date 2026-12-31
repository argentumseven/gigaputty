package desktop

import (
	"image"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/io/event"
	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// command is something the program does, for menus, shortcuts and the
// palette. t is the session in front, which can be nil.
type command struct {
	id, name, icon, group, keys string
	also                        []string
	when                        func(u *UI, t *tab) bool
	on                          func(u *UI, t *tab) bool
	run                         func(u *UI, t *tab)
}

var commands []command
var commandByID = map[string]*command{}

func any1(u *UI, t *tab) bool    { return t != nil }
func term(u *UI, t *tab) bool    { return t != nil && !model.FilesOnly(t.info.Session.Protocol) }
func online(u *UI, t *tab) bool  { return t != nil && t.online() }
func several(u *UI, _ *tab) bool { return len(u.ws().root.leaves()) > 1 }
func others(u *UI, _ *tab) bool  { return len(u.ws().tiles()) > 1 }
func spaces2(u *UI, _ *tab) bool { return len(u.spaces) > 1 }

// connected tells whether a session is open or on its way.
func (t *tab) connected() bool { return t.info.State == "open" || t.info.State == "connecting" }

func init() {
	add := func(group string, list ...command) {
		for _, c := range list {
			c.group = group
			commands = append(commands, c)
		}
	}
	loggable := func(u *UI, t *tab) bool { return online(u, t) && !t.info.Private && t.info.Logging == "" }
	add("Window", command{id: "palette", name: "Command palette", icon: "search", keys: "Alt+X", run: func(u *UI, _ *tab) { u.palette1() }})
	add("Sessions",
		command{id: "open", name: "Quick connect…", icon: "link", keys: "Alt+Q", run: func(u *UI, _ *tab) { u.quickConnect() }},
		command{id: "new-session", name: "New session…", icon: "plus", run: func(u *UI, _ *tab) { u.session(model.Session{Protocol: "ssh"}) }},
		command{id: "admin-shell", name: transport.AdminAction, icon: "shield", when: func(u *UI, _ *tab) bool { return len(u.state.Shells) > 0 }, run: func(u *UI, _ *tab) { u.adminShell("") }},
		command{id: "local-shell", name: "New local shell", icon: "script", keys: "Alt+T", when: func(u *UI, _ *tab) bool { return len(u.state.Shells) > 0 }, run: func(u *UI, _ *tab) { u.startShell("", "", false) }},
		command{id: "connection", name: "Connection details…", icon: "help", when: any1, run: func(u *UI, t *tab) { u.details(t) }},
		command{id: "connection-security", name: "Connection security…", icon: "lock", when: func(_ *UI, t *tab) bool { return t.hasSecurity() }, run: func(u *UI, t *tab) { u.securityDetails(t) }},
		command{id: "duplicate", name: "Open the same session again", icon: "copy", keys: "Alt+A", when: any1, run: func(u *UI, t *tab) { u.launch(t.info.Session, t.info.Private) }},
		command{id: "connect", name: "Connect again", icon: "again", keys: "Alt+R", when: func(u *UI, t *tab) bool { return t != nil && !t.connected() }, run: func(u *UI, t *tab) { t.start() }},
		command{id: "disconnect", name: "Disconnect", icon: "x", when: func(u *UI, t *tab) bool { return t != nil && t.connected() }, run: func(u *UI, t *tab) { go u.a.Disconnect(t.info.ID) }},
		command{id: "close", name: "Close the tab", icon: "x", keys: "Alt+W", when: func(u *UI, _ *tab) bool { return u.front() != nil }, run: func(u *UI, _ *tab) { u.closeTab(u.front()) }},
		command{id: "close-others", name: "Close all other tabs of the workspace…", when: func(u *UI, _ *tab) bool { return len(u.ws().all()) > 1 }, run: func(u *UI, _ *tab) { u.closeOthers() }},
		command{id: "session-settings", name: "Settings of this session…", icon: "gear", when: any1, run: func(u *UI, t *tab) { u.session(t.toSave()) }},
		command{id: "criticality", name: "Set the criticality of this device…", icon: "gauge", when: func(u *UI, t *tab) bool {
			return t != nil && t.info.Session.Protocol != "local" && u.sessionByID(t.info.Session.ID) != nil
		}, run: func(u *UI, t *tab) { u.askCriticality([]model.Session{t.info.Session}, t.title()) }},
		command{id: "import", name: "Import sessions…", icon: "folder", run: func(u *UI, _ *tab) { u.importDialog() }},
		command{id: "export", name: "Export all sessions as CSV…", when: func(u *UI, _ *tab) bool { return len(u.state.Sessions) > 0 }, run: func(u *UI, _ *tab) { u.export(false) }},
		command{id: "export-notes", name: "Export CSV with notes…", when: func(u *UI, _ *tab) bool {
			return slices.ContainsFunc(u.state.Sessions, func(s model.Session) bool { return s.Notes != "" })
		}, run: func(u *UI, _ *tab) {
			u.confirmDanger("Include notes in a plain-text CSV?", "Look through the notes for passwords, customer information and other sensitive details first.", "Include notes", func() { u.export(true) })
		}},
		command{id: "exchange", name: "Encrypted sync…", run: func(u *UI, _ *tab) { u.settings("Encrypted sync") }},
	)
	add("Terminal",
		command{id: "copy", name: "Copy", icon: "copy", keys: "Alt+C", also: []string{"Ctrl+Shift+C", "Ctrl+Insert"}, when: func(u *UI, t *tab) bool { return t != nil && t.selected }, run: func(u *UI, t *tab) { u.copy(t.selection()) }},
		command{id: "select-all", name: "Select everything", when: term, run: func(u *UI, t *tab) { t.selectAll() }},
		command{id: "copy-all", name: "Copy all of the output", icon: "copy", when: term, run: func(u *UI, t *tab) { u.copy(t.all()) }},
		command{id: "keep", name: "Keep the last output to compare", icon: "plus", when: term, run: func(u *UI, t *tab) { u.takeCompare(t, "", outputID{}, -1) }},
		command{id: "compare", name: "Compare outputs…", icon: "split", keys: "Ctrl+F8", run: func(u *UI, _ *tab) { u.toggleCompare() }},
		command{id: "compare-sessions", name: "Compare sessions…", icon: "split", when: func(u *UI, _ *tab) bool { return u.mayCompareCommands() }, run: func(u *UI, _ *tab) { u.sessionCompare() }},
		command{id: "compare-files", name: "Compare files…", icon: "files", run: func(u *UI, _ *tab) { u.compareFiles(-1) }},
		command{id: "compare-current", name: "Compare selection or last output…", icon: "split", when: func(u *UI, t *tab) bool {
			return term(u, t) && u.comparison != nil && u.comparison.populated()
		}, run: func(u *UI, _ *tab) { u.captureCurrent() }},
		command{id: "quiet", name: "Tell me when the output stops", icon: "bell", when: online, on: func(u *UI, t *tab) bool { return t != nil && t.quiet }, run: func(u *UI, t *tab) { t.tellWhenQuiet() }},
		command{id: "paste", name: "Paste", icon: "note", keys: "Alt+V", also: []string{"Ctrl+Shift+V", "Shift+Insert"}, when: online, run: func(u *UI, t *tab) { u.paste(t, false) }},
		command{id: "paste-preview", name: "Paste with preview…", when: online, run: func(u *UI, t *tab) { u.paste(t, true) }},
		command{id: "find", name: "Find in the output", icon: "search", keys: "Alt+E", when: term, run: func(u *UI, t *tab) { t.openFind() }},
		command{id: "clear", name: "Clear the output", icon: "trash", when: term, run: func(u *UI, t *tab) { t.wipe(); u.problem(u.a.ClearOutput(t.info.ID)) }},
		command{id: "purge", name: "Purge the commands of this session…", icon: "trash", when: term, run: func(u *UI, t *tab) { u.purge(t) }},
		command{id: "reset", name: "Reset the terminal", icon: "again", when: term, run: func(u *UI, t *tab) { t.output([]byte("\x1bc")) }},
		command{id: "bigger", name: "Larger text", keys: "Ctrl+=", run: func(u *UI, _ *tab) { u.zoom(1) }},
		command{id: "smaller", name: "Smaller text", keys: "Ctrl+-", run: func(u *UI, _ *tab) { u.zoom(-1) }},
		command{id: "break", name: "Send a break", icon: "script", keys: "Ctrl+Pause", when: online, run: func(u *UI, t *tab) {
			u.task(func() error { return u.a.SendBreakAt(t.info.ID, t.info.Generation) })
		}},
		command{id: "history", name: "Command history", icon: "history", keys: "Ctrl+F5", on: showing("history"), run: func(u *UI, _ *tab) { u.toggleHistory() }},
		command{id: "config", name: "Save the configuration…", icon: "copy", when: online, run: func(u *UI, t *tab) { u.capture(t) }},
		command{id: "transfer", name: "Transfer files over the terminal…", icon: "files", when: online, run: func(u *UI, t *tab) { u.transfer(t) }},
		command{id: "log", name: "Log to a file, on or off", icon: "note", keys: "Ctrl+F3", on: func(u *UI, t *tab) bool { return t != nil && t.info.Logging != "" }, when: online, run: func(u *UI, t *tab) {
			if t.info.Logging != "" {
				u.stopLog(t)
			} else {
				u.startLog(t)
			}
		}},
		command{id: "log-start", name: "Start logging to a file", icon: "note", when: loggable, run: func(u *UI, t *tab) { u.startLog(t) }},
		command{id: "log-stop", name: "Stop logging", icon: "note", when: func(u *UI, t *tab) bool { return t != nil && t.info.Logging != "" }, run: func(u *UI, t *tab) { u.stopLog(t) }},
		command{id: "log-to", name: "Log to a file of your choice…", icon: "note", when: loggable, run: func(u *UI, t *tab) { u.logTo(t) }},
		command{id: "record", name: "Record what I type as a button", icon: "edit", on: func(u *UI, t *tab) bool { return t != nil && t.info.Recording }, when: func(u *UI, t *tab) bool { return online(u, t) && !t.info.Private }, run: func(u *UI, t *tab) { u.record(t) }},
		command{id: "record-stop", name: "Stop recording", when: func(u *UI, t *tab) bool { return t != nil && t.info.Recording }, run: func(u *UI, t *tab) { u.record(t) }},
		command{id: "broadcast", name: "Type into all tiles", icon: "all", keys: "Alt+G", on: func(u *UI, _ *tab) bool { return len(u.cast) > 0 }, when: func(u *UI, _ *tab) bool {
			return len(u.cast) > 0 || slices.ContainsFunc(u.ws().all(), func(t *tab) bool { return !t.blank && t.online() })
		}, run: func(u *UI, _ *tab) { u.broadcast() }},
	)
	for _, d := range []struct{ side, key, where string }{{sideLeft, "Left", "to the left"}, {sideRight, "Right", "to the right"}, {sideUp, "Up", "above"}, {sideDown, "Down", "below"}} {
		add("Tiles", command{id: "focus-" + d.side, name: "Go to the tile " + d.where, keys: "Alt+" + d.key, when: several, run: func(u *UI, _ *tab) { u.beside(d.side, false) }})
	}
	for _, d := range []struct{ side, where string }{{sideLeft, "to the left"}, {sideRight, "to the right"}, {sideUp, "above"}, {sideDown, "below"}} {
		add("Tiles", command{id: "move-" + d.side, name: "Move the tile " + d.where, when: several, run: func(u *UI, _ *tab) { u.beside(d.side, true) }})
	}
	add("Tiles",
		command{id: "next-tile", name: "Next tile", keys: "Alt+`", when: several, run: func(u *UI, _ *tab) { u.nextTile() }},
		command{id: "split-right", name: "Split to the right", icon: "right2", keys: "Ctrl+1", run: func(u *UI, _ *tab) { u.split(sideRight) }},
		command{id: "split-below", name: "Split below", icon: "below2", keys: "Ctrl+2", run: func(u *UI, _ *tab) { u.split(sideDown) }},
		command{id: "new-tab", name: "New tab in this tile", icon: "plus", keys: "Ctrl+3", run: func(u *UI, _ *tab) { u.split(sideCenter) }},
		command{id: "fill", name: "Fill the workspace, or show all tiles", icon: "fill", keys: "Alt+Z", on: func(u *UI, _ *tab) bool { return u.ws().full }, when: others, run: func(u *UI, _ *tab) { u.fill() }},
		command{id: "show-all", name: "Give every session a tile of its own", icon: "all", when: func(u *UI, _ *tab) bool { return len(u.ws().all()) > 1 }, run: func(u *UI, _ *tab) { u.showAll() }},
		command{id: "set-aside", name: "Let this tile wait in the bar above", icon: "chevu", when: func(u *UI, t *tab) bool { return t != nil && !u.ws().full && several(u, t) }, run: func(u *UI, t *tab) { u.setAside(t) }},
		command{id: "next-tab", name: "Next session in this tile", keys: "Ctrl+Tab", run: func(u *UI, _ *tab) { u.stepTab(1) }},
		command{id: "previous-tab", name: "Previous session in this tile", also: []string{"Ctrl+Shift+Tab"}, run: func(u *UI, _ *tab) { u.stepTab(-1) }},
		command{id: "new-space", name: "New workspace", icon: "split", keys: "Ctrl+4", run: func(u *UI, _ *tab) { u.addSpace() }},
		command{id: "close-space", name: "Close the workspace", icon: "x", run: func(u *UI, _ *tab) { u.closeSpace(u.ws()) }},
		command{id: "rename-space", name: "Rename the workspace…", icon: "edit", run: func(u *UI, _ *tab) { u.renameSpace(u.ws()) }},
		command{id: "next-space", name: "Next workspace", keys: "Ctrl+`", when: spaces2, run: func(u *UI, _ *tab) { u.stepSpace(1) }},
		command{id: "previous-space", name: "Previous workspace", when: spaces2, run: func(u *UI, _ *tab) { u.stepSpace(-1) }},
		command{id: "next-page", name: "Next page of the button bar", keys: "Ctrl+5", when: paged, run: func(u *UI, _ *tab) { u.stepPage(1, true) }},
		command{id: "previous-page", name: "Previous page of the button bar", when: paged, run: func(u *UI, _ *tab) { u.stepPage(-1, true) }},
		command{id: "next-bar", name: "Next button bar", run: func(u *UI, _ *tab) { u.stepBar(1) }},
		command{id: "previous-bar", name: "Previous button bar", run: func(u *UI, _ *tab) { u.stepBar(-1) }},
	)
	for i := range 9 {
		add("Tiles", command{id: "space-" + digits(i+1), name: "Workspace " + digits(i+1), keys: "Alt+" + digits(i+1), when: func(u *UI, _ *tab) bool { return i < len(u.spaces) }, run: func(u *UI, _ *tab) { u.showSpace(i) }})
	}
	add("Window",
		command{id: "bar-lines", name: "Button bar with one, two or three lines", when: func(u *UI, _ *tab) bool { return !u.hideBar }, run: func(u *UI, _ *tab) { u.barLines = u.barLines%3 + 1; u.saveLook() }},
		command{id: "sidebar", name: "Show or hide the session list", keys: "Alt+S", run: func(u *UI, _ *tab) { u.toggleSide() }},
		command{id: "bar", name: "Show or hide the button bar", run: func(u *UI, _ *tab) { u.toggleBar() }},
		command{id: "highlighting", name: "Highlighting pane", icon: "eye", keys: "Ctrl+F2", on: showing("eye"), run: toggle("eye")},
		command{id: "files", name: "Files pane", icon: "files", keys: "Ctrl+F1", on: showing("files"), when: tool("files"), run: toggle("files")},
		command{id: "tunnels", name: "SSH tunneling…", icon: "tunnel", when: func(u *UI, t *tab) bool { return online(u, t) && t.info.Session.Protocol == "ssh" }, run: func(u *UI, t *tab) { u.tunnels(t) }},
		command{id: "servers", name: "Servers on this computer", icon: "server", on: showing("servers"), when: tool("servers"), run: toggle("servers")},
		command{id: "scripts", name: "Scripts…", icon: "script", when: tool("scripts"), run: func(u *UI, _ *tab) { u.scripts("") }},
		command{id: "libraries", name: "Python and its libraries…", icon: "script", when: tool("scripts"), run: func(u *UI, _ *tab) { u.libraries() }},
		command{id: "automation", name: "Automation…", icon: "link", when: tool("automation"), run: func(u *UI, _ *tab) { u.automation("") }},
		command{id: "play", name: "Play a recorded session…", run: func(u *UI, _ *tab) {
			u.picker("Play a recorded session", "", false, false, false, func(p []string) {
				if len(p) > 0 {
					u.play(p[0])
				}
			})
		}},
		command{id: "buttons", name: "Edit buttons and macros…", icon: "edit", run: func(u *UI, t *tab) { u.editBar("", "") }},
		command{id: "color-all", name: "Turn highlighting on or off in every session", icon: "eye", run: func(u *UI, _ *tab) {
			on := u.colorless()
			u.colorAll(on)
			u.toast("Highlighting is " + firstIf(on, "on again.", "off in every session."))
		}},
		command{id: "color-kind", name: "Turn highlighting on or off for this kind of system", icon: "eye", when: func(_ *UI, t *tab) bool { return t.topSet() != "" }, run: func(u *UI, t *tab) {
			id, off := t.topSet(), !t.stack()[0].Off
			if t.stack()[0].Own { // the session goes along with the others again
				l := t.stack()
				l[0].Own = false
				u.wears(t, l)
			}
			u.setSubject(id, func(r *model.RuleSet) { r.Off = off })
			u.toast(u.setName(id) + firstIf(off, " is not colored any more, in every session.", " is colored again."))
		}},
		command{id: "color-session", name: "Turn highlighting on or off in this session only", icon: "eye", when: func(u *UI, t *tab) bool { return t != nil && !u.colorless() }, run: func(u *UI, t *tab) { u.colorHere(t, t.colorMode() == "off") }},
		command{id: "rules", name: "Edit highlighting rules…", icon: "eye", run: func(u *UI, t *tab) {
			id := "cisco-ios"
			if t != nil {
				id = first(t.info.Detected, id)
			}
			u.editRules(id)
		}},
		command{id: "mode", name: "Switch between light and dark", run: func(u *UI, _ *tab) { u.setLight(u.state.Settings.Appearance != "light") }},
		command{id: "appearance", name: "Edit themes and colors…", run: func(u *UI, _ *tab) { u.colors() }},
		command{id: "layout", name: "Workspace layout and tools…", run: func(u *UI, _ *tab) { u.settings("Layout and tools") }},
		command{id: "guide", name: "Connection and privacy guide…", icon: "help", run: func(u *UI, _ *tab) { u.settings("Quick guide") }},
		command{id: "settings", name: "Settings…", icon: "gear", keys: "Ctrl+,", run: func(u *UI, _ *tab) { u.settings("") }},
		command{id: "switch-user", name: "Switch user…", icon: "user", when: func(u *UI, _ *tab) bool { return u.userRoot != "" }, run: func(u *UI, _ *tab) { u.switchUser() }},
		command{id: "rename-profile", name: "Rename profile…", icon: "edit", when: func(u *UI, _ *tab) bool { return u.canRenameProfile() }, run: func(u *UI, _ *tab) { u.renameProfile() }},
		command{id: "profile-lock", name: "Lock GigaPuTTY", icon: "lock", keys: shortcut("Ctrl+Shift+L"), when: func(u *UI, _ *tab) bool { return u.profileKey.HasPassphrase() }, run: func(u *UI, _ *tab) { u.lockNow() }},
		command{id: "vault-lock", name: "Lock the vault", icon: "lock", when: func(u *UI, _ *tab) bool {
			return u.profileKey == nil && u.state.Vault.Mode == "passphrase" && !u.state.Vault.Locked
		}, run: func(u *UI, _ *tab) { u.problem(u.a.VaultLock()) }},
		command{id: "quit", name: "Close GigaPuTTY", icon: "x", keys: "Alt+F4", run: func(u *UI, _ *tab) { u.AskQuit() }},
	)
	for i := range commands {
		commandByID[commands[i].id] = &commands[i]
	}
}

// otherWords are words that people look for, but that are not in the names.
var otherWords = map[string]string{
	"tunnels": "tunnel port forwarding forward socks proxy reach", "files": "sftp scp ftp ftps tftp upload download copy", "transfer": "xmodem ymodem zmodem tftp scp upload download", "servers": "tftp ftp syslog http https server",
	"open": "private quick connect address serial telnet console com port ssh rlogin", "broadcast": "send to all sessions multi exec cluster synchronize broadcast several multiple devices chat group", "break": "rommon password recovery ctrl+break", "log": "capture record session log", "log-start": "capture record", "find": "search grep",
	"config": "backup running-config save", "session-settings": "save bookmark edit properties", "compare": "diff", "record": "macro", "buttons": "macro toolbar", "rules": "keyword regex colors syntax", "highlighting": "keyword regex colors syntax", "color-all": "disable enable colors coloring syntax global", "color-kind": "disable enable colors coloring cisco juniper linux windows", "color-session": "disable enable colors coloring",
	"appearance": "theme color palette skin", "mode": "dark light theme", "import": "putty openssh csv registry xml ini", "export": "csv backup", "exchange": "import export move", "clear": "cls clear screen scrollback",
	"history": "commands typed shell history", "quiet": "notify silence done alert", "play": "replay recording asciinema", "settings": "preferences options about version", "guide": "help manual documentation", "scripts": "python javascript js", "libraries": "script scripts library packages modules pip wheel whl install python version", "automation": "ansible terraform netbox aws proxmox api awx vault",
	"bigger": "zoom in font size", "smaller": "zoom out font size", "fill": "maximize zoom restore full screen fullscreen", "sidebar": "hosts tree", "split-right": "vertical tile pane", "split-below": "horizontal tile pane", "purge": "delete history forget", "vault-lock": "passwords",
	"duplicate": "duplicate clone copy session tab", "connect": "reconnect retry", "admin-shell": "administrator elevate sudo root powershell", "local-shell": "powershell cmd bash zsh terminal wsl prompt", "connection": "cipher kex algorithms encryption host key tls version info", "quit": "exit quit", "disconnect": "hang up logout end",
	"paste": "clipboard insert", "new-session": "add device host", "new-space": "window", "keep": "snapshot compare baseline", "copy-all": "export screen", "bar": "toolbar macros", "layout": "panes toolbar window", "reset": "garbled fix",
}

// settingsWords are the pages of the settings, with what else they are found by.
var settingsWords = map[string]string{
	"License":      "about apache 2.0 licence copyright legal terms",
	"Highlighting": "colors coloring depth thoroughness level disable off keyword regex syntax cisco juniper linux windows vendor",
	"Terminal":     "font size cursor bell scrollback lines encoding charset backspace utf-8 colors size emulation", "Layout and tools": "panes toolbar hide preset restore tabs start window font motion", "Mouse and paste": "right click copy select middle clipboard paste preview multiline warning line break", "Connections": "timeout keepalive ciphers algorithms legacy protocol ssh idle proxy jump host kex cipher",
	"Shortcuts": "keyboard keys hotkeys keymap", "Logs": "logging folder timestamps", "Storage": "disk clean space retention", "Passwords": "unlock lock protect vault credential passphrase keyring master password saved", "Logins": "credentials user accounts", "SSH keys": "private public key generate ed25519 rsa agent ssh-keygen yubikey fido security key",
	"Profile security": "auto login automatic sign-in startup default stig hardening security preset custom memory disk master passphrase password profile encryption protect disk lock idle timeout inactivity reset erase start fresh", "Known hosts": "host keys fingerprints revoke revoked revocation block unblock ssh authorities", "Certificates": "x.509 ca authority smart card piv cac", "Triggers": "automatic alert expect wait", "Snippets": "text templates",
}

func paged(u *UI, _ *tab) bool { return !u.hideBar && u.barPages > 1 }
func tool(id string) func(*UI, *tab) bool {
	return func(u *UI, _ *tab) bool { return u.showTool(id) }
}
func showing(id string) func(*UI, *tab) bool {
	return func(u *UI, _ *tab) bool { return u.pane == id }
}
func toggle(id string) func(*UI, *tab) {
	return func(u *UI, _ *tab) { u.togglePane(id) }
}

// settings of a tab, those that count from the next connection on first.
func (t *tab) settings() model.Session {
	if t.info.Pending != nil {
		return *t.info.Pending
	}
	return t.info.Session
}

// toSave is the session with the name that the device has given itself, when it
// was opened by its address only.
func (t *tab) toSave() model.Session {
	s := t.settings()
	if s.ID == "" && s.Host != "" && s.Name == s.Host && t.vt != nil && !t.vt.IsAltScreen() {
		y := t.vt.CursorPosition().Y
		s.Name = first(history.HostOf(t.vt.Text(image.Pt(0, y), image.Pt(t.vt.Width()-1, y))), s.Name)
	}
	return s
}

// settingsItem opens the settings of a session, or saves one that is not.
func (u *UI) settingsItem(t *tab) entry {
	s := t.settings()
	return u.item("session-settings", firstIf(s.ID == "" && s.Protocol != model.ProtoLocal, "Save as a session…", ""))
}

func (u *UI) usable(c *command) bool {
	if u.comparing() {
		switch c.id {
		case "fill":
			return u.comparison.docked
		case "show-all", "set-aside", "broadcast", "next-tile":
			return false
		}
		if strings.HasPrefix(c.id, "move-") || strings.HasPrefix(c.id, "focus-") {
			return false
		}
	}
	if u.security.Strict() {
		switch c.id {
		case "broadcast", "copy-all", "config", "log", "log-start", "log-to", "tunnels", "export", "export-notes", "exchange":
			return false
		case "history":
			return u.historyPositions(u.current())
		case "transfer":
			t := u.current()
			if t == nil || len(u.waysOf(t)) == 0 {
				return false
			}
		}
	}
	return c.when == nil || c.when(u, u.current())
}

// command runs one by its ID.
func (u *UI) command(id string) {
	c := commandByID[id]
	if c == nil {
		u.say("This does something that does not exist any more.", true)
		return
	}
	if !u.usable(c) {
		if u.current() == nil {
			u.toast("Open a session first.")
		} else {
			u.toast(strings.TrimSuffix(c.name, "…") + " is not possible right now.")
		}
		return
	}
	c.run(u, u.current())
}

// item is a command in a menu.
func (u *UI) item(id string, name ...string) entry {
	c := commandByID[id]
	e := entry{name: c.name, icon: c.icon, keys: u.keysFor(id), off: !u.usable(c), run: func() { u.command(id) }}
	if len(name) > 0 && name[0] != "" {
		e.name = name[0]
	}
	return e
}

// ---- shortcuts

// On a Mac, Option types characters, so Command takes the place of Alt.
// Command+Q quits there and stays free.
func here(k string) string {
	if runtime.GOOS == "darwin" && k == "Alt+F4" {
		return ""
	}
	if runtime.GOOS == "darwin" && strings.HasPrefix(k, "Alt+") && k != "Alt+Q" {
		return "Cmd+" + k[4:]
	}
	return k
}

// shortcut writes keys with Ctrl as this system has them.
func shortcut(k string) string {
	if runtime.GOOS == "darwin" {
		return strings.Replace(k, "Ctrl+", "Cmd+", 1)
	}
	return k
}

func (u *UI) keysFor(id string) string {
	if k, ok := u.state.Settings.Keymap[id]; ok {
		return k
	}
	if c := commandByID[id]; c != nil {
		return here(c.keys)
	}
	return ""
}

type chord struct {
	mods key.Modifiers
	name key.Name
}

var keyNames = map[string]key.Name{
	"LEFT": key.NameLeftArrow, "RIGHT": key.NameRightArrow, "UP": key.NameUpArrow, "DOWN": key.NameDownArrow, "TAB": key.NameTab, "ENTER": key.NameReturn,
	"HOME": key.NameHome, "END": key.NameEnd, "PAGEUP": key.NamePageUp, "PAGEDOWN": key.NamePageDown, "DELETE": key.NameDeleteForward, "BACKSPACE": key.NameDeleteBackward,
	"SPACE": key.NameSpace, "ESCAPE": key.NameEscape, "INSERT": "Insert",
}

// parseChord reads a shortcut as it is shown and stored, such as Ctrl+Shift+C.
func parseChord(s string) (chord, bool) {
	var c chord
	for {
		i := strings.IndexByte(s, '+')
		if i <= 0 || i == len(s)-1 {
			break
		}
		switch strings.ToUpper(s[:i]) {
		case "CTRL", "CONTROL":
			c.mods |= key.ModCtrl
		case "ALT":
			c.mods |= key.ModAlt
		case "SHIFT":
			c.mods |= key.ModShift
		case "CMD", "COMMAND", "META":
			c.mods |= key.ModCommand
		default:
			return c, false
		}
		s = s[i+1:]
	}
	s = strings.ToUpper(s)
	if s == "" {
		return c, false
	}
	c.name = key.Name(s)
	if n, ok := keyNames[s]; ok {
		c.name = n
	}
	function := len(s) > 1 && s[0] == 'F' && s[1] >= '1' && s[1] <= '9'
	// A bare letter belongs to the terminal.
	return c, function || c.mods&^key.ModShift != 0 || c.mods == key.ModShift && utf8.RuneCountInString(s) > 1
}

// chordOf is the other way around, for a key that was pressed.
func chordOf(e key.Event) string {
	name := string(e.Name)
	for k, v := range keyNames {
		if v == e.Name {
			name = strings.ToUpper(k[:1]) + strings.ToLower(k[1:])
		}
	}
	switch e.Name {
	case key.NameCtrl, key.NameShift, key.NameAlt, key.NameSuper, key.NameCommand:
		return ""
	case key.NameEnter:
		name = "Enter"
	case key.NamePageUp:
		name = "PageUp"
	case key.NamePageDown:
		name = "PageDown"
	}
	var out string
	if e.Modifiers.Contain(key.ModCtrl) {
		out += "Ctrl+"
	}
	if e.Modifiers.Contain(key.ModAlt) {
		out += "Alt+"
	}
	if e.Modifiers.Contain(key.ModShift) {
		out += "Shift+"
	}
	if runtime.GOOS == "darwin" && e.Modifiers.Contain(key.ModCommand) {
		out += "Cmd+"
	}
	out += name
	if _, ok := parseChord(out); !ok {
		return ""
	}
	return out
}

// repeats are the commands that may go on while the key is held down.
var repeats = []string{"bigger", "smaller", "next-tab", "previous-tab", "next-tile"}

func (c canvas) shortcuts() {
	g := c.gtx
	if d := c.top(); d != nil {
		if k, ok := parseChord(c.keysFor("profile-lock")); c.profileKey.HasPassphrase() && ok && c.catching == "" {
			for {
				e, ok := g.Event(key.Filter{Required: k.mods, Name: k.name})
				if !ok {
					break
				}
				if ev, ok := e.(key.Event); ok && ev.State == key.Press {
					c.later(c.lockNow)
				}
			}
		}
		for {
			ev, ok := g.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				return
			}
			if k, ok := ev.(key.Event); ok && k.State == key.Press {
				c.typing()
				c.later(func() {
					if c.top() == d {
						c.cancel()
					}
				})
			}
		}
	}
	if c.comparing() && (g.Focused(c.comparison) || c.focus == c.comparison || c.comparison.expanded || !c.comparison.docked) {
		c.comparison.keys(c)
		return
	}
	bindings := map[chord]func(){}
	held := map[chord]bool{}
	var filters []event.Filter
	bind := func(s, id string, fn func()) {
		k, ok := parseChord(s)
		if s == "" || !ok || bindings[k] != nil {
			return
		}
		filters = append(filters, key.Filter{Required: k.mods, Name: k.name})
		bindings[k] = fn
		held[k] = slices.Contains(repeats, id)
	}
	run := func(cmd *command) func() {
		return func() {
			if c.usable(cmd) {
				cmd.run(c.UI, c.current())
			}
		}
	}
	for i := range commands {
		cmd := &commands[i]
		if s := c.keysFor(cmd.id); s != "" && c.usable(cmd) {
			bind(s, cmd.id, run(cmd))
		}
	}
	for i := range commands {
		cmd := &commands[i]
		if _, own := c.state.Settings.Keymap[cmd.id]; !own && c.usable(cmd) {
			for _, s := range cmd.also {
				bind(s, cmd.id, run(cmd))
			}
		}
	}
	if runtime.GOOS == "darwin" {
		bind("Cmd+,", "settings", func() { c.settings("") })
	}
	if bar := c.barFor(c.current()); bar != nil {
		for _, b := range bar.Buttons {
			bind(b.Hotkey, "", func() { c.press(b) })
		}
	}
	for {
		ev, ok := g.Event(filters...)
		if !ok {
			return
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			c.typing()
			k := chord{e.Modifiers, e.Name}
			if fn := bindings[k]; fn != nil {
				// A key that is held down must not close one tab after the other.
				if !held[k] && c.lastKey == k && g.Now.Sub(c.lastKeyAt) < 60*time.Millisecond {
					c.lastKeyAt = g.Now
					continue
				}
				c.lastKey, c.lastKeyAt = k, g.Now
				c.later(fn)
			}
		}
	}
}

// ---- small ones

func (u *UI) zoom(by int) {
	u.set(func(s *model.Settings) {
		if s.Terminal.FontSize == 0 {
			s.Terminal.FontSize = 13
		}
		s.Terminal.FontSize = min(40, max(7, s.Terminal.FontSize+float64(by)))
	})
}

func (u *UI) togglePane(id string) {
	if u.comparing() {
		u.hideCompare()
	}
	if u.pane == id {
		id = ""
	}
	u.pane = id
	u.saveLook()
}

func (u *UI) stepTab(by int) {
	w := u.ws()
	l := w.root.of(w.focus)
	if l == nil {
		return
	}
	list := l.tabs
	if len(list) < 2 || w.full {
		// All that can be in this place: what waits, and what is there.
		list = slices.DeleteFunc(w.ordered(), func(t *tab) bool { return t != w.focus && !w.full && w.root.of(t) != nil })
	}
	if i := slices.Index(list, w.focus); i >= 0 && len(list) > 1 {
		u.selectTab(list[(i+by+len(list))%len(list)])
	}
}

// setAside takes a tile off the workspace. The bar above still has it.
func (u *UI) setAside(t *tab) {
	w := u.ws()
	if l := w.root.of(t); l != nil {
		w.hide(l)
		u.selectTab(w.focus)
	}
}

func (u *UI) nextTile() {
	w := u.ws()
	leaves := w.root.leaves()
	if i := slices.Index(leaves, w.root.of(w.focus)); i >= 0 {
		u.selectTab(leaves[(i+1)%len(leaves)].active)
	}
}

// beside goes to the tile at a side, or changes places with it.
func (u *UI) beside(side string, move bool) {
	w := u.ws()
	l := w.root.of(w.focus)
	if l == nil {
		return
	}
	to := w.root.beside(l, side)
	if to == nil {
		return
	}
	if move {
		swapTiles(l, to)
		u.scheduleSave()
		u.refocus()
	} else {
		u.selectTab(to.active)
	}
}

func (u *UI) fill() {
	if u.comparing() {
		u.hideCompare()
		return
	}
	w := u.ws()
	switch {
	case w.full || len(w.root.leaves()) > 1:
		w.full = !w.full
		u.refocus()
		u.scheduleSave()
	case len(w.wait) > 0:
		u.showAll()
	}
}

func (u *UI) startLog(t *tab) {
	id, name := t.info.ID, t.title()
	fetch(u, func() (string, error) { return u.a.StartLog(id, app.LogStart{}) }, func(path string) {
		if path != "" {
			u.toast(firstIf(u.profileKey == nil, "Plain text log for ", "Encrypted log for ") + name + " · " + path)
		}
	})
}

func (u *UI) stopLog(t *tab) {
	id, path := t.info.ID, t.info.Logging
	u.task(func() error {
		u.a.StopLog(id)
		u.post(func() { u.toast("Logging stopped. The file is " + path) })
		return nil
	})
}

// record makes a button of what is typed from now on, or ends that.
func (u *UI) record(t *tab) {
	id, on := t.info.ID, !t.info.Recording
	fetch(u, func() (string, error) { return u.a.Record(id, on) }, func(value string) {
		if on {
			u.toast("Everything you type into " + t.title() + " is recorded. Stop it at the bottom of the window.")
			return
		}
		bar := u.barFor(t)
		if value == "" || bar == nil {
			u.toast("Nothing was typed.")
			return
		}
		b := clone(*bar)
		b.Buttons = append(b.Buttons, model.Button{Label: "Recorded", Action: "send", Value: value})
		u.saveAndEdit(b, len(b.Buttons)-1)
	})
}

func (u *UI) export(notes bool) {
	var ids []string
	for _, s := range u.state.Sessions {
		ids = append(ids, s.ID)
	}
	u.picker(firstIf(notes, "Plain-text CSV with notes", "Plain-text CSV without passwords or notes"), "sessions.csv", false, false, true, func(p []string) {
		if len(p) == 0 {
			return
		}
		u.task(func() error {
			if err := u.a.ExportCSV(p[0], ids, notes); err != nil {
				return err
			}
			u.post(func() { u.toast("Saved as " + p[0]) })
			return nil
		})
	})
}
