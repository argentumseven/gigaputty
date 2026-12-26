package desktop

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/importer"
	"github.com/argentumseven/gigaputty/internal/model"
)

type importSource struct{ id, name, text, pick string }

var importSources = []importSource{
	{"putty", "PuTTY", "Sessions, host keys and colors that PuTTY stored on this computer.", ""},
	{"reg", "PuTTY, exported", "A .reg file from another computer.", "file"},
	{"ini", "Folder of .ini files", "A settings folder with one .ini file per session. Takes sessions, jump hosts, tunnels, buttons, colors, highlighting sets and host keys.", "dir"},
	{"xml", "XML settings export", "An .xml file with the settings of another terminal program.", "file"},
	{"openssh", "OpenSSH", "The hosts in ~/.ssh/config.", ""},
	{"csv", "Table", "A .csv file with the columns name, host, port, username, folder and protocol.", "file"},
}

// importLogin answers the prompts of a device that has no login of its own, as
// Telnet and serial lines.
var importLogin = []model.LoginStep{
	{Expect: `(?i)(user ?name|login|user): *$`, Send: `{{username}}\r`, TimeoutSec: 15, Optional: true},
	{Expect: `(?i)pass(word|code): *$`, Send: `{{password}}\r`, TimeoutSec: 30},
}

// importWindow shows what was found before anything is added.
type importWindow struct {
	u       *UI
	d       *dialog
	folders []string // found on this computer
	found   *importer.Result
	names   map[string]string // of the sessions
	off     map[string]bool
	kind    string
	find    string
	folder  string
	proxies map[string]*importProxy
	login   bool
	as      string
	user    string
	reading bool
}

type importProxy struct {
	kind, host, port, user string
}

func (u *UI) importDialog() {
	w := &importWindow{u: u}
	d := u.show("Import")
	w.d = d
	d.width = 640
	d.body = w.draw
	d.no = "Cancel"
	fetchOr(u, func() ([]string, error) { return u.a.ImportFolders(), nil }, func(l []string, _ error) {
		w.folders = l
		d.next()
		u.wake()
	})
}

func (w *importWindow) read(s importSource, path string) {
	u := w.u
	if s.pick != "" && path == "" {
		u.picker(s.name, "", s.pick == "dir", false, false, func(l []string) {
			if len(l) > 0 {
				w.read(s, l[0])
			}
		})
		return
	}
	w.reading, w.d.problem = true, ""
	fetchOr(u, func() (importer.Result, error) { return u.a.ImportSessions(s.id, path) }, func(r importer.Result, err error) {
		w.reading = false
		if err != nil {
			w.d.problem = sentence(err.Error())
			return
		}
		w.show(&r)
	})
}

func buttonKey(bar, i int) string { return "b" + digits(bar) + "." + digits(i) }
func colorsKey(i int) string      { return "t" + digits(i) }
func colorsName(t importer.Theme) string {
	return "Colors of " + t.Name
}

// show leaves out what an earlier import has brought, unless it is wanted again.
func (w *importWindow) show(r *importer.Result) {
	u := w.u
	w.found, w.off, w.names = r, map[string]bool{}, map[string]string{}
	w.find, w.login, w.as, w.user, w.proxies = "", false, "", "", map[string]*importProxy{}
	for _, s := range r.Sessions {
		w.names[s.ID] = s.Name
	}
	for id := range r.Known {
		w.off[strings.TrimPrefix(id, importer.RulePrefix)] = true
	}
	for i, b := range r.Bars {
		same := slices.ContainsFunc(u.state.Bars, func(c model.ButtonBar) bool {
			return c.Name == b.Name && slices.EqualFunc(c.Buttons, b.Buttons, func(x, y model.Button) bool { return x.Label == y.Label && x.Value == y.Value })
		})
		for k := range b.Buttons {
			w.off[buttonKey(i, k)] = same
		}
	}
	for i, t := range r.Themes {
		w.off[colorsKey(i)] = slices.ContainsFunc(u.custom, func(c customTheme) bool { return c.Name == colorsName(t) })
	}
	for _, p := range r.Proxies {
		w.proxies[p.Name] = &importProxy{kind: "socks5"}
	}
	w.kind = ""
	if k := w.kinds(); len(k) > 0 {
		w.kind = k[0].value
	}
	w.d.k.clear()
	w.d.width = 820
	w.d.next()
}

type importRow struct {
	id   string
	text string // to find it
}

// rows are all things of a kind.
func (w *importWindow) rows(kind string) []importRow {
	r := w.found
	var out []importRow
	switch kind {
	case "sessions":
		for _, s := range r.Sessions {
			out = append(out, importRow{s.ID, s.Name + " " + s.Host + " " + s.Username + " " + s.Folder})
		}
	case "buttons":
		for i, b := range r.Bars {
			for k, x := range b.Buttons {
				out = append(out, importRow{buttonKey(i, k), b.Name + " " + x.Label + " " + x.Value})
			}
		}
	case "rules":
		for _, x := range r.Rules {
			out = append(out, importRow{x.Path, x.Name})
		}
	case "hosts":
		for _, x := range r.Hosts {
			out = append(out, importRow{x.Line, x.Host + " " + x.Type})
		}
	case "colors":
		for i, x := range r.Themes {
			out = append(out, importRow{colorsKey(i), x.Name})
		}
	}
	return out
}

// kinds are the kinds of things that were found.
func (w *importWindow) kinds() []option {
	var out []option
	for _, k := range options("sessions", "Sessions", "buttons", "Buttons", "rules", "Highlighting", "hosts", "Host keys", "colors", "Colors") {
		if len(w.rows(k.value)) > 0 {
			out = append(out, k)
		}
	}
	if len(w.found.Warnings) > 0 {
		out = append(out, option{value: "notes", name: "Needs a look"})
	}
	return out
}

func (w *importWindow) chosen(kind string) (n, of int) {
	rows := w.rows(kind)
	for _, r := range rows {
		if !w.off[r.id] {
			n++
		}
	}
	return n, len(rows)
}

func (w *importWindow) draw(f *form) {
	d := w.d
	d.left, d.ready = nil, nil
	if w.found == nil {
		d.accept, d.commit = "", nil
		w.sources(f)
		return
	}
	d.left = []btn{{name: "Back", fn: func() {
		w.found, d.problem, d.width = nil, "", 640
		d.k.clear()
		d.next()
	}}}
	n := 0
	for _, k := range w.kinds() {
		c, _ := w.chosen(k.value)
		n += c
	}
	d.ok(firstIf(n > 0, "Import "+thousands(n), "Import"), w.add)
	d.ready = func() string { return firstIf(n == 0, "Nothing is chosen.", "") }
	w.preview(f)
}

func (w *importWindow) sources(f *form) {
	f.note("You see what was found before anything is added. Saved passwords are not read, enter them when you connect.")
	f.gap = 8
	card := func(name, text string, mono bool, edge ink, fn func()) {
		tw := f.w - 26 - 164
		_, h := f.measure(text, 12, mono, tw)
		h = max(h+20, 42)
		y := f.next(h)
		if f.hit(f.id("src:"+name+text), f.x, y, f.w, h, "", fn) {
			edge = blend(f.border, f.accent, .6)
		}
		f.outline(f.x, y, f.w, h, min(f.radius, 7), blend(f.panel, f.base, .5), edge)
		f.strong(f.x+13, y, 150, h, f.fg, name)
		f.para(f.x+13+164, y+10+max(0, (h-20-h1(f, text, mono, tw))/2), tw, 12, f.sub, text, mono)
	}
	if w.reading {
		f.note("Reading…")
	}
	for _, p := range w.folders {
		card("On this computer", p, true, blend(f.border, f.accent, .5), func() { w.read(importSources[2], p) })
	}
	for _, s := range importSources {
		card(s.name, s.text, false, f.border, func() { w.read(s, "") })
	}
}

func h1(f *form, s string, mono bool, w int) int {
	_, h := f.measure(s, 12, mono, w)
	return h
}

func (w *importWindow) preview(f *form) {
	kinds := w.kinds()
	if len(kinds) == 0 {
		f.plain("Nothing was found there.")
		return
	}
	if !slices.ContainsFunc(kinds, func(o option) bool { return o.value == w.kind }) {
		w.kind = kinds[0].value
	}
	y := f.next(31)
	kind := w.kind
	f.segAt("kind", f.x, y, 0, &kind, kinds)
	f.later(func() {
		if kind != w.kind {
			w.kind, w.find = kind, ""
		}
	})
	if w.kind == "notes" {
		f.table("notes", len(w.found.Warnings), table{height: min(420, max(172, 30+len(w.found.Warnings)*32)), fill: true, tip: func(i int) string { return w.found.Warnings[i] }},
			col{name: "What could not be taken over as it was", w: 60, fr: 1, text: func(i int) string { return w.found.Warnings[i] }})
		return
	}
	var list []importRow
	for _, r := range w.rows(w.kind) {
		if w.find == "" || strings.Contains(strings.ToLower(r.text), strings.ToLower(w.find)) {
			list = append(list, r)
		}
	}
	some, all := w.chosen(w.kind)
	y = f.next(31)
	b := f.bind(&w.find, false, opt{icon: "search", hint: "Filter"})
	f.field(b.ed, f.x, y, 250, 31, opt{icon: "search", hint: "Filter"})
	f.sync(b, &w.find)
	say := thousands(some) + " of " + thousands(all)
	switch {
	case some == all:
		say = firstIf(all == 1, "Chosen", "All "+thousands(all)+" chosen")
	case some == 0:
		say = "Nothing chosen"
	}
	f.text1(f.x+264, y, 200, 31, f.sub, say)
	set := func(off bool) func() {
		return func() {
			for _, r := range list {
				w.off[r.id] = off
			}
		}
	}
	none, every := btn{name: "None", tip: "Everything that is shown", fn: set(true)}, btn{name: "All", tip: "Everything that is shown", fn: set(false)}
	nw, ew := f.widthOf(none), f.widthOf(every)
	f.press(none, f.x+f.w-nw, y, nw, 31)
	f.press(every, f.x+f.w-nw-8-ew, y, ew, 31)

	r := w.found
	tick := col{name: "", w: 16, draw: func(c canvas, i, _ int) {
		id := list[i].id
		c.check("tick"+id, 0, 8, !w.off[id], func() { w.off[id] = !w.off[id] })
	}}
	t := table{height: min(300, max(172, 30+all*32)), fill: true, none: "Nothing found.", sort: sorting{col: -1}, click: func(i int) { w.off[list[i].id] = !w.off[list[i].id] }}
	shown := func(i int) bool { return !w.off[list[i].id] }
	dim := func(i int) ink {
		if shown(i) {
			return ink{}
		}
		return f.sub
	}
	switch w.kind {
	case "sessions":
		at := map[string]*model.Session{}
		for i := range r.Sessions {
			at[r.Sessions[i].ID] = &r.Sessions[i]
		}
		s := func(i int) *model.Session { return at[list[i].id] }
		where := func(i int) string { return firstIf(r.Known[list[i].id] != "", "Already here", s(i).Folder) }
		t.tip = func(i int) string { return w.about(s(i)) }
		f.table("sessions", len(list), t, tick,
			col{name: "Name", w: 90, fr: 1, ink: dim, text: func(i int) string { return s(i).Name }, by: byText(func(i int) string { return s(i).Name })},
			col{name: "Address", w: 120, fr: 1.5, dim: true, text: func(i int) string { return importAddress(s(i)) }, by: byText(func(i int) string { return importAddress(s(i)) })},
			col{name: "Folder", w: 90, fr: .9, dim: true, text: where, by: byText(where)})
		f.row(fix(330, func(f *form) {
			f.text("Put them into the folder", &w.folder, opt{hint: "The top of the list"})
		}))
		w.logins(f)
		w.through(f)
	case "buttons":
		type at struct {
			bar string
			b   *model.Button
		}
		of := map[string]at{}
		for i := range r.Bars {
			for k := range r.Bars[i].Buttons {
				of[buttonKey(i, k)] = at{r.Bars[i].Name, &r.Bars[i].Buttons[k]}
			}
		}
		x := func(i int) at { return of[list[i].id] }
		f.table("buttons", len(list), t, tick,
			col{name: "Button", w: 90, fr: 1, ink: dim, text: func(i int) string { return x(i).b.Label }, by: byText(func(i int) string { return x(i).b.Label })},
			col{name: "Sends", w: 120, fr: 1.8, dim: true, mono: true, text: func(i int) string { return x(i).b.Value }},
			col{name: "Bar", w: 80, fr: .7, dim: true, text: func(i int) string { return x(i).bar }, by: byText(func(i int) string { return x(i).bar })})
		f.buttons(btn{name: "Swap name and text", icon: "again", tip: "When what a button sends stands where its name should be", fn: func() {
			for i := range r.Bars {
				for k := range r.Bars[i].Buttons {
					b := &r.Bars[i].Buttons[k]
					b.Label, b.Value = b.Value, b.Label
				}
			}
		}})
	case "rules":
		here := func(i int) string {
			return firstIf(r.Known[importer.RulePrefix+list[i].id] != "", "Already here", "")
		}
		t.tip = func(i int) string { return list[i].id }
		f.table("rules", len(list), t, tick,
			col{name: "Rule set", w: 90, fr: 1, ink: dim, text: func(i int) string { return list[i].text }, by: byText(func(i int) string { return list[i].text })},
			col{name: "File", w: 120, fr: 1.8, dim: true, mono: true, text: func(i int) string { return filepath.Base(list[i].id) }},
			col{name: "", w: 90, dim: true, text: here})
	case "hosts":
		of := map[string]importer.HostKey{}
		for _, h := range r.Hosts {
			of[h.Line] = h
		}
		h := func(i int) importer.HostKey { return of[list[i].id] }
		f.table("hosts", len(list), t, tick,
			col{name: "Server", w: 120, fr: 1.4, ink: dim, text: func(i int) string { return h(i).Host }, by: byText(func(i int) string { return h(i).Host })},
			col{name: "Key", w: 120, fr: 1, dim: true, text: func(i int) string { return h(i).Type }, by: byText(func(i int) string { return h(i).Type })})
		f.note("These servers count as known then, and are not asked about when you connect.")
	case "colors":
		of := map[string]importer.Theme{}
		for i, x := range r.Themes {
			of[colorsKey(i)] = x
		}
		x := func(i int) importer.Theme { return of[list[i].id] }
		f.table("colors", len(list), t, tick,
			col{name: "Name", w: 120, fr: 1, ink: dim, text: func(i int) string { return x(i).Name }, by: byText(func(i int) string { return x(i).Name })},
			col{name: "Colors", w: 180, draw: func(c canvas, i, _ int) {
				k := -1
				for _, id := range []string{"term", "tink", "a1", "a2", "a3", "a4", "a5", "a6"} {
					if x(i).Colors[id] == "" {
						continue
					}
					k++
					c.box(k*20, 7, 19, 17, 2, blend(c.base, c.fg, .3))
					c.box(k*20+1, 8, 17, 15, 1, hex(x(i).Colors[id], c.base))
				}
			}})
		f.note("Each one becomes a theme in the theme menu.")
	}
}

func importAddress(s *model.Session) string {
	at := first(s.Host, s.Serial.Device)
	if s.Username != "" {
		at = s.Username + "@" + at
	}
	if s.Port > 0 {
		at += ":" + digits(s.Port)
	}
	return protocolName(s.Protocol) + " " + at
}

func (w *importWindow) about(s *model.Session) string {
	out := []string{s.Name, importAddress(s)}
	if len(s.SSH.Jump) > 0 {
		var via []string
		for _, j := range s.SSH.Jump {
			via = append(via, first(w.names[j], j))
		}
		out = append(out, "Through "+strings.Join(via, ", "))
	}
	if n := len(s.SSH.Forwards); n > 0 {
		out = append(out, capital(many(n, "tunnel", "tunnels")))
	}
	return strings.Join(out, "\n")
}

// steps are the sessions that logged in by steps, which could not be read.
func (w *importWindow) steps() (list []*model.Session, nameless int) {
	for i := range w.found.Sessions {
		s := &w.found.Sessions[i]
		if slices.Contains(w.found.Logins, s.ID) && !w.off[s.ID] {
			list = append(list, s)
			if s.Username == "" {
				nameless++
			}
		}
	}
	return list, nameless
}

func (w *importWindow) logins(f *form) {
	list, nameless := w.steps()
	if len(list) == 0 {
		return
	}
	f.box(func(f *form) {
		f.toggle("Answer the prompts for user name and password", &w.login)
		f.note(capital(many(len(list), "session", "sessions")) + " logged in by steps. Those are stored encrypted, because they can hold passwords, and are not read.")
		if !w.login {
			return
		}
		creds := options("", "The user name of each session")
		for _, c := range w.u.state.Credentials {
			creds = append(creds, option{value: c.ID, name: c.Name, more: entry{note: c.Username}})
		}
		f.row(flex(1, 200, func(f *form) {
			if len(creds) > 1 {
				f.pick("With", &w.as, creds)
			}
		}), flex(1, 200, func(f *form) {
			if w.as == "" && nameless > 0 {
				f.text("User name for the "+digits(nameless)+" without one", &w.user, opt{mono: true})
			}
		}))
		f.note("The password is asked for once and can be saved then.")
	})
}

// through asks for the proxies of which only the name was found.
func (w *importWindow) through(f *form) {
	for _, p := range w.found.Proxies {
		n := 0
		for _, id := range p.Sessions {
			if !w.off[id] {
				n++
			}
		}
		if n == 0 {
			continue
		}
		v := w.proxies[p.Name]
		f.box(func(f *form) {
			y := f.next(18)
			f.label(f.x, y, f.w, 18, 13, f.fg, "Proxy "+p.Name, font.Medium)
			f.note("Used by " + many(n, "session", "sessions") + ". Only its name was found, so enter it once here, or later in each session.")
			f.row(fix(110, func(f *form) {
				f.pick("Kind", &v.kind, options("socks5", "SOCKS 5", "socks4", "SOCKS 4", "http", "HTTP", "https", "HTTPS"))
			}), flex(1, 160, func(f *form) { f.text("Address", &v.host, opt{mono: true}) }), fix(80, func(f *form) {
				f.text("Port", &v.port, opt{mono: true, hint: first(map[string]string{"http": "8080", "https": "443"}[v.kind], "1080")})
			}), flex(.7, 120, func(f *form) { f.text("User name, if any", &v.user, opt{mono: true}) }))
		})
	}
}

func (w *importWindow) add() error {
	u, r := w.u, clone(*w.found)
	proxy := map[string]model.ProxyOptions{}
	for _, p := range r.Proxies {
		v := w.proxies[p.Name]
		host := strings.TrimSpace(v.host)
		if host == "" {
			continue
		}
		port := 0
		if s := strings.TrimSpace(v.port); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 || n > 65535 {
				w.kind = "sessions"
				return errors.New("The port of the proxy " + p.Name + " has to be a number from 1 to 65535.")
			}
			port = n
		}
		for _, id := range p.Sessions {
			proxy[id] = model.ProxyOptions{Kind: v.kind, Host: host, Port: port, Username: strings.TrimSpace(v.user)}
		}
	}
	var skip []string
	user := strings.TrimSpace(w.user)
	for i := range r.Sessions {
		s := &r.Sessions[i]
		if w.off[s.ID] {
			skip = append(skip, s.ID)
			continue
		}
		if p, ok := proxy[s.ID]; ok {
			s.Proxy = p
		}
		if w.login && slices.Contains(r.Logins, s.ID) {
			s.LoginSteps = importLogin
			if w.as != "" {
				s.CredentialID = w.as
			} else if s.Username = first(s.Username, user); s.Username == "" {
				s.LoginSteps = importLogin[1:]
			}
		}
	}
	var bars []model.ButtonBar
	for i, b := range r.Bars {
		var keep []model.Button
		for k, x := range b.Buttons {
			if !w.off[buttonKey(i, k)] {
				keep = append(keep, x)
			}
		}
		if b.Buttons = keep; len(keep) > 0 {
			bars = append(bars, b)
		}
	}
	r.Bars = bars
	r.Rules = slices.DeleteFunc(r.Rules, func(x importer.RuleFile) bool { return w.off[x.Path] })
	r.Hosts = slices.DeleteFunc(r.Hosts, func(x importer.HostKey) bool { return w.off[x.Line] })
	var looks []customTheme
	for i, t := range r.Themes {
		if !w.off[colorsKey(i)] {
			looks = append(looks, u.themeWith(colorsName(t), t.Colors, u.look))
		}
	}
	r.Themes = nil
	folder := strings.Trim(strings.TrimSpace(w.folder), "/")
	w.d.busy = true
	go func() {
		err := u.a.AddImport(r, skip, folder)
		u.post(func() {
			w.d.busy = false
			if len(looks) > 0 {
				u.custom = append(slices.Clone(u.custom), looks...)
				u.saveThemes()
			}
			u.finish(w.d)
			// What went well stays, also when a part failed.
			if err != nil {
				u.info("Not everything could be imported", err.Error())
				return
			}
			u.toast("Imported." + firstIf(len(looks) > 0, " The colors are in the theme menu.", ""))
		})
	}()
	return nil
}
