package desktop

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty"
	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// loaded is something that a page reads once, and again when it changed.
type loaded[T any] struct {
	v         T
	ok, asked bool
	seq       int
	err       error
}

// get reads in the background. The first time it waits a moment, because most
// lists are there at once, and a page that is empty for one picture flickers.
func (l *loaded[T]) get(u *UI, read func() (T, error)) (T, bool) {
	if l.asked {
		return l.v, l.ok
	}
	first := l.seq == 0
	l.asked = true
	l.seq++
	seq := l.seq
	type result struct {
		v   T
		err error
	}
	c := make(chan result, 1)
	use := func(r result) {
		if seq != l.seq {
			return
		}
		l.v, l.err = r.v, r.err
		if l.ok = r.err == nil; !l.ok {
			u.later(func() { u.problem(r.err) })
		}
	}
	go func() {
		defer u.rescue()
		v, err := read()
		c <- result{v, err}
		u.post(func() {
			select {
			case r := <-c:
				use(r)
			default: // it was there in time
			}
		})
	}()
	if first {
		select {
		case r := <-c:
			use(r)
		case <-time.After(60 * time.Millisecond):
		}
	}
	return l.v, l.ok
}

func (l *loaded[T]) again() { l.asked = false }

// typed is a text that belongs to the program. change gets every new value.
func (f *form) typed(label, value string, o opt, change func(string)) {
	p := f.k.ptr("typed:" + label)
	if b := f.k.eds[p]; b == nil || *p != value && !f.gtx.Focused(b.ed) {
		*p = value
	}
	before := *p
	f.text(label, p, o)
	if v := *p; v != before {
		f.later(func() { change(v) })
	}
}

func plain(list ...string) []option {
	var out []option
	for _, v := range list {
		out = append(out, option{value: v, name: v})
	}
	return out
}

var charsets = options("utf-8", "UTF-8", "windows-1252", "Windows 1252, Latin 1", "cp437", "DOS 437", "cp850", "DOS 850", "koi8-r", "KOI8-R", "shift_jis", "Shift JIS", "gbk", "GBK", "big5", "Big5", "euc-kr", "EUC-KR")

// settings opens the settings at a page. Everything counts at once.
func (u *UI) settings(name string) { u.showSettings(name, hostRef{}) }

func (u *UI) showSettings(name string, focus hostRef) {
	if d := u.top(); d != nil && d.title == "Settings" {
		u.turnTo(d, name)
		return
	}
	d := u.show("Settings")
	d.width = 940
	add := func(group, name string, body func(*form), on bool) {
		if on {
			d.pages = append(d.pages, &page{name: name, group: group, body: body})
		}
	}
	d.says = func() (string, string) {
		p, text := u.state.Policy, "GigaPuTTY "+u.state.Version+". Profile in "+u.state.Dir
		if n := len(p.Off); n > 0 {
			return text + ". Security policy disables " + many(n, "feature", "features"), text + "\n" + p.Source + "\n" + strings.Join(p.Off, "\n")
		}
		return text, text
	}
	keys, hosts, auth := &keysPage{}, &hostsPage{focus: focus}, &authorityPage{}
	add("", "Terminal", u.pageTerminal, true)
	add("", "Highlighting", u.pageColors, true)
	add("", "Layout and tools", u.pageLayout, true)
	add("", "Mouse and paste", u.pageMouse, true)
	add("", "Connections", u.pageConnections, true)
	add("", "Shortcuts", keys.draw, true)
	add("", "Logs", (&logsPage{}).draw, true)
	add("", "Profile security", u.profileSettings, true)
	add("", "Storage", (&storagePage{}).draw, true)
	add("", "Encrypted sync", (&syncPage{}).draw, !u.security.Strict())
	add("Access", "Passwords", (&vaultPage{}).draw, true)
	add("Access", "Logins", (&loginsPage{}).draw, true)
	add("Access", "SSH keys", (&sshKeysPage{}).draw, true)
	add("Access", "Known hosts", hosts.draw, true)
	add("Access", "Certificates", auth.draw, true)
	add("Automatic", "Triggers", (&triggersPage{}).draw, !u.security.Strict())
	add("Automatic", "Snippets", (&snippetsPage{}).draw, true)
	add("Help", "Quick guide", pageGuide, true)
	add("Help", "License", pageLicense, true)
	d.closed = func() { u.catching = ""; u.saveSettings(); go u.a.StopSecurityKey() }
	u.turnTo(d, first(name, "Terminal"))
}

var onOff = options("on", "On", "off", "Off")

func (u *UI) pageTerminal(f *form) {
	v := u.state.Settings
	t := v.Terminal
	term := func(change func(*model.TerminalOptions)) { u.set(func(s *model.Settings) { change(&s.Terminal) }) }
	size := firstFloat(t.FontSize == 0, 13, t.FontSize)
	height := firstFloat(t.LineHeight == 0, 1.15, t.LineHeight)
	f.row(flex(1, 220, func(f *form) {
		f.font("Font", t.FontFamily, "", func(n string) { term(func(t *model.TerminalOptions) { t.FontFamily = n }) })
	}), fix(78, func(f *form) {
		f.choose("Size", number1(size), numbers(size, 8, 9, 10, 11, 12, 13, 14, 15, 16, 18, 20, 24, 28, 36), func(n string) {
			term(func(t *model.TerminalOptions) { t.FontSize, _ = strconv.ParseFloat(n, 64) })
		})
	}), fix(92, func(f *form) {
		f.choose("Line height", number1(height), numbers(height, 1, 1.1, 1.15, 1.2, 1.3, 1.4, 1.6), func(n string) {
			term(func(t *model.TerminalOptions) { t.LineHeight, _ = strconv.ParseFloat(n, 64) })
		})
	}), fix(110, func(f *form) {
		f.choose("Letter spacing", number1(t.LetterSpacing), options("0", "Normal", "1", "1 pixel", "2", "2 pixels", "3", "3 pixels"), func(n string) {
			term(func(t *model.TerminalOptions) { t.LetterSpacing, _ = strconv.ParseFloat(n, 64) })
		})
	}))
	f.fontSample(t.FontFamily, size, height, t.LetterSpacing)
	lines := firstInt(t.Scrollback == 0, 20000, t.Scrollback)
	f.row(flex(1, 120, func(f *form) {
		f.choose("Cursor", first(t.CursorStyle, "block"), options("block", "Block", "bar", "Bar", "underline", "Underline"), func(n string) { term(func(t *model.TerminalOptions) { t.CursorStyle = n }) })
	}), flex(1, 100, func(f *form) {
		f.choose("Cursor blinks", first(t.CursorBlink, "on"), onOff, func(n string) { term(func(t *model.TerminalOptions) { t.CursorBlink = n }) })
	}), flex(1, 110, func(f *form) {
		f.choose("Bell", v.BellStyle, options("visual", "Flash", "sound", "Sound", "none", "Nothing"), func(n string) { u.set(func(s *model.Settings) { s.BellStyle = n }) })
	}), flex(1, 120, func(f *form) {
		f.choose("Lines kept", digits(lines), numbers(float64(lines), 2000, 10000, 20000, 50000, 200000), func(n string) { term(func(t *model.TerminalOptions) { t.Scrollback, _ = strconv.Atoi(n) }) })
	}))
	f.head("What the other side sees", "A session can have its own. Old devices sometimes need that.")
	f.row(flex(1, 150, func(f *form) {
		f.choose("Terminal type", first(t.Type, "xterm-256color"), plain("xterm-256color", "xterm", "vt220", "vt100", "linux", "ansi"), func(n string) { term(func(t *model.TerminalOptions) { t.Type = n }) })
	}), flex(1, 130, func(f *form) {
		f.choose("Character set", first(t.Encoding, "utf-8"), charsets, func(n string) { term(func(t *model.TerminalOptions) { t.Encoding = n }) })
	}), flex(1, 130, func(f *form) {
		f.choose("Backspace sends", first(t.Backspace, "del"), options("del", "Delete, 127", "bs", "Ctrl+H, 8"), func(n string) { term(func(t *model.TerminalOptions) { t.Backspace = n }) })
	}))
	if u.isOff("commandHistory") {
		f.head("Commands of devices", "The administrator of this computer has turned this off.")
	} else {
		f.head("Commands of devices", "What you type into network devices, for those that have no history. Linux and Windows keep their own.")
		now := first(t.Commands, "session")
		f.row(fix(330, func(f *form) {
			f.choose("Keep them", now, u.keepCommands(), func(n string) { term(func(t *model.TerminalOptions) { t.Commands = n }) })
		}), fix(100, func(f *form) {
			f.space(22)
			f.button(btn{name: "Purge all…", fn: u.purgeAll})
		}))
		f.note(map[string]string{
			"off":   "Nothing is remembered. A session can have its own choice.",
			"saved": "They are encrypted in memory and on disk. The key for the files is in the vault, and the files are safe from quantum computers too. A session can have its own choice.",
		}[now])
		if now == "session" {
			f.note("They are encrypted in memory and never on disk. Only the pane of that session can read them. A session can have its own choice.")
		}
	}
}

func (u *UI) keepCommands() []option {
	l := options("off", "Do not keep them", "session", "Until the session is closed")
	if !u.isOff("savedPasswords") {
		l = append(l, option{value: "saved", name: "Between sessions, encrypted on disk"})
	}
	return l
}

func (u *UI) purgeAll() {
	u.confirmDanger("Purge the commands of all devices?", "Every command that is remembered is destroyed, also in the open sessions, with the key for the files.", "Purge all", func() {
		u.task(func() error {
			err := u.a.PurgeAllCommands()
			if err == nil {
				u.post(func() {
					for _, t := range u.tabs {
						t.marks = nil
					}
					u.dropHistory()
					u.toast("All remembered commands are gone")
				})
			}
			return err
		})
	})
}

func number1(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// fontSample shows how the terminal looks with a font.
func (f *form) fontSample(family string, size, height, spacing float64) {
	face := typeface(first(family, terminalFonts[0]))
	step := size * height * 1.32
	lines := 4
	h := int(step*float64(lines)) + 20
	y := f.next(h)
	c := f.canvas
	bg, fg, mode := (&tab{ui: c.UI}).colors()
	f.outline(f.x, y, f.w, h, min(f.radius, 7), bg, f.border)
	wide, _ := c.measureFont(strings.Repeat("0", 40), int(size+.5), face, 0)
	advance := float64(wide)/40 + spacing
	good, bad := c.ansi[mode][2], c.ansi[mode][1]
	sample := [][]struct {
		s   string
		ink ink
	}{
		{{"core-sw1#", blend(bg, fg, .7)}, {"show interfaces status", fg}},
		{{"Gi1/0/14  uplink   ", fg}, {"connected", good}, {"     trunk  a-full", fg}},
		{{"Gi1/0/15  printer  ", fg}, {"err-disabled", bad}, {"  20     auto", fg}},
		{{"0O 1lI| {}[]() <=> != ~~ 10.0.18.250 fe80::1", fg}},
	}
	c.area(f.x+13, y+9, f.w-26, h-12, func(c canvas) {
		for i, l := range sample {
			x := 0.0
			for _, part := range l {
				for _, r := range part.s {
					if r != ' ' {
						c.textFont(int(x+.5), int(float64(i)*step), int(advance)+6, int(step), int(size+.5), part.ink, string(r), face)
					}
					x += advance
				}
			}
		}
	})
}

func (u *UI) pageLayout(f *form) {
	f.head("Workspace layout", "A preset changes which tools and panels are visible. Open connections and running jobs stay as they are.")
	f.row(fix(330, func(f *form) {
		f.choose("Preset", first(u.preset, "full"), options("full", "All tools", "network", "Network equipment", "admin", "Server administration"), func(v string) {
			u.preset, u.hideSide, u.hideBar, u.pane = v, false, v == "admin", ""
			u.hideAutomation, u.hideServers = v == "network", v != "full"
			u.saveLook()
		})
	}))
	f.note(map[string]string{"network": "Keeps the button bar and the command history close.", "admin": "Makes room for shells and files. The command palette still offers the command history."}[u.preset])
	if u.preset == "" || u.preset == "full" {
		f.note("Shows all tools and the button bar.")
	}
	f.head("Optional tools", "Hiding a tool does not stop what it does. What the administrator turned off stays off.")
	f.toggled("Show automation", !u.hideAutomation, func(on bool) { u.hideAutomation = !on; u.saveLook() })
	f.toggled("Show the built-in servers", !u.hideServers, func(on bool) {
		u.hideServers = !on
		if !on && u.pane == "servers" {
			u.pane = ""
		}
		u.saveLook()
	})
	f.toggled("Show the button bar", !u.hideBar, func(on bool) { u.hideBar = !on; u.saveLook() })
	f.toggled("Show the session list", !u.hideSide, func(on bool) { u.hideSide = !on; u.saveLook() })
	f.row(fix(330, func(f *form) {
		f.choose("Lines of the button bar", digits(u.barLines), options("1", "One", "2", "Two", "3", "Three"), func(v string) { u.barLines, _ = strconv.Atoi(v); u.saveLook() })
	}))
	f.head("The window", "")
	f.row(fix(330, func(f *form) {
		f.choose("Font of the window", u.fontName, windowFonts, func(n string) { u.fontName = n; u.applyLook(); u.saveLook() })
	}))
	f.toggled("Bring back tabs and workspaces at the next start. They connect only when you tell them to", u.state.Settings.RestoreTabs, func(on bool) { u.set(func(s *model.Settings) { s.RestoreTabs = on }) })
	f.toggled("Less movement: no blinking and no fading", u.reduceMotion, func(on bool) { u.reduceMotion = on; u.saveLook() })
}

func (u *UI) pageMouse(f *form) {
	v := u.state.Settings
	f.row(flex(1, 240, func(f *form) {
		f.choose("Right click in a terminal", v.RightClick, options("menu", "Shows a menu", "paste", "Copies the selection, else pastes"), func(n string) { u.set(func(s *model.Settings) { s.RightClick = n }) })
	}), flex(1, 200, func(f *form) {
		f.choose("Middle click", v.MiddleClick, options("paste", "Pastes", "none", "Does nothing"), func(n string) { u.set(func(s *model.Settings) { s.MiddleClick = n }) })
	}))
	f.note(firstIf(v.RightClick == "paste", "Ctrl + right click shows the menu.", "Ctrl + right click pastes. The menu has a switch for this too."))
	f.row(fix(400, func(f *form) {
		f.choose("Look at a text before it is pasted", v.PasteGuard, options("multiline", "When it has a line break, which runs it", "always", "Always", "production", "When it has a line break, only in production"), func(n string) {
			u.set(func(s *model.Settings) { s.PasteGuard = n })
		})
	}))
	f.row(fix(400, func(f *form) {
		f.choose("Texts of several lines", v.Terminal.Pace, options("", "With care on a console, else at once", "strict", "Strict", "echo", "Best effort", "fixed", "Fixed delays", "fast", "Always at once"), func(n string) {
			u.set(func(s *model.Settings) { s.Terminal.Pace = n })
		})
	}))
	f.note("Strict waits until a line came back whole before it presses Enter. Best effort accepts that a device redraws a line, and asks when nothing comes back. Fixed delays wait 100 ms after each line unless the session says otherwise.")
	f.row(fix(400, func(f *form) {
		f.typed("Characters that end a word on double click", v.WordChars, opt{mono: true}, func(n string) { u.set(func(s *model.Settings) { s.WordChars = n }) })
	}))
	f.toggled("Copy as soon as a text is selected", v.CopyOnSelect, func(on bool) { u.set(func(s *model.Settings) { s.CopyOnSelect = on }) })
}

var ciphers = options("modern", "Modern: strong algorithms only", "standard", "Standard: asks before weak ones", "legacy", "Everything: also DES, group1, DSA, MD5")

func (u *UI) pageConnections(f *form) {
	v := u.state.Settings
	f.row(flex(2, 300, func(f *form) {
		if u.security.Strict() || u.isOff("oldEncryption") {
			f.head("Modern encryption", "Required by the active security policy.")
			return
		}
		f.choose("Encryption for sessions without a choice of their own", v.Algorithms, ciphers, func(n string) { u.set(func(s *model.Settings) { s.Algorithms = n }) })
	}), flex(1, 200, func(f *form) {
		f.choose("A server that does not answer", digits(v.ConnectSec), withNow(digits(v.ConnectSec), options("15", "Try for 15 s", "30", "Try for 30 s", "60", "Try for a minute", "120", "Try for 2 minutes", "300", "Try for 5 minutes", "-1", "Try until I stop it")), func(n string) {
			u.set(func(s *model.Settings) { s.ConnectSec, _ = strconv.Atoi(n) })
		})
	}))
	if v.Algorithms == "legacy" {
		f.warns("Then nothing warns you when a server offers weak encryption. Choose it for single sessions where that is possible.")
	}
	f.row(flex(1, 200, func(f *form) {
		f.choose("Keep idle connections open", digits(v.KeepAlive.Seconds), withNow(digits(v.KeepAlive.Seconds), options("0", "Off", "30", "Every 30 s", "60", "Every minute", "300", "Every 5 minutes")), func(n string) {
			u.set(func(s *model.Settings) { s.KeepAlive.Seconds, _ = strconv.Atoi(n) })
		})
	}), flex(1, 260, func(f *form) {
		if u.security.Strict() {
			f.note("Only protocol keepalives are allowed. No text is sent to the terminal.")
			return
		}
		f.typed("By sending, empty for a packet nobody sees", v.KeepAlive.Send, opt{mono: true}, func(n string) { u.set(func(s *model.Settings) { s.KeepAlive.Send = n }) })
	}))
	f.row(fix(400, func(f *form) {
		f.choose("When a session ends", first(v.OnEnd, "auto"), options("auto", "Close shells of this computer, keep the others", "stay", "Keep its tile", "close", "Close its tile"), func(n string) { u.set(func(s *model.Settings) { s.OnEnd = n }) })
	}))
	f.toggled("Ask before a connected session is closed", v.ConfirmClose, func(on bool) { u.set(func(s *model.Settings) { s.ConfirmClose = on }) })
}

// withNow adds the value in use when it is none of those that are offered.
func withNow(now string, list []option) []option {
	if !slices.ContainsFunc(list, func(o option) bool { return o.value == now }) {
		list = append(list, option{value: now, name: now + " s"})
	}
	return list
}

// ---- shortcuts

type keysPage struct{ find string }

func (p *keysPage) draw(f *form) {
	u := f.UI
	keymap := u.state.Settings.Keymap
	change := func(id string, k *string) {
		u.set(func(s *model.Settings) {
			if s.Keymap == nil {
				s.Keymap = map[string]string{}
			}
			if k == nil {
				delete(s.Keymap, id)
			} else {
				s.Keymap[id] = *k
			}
		})
	}
	f.note("Click a shortcut and press the new keys. Delete removes it. A key that is used here does not reach the server: press Esc and then the letter when a program there needs Alt with that letter. Alt+B, Alt+F and Alt+D stay free, because shells move and delete by words with them.")
	f.text("", &p.find, opt{hint: "Find a command or a key", icon: "search"})
	keysOnly(f.canvas, &u.catching, func(e key.Event) {
		id := u.catching
		if id == "" {
			return
		}
		switch {
		case e.Name == key.NameTab && e.Modifiers == 0:
			u.catching = ""
			return
		case e.Modifiers == 0 && (e.Name == key.NameDeleteBackward || e.Name == key.NameDeleteForward):
			none := ""
			change(id, &none)
			u.catching = ""
			return
		}
		k := chordOf(e)
		if k == "" || e.Modifiers&^key.ModShift == 0 && !strings.HasPrefix(string(e.Name), "F") && e.Name != "Insert" {
			return // it would take a letter away from the terminal
		}
		u.catching = ""
		if k == here(commandByID[id].keys) {
			change(id, nil)
		} else {
			change(id, &k)
		}
	})
	f.area1(f.x, f.y, 1, 1, func(c canvas) { event.Op(c.gtx.Ops, &u.catching) })
	if u.catching != "" && !f.gtx.Focused(&u.catching) && u.focus == nil {
		if u.caught {
			u.catching, u.caught = "", false
		}
	} else if u.catching != "" {
		u.caught = true
	}
	owner := map[string][]string{}
	for i := range commands {
		if k := u.keysFor(commands[i].id); k != "" {
			owner[k] = append(owner[k], commands[i].id)
		}
	}
	group, any := "", false
	for i := range commands {
		c := &commands[i]
		k := u.keysFor(c.id)
		if !matches(c.name+" "+k+" "+c.group, p.find) {
			continue
		}
		any = true
		if c.group != group {
			group = c.group
			y := f.next(24)
			f.canvas.label(f.x, y+2, f.w, 22, 15, f.fg, group, font.Medium)
			f.gap = 0
			f.space(4)
		}
		f.gap = 0
		y := f.next(36)
		f.canvas.box(f.x, y+35, f.w, 1, 0, blend(f.panel, f.border, .7))
		const box = 176
		_, own := keymap[c.id]
		note, col := "", f.sub
		if len(c.also) > 0 && !own {
			note = "also " + strings.Join(c.also, ", ")
		}
		for _, o := range owner[k] {
			if o != c.id {
				note, col = "also used by "+commandByID[o].name, f.warn
			}
		}
		nw := f.textW(c.name)
		f.canvas.text(f.x, y, nw+3, 35, f.fg, c.name)
		f.small(f.x+nw+12, y, f.w-nw-box-90, 35, col, note)
		if own {
			f.press(btn{name: "Reset", fn: func() { change(c.id, nil) }}, f.x+f.w-box-70, y+4, 60, 27)
		}
		x := f.x + f.w - box
		catching := u.catching == c.id
		edge := f.border
		if f.hit("key-"+c.id, x, y+4, box, 27, "", func() { u.catching, u.caught = c.id, false; u.focus = &u.catching }) || catching {
			edge = f.accent
		}
		f.outline(x, y+4, box, 27, min(f.radius, 7), f.base, edge)
		switch {
		case catching:
			f.canvas.text(x+10, y+4, box-14, 27, f.accent, "Press the keys")
		case k == "":
			f.canvas.text(x+10, y+4, box-14, 27, blend(f.base, f.sub, .7), "None")
		default:
			f.textFont(x+10, y+4, box-14, 27, 12, f.fg, k, monospace)
		}
	}
	f.gap = 14
	if !any {
		f.note("Nothing found.")
	}
}

// ---- logs

type logsPage struct {
	all    loaded[app.Logs]
	marked map[string]bool
	find   string
}

func (p *logsPage) draw(f *form) {
	f.profileWarning("New session logs and recordings are")
	if f.security.Strict() {
		f.note("STIG hardening disables logging and recordings.")
		return
	}
	if f.profileKey != nil {
		f.note("New logs and recordings are encrypted. Older logs outside this profile may still be readable.")
		f.button(btn{name: "Export readable copy…", fn: f.UI.exportProfileCopy})
	}
	u := f.UI
	v := u.state.Settings
	log := func(change func(*model.LogOptions)) { u.set(func(s *model.Settings) { change(&s.Logging) }) }
	f.row(fix(130, func(f *form) {
		f.choose("Log every session", first(v.Logging.Auto, "off"), onOff, func(n string) { log(func(l *model.LogOptions) { l.Auto = n }) })
	}), flex(1, 300, func(f *form) {
		f.typed("File. %N name, %H host, %Y-%M-%D date, %h%m%s time", v.Logging.Path, opt{mono: true}, func(n string) { log(func(l *model.LogOptions) { l.Path = n }) })
	}))
	days := digits(v.KeepLogDays)
	f.row(flex(1, 190, func(f *form) {
		f.choose("Content", first(v.Logging.Format, "clean"), logFormats, func(n string) { log(func(l *model.LogOptions) { l.Format = n }) })
	}), flex(1, 140, func(f *form) {
		f.choose("Time before every line", first(v.Logging.Timestamps, "off"), onOff, func(n string) { log(func(l *model.LogOptions) { l.Timestamps = n }) })
	}), flex(1, 140, func(f *form) {
		f.choose("When the file exists", first(v.Logging.Overwrite, "off"), options("off", "Add to it", "on", "Replace it"), func(n string) { log(func(l *model.LogOptions) { l.Overwrite = n }) })
	}), flex(1, 120, func(f *form) {
		list := options("0", "Always", "7", "7 days", "30", "30 days", "90", "90 days", "180", "180 days", "365", "One year", "1095", "Three years")
		if !slices.ContainsFunc(list, func(o option) bool { return o.value == days }) {
			list = append(list, option{value: days, name: days + " days"})
		}
		f.choose("Keep logs", days, list, func(n string) {
			k, _ := strconv.Atoi(n)
			run := func() { u.set(func(s *model.Settings) { s.KeepLogDays = k }) }
			if k > 0 && (v.KeepLogDays == 0 || k < v.KeepLogDays) {
				u.confirmDanger("Keep logs for "+n+" days?", "Logs that were last written more than "+n+" days ago are deleted, now and from then on every day. Files that something else wrote are left alone.", "Delete old logs", run)
			} else {
				run()
			}
		})
	}))
	f.note("A log goes on in a new file after 100 MB, and ends with a message before the disk is full.")
	all, ok := p.all.get(u, u.a.Logs)
	if !ok {
		return
	}
	var total int64
	for _, x := range all.Files {
		total += x.Size
	}
	if len(all.Files) == 0 {
		f.head("Logs on this computer", "None yet. They go to "+all.Folder)
	} else {
		f.head("Logs on this computer", plural(len(all.Files), "One file", "files")+", "+size(total)+". New ones go to "+all.Folder)
		var hits []app.LogFile
		var free, picked []string
		var freeSize, pickedSize int64
		for _, x := range all.Files {
			if !matches(x.Session+" "+x.Path, p.find) {
				continue
			}
			hits = append(hits, x)
			if x.Open {
				continue
			}
			free, freeSize = append(free, x.Path), freeSize+x.Size
			if p.marked[x.Path] {
				picked, pickedSize = append(picked, x.Path), pickedSize+x.Size
			}
		}
		wipe := func(files []string, bytes int64) func() {
			return func() {
				u.confirmDanger(firstIf(len(files) == 1, "Delete this log?", "Delete "+digits(len(files))+" logs?"), size(bytes)+" on this computer. They cannot be brought back.", "Delete", func() {
					fetch(u, func() (int, error) { return u.a.DeleteLogs(files) }, func(n int) {
						u.toast(plural(n, "One log is deleted", "logs are deleted"))
						p.marked = nil
						p.all.again()
					})
				})
			}
		}
		y := f.next(31)
		b := f.bind(&p.find, false, opt{})
		f.field(b.ed, f.x, y, 230, 31, opt{hint: "Filter", icon: "search"})
		f.sync(b, &p.find)
		x := f.x + f.w
		put := func(b btn) {
			w := f.widthOf(b)
			x -= w
			f.press(b, x, y, w, 31)
			x -= 8
		}
		put(btn{name: firstIf(p.find != "", "Delete the "+digits(len(free))+" shown…", "Delete all…"), off: len(free) == 0, fn: wipe(free, freeSize)})
		if len(picked) > 0 {
			put(btn{name: "Delete the " + firstIf(len(picked) == 1, "chosen one", digits(len(picked))+" chosen") + "…", fn: wipe(picked, pickedSize)})
		}
		mark := func(i int) {
			if hits[i].Open {
				return
			}
			if p.marked == nil {
				p.marked = map[string]bool{}
			}
			p.marked[hits[i].Path] = !p.marked[hits[i].Path]
		}
		file := func(i int) string {
			if rel, err := filepath.Rel(all.Folder, hits[i].Path); err == nil && !strings.HasPrefix(rel, "..") {
				return rel
			}
			return hits[i].Path
		}
		f.table("logs", len(hits), table{height: 330, sort: sorting{3, true}, click: mark, none: "Nothing found.", tip: func(i int) string { return hits[i].Path }},
			col{w: 15, draw: func(c canvas, i, w int) {
				if !hits[i].Open {
					c.check("", 0, 8, p.marked[hits[i].Path], nil)
				}
			}},
			col{name: "Session", w: 90, fr: 1, text: func(i int) string { return hits[i].Session }, by: byText(func(i int) string { return hits[i].Session })},
			col{name: "File", w: 120, fr: 2, mono: true, dim: true, text: file, by: byText(file)},
			col{name: "Last written", w: 104, dim: true, text: func(i int) string { return firstIf(hits[i].Open, "right now", when(hits[i].Time)) }, by: byNumber(func(i int) int64 { return hits[i].Time.Unix() })},
			col{name: "Size", w: 66, num: true, text: func(i int) string { return size(hits[i].Size) }, by: byNumber(func(i int) int64 { return hits[i].Size })})
	}
	f.box(func(f *form) {
		y := f.next(29)
		f.canvas.text(f.x, y, f.w-100, 29, f.fg, "Activity log of other tools")
		tw := f.textW("Activity log of other tools") + 10
		f.canvas.text(f.x+tw, y, 160, 29, f.sub, firstIf(all.Activity > 0, size(all.Activity), "is empty"))
		f.press(btn{name: "Empty it…", off: all.Activity == 0, fn: func() {
			u.confirmDanger("Empty the record?", "Who started which job, plan or change from here is forgotten.", "Empty it", func() {
				u.task(func() error {
					err := u.a.ClearActivity()
					u.post(p.all.again)
					return err
				})
			})
		}}, f.x+f.w-88, y, 88, 29)
	})
	f.note("Deleting removes the files from the disk. It does not overwrite what lay there: on a disk that is not encrypted, special tools can sometimes still find parts of it.")
}

var logFormats = options("clean", "Clean text", "raw", "Everything, with control codes", "cast", "Recording to play back")

// ---- triggers and snippets

var triggerActions = options("notify", "Show a message", "mark", "Mark the tab", "bell", "Ring the bell", "send", "Send a macro")

type triggersPage struct {
	t   *model.Trigger
	pat patternEditor
}

func (p *triggersPage) draw(f *form) {
	f.profileWarning("Triggers and replies are")
	u := f.UI
	list := u.state.Triggers
	if t := p.t; t != nil {
		cool := digits(t.CooldownSec)
		f.row(flex(1, 170, func(f *form) { f.text("Name", &t.Name, opt{focus: true}) }),
			flex(1, 160, func(f *form) { f.pick("Then", &t.Action, triggerActions) }),
			fix(130, func(f *form) {
				f.choose("Not again for", cool, withNow(cool, options("0", "No pause", "5", "5 s", "60", "1 minute", "600", "10 minutes")), func(v string) { t.CooldownSec, _ = strconv.Atoi(v) })
			}))
		if t.Action != "mark" && t.Action != "bell" {
			f.text(firstIf(t.Action == "send", "Macro to send", "Message, empty shows the line"), &t.Value, opt{mono: t.Action == "send"})
		}
		if t.Action == "send" {
			f.warns("The program types this on its own whenever such a line appears, whoever wrote it. A server can print any text.")
		}
		f.pattern(&p.pat, "When a line has", &t.Pattern, true)
		f.toggle("Match case", &t.MatchCase)
		why := ""
		if t.Name == "" {
			why = "Enter a name first."
		} else if t.Pattern == "" {
			why = "Enter the text to wait for first."
		} else if _, err := parsePattern(t.Pattern); err != nil {
			why = "The pattern has a mistake."
		}
		f.buttons(btn{name: "Save trigger", pri: true, why: why, fn: func() {
			fetch(u, func() (model.Trigger, error) { return u.a.SaveTrigger(*t) }, func(model.Trigger) { p.t = nil; u.changed() })
		}}, btn{name: "Cancel", fn: func() { p.t = nil }})
		return
	}
	f.note("A trigger acts when a line of output matches, in every session.")
	edit := func(i int) { t := list[i]; p.t = &t; p.pat = patternEditor{} }
	if len(list) > 0 {
		names := map[string]string{}
		for _, a := range triggerActions {
			names[a.value] = a.name
		}
		names["script"] = "Run a script"
		f.table("triggers", len(list), table{double: edit, tip: func(i int) string { return list[i].Pattern }},
			col{name: "On", w: 34, draw: func(c canvas, i, w int) {
				t := list[i]
				c.hit("tron"+t.ID, 0, 4, 34, 24, "", func() {
					t.Disabled = !t.Disabled
					fetch(u, func() (model.Trigger, error) { return u.a.SaveTrigger(t) }, func(model.Trigger) { u.changed() })
				})
				c.drawSwitch(0, 7, !t.Disabled)
			}},
			col{name: "Name", w: 110, fr: 1, text: func(i int) string { return list[i].Name }, by: byText(func(i int) string { return list[i].Name })},
			col{name: "When a line has", w: 140, fr: 1.6, mono: true, dim: true, text: func(i int) string { return list[i].Pattern }},
			col{name: "Then", w: 120, dim: true, text: func(i int) string { return names[list[i].Action] }, by: byText(func(i int) string { return names[list[i].Action] })},
			col{w: 112, draw: func(c canvas, i, w int) {
				c.acts("tr"+list[i].ID, w, btn{name: "Edit", fn: func() { edit(i) }}, btn{name: "Delete", fn: func() {
					id := list[i].ID
					u.confirmDanger("Delete "+list[i].Name+"?", "", "Delete", func() { u.task(func() error { return u.a.DeleteTrigger(id) }) })
				}})
			}})
	}
	f.button(btn{name: "Trigger", icon: "plus", fn: func() { p.t = &model.Trigger{Action: "notify", CooldownSec: 5}; p.pat = patternEditor{} }})
}

type snippetsPage struct{ s *model.Snippet }

func (p *snippetsPage) draw(f *form) {
	f.profileWarning("Snippets are")
	u := f.UI
	list := u.state.Snippets
	if s := p.s; s != nil {
		f.text("Name", &s.Name, opt{focus: true})
		f.area("Text. The same tags as in buttons work here", &s.Body, max(160, f.room-190))
		f.buttons(btn{name: "Save snippet", pri: true, why: firstIf(s.Name == "", "Enter a name first.", firstIf(s.Body == "", "Enter the text to send first.", "")), fn: func() {
			fetch(u, func() (model.Snippet, error) { return u.a.SaveSnippet(*s) }, func(model.Snippet) { p.s = nil; u.changed() })
		}}, btn{name: "Cancel", fn: func() { p.s = nil }})
		return
	}
	f.note("Snippets are longer pieces of text. Run them from the command palette.")
	edit := func(i int) { s := list[i]; p.s = &s }
	lines := func(i int) int { return strings.Count(strings.TrimSuffix(list[i].Body, "\n"), "\n") + 1 }
	if len(list) > 0 {
		f.table("snippets", len(list), table{double: edit, tip: func(i int) string {
			b := []rune(list[i].Body)
			return string(b[:min(len(b), 500)])
		}},
			col{name: "Name", w: 120, fr: 1, text: func(i int) string { return list[i].Name }, by: byText(func(i int) string { return list[i].Name })},
			col{name: "Text", w: 160, fr: 2, mono: true, dim: true, text: func(i int) string { l, _, _ := strings.Cut(list[i].Body, "\n"); return l }},
			col{name: "Lines", w: 44, num: true, text: func(i int) string { return digits(lines(i)) }, by: byNumber(lines)},
			col{w: 112, draw: func(c canvas, i, w int) {
				c.acts("sn"+list[i].ID, w, btn{name: "Edit", fn: func() { edit(i) }}, btn{name: "Delete", fn: func() {
					id := list[i].ID
					u.confirmDanger("Delete "+list[i].Name+"?", "", "Delete", func() { u.task(func() error { return u.a.DeleteSnippet(id) }) })
				}})
			}})
	}
	f.button(btn{name: "Snippet", icon: "plus", fn: func() { p.s = &model.Snippet{} }})
}

// ---- known hosts and certificates

type hostsPage struct {
	list          loaded[[]transport.KnownHost]
	rev           int
	focus         hostRef
	find, filter  string
	own           bool
	pattern, keyT string
}

func hostKind(h transport.KnownHost) string {
	if h.Revoked {
		return "Revoked"
	}
	if h.Authority {
		return "Authority"
	}
	return "Trusted"
}

// A key can belong to multiple hosts. Focus the inspected device, not
// another grant for that key. A revocation applies to all of them.
type hostRef struct{ address, fingerprint string }

func (r hostRef) matches(h transport.KnownHost) bool {
	if r.fingerprint == "" || r.fingerprint != h.SHA256 {
		return false
	}
	return h.Revoked || !h.Authority && (r.address == "" || slices.Contains(strings.Split(h.Hosts, ","), r.address))
}

// A connected device may have no saved entry. Such rows are for inspection
// and explicit revocation only. Never grant trust just to populate the list.
type hostView struct {
	transport.KnownHost
	source    transport.HostSource
	publicKey string
	valid     func() bool
}

func (h hostView) status() string {
	if h.source != "" {
		return string(h.source)
	}
	return hostKind(h.KnownHost)
}

func (u *UI) hostViews(saved []transport.KnownHost) []hostView {
	seen := make(map[hostRef]bool)
	blocked := make(map[string]bool)
	rows := make([]hostView, 0, len(saved))
	for _, h := range saved {
		rows = append(rows, hostView{KnownHost: h})
		if h.Revoked {
			blocked[h.SHA256] = true
		} else if !h.Authority {
			for name := range strings.SplitSeq(h.Hosts, ",") {
				seen[hostRef{name, h.SHA256}] = true
			}
		}
	}
	for _, t := range u.tabsInOrder() {
		h := t.info.Info.SSHHost
		// A forgotten profile entry stays gone even if its session is still open.
		if t.info.State != "open" || h.Source == "" || h.Source == transport.HostProfile || blocked[h.SHA256] {
			continue
		}
		id := hostRef{h.Address, h.SHA256}
		if seen[id] {
			continue
		}
		seen[id] = true
		rows = append(rows, hostView{
			KnownHost: transport.KnownHost{Hosts: h.Address, KeyType: h.KeyType, SHA256: h.SHA256},
			source:    h.Source, publicKey: h.PublicKey, valid: u.guard(t),
		})
	}
	return rows
}

func (f *form) fingerprint(label, value string) {
	if value == "" {
		return
	}
	f.box(func(f *form) {
		f.caption(label)
		f.code(value)
		f.buttons(btn{name: "Copy fingerprint", icon: "copy", fn: func() { f.UI.copy(value) }})
	})
}

func (u *UI) copyFingerprint(value string) btn {
	return btn{icon: "copy", tip: "Copy full SHA-256 fingerprint", fn: func() { u.copy(value) }}
}

// The server cannot request this prompt. Only a typed decision from the
// local host-key checker carries a fingerprint and the source of the block.
func (u *UI) blockedConnection(b *transport.RevokedHostKey) {
	d := u.show("SSH connection blocked")
	d.width, d.no, d.safe = 570, "Close", true
	d.body = func(f *form) {
		f.code(b.Address)
		f.warns(firstIf(b.Authority, "The SSH authority that signed this server's certificate is revoked.", "This server's SSH host key is revoked."))
		f.fingerprint(firstIf(b.Authority, "Signing authority · SHA-256", "Host key · SHA-256"), b.Fingerprint)
		if b.InProfile {
			f.plain("This profile blocks the key at every address. If you blocked it by accident, review the entry and verify the fingerprint independently before removing the block.")
		}
		if b.External {
			f.warns("Your external ~/.ssh/known_hosts file blocks this key. Only the owner of that file can lift this block. A profile change cannot override it.")
		}
	}
	if b.InProfile {
		d.ok("Review block", func() error {
			u.later(func() {
				// Look the row up again. Never unblock by address, position
				// or a fingerprint parsed from an error message.
				fetch(u, u.a.KnownHosts, func(rows []transport.KnownHost) {
					for _, row := range rows {
						if row.Revoked && row.SHA256 == b.Fingerprint {
							p := &hostsPage{}
							p.review(u, hostView{KnownHost: row})
							return
						}
					}
					u.toast("This key is no longer blocked in this profile")
				})
			})
			return nil
		})
	}
}

func (p *hostsPage) draw(f *form) {
	u := f.UI
	if p.rev != u.rev {
		p.rev = u.rev
		p.list.again()
	}
	saved, ok := p.list.get(u, u.a.KnownHosts)
	f.note("Saved SSH keys and connected devices. Forget removes one saved entry. Revoke blocks a key at every address in this profile.")
	if !ok {
		if p.list.err != nil {
			f.buttons(btn{name: "Refresh", fn: p.list.again})
		}
		return
	}
	list := u.hostViews(saved)
	var hits []hostView
	totals := map[string]int{}
	for _, h := range list {
		kind := h.status()
		if h.source != "" {
			kind = "Connected"
		}
		totals[kind]++
		if (p.filter == "" || p.filter == kind) && (p.find == "" || matches(h.Hosts+" "+h.KeyType+" "+h.SHA256+" "+h.Note+" "+h.status(), p.find)) {
			hits = append(hits, h)
		}
	}
	servers, authorities := totals["Trusted"], totals["Authority"]
	wipe := func(all bool) func() {
		return func() {
			title := "Forget all " + digits(servers) + " servers?"
			if all {
				title = "Forget all server keys and SSH authorities?"
			} else if servers == 1 {
				title = "Forget the only known server?"
			}
			u.confirmDanger(title, "Verify server fingerprints again before you trust them. Revoked keys, X.509 certificates and your external known_hosts file are kept.", "Forget all", func() {
				fetch(u, func() (int, error) { return u.a.ForgetHosts(all) }, func(n int) {
					u.toast(plural(n, "One key is forgotten", "keys are forgotten"))
					p.list.again()
				})
			})
		}
	}
	f.choose("Show", p.filter, options(
		"", "All ("+digits(len(list))+")",
		"Trusted", "Trusted ("+digits(servers)+")",
		"Authority", "Authorities ("+digits(authorities)+")",
		"Revoked", "Revoked ("+digits(totals["Revoked"])+")",
		"Connected", "Unsaved connections ("+digits(totals["Connected"])+")",
	), func(v string) { p.filter = v })
	f.text("Search", &p.find, opt{hint: "Host, fingerprint, key type or reason", icon: "search"})
	f.buttons(btn{name: "Refresh", fn: p.list.again}, btn{name: "Add authority", icon: "plus", fn: func() { p.own = true }}, btn{name: "Block public key…", fn: func() { p.blockPublic(u) }}, btn{name: "Forget all…", right: true, off: servers+authorities == 0, fn: func() {
		if authorities == 0 {
			wipe(false)()
			return
		}
		u.openMenu(entry{name: "Server keys only", off: servers == 0, run: wipe(false)}, entry{name: "Server keys and SSH authorities", danger: true, run: wipe(true)})
	}})
	if p.own {
		f.box(func(f *form) {
			f.note("An SSH authority signs the keys of servers. Trust it once and its servers need no question of their own.")
			f.text("Servers it may vouch for", &p.pattern, opt{mono: true, hint: "*.example.com,10.20.*", focus: true})
			f.text("Its public key", &p.keyT, opt{mono: true, hint: "ssh-ed25519 AAAA…"})
			why := firstIf(strings.TrimSpace(p.pattern) == "", "Enter the servers it vouches for first.", firstIf(strings.TrimSpace(p.keyT) == "", "Paste its public key first.", ""))
			f.buttons(btn{name: "Trust it", pri: true, why: why, fn: func() {
				h, k := strings.TrimSpace(p.pattern), strings.TrimSpace(p.keyT)
				fetch(u, func() (bool, error) { return true, u.a.AddAuthority(h, k) }, func(bool) { p.own, p.pattern, p.keyT = false, "", ""; p.list.again() })
			}}, btn{name: "Cancel", fn: func() { p.own = false }})
		})
	}
	review := func(i int) { p.review(u, hits[i]) }
	focused := func(i int) bool { return p.focus.matches(hits[i].KnownHost) }
	if p.focus.fingerprint != "" && p.find == "" && p.filter == "" && !slices.ContainsFunc(hits, func(h hostView) bool { return p.focus.matches(h.KnownHost) }) {
		f.note("No entry matches this connection. Check the host and fingerprint before changing any other key.")
	}
	// In small windows leave the key type in Review and the tooltip.
	// Put the hash name in the heading so even a short cell shows key bytes.
	cols := []col{
		{name: firstIf(f.w < 620, "Host", "Host or scope"), w: 128, fr: 1, mono: true, text: func(i int) string { return hits[i].Hosts }, by: byText(func(i int) string { return hits[i].Hosts })},
		{name: "Status", w: 82, ink: func(i int) ink {
			if hits[i].Revoked {
				return f.canvas.bad
			}
			return ink{}
		}, text: func(i int) string { return hits[i].status() }, by: byText(func(i int) string { return hits[i].status() })},
	}
	if f.w >= 660 {
		cols = append(cols, col{name: "Key", w: 94, dim: true, text: func(i int) string { return hits[i].KeyType }})
	}
	cols = append(cols,
		col{name: "SHA-256", w: 100, fr: 1.2, mono: true, text: func(i int) string { return strings.TrimPrefix(hits[i].SHA256, "SHA256:") }},
		col{w: 178, draw: func(c canvas, i, w int) {
			h := hits[i]
			actions := []btn{u.copyFingerprint(h.SHA256), {name: "Review", fn: func() { review(i) }}}
			if h.source == "" && !h.Revoked {
				actions = append(actions, p.forget(u, h.KnownHost, nil))
			}
			c.acts("kh"+digits(h.Line)+":"+h.Hosts+":"+h.SHA256, w, actions...)
		}})
	f.table("hosts", len(hits), table{first: focused, selected: focused, height: max(188, f.room-f.y-28), none: firstIf(p.find != "" || p.filter != "", "No matching keys.", "No keys in this profile yet."), click: review, tip: func(i int) string {
		return strings.TrimSpace(hits[i].Hosts + "\n" + hits[i].KeyType + "  " + hits[i].SHA256 + "\n" + hits[i].Note)
	}}, cols...)
}

const blockScope = "This removes all trust entries for this key in the profile and blocks it at every address. Certificates signed by this key will also be refused. Close any existing connections separately."

// Include every matching grant in the profile, even if a search or status
// filter is hiding it. Keep a long list out of the confirmation buttons.
func (p *hostsPage) affected(fingerprint string) func(*form) {
	var names []string
	for _, h := range p.list.v {
		if h.SHA256 == fingerprint && !h.Revoked {
			names = append(names, hostKind(h)+" · "+h.Hosts)
		}
	}
	return func(f *form) {
		if len(names) == 0 {
			return
		}
		f.caption(plural(len(names), "One matching trust entry", "matching trust entries"))
		for _, name := range names[:min(3, len(names))] {
			f.code(name)
		}
		if len(names) > 3 {
			f.note("Search for this fingerprint under All to review the remaining " + digits(len(names)-3) + ".")
		}
	}
}

func (p *hostsPage) blockPublic(u *UI) {
	d := u.show("Block an SSH public key")
	d.width = 560
	var text, reason string
	d.body = func(f *form) {
		f.plain("Use a public host key or signing key from a trusted source. Do not paste a private key.")
		f.text("OpenSSH public key", &text, opt{mono: true, focus: true, hint: "ssh-ed25519 AAAA…"})
		f.text("Reason (optional)", &reason, opt{hint: "For example, retired device"})
	}
	d.ready = func() string {
		if strings.TrimSpace(text) == "" {
			return "Paste a public key first."
		}
		return firstIf(len(strings.TrimSpace(reason)) > 256, "Use at most 256 bytes for the reason.", "")
	}
	d.ok("Review key", func() error {
		value, note := text, reason
		key, err := transport.ReadBlockKey(value)
		if err != nil {
			return err
		}
		u.later(func() {
			q := u.confirmDanger("Revoke "+key.KeyType+" key?", blockScope, "Revoke key", func() {
				u.task(func() error {
					err := app.BlockPublicKey(u.a, value, key.SHA256, note)
					u.post(func() {
						if err == nil {
							p.find = key.SHA256
							p.filter = "Revoked"
							u.toast("Key revoked for this profile")
						}
						p.list.again()
					})
					return err
				})
			})
			q.width, q.safe = 560, true
			details, affected := withFingerprint(q.body, key.SHA256), p.affected(key.SHA256)
			q.body = func(f *form) { details(f); affected(f) }
		})
		return nil
	})
}

func (p *hostsPage) apply(u *UI, d *dialog, message string, work func() error) {
	if d != nil {
		u.finish(d)
	}
	u.task(func() error {
		err := work()
		u.post(func() {
			p.list.again()
			if err == nil {
				u.toast(message)
			}
		})
		return err
	})
}

func (p *hostsPage) forget(u *UI, h transport.KnownHost, d *dialog) btn {
	return btn{name: "Forget…", fn: func() {
		q := u.confirmDanger("Forget this "+firstIf(h.Authority, "SSH authority", "host key")+"?", "Only this entry will be removed. Other authorities or trust files may still accept the key. Existing connections stay open.", "Forget", func() {
			p.apply(u, d, "Entry forgotten", func() error { return u.a.ForgetHost(h) })
		})
		q.width, q.safe = 560, true
		text := q.body
		q.body = func(f *form) { f.code(h.Hosts); f.code(h.SHA256); text(f) }
	}}
}

func (p *hostsPage) review(u *UI, h hostView) {
	d := u.show("Review SSH key")
	d.width, d.no = 575, "Close"
	d.body = func(f *form) {
		f.caption(h.status() + "  ·  " + h.KeyType)
		f.code(h.Hosts)
		f.fingerprint("SSH public key · SHA-256", h.SHA256)
		if h.Revoked {
			f.warns("Blocked for new SSH connections to every host in this profile.")
			if h.Note != "" {
				f.plain(h.Note)
			}
		} else if h.source != "" {
			switch h.source {
			case transport.HostOnce:
				f.plain("You chose Just this once. No trust entry was saved. This row disappears when the connection ends.")
			case transport.HostOpenSSH:
				f.plain("This key was trusted through ~/.ssh/known_hosts. GigaPuTTY leaves that file unchanged. To forget this host, remove its entry there.")
			case transport.HostAuthority, transport.HostX509:
				f.plain("A trusted certificate identified this device. Revoking this host key leaves the signing authority and its other devices alone.")
			}
			if !h.valid() {
				f.warns("This connection has ended.")
			}
		} else if h.Authority {
			f.plain("This authority can sign host certificates for the listed patterns. Forget it to remove that grant. Revoke it if the signing key has been compromised.")
		} else {
			f.plain("Forget removes this entry. Revoke blocks the key everywhere in the profile, including other names for the same device.")
		}
	}
	if h.Revoked {
		d.foot = []btn{{name: "Remove block…", danger: true, fn: func() {
			q := u.confirmDanger("Remove this SSH revocation?", "This removes the block without restoring deleted entries. Other trust sources, including your system known_hosts file, may accept the key immediately.", "Remove block", func() { p.apply(u, d, "Revocation removed", func() error { return u.a.UnblockHost(h.KnownHost) }) })
			q.safe = true
			q.body = withFingerprint(q.body, h.SHA256)
		}}}
		return
	}
	if h.source == "" {
		d.foot = append(d.foot, p.forget(u, h.KnownHost, d))
	}
	d.foot = append(d.foot, btn{name: "Revoke…", danger: true, fn: func() {
		reason := ""
		affected := p.affected(h.SHA256)
		q := u.confirmDanger("Revoke this SSH key?", blockScope, "Revoke key", func() {
			note := reason
			if h.source != "" && !h.valid() {
				u.problem(errOtherConnection)
				return
			}
			p.apply(u, d, "Key revoked for this profile", func() error {
				if h.source != "" {
					return app.BlockPublicKey(u.a, h.publicKey, h.SHA256, note)
				}
				return u.a.RevokeHost(h.KnownHost, note)
			})
		})
		q.width, q.safe = 560, true
		q.body = func(f *form) {
			f.code(h.Hosts)
			f.code(h.SHA256)
			affected(f)
			f.plain(blockScope)
			f.text("Reason (optional)", &reason, opt{hint: "For example, retired device"})
		}
		q.ready = func() string {
			if h.source != "" && !h.valid() {
				return errOtherConnection.Error()
			}
			return firstIf(len(strings.TrimSpace(reason)) > 256, "Use at most 256 bytes for the reason.", "")
		}
	}})
}

func withFingerprint(body func(*form), sha string) func(*form) {
	return func(f *form) { f.code(sha); body(f) }
}

type authorityPage struct {
	list    loaded[[]transport.X509Authority]
	lists   []transport.RevocationList
	read    string // path that was read
	bad     string
	path    string
	fresh   bool
	loading bool
	request int
}

func onDay(t int64) string { return time.Unix(t, 0).Format("Jan 2, 2006") }

func (p *authorityPage) draw(f *form) {
	u := f.UI
	v := u.state.Settings.Authorities
	put := func(change func(*model.AuthorityOptions)) { u.set(func(s *model.Settings) { change(&s.Authorities) }) }
	if !p.fresh || p.read != v.Lists {
		p.request++
		request := p.request
		p.loading = v.Lists != ""
		p.fresh, p.read, p.path, p.lists, p.bad = true, v.Lists, v.Lists, nil, ""
		if v.Lists != "" {
			go func() {
				l, err := u.a.RevocationLists(v.Lists)
				u.post(func() {
					if p.request != request {
						return
					}
					p.loading = false
					p.lists = l
					if err != nil {
						p.bad = sentence(err.Error())
					}
				})
			}()
		}
	}
	use := func(path string) {
		p.path = strings.TrimSpace(path)
		put(func(a *model.AuthorityOptions) { a.Lists = p.path })
	}
	f.note("A server with an X.509 certificate needs no question when an authority that you trust has signed it, and it is for the name or address you connect to. All of it is checked on this computer, nothing is fetched.")
	list, ok := p.list.get(u, u.a.X509Authorities)
	if !ok {
		return
	}
	y := f.next(29)
	f.canvas.label(f.x, y, 300, 29, 15, f.fg, "Authorities that you trust", font.Medium)
	w := f.textW("Add from a file…") + 44
	f.press(btn{name: "Add from a file…", icon: "plus", fn: func() {
		u.picker("Certificates of authorities", "", false, false, false, func(files []string) {
			if len(files) == 0 {
				return
			}
			fetch(u, func() (int, error) { return u.a.AddX509Authority(files[0]) }, func(n int) {
				u.toast(firstIf(n == 0, "You trust it already", firstIf(n == 1, "You trust this authority now", "You trust "+digits(n)+" more authorities now")))
				p.list.again()
			})
		})
	}}, f.x+f.w-w, y, w, 29)
	if len(list) == 0 {
		f.note("None yet. PEM, DER and P7B files do.")
	} else {
		showCA := func(i int) {
			a := list[i]
			d := u.show("Trusted X.509 authority")
			d.width, d.accept = 590, "Done"
			d.body = func(f *form) {
				f.plain(a.Subject)
				f.plain("Signed by " + a.Issuer)
				f.plain("Valid until " + onDay(a.Until))
				f.fingerprint("Authority certificate · SHA-256", a.ID)
			}
		}
		f.table("authorities", len(list), table{height: 240, click: showCA, tip: func(i int) string { return list[i].Subject + "\nSHA-256 " + list[i].ID }},
			col{name: "Authority", w: 140, fr: 1.4, text: func(i int) string { return list[i].Subject }, by: byText(func(i int) string { return list[i].Subject })},
			col{name: "Signed by", w: 100, fr: 1, dim: true, text: func(i int) string {
				return firstIf(list[i].Issuer == list[i].Subject, "itself", list[i].Issuer)
			}, by: byText(func(i int) string { return list[i].Issuer })},
			col{name: "Valid until", w: 146, dim: true, text: func(i int) string { return onDay(list[i].Until) + firstIf(list[i].Expired, ", expired", "") }, ink: func(i int) ink {
				if list[i].Expired {
					return f.warn
				}
				return ink{}
			}, by: byNumber(func(i int) int64 { return list[i].Until })},
			col{w: 164, draw: func(c canvas, i, w int) {
				a := list[i]
				c.acts("ca"+a.ID, w, u.copyFingerprint(a.ID), btn{name: "View", fn: func() { showCA(i) }}, btn{name: "Forget", fn: func() {
					u.confirmDanger("Stop trusting "+a.Subject+"?", "Servers that it vouches for show their key again at the next connection.", "Stop trusting it", func() {
						u.task(func() error { err := u.a.ForgetX509Authority(a.ID); u.post(p.list.again); return err })
					})
				}})
			}})
	}
	f.toggled("Also trust the authorities of this computer", v.System, func(on bool) { put(func(a *model.AuthorityOptions) { a.System = on }) })
	if v.System {
		f.note("These are the ones your organization installed, and the public ones that vouch for websites.")
	}
	f.head("Revoked certificates", "The files your authority publishes. They are read again when they change.")
	y = f.named("A revocation list, or a folder with .crl files", 31)
	b := f.bind(&p.path, false, opt{mono: true})
	f.field(b.ed, f.x, y, f.w-160, 31, opt{hint: "None", mono: true, submit: func() { use(p.path) }})
	f.sync(b, &p.path)
	if f.k.blurred(b, f.gtx.Focused(b.ed), "") && p.path != v.Lists {
		f.later(func() { use(p.path) })
	}
	pick := func(dir bool) func() {
		return func() {
			u.picker(firstIf(dir, "Folder with revocation lists", "Revocation list"), v.Lists, dir, false, false, func(l []string) {
				if len(l) > 0 {
					use(l[0])
				}
			})
		}
	}
	f.press(btn{name: "File…", fn: pick(false)}, f.x+f.w-152, y, 68, 31)
	f.press(btn{name: "Folder…", fn: pick(true)}, f.x+f.w-78, y, 78, 31)
	if p.loading {
		f.note("Reading local revocation lists…")
	} else if p.bad != "" {
		f.fails(strings.TrimSuffix(p.bad, ".") + ". Until this works, servers with certificates are refused.")
	} else if v.Lists != "" && len(p.lists) == 0 {
		f.warns("There is no revocation list in it.")
	}
	if l := p.lists; len(l) > 0 {
		broken := false
		for _, x := range l {
			broken = broken || x.Problem != "" && x.Issuer == ""
		}
		showList := func(i int) {
			x := l[i]
			d := u.show("Certificate revocation list")
			d.width, d.accept = 530, "Done"
			d.body = func(f *form) {
				f.code(x.File)
				f.fingerprint("Revocation list (DER) · SHA-256", x.SHA256)
				if x.Issuer != "" {
					f.plain(x.Issuer)
					f.plain(digits(x.Entries) + " revoked certificates")
					if x.Until > 0 {
						f.plain("Next update due " + time.Unix(x.Until, 0).Format("Jan 2, 2006 15:04 MST"))
					}
				}
				if x.Old {
					f.warns("This list is out of date. Replace the file and reload the lists.")
				}
				if x.Problem != "" {
					f.warns(x.Problem)
				}
			}
		}
		f.table("revocation", len(l), table{height: 220, click: showList, tip: func(i int) string { return l[i].File }},
			col{name: "Authority or file", w: 130, fr: 1.3, text: func(i int) string { return first(l[i].Issuer, l[i].File) }, by: byText(func(i int) string { return first(l[i].Issuer, l[i].File) })},
			col{name: "Revoked", w: 60, num: true, text: func(i int) string { return firstIf(l[i].Issuer != "", digits(l[i].Entries), "") }, by: byNumber(func(i int) int { return l[i].Entries })},
			col{name: "Next one due", w: 100, dim: true, text: func(i int) string {
				if l[i].Until == 0 || l[i].Issuer == "" {
					return ""
				}
				return onDay(l[i].Until)
			}, by: byNumber(func(i int) int64 { return l[i].Until })},
			col{name: "State", w: 100, fr: 1, dim: true, text: func(i int) string { return first(l[i].Problem, firstIf(l[i].Old, "too old", "current")) }, ink: func(i int) ink {
				switch {
				case l[i].Problem != "" && l[i].Issuer == "":
					return f.canvas.bad
				case l[i].Problem != "" || l[i].Old:
					return f.warn
				}
				return ink{}
			}}, col{w: 98, draw: func(c canvas, i, w int) {
				view := btn{name: "View", fn: func() { showList(i) }}
				id := "crl" + digits(i)
				if l[i].SHA256 == "" {
					c.acts(id, w, view)
					return
				}
				c.acts(id, w, u.copyFingerprint(l[i].SHA256), view)
			}})
		if broken {
			f.fails("Until every file can be read, servers with certificates are refused.")
		}
	}
	if v.Lists != "" {
		f.note("These files belong to you. The program reads them where they are and keeps no copy, so nothing piles up.")
		f.buttons(btn{name: "Reload lists", off: p.loading, fn: func() { p.fresh = false }}, btn{name: "Stop using these lists…", fn: func() {
			q := u.confirmDanger("Remove the revocation list path?", "This profile will stop checking these files. If a current list is required, connections may be refused. The files will stay on disk.", "Remove path", func() { use("") })
			q.safe = true
		}})
	}
	f.toggled("Trust a certificate only when a current list covers it and the authorities above it", v.NeedList, func(on bool) { put(func(a *model.AuthorityOptions) { a.NeedList = on }) })
}

func pageLicense(f *form) {
	f.head("GigaPuTTY "+f.UI.state.Version, "GigaPuTTY's original code is licensed under the Apache License, Version 2.0. See LICENSES.txt in the distribution for third-party software and font licenses.")
	f.view("", strings.Trim(gigaputty.License, "\n"), f.rest(180))
}

func pageGuide(f *form) {
	for _, s := range [][]string{
		{"Connect and check", "Alt+Q opens quick connect. Type ops@switch:2222 or ssh://ops@[2001:db8::1]:22, or choose a saved session with the arrow keys. Check the address, the production marker and the host key before you enter a password. Changes of a session count from the next connection on."},
		{"Arrange what is open", "Every session has a tile of its own. Those that do not fit wait by name in the bar above the tiles. Click a name to show it there, or drag it to a side of a tile to see both. Alt+Z fills the workspace with one tile.", "Highlighting at the bottom of the window shows what colors the output. How much is colored is kept for each kind of system. Right click it to turn the colors off, everywhere or for one kind of system."},
		{"Send to a console", "Strict mode checks that every line came back whole before it presses Enter. When a device redraws or hides what is typed, look at the prompt. Trying a line again sends Ctrl+U first. Fixed delays and sending at once cannot check anything. Neither an echo nor a prompt proves that the device accepted a command.", "While you type into several sessions, the line at the bottom of the window says so and ends it. A session that reconnects does not get the shared keys any more."},
		{"Language models on your own computer", "In a shell, press Alt+X and search for AI tools (shell) for buttons that start them and list models. Once the program runs, switch to the bar for it. Choose the bar by the program, also when two of them run the same model.", "Pencil buttons type a text and leave Enter to you. They need a terminal of their own, so they do not work while you type into several."},
		{"Privacy", "Private tabs save no passwords, logs, commands or recent connections and are not brought back. Shared logins and SSH keys still work in them. What is on the screen stays there until the tab is closed. Trusted host keys, exports, scripts, the history on the server, the clipboard and records of the system can outlive a tab. Settings, Storage shows everything the program keeps."},
		{"Move to another computer", "Local profiles depend on this account and folder. Use Export portable profile in Profile security before moving. If export is restricted, leave the local profile in place. Close GigaPuTTY before moving an existing portable profile.", "Import sessions reads OpenSSH, PuTTY, folders with .ini files and XML exports. Look at proxies, jump hosts, key files and old algorithms before you connect. Encrypted sync shows everything before it changes something, and can undo it."},
		{"Scripts and automation", "Look at macros, sign-in steps and triggers before you turn them on. Run only scripts that you trust. Inventories are not refreshed on their own until you turn that on for the time the program runs. Your administrator can turn features off."},
	} {
		f.head(s[0], "")
		for _, t := range s[1:] {
			f.plain(t)
		}
	}
}
