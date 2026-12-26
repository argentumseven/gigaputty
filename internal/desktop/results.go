package desktop

import (
	"fmt"
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// What a run did: by device for Ansible, by resource for Terraform.

var stepWords = map[string]string{"ok": "OK", "changed": "Changed", "failed": "Failed", "ignored": "Failed, ignored", "skipped": "Skipped", "unreachable": "Not reached"}
var stepStates = map[string]string{"unreachable": "failed", "skipped": "", "ignored": "", "done": "ok", "unfinished": "changed", "planned": "", "not made": ""}

type doingWord struct{ action, plan, done string }

var doing = []doingWord{{"create", "To add", "Added"}, {"update", "To change", "Changed"}, {"delete", "To destroy", "Destroyed"}, {"replace", "To replace", "Replaced"}, {"read", "To read", "Read"}, {"import", "To import", "Imported"}, {"move", "To move", "Moved"}, {"forget", "To forget", "Forgotten"}}

func stateOf(s string) string {
	if v, ok := stepStates[s]; ok {
		return v
	}
	return s
}

func planned(c automation.Change) string {
	for _, d := range doing {
		if d.action == c.Action {
			return d.plan
		}
	}
	return c.Action
}

func doingOf(c automation.Change) string {
	switch c.State {
	case "planned":
		return planned(c)
	case "done":
		for _, d := range doing {
			if d.action == c.Action {
				return d.done
			}
		}
		return c.Action
	case "failed":
		return "Failed"
	case "unfinished":
		return "Not finished"
	case "not made":
		return "Not made"
	}
	return c.State
}

func wordOfHost(h automation.HostResult) string {
	if h.State == "changed" && h.Changed > 0 {
		return digits(h.Changed) + " changed"
	}
	return first(stepWords[h.State], h.State)
}

func (c canvas) stepInk(state string) ink {
	switch state {
	case "ok":
		return c.up
	case "changed":
		return c.warn
	case "failed", "unreachable":
		return c.palette.bad
	}
	return c.sub
}

// inShort is a run in a few words.
func inShort(r *automation.Report) string {
	if r == nil {
		return ""
	}
	var out []string
	add := func(n int, word string) {
		if n > 0 {
			out = append(out, digits(n)+" "+word)
		}
	}
	if len(r.Hosts) > 0 {
		for _, v := range [][2]string{{"unreachable", "not reached"}, {"failed", "failed"}, {"changed", "changed"}, {"ok", "OK"}, {"skipped", "skipped"}} {
			n := 0
			for _, h := range r.Hosts {
				if h.State == v[0] {
					n++
				}
			}
			add(n, v[1])
		}
		return strings.Join(out, ", ")
	}
	count := func(fn func(c automation.Change) bool) (n int) {
		for _, c := range r.Changes {
			if fn(c) {
				n++
			}
		}
		return n
	}
	if r.Applied {
		add(count(func(c automation.Change) bool { return c.State == "failed" }), "failed")
		add(count(func(c automation.Change) bool { return c.State == "unfinished" }), "not finished")
		add(count(func(c automation.Change) bool { return c.State == "not made" }), "not made")
	}
	for _, d := range doing {
		add(count(func(c automation.Change) bool { return c.Action == d.action && (!r.Applied || c.State == "done") }), strings.ToLower(firstIf(r.Applied, d.done, d.plan)))
	}
	return strings.Join(out, ", ")
}

// ---- as text, to copy and to save

func inset(s, by string) string {
	return by + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n"+by)
}

func stepText(s automation.Step, by string) string {
	l := []string{by + s.Name + ": " + first(stepWords[s.State], s.State)}
	if s.Hidden {
		l = append(l, by+"  Hidden by the playbook (no_log)")
	}
	for _, x := range s.Sent {
		l = append(l, inset("> "+x, by+"  "))
	}
	for _, x := range []string{s.Message, s.Diff, s.Output, s.Errors} {
		if x != "" {
			l = append(l, inset(x, by+"  "))
		}
	}
	for _, x := range s.Items {
		l = append(l, stepText(x, by+"  "))
	}
	return strings.Join(l, "\n")
}

func hostText(h automation.HostResult) string {
	l := []string{h.Name + ": " + wordOfHost(h)}
	for _, s := range h.Steps {
		l = append(l, stepText(s, "  "))
	}
	return strings.Join(l, "\n")
}

func problemText(p automation.Problem) string {
	l := []string{firstIf(p.Warning, "Warning: ", "Error: ") + p.Summary, p.Detail, p.Where, p.Code}
	return strings.Join(slices.DeleteFunc(l, func(s string) bool { return s == "" }), "\n")
}

func valueOf(p *string, none string) string {
	if p == nil {
		return none
	}
	return *p
}

func changeText(c automation.Change) string {
	l := []string{c.Address + ": " + doingOf(c)}
	for _, p := range c.Problems {
		l = append(l, inset(problemText(p), "  "))
	}
	for _, a := range c.Attributes {
		v := "sensitive"
		if !a.Secret {
			v = valueOf(a.Before, "–") + " → " + firstIf(a.Unknown, "known after the apply", valueOf(a.After, "–"))
		}
		l = append(l, "  "+a.Name+": "+v)
	}
	return strings.Join(l, "\n")
}

// asText is what is on the screen, or everything.
func (b *workbench) asText(r *automation.Report, whole bool) string {
	if r == nil {
		return ""
	}
	var l []string
	if !whole {
		if h := b.hostOf(r); h != nil {
			return hostText(*h)
		}
		if c := b.changeOf(r); c != nil {
			return changeText(*c)
		}
	}
	for _, p := range r.Problems {
		l = append(l, problemText(p))
	}
	if whole {
		for _, h := range r.Hosts {
			l = append(l, hostText(h))
		}
		for _, c := range r.Changes {
			l = append(l, changeText(c))
		}
		l = append(l, r.Notes...)
	}
	return strings.Join(l, "\n\n")
}

// ---- hosts and their steps

func (b *workbench) hostOf(r *automation.Report) *automation.HostResult {
	for i := range r.Hosts {
		if r.Hosts[i].Name == b.at {
			return &r.Hosts[i]
		}
	}
	if len(r.Hosts) > 0 {
		return &r.Hosts[0]
	}
	return nil
}

// sideList are the hosts or resources of a run, with a filter when there are
// many. It returns the width that it took.
func (b *workbench) sideList(c canvas, what string, x, y, w, h, n int, notes []string, name func(i int) string, row func(c canvas, i int)) {
	k := b.side
	k.begin()
	top := y
	c.gradient(x, y, w, h, 0, surface{blend(c.panel, c.base, .35), blend(c.panel, c.base, .35)})
	if n > 12 {
		f := c.form(k, x+8, y+8, w-16)
		e := f.bind(&b.find, false, opt{})
		f.field(e.ed, x+8, y+8, w-16, 29, opt{icon: "search", hint: "Find in " + what})
		f.sync(e, &b.find)
		top += 42
	}
	var shown []int
	for i := range n {
		if b.find == "" || n <= 12 || strings.Contains(strings.ToLower(name(i)), strings.ToLower(b.find)) {
			shown = append(shown, i)
		}
	}
	c.list(k.scroll("side"), x, top, w, h-(top-y), len(shown)+1, func(c canvas, i int) int {
		if i < len(shown) {
			row(c, shown[i])
			return 35
		}
		at := 8
		if len(shown) == 0 {
			at += c.para(12, at, w-24, 12, c.sub, "Nothing here has this in its name.", false) + 8
		}
		for _, s := range notes {
			at += c.para(12, at, w-24, 12, c.sub, s, false) + 8
		}
		return at
	})
	c.box(x+w, y, 1, h, 0, c.border)
}

func shownStep(s automation.Step) bool {
	return s.State == "failed" || s.State == "unreachable" || s.Diff != ""
}

func stopped(state string) bool { return state == "failed" || state == "unreachable" }

func (b *workbench) hosts(c canvas, w *automationWindow, r *automation.Report, server, running bool, x, y, width, h int) {
	now := b.hostOf(r)
	lw := min(280, width*34/100)
	b.sideList(c, "hosts", x, y, lw, h, len(r.Hosts), r.Notes, func(i int) string { return r.Hosts[i].Name }, func(c canvas, i int) {
		v := r.Hosts[i]
		c.workRow(b.side.id+v.Name, lw, stateOf(v.State), v.Name, wordOfHost(v), c.stepInk(v.State), now != nil && v.Name == now.Name, func() { b.at = v.Name })
	})
	x += lw + 1
	width -= lw + 1
	if now == nil {
		return
	}
	if len(now.Steps) == 0 {
		c.para(x+14, y+12, width-28, 13, c.sub, "No step ran here.", false)
		return
	}
	plays := map[string]bool{}
	for _, v := range r.Hosts {
		for _, s := range v.Steps {
			plays[s.Play] = true
		}
	}
	// Whether others went on after the step at which this one stopped.
	last := now.Steps[len(now.Steps)-1]
	others := stopped(now.State) && slices.ContainsFunc(r.Hosts, func(v automation.HostResult) bool {
		i := slices.IndexFunc(v.Steps, func(s automation.Step) bool { return s.Name == last.Name && s.Play == last.Play })
		return i >= 0 && i < len(v.Steps)-1
	})
	sc := b.report.scroll("steps " + now.Name)
	if key := "seen " + b.atRun + now.Name; b.report.vals[key] == "" {
		b.report.vals[key] = "y"
		if sc.off = 0; stopped(now.State) { // begin with what went wrong
			sc.scrollTo(len(now.Steps) - 1)
		}
	}
	c.list(sc, x, y, width, h, len(now.Steps), func(c canvas, i int) int {
		s := now.Steps[i]
		at := 0
		if len(plays) > 1 && s.Play != "" && (i == 0 || now.Steps[i-1].Play != s.Play) {
			c.small(14, 4, width-28, 26, c.sub, s.Play)
			c.box(0, 31, width, 1, 0, c.border)
			at = 32
		}
		f := c.form(b.report, 0, at, width)
		f.fresh, f.gap = true, 0
		open := shownStep(s) || slices.ContainsFunc(s.Items, shownStep)
		b.step(f, now.Name+"/"+digits(i), s, open, !server, func(f *form) {
			if i < len(now.Steps)-1 || !stopped(s.State) {
				return
			}
			if others {
				f.plain("The steps after this one did not run on " + now.Name + ".")
			}
			f.buttons(b.hostButtons(w, now.Name, running)...)
		})
		return f.y
	})
}

func (b *workbench) hostButtons(w *automationWindow, host string, running bool) []btn {
	u, h := w.u, automation.Known{Name: host}
	d := b.template.value
	inside := false
	if d != nil {
		for _, x := range d.Hosts {
			if x.Name == host {
				h, inside = x, true
			}
		}
	}
	var out []btn
	if s, _, ok := u.sessionOf(h); ok {
		out = append(out, btn{name: "Open session", fn: func() { w.leave(func() { u.openOr(s) }) }})
	}
	if inside && d.Limit {
		out = append(out, btn{name: "Run again on " + host + "…", tip: "Chooses only this host above", why: firstIf(running, "It is running", ""), fn: func() {
			b.launch.all, b.launch.on = false, []string{host}
			if s := b.form.scrolls["form"]; s != nil {
				s.off = float32(max(0, s.total-s.view))
			}
			u.toast("Only " + host + " is chosen now. Start it above")
		}})
	}
	return out
}

// leave closes the window and goes on with something else.
func (w *automationWindow) leave(fn func()) {
	w.guard(func() {
		w.u.finish(w.d)
		fn()
	})
}

func tookStep(s *float64) string {
	switch {
	case s == nil:
		return ""
	case *s < .05:
		return "<0.1 s"
	case *s < 60:
		return fmt.Sprintf("%.1f s", *s)
	}
	return fmt.Sprintf("%d min %d s", int(*s)/60, int(*s)%60)
}

// step is a line that unfolds.
func (b *workbench) step(f *form, id string, s automation.Step, start, local bool, more func(*form)) {
	open, known := b.open[id]
	if !known {
		open = start
	}
	y := f.next(34)
	tip := ""
	if local && s.Seconds != nil {
		tip = "From the start of the task until this result came"
	}
	if f.hit(b.report.id+"step"+id, f.x, y, f.w, 34, tip, func() { b.open[id] = !open }) {
		f.canvas.box(f.x, y, f.w, 34, 0, f.hover)
	}
	f.icon(firstIf(open, "chev", "chevr"), f.x+14, y+11, 12, f.sub)
	took := tookStep(s.Seconds)
	tw, _ := f.measure(took, 12, false, 0)
	f.small(f.x+f.w-14-tw, y, tw+2, 34, f.sub, took)
	word := first(stepWords[s.State], s.State)
	ww, _ := f.measure(word, 13, false, 0)
	right := f.x + f.w - 90
	f.text1(right-ww, y, ww+3, 34, f.stepInk(s.State), word)
	f.text1(f.x+36, y, right-ww-14-f.x-36, 34, f.fg, first(s.Name, "Without a name"))
	if open {
		g := f.canvas.form(f.k, f.x+36, f.y+2, f.w-36-14)
		g.gap = 9
		b.stepBody(g, id, s)
		if more != nil {
			more(g)
		}
		f.y = g.y + 13
	}
	f.canvas.box(f.x, f.y, f.w, 1, 0, blend(f.base, f.border, .8))
	f.y++
}

func (b *workbench) stepBody(f *form, id string, s automation.Step) {
	said := s.Message != "" || s.Diff != "" || len(s.Sent) > 0 || s.Output != "" || s.Errors != "" || len(s.Items) > 0
	if s.Module != "" {
		f.small(f.x, f.next(17), f.w, 17, f.sub, s.Module)
	}
	if s.Hidden {
		f.note("The playbook hides the result of this step (no_log).")
	}
	if s.Message != "" {
		f.quote(id+"m", s.Message)
	}
	if s.Diff != "" {
		f.difference(s.Diff)
	}
	titled := func(title, key, text string) {
		f.small(f.x, f.next(17), f.w, 17, f.sub, title)
		f.gap = 4
		f.quote(id+key, text)
		f.gap = 9
	}
	if len(s.Sent) > 0 {
		titled("What was run", "s", strings.Join(s.Sent, "\n"))
	}
	if s.Output != "" {
		titled("Output", "o", s.Output)
	}
	code := s.Code != nil && *s.Code != 0
	if s.Errors != "" {
		title := "Errors"
		if code {
			title += ", ended with code " + fmt.Sprint(*s.Code)
		}
		titled(title, "e", s.Errors)
	} else if code {
		f.note("It ended with code " + fmt.Sprint(*s.Code) + ".")
	}
	if len(s.Items) > 0 {
		y := f.next(1)
		f.canvas.box(f.x, y, f.w, 1, 0, blend(f.base, f.border, .8))
		f.gap = 0
		for i, v := range s.Items {
			v.Name = first(v.Name, "Item "+digits(i+1))
			b.step(f, id+"/"+digits(i), v, shownStep(v), false, nil)
		}
		f.gap = 9
	}
	if !said && !s.Hidden && s.Rest == "" {
		f.note(map[string]string{"skipped": "A condition of the playbook left it out here.", "ok": "Nothing had to be changed."}[s.State] + firstIf(s.State != "skipped" && s.State != "ok", "It returned nothing more.", ""))
	}
	if s.Rest != "" {
		if said && !b.open[id+"rest"] {
			f.buttons(btn{name: "Show what else it returned", fn: func() { b.open[id+"rest"] = true }})
		} else {
			titled("What else it returned", "r", s.Rest)
		}
	}
}

// difference shows added and removed lines in their colors.
func (f *form) difference(text string) {
	lines := strings.Split(strings.TrimRight(expand(strings.ReplaceAll(text, "\r", "")), "\n"), "\n")
	y := f.next(0)
	at := y + 7
	m := f.recorded(func() {
		for _, l := range lines {
			col := f.fg
			switch {
			case strings.HasPrefix(l, "---"), strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "@@"):
				col = f.sub
			case strings.HasPrefix(l, "+"):
				col = f.up
			case strings.HasPrefix(l, "-"):
				col = f.canvas.bad
			}
			at += max(17, f.para(f.x+10, at, f.w-20, 12, col, first(l, " "), true))
		}
	})
	f.outline(f.x, y, f.w, at-y+7, min(f.radius, 7), f.base, f.border)
	m()
	f.y = at + 7
}

// ---- resources and their attributes

func (b *workbench) changeOf(r *automation.Report) *automation.Change {
	for i := range r.Changes {
		if r.Changes[i].Address == b.at {
			return &r.Changes[i]
		}
	}
	if len(r.Problems) == 0 && len(r.Changes) > 0 {
		return &r.Changes[0]
	}
	return nil
}

func (f *form) problems(id string, list []automation.Problem) {
	for i, p := range list {
		f.frameBox(blend(f.border, firstInk(p.Warning, f.warn, f.canvas.bad), .6), func(f *form) {
			f.gap = 7
			f.says(firstInk(p.Warning, f.warn, f.canvas.bad), firstIf(p.Warning, "Warning: ", "Error: ")+p.Summary)
			f.quote(id+digits(i), strings.Trim(p.Detail+"\n\n"+strings.Trim(p.Where+"\n"+p.Code, "\n"), "\n"))
		})
	}
}

func (b *workbench) changes(c canvas, r *automation.Report, x, y, width, h int) {
	now := b.changeOf(r)
	if len(r.Changes) == 0 {
		c.scrolled(b.side, "problems", x, y, width, h, 14, func(f *form) {
			f.problems("run", r.Problems)
			for _, n := range r.Notes {
				f.note(n)
			}
		})
		return
	}
	lw := min(360, width*40/100)
	extra := firstInt(len(r.Problems) > 0, 1, 0)
	bad := slices.ContainsFunc(r.Problems, func(p automation.Problem) bool { return !p.Warning })
	name := func(i int) string {
		if i < extra {
			return firstIf(bad, "Errors of the run", "Warnings of the run")
		}
		return r.Changes[i-extra].Address
	}
	b.sideList(c, "resources", x, y, lw, h, len(r.Changes)+extra, r.Notes, name, func(c canvas, i int) {
		if i < extra {
			c.workRow(b.side.id+"!", lw, firstIf(bad, "failed", "changed"), name(i), digits(len(r.Problems)), c.sub, now == nil, func() { b.at = "" })
			return
		}
		v := r.Changes[i-extra]
		col := c.sub
		if v.State == "failed" {
			col = c.palette.bad
		} else if v.State == "unfinished" {
			col = c.warn
		}
		c.workRow(b.side.id+v.Address, lw, stateOf(v.State), v.Address, doingOf(v), col, now != nil && now.Address == v.Address, func() { b.at = v.Address })
	})
	x += lw + 1
	width -= lw + 1
	// The keep of the line above is used, but not begun again.
	c.list(b.report.scroll("change "+b.at), x, y, width, h, 1, func(c canvas, _ int) int {
		f := c.form(b.report, 14, 13, width-28)
		f.gap = 11
		if now == nil {
			f.problems("run", r.Problems)
			return f.y + 14
		}
		state := doingOf(*now)
		if now.State == "failed" || now.State == "not made" {
			state = planned(*now) + firstIf(now.State == "failed", ", failed", ", not made")
		}
		if now.Seconds != nil && *now.Seconds >= 1 {
			state += fmt.Sprintf(", after %.0f s", *now.Seconds)
		}
		if now.ID != "" {
			state += ", " + now.ID
		}
		col := f.sub
		if now.State == "failed" {
			col = f.canvas.bad
		} else if now.State == "unfinished" {
			col = f.warn
		}
		f.code(now.Address)
		f.gap = 3
		f.says(col, state)
		f.gap = 11
		f.problems(now.Address, now.Problems)
		if now.State == "not made" {
			f.note("It was not started, usually because something it needs has failed.")
		}
		if len(now.Attributes) > 0 {
			f.attributes(now.Attributes)
		} else if len(now.Problems) == 0 {
			f.note("The plan names no values for it here.")
		}
		return f.y + 14
	})
}

func (f *form) attributes(list []automation.Attribute) {
	x, w := cut(f.w-22, 14, 1, 1.4, 1.4)
	f.grid([]string{"Attribute", "Before", "After"}, x, w, len(list), func(i int) []gridCell {
		a := list[i]
		none := gridCell{"–", f.sub, false}
		out := []gridCell{{a.Name, f.fg, true}, none, none}
		if a.Secret {
			out[1], out[2] = gridCell{"sensitive", f.sub, false}, gridCell{"sensitive", f.sub, false}
			return out
		}
		if a.Before != nil {
			out[1] = gridCell{*a.Before, f.fg, true}
		}
		if a.Unknown {
			out[2] = gridCell{"known after the apply", f.sub, false}
		} else if a.After != nil {
			out[2] = gridCell{*a.After, f.fg, true}
		}
		return out
	}, nil)
}

type gridCell struct {
	text string
	col  ink
	mono bool
}

// grid is a table whose values may need several lines.
func (f *form) grid(heads []string, x, w []int, n int, row func(i int) []gridCell, end func(i, y int)) {
	top := f.next(28)
	at := top + 28
	draw := f.recorded(func() {
		for i, s := range heads {
			f.small(f.x+11+x[i], top, w[i], 28, f.sub, s)
		}
		for i := range n {
			h := 17
			for j, v := range row(i) {
				h = max(h, f.para(f.x+11+x[j], at+7, w[j], 12, v.col, first(v.text, `""`), v.mono))
			}
			if end != nil {
				h = max(h, 25)
				end(i, at)
			}
			at += h + 14
			if i < n-1 {
				f.canvas.box(f.x+1, at-1, f.w-2, 1, 0, blend(f.base, f.border, .7))
			}
		}
	})
	r := min(f.radius, 7)
	f.outline(f.x, top, f.w, at-top, r, f.base, f.border)
	f.canvas.box(f.x+1, top+1, f.w-2, 27, max(0, r-1), blend(f.base, f.fg, .06))
	f.canvas.box(f.x+1, top+27, f.w-2, 1, 0, f.border)
	draw()
	f.y = at
}

// ---- values

func (b *workbench) values(c canvas, w *automationWindow, list []automation.Output, x, y, width, h int) {
	u := w.u
	c.scrolled(b.side, "values", x, y, width, h, 14, func(f *form) {
		x, wd := cut(f.w-22, 14, 1, 2, -240)
		f.grid([]string{"Name", "Value", ""}, x, wd, len(list), func(i int) []gridCell {
			o := list[i]
			if o.Secret {
				return []gridCell{{o.Name, f.fg, true}, {"sensitive", f.sub, false}}
			}
			return []gridCell{{o.Name, f.fg, true}, {o.Value, f.fg, true}}
		}, func(i, y int) {
			o := list[i]
			at := f.x + f.w - 9
			put := func(b btn) {
				bw := f.widthOf(b)
				at -= bw
				f.press(b, at, y+6, bw, 26)
				at -= 7
			}
			if !o.Secret {
				put(btn{name: "Copy", fn: func() { u.copy(o.Value) }})
			}
			if n := len(o.Hosts); n > 0 {
				put(btn{name: firstIf(n == 1, "Open session", "Open "+digits(n)+" sessions"), fn: func() {
					var all []model.Session
					var names []string
					for _, h := range o.Hosts {
						s, _, ok := u.sessionOf(h)
						if !ok {
							s = model.Session{Protocol: "ssh", Name: h.Name, Host: first(h.Addr, h.Name), Port: 22}
						}
						all = append(all, s)
						names = append(names, first(s.Name, s.Host))
					}
					run := func() {
						w.leave(func() {
							for _, s := range all {
								u.openOr(s)
							}
						})
					}
					if n < 6 {
						run()
						return
					}
					u.confirm("Open "+digits(n)+" sessions?", strings.Join(names[:min(n, 12)], ", ")+firstIf(n > 12, " …", ""), "Open", run)
				}})
			}
		})
	})
}
