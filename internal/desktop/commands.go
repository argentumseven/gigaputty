package desktop

import (
	"errors"
	"slices"
	"strings"
	"unicode"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
)

type action struct{ id, name, icon, chord string }

var commands = []action{
	{"open", "Quick connect", "link", "Alt+Q"}, {"new-session", "New session", "add", ""}, {"local-shell", "Local shell", "shell", "Alt+T"}, {"serial", "Serial console", "serial", ""},
	{"duplicate", "Duplicate session", "copy", "Alt+A"}, {"close", "Close tab", "close", "Alt+W"}, {"connect", "Reconnect", "refresh", ""}, {"disconnect", "Disconnect", "stop", ""},
	{"tabs", "Switch tabs", "list", ""}, {"workspaces", "Workspaces", "grid", ""}, {"new-space", "New workspace", "add", "Ctrl+4"},
	{"split-right", "Split right", "split", "Ctrl+1"}, {"split-below", "Split below", "split", "Ctrl+2"}, {"new-tab", "New tab", "add", "Ctrl+3"}, {"sidebar", "Toggle session list", "menu", "Alt+S"},
	{"palette", "Command palette", "search", "Alt+X"}, {"bars", "Choose button bar", "commands", "Alt+B"}, {"edit-bar", "Edit button bar", "edit", ""},
	{"files", "Files and transfers", "folder", "Ctrl+F1"}, {"transfer", "SCP and serial transfers", "upload", ""}, {"tunnels", "Tunnels", "link", ""}, {"snippets", "Snippets", "file", ""}, {"scripts", "Scripts", "shell", ""}, {"record", "Record a macro", "commands", ""},
	{"copy", "Copy selection", "copy", "Ctrl+Shift+C"}, {"paste", "Paste", "paste", "Alt+V"}, {"copy-all", "Copy output", "copy", ""}, {"find", "Find in output", "search", "Alt+E"},
	{"clear", "Clear output", "trash", ""}, {"history", "Command history", "history", "Ctrl+F5"}, {"broadcast", "Broadcast to terminals", "broadcast", "Alt+G"}, {"break", "Send break", "flash", ""},
	{"log", "Session logging", "file", ""}, {"config", "Save configuration", "save", ""}, {"details", "Connection details", "info", ""}, {"rules", "Highlighting rules", "palette", ""},
	{"import", "Import sessions", "download", ""}, {"export", "Export sessions", "upload", ""}, {"automation", "Automation", "flash", ""}, {"servers", "File and syslog servers", "server", ""},
	{"vault", "Password vault", "lock", ""}, {"lock", "Lock vault", "lock", ""}, {"trust", "Known hosts", "shield", ""}, {"jobs", "Transfers and activity", "history", ""},
	{"fill", "Fill the workspace", "fill", "Alt+Z"}, {"settings", "Settings", "settings", "Ctrl+,"}, {"quit", "Quit GigaPuTTY", "close", "Ctrl+Shift+Q"},
}

func (u *UI) shortcuts(g layout.Context) {
	if d := u.top(); d != nil {
		filters := []event.Filter{key.Filter{Name: key.NameEscape}}
		if d.query != nil {
			filters = append(filters, key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow})
		}
		for {
			ev, ok := g.Event(filters...)
			if !ok {
				break
			}
			k, ok := ev.(key.Event)
			if !ok || k.State != key.Press {
				continue
			}
			if k.Name == key.NameEscape {
				u.later(func() {
					if u.top() == d {
						u.cancel()
					}
				})
				return
			}
			delta := 1
			if k.Name == key.NameUpArrow {
				delta = -1
			}
			n := 0
			for _, f := range d.fields {
				if matches(f.label+" "+f.detail, d.query.Text()) {
					n++
				}
			}
			d.cursor = max(0, min(n-1, d.cursor+delta))
			if d.cursor < d.list.Position.First || d.cursor >= d.list.Position.First+max(d.list.Position.Count-1, 1) {
				d.list.ScrollTo(d.cursor)
			}
		}
		return
	}
	type chord struct {
		m key.Modifiers
		n key.Name
	}
	bindings := map[chord]func(){}
	var filters []event.Filter
	bind := func(k chord, fn func()) {
		if k.n == "" {
			return
		}
		filters = append(filters, key.Filter{Required: k.m, Name: k.n})
		bindings[k] = fn
	}
	custom := func(s string, fn func()) {
		if s == "" {
			return
		}
		parts := strings.Split(strings.ToUpper(s), "+")
		var m key.Modifiers
		for _, p := range parts[:len(parts)-1] {
			switch p {
			case "CTRL", "CONTROL":
				m |= key.ModCtrl
			case "ALT":
				m |= key.ModAlt
			case "SHIFT":
				m |= key.ModShift
			case "CMD", "COMMAND":
				m |= key.ModCommand
			default:
				return
			}
		}
		n := key.Name(parts[len(parts)-1])
		if m == 0 && !strings.HasPrefix(string(n), "F") {
			return
		}
		bind(chord{m, n}, fn)
	}
	for _, cmd := range commands {
		s := cmd.chord
		if user, ok := u.state.Settings.Keymap[cmd.id]; ok {
			s = user
		}
		custom(s, func() { u.command(cmd.id) })
	}
	t := u.current()
	if t != nil {
		if bar := u.barFor(t); bar != nil {
			for _, b := range bar.Buttons {
				custom(b.Hotkey, func() { u.press(t, b) })
			}
		}
		for _, k := range []key.Name{"-", "=", "0"} {
			bind(chord{key.ModCtrl, k}, func() {
				switch k {
				case "-":
					t.zoom = max(-6, t.zoom-1)
				case "=":
					t.zoom = min(24, t.zoom+1)
				default:
					t.zoom = 0
				}
			})
		}
		bind(chord{key.ModCommand, "C"}, func() { u.copy(t.selection()) })
		bind(chord{key.ModCtrl | key.ModShift, "V"}, func() { u.paste(t) })
		bind(chord{key.ModCommand, "V"}, func() { u.paste(t) })
	}
	for _, delta := range []int{1, -1} {
		m := key.ModCtrl
		if delta < 0 {
			m |= key.ModShift
		}
		bind(chord{m, key.NameTab}, func() {
			ws := u.spaces[u.space]
			n := len(ws.tabs)
			if n > 0 {
				u.selectTab((ws.current + delta + n) % n)
			}
		})
	}
	for {
		ev, ok := g.Event(filters...)
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			u.later(bindings[chord{e.Modifiers, e.Name}])
		}
	}
}

func (u *UI) showTool(id string) bool {
	return !slices.Contains(u.state.Policy.Off, id) &&
		!(id == "servers" && u.hideServers || id == "automation" && u.hideAutomation)
}

func (u *UI) commands() {
	d := u.menu("Commands")
	d.compact = true
	for _, a := range commands {
		if !u.showTool(a.id) {
			continue
		}
		d.item(a.icon, a.name, a.chord, func() { u.finish(d); u.command(a.id) })
	}
	if t := u.current(); t != nil {
		for _, b := range u.state.Bars {
			d.item("commands", b.Name, first(b.Group, "Button bar"), func() { u.finish(d); t.bar = b.ID; t.page = 0 })
		}
	}
	for i, w := range u.spaces {
		d.item("grid", w.name, "Workspace", func() { u.finish(d); u.switchSpace(i) })
	}
	for _, s := range u.state.Sessions {
		d.item("sessions", s.Name, summary(s), func() { u.finish(d); u.launch(s, u.private) })
	}
	for _, s := range u.state.Snippets {
		d.item("file", s.Name, "Snippet", func() { u.finish(d); u.snippet(s) })
	}
}

func (u *UI) tools() {
	d := u.menu("Tools")
	for _, a := range commands {
		if !u.showTool(a.id) || !slices.Contains([]string{"files", "tunnels", "scripts", "snippets", "rules", "config", "history", "bars", "record", "automation", "servers", "jobs", "trust", "vault", "import", "export", "workspaces", "settings", "quit"}, a.id) {
			continue
		}
		d.item(a.icon, a.name, "", func() { u.finish(d); u.command(a.id) })
	}
}

func (u *UI) command(id string) {
	if !u.showTool(id) {
		u.toast("Tool hidden by layout or policy")
		return
	}
	t := u.current()
	switch id {
	case "palette":
		u.commands()
	case "open", "new-tab":
		u.quickConnect()
	case "local-shell":
		u.defaultShell()
	case "serial":
		u.serial()
	case "new-session":
		u.session(model.Session{Protocol: "ssh"})
	case "tabs":
		u.tabMenu()
	case "workspaces":
		u.workspaces()
	case "new-space":
		u.addSpace()
	case "fill":
		u.fill()
	case "split-right":
		u.split("row")
	case "split-below":
		u.split("col")
	case "sidebar":
		u.toggleSide()
	case "jobs":
		u.activity()
	case "scripts":
		u.scripts()
	case "snippets":
		u.snippets()
	case "rules":
		u.highlights()
	case "vault":
		u.vaultDialog()
	case "lock":
		u.problem(u.a.VaultLock())
	case "trust":
		u.trust()
	case "settings":
		u.settings()
	case "automation":
		u.automation()
	case "servers":
		u.servers()
	case "import":
		u.importDialog()
	case "export":
		u.exportSessions()
	case "quit":
		u.AskQuit()
	default:
		if t == nil {
			u.toast("Open a session first")
			return
		}
		tab, gen := t.info.ID, t.info.Generation
		switch id {
		case "duplicate":
			u.launch(t.info.Session, t.info.Private)
		case "close":
			u.closeTab(t)
		case "connect":
			t.start()
		case "disconnect":
			go u.a.Disconnect(tab)
		case "files", "transfer":
			if t.info.State != "open" {
				u.toast("Connect before transferring files")
			} else if model.FilesOnly(t.info.Session.Protocol) {
				u.files(t, "")
			} else {
				u.transfer(t, nil)
			}
		case "tunnels":
			u.tunnels(t)
		case "copy":
			u.copy(t.selection())
		case "copy-all":
			u.copy(t.all())
		case "paste":
			u.paste(t)
		case "break":
			u.task(func() error { return u.a.SendBreakAt(tab, gen) })
		case "details":
			u.info(t.title(), summary(t.info.Session)+"\n"+t.info.Endpoint+"\n"+firstIf(t.info.Session.Production, "PRODUCTION", "")+"\n"+t.info.Status+"\n"+t.info.Error+"\n"+pretty(t.info.Info))
		case "config":
			u.capture(t)
		case "log":
			u.logDialog(t)
		case "history":
			u.history(t)
		case "bars":
			u.bars(t)
		case "edit-bar":
			u.editBar(t)
		case "find":
			d := u.show("Find in output")
			s := d.edit("Search", t.search, "Text to find")
			d.ok("Find previous", func() error {
				if s.value() != "" {
					t.find(s.value())
				}
				return nil
			})
		case "clear":
			u.problem(u.a.ClearOutput(tab))
			t.vt.WriteString("\x1b[2J\x1b[H")
			t.vt.ClearScrollback()
			t.selected = false
			t.scheme = nil
		case "broadcast":
			u.broadcast(t)
		case "record":
			body, err := u.a.Record(tab, !t.info.Recording)
			if err != nil {
				u.problem(err)
			} else if body != "" {
				u.snippet(model.Snippet{Name: "Recorded command", Body: body})
			}
		default:
			u.toast("Unknown command · " + id)
		}
	}
}

func (u *UI) terminalMenu(t *tab) {
	d := u.menu(t.title())
	for _, a := range commands {
		if !slices.Contains([]string{"connect", "disconnect", "duplicate", "close", "paste", "copy", "find", "copy-all", "clear", "log", "record", "history", "broadcast", "config", "break", "files", "transfer", "tunnels", "details", "split-right", "split-below", "bars", "edit-bar"}, a.id) {
			continue
		}
		d.item(a.icon, a.name, a.chord, func() { u.finish(d); u.command(a.id) })
	}
	d.item("edit", "Session settings", "", func() { u.finish(d); u.session(t.info.Session) })
}

func (u *UI) uncast(t *tab) {
	if _, ok := u.cast[t.info.ID]; ok {
		u.cast = nil
		u.toast("Broadcast stopped · a target changed")
	}
}

func (u *UI) targets(t *tab, all bool) []*tab {
	if t == nil || !t.online() && !all {
		return nil
	}
	_, cast := u.cast[t.info.ID]
	if !all && !cast {
		return []*tab{t}
	}
	var tabs []*tab
	for _, w := range u.spaces {
		for _, v := range w.tabs {
			if v.online() && (all || u.cast[v.info.ID] == v.info.Generation) {
				tabs = append(tabs, v)
			}
		}
	}
	return tabs
}

func targets(tabs []*tab) ([]app.MacroTarget, string, bool) {
	var ids []app.MacroTarget
	var names []string
	production := false
	for _, t := range tabs {
		ids = append(ids, app.MacroTarget{Tab: t.info.ID, Generation: t.info.Generation, Operation: store.NewID()})
		name := t.title() + "  ·  " + first(t.info.Endpoint, summary(t.info.Session))
		if t.info.Session.Production {
			name += "  ·  PRODUCTION"
			production = true
		}
		names = append(names, name)
	}
	return ids, strings.Join(names, ", "), production
}

func (u *UI) unchanged(ids []app.MacroTarget) bool {
	for _, id := range ids {
		t := u.tabs[id.Tab]
		if t == nil || !t.online() || t.info.Generation != id.Generation {
			u.toast("Target changed · operation canceled")
			return false
		}
	}
	return true
}

func (u *UI) broadcast(t *tab) {
	if len(u.cast) > 0 {
		u.cast = nil
		return
	}
	var list []*tab
	for _, v := range u.spaces[u.space].tabs {
		if v.online() {
			list = append(list, v)
		}
	}
	if len(list) < 2 || !t.online() {
		u.toast("Connect at least two terminals in this workspace")
		return
	}
	ids, _, _ := targets(list)
	d := u.show("Broadcast keyboard input?")
	d.note("Everything you type, including passwords, will go to the selected sessions. Press Esc to stop.")
	var enabled []*field
	for _, v := range list {
		name := v.title() + "  ·  " + first(v.info.Endpoint, summary(v.info.Session))
		if v.info.Session.Production {
			name = "PRODUCTION  ·  " + name
		}
		enabled = append(enabled, d.toggle(name, !v.info.Session.Production))
	}
	d.ok("Broadcast", func() error {
		var selected []app.MacroTarget
		for i, f := range enabled {
			if f.check {
				selected = append(selected, ids[i])
			}
		}
		if len(selected) < 2 {
			return errors.New("Select at least two sessions")
		}
		if !u.unchanged(selected) {
			return errors.New("Reopen the list to review the current connections")
		}
		u.cast = map[string]int{}
		for _, id := range selected {
			u.cast[id.Tab] = id.Generation
		}
		w := u.spaces[u.space]
		if w.split == "" {
			w.split = "row"
		}
		if _, on := u.cast[t.info.ID]; !on {
			u.selectTab(slices.Index(w.tabs, u.tabs[selected[0].Tab]))
		}
		return nil
	})
}

func (u *UI) paste(t *tab) {
	ids, _, _ := targets(u.targets(t, false))
	if len(ids) == 0 {
		return
	}
	u.read(func(s string) {
		if u.current() == t && u.top() == nil && u.unchanged(ids) {
			u.pasteText(t, s)
		}
	})
}

func (u *UI) pasteText(t *tab, s string) {
	if s == "" {
		return
	}
	tabs := u.targets(t, false)
	ids, names, prod := targets(tabs)
	if len(ids) == 0 {
		return
	}
	send := func(value, pace string) {
		if !u.unchanged(ids) {
			return
		}
		for _, dest := range ids {
			bracketed := u.tabs[dest.Tab].bracket
			u.task(func() error { return u.a.PasteAt(dest.Tab, dest.Generation, value, bracketed, pace, dest.Operation) })
		}
	}
	guard := u.state.Settings.PasteGuard
	if len(ids) > 1 || guard == "always" || prod || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		d := u.show("Review paste")
		d.wide = true
		d.note(names)
		f := d.area("Text", s, false)
		pace := u.choice(d, "Pacing", "", "strict", "echo", "fixed", "fast")
		d.ok("Send", func() error { send(f.value(), pace.value()); return nil })
	} else {
		send(s, "")
	}
}

func (u *UI) press(t *tab, b model.Button) {
	switch b.Action {
	case "command":
		u.command(b.Value)
		return
	case "session":
		if s := u.sessionByID(b.Value); s != nil {
			u.launch(*s, false)
		}
		return
	case "request":
		tab := t.info.ID
		u.task(func() error {
			a, err := u.a.SendRequest(b.Value, tab)
			if err == nil {
				u.post(func() { u.info(b.Label, pretty(a)) })
			}
			return err
		})
		return
	}
	single := b.Action == "insert" || b.Target == "single" || b.Action == "script"
	if _, cast := u.cast[t.info.ID]; single && cast {
		u.toast("Stop broadcasting before using this button")
		return
	}
	if b.Action == "insert" && !b.ValidInsert() {
		u.toast("Insert requires one line of visible text")
		return
	}
	ids, names, prod := targets(u.targets(t, b.Target == "all"))
	if len(ids) == 0 {
		u.toast("Connect first")
		return
	}
	run := func() {
		if !u.unchanged(ids) {
			return
		}
		if single && (u.current() != t || len(ids) != 1 || len(u.cast) > 0) {
			u.toast("Destination changed")
			return
		}
		sel := t.selection()
		switch b.Action {
		case "insert":
			t.typed()
			t.vt.SendText(b.Value)
		case "script":
			u.task(func() error { return u.a.RunScriptAt(ids[0].Tab, ids[0].Generation, b.Value, nil) })
		case "send", "":
			u.task(func() error { return u.a.RunMacroAt(ids, b.Label, b.Value, sel) })
		default:
			u.toast("Unknown button action")
		}
		u.refocus()
	}
	if b.Confirm || b.Ask == "always" || len(ids) > 1 && (prod || b.Ask != "never") || prod && b.Ask != "many" && b.Ask != "never" {
		u.confirm(b.Label, names+"\n\n"+b.Value, firstIf(b.Action == "insert", "Insert", "Run"), run)
	} else {
		run()
	}
}

func (u *UI) barFor(t *tab) *model.ButtonBar {
	auto := t.info.Bar
	kind := t.info.Detected
	if kind == "" {
		if refs := t.refs(); len(refs) > 0 {
			kind = refs[0].ID
		}
	}
	if auto == "" {
		for _, id := range []string{"juniper", "windows", "linux", "cisco-asa", "cisco", "arista", "paloalto", "fortinet", "checkpoint", "f5", "nokia", "mikrotik", "ruckus"} {
			if strings.Contains(kind, id) {
				auto = id
				if id == "cisco" {
					auto = "cisco-ios"
				}
				break
			}
		}
	}
	for _, id := range []string{t.bar, t.info.Session.ButtonBar, auto, "general"} {
		if id != "" {
			for i := range u.state.Bars {
				if u.state.Bars[i].ID == id {
					return &u.state.Bars[i]
				}
			}
		}
	}
	return nil
}

func (u *UI) bars(t *tab) {
	d := u.menu("Button bars")
	if saved := u.sessionByID(t.info.Session.ID); saved != nil && saved.ID != "" && t.bar != "" {
		draft := clone(*saved)
		draft.ButtonBar = t.bar
		d.item("pin", "Pin to saved session", draft.Name, func() {
			u.finish(d)
			u.task(func() error { _, err := u.a.SaveSession(draft, app.Passwords{}); return err })
		})
	}
	d.item("refresh", "Fits the device", "Follow the session and detected device", func() { t.bar = ""; t.page = 0; u.finish(d) })
	for _, b := range u.state.Bars {
		d.item("commands", b.Name, first(b.Group, "Custom"), func() { t.bar = b.ID; t.page = 0; u.finish(d) })
	}
	d.item("add", "New button bar", "", func() { u.finish(d); u.customBar(t, model.ButtonBar{}) })
	d.item("edit", "Edit or copy current bar", "", func() { u.finish(d); u.editBar(t) })
}
