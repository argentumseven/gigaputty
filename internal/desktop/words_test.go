package desktop

import (
	"slices"
	"strings"
	"testing"
)

// The words that people know from other programs lead somewhere in the palette.
func TestPaletteWords(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	p.split(sideRight)
	p.look()
	p.ws().focus = v
	all := p.everything(nil)
	for word, want := range map[string]string{
		"broadcast": "Type into all tiles", "several": "Type into all tiles", "multiple": "Type into all tiles", "multi": "Type into all tiles",
		"SSH tunneling": "SSH tunneling", "tunnel": "SSH tunneling", "port forward": "SSH tunneling", "socks": "SSH tunneling",
		"duplicate": "Open the same session again", "clone": "Open the same session again",
		"cipher": "Connection details", "kex": "Connection details", "algorithms": "Connection details", "fingerprint": "Known hosts", "host key": "Known hosts",
		"private key": "SSH keys", "ssh-keygen": "SSH keys", "yubikey": "SSH keys", "fido": "SSH keys", "agent": "SSH keys",
		"smart card": "Certificates", "cac": "Certificates", "piv": "Certificates", "certificate": "Certificates",
		"font": "Terminal", "cursor": "Terminal", "bell": "Terminal", "scrollback": "Terminal", "encoding": "Terminal", "utf-8": "Terminal",
		"theme": "Edit themes and colors", "color": "Edit themes and colors", "dark": "Switch between light and dark",
		"keepalive": "Connections", "idle": "Connections", "timeout": "Connections", "proxy": "Connections", "jump": "Connections",
		"hotkey": "Shortcuts", "keyboard": "Shortcuts", "keymap": "Shortcuts",
		"paste": "Paste", "clipboard": "Mouse and paste", "right click": "Mouse and paste",
		"log": "Log to a file", "capture": "Log to a file", "xmodem": "Transfer files over the terminal", "sftp": "Files pane", "scp": "Files pane", "upload": "Files pane",
		"tftp": "Servers on this computer", "syslog": "Servers on this computer", "ftp": "Files pane", "http": "Servers on this computer", "ftp server": "Servers on this computer",
		"macro": "Edit buttons and macros", "keyword": "Highlighting pane", "regex": "Highlighting pane", "syntax": "Highlighting pane",
		"password": "Passwords", "vault": "Passwords", "credential": "Passwords", "master password": "Passwords",
		"backup": "Save the configuration", "running-config": "Save the configuration", "diff": "Compare outputs",
		"search": "Find in the output", "grep": "Find in the output", "clear": "Clear the output", "cls": "Clear the output",
		"split": "Split to the right", "pane": "Split to the right", "maximize": "Fill the workspace", "full screen": "Fill the workspace", "fullscreen": "Fill the workspace",
		"new tab": "New tab in this tile", "serial": "Quick connect", "com port": "Quick connect", "console": "Quick connect", "telnet": "Quick connect", "ssh": "Quick connect",
		"powershell": "New local shell", "cmd": "New local shell", "bash": "New local shell", "import": "Import sessions", "putty": "Import sessions",
		"passwords and vault": "Passwords", "vaults": "Passwords", "script libraries": "Python and its libraries", "pip packages": "Python and its libraries", "how do i change the font size": "Terminal", "fonts": "Terminal", "certificates": "Certificates",
		"python": "Scripts", "javascript": "Scripts", "ansible": "Automation", "terraform": "Automation", "awx": "Automation",
		"shell history": "Command history", "history": "Command history", "help": "Connection and privacy guide", "manual": "Connection and privacy guide",
		"exit": "Close GigaPuTTY", "quit": "Close GigaPuTTY", "close": "Close the tab", "preferences": "Settings", "options": "Settings",
		"about": "Settings", "version": "Settings", "snippet": "Snippets", "trigger": "Triggers", "expect": "Triggers", "alert": "Triggers",
		"ctrl+break": "Send a break", "rommon": "Send a break", "replay": "Play a recorded session", "zoom": "Larger text",
		"toolbar": "Edit buttons and macros", "sync": "Encrypted sync", "disk": "Storage", "retention": "Storage", "copy all": "Copy all of the output",
	} {
		var rows []found
		for _, r := range all {
			if r.points = r.rate(word); r.points >= 0 && !r.sends {
				rows = append(rows, r)
			}
		}
		slices.SortStableFunc(rows, func(a, b found) int { return b.points - a.points })
		var names []string
		for _, r := range rows[:min(5, len(rows))] {
			names = append(names, r.name)
		}
		if !slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, want) }) {
			t.Errorf("%-16s %-32s %q", word, want, names)
		}
	}
}

// Every word that is written down for the palette finds what it is written for.
func TestPaletteWordsAreFound(t *testing.T) {
	for id, words := range otherWords {
		c := commandByID[id]
		if c == nil {
			t.Errorf("there is no command %s", id)
			continue
		}
		f := found{name: c.name, words: words}
		for _, w := range strings.Fields(words) {
			if f.rate(w) < 100 {
				t.Errorf("%s is not found by %q", c.name, w)
			}
		}
	}
	for page, words := range settingsWords {
		f := found{name: page, words: words}
		for _, w := range strings.Fields(words) {
			if f.rate(w) < 100 {
				t.Errorf("%s is not found by %q", page, w)
			}
		}
	}
}
