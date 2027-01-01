package desktop

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// The settings of a connection, with the folders that it fills and the logins
// that it provides.

// linkWays are the ways to reach a tool: over the network, or through its
// program.
var linkWays = map[string][2]string{model.ConnAnsible: {"A controller", "Command line"}, model.ConnTerraform: {"A server", "Command line"}, model.ConnAWS: {"An access key", "The aws program"}}

func blankLink(kind string, wsl bool) model.Connection {
	x := model.Connection{Kind: kind, Name: kindOf(kind).name}
	if works(kind) && wsl {
		x.On = "wsl" // the programs do not run on Windows itself
	}
	return x
}

type linkEditor struct {
	x, was   model.Connection
	way, had string
	secret   secretField
	open     int // the row that is unfolded, from 1
	conds    []automation.Condition
	condsOf  int
	busy     string

	found    *app.Explored
	problem  string
	looked   string // the filters that were looked up
	wanted   string
	wantedAt time.Time
	asking   bool

	tried   int
	answer  string
	refused bool
}

func newLinkEditor(c model.Connection, v *app.ConnectionView) *linkEditor {
	e := &linkEditor{x: clone(c), was: clone(c), way: "server"}
	if c.ID != "" && linkWays[c.Kind][0] != "" && (c.Kind == model.ConnAWS && c.Username == "" || c.Kind != model.ConnAWS && c.URL == "") {
		e.way = "tool"
	}
	if c.Kind == model.ConnKubernetes { // always through kubectl
		e.way = "tool"
	}
	e.had = e.way
	e.secret.saved = v != nil && v.Secret
	return e
}

func (e *linkEditor) changed() bool {
	return e.way != e.had || e.secret.text != "" || e.secret.forget || !sameJSON(e.x, e.was)
}

func (w *automationWindow) connection(c canvas, v *app.ConnectionView, width, h int) {
	u := w.u
	if w.conn == nil || v != nil && w.conn.x.ID != v.ID {
		w.conn = newLinkEditor(v.Connection, v)
	}
	e, k := w.conn, w.keep("page")
	if v != nil && !e.changed() && !sameJSON(e.was, v.Connection) {
		// It was changed elsewhere, or has just been saved.
		open := e.open
		found, looked := e.found, e.looked
		w.conn = newLinkEditor(v.Connection, v)
		e = w.conn
		e.open, e.found, e.looked = open, found, looked
	}
	kind := kindOf(e.x.Kind)
	inventory := e.x.Kind != model.ConnVault
	fields := w.page != "folders"
	folders := inventory && (!works(e.x.Kind) || w.page == "folders")
	sub, warn := kind.sub, false
	if v != nil {
		if v.Health.State == "failed" {
			sub, warn = sentence(v.Health.Text), true
		} else {
			sub = sentence(first(v.Health.Text, sub))
			if folders && !v.Looked.IsZero() {
				sub += ", refreshed " + ago(v.Looked)
			}
		}
	}
	if e.busy != "" {
		sub, warn = e.busy, false
	}
	busy := e.busy != ""
	var list []btn
	if v != nil {
		if v.URL != "" {
			list = append(list, btn{name: "Open in browser", fn: func() { u.OpenURL(v.URL) }})
		}
		if fields {
			list = append(list, btn{name: "Delete…", off: busy, fn: func() { w.remove(v) }}, btn{name: "Check connection", off: busy || e.changed(), fn: func() { w.check(e, v.ID) }})
		}
		if folders {
			list = append(list, btn{name: "Refresh now", off: busy || e.changed() || len(v.Fills) == 0, fn: func() { w.refresh(e, v.ID, v.Name) }})
		}
	}
	list = append(list, btn{name: firstIf(v == nil, "Connect", firstIf(fields, "Save and test", "Save and refresh")), pri: true, off: busy || v != nil && !e.changed(), fn: func() { w.save(e, v) }})
	top := w.head(c, width, first(e.x.Name, kind.name), sub, warn, list...)
	c.scrolled(k, "body", 1, top, width-2, h-top-1, 14, func(f *form) {
		if fields {
			e.fields(f, w)
		}
		if folders {
			w.refreshes(f, e)
			if e.x.ID == "" {
				f.note("Once it is connected, you choose here which devices go into which folder.")
			} else {
				e.folders(f, w, v)
			}
		}
		if !inventory {
			e.logins(f, w)
		}
	})
}

func (w *automationWindow) remove(v *app.ConnectionView) {
	u, id := w.u, v.ID
	if w.conn != nil && w.conn.x.ID == id && w.conn.busy != "" || slices.ContainsFunc(u.runs, func(r *app.Run) bool { return r.Link == id && r.State == "running" }) {
		u.say("Wait for this connection's current operation to finish first.", true)
		return
	}
	text := "This removes the connection and its saved credentials from GigaPuTTY."
	if v.Found > 0 {
		text += " It also removes " + plural(v.Found, "session", "sessions") + " imported by this connection."
	}
	if w.at == id && w.dirty() {
		text += " Unsaved edits will be lost."
	}
	if works(v.Kind) {
		text += " Project files and remote resources stay in place."
	}
	u.confirmDelete("Delete "+v.Name+"?", text, func() error { return u.a.DeleteConnection(id) }, func() {
		u.refreshAutomation()
		if b := w.works[id]; b != nil {
			b.paper.stop()
			delete(w.works, id)
		}
		u.runs = slices.DeleteFunc(u.runs, func(r *app.Run) bool { return r.Link == id })
		if w.at != id {
			return
		}
		w.conn = nil
		next, page := "", "settings"
		if len(u.auto.Connections) > 0 {
			x := u.auto.Connections[0]
			next = x.ID
			if works(x.Kind) {
				page = "work"
			}
		}
		w.goTo(next, page)
	})
}

func (w *automationWindow) check(e *linkEditor, id string) {
	e.busy = "Checking…"
	fetchOr(w.u, func() (string, error) { return w.u.a.CheckConnection(id, false) }, func(text string, err error) {
		e.busy = ""
		if err != nil {
			w.u.problem(err)
		} else {
			w.u.toast(first(text, "It works"))
		}
	})
}

func (w *automationWindow) refresh(e *linkEditor, id, name string) {
	e.busy = "Refreshing…"
	fetchOr(w.u, func() (int, error) { return w.u.a.Refresh(id) }, func(n int, err error) {
		e.busy = ""
		if err != nil {
			w.u.problem(err)
		} else {
			w.u.toast(name + ": " + many(n, "session", "sessions"))
		}
	})
}

func (w *automationWindow) save(e *linkEditor, v *app.ConnectionView) {
	if e.busy != "" || v != nil && !e.changed() {
		return
	}
	u, y := w.u, clone(e.x)
	secret := e.secret.value()
	if e.way == "tool" {
		y.URL, y.Username, secret = "", "", nil
	} else {
		y.On, y.Dir, y.Profile = "", "", ""
		if y.Kind != model.ConnAWS {
			y.Tool = ""
		}
	}
	fields := w.page != "folders"
	e.busy = "Saving…"
	fetchOr(u, func() (model.Connection, error) { return u.a.SaveConnection(y, secret) }, func(s model.Connection, err error) {
		e.busy = ""
		if err != nil {
			u.problem(err)
			return
		}
		u.refreshAutomation()
		w.at = s.ID
		w.conn = nil
		x := w.link()
		if x == nil {
			return
		}
		n := newLinkEditor(x.Connection, x)
		n.open, n.found, n.looked = e.open, e.found, e.looked
		w.conn = n
		after := func() {
			if s.Kind != model.ConnVault && (len(s.Fills) > 0 || x.Found > 0) {
				w.refresh(n, s.ID, s.Name)
			}
		}
		if !fields {
			after()
			return
		}
		n.busy = "Connecting…"
		fetchOr(u, func() (string, error) { return u.a.CheckConnection(s.ID, false) }, func(text string, err error) {
			n.busy = ""
			if err != nil {
				return // the head of the page tells why
			}
			u.toast(s.Name + ": " + first(text, "it works"))
			if v == nil && works(s.Kind) && w.at == s.ID {
				w.page = "work"
			}
			after()
		})
	})
}

func (e *linkEditor) fields(f *form, w *automationWindow) {
	if e.x.Kind == model.ConnKubernetes {
		e.cluster(f, w)
		return
	}
	u, x := w.u, &e.x
	text := func(label string, p *string, hint string) func(*form) {
		return func(f *form) { f.text(label, p, opt{mono: true, hint: hint}) }
	}
	hidden := func(label string) func(*form) {
		return func(f *form) { e.secret.draw(f, label, "Asked for when needed") }
	}
	tool := e.way == "tool"
	cells := []cell{flex(1, 170, func(f *form) { f.text("Name", &x.Name) })}
	if way := linkWays[x.Kind]; way[0] != "" {
		cells = append(cells, fix(180, func(f *form) { f.pick("Works through", &e.way, options("server", way[0], "tool", way[1])) }))
	}
	if tool {
		cells = append(cells, flex(1, 210, func(f *form) {
			opts := options("", "This computer")
			if u.auto.WSL || x.On == "wsl" {
				opts = append(opts, option{value: "wsl", name: "Linux on this computer"})
			}
			for _, s := range u.state.Sessions {
				if s.Protocol == "ssh" {
					opts = append(opts, option{value: s.ID, name: strings.Trim(s.Folder+"/"+s.Name, "/")})
				}
			}
			f.pick("Runs on", &x.On, opts)
		}))
	} else if x.Kind != model.ConnAWS {
		cells = append(cells, flex(2, 260, text("Address", &x.URL, kindOf(x.Kind).url)))
	}
	f.row(cells...)
	place := func(label string, p *string, hint string) func(*form) {
		return func(f *form) {
			if x.On == "" {
				f.path(label, p, label, pathDir, opt{mono: true, hint: hint})
			} else {
				f.text(label, p, opt{mono: true, hint: hint})
			}
		}
	}
	if tool {
		switch x.Kind {
		case model.ConnAnsible:
			f.row(flex(1.4, 260, place("Folder with the playbooks", &x.Dir, "~/ansible")), flex(1, 190, text("Inventory, optional", &x.Inventory, "inventory/hosts.yml")), flex(1, 200, text("Folder of the programs, optional", &x.Tool, "~/venv/bin")))
		case model.ConnTerraform:
			f.row(flex(1.4, 260, place("Folder with the configuration", &x.Dir, "~/infra")), flex(1, 190, text("Program", &x.Tool, "terraform")))
		case model.ConnAWS:
			f.row(flex(1, 170, text("Profile, optional", &x.Profile, "default")), flex(1.4, 210, text("Regions", &x.Regions, "eu-central-1, us-east-1")), flex(1, 170, text("Program", &x.Tool, "aws")))
		}
		return
	}
	switch x.Kind {
	case model.ConnAnsible:
		f.row(flex(1, 210, text("User name, empty for a token", &x.Username, "")), flex(1, 220, hidden(firstIf(x.Username != "", "Password", "Token"))))
	case model.ConnTerraform:
		f.row(flex(1, 210, text("Organization", &x.Org, "example-net")), flex(1, 220, hidden("Token")))
	case model.ConnNetBox:
		f.row(flex(1, 260, hidden("Token, read only is enough")))
	case model.ConnProxmox:
		f.row(flex(1, 210, text("Token ID", &x.Username, "user@pam!name")), flex(1, 220, hidden("Secret")))
	case model.ConnAWS:
		f.row(flex(1, 200, text("Access key ID", &x.Username, "")), flex(1, 220, hidden("Secret access key")), flex(1, 200, text("Regions", &x.Regions, "eu-central-1, us-east-1")))
	case model.ConnVault:
		cells := []cell{fix(176, func(f *form) {
			f.choose("Signs in with", x.Method, options("", "A token", "userpass", "Name and password", "ldap", "LDAP"), func(v string) {
				if x.Method = v; v == "" {
					x.Username = ""
				}
			})
		})}
		if x.Method != "" {
			cells = append(cells, flex(1, 160, text("User name", &x.Username, "")))
		}
		f.row(append(cells, flex(1, 220, hidden(firstIf(x.Method != "", "Password", "Token"))), flex(1, 170, text("Namespace, optional", &x.Namespace, "")))...)
	}
}

func (w *automationWindow) refreshes(f *form, e *linkEditor) {
	f.row(fix(190, func(f *form) {
		f.pickInt("Refresh", &e.x.RefreshMin, options("0", "By hand", "15", "Every 15 minutes", "60", "Every hour", "360", "Every 6 hours", "1440", "Every day"))
	}))
}

// ---- folders

var linkAddresses = map[string][]option{
	model.ConnNetBox: options("", "Primary address", "ipv4", "Primary IPv4", "ipv6", "Primary IPv6", "console", "Out-of-band address", "name", "Name"),
	model.ConnAWS:    options("", "Public, or else private", "private", "Private address", "public", "Public address", "ipv6", "IPv6", "name", "DNS name"),
}

var filterOps = options("=", "is", "!=", "is not", "~", "contains", "!~", "does not contain")

func attributeName(key string) string {
	r := []rune(strings.NewReplacer("_", " ", "-", " ").Replace(key))
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}

func readFilter(text string) []automation.Condition {
	var out []automation.Condition
	for part := range strings.SplitSeq(text, ",") {
		if f, err := automation.ParseFilter(part); err == nil {
			out = append(out, f...)
		}
	}
	return out
}

// writeFilter leaves out conditions without a value. They are not finished yet.
func writeFilter(list []automation.Condition) string {
	var out []string
	for _, c := range list {
		if v := strings.TrimSpace(strings.ReplaceAll(c.Value, ",", " ")); c.Key != "" && v != "" {
			out = append(out, c.Key+c.Op+v)
		}
	}
	return strings.Join(out, ", ")
}

func sayFilter(text string, first bool) string {
	list := readFilter(text)
	if len(list) == 0 {
		return firstIf(first, "Everything", "Everything that is left")
	}
	var out []string
	for i, c := range list {
		name := attributeName(c.Key)
		if i > 0 {
			name = strings.ToLower(name)
		}
		op := c.Op
		for _, o := range filterOps {
			if o.value == c.Op {
				op = o.name
			}
		}
		var values []string
		for v := range strings.SplitSeq(c.Value, "|") {
			values = append(values, strings.TrimSpace(v))
		}
		out = append(out, name+" "+op+" "+strings.Join(values, " or "))
	}
	return strings.Join(out, ", ")
}

// cut shares a width: a positive share is a part of what is left, a negative
// one is a fixed width.
func cut(w, gap int, shares ...float32) (x, widths []int) {
	left, sum := w-gap*(len(shares)-1), float32(0)
	for _, s := range shares {
		if s < 0 {
			left += int(s)
		} else {
			sum += s
		}
	}
	at := 0
	for _, s := range shares {
		n := int(-s)
		if s >= 0 {
			n = int(float32(max(0, left)) * s / max(sum, .01))
		}
		x, widths = append(x, at), append(widths, n)
		at += n + gap
	}
	return x, widths
}

// foldRows is a list of rows of which one can be unfolded. open counts from 1.
func (f *form) foldRows(name string, heads []string, shares []float32, n int, open *int, row func(c canvas, i int, x, w []int), body func(f *form, i int)) {
	const inset = 12
	x, widths := cut(f.w-2*inset-22, 12, shares...)
	y := f.next(20)
	for i, s := range heads {
		f.small(f.x+inset+x[i], y, widths[i], 18, f.sub, s)
	}
	f.y -= f.gap - 4
	for i := range n {
		isOpen := *open == i+1
		draw := func(f *form, y int) {
			fg := f.sub
			if f.hit(f.id(name), f.x+1, y+1, f.w-2, 38, "", func() { *open = firstInt(isOpen, 0, i+1) }) {
				f.canvas.box(f.x+1, y+1, f.w-2, 38, min(f.radius, 7), f.hover)
				fg = f.fg
			}
			f.icon(firstIf(isOpen, "chev", "chevr"), f.x+f.w-24, y+14, 12, fg)
			f.area1(f.x+inset, y, f.w-2*inset-22, 40, func(c canvas) {
				c.reach = false
				row(c, i, x, widths)
			})
		}
		if !isOpen {
			y := f.next(40)
			f.outline(f.x, y, f.w, 40, min(f.radius, 7), f.base, f.border)
			draw(f, y)
		} else {
			y := f.next(0)
			f.fresh = true
			f.y = y
			f.frameBox(blend(f.border, f.accent, .6), func(g *form) {
				g.y += 40
				body(g, i)
			})
			draw(f, y)
			f.canvas.box(f.x+1, y+40, f.w-2, 1, 0, f.border)
		}
		f.y -= f.gap - 7
	}
	f.y += f.gap - 7
}

func (e *linkEditor) look(w *automationWindow, fresh bool) {
	if e.asking {
		return
	}
	e.asking, e.problem = true, ""
	e.looked = e.filters()
	id, fills := e.x.ID, clone(e.x.Fills)
	fetchOr(w.u, func() (app.Explored, error) { return w.u.a.Explore(id, fills, fresh) }, func(v app.Explored, err error) {
		e.asking = false
		if err != nil {
			e.problem = sentence(err.Error())
			return
		}
		e.found = &v
	})
}

func (e *linkEditor) filters() string {
	out := digits(len(e.x.Fills)) // one without conditions is something else than none
	for _, v := range e.x.Fills {
		out += "\n" + v.Filter
	}
	return out
}

func (e *linkEditor) folders(f *form, w *automationWindow, v *app.ConnectionView) {
	u, x := w.u, &e.x
	// Looking at a live inventory is asked for. Once it is there, the matches
	// follow while the filters are written.
	if now := e.filters(); e.found != nil && now != e.looked {
		if now != e.wanted {
			e.wanted, e.wantedAt = now, f.gtx.Now
		}
		if at := e.wantedAt.Add(250 * time.Millisecond); f.gtx.Now.Before(at) {
			f.wakeAt(at)
		} else {
			e.look(w, false)
		}
	}
	one, many2 := e.things()
	f.head("Folders", firstIf(len(x.Fills) > 1, "A "+one+" goes into the first folder that fits. ", "")+firstIf(x.Kind == model.ConnKubernetes, "Each namespace gets a folder inside. ", "")+"Generated folders are read only. Your notes and changes on a session survive a refresh.")
	count := func(i int) string {
		if e.found != nil && i < len(e.found.Counts) {
			return digits(e.found.Counts[i])
		}
		if v != nil && i < len(v.Counts) && i < len(v.Fills) && v.Fills[i].Folder == x.Fills[i].Folder {
			return digits(v.Counts[i])
		}
		return ""
	}
	if len(x.Fills) > 0 {
		f.foldRows("fill", []string{"Folder", "Filled with " + many2 + " where", "Sessions", "Rules and buttons"}, []float32{1.2, 1.5, -64, 1}, len(x.Fills), &e.open, func(c canvas, i int, at, wd []int) {
			v := x.Fills[i]
			c.icon("folder", at[0], 13, 14, c.sub)
			name := first(v.Folder, "New folder")
			nw := min(c.textW(name)+2, wd[0]-24)
			c.label(at[0]+22, 0, nw, 40, 13, c.fg, name, font.Medium)
			r := at[0] + 22 + nw + 8
			if v.Production && r+40 < at[1] {
				c.label(r, 0, 40, 40, 11, c.palette.bad, "PROD", font.Bold)
				r += 42
			}
			if v.Criticality > 0 && r+44 < at[1] {
				c.level(r+42, 0, 40, v.Criticality)
			}
			c.text(at[1], 0, wd[1], 40, c.fg, sayFilter(v.Filter, i == 0))
			s := count(i)
			sw := c.textW(s)
			right, _ := c.measure("Sessions", 12, false, 0) // below the end of its heading
			c.text(at[2]+right-sw, 0, sw+2, 40, c.fg, s)
			look := "Recognized"
			if v.RuleSet != "" {
				look = v.RuleSet
				if r := u.set1(v.RuleSet); r != nil {
					look = r.Name
				}
			}
			if b := u.barByID(v.ButtonBar); v.ButtonBar != "" && b != nil {
				look += ", " + b.Name
			}
			c.text(at[3], 0, wd[3], 40, c.sub, look)
		}, func(f *form, i int) { e.fill(f, w, i) })
	}
	busy := e.asking && e.found == nil
	list := []btn{{name: "Folder", icon: "plus", fn: func() {
		x.Fills = append(x.Fills, model.Fill{Folder: x.Name})
		e.open = len(x.Fills)
	}}, {name: firstIf(e.found != nil, "Read the list again", "Read the list of "+many2), icon: "again", off: busy, fn: func() { e.look(w, true) }}}
	f.buttons(list...)
	switch {
	case e.problem != "":
		f.warns(e.problem)
	case e.asking:
		f.note("Reading the list of " + many2 + "…")
	case e.found != nil:
		f.note(capital(many(e.found.Total, one, many2)) + " there.")
	}
}

// things names what an inventory lists.
func (e *linkEditor) things() (one, more string) {
	if e.x.Kind == model.ConnKubernetes {
		return "workload", "workloads"
	}
	return "device", "devices"
}

func (e *linkEditor) fill(f *form, w *automationWindow, i int) {
	u, x := w.u, &e.x
	v := &x.Fills[i]
	if e.condsOf != i+1 {
		e.conds, e.condsOf = readFilter(v.Filter), i+1
	}
	var names []string
	values := map[string][]string{}
	if e.found != nil {
		for _, a := range e.found.Attributes {
			names = append(names, a.Name)
			values[a.Name] = a.Values
		}
	}
	f.gap = 8
	for j := range e.conds {
		c := &e.conds[j]
		y := f.next(31)
		var opts []option
		if !slices.Contains(names, c.Key) {
			opts = options(c.Key, attributeName(c.Key))
		}
		for _, n := range names {
			opts = append(opts, option{value: n, name: attributeName(n)})
		}
		one, two := min(180, f.w*28/100), min(150, f.w*22/100)
		f.dropdown("attribute"+digits(j), f.x, y, one, c.Key, opts, func(s string) { c.Key, c.Value = s, "" })
		f.dropdown("comparison"+digits(j), f.x+one+7, y, two, c.Op, filterOps, func(s string) { c.Op = s })
		at := f.x + one + two + 14
		f.known(&c.Value, at, y, f.x+f.w-at-31, values[c.Key], true, opt{mono: true, hint: "Several with | between them"})
		c.Value = strings.ReplaceAll(c.Value, ",", "")
		f.tool(f.id("nocond"), f.x+f.w-26, y+3, 25, "x", "Remove the condition", false, func() { e.conds = slices.Delete(e.conds, j, j+1) })
	}
	if now := writeFilter(e.conds); now != writeFilter(readFilter(v.Filter)) {
		v.Filter = now
	}
	y := f.next(29)
	b := btn{name: "Condition", icon: "plus", fn: func() {
		key := "name"
		if slices.Contains(names, "role") {
			key = "role"
		} else if len(names) > 0 {
			key = names[0]
		}
		e.conds = append(e.conds, automation.Condition{Key: key, Op: "="})
	}}
	bw := f.widthOf(b)
	f.press(b, f.x, y, bw, 29)
	_, things := e.things()
	say := "Read the list of " + things + " below to choose from what is there."
	if e.found != nil {
		say = firstIf(e.asking || e.filters() != e.looked, "", "Finds nothing")
		if i < len(e.found.Samples) && len(e.found.Samples[i]) > 0 {
			say = "Finds " + strings.Join(e.found.Samples[i], ", ") + firstIf(len(e.found.Samples[i]) == 5, " …", "")
		}
	}
	f.small(f.x+bw+12, y, f.w-bw-12, 29, f.sub, say)
	f.gap = 12
	cluster := x.Kind == model.ConnKubernetes
	ssm := v.Protocol == "ssm" || cluster // neither has an address
	protocols := options("", "SSH", "telnet", "Telnet", "telnets", "Telnet over TLS", "sftp", "SFTP, files only", "scp", "SCP, files only")
	if x.Kind == model.ConnAWS {
		protocols = append(protocols, option{value: "ssm", name: "Session Manager"})
	}
	cells := []cell{flex(1, 200, func(f *form) { f.text("Folder", &v.Folder) })}
	if !cluster {
		cells = append(cells, fix(170, func(f *form) {
			f.choose("Protocol", v.Protocol, protocols, func(s string) { v.Protocol, v.Port = s, 0 })
		}))
	}
	if !ssm {
		at := linkAddresses[x.Kind]
		if at == nil {
			at = options("", "Its address", "name", "Name")
		}
		cells = append(cells, fix(190, func(f *form) { f.pick("Address", &v.Address, at) }), fix(76, func(f *form) { f.port("Port", &v.Port, opt{mono: true, hint: "Usual"}) }))
	}
	f.row(cells...)
	cells = nil
	if !ssm {
		if len(u.state.Credentials) > 0 {
			cells = append(cells, flex(1, 210, func(f *form) {
				opts := options("", "Asked for, or from a vault rule")
				for _, c := range u.state.Credentials {
					opts = append(opts, option{value: c.ID, name: c.Name + ", " + c.Username})
				}
				f.pick("Login", &v.CredentialID, opts)
			}))
		}
		if v.CredentialID == "" {
			cells = append(cells, flex(1, 150, func(f *form) { f.text("User name", &v.Username, opt{mono: true}) }))
		}
	}
	cells = append(cells, flex(1, 200, func(f *form) {
		opts := options("", "Recognize the device")
		for _, g := range setGroups(u.rules.Sets) {
			opts = append(opts, option{name: g.name, more: entry{kind: 'h'}})
			for _, s := range g.sets {
				opts = append(opts, option{value: s.ID, name: s.Name})
			}
		}
		f.pick("Highlighting", &v.RuleSet, opts)
	}), flex(1, 180, func(f *form) {
		opts := options("", "Fits the device")
		for _, g := range barGroups(u.state.Bars) {
			opts = append(opts, option{name: g.name, more: entry{kind: 'h'}})
			for _, b := range g.bars {
				opts = append(opts, option{value: b.ID, name: b.Name})
			}
		}
		f.pick("Button bar", &v.ButtonBar, opts)
	}))
	f.row(cells...)
	f.scale(&v.Criticality)
	f.toggle("Production, asks before anything risky", &v.Production)
	move := func(by int) func() {
		return func() {
			x.Fills[i], x.Fills[i+by] = x.Fills[i+by], x.Fills[i]
			e.open, e.condsOf = i+by+1, 0
		}
	}
	f.buttons(btn{name: "Earlier", off: i == 0, tip: "Each goes into the first folder that fits", fn: move(-1)}, btn{name: "Later", off: i == len(x.Fills)-1, fn: move(1)},
		btn{name: "Remove", right: true, fn: func() { x.Fills = slices.Delete(x.Fills, i, i+1); e.open, e.condsOf = 0, 0 }})
}

// known is a field that also offers values.
func (f *form) known(p *string, x, y, w int, values []string, several bool, o opt) {
	b := f.bind(p, false, o)
	room := w
	if len(values) > 0 {
		room -= 33
	}
	f.field(b.ed, x, y, room, 31, o)
	f.sync(b, p)
	if len(values) == 0 {
		return
	}
	f.press(btn{icon: "chev", tip: "Choose from what is there", fn: func() {
		var items []entry
		have := strings.Split(*p, "|")
		for i := range have {
			have[i] = strings.TrimSpace(have[i])
		}
		for _, v := range values {
			on := slices.Contains(have, v)
			items = append(items, entry{name: v, kind: 't', on: on, face: monospace, run: func() {
				switch {
				case !several || *p == "":
					*p = v
				case on:
					*p = strings.Join(slices.DeleteFunc(have, func(s string) bool { return s == v }), "|")
				default:
					*p += "|" + v
				}
			}})
		}
		f.openMenu(items...)
	}}, x+w-29, y, 29, 31)
}

// ---- logins from a vault server

var keepTimes = options("0", "Fetched each time", "60", "Kept for an hour", "480", "Kept for 8 hours", "1440", "Asked once per day")

func (e *linkEditor) logins(f *form, w *automationWindow) {
	x := &e.x
	f.head("Which session signs in with what", "The rule of the closest folder counts. A login chosen in a session comes first.")
	if len(x.Logins) > 0 {
		f.foldRows("login", []string{"Sessions in", "Sign in with", "From", "For how long"}, []float32{1, 1.1, 1.3, 1}, len(x.Logins), &e.open, func(c canvas, i int, at, wd []int) {
			l := x.Logins[i]
			c.label(at[0], 0, wd[0], 40, 13, c.fg, first(l.Folder, "All folders"), font.Medium)
			c.text(at[1], 0, wd[1], 40, c.fg, firstIf(l.Kind == "certificate", "Signed SSH certificate", "Password"))
			c.mono(at[2], 0, wd[2], 40, c.fg, l.Path)
			long := "As the server decides"
			if l.Kind != "certificate" {
				long = "Kept for " + digits(l.KeepMin) + " minutes"
				for _, o := range keepTimes {
					if o.value == digits(l.KeepMin) {
						long = o.name
					}
				}
			} else if l.Valid != "" {
				long = "Valid for " + l.Valid
			}
			c.text(at[3], 0, wd[3], 40, c.sub, long)
		}, func(f *form, i int) { e.login(f, w, i) })
	}
	f.buttons(btn{name: "Rule", icon: "plus", fn: func() {
		x.Logins = append(x.Logins, model.Login{Kind: "password"})
		e.open = len(x.Logins)
	}})
}

func (e *linkEditor) login(f *form, w *automationWindow, i int) {
	x, l := &e.x, &e.x.Logins[i]
	cert := l.Kind == "certificate"
	f.row(flex(1, 230, func(f *form) {
		y := f.named("Folder, with everything below it", 31)
		f.known(&l.Folder, f.x, y, f.w, w.u.state.Folders, false, opt{hint: "All folders"})
	}), fix(210, func(f *form) {
		f.pick("Sign in with", &l.Kind, options("password", "Password", "certificate", "Signed SSH certificate"))
	}), flex(1.4, 240, func(f *form) {
		f.text("Path", &l.Path, opt{mono: true, hint: firstIf(cert, "ssh/sign/ops", "kv/network/tacacs")})
	}))
	user := flex(1, 230, func(f *form) {
		f.text("User name", &l.Username, opt{mono: true, hint: firstIf(cert, "The one of the session", "From there, or the one of the session")})
	})
	if cert {
		f.row(user, fix(210, func(f *form) { f.text("Valid for", &l.Valid, opt{mono: true, hint: "As the server decides"}) }))
	} else {
		f.row(flex(1, 180, func(f *form) { f.text("Field with the password", &l.Field, opt{mono: true, hint: "password"}) }), user, fix(200, func(f *form) { f.pickInt("For how long", &l.KeepMin, keepTimes) }))
	}
	f.buttons(btn{name: "Try it", off: x.ID == "" || strings.TrimSpace(l.Path) == "", fn: func() {
		rule := *l
		e.tried, e.answer, e.refused = i+1, "Asking…", false
		fetchOr(w.u, func() (string, error) { return w.u.a.TryLogin(x.ID, rule) }, func(s string, err error) {
			if e.tried != i+1 {
				return
			}
			e.answer, e.refused = s, err != nil
			if err != nil {
				e.answer = err.Error()
			}
		})
	}}, btn{name: "Remove", right: true, fn: func() { x.Logins = slices.Delete(x.Logins, i, i+1); e.open, e.tried = 0, 0 }})
	switch {
	case e.tried == i+1 && e.refused:
		f.warns(sentence(e.answer))
	case e.tried == i+1:
		f.note(sentence(e.answer))
	case x.ID == "":
		f.note("Save the connection to try it.")
	}
}

// ago tells how long something is past.
func ago(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return digits(int(d.Minutes())) + " min ago"
	case d < 6*time.Hour:
		return digits(int(d.Hours())) + " h ago"
	}
	now := time.Now()
	l := t.Local()
	if l.Year() == now.Year() && l.YearDay() == now.YearDay() {
		return "today at " + l.Format("15:04")
	}
	if d > 300*24*time.Hour {
		return l.Format("Jan 2, 2006")
	}
	return l.Format("Jan 2")
}
