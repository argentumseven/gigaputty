package desktop

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// Running playbooks and plans.

// ran keeps what a run printed so far. Runs are in memory only.
func (u *UI) ran(r app.Run) {
	for i, x := range u.runs {
		if x.ID != r.ID {
			continue
		}
		if r.Add = x.Add + r.Add; len(r.Add) > 4<<20 {
			r.Add = r.Add[len(r.Add)-4<<20:]
			if i := strings.IndexByte(r.Add, '\n'); i >= 0 {
				r.Add = r.Add[i+1:]
			}
		}
		u.runs[i] = &r
		if x.State == "running" && r.State != "running" {
			if w := u.automated; w != nil {
				for _, b := range w.works {
					if b.link == r.Link {
						b.ended()
					}
				}
			} else {
				u.say(r.Name+": "+first(r.Note, map[string]string{"ok": "done", "changed": "done"}[r.State], r.State), r.State == "failed")
			}
		}
		return
	}
	u.runs = append([]*app.Run{&r}, u.runs[:min(len(u.runs), 39)]...)
}

// workbench is what the jobs or plans of a connection show.
type workbench struct {
	link      string
	ansible   bool
	templates loader[[]automation.Template]
	spaces    loader[[]automation.Workspace]
	template  loader[*automation.TemplateDetail]
	plan      loader[*automation.Plan]
	past      loader[[]automation.Past]
	detail    loader[*automation.Detail]
	id        string
	paper     *paper

	launch launch
	typed  string
	acting bool

	lastLive     string
	pick, view   string
	at, atRun    string // host or resource
	find         string
	open         map[string]bool
	list, form   *keep
	side, report *keep
}

func (w *automationWindow) bench(x *app.ConnectionView) *workbench {
	b := w.works[x.ID]
	if b == nil {
		b = &workbench{link: x.ID, ansible: x.Kind == model.ConnAnsible, open: map[string]bool{}, list: newKeep(), form: newKeep(), side: newKeep(), report: newKeep(), paper: w.u.newPaper("automation", "network-common")}
		w.works[x.ID] = b
	}
	return b
}

// ended loads again what a run has changed.
func (b *workbench) ended() {
	b.templates.again()
	b.spaces.again()
	b.plan.renew()
	b.past.again()
	b.detail.again()
}

func (b *workbench) live(u *UI, key string) *app.Run {
	for _, r := range u.runs {
		if r.Link == b.link && r.Key == key {
			return r
		}
	}
	return nil
}

type workItem struct {
	id, name, state, text, url string
	at                         time.Time
}

func (b *workbench) items() []workItem {
	var out []workItem
	for _, t := range b.templates.value {
		out = append(out, workItem{t.ID, t.Name, t.State, t.Text, t.URL, t.At})
	}
	for _, t := range b.spaces.value {
		out = append(out, workItem{t.ID, t.Name, t.State, t.Text, t.URL, t.At})
	}
	return out
}

func (b *workbench) select1(id string) {
	if b.id != id {
		b.id, b.pick, b.view, b.at, b.find, b.typed = id, "", "", "", "", ""
		b.open = map[string]bool{}
		b.launch = launch{}
	}
}

func (b *workbench) draw(c canvas, w *automationWindow, x *app.ConnectionView, width, h int) {
	u := w.u
	id := x.ID
	key := strings.Join([]string{x.URL, x.Org, x.Dir, x.On, x.Tool, x.Inventory}, "\n")
	busy, problem := false, ""
	if b.ansible {
		b.templates.load(u, key, func() ([]automation.Template, error) { return u.a.Templates(id) })
		busy, problem = !b.templates.done, b.templates.err
	} else {
		b.spaces.load(u, key, func() ([]automation.Workspace, error) { return u.a.Workspaces(id) })
		busy, problem = !b.spaces.done, b.spaces.err
	}
	items := b.items()
	at := slices.IndexFunc(items, func(i workItem) bool { return i.id == b.id })
	if at < 0 && len(items) > 0 {
		at = 0
		b.select1(items[0].id)
	}
	var now workItem
	if at >= 0 {
		now = items[at]
	}
	run := b.live(u, b.id)
	running := run != nil && run.State == "running"
	var list []btn
	if url := first(now.url, x.URL); url != "" {
		list = append(list, btn{name: "Open in browser", fn: func() { u.OpenURL(url) }})
	}
	if !b.ansible {
		list = append(list, btn{name: "Start a plan", pri: true, off: at < 0 || running || b.acting, fn: func() { b.act(u, func() error { _, err := u.a.StartPlan(id, now.id, now.name); return err }) }})
	}
	top := w.head(c, width, x.Name, kindOf(x.Kind).sub, false, list...)
	half := min(max(190, (h-top)*46/100), 430)
	lw := min(320, width*36/100)
	// The list
	b.list.begin()
	if len(items) == 0 {
		none := firstIf(b.ansible, firstIf(x.URL != "", "There are no job templates that you may use.", "There are no playbooks in this folder."), firstIf(x.URL != "", "This organization has no workspaces that you may see.", "There is no configuration in this folder."))
		f := c.form(b.list, 14, top+14, width-28)
		if problem != "" {
			f.warns(problem)
		} else {
			f.note(firstIf(busy, "Loading…", none))
		}
		if !busy {
			f.buttons(btn{name: "Try again", fn: func() { b.templates.again(); b.spaces.again() }})
		}
		return
	}
	c.list(b.list.scroll("items"), 1, top, lw, half, len(items), func(c canvas, i int) int {
		v := items[i]
		state := v.state
		if r := b.live(u, v.id); r != nil && r.State == "running" {
			state = "running"
		}
		text := v.text
		if when := ago(v.at); when != "" && v.state != "waiting" {
			text = strings.Trim(text+", "+when, ", ")
		}
		c.workRow(b.list.id+v.id, lw-8, state, v.name, text, c.sub, v.id == b.id, func() { b.select1(v.id) })
		return 35
	})
	c.box(lw, top, 1, half, 0, c.border)
	c.box(1, top+half, width-2, 1, 0, c.border)
	fw := width - lw - 2
	c.scrolled(b.form, "form", lw+1, top, fw, half, 14, func(f *form) {
		if b.ansible {
			b.launchForm(f, w, x, items[at], running)
		} else {
			b.planForm(f, w, x, items[at], run)
		}
	})
	b.runView(c, w, x, now, run, 1, top+half+1, width-2, h-top-half-2)
}

// workRow is a line of a list with a state, a name and a word at the right.
func (c canvas) workRow(id string, w int, state, name, text string, col ink, on bool, fn func()) {
	if c.hit(id, 5, 3, w-8, 31, name, fn) || on {
		c.box(5, 3, w-8, 31, min(c.radius, 6), firstInk(on, c.active, c.hover))
	}
	c.lamp(18, 19, state)
	tw := 0
	if text != "" {
		tw, _ = c.measure(text, 12, false, 0)
		tw = min(tw+3, w/2)
		c.small(w-14-tw, 3, tw, 31, col, text)
	}
	c.text(32, 3, w-32-14-tw-8, 31, c.fg, name)
}

func (b *workbench) act(u *UI, fn func() error) {
	b.acting = true
	go func() {
		err := fn()
		u.post(func() {
			b.acting = false
			u.problem(err)
			b.pick = ""
			if err == nil {
				b.plan.again()
				b.spaces.again()
			}
		})
	}()
}

// ---- Ansible

func sameName(a, b string) bool { return a != "" && strings.EqualFold(a, b) }
func fitsHost(s model.Session, h automation.Known) bool {
	return sameName(s.Name, h.Name) || sameName(s.Host, h.Name) || sameName(s.Host, h.Addr)
}

// sessionOf is the session of a host, one that is open if there is one.
func (u *UI) sessionOf(h automation.Known) (s model.Session, open bool, ok bool) {
	for _, t := range u.tabs {
		if t.info.State == "open" && fitsHost(t.info.Session, h) {
			return t.info.Session, true, true
		}
	}
	for _, s := range u.state.Sessions {
		if fitsHost(s, h) {
			return s, false, true
		}
	}
	return s, false, false
}

// openOr shows the terminal of a session, or connects.
func (u *UI) openOr(s model.Session) {
	if t := u.openTab(s); t != nil {
		u.focusOn(t)
		return
	}
	u.launch(s, false)
}

type launch struct {
	for_             *automation.TemplateDetail
	on               []string
	all, live, plain bool // live = changes things, plain = no differences
	answers          map[string]*string
	starting         bool
}

func (b *workbench) launchForm(f *form, w *automationWindow, x *app.ConnectionView, now workItem, running bool) {
	u, link := w.u, x.ID
	b.template.load(u, now.id, func() (*automation.TemplateDetail, error) { return u.a.Template(link, now.id) })
	f.label(f.x, f.next(21), f.w, 21, 15, f.fg, now.name, font.Medium)
	d, l := b.template.value, &b.launch
	if d == nil {
		if b.template.err != "" {
			f.warns(b.template.err)
			f.buttons(btn{name: "Try again", fn: b.template.again})
		} else {
			f.note("Loading…")
		}
		return
	}
	if about := strings.Trim(d.About+", "+firstIf(d.Playbook != d.Name, d.Playbook, ""), ", "); about != "" {
		f.gap = 3
		f.note(about)
		f.gap = 14
	}
	var open []model.Session
	for _, t := range u.tabs {
		if t.info.State == "open" && !t.blank && t.info.Session.Protocol != "local" && t.info.Session.Protocol != "serial" {
			open = append(open, t.info.Session)
		}
	}
	slices.SortFunc(open, func(a, b model.Session) int { return natural(a.Name, b.Name) })
	hosts := d.Hosts
	if len(hosts) == 0 { // the names of the sessions have to do
		for _, s := range open {
			hosts = append(hosts, automation.Known{Name: s.Name, Addr: s.Host})
		}
	}
	if l.for_ != d {
		*l = launch{for_: d, answers: map[string]*string{}}
		for _, s := range open {
			for _, h := range hosts {
				if fitsHost(s, h) && !slices.Contains(l.on, h.Name) {
					l.on = append(l.on, h.Name)
					break
				}
			}
		}
		for _, q := range d.Questions {
			v := q.Default
			if v == "" && q.Kind == "choice" && q.Required && len(q.Choices) > 0 {
				v = q.Choices[0]
			}
			l.answers[q.Variable] = &v
		}
	}
	known := func(name string) automation.Known {
		for _, h := range hosts {
			if h.Name == name {
				return h
			}
		}
		return automation.Known{Name: name}
	}
	everywhere := l.all || !d.Limit
	f.caption("Run on")
	if d.Limit {
		var chips []chip
		if l.all {
			chips = append(chips, chip{name: "All hosts of the inventory" + firstIf(len(hosts) > 0, ", "+digits(len(hosts)), ""), drop: func() { l.all = false }})
		} else {
			for i, h := range l.on {
				s, isOpen, _ := u.sessionOf(known(h))
				chips = append(chips, chip{name: h, state: firstIf(isOpen, "ok", "-"), prod: s.Production, drop: func() { l.on = slices.Delete(l.on, i, i+1) }})
			}
			chips = append(chips, chip{name: "Host", add: func() {
				var items []entry
				for _, h := range hosts {
					if !slices.Contains(l.on, h.Name) {
						items = append(items, entry{name: h.Name, note: firstIf(h.Addr != h.Name, h.Addr, ""), run: func() { l.on = append(l.on, h.Name) }})
					}
				}
				u.openMenu(append(items, ruleLine, entry{name: "All hosts of the inventory", run: func() { l.all = true }})...)
			}})
		}
		f.chips(chips)
		var missing []string
		for _, s := range open {
			if len(d.Hosts) > 0 && !l.all && !slices.ContainsFunc(hosts, func(h automation.Known) bool { return fitsHost(s, h) }) {
				missing = append(missing, first(s.Name, s.Host))
			}
		}
		if n := len(missing); n > 0 {
			f.note("Not in the inventory: " + strings.Join(missing[:min(n, 4)], ", ") + firstIf(n > 4, " …", ""))
		}
	} else {
		f.plain(first(d.Always, "Every host of the template") + ".")
		f.note("The template does not let you choose. That takes “Prompt on launch” at its limit in the controller.")
	}
	lacking := ""
	for _, q := range d.Questions {
		p := l.answers[q.Variable]
		if q.Required && *p == "" && lacking == "" {
			lacking = q.Label
		}
		label := q.Label + firstIf(q.Required, "", ", optional")
		switch q.Kind {
		case "choice":
			var opts []option
			if !q.Required {
				opts = options("", "None")
			}
			for _, v := range q.Choices {
				opts = append(opts, option{value: v, name: v})
			}
			f.pick(label, p, opts)
		case "choices":
			f.caption(label)
			var list []btn
			have := strings.FieldsFunc(*p, func(r rune) bool { return r == '\n' })
			for _, v := range q.Choices {
				on := slices.Contains(have, v)
				list = append(list, btn{name: v, pri: on, fn: func() {
					if on {
						have = slices.DeleteFunc(have, func(s string) bool { return s == v })
					} else {
						have = append(have, v)
					}
					*p = strings.Join(have, "\n")
				}})
			}
			f.buttons(list...)
		case "area":
			f.area(label, p, 70)
		default:
			f.text(label, p, opt{mono: true, secret: q.Kind == "password"})
		}
		if q.About != "" {
			f.gap = 4
			f.small(f.x, f.next(17), f.w, 17, f.sub, q.About)
			f.gap = 14
		}
	}
	dry := d.Checks || !l.live && d.DryRun
	switch {
	case d.Checks:
		f.plain("Always a dry run, changes nothing.")
	case d.DryRun:
		f.toggled("Dry run, change nothing", !l.live, func(on bool) { l.live = !on })
	default:
		f.warns("This template cannot make a dry run.")
	}
	if d.Diff {
		f.toggled("Show differences", !l.plain, func(on bool) { l.plain = !on })
	}
	targets := l.on
	if everywhere {
		targets = nil
		for _, h := range hosts {
			targets = append(targets, h.Name)
		}
	}
	var production []string
	for _, n := range targets {
		if s, _, ok := u.sessionOf(known(n)); ok && s.Production {
			production = append(production, n)
		}
	}
	start := func() {
		l.starting = true
		b.pick, b.view = "", ""
		answers := map[string]string{}
		for k, p := range l.answers {
			answers[k] = *p
		}
		o := automation.Launch{Template: now.id, Hosts: slices.Clone(l.on), All: everywhere, DryRun: dry, Diff: d.Diff && !l.plain, Answers: answers}
		if everywhere {
			o.Hosts = nil
		}
		go func() {
			_, err := u.a.RunTemplate(link, now.name, o)
			u.post(func() { l.starting = false; u.problem(err) })
		}()
	}
	why := ""
	switch {
	case running:
		why = "It is running"
	case lacking != "":
		why = lacking + " is needed"
	case !everywhere && len(l.on) == 0:
		why = "Open a session, or choose a host above"
	}
	say := why
	if why == "" {
		switch {
		case dry:
			say = "Nothing is changed on the devices"
		case len(production) > 0:
			say = many(len(production), "is production", "are production") + ", so you confirm first"
			say = strings.Replace(say, "one is", "One is", 1)
		case everywhere:
			say = "You confirm first"
		}
	}
	n := firstIf(everywhere, "all hosts", many(len(l.on), "host", "hosts"))
	name := firstIf(dry, "Dry run", "Run")
	if everywhere || len(l.on) > 0 {
		name += " on " + n
	}
	b2 := btn{name: name, pri: true, why: why, off: l.starting, fn: func() {
		if dry || len(production) == 0 && !everywhere {
			start()
			return
		}
		text := "It changes " + strings.Join(l.on, ", ")
		if everywhere {
			text = "It changes " + firstIf(d.Limit, "all hosts of the inventory", first(d.Always, "every host of the template"))
		}
		text += "."
		if m := len(production); m > 0 {
			text += "\nProduction: " + strings.Join(production[:min(m, 12)], ", ") + firstIf(m > 12, " …", "")
		}
		q := u.confirm("Run "+now.name+"?", text, "Run", start)
		q.danger = len(production) > 0
	}}
	y := f.next(29)
	bw := f.widthOf(b2)
	f.press(b2, f.x, y, bw, 29)
	f.small(f.x+bw+12, y, f.w-bw-12, 29, f.sub, say)
}

type chip struct {
	name, state string
	prod        bool
	drop, add   func()
}

// chips are what was chosen, each with a cross to leave it out.
func (f *form) chips(list []chip) {
	y := f.next(27)
	x := f.x
	for i, v := range list {
		w := f.textW(v.name) + 24
		if v.add != nil {
			w += 18
		} else {
			w += 20
		}
		if v.state != "" {
			w += 15
		}
		if v.prod {
			w += 38
		}
		w = min(w, f.w)
		if x+w > f.x+f.w && x > f.x {
			x = f.x
			y += 33
			f.y = y + 27
		}
		if v.add != nil {
			f.press(btn{name: v.name, icon: "plus", fn: v.add}, x, y, w, 27)
			x += w + 6
			continue
		}
		f.outline(x, y, w, 27, 13, f.base, f.border)
		at := x + 12
		if v.state != "" {
			f.lamp(at+2, y+13, strings.Trim(v.state, "-"))
			at += 15
		}
		f.text1(at, y, x+w-24-at, 27, f.fg, v.name)
		if v.prod {
			f.label(x+w-62, y, 40, 27, 11, f.canvas.bad, "PROD", font.Bold)
		}
		f.tool(f.id("drop"+digits(i)), x+w-23, y+4, 19, "x", "Leave it out", false, v.drop)
		x += w + 6
	}
}

// ---- Terraform

func (b *workbench) planForm(f *form, w *automationWindow, x *app.ConnectionView, now workItem, run *app.Run) {
	u, link := w.u, x.ID
	b.plan.load(u, now.id, func() (*automation.Plan, error) { return u.a.Plan(link, now.id) })
	f.label(f.x, f.next(21), f.w, 21, 15, f.fg, now.name, font.Medium)
	p := b.plan.value
	switch {
	case run != nil && run.State == "running":
		f.note(run.Name + " is running.")
		return
	case b.plan.err != "":
		f.warns(b.plan.err)
		f.buttons(btn{name: "Try again", fn: b.plan.again})
		return
	case p == nil:
		f.note("Loading…")
		return
	}
	// What the latest run left undone.
	var last *automation.Report
	if b.pick == "" && b.detail.value != nil {
		last = b.detail.value.Report
	}
	left, made := false, 0
	if last != nil && last.Applied {
		for _, c := range last.Changes {
			left = left || c.State == "failed" || c.State == "unfinished" || c.State == "not made"
			if c.State == "done" {
				made++
			}
		}
	}
	sum := p.Add + p.Change + p.Destroy + p.Import
	switch {
	case left:
		f.strongLine(digits(made) + " of " + digits(len(last.Changes)) + " changes were made")
	case p.Known && sum > 0:
		y, x := f.next(22), f.x
		put := func(n int, word string, col ink) {
			if n == 0 {
				col = f.sub
			}
			s := digits(n) + " " + word
			w, _ := f.measure(s, 15, false, 0)
			f.label(x, y, w+4, 22, 15, col, s, font.Medium)
			x += w + 22
		}
		if p.Import > 0 {
			put(p.Import, "to import", f.accent)
		}
		put(p.Add, "to add", f.up)
		put(p.Change, "to change", f.warn)
		put(p.Destroy, "to destroy", f.canvas.bad)
	default:
		f.strongLine(sentence(first(p.Text, "No plan yet")))
	}
	if !p.Apply {
		switch {
		case left:
			f.note(capital(inShort(last)) + ". Start a plan to see what is left to do.")
		case p.Known && p.Text != "" && p.Add+p.Change+p.Destroy > 0:
			f.note(sentence(p.Text))
		case p.Run == "" && p.Output == "":
			f.note("Start a plan to see what would change. It is not applied by itself.")
		}
		return
	}
	strict := p.Destroy > 0 || !p.Known
	ready := !strict || strings.TrimSpace(b.typed) == now.name
	if strict {
		f.text(firstIf(p.Destroy > 0, "Type the workspace name to apply. This plan destroys something", "Type the workspace name to apply. The server does not say what the plan changes"), &b.typed, opt{mono: true, hint: now.name, submit: func() {}})
	}
	apply := func() {
		typed, run := b.typed, p.Run
		b.act(u, func() error { _, err := u.a.ApplyPlan(link, now.id, now.name, run, typed); return err })
	}
	list := []btn{{name: "Apply plan", pri: true, alarm: p.Destroy > 0, off: b.acting, why: firstIf(ready, "", "Type the name of the workspace first"), fn: func() {
		if strict { // the name was typed
			apply()
			return
		}
		u.confirm("Apply the plan to "+now.name+"?", digits(p.Add)+" to add, "+digits(p.Change)+" to change, nothing to destroy.", "Apply plan", apply)
	}}}
	if p.Discard {
		list = append(list, btn{name: "Discard", off: b.acting, fn: func() {
			run := p.Run
			b.act(u, func() error { return u.a.DiscardPlan(link, now.id, now.name, run) })
		}})
	}
	f.buttons(list...)
}

// ---- what a run did

func (b *workbench) runView(c canvas, w *automationWindow, x *app.ConnectionView, now workItem, live *app.Run, left, top, width, h int) {
	u, link, key := w.u, x.ID, now.id
	server := x.URL != ""
	liveID := ""
	if live != nil {
		liveID = live.ID
	}
	if b.lastLive != link+key+liveID { // another run has begun
		b.lastLive, b.pick, b.view = link+key+liveID, "", ""
	}
	b.past.load(u, key, func() ([]automation.Past, error) { return u.a.PastRuns(link, key) })
	running := live != nil && live.State == "running"
	mine := ""
	if live != nil {
		mine = first(live.Remote, live.ID)
	}
	there := func(id string) *automation.Past {
		for i := range b.past.value {
			if b.past.value[i].ID == id {
				return &b.past.value[i]
			}
		}
		return nil
	}
	id := b.pick
	if id == "" {
		if live != nil && (running || there(mine) == nil) {
			id = mine
		} else if len(b.past.value) > 0 {
			id = b.past.value[0].ID
		}
	}
	watching := running && id == mine
	past := there(id)
	var d *automation.Detail
	if id != "" && !watching {
		b.detail.load(u, key+"\n"+id, func() (*automation.Detail, error) { return u.a.RunDetail(link, key, id) })
		d = b.detail.value
	}
	text := ""
	var r *automation.Report
	if d != nil {
		text, r = d.Output, d.Report
	}
	if text == "" && live != nil && id == mine {
		text = live.Add
	}
	if b.atRun != id {
		b.atRun, b.at, b.find, b.open = id, "", "", map[string]bool{}
	}
	var values []automation.Output
	if !b.ansible && b.plan.value != nil {
		values = b.plan.value.Outputs
	}
	has := r != nil && (len(r.Hosts) > 0 || len(r.Changes) > 0 || len(r.Problems) > 0)
	var pages []option
	if has || watching {
		pages = append(pages, option{value: "res", name: firstIf(b.ansible, "Results", "Changes")})
	}
	if len(values) > 0 {
		pages = append(pages, option{value: "val", name: "Values"})
	}
	pages = append(pages, option{value: "log", name: "Log"})
	view := b.view
	if !slices.ContainsFunc(pages, func(o option) bool { return o.value == view }) {
		view = firstIf(watching || !has, "log", "res")
	}
	// The line above it.
	k := b.report
	k.begin()
	const barH = 45
	f := c.form(k, left+12, top, width-24)
	c.gradient(left, top, width, barH-1, 0, surface{blend(c.panel, c.base, .25), blend(c.panel, c.base, .25)})
	c.box(left, top+barH-1, width, 1, 0, c.border)
	at, y := left+width-12, top+8
	right := func(b btn) {
		w := f.widthOf(b)
		at -= w
		f.press(b, at, y, w, 28)
		at -= 7
	}
	report := func(whole bool) string { return b.asText(r, whole) }
	if text != "" && !watching {
		right(btn{name: "Save as…", fn: func() {
			name := regexp.MustCompile(`[^\w.-]+`).ReplaceAllString(now.name, "-")
			if past != nil && !past.At.IsZero() {
				name += past.At.Local().Format("-2006-01-02-1504")
			}
			name += ".txt"
			u.picker("Export the run as readable text", name, false, false, true, func(p []string) {
				if len(p) == 0 {
					return
				}
				body := now.name
				if past != nil {
					body += ", " + pastLabel(past, server)
				}
				body += "\n\n"
				if has {
					body += report(true) + "\n\n"
				}
				u.task(func() error {
					err := u.a.SaveText(p[0], body+text+"\n")
					if err == nil {
						u.post(func() { u.toast("Saved in " + p[0]) })
					}
					return err
				})
			})
		}})
	}
	if text != "" || view == "val" {
		right(btn{name: "Copy", fn: func() {
			switch {
			case view == "val":
				var l []string
				for _, v := range values {
					if !v.Secret {
						l = append(l, v.Name+" = "+v.Value)
					}
				}
				u.copy(strings.Join(l, "\n"))
			case view == "res" && has:
				u.copy(report(false))
			default:
				u.copy(text)
			}
		}})
	}
	if len(pages) > 1 {
		total := 6
		for _, p := range pages {
			total += f.textW(p.name) + 22
		}
		at -= total
		f.switchAt("view", at, y-1, 0, view, pages, func(v string) { b.view = v })
		at -= 7
	}
	if watching {
		right(btn{name: "Stop", fn: func() { u.a.StopJob(live.ID) }})
	} else if b.detail.err != "" || past != nil && past.State == "running" {
		right(btn{name: "Load again", fn: func() { b.past.again(); b.detail.again() }})
	}
	var opts []option
	for i := range b.past.value {
		p := &b.past.value[i]
		opts = append(opts, option{value: p.ID, name: pastLabel(p, server)})
	}
	if id != "" && past == nil {
		opts = append([]option{{value: id, name: firstIf(watching, "Now", "Just now")}}, opts...)
	}
	x0 := left + 12
	if len(opts) > 0 {
		dw := min(320, max(150, (at-x0)*55/100))
		f.dropdown("run", x0, top+7, dw, id, opts, func(v string) { b.pick, b.view = v, "" })
		x0 += dw + 12
	} else {
		f.strong(x0, top, at-x0, barH-1, f.fg, "Runs")
		x0 += f.textW("Runs") + 14
	}
	var note []string
	col := c.sub
	if watching {
		note = append(note, live.Note, spent(time.Since(live.Start)))
		c.wakeAt(c.gtx.Now.Add(time.Second))
	} else if past != nil || live != nil && id == mine {
		say := inShort(r)
		var took time.Duration
		state := ""
		if past != nil {
			say = first(say, past.Text)
			took, state = time.Duration(past.Seconds*float64(time.Second)), past.State
		} else {
			say = first(say, live.Note)
			took, state = live.End.Sub(live.Start), live.State
		}
		note = append(note, say)
		if took > 0 {
			note = append(note, spent(took))
		}
		if state == "failed" {
			col = c.palette.bad
		}
	}
	c.small(x0, top, at-x0, barH-1, col, sentence(strings.Trim(strings.Join(slices.DeleteFunc(note, func(s string) bool { return s == "" }), ", "), ", ")))
	// And the rest.
	top += barH
	h -= barH
	say := func(s string, col ink) { c.para(left+14, top+12, width-28, 13, col, s, false) }
	switch {
	case view == "val":
		b.values(c, w, values, left, top, width, h)
	case b.detail.err != "" && !watching && id != "":
		say(b.detail.err, c.warn)
	case view == "res" && !has:
		say("This is here when the run has ended.", c.sub)
	case view == "res" && len(r.Hosts) > 0:
		b.hosts(c, w, r, server, running, left, top, width, h)
	case view == "res":
		b.changes(c, r, left, top, width, h)
	case text != "":
		b.paper.draw(c, left, top, width, h, text, watching)
	default:
		switch {
		case watching:
			say("Waiting for output…", c.sub)
		case id != "" && !b.detail.done || id == "" && !b.past.done:
			say("Loading…", c.sub)
		case id != "":
			say("It printed nothing.", c.sub)
		case b.past.err != "":
			say(b.past.err, c.warn)
		default:
			say(firstIf(b.ansible, "What a run does and prints appears here.", "What a plan changes appears here."), c.sub)
		}
	}
}

func pastLabel(p *automation.Past, server bool) string {
	kind := p.Kind
	if len(kind) > 4 && strings.HasPrefix(strings.ToLower(p.Text), kind[:4]) || strings.Contains(strings.ToLower(p.Text), kind) {
		kind = "" // "Applied" says it
	}
	l := []string{first(ago(p.At), "not started"), kind, p.Text}
	if p.By != "" {
		l = append(l, "by "+p.By)
	}
	if server {
		l = append(l, firstIf(strings.Trim(p.ID, "0123456789") == "", "job ", "")+p.ID)
	}
	return capital(strings.Join(slices.DeleteFunc(l, func(s string) bool { return s == "" }), ", "))
}

// spent tells how long something took.
func spent(d time.Duration) string {
	s := int(d.Seconds() + .5)
	switch {
	case s < 1:
		return "under a second"
	case s < 90:
		return digits(s) + firstIf(s == 1, " second", " seconds")
	case s < 5400:
		return digits(s/60) + " min " + digits(s%60) + " s"
	}
	return digits(s/3600) + " h " + digits(s%3600/60) + " min"
}
