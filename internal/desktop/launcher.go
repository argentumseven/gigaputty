package desktop

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// launcher opens something: an address, a saved session, a serial port or a
// shell. It stands in an empty tile and in the quick connect window.
type launcher struct {
	k              *keep
	text, protocol string
	typed          string
	at             int
	private        bool
	maintenance    bool
	port           string
	baud           int
	ports          []transport.SerialPort
	known          bool // ports were looked for
	trouble        string
	asked          time.Time
}

func newLauncher() *launcher {
	l := &launcher{k: newKeep(), protocol: "ssh", at: -1, baud: 9600}
	l.k.eds[&l.text] = &bound{ed: newEditor("", false)}
	return l
}

func (l *launcher) field() event.Tag { return l.k.eds[&l.text].ed }

// launcher fills an empty tile, or a workspace without any.
func (c canvas) launcher(l *launcher, t *tab, side string) {
	w := min(c.width()-36, 560)
	if w < 90 {
		return
	}
	where := func() string {
		if t != nil {
			c.selectTab(t)
		}
		return side
	}
	h := c.height()
	tall := l.k.scroll("launch")
	pad := 18
	if len(tall.heights) > 0 && tall.heights[0]+20 < h {
		pad = max(18, (h-tall.heights[0])*2/5)
	}
	x := (c.width() - w) / 2
	l.k.begin()
	c.list(tall, 1, min(pad, h), c.width()-3, h-min(pad, h), 1, func(c canvas, _ int) int {
		c.reach = true
		f := c.form(l.k, x-1, 0, w)
		f.launch(l, where)
		return f.y + 12
	})
}

// addressIn reads what was typed as an address.
func (u *UI) addressIn(l *launcher) *model.Session {
	text := strings.TrimSpace(l.text)
	if text == "" || slices.ContainsFunc(strings.Fields(strings.ToLower(text)), levelWord.MatchString) {
		return nil
	}
	s, err := address(l.protocol, text)
	if err != nil {
		return nil
	}
	return &s
}

// typedTarget is where a typed address leads, without the command before it.
func typedTarget(text string, s model.Session) string {
	if _, ok := typedCommand(text); ok {
		return target(s)
	}
	return strings.TrimSpace(text)
}

type launchHit struct {
	s    model.Session
	addr bool
}

// launchRows puts the saved session of an address first, and then the address
// itself if it is one or if the user chose a file protocol. Other sessions that
// match a part of it are still selectable below.
func (u *UI) launchRows(l *launcher, words []string, recent []model.Session) []launchHit {
	var rows []launchHit
	if l.protocol != "serial" {
		if len(words) > 0 {
			for i := range u.state.Sessions {
				if fits(&u.state.Sessions[i], words) {
					rows = append(rows, launchHit{s: u.state.Sessions[i]})
				}
			}
			for i := range recent {
				if recent[i].ID == "" && fits(&recent[i], words) {
					rows = append(rows, launchHit{s: recent[i]})
				}
			}
		} else {
			seen := map[string]bool{}
			for _, s := range recent {
				seen[s.ID] = true
				rows = append(rows, launchHit{s: s})
			}
			for _, s := range u.state.Sessions {
				if len(rows) >= 8 {
					break
				}
				if !seen[s.ID] {
					rows = append(rows, launchHit{s: s})
				}
			}
		}
		slices.SortStableFunc(rows, func(a, b launchHit) int {
			return firstInt(calls(a.s, l.text), 0, 1) - firstInt(calls(b.s, l.text), 0, 1)
		})
		rows = rows[:min(8, len(rows))]
		if a := u.addressIn(l); a != nil {
			same := u.savedAs(*a)
			rows = slices.DeleteFunc(rows, func(r launchHit) bool {
				return slices.ContainsFunc(same, func(s model.Session) bool { return s.ID == r.s.ID })
			})
			if len(rows) == 0 || looksLikeAddress(l.text) || model.FilesOnly(l.protocol) {
				rows = append([]launchHit{{*a, true}}, rows...)
			} else {
				rows = append(rows, launchHit{*a, true})
			}
			for i, s := range same {
				rows = slices.Insert(rows, i, launchHit{s: s})
			}
		}
	}
	return rows
}

func (f *form) launch(l *launcher, where func() string) {
	u := f.UI
	open := func(s model.Session) {
		side := where()
		l.text = ""
		if l.maintenance {
			l.maintenance = false
			info, err := app.MaintenanceSSH(u.a, s)
			if err != nil {
				u.problem(err)
				return
			}
			u.addAt(info, side)
			return
		}
		u.launchAt(s, l.private, side)
	}
	serial := l.protocol == "serial"
	words := strings.Fields(strings.ToLower(l.text))
	if l.typed != l.text {
		l.typed, l.at = l.text, -1
	}
	recent := u.recents()
	rows := u.launchRows(l, words, recent)
	at := l.at
	if len(words) > 0 {
		at = max(0, at)
	}
	at = min(at, len(rows)-1)
	present := slices.ContainsFunc(l.ports, func(p transport.SerialPort) bool { return p.Name == l.port })
	run := func() {
		switch {
		case serial && present:
			open(model.Session{Name: l.port, Protocol: "serial", Serial: model.SerialOptions{Device: l.port, Baud: l.baud}})
		case !serial && l.typed != l.text:
			// Enter and the last edits may arrive together. The displayed
			// selection then still belongs to the previous address.
			words := strings.Fields(strings.ToLower(l.text))
			if len(words) > 0 {
				if current := u.launchRows(l, words, recent); len(current) > 0 {
					open(current[0].s)
				}
			}
		case !serial && at >= 0:
			open(rows[at].s)
		}
	}

	y := f.next(33)
	const pw, bw = 138, 88
	f.dropdown("protocol", f.x, y+1, pw, l.protocol, slices.DeleteFunc(u.protocolsFor(l.protocol), func(o option) bool { return o.value == "local" }), func(v string) {
		l.protocol, l.at, l.maintenance = v, -1, false
		u.focus = l.field()
	})
	mx, my, mid := f.x+pw+8, y+1, f.w-pw-bw-16
	if mid < 190 { // the address gets a line of its own
		mx, my, mid = f.x, f.next(33)+1, f.w
	}
	if serial {
		f.serialPorts(l)
		opts := []option{{value: "", name: firstIf(len(l.ports) == 0, "No port found", "Choose port")}}
		for _, p := range l.ports {
			opts = append(opts, option{value: p.Name, name: strings.Join(slices.DeleteFunc([]string{p.Name, p.Product, p.SerialNumber}, func(s string) bool { return s == "" }), " · ")})
		}
		f.dropdown("port", mx, my, mid-104, l.port, opts, func(v string) { l.port = v })
		f.dropdown("speed", mx+mid-96, my, 96, digits(l.baud), speeds(l.baud), func(v string) { l.baud, _ = strconv.Atoi(v) })
	} else {
		b := f.bind(&l.text, false, opt{})
		for {
			e, ok := f.gtx.Event(key.Filter{Focus: b.ed, Name: key.NameUpArrow}, key.Filter{Focus: b.ed, Name: key.NameDownArrow})
			if !ok {
				break
			}
			if k, ok := e.(key.Event); ok && k.State == key.Press && len(rows) > 0 {
				f.typing()
				if k.Name == key.NameDownArrow {
					at = (at + 1) % len(rows)
				} else {
					at = (max(at, 0) - 1 + len(rows)) % len(rows)
				}
				l.at = at
			}
		}
		hint := "host:port"
		if p := model.DefaultPort(l.protocol); p > 0 {
			hint = "user@host or host:" + digits(p)
		}
		f.field(b.ed, mx, my, mid, 31, opt{hint: hint, mono: true, submit: run})
		f.sync(b, &l.text)
	}
	can := serial && present || !serial && at >= 0
	f.press(btn{name: "Connect", pri: true, off: !can, fn: run}, f.x+f.w-bw, y+1, bw, 31)
	switch {
	case serial && l.trouble != "":
		f.warns(l.trouble)
	case serial && l.port != "" && l.known && !present:
		f.warns(l.port + " is gone. Plug it in again, or choose another port.")
	case serial && l.known && len(l.ports) == 0:
		f.note("No serial port found. It appears here once the adapter is plugged in.")
	}
	if len(rows) > 0 {
		f.space(2)
		if len(words) == 0 {
			f.caption(firstIf(len(recent) == 0, "Saved sessions", firstIf(len(recent) >= len(rows), "Recent", "Recent and saved")))
		}
		f.gap = 0
		f.space(firstInt(len(words) == 0, 8, 12))
		// Name, folder and address stand below each other.
		type line struct{ name, folder, address string }
		lines := make([]line, len(rows))
		room, nameW, folderW, addressW := f.w-24, 0, 0, 0
		for i, r := range rows {
			if r.addr {
				continue
			}
			x := line{first(r.s.Name, r.s.Host), r.s.Folder, summary(r.s)}
			if r.s.ID == "" {
				x = line{called(r.s), "", "not saved"}
			}
			lines[i] = x
			nameW = max(nameW, f.textW(x.name)+3)
			w, _ := f.measure(x.folder, 12, false, 0)
			folderW = max(folderW, min(w+3, 140))
			w, _ = f.measure(x.address, 12, false, 0)
			addressW = max(addressW, w+3)
			if r.s.Criticality > 0 {
				room = min(room, f.w-24-52)
			}
		}
		const gap = 18
		if folderW > 0 && min(nameW, room/3)+folderW+min(addressW, 90)+2*gap > room {
			folderW = 0
		}
		nameW = min(nameW, max(room/3, room-addressW-gap-firstInt(folderW > 0, folderW+gap, 0)))
		at1 := nameW + gap
		at2 := at1 + firstInt(folderW > 0, folderW+gap, 0)
		if room-at2 < min(addressW, 70) { // the place says little when it is cut
			nameW, folderW, at2 = room, 0, room
		}
		for i, r := range rows {
			y := f.next(30)
			id := f.id("row")
			x := lines[i]
			tip := ""
			if f.textW(x.name) > nameW {
				tip = x.name
			}
			if f.hit(id, f.x-6, y, f.w+12, 30, tip, func() { open(r.s) }) && i != at {
				f.canvas.box(f.x-6, y, f.w+12, 30, min(f.radius, 6), f.hover)
			}
			if i == at {
				f.canvas.box(f.x-6, y, f.w+12, 30, min(f.radius, 6), f.active)
			}
			if r.addr {
				f.icon("plus", f.x+2, y+9, 12, f.fg)
				f.canvas.text(f.x+24, y, f.w-24, 30, f.fg, "Connect to "+typedTarget(l.text, r.s)+" with "+protocolName(r.s.Protocol))
				continue
			}
			f.led(f.x+8, y+15, u.openTab(r.s))
			if r.s.Criticality > 0 {
				f.level(f.x+f.w, y, 30, r.s.Criticality)
			}
			f.canvas.text(f.x+24, y, nameW, 30, f.fg, x.name)
			f.small(f.x+24+at1, y, folderW, 30, f.sub, x.folder)
			f.small(f.x+24+at2, y, room-at2, 30, f.sub, x.address)
		}
		f.gap = 14
	} else if !serial && len(words) > 0 {
		why := "No session fits, and this is no address."
		if _, err := address(l.protocol, l.text); err != nil {
			why += " " + err.Error() + "."
		}
		f.note(why)
	}
	f.space(2)
	if u.security.Strict() && l.protocol == model.ProtoSSH && !slices.Contains(app.MachineRestrictions(u.a), "oldEncryption") {
		f.toggle("Request a one-time SSH maintenance exception", &l.maintenance)
		if l.maintenance {
			f.warns("For upgrading or retiring an old device with a trusted host key. Modern SSH is tried first. Review the specific exceptions before signing in. This private terminal cannot reuse an exception on reconnect.")
		}
	}
	if !l.maintenance {
		f.toggle("Private session: no history, no logs, not restored", &l.private)
	}
	if len(u.state.Shells) > 0 {
		f.space(4)
		f.caption("On this computer")
		var list []btn
		for _, s := range u.state.Shells {
			list = append(list, btn{name: s.Name, icon: "script", fn: func() {
				side := where()
				u.startShell(s.Name, side, l.private)
			}})
		}
		list = append(list, btn{name: "Run as administrator…", icon: "shield", tip: transport.AdminAction, fn: func() { u.adminShell(where()) }})
		f.buttons(list...)
	}
	list := []btn{{name: "New session…", icon: "plus", fn: func() { where(); u.command("new-session") }}}
	if len(u.state.Sessions) == 0 {
		list = append(list, btn{name: "Import sessions…", icon: "folder", fn: func() { u.command("import") }})
	}
	f.buttons(list...)
}

func speeds(now int) []option {
	list := numbers(float64(now), 1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600)
	for i := range list {
		list[i].name = list[i].value
	}
	return list
}

// openTab is an open connection of a session, if there is one.
func (u *UI) openTab(s model.Session) *tab {
	for _, t := range u.tabs {
		o := t.info.Session
		if t.info.State == "open" && o.ID == s.ID && (s.ID != "" || addressOf(o) == addressOf(s)) {
			return t
		}
	}
	return nil
}

// serialPorts looks for ports while the choice is on screen. A port that is
// gone is never replaced by another one that happens to be there.
func (c canvas) serialPorts(l *launcher) {
	next := l.asked.Add(2500 * time.Millisecond)
	if c.gtx.Now.Before(next) {
		c.wakeAt(next)
		return
	}
	l.asked = c.gtx.Now
	u := c.UI
	go func() {
		list, err := u.a.SerialPorts()
		u.post(func() {
			l.known, l.ports, l.trouble = true, list, ""
			if err != nil {
				l.trouble = sentence(err.Error())
			}
			if l.port == "" && len(list) == 1 {
				l.port = list[0].Name
			}
		})
	}()
	c.wakeAt(l.asked.Add(2500 * time.Millisecond))
}

func (u *UI) quickConnect() {
	d := u.show("Quick connect")
	d.width = 580
	l := newLauncher()
	d.k = l.k
	d.k.auto = l.field()
	place := "room"
	where := func() string {
		u.finish(d)
		switch place {
		case "space":
			u.addSpace()
		case "room":
		default:
			return place
		}
		return ""
	}
	d.body = func(f *form) {
		f.launch(l, where)
		if u.ws().root != nil {
			y := f.next(31)
			f.canvas.text(f.x, y, 60, 31, f.sub, "Opens")
			f.dropdown("opens", f.x+58, y, 210, place, options("room", "Where there is room", sideCenter, "In the focused tile, as a tab", sideRight, "To the right", sideDown, "Below", "space", "In a new workspace"), func(v string) { place = v })
		}
	}
	d.no = "Cancel"
	u.focus = l.field()
}

// ---- the command palette

type found struct {
	icon, name, note, keys string
	session                string // its ID
	run                    func()
	points                 int
	words                  string // others that it can be found with, in small letters
	sends                  bool   // something to a device
}

// fillers may be in a question without being in the answer.
var fillers = strings.Fields("a an and change do for from how i in is my of on or the to with")

// rate tells how well something fits a query, -1 when it does not. What sends
// something to a device has to have every word as it was typed: with Enter the
// first one is run.
func (r *found) rate(query string) int {
	name, note := strings.ToLower(r.name), strings.ToLower(r.note)
	// rate one word, and tell whether the name has it
	one := func(w string) (int, bool) {
		if i, start := wordIn(name, w); i >= 0 {
			return firstInt(start, 300, 200) - min(i, 40), true
		}
		if bare := lettersOf(w); bare != "" && strings.Contains(lettersOf(name), bare) { // sw01 is sw-01
			return 150, true
		}
		if _, start := wordIn(r.words, w); start {
			return 100, false
		}
		if i, start := wordIn(note, w); i >= 0 {
			return firstInt(start, 40, 20), false
		}
		return -1, false
	}
	total, named := 0, true
	words := strings.Fields(strings.ToLower(query))
	for _, w := range words {
		points, in := one(w)
		if points < 0 && !r.sends && len(words) > 1 && slices.Contains(fillers, w) {
			continue
		}
		if points < 0 && !r.sends && len(w) > 3 && strings.HasSuffix(w, "s") { // vaults is vault
			points, in = one(strings.TrimSuffix(w, "s"))
		}
		if points < 0 {
			return -1
		}
		total += points
		named = named && in
	}
	if r.sends && !named {
		return 0
	}
	if name == strings.Join(words, " ") {
		total += 100 // sw1 comes before sw10
	}
	return total
}

// wordIn finds w in t, where a word begins with it if there is such a place:
// ftp in "sftp ftp" is the second word.
func wordIn(t, w string) (at int, start bool) {
	at = -1
	for from := 0; from <= len(t)-len(w); {
		i := strings.Index(t[from:], w)
		if i < 0 {
			break
		}
		if i += from; i == 0 || !isWord(t[i-1]) {
			return i, true
		}
		if at < 0 {
			at = i
		}
		from = i + 1
	}
	return at, false
}

func lettersOf(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x80 && (!isWord(byte(r)) || r == '_') {
			return -1
		}
		return r
	}, s)
}

func isWord(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_' || b >= 0x80
}

func (u *UI) foundSession(s model.Session) found {
	return found{icon: "folder", name: first(s.Name, s.Host), note: strings.TrimSpace(s.Folder + "  " + summary(s)), session: s.ID, run: func() { u.launch(s, false) }}
}

func (u *UI) everything(scripts []found) []found {
	var out []found
	t := u.current()
	for _, s := range u.state.Sessions {
		out = append(out, u.foundSession(s))
	}
	for i := range commands {
		if c := &commands[i]; c.id != "palette" && u.usable(c) {
			out = append(out, found{icon: "chevr", name: c.name, note: c.group, words: otherWords[c.id], keys: u.keysFor(c.id), run: func() { u.command(c.id) }})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(settingsWords)) {
		out = append(out, found{icon: "gear", name: name, note: "Settings", words: settingsWords[name], run: func() { u.settings(name) }})
	}
	if t != nil {
		if bar := u.barFor(t); bar != nil {
			for _, b := range bar.Buttons {
				out = append(out, found{icon: firstIf(b.Action == "insert", "edit", "script"), name: b.Label, note: first(u.buttonTip(b), "Button"), keys: b.Hotkey, sends: true, run: func() { u.press(b) }})
			}
		}
		for _, s := range u.state.Snippets {
			out = append(out, found{icon: "note", name: s.Name, note: "Snippet", sends: true, run: func() { u.press(model.Button{Label: s.Name, Action: "send", Value: s.Body}) }})
		}
		out = append(out, scripts...)
	}
	for _, s := range u.state.Shells {
		out = append(out, found{icon: "script", name: s.Name, note: "Local shell", run: func() { u.startShell(s.Name, "", false) }})
	}
	if t != nil {
		for _, b := range u.state.Bars {
			out = append(out, found{icon: "menu", name: "Show " + b.Name + " buttons", note: strings.TrimSuffix("Button bar · "+b.Group, " · "), run: func() {
				t.bar = b.ID
				if u.hideBar {
					u.toggleBar()
				}
			}})
		}
	}
	for i, w := range u.spaces {
		out = append(out, found{icon: "split", name: w.name, note: "Workspace", run: func() { u.showSpace(i) }})
	}
	return out
}

func (u *UI) palette1() {
	d := u.show("Command palette")
	var query, last string
	var cursor int
	b := &bound{ed: newEditor("", false)}
	d.k.eds[&query] = b
	d.k.auto = b.ed
	u.focus = b.ed
	var scripts []found
	if t := u.current(); t != nil && !u.isOff("scripts") {
		go func() {
			list, err := u.a.Scripts()
			if err != nil {
				return
			}
			u.post(func() {
				for _, s := range list.Files {
					scripts = append(scripts, found{icon: "script", name: s.Name, note: first(s.About, "Script, "+s.Language), sends: true, run: func() {
						u.task(func() error { return u.a.RunScriptAt(t.info.ID, t.info.Generation, s.Path, nil) })
					}})
				}
				last = "\x00"
			})
		}()
	}
	var all, rows []found
	var idle string // a command that fits, but cannot be used now
	look := func() {
		all = u.everything(scripts)
		rows = rows[:0]
		q := strings.TrimSpace(query)
		for _, r := range all {
			r.points = r.rate(q)
			if r.points >= 0 {
				rows = append(rows, r)
			}
		}
		if q != "" {
			slices.SortStableFunc(rows, func(a, b found) int { return b.points - a.points })
		}
		idle = ""
		if len(rows) == 0 {
			best := 0
			for i := range commands {
				c := &commands[i]
				if r := (&found{name: c.name, note: c.group, words: otherWords[c.id]}); r.rate(q) > best && !u.usable(c) {
					best, idle = r.rate(q), c.name
				}
			}
		}
		rows = rows[:min(60, len(rows))]
		_, command := typedCommand(q)
		if a, err := address("ssh", q); err == nil && (looksLikeAddress(q) || command && len(rows) == 0) {
			var top []found
			for _, s := range u.savedAs(a) {
				top = append(top, u.foundSession(s))
				rows = slices.DeleteFunc(rows, func(r found) bool { return r.session == s.ID })
			}
			rows = append(append(top, found{icon: "plus", name: "Connect to " + typedTarget(q, a) + firstIf(command, " with "+protocolName(a.Protocol), ""), run: func() { u.launch(a, false) }}), rows...)
		}
		cursor = 0
		list := d.k.scroll("rows")
		list.top()
		list.heights = make([]int, len(rows))
		for i := range list.heights {
			list.heights[i] = 32
		}
	}
	look()
	run := func(i int) {
		if i < 0 || i >= len(rows) {
			return
		}
		fn := rows[i].run
		u.finish(d)
		u.later(fn)
	}
	d.paint = func(c canvas) {
		if query != last {
			last = query
			look()
		}
		for {
			e, ok := c.gtx.Event(key.Filter{Focus: b.ed, Name: key.NameUpArrow}, key.Filter{Focus: b.ed, Name: key.NameDownArrow}, key.Filter{Focus: b.ed, Name: key.NamePageDown}, key.Filter{Focus: b.ed, Name: key.NamePageUp})
			if !ok {
				break
			}
			if k, ok := e.(key.Event); ok && k.State == key.Press && len(rows) > 0 {
				c.typing()
				switch k.Name {
				case key.NameDownArrow:
					cursor = (cursor + 1) % len(rows)
				case key.NameUpArrow:
					cursor = (cursor - 1 + len(rows)) % len(rows)
				case key.NamePageDown:
					cursor = min(cursor+10, len(rows)-1)
				case key.NamePageUp:
					cursor = max(cursor-10, 0)
				}
				d.k.scroll("rows").scrollTo(cursor)
			}
		}
		w := min(660, c.width()-32)
		y := min(77, c.height()/10)
		h := min(59+max(1, len(rows))*32, c.height()*7/10)
		x := (c.width() - w) / 2
		for i := range 10 {
			c.box(x-i*2, y+8-i, w+i*4, h+i*3, c.radius+i*2, ink{A: 18})
		}
		c.outline(x-1, y-1, w+2, h+2, min(c.radius, 9)+1, c.panel, c.edgeLine())
		c.icon("search", x+15, y+15, 16, c.sub)
		c.area(x+42, y+1, w-56, 45, func(c canvas) {
			for {
				e, ok := b.ed.Update(c.gtx)
				if !ok {
					break
				}
				if _, ok := e.(widget.SubmitEvent); ok {
					c.later(func() {
						if query != last {
							last = query
							look()
						}
						run(cursor)
					})
				}
			}
			if query = b.ed.Text(); query != last {
				last = query
				look()
				c.gtx.Execute(op.InvalidateCmd{}) // the height follows from it
			}
			ed := material.Editor(c.theme, b.ed, "Connect, run or find")
			ed.TextSize, ed.Color, ed.HintColor, ed.SelectionColor = 16, c.fg, blend(c.panel, c.sub, .8), c.active
			ed.Font.Typeface, ed.Font.Weight = c.uiFont, 500-400
			layout.Center.Layout(c.gtx, func(g layout.Context) layout.Dimensions {
				g.Constraints.Min.X = g.Constraints.Max.X
				return ed.Layout(g)
			})
		})
		c.box(x, y+46, w, 1, 0, c.border)
		if len(rows) == 0 {
			c.text(x+17, y+53, w-34, 32, c.sub, firstIf(idle != "", "“"+strings.TrimSuffix(idle, "…")+"” cannot be used right now.", "Nothing found."))
			return
		}
		c.choices(d.k.scroll("rows"), x+6, y+53, w-12, h-59, &cursor, func(c canvas, i int) {
			r, w := rows[i], w-12
			c.hit("palette"+digits(i), 0, 0, w, 32, "", func() { run(i) })
			if i == cursor {
				c.box(0, 0, w, 32, min(c.radius, 6), c.active)
			}
			c.icon(r.icon, 10, 9, 13, c.sub)
			right := w - 10
			if r.keys != "" {
				kw, _ := c.measure(r.keys, 12, false, 0)
				c.small(right-kw, 0, kw+3, 32, c.sub, r.keys)
				right -= kw + 14
			}
			nw := min(c.textW(r.name)+3, right-33)
			c.text(33, 0, nw, 32, c.fg, r.name)
			c.text(33+nw+10, 0, right-43-nw, 32, c.sub, r.note)
		})
	}
}
