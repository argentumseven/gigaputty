package desktop

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// Connections to other tools: what they can do here, and what programs on this
// computer may do with us.

type linkKind struct{ id, name, about, sub, url string }

var linkKinds = []linkKind{
	{model.ConnAnsible, "Ansible", "Job templates of AWX or Automation Platform, or playbooks in a folder", "Playbooks and job templates, limited to your open sessions", "https://awx.example.net"},
	{model.ConnTerraform, "Terraform", "Workspaces and plans of HCP Terraform or Enterprise, or a folder with a configuration", "Workspaces, plans and outputs", "https://terraform.example.net"},
	{model.ConnNetBox, "NetBox", "Devices and virtual machines become sessions", "Sessions built from an inventory and kept up to date", "https://netbox.example.net"},
	{model.ConnAWS, "AWS", "EC2 instances become sessions", "Sessions built from running instances and kept up to date", ""},
	{model.ConnProxmox, "Proxmox", "Virtual machines and containers become sessions", "Sessions built from machines and kept up to date", "https://pve-01.example.net:8006"},
	{model.ConnKubernetes, "Kubernetes", "Shells, logs and ports of a cluster, through a server or your own kubectl", "Sessions built from what runs in a cluster", ""},
	{model.ConnVault, "Vault", "Passwords and signed SSH certificates when a session connects", "Credentials fetched at connect time, never written to disk", "https://vault.example.net:8200"},
}

func kindOf(id string) linkKind {
	for _, k := range linkKinds {
		if k.id == id {
			return k
		}
	}
	return linkKind{id: id, name: id}
}

// loader fetches something for the screen, and again when what it depends on
// changes. What is there stays until the new is.
type loader[T any] struct {
	key        string
	seq        int
	value      T
	err        string
	busy, done bool
}

func (l *loader[T]) load(u *UI, key string, fn func() (T, error)) {
	if l.key != key {
		var none T
		l.key, l.value, l.err, l.busy, l.done = key, none, "", false, false
	}
	if l.busy || l.done {
		return
	}
	l.busy = true
	l.seq++
	seq := l.seq
	go func() {
		v, err := fn()
		u.post(func() {
			if seq != l.seq || l.key != key {
				return
			}
			l.busy, l.done, l.err = false, true, ""
			if err != nil {
				l.err = sentence(err.Error())
				return
			}
			l.value = v
		})
	}()
}

// again loads it once more. What is still on its way does not count any more.
func (l *loader[T]) again() {
	l.seq++
	l.done, l.busy = false, false
}

// renew is for what must not be shown any more until it is loaded again.
func (l *loader[T]) renew() {
	var none T
	l.value, l.err = none, ""
	l.again()
}

type automationWindow struct {
	u     *UI
	d     *dialog
	at    string // a connection, "new", requests, api or log
	page  string // work, folders, settings
	keeps map[string]*keep
	conn  *linkEditor
	req   *requestEditor
	works map[string]*workbench
	token string
	port  string
	how   bool
	log   loader[[]app.Activity]
	find  string
}

func (w *automationWindow) keep(id string) *keep {
	k := w.keeps[id]
	if k == nil {
		k = newKeep()
		w.keeps[id] = k
	}
	return k
}

func (u *UI) loadAutomation() {
	if u.a != nil {
		u.autoSeq++
		seq := u.autoSeq
		fetch(u, func() (app.AutomationView, error) { return u.a.Automation(), nil }, func(v app.AutomationView) {
			if seq == u.autoSeq {
				u.auto = v
			}
		})
	}
}

func (u *UI) refreshAutomation() {
	u.autoSeq++
	u.auto = u.a.Automation()
}

func (u *UI) automation(id string) {
	u.refreshAutomation()
	w := &automationWindow{u: u, at: id, page: "settings", keeps: map[string]*keep{}, works: map[string]*workbench{}}
	if w.at == "" && len(u.auto.Connections) > 0 {
		w.at = u.auto.Connections[0].ID
	}
	if w.link() != nil && works(w.link().Kind) {
		w.page = "work"
	}
	d := u.show("Automation")
	w.d = d
	u.automated = w
	d.width, d.big = 1560, true
	d.no, d.stay = "Close", true
	d.commit = func() error { return nil }
	d.unsaved = w.dirty
	d.leave = func() bool {
		if !w.dirty() {
			return true
		}
		w.guard(func() { u.finish(d) })
		return false
	}
	d.closed = func() {
		u.automated = nil
		for _, k := range w.keeps {
			k.clear()
		}
		for _, x := range w.works {
			x.paper.stop()
		}
		if w.req != nil {
			w.req.paper.stop()
		}
		w.token = ""
	}
	d.body = w.draw
}

func works(kind string) bool { return kind == model.ConnAnsible || kind == model.ConnTerraform }

func (w *automationWindow) link() *app.ConnectionView {
	for i := range w.u.auto.Connections {
		if c := &w.u.auto.Connections[i]; c.ID == w.at {
			return c
		}
	}
	return nil
}

func (w *automationWindow) dirty() bool {
	return w.conn != nil && w.conn.changed() || w.req != nil && w.at == "requests" && w.req.changed() && w.req.x.URL != ""
}

func (w *automationWindow) guard(fn func()) {
	if !w.dirty() {
		fn()
		return
	}
	w.u.confirmDanger("Discard the changes?", "There are changes that are not saved.", "Discard", func() {
		w.conn, w.req = nil, nil
		fn()
	})
}

func (w *automationWindow) goTo(id, page string) {
	w.guard(func() {
		w.at, w.page, w.conn = id, page, nil
		if k := w.keeps["page"]; k != nil {
			k.clear()
			delete(w.keeps, "page")
		}
	})
}

func (w *automationWindow) add(kind string) {
	w.guard(func() {
		w.goTo("new", "settings")
		w.conn = newLinkEditor(blankLink(kind, w.u.auto.WSL), nil)
	})
}

func (w *automationWindow) draw(f *form) {
	f.profileWarning("Automation settings and requests are")
	h := f.rest(320)
	y := f.next(h)
	nav := firstInt(f.w > 900, 250, 200)
	f.area1(f.x, y, nav, h, func(c canvas) { w.nav(c, nav, h) })
	mw := f.w - nav - 14
	f.area1(f.x+nav+14, y, mw, h, func(c canvas) {
		c.outline(0, 0, mw, h, min(c.radius, 7), blend(c.panel, c.base, .5), c.border)
		w.main(c, mw, h)
	})
}

func stateOfLink(x *app.ConnectionView) string {
	return map[string]string{"ok": "ok", "failed": "changed"}[x.Health.State]
}

func (w *automationWindow) detail(x *app.ConnectionView) string {
	if x.Health.State == "failed" {
		return sentence(x.Health.Text)
	}
	where := "On this computer"
	switch {
	case x.URL != "":
		where = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(x.URL, "https://"), "http://"), "/")
	case x.Kind == model.ConnAWS && x.Username != "":
		where = "Key " + x.Username
	case x.On == "wsl":
		where = "Linux on this computer"
	case x.On != "":
		where = "On a session that is gone"
		if s := w.u.sessionByID(x.On); s != nil {
			where = "On " + s.Name
		}
	}
	if x.Found > 0 {
		where += ", " + many(x.Found, "session", "sessions")
	}
	return where
}

func (w *automationWindow) nav(c canvas, width, h int) {
	u, k := w.u, w.keep("nav")
	c.outline(0, 0, width, h, min(c.radius, 7), c.base, c.border)
	k.begin()
	foot := 12
	refresh := u.auto.Schedules || slices.ContainsFunc(u.auto.Connections, func(x app.ConnectionView) bool { return x.RefreshMin > 0 && len(x.Fills) > 0 })
	if refresh {
		foot = 62
	}
	c.list(k.scroll("nav"), 1, 1, width-2, h-foot-2, 1, func(c canvas, _ int) int {
		y := 6
		item := func(id, name, text, state, icon string, link *app.ConnectionView) {
			on := w.at == id
			room := width - 16
			hit := touch{click: func() {
				if !on {
					page := "settings"
					if link != nil && works(link.Kind) {
						page = "work"
					}
					w.goTo(id, page)
				}
			}}
			if link != nil {
				if on {
					room -= 30
				}
				hit.menu = func() {
					u.openMenu(entry{name: "Settings", icon: "gear", run: func() { w.goTo(id, "settings") }},
						entry{name: "Delete connection…", icon: "trash", danger: true, run: func() { w.remove(link) }})
				}
			}
			if c.touch(k.id+"n"+id, 6, y, room, 46, text, hit) || on {
				c.box(6, y, width-16, 46, min(c.radius, 7), firstInk(on, c.active, c.hover))
			}
			if icon != "" {
				c.icon(icon, 13, y+16, 14, firstInk(state == "changed", c.warn, c.sub))
			} else {
				c.lamp(20, y+23, state)
			}
			if link != nil && on {
				c.tool(k.id+"del"+id, width-40, y+9, 28, "trash", "Delete connection…", false, func() { w.remove(link) })
			}
			c.label(35, y+5, room-40, 20, 13, c.fg, name, font.Medium)
			c.small(35, y+23, room-40, 18, c.sub, text)
			y += 49
		}
		for i := range u.auto.Connections {
			x := &u.auto.Connections[i]
			item(x.ID, x.Name, w.detail(x), stateOfLink(x), "", x)
		}
		if w.at == "new" && w.conn != nil {
			item("new", first(w.conn.x.Name, kindOf(w.conn.x.Kind).name), "Not saved yet", "", "", nil)
		}
		f := c.form(k, 10, y+3, width-24)
		f.buttons(btn{name: "Connection…", icon: "plus", fn: func() {
			w.guard(w.choose)
		}})
		y = f.y + 12
		c.box(10, y, width-24, 1, 0, c.border)
		y += 10
		n := len(u.auto.Requests)
		item("requests", "Web requests", firstIf(n > 0, capital(many(n, "request", "requests"))+", also for buttons", "Any HTTP API as a button"), "", "link", nil)
		api := u.auto.API
		text, state := "Local API, off", ""
		if api.On {
			text, state = "Local API, "+strings.TrimPrefix(api.Address, "http://"), "ok"
			if api.Problem != "" {
				text, state = sentence(api.Problem), "changed"
			}
		}
		item("api", "This app", text, state, "script", nil)
		item("log", "Activity log", "What was done, and when", "", "clock", nil)
		return y + 4
	})
	if refresh {
		c.box(1, h-foot, width-2, 1, 0, c.border)
		f := c.form(k, 12, h-foot+12, width-24)
		f.toggled("Run scheduled refreshes until exit", u.auto.Schedules, func(on bool) { u.task(func() error { return u.a.SetInventorySchedules(on) }) })
	}
}

// lamp is the light of something that runs or has run. Red is for what went
// wrong, amber for what somebody should look at.
func (c canvas) lamp(x, y int, state string) {
	switch state {
	case "ok":
		c.glow(x, y, c.up)
	case "changed", "waiting", "drifted":
		c.glow(x, y, c.warn)
	case "failed":
		c.glow(x, y, c.palette.bad)
	case "running":
		c.glow(x, y, c.accent)
	case "stopped":
		c.dot(x, y, 4, blend(c.panel, c.sub, .8))
	default:
		c.ringDot(x, y)
	}
}

// head is the title of a page with its buttons. It returns its height.
func (a *automationWindow) head(c canvas, w int, title, sub string, warn bool, list ...btn) int {
	k := a.keep("head")
	k.begin()
	f := form{canvas: c, k: k, w: w}
	total := 0
	for _, b := range list {
		total += f.widthOf(b) + 8
	}
	var pages []option
	if x := a.link(); x != nil && works(x.Kind) {
		pages = options("work", firstIf(x.Kind == model.ConnAnsible, "Jobs", "Plans"), "folders", "Sessions", "settings", "Settings")
		total += 14
		for _, p := range pages {
			total += f.textW(p.name) + 22
		}
	}
	tw, _ := c.measure(title, 16, false, 0)
	room := w - 28
	line := 0
	if tw+total+130 > room && total > 0 {
		line = 36
	}
	left := room - firstInt(line == 0, total, 0)
	c.label(14, 9, min(tw+4, left), 22, 16, c.fg, title, font.Medium)
	_, sh := c.measure(sub, 12, false, left)
	c.para(14, 32, left, 12, firstInk(warn, c.warn, c.sub), sub, false)
	at := w - 14 - total + 8
	if line > 0 {
		at = 14
	}
	y := 14
	if line > 0 {
		y = 32 + max(sh, 16) + 8
	}
	if len(pages) > 0 {
		page := first(a.page, "work")
		at += f.switchAt("page", at, y-1, 0, page, pages, func(v string) { a.goTo(a.at, v) }) + 8
	}
	for _, b := range list {
		bw := f.widthOf(b)
		f.press(b, at, y, bw, 29)
		at += bw + 8
	}
	h := 32 + max(sh, 16) + 10 + line
	c.box(1, h, w-2, 1, 0, c.border)
	return h + 1
}

func (w *automationWindow) main(c canvas, width, h int) {
	if w.u.auto.Problem != "" {
		f := c.form(w.keep("problem"), 14, 14, width-28)
		f.warns(sentence(w.u.auto.Problem))
		return
	}
	switch {
	case w.at == "requests":
		w.requests(c, width, h)
	case w.at == "api":
		w.api(c, width, h)
	case w.at == "log":
		w.activity(c, width, h)
	case w.at == "new" && w.conn != nil:
		w.connection(c, nil, width, h)
	default:
		x := w.link()
		if x == nil {
			w.welcome(c, width, h)
			return
		}
		if works(x.Kind) && w.page == "work" {
			w.bench(x).draw(c, w, x, width, h)
			return
		}
		w.connection(c, x, width, h)
	}
}

func (w *automationWindow) kinds(f *form, fn func(kind string)) {
	per := firstInt(f.w >= 690, 3, 2)
	for i := 0; i < len(linkKinds); i += per {
		var cells []cell
		for _, v := range linkKinds[i:min(i+per, len(linkKinds))] {
			cells = append(cells, flex(1, 200, func(f *form) { f.card2(v.name, v.about, func() { fn(v.id) }) }))
		}
		f.gap = 12
		f.row(cells...)
	}
}

// card2 is a large button with a word of explanation.
func (f *form) card2(title, text string, fn func()) {
	y := f.next(74)
	edge, bg := f.border, blend(f.panel, f.base, .3)
	if f.hit(f.id("c:"+title), f.x, y, f.w, 74, "", fn) {
		edge, bg = f.accent, blend(bg, f.fg, .05)
	}
	f.outline(f.x, y, f.w, 74, min(f.radius, 7), bg, edge)
	f.label(f.x+13, y+9, f.w-26, 21, 14, f.fg, title, font.Medium)
	f.para(f.x+13, y+32, f.w-26, 12, f.sub, text, false)
}

func (w *automationWindow) choose() {
	d := w.u.show("Add a connection")
	d.width = 580
	d.no = "Cancel"
	d.body = func(f *form) {
		w.kinds(f, func(kind string) {
			w.u.finish(d)
			w.add(kind)
		})
	}
	d.commit = func() error { return nil }
	d.stay = true
}

func (w *automationWindow) welcome(c canvas, width, h int) {
	k := w.keep("welcome")
	top := w.head(c, width, "Connect a tool", "Tokens go into the vault. Without a server, the same screens use the command-line tools of this computer, or of a session that you choose.", false)
	c.scrolled(k, "body", 1, top, width-2, h-top-1, 14, func(f *form) { w.kinds(f, w.add) })
}

// ---- what programs may do with this one

var apiCalls = [][2]string{
	{"GET /sessions", "Saved sessions"}, {"GET /tabs", "What is open"}, {"POST /tabs", `{"session": "Campus/core-sw-01"} or {"address": "ssh://ops@10.0.0.1"}`}, {"DELETE /tabs/ID", "Closes a tab"},
	{"GET /tabs/ID/output", `The last 200 lines. ?lines=50, or ?since= with the "next" of the last answer`}, {"POST /tabs/ID/send", `{"text": "show clock"}`}, {"POST /tabs/ID/run", `{"command": "show version", "timeout": 30} gives the output`},
	{"POST /tabs/ID/upload", `{"files": ["/tmp/a.cfg"], "folder": "/home/ops"}`}, {"POST /tabs/ID/download", `{"files": ["/var/log/syslog"], "folder": "/tmp"}`},
}

func (w *automationWindow) api(c canvas, width, h int) {
	u, k := w.u, w.keep("page")
	v := u.auto.API
	off := u.isOff("localAPI")
	save := func(x app.APIChange) { u.task(func() error { return u.a.SetLocalAPI(x) }) }
	fresh := func(then func()) {
		fetch(u, u.a.NewAPIToken, func(t string) {
			w.token = t
			if then != nil {
				then()
			}
		})
	}
	top := w.head(c, width, "Local API", "Lets playbooks and scripts on this computer drive the app", false)
	if w.port == "" && v.Port > 0 {
		w.port = digits(v.Port)
	}
	c.scrolled(k, "body", 1, top, width-2, h-top-1, 14, func(f *form) {
		if off {
			f.warns("Turned off by the administrator of this computer.")
			return
		}
		f.toggled("Local API", v.On, func(on bool) {
			if on && !v.Token {
				fresh(func() { save(app.APIChange{On: &on}) })
				return
			}
			save(app.APIChange{On: &on})
		})
		f.note("Off by default. When on, it listens on this computer only and needs a token. Web pages cannot use it.")
		if v.Problem != "" {
			f.warns("It does not listen: " + v.Problem + ".")
		}
		f.head("What programs may do", "Production sessions always ask you first, whatever is allowed here.")
		f.toggled("Open sessions and folders", v.Open, func(on bool) { save(app.APIChange{Open: &on}) })
		f.toggled("Read terminal output", v.Read, func(on bool) { save(app.APIChange{Read: &on}) })
		f.toggled("Send text to a session", v.Send, func(on bool) { save(app.APIChange{Send: &on}) })
		f.toggled("Start file transfers", v.Files, func(on bool) { save(app.APIChange{Files: &on}) })
		f.head("Port and token", "")
		y := f.next(53)
		f.small(f.x, y-1, 90, 18, f.sub, "Port")
		b := f.bind(&w.port, false, opt{mono: true})
		port, err := strconv.Atoi(strings.TrimSpace(w.port))
		change := func() { save(app.APIChange{Port: &port}) }
		f.field(b.ed, f.x, y+22, 84, 31, opt{mono: true, submit: change})
		f.sync(b, &w.port)
		x := f.x + 94
		for _, b := range []btn{
			{name: "Change the port", off: err != nil || port == v.Port || port < 1 || port > 65535, fn: change},
			{name: firstIf(v.Token, "New token…", "Make a token"), fn: func() {
				if v.Token {
					u.confirm("Make a new token?", "The one in use stops working right away.", "New token", func() { fresh(nil) })
				} else {
					fresh(nil)
				}
			}},
		} {
			bw := f.widthOf(b)
			f.press(b, x, y+22, bw, 31)
			x += bw + 8
		}
		if w.token != "" {
			y := f.named("Token. It is shown only this once", 31)
			b := f.bind(&w.token, false, opt{read: true, mono: true})
			f.field(b.ed, f.x, y, f.w-74, 31, opt{mono: true})
			f.press(btn{name: "Copy", pri: true, fn: func() { u.copy(w.token) }}, f.x+f.w-66, y, 66, 31)
		}
		f.fold("How programs use it", w.how, func() { w.how = !w.how })
		if w.how {
			at := first(v.Address, "http://127.0.0.1:"+digits(v.Port)+"/v1")
			f.quote("curl", `curl -H "Authorization: Bearer $TOKEN" `+at+`/tabs/ID/run -d '{"command": "show version"}'`)
			f.table("calls", len(apiCalls), table{rowH: 30}, col{name: "Call", w: 200, mono: true, text: func(i int) string { return apiCalls[i][0] }},
				col{name: "What it takes and gives", fr: 1, dim: true, text: func(i int) string { return apiCalls[i][1] }})
		}
	})
}

// fold is a line that opens what is below it.
func (f *form) fold(name string, open bool, fn func()) {
	y := f.next(22)
	fg := f.sub
	if f.hit(f.id("fold:"+name), f.x, y, f.textW(name)+24, 22, "", fn) {
		fg = f.fg
	}
	f.icon(firstIf(open, "chev", "chevr"), f.x, y+5, 11, fg)
	f.text1(f.x+18, y, f.w, 22, fg, name)
}

// quote shows a text in the terminal font that can be selected.
func (f *form) quote(id, s string) {
	s = strings.TrimRight(strings.ReplaceAll(s, "\r", ""), "\n")
	if s == "" {
		return
	}
	s = expand(s)
	ptr := f.k.ptr("q:" + id)
	*ptr = s
	b := f.bind(ptr, true, opt{read: true, mono: true})
	_, one := f.measure("X", 13, true, 0)
	_, h := f.measure(s, 13, true, f.w-18)
	h = min(max(1, h/max(1, one))*17+14, 420)
	y := f.next(h)
	f.field(b.ed, f.x, y, f.w, h, opt{mono: true})
}

func (w *automationWindow) activity(c canvas, width, h int) {
	u, k := w.u, w.keep("page")
	w.log.load(u, "log", func() ([]app.Activity, error) { return u.a.ActivityLog(1000) })
	top := w.head(c, width, "Activity log", "Local activity from automation tools and the API.", false, btn{name: "Clear activity…", off: len(w.log.value) == 0, fn: func() {
		u.confirmDelete("Clear the activity log?", "This deletes all local automation activity, including entries hidden by the filter. Remote job history is unchanged.", u.a.ClearActivity, func() {
			w.find = ""
			w.log.renew()
		})
	}})
	var list []app.Activity
	for _, a := range w.log.value {
		if w.find == "" || strings.Contains(strings.ToLower(a.Source+" "+a.What+" "+a.Target+" "+a.Result), strings.ToLower(w.find)) {
			list = append(list, a)
		}
	}
	c.scrolled(k, "body", 1, top, width-2, h-top-1, 14, func(f *form) {
		f.text("", &w.find, opt{icon: "search", hint: "Filter", width: 300})
		if w.log.err != "" {
			f.warns(w.log.err)
			return
		}
		none := firstIf(w.log.busy && !w.log.done, "Loading…", firstIf(w.find != "", "Nothing found.", "Nothing has happened yet."))
		cols := []col{
			{name: "When", w: 100, fr: .6, dim: true, text: func(i int) string { return when(list[i].Time) }, by: func(i, j int) int { return list[i].Time.Compare(list[j].Time) }},
			{name: "What", w: 60, fr: 1.4, text: func(i int) string { return list[i].What }, by: byText(func(i int) string { return list[i].What })},
			{name: "By", w: 60, fr: 1, text: func(i int) string { return list[i].Source }, by: byText(func(i int) string { return list[i].Source })},
			{name: "Result", w: 60, fr: 1, dim: true, text: func(i int) string { return first(list[i].Result, "Done") }, by: byText(func(i int) string { return list[i].Result }), ink: func(i int) ink {
				if list[i].Failed {
					return u.palette.bad
				}
				return ink{}
			}},
		}
		// Older versions noted that too.
		if slices.ContainsFunc(list, func(a app.Activity) bool { return a.Target != "" }) {
			cols = slices.Insert(cols, 3, col{name: "Where", w: 60, fr: 1.2, text: func(i int) string { return list[i].Target }, by: byText(func(i int) string { return list[i].Target })})
		}
		f.table("log", len(list), table{height: f.rest(200), fill: true, none: none, sort: sorting{col: -1}, tip: func(i int) string {
			a := list[i]
			return a.Time.Local().Format("Jan 2, 2006, 15:04:05") + "\n" + strings.Trim(a.Target+"\n"+a.Result, "\n")
		}, menu: func(i int) {
			a := list[i]
			u.openMenu(entry{name: "Copy", icon: "copy", run: func() {
				u.copy(strings.Join([]string{a.Time.Local().Format(time.DateTime), a.Source, a.What, a.Target, a.Result}, "\t"))
			}})
		}},
			cols...)
	})
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
