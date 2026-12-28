package desktop

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/rx"
)

// The highlighting pane chooses the rule sets of a session, and the editor
// changes the sets themselves.

// levels are the steps of thoroughness.
var levels = []string{"Problems", "States", "Names", "Detail", "Everything"}

type setGroup struct {
	name string
	sets []keywords.Set
}

// setGroups lists the rule sets by kind, those of the user first.
func setGroups(sets []keywords.Set) []setGroup {
	names := []string{"Yours", "Network", "Systems and tools"}
	out := make([]setGroup, len(names))
	list := slices.Clone(sets)
	slices.SortStableFunc(list, func(a, b keywords.Set) int { return natural(a.Name, b.Name) })
	for _, s := range list {
		i := 2
		if !s.Builtin {
			i = 0
		} else if s.Category == "Network" || s.Category == "Security" {
			i = 1
		}
		out[i].sets = append(out[i].sets, s)
	}
	for i := range out {
		out[i].name = names[i]
	}
	return slices.DeleteFunc(out, func(g setGroup) bool { return len(g.sets) == 0 })
}

func (u *UI) set1(id string) *keywords.Set {
	for i := range u.rules.Sets {
		if u.rules.Sets[i].ID == id {
			return &u.rules.Sets[i]
		}
	}
	return nil
}

func isCollection(s *keywords.Set) bool { return !s.Builtin && len(s.Rules) == 0 && len(s.Include) > 0 }

// countRules is the number of rules of a set with those that it includes, up
// to a step.
func (u *UI) countRules(id string, step, from int) int {
	seen := map[string]bool{}
	var walk func(id string, from int) int
	walk = func(id string, from int) int {
		s := u.set1(id)
		if s == nil || seen[id] {
			return 0
		}
		seen[id] = true
		n := 0
		for _, r := range s.Rules {
			if !r.Disabled && max(r.Level, from, 1) <= step {
				n++
			}
		}
		for _, i := range s.Include {
			n += walk(i.ID, max(from, i.From, 1))
		}
		return n
	}
	return walk(id, from)
}

// activeSet is a rule set in use for a terminal.
type activeSet struct {
	model.RuleSet
	detected bool
}

// own tells whether a session has its own idea of a rule set. Earlier versions
// kept every level there, also the usual one that nobody chose.
func own(r model.RuleSet) bool {
	return r.Own || r.Off || r.Level != 0 && r.Level != keywords.DefaultLevel
}

// subject is what the profile says about a rule set, for every session.
func (u *UI) subject(id string) model.RuleSet {
	h := u.state.Settings.Highlight
	out := model.RuleSet{ID: id, Level: h.Level}
	for _, s := range h.Subjects {
		if s.ID == id {
			out.Off, out.Level = s.Off, firstInt(s.Level == 0, out.Level, s.Level)
		}
	}
	out.Level = min(max(firstInt(out.Level == 0, keywords.DefaultLevel, out.Level), 1), keywords.MaxLevel)
	return out
}

func (u *UI) setSubject(id string, change func(*model.RuleSet)) {
	u.set(func(s *model.Settings) {
		list := s.Highlight.Subjects
		i := slices.IndexFunc(list, func(r model.RuleSet) bool { return r.ID == id })
		if i < 0 {
			i, list = len(list), append(list, model.RuleSet{ID: id})
		}
		change(&list[i])
		if list = slices.DeleteFunc(list, func(r model.RuleSet) bool { return r.Level == 0 && !r.Off }); len(list) == 0 {
			list = nil
		}
		s.Highlight.Subjects = list
	})
}

// colorless tells whether highlighting is off in every session.
func (u *UI) colorless() bool { return u.state.Settings.Highlight.Mode == "off" }

func (u *UI) colorAll(on bool) {
	u.set(func(s *model.Settings) { s.Highlight.Mode = firstIf(on, "auto", "off") })
}

// colorMode is auto, sets or off.
func (t *tab) colorMode() string {
	if t.ui.colorless() {
		return "off"
	}
	return first(t.info.Session.Highlight.Mode, t.ui.state.Settings.Highlight.Mode, "auto")
}

// colorHere switches the highlighting of one session.
func (u *UI) colorHere(t *tab, on bool) {
	h, d := t.info.Session.Highlight, t.info.Detected
	has := d == "" || slices.ContainsFunc(h.Sets, func(r model.RuleSet) bool { return r.ID == d })
	switch {
	case on && len(h.Sets) > 0:
		h.Mode = firstIf(has, "auto", "sets")
	case on:
		h.Mode = ""
	default:
		if t.colorMode() == "auto" && len(h.Sets) > 0 && !has {
			h.Sets = append([]model.RuleSet{{ID: d}}, h.Sets...) // the way back to recognizing it
		}
		h.Mode = "off"
	}
	u.highlight(t, h)
}

// stack are the rule sets of a terminal, also those that are switched off.
func (t *tab) stack() []activeSet {
	g, o := t.ui.state.Settings.Highlight, t.info.Session.Highlight
	mode := t.colorMode()
	if mode == "off" {
		return nil
	}
	sets := o.Sets
	if sets == nil {
		sets = g.Sets
	}
	if d := t.info.Detected; mode == "auto" && d != "" && !slices.ContainsFunc(sets, func(v model.RuleSet) bool { return v.ID == d }) {
		sets = append([]model.RuleSet{{ID: d, Level: o.Level}}, sets...)
	}
	var out []activeSet
	for _, s := range sets {
		a := activeSet{t.ui.subject(s.ID), s.ID == t.info.Detected}
		if own(s) {
			a.Off, a.Own, a.Level = s.Off, true, firstInt(s.Level == 0, a.Level, s.Level)
		}
		out = append(out, a)
	}
	return out
}

// wears changes the rule sets of a terminal. While the one of the device is
// among them, another system is recognized as well.
func (u *UI) wears(t *tab, list []activeSet) {
	h, d := model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{}}, t.info.Detected
	has := slices.ContainsFunc(list, func(a activeSet) bool { return a.ID == d })
	if t.colorMode() == "auto" && (d == "" || has) {
		h.Mode = "auto"
	}
	for i, a := range list {
		if h.Mode == "auto" && i == 0 && a.ID == d && !a.Own {
			continue // it is there by itself
		}
		if !a.Own {
			a.RuleSet = model.RuleSet{ID: a.ID}
		}
		h.Sets = append(h.Sets, a.RuleSet)
	}
	if h.Mode == "auto" && len(h.Sets) == 0 {
		h = model.HighlightOptions{}
	}
	u.highlight(t, h)
}

// highlight changes the rule sets of a terminal, and of its session.
func (u *UI) highlight(t *tab, h model.HighlightOptions) {
	t.info.Session.Highlight = h
	t.restyle()
	saving := t.coloring != nil
	t.coloring = &h
	if !saving {
		u.keepColors(t)
	}
}

// keepColors stores what colors a terminal, one change after the other. Until
// then nothing that was said before the change puts the old colors back.
func (u *UI) keepColors(t *tab) {
	h, id, session := t.coloring, t.info.ID, t.info.Session.ID
	go func() {
		defer u.rescue()
		var err error
		if session != "" {
			err = u.a.EditSessions([]string{session}, app.SessionPatch{Highlight: h})
		} else {
			err = u.a.SetHighlight(id, *h)
		}
		u.post(func() {
			if t.coloring != h {
				u.keepColors(t) // changed again meanwhile
				return
			}
			t.coloring = nil
			if u.tabs[id] == t { // it may be closed by now
				u.problem(err)
			}
		})
	}()
}

func (c canvas) highlightPane(k *keep) {
	u, t := c.UI, c.current()
	w := c.width()
	c.paneHead("Highlighting", firstTitle(t))
	c.scrolled(k, "pane", 0, paneTop, w, c.height()-paneTop, 13, func(f *form) {
		if t == nil {
			f.gap = 10
			f.toggled("In every session", !u.colorless(), u.colorAll)
			f.note("Open a session to see and change what colors it.")
			f.buttons(btn{name: "Every system…", fn: func() { u.settings("Highlighting") }})
			return
		}
		f.gap = 10
		f.toggled("In every session", !u.colorless(), u.colorAll)
		if u.colorless() {
			f.note("Nothing is colored. What you chose for each system is kept for when it is on again.")
			f.buttons(btn{name: "Every system…", fn: func() { u.settings("Highlighting") }})
			return
		}
		stack := t.stack()
		off := t.colorMode() == "off"
		put := func(list []activeSet) { u.wears(t, list) }
		f.toggled("In this session", !off, func(on bool) { u.colorHere(t, on) })
		if len(stack) > 1 {
			f.note("The top set wins where two overlap.")
		}
		for i, r := range stack {
			f.setCard(t, stack, i, r, put)
		}
		if off {
			return
		}
		if len(stack) == 0 {
			f.note("No set in use yet. The right one is picked when the device is recognized, or add one here.")
		}
		y := f.next(31)
		bw := f.textW("Load .ini…") + 24
		var opts []option
		opts = append(opts, option{name: "Add a set…"})
		if t.colorMode() == "sets" {
			opts = append(opts, option{value: "auto", name: "Recognize the device"})
		}
		for _, g := range setGroups(u.rules.Sets) {
			head := false
			for _, s := range g.sets {
				if slices.ContainsFunc(stack, func(a activeSet) bool { return a.ID == s.ID }) {
					continue
				}
				if !head {
					head = true
					opts = append(opts, option{name: g.name, more: entry{kind: 'h'}})
				}
				opts = append(opts, option{value: s.ID, name: s.Name})
			}
		}
		f.dropdown("add", f.x, y, f.w-bw-8, "", opts, func(id string) {
			switch id {
			case "":
			case "auto":
				h := t.info.Session.Highlight
				h.Mode = "auto"
				u.highlight(t, h)
			default:
				put(append(slices.Clone(stack), activeSet{RuleSet: model.RuleSet{ID: id}}))
			}
		})
		f.press(btn{name: "Load .ini…", fn: func() {
			u.loadSets(func(ids []string) {
				var l []activeSet
				for _, id := range ids {
					l = append(l, activeSet{RuleSet: model.RuleSet{ID: id}})
				}
				put(append(l, stack...))
			})
		}}, f.x+f.w-bw, y, bw, 31)
		f.buttons(btn{name: "Every system…", tip: "How much is colored for each kind of system, or nothing", fn: func() { u.settings("Highlighting") }})
		f.head("On screen now", "")
		counts := map[string]int{}
		if t.scheme != nil {
			for _, r := range t.scheme.rows {
				for _, s := range r.spans {
					counts[s.rule.Color]++
				}
			}
		}
		none := true
		f.gap = 3
		for _, p := range u.rules.Palette {
			n := counts[p.Name]
			if n == 0 {
				continue
			}
			none = false
			y := f.next(22)
			f.canvas.box(f.x, y+5, 13, 13, 3, u.tone(p.Name))
			f.text1(f.x+23, y, f.w-70, 22, f.fg, p.Label)
			nw := f.textW(digits(n))
			f.text1(f.x+f.w-nw, y, nw+2, 22, f.sub, digits(n))
		}
		if none {
			f.note("Nothing is colored on the screen.")
		}
	})
}

func (f *form) setCard(t *tab, stack []activeSet, i int, r activeSet, put func([]activeSet)) {
	u := f.UI
	s := u.set1(r.ID)
	name := r.ID + " is missing"
	kind := "Yours"
	if s != nil {
		name = s.Name
		switch {
		case r.detected:
			kind = "Recognized"
		case isCollection(s):
			kind = plural(len(s.Include), "Collection of one file", "files")
			if len(s.Include) > 1 {
				kind = "Collection of " + kind
			}
		case s.Builtin:
			kind = "Built in"
		}
	}
	level := r.Level
	// A choice holds wherever the set is used, unless it is for this session.
	change := func(fn func(*model.RuleSet)) {
		if !r.Own {
			u.setSubject(r.ID, fn)
			return
		}
		l := slices.Clone(stack)
		fn(&l[i].RuleSet)
		put(l)
	}
	f.box(func(f *form) {
		y := f.next(20)
		x := f.x
		if i > 0 {
			f.canvas.tool(f.id("up"), x-4, y-2, 24, "up", "Move it up", false, func() {
				l := slices.Clone(stack)
				l[i-1], l[i] = l[i], l[i-1]
				put(l)
			})
			x += 24
		}
		fg := f.fg
		if r.Off {
			fg = f.sub
		}
		f.strong(x, y, f.x+f.w-x-40, 20, fg, name)
		f.hit(f.id("on"), f.x+f.w-34, y, 34, 20, firstIf(r.Off, "Color with it", "Do not color with it")+firstIf(r.Own, ", in this session", ", in every session"), func() { change(func(a *model.RuleSet) { a.Off = !r.Off }) })
		f.drawSwitch(f.x+f.w-32, y+1, !r.Off)
		f.gap = 7
		y = f.next(18)
		count := digits(u.countRules(r.ID, level, 1)) + " of " + digits(u.countRules(r.ID, keywords.MaxLevel, 1)) + " rules"
		f.text1(f.x, y, f.w/2, 18, f.fg, levels[min(max(level, 1), len(levels))-1])
		w := f.textW(count)
		f.text1(f.x+f.w-w, y, w+2, 18, f.sub, count)
		f.gap = 3
		f.slide("", level, 1, keywords.MaxLevel, func(n int) { change(func(a *model.RuleSet) { a.Level = n }) })
		f.gap = 7
		f.toggled("Only in this session", r.Own, func(on bool) {
			l := slices.Clone(stack)
			l[i].Own = on
			put(l)
		})
		f.gap = 7
		y = f.next(25)
		f.small(f.x, y, 130, 25, f.sub, kind)
		x = f.x + f.w - 24
		f.canvas.tool(f.id("drop"), x, y, 25, "x", "Take it out of the list", false, func() { put(slices.Delete(slices.Clone(stack), i, i+1)) })
		w = f.textW("Advanced…") + 20
		f.press(btn{name: "Advanced…", fn: func() { u.editRules(r.ID) }}, x-w-6, y, w, 25)
	})
}

// pageColors says for every system how much of its output is colored. That is
// kept in the profile, and holds for the sessions of today and later ones.
func (u *UI) pageColors(f *form) {
	v := u.state.Settings
	f.toggled("Color what devices and systems print", !u.colorless(), u.colorAll)
	f.toggled("Highlight text that the server colored itself, too", v.OverANSI, func(on bool) { u.set(func(s *model.Settings) { s.OverANSI = on }) })
	f.head("Every system", "How much is colored, from problems only to everything. It holds in every session with that system, now and later. A session can have its own in the highlighting pane.")
	if u.colorless() {
		f.warns("Highlighting is off in every session. What you choose here counts when it is on again.")
	}
	used := map[string]int{}
	for _, t := range u.tabsInOrder() {
		if d := t.info.Detected; d != "" {
			used[d]++
		}
	}
	name := min(275, f.w*2/5)
	slide := min(190, f.w/3)
	groups := []setGroup{{name: "Open now"}}
	for _, g := range setGroups(u.rules.Sets) {
		rest := setGroup{name: g.name}
		for _, s := range g.sets {
			to := &rest
			if used[s.ID] > 0 {
				to = &groups[0]
			}
			to.sets = append(to.sets, s)
		}
		groups = append(groups, rest)
	}
	for _, g := range groups {
		if len(g.sets) == 0 {
			continue
		}
		f.gap = 14
		y := f.next(20)
		f.small(f.x, y, f.w, 20, f.sub, g.name)
		f.gap = 4
		for _, s := range g.sets {
			r := u.subject(s.ID)
			y := f.next(30)
			fg := f.fg
			if r.Off {
				fg = f.sub
			}
			if f.hit(f.id("on:"+s.ID), f.x-3, y, 42+name, 30, firstIf(r.Off, "Color ", "Do not color ")+s.Name+", in every session", func() { u.setSubject(s.ID, func(x *model.RuleSet) { x.Off = !r.Off }) }) {
				f.canvas.box(f.x-3, y, 42+name, 30, min(f.radius, 6), f.hover)
			}
			f.drawSwitch(f.x, y+6, !r.Off)
			f.text1(f.x+42, y, name-8, 30, fg, s.Name)
			x := f.x + 42 + name
			f.slider("depth:"+s.ID, x, y+4, slide, r.Level, 1, keywords.MaxLevel, func(n int) {
				u.setSubject(s.ID, func(x *model.RuleSet) { x.Level = n })
			})
			x += slide + 14
			f.text1(x, y, 82, 30, fg, levels[r.Level-1])
			if n := used[s.ID]; n > 0 && x+82+90 < f.x+f.w {
				open := digits(n) + " open"
				w := f.textW(open)
				f.text1(f.x+f.w-w, y, w+2, 30, f.sub, open)
			}
		}
	}
	f.gap = 14
	f.buttons(btn{name: "Edit the rules…", fn: func() { u.command("rules") }}, btn{name: "Back to the usual", off: len(v.Highlight.Subjects) == 0, tip: "Every system on, and as thorough as in a new profile", fn: func() {
		u.set(func(s *model.Settings) { s.Highlight.Subjects, s.Highlight.Level = nil, 0 })
	}})
}

// topSet is the rule set that counts most in a terminal.
func (t *tab) topSet() string {
	if t == nil {
		return ""
	}
	if l := t.stack(); len(l) > 0 {
		return l[0].ID
	}
	return ""
}

func (u *UI) setName(id string) string {
	if s := u.set1(id); s != nil {
		return s.Name
	}
	return id
}

// colorsMenu switches highlighting where it is needed: everywhere, for one
// system, or in one session.
func (u *UI) colorsMenu() {
	t := u.current()
	items := []entry{heading("Highlighting"), {name: "In every session", kind: 't', on: !u.colorless(), run: func() { u.command("color-all") }}}
	if id := t.topSet(); id != "" {
		items = append(items, entry{name: "For " + u.setName(id), kind: 't', on: !t.stack()[0].Off, run: func() { u.command("color-kind") }})
	}
	if t != nil && !u.colorless() {
		items = append(items, entry{name: "In " + t.title(), kind: 't', on: t.colorMode() != "off", run: func() { u.command("color-session") }})
	}
	u.openMenu(append(items, ruleLine, entry{name: "Every system…", icon: "gear", run: func() { u.settings("Highlighting") }}, u.item("highlighting"), u.item("rules"))...)
}

func (u *UI) loadSets(fn func(ids []string)) {
	u.picker("Load .ini files", "", false, true, false, func(paths []string) {
		if len(paths) == 0 {
			return
		}
		fetch(u, func() ([]string, error) { return u.a.ImportRuleSets(paths, "") }, func(ids []string) {
			if len(ids) > 0 {
				u.rules = u.a.RuleSets()
				u.sheets = nil
				fn(ids)
			}
		})
	})
}

// painted draws a line of output in the colors of rules. pick gets a rule that
// was clicked, or none.
func (c canvas) painted(id string, x, y, w, h, size int, bg, fg ink, mode int, line string, spans []span, mark func(*rule) bool, pick func(r *rule, word string)) {
	ten, _ := c.measure(strings.Repeat("0", 100), size, true, 0)
	adv := float64(ten) / 100
	runes := []rune(line)
	if most := int(float64(w)/adv) + 1; len(runes) > most {
		runes = runes[:most]
	}
	px := func(n int) int { return x + int(float64(n)*adv+.5) }
	owner := make([]*rule, len(runes))
	at := 0
	starts := make([]int, len(runes)+1)
	for i, r := range runes {
		starts[i] = at
		at += len(string(r))
	}
	starts[len(runes)] = at
	for _, s := range spans {
		for i := range runes {
			if starts[i] >= s.start && starts[i] < s.end {
				owner[i] = s.rule
			}
		}
	}
	blank := func(r rune) bool { return r == ' ' || r == '\t' }
	for i := 0; i < len(runes); {
		j := i + 1
		for j < len(runes) && owner[j] == owner[i] && (owner[i] != nil || blank(runes[j]) == blank(runes[i])) {
			j++
		}
		r := owner[i]
		f := face{fg: fg, bg: bg}
		if r != nil {
			span{rule: r}.apply(&f, mode)
			if f.bg != bg {
				c.box(px(i), y, px(j)-px(i), h, 2, f.bg)
			}
			if mark != nil && mark(r) {
				c.box(px(i)-1, y+h-2, px(j)-px(i)+2, 2, 0, c.accent)
			}
		}
		text := string(runes[i:j])
		if pick != nil && !(r == nil && blank(runes[i])) {
			tip := ""
			if r != nil {
				tip = first(r.Description, r.Name, r.ID)
			}
			if c.touch(id+digits(i), px(i), y, px(j)-px(i), h, tip, touch{click: func() { pick(r, text) }, plain: r == nil}) && r != nil {
				c.box(px(i), y+h-1, px(j)-px(i), 1, 0, f.fg)
			}
		}
		if !blank(runes[i]) || r != nil {
			weight := font.Normal
			if f.bold {
				weight = font.Bold
			}
			c.monoText(px(i), y, px(j)-px(i)+int(adv)+4, h, size, f.fg, text, weight)
			if f.line {
				c.box(px(i), y+h-3, px(j)-px(i), 1, 0, f.fg)
			}
		}
		i = j
	}
}

// ---- the editor

type ruleEditor struct {
	k, side       *keep
	narrow        bool
	id, topic     string
	rule          string
	step          int
	own           []string
	pasted        string
	typing        bool
	colors, words bool
	draft         *keywords.Rule
	dirty         time.Time
	pat           patternEditor
	back          bool
	pick          colorPick
	now, all      *sheet // of the step, and with every rule
	lines         map[string][]span
	linesOf       *sheet
	examples      map[string]string
	examplesOf    *sheet
	flash         string
}

// editRules opens the editor of the highlighting rules.
func (u *UI) editRules(id string) {
	if u.set1(id) == nil {
		id = "cisco-ios"
		if t := u.current(); t != nil {
			if l := t.stack(); len(l) > 0 && u.set1(l[0].ID) != nil {
				id = l[0].ID
			}
		}
	}
	if u.set1(id) == nil && len(u.rules.Sets) > 0 {
		id = u.rules.Sets[0].ID
	}
	e := &ruleEditor{k: newKeep(), side: newKeep(), id: id, step: keywords.MaxLevel}
	d := u.show("Highlighting")
	d.private = false
	d.paint = func(c canvas) { e.draw(c, d) }
	d.keys = func(c canvas) {
		if !e.dirty.IsZero() {
			if time.Now().After(e.dirty) {
				e.flush(u)
			} else {
				c.wakeAt(e.dirty)
			}
		}
	}
	d.leave = func() bool { e.flush(u); return true }
}

func (e *ruleEditor) go1(u *UI, id, rule string) {
	e.flush(u)
	e.id, e.rule, e.topic, e.colors, e.words, e.draft = id, rule, "", false, false, nil
	e.pat = patternEditor{}
	if s := u.set1(id); s != nil {
		for _, r := range s.Rules {
			if r.ID == rule {
				e.topic = ""
			}
		}
	}
}

// flush saves what was changed in a rule.
func (e *ruleEditor) flush(u *UI) {
	if e.dirty.IsZero() || e.draft == nil {
		return
	}
	e.dirty = time.Time{}
	if e.draft.Pattern == "" {
		return
	}
	if _, err := rx.Compile(e.draft.Pattern, false); err != nil && !e.draft.Literal {
		return // the field says what is wrong
	}
	e.save(u, *e.draft)
}

func (e *ruleEditor) save(u *UI, r keywords.Rule) {
	if _, err := u.a.SaveRule(e.id, r); err != nil {
		u.problem(err)
	}
	u.reloadRules()
}

// reloadRules reads the rules again after a change of this window.
func (u *UI) reloadRules() {
	u.rules = u.a.RuleSets()
	u.sheets = nil
	for _, t := range u.tabs {
		t.restyle()
	}
	u.wake()
}

func (e *ruleEditor) samples(u *UI, id string) []string {
	seen := map[string]bool{}
	var walk func(id string) []string
	walk = func(id string) []string {
		s := u.set1(id)
		if s == nil || seen[id] {
			return nil
		}
		seen[id] = true
		if len(s.Samples) > 0 {
			return s.Samples
		}
		var out []string
		for _, i := range s.Include {
			out = append(out, walk(i.ID)...)
		}
		return out[:min(60, len(out))]
	}
	return walk(id)
}

// keepSheet keeps the last rules on screen until the new ones are ready.
func keepSheet(old *sheet, next *sheet) *sheet {
	if next.done() || old == nil {
		return next
	}
	return old
}

const headBar = 44

// benchHead is the bar on top of an editor that fills the window. The first
// button is the one at the right end.
func (c canvas) benchHead(k *keep, title, note string, list ...btn) {
	gap := c.between
	w := c.width() - 2*gap
	c.plate(gap, gap, w, headBar, c.bar, false)
	c.area(gap, gap, w, headBar, func(c canvas) {
		f := c.form(k, 14, 0, w-20)
		c.label(14, 0, 200, headBar, 16, c.fg, title, font.Medium)
		x := w - 8
		for _, b := range list {
			bw := f.widthOf(b)
			x -= bw
			f.press(b, x, 7, bw, 30)
			x -= 8
		}
		tw, _ := c.measure(title, 16, false, 0)
		c.small(tw+32, 1, x-tw-40, headBar, c.sub, note)
	})
}

func (e *ruleEditor) draw(c canvas, d *dialog) {
	u := c.UI
	s := u.set1(e.id)
	if s == nil {
		if len(u.rules.Sets) == 0 {
			u.finish(d)
			return
		}
		e.go1(u, u.rules.Sets[0].ID, "")
		s = u.set1(e.id)
	}
	e.now = keepSheet(e.now, u.sheet([]keywords.Ref{{ID: e.id, Level: e.step}}))
	e.all = keepSheet(e.all, u.sheet([]keywords.Ref{{ID: e.id, Level: keywords.MaxLevel}}))
	w, h := c.width(), c.height()
	c.wall()
	e.k.begin()
	c.benchHead(e.k, "Highlighting", "Rule sets, colors and patterns",
		btn{name: "Close", fn: c.cancel},
		btn{name: "Colors", icon: "dropper", pri: e.colors, tip: "The colors that the rules use", fn: func() { e.flush(u); e.colors = !e.colors }},
		btn{name: "Export .ini…", fn: func() {
			u.picker("Export as .ini", s.ID+".ini", false, false, true, func(l []string) {
				if len(l) > 0 {
					fetch(u, func() (bool, error) { return true, u.a.ExportRuleSet(s.ID, l[0], "") }, func(bool) { u.toast("Saved as " + l[0]) })
				}
			})
		}})
	gap := c.between
	top := gap + headBar + gap
	bottom := h - gap
	nav := min(226, max(w/5, 172))
	left, right := gap+nav+gap, w-gap
	if e.narrow = w < 900; e.narrow { // the sets are in a menu then
		left = gap
	} else {
		c.plate(gap, top, nav, bottom-top, c.side, false)
		c.area(gap, top, nav, bottom-top, func(c canvas) { e.sets(c, s) })
	}
	collection := isCollection(s)
	if e.colors || !collection {
		side := min(440, max(300, w*31/100))
		c.plate(right-side, top, side, bottom-top, c.side, false)
		c.area(right-side, top, side, bottom-top, func(c canvas) { e.right(c, s) })
		right -= side + gap
	}
	mid := (bottom - top - gap) * 56 / 100
	if collection {
		mid = min(mid, 188+36*len(s.Include))
	}
	c.plate(left, top, right-left, mid, c.side, false)
	c.area(left, top, right-left, mid, func(c canvas) { e.list(c, s, collection) })
	c.plate(left, top+mid+gap, right-left, bottom-top-mid-gap, c.side, false)
	c.area(left, top+mid+gap, right-left, bottom-top-mid-gap, func(c canvas) { e.preview(c, s) })
}

func (e *ruleEditor) sets(c canvas, now *keywords.Set) {
	u := c.UI
	f := c.form(e.k, 8, 9, c.width()-16)
	half := (f.w - 6) / 2
	f.press(btn{name: "Load .ini…", fn: func() { e.load(u) }}, f.x, f.y, half, 29)
	f.press(btn{name: "New", icon: "plus", fn: func() { u.openMenu(e.making(u, now)...) }}, f.x+half+6, f.y, half, 29)
	groups := setGroups(u.rules.Sets)
	c.list(e.k.scroll("sets"), 0, 46, c.width(), c.height()-50, len(groups), func(c canvas, i int) int {
		c.reach = true
		g := groups[i]
		c.small(17, 4, c.width()-24, 22, c.sub, g.name)
		y := 28
		for _, s := range g.sets {
			if c.hit("rs-"+s.ID, 8, y, c.width()-16, 27, firstIf(c.textW(s.Name) > c.width()-34, s.Name+"\n", "")+s.Description, func() { e.go1(u, s.ID, "") }) && s.ID != now.ID {
				c.box(8, y, c.width()-16, 27, min(c.radius, 6), c.hover)
			}
			if s.ID == now.ID {
				c.box(8, y, c.width()-16, 27, min(c.radius, 6), c.active)
			}
			x := 17
			if isCollection(&s) {
				c.icon("folder", x, y+7, 13, c.sub)
				x += 20
			}
			c.text(x, y, c.width()-x-14, 27, c.fg, s.Name)
			y += 28
		}
		return y + 6
	})
}

func (e *ruleEditor) load(u *UI) { u.loadSets(func(ids []string) { e.go1(u, ids[0], "") }) }

// making is what can be created.
func (e *ruleEditor) making(u *UI, now *keywords.Set) []entry {
	return []entry{{name: "Rule set…", run: func() {
		u.askText("New rule set", "Name", "", func(name string) {
			e.create(u, keywords.Set{Name: name, Rules: []keywords.Rule{{ID: "first", Name: "First rule", Pattern: "text", Color: "info", Level: 1}}}, "first")
		})
	}}, {name: "Collection of sets…", note: "several files, one slider", run: func() {
		u.askText("New collection", "Name", "", func(name string) {
			e.create(u, keywords.Set{Name: name, Include: []keywords.Include{{ID: now.ID}}, Rules: []keywords.Rule{}}, "")
		})
	}}, {name: "Copy of " + now.Name + "…", off: isCollection(now), run: func() { e.copySet(u, now) }}}
}

func (e *ruleEditor) create(u *UI, s keywords.Set, rule string) {
	if s.Name = strings.TrimSpace(s.Name); s.Name == "" {
		return
	}
	id, err := u.a.SaveRuleSet(s)
	if err != nil {
		u.problem(err)
		return
	}
	u.reloadRules()
	e.go1(u, id, rule)
}

func (e *ruleEditor) copySet(u *UI, s *keywords.Set) {
	id := s.ID
	u.askText("Copy the set", "Name of the copy", s.Name+", mine", func(name string) {
		if name == "" {
			return
		}
		next, err := u.a.DuplicateRuleSet(id, name)
		if err != nil {
			u.problem(err)
			return
		}
		u.reloadRules()
		e.go1(u, next, "")
	})
}

// capital starts a name with a capital letter.
func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// short are the abbreviations in the names of the built-in rules.
var short = regexp.MustCompile(`\b(?i:ac[ls]|arp|as|asn|bfd|bgp|cdp|cidr|cli|cpu|crc|dhcp|dns|eigrp|evpn|gre|ha|hsrp|https?|icmp|id|ike|ip|ips|ipv4|ipv6|isis|json|lacp|lag|lldp|mac|mtu|nat|ntp|oid|os|ospf|poe|qos|rd|rt|sa|sfp|sid|snmp|ssh|stp|tcp|tls|ttl|udp|uid|url|utc|uuid|vdc|vlan|vni|vpc|vpn|vrf|vrrp|vtep|vtp|vxlan|xr)\b`)

func ruleName(r keywords.Rule) string {
	if r.Name != "" && !r.Overridden && r.Name != r.ID {
		return capital(r.Name)
	}
	return capital(short.ReplaceAllStringFunc(strings.ReplaceAll(first(r.Name, r.ID), "-", " "), strings.ToUpper))
}

func (e *ruleEditor) list(c canvas, s *keywords.Set, collection bool) {
	u, w := c.UI, c.width()
	changed := slices.ContainsFunc(s.Rules, func(r keywords.Rule) bool { return r.Overridden || r.Own })
	nw := 0
	if !e.narrow {
		c.label(14, 0, w-28, 46, 16, c.fg, s.Name, font.Medium)
		nw, _ = c.measure(s.Name, 16, false, 0)
	}
	note := firstIf(s.Builtin, "Built in", "Yours")
	if collection {
		note = "Several files with one thoroughness slider"
	} else if s.Builtin && changed {
		note = "Built in, with your changes"
	}
	f := c.form(e.k, 14, 0, w-28)
	x := w - 10
	put := func(b btn) {
		bw := f.widthOf(b)
		x -= bw
		f.press(b, x, 8, bw, 30)
		x -= 7
	}
	if !collection {
		put(btn{name: "Rule", icon: "plus", pri: true, fn: func() { e.newRule(u, s) }})
	}
	set := *s
	var more []entry
	if s.Builtin && changed {
		more = append(more, entry{name: "Reset to built in…", danger: true, run: func() {
			u.confirmDanger("Reset "+set.Name+"?", "All your changes to this set are dropped, your own rules in it too.", "Reset", func() {
				e.draft, e.dirty = nil, time.Time{}
				if err := u.a.ResetRuleSet(set.ID); err != nil {
					u.problem(err)
				}
				u.reloadRules()
			})
		}})
	}
	if !collection {
		more = append(more, entry{name: "Copy the set…", icon: "copy", run: func() { e.copySet(u, &set) }})
	}
	if !s.Builtin {
		more = append(more, entry{name: "Rename…", icon: "edit", run: func() {
			u.askText("Rename the set", "Name", set.Name, func(name string) {
				if name != "" {
					set.Name = name
					e.create(u, set, e.rule)
				}
			})
		}}, entry{name: "Delete the set…", icon: "trash", danger: true, run: func() {
			u.confirmDanger("Delete "+set.Name+"?", "The file is deleted.", "Delete", func() {
				if err := u.a.DeleteRuleSet(set.ID); err != nil {
					u.problem(err)
				}
				u.reloadRules()
				e.draft, e.dirty = nil, time.Time{}
				e.go1(u, "cisco-ios", "")
			})
		}})
	}
	put(btn{name: "This set", icon: "more", fn: func() {
		if e.narrow {
			more = append(append(e.making(u, &set), entry{name: "Load .ini…", run: func() { e.load(u) }}, entry{kind: 'l'}), more...)
		}
		u.openMenu(more...)
	}})
	if e.narrow {
		var opts []option
		for _, g := range setGroups(u.rules.Sets) {
			opts = append(opts, option{name: g.name, more: entry{kind: 'h'}})
			for _, s := range g.sets {
				opts = append(opts, option{value: s.ID, name: s.Name})
			}
		}
		f.dropdown("set", 14, 8, x-20, s.ID, opts, func(id string) { e.go1(u, id, "") })
	} else if x-nw-30 > 90 {
		c.small(26+nw, 1, x-nw-30, 46, c.sub, note)
	}
	c.box(0, 46, w, 1, 0, c.border)
	if collection {
		e.collection(c, s)
		return
	}
	topics, top := 176, 47
	if w < 600 { // the topics are in a menu then
		topics, top = 0, 90
	}
	var names []string
	count := map[string]int{}
	for _, r := range s.Rules {
		n := first(r.Topic, "Other")
		if count[n]++; count[n] == 1 {
			names = append(names, n)
		}
	}
	if count[e.topic] == 0 {
		e.topic = "" // its last rule is gone
	}
	type item struct {
		key, name string
		n         int
		set       string
	}
	items := []item{{"", "All rules", len(s.Rules), ""}}
	for _, i := range s.Include {
		if x := u.set1(i.ID); x != nil {
			items = append(items, item{name: "and " + x.Name, n: u.countRules(i.ID, keywords.MaxLevel, 1), set: i.ID})
		}
	}
	for _, n := range names {
		items = append(items, item{n, n, count[n], ""})
	}
	turn := func(it item) {
		if it.set != "" {
			e.go1(u, it.set, "")
		} else {
			e.topic = it.key
		}
	}
	if topics == 0 {
		var opts []option
		for i, it := range items {
			opts = append(opts, option{value: digits(i), name: it.name + ", " + digits(it.n)})
		}
		now := slices.IndexFunc(items, func(it item) bool { return it.set == "" && it.key == e.topic })
		f.dropdown("topic", 14, 53, min(260, w-28), digits(max(now, 0)), opts, func(v string) {
			for i, it := range items {
				if digits(i) == v {
					turn(it)
				}
			}
		})
	}
	c.list(e.k.scroll("topics:"+s.ID), 0, 48, topics, c.height()-49, len(items), func(c canvas, i int) int {
		c.reach = true
		it := items[i]
		over := c.hit("topic-"+digits(i), 6, 2, topics-12, 27, firstIf(it.set != "", "Rules that this set takes over", ""), func() { turn(it) })
		if it.set == "" && it.key == e.topic {
			c.box(6, 2, topics-12, 27, min(c.radius, 6), c.active)
		} else if over {
			c.box(6, 2, topics-12, 27, min(c.radius, 6), c.hover)
		}
		fg := c.fg
		if it.set != "" {
			fg = c.sub
		}
		n := digits(it.n)
		tw := c.textW(n)
		c.text(topics-14-tw, 2, tw+2, 27, c.sub, n)
		c.text(14, 2, topics-50, 27, fg, it.name)
		return 29
	})
	if topics > 0 {
		c.box(topics, 47, 1, c.height()-47, 0, c.border)
		topics++
	}
	var shown []keywords.Rule
	for _, r := range s.Rules {
		if e.topic == "" || first(r.Topic, "Other") == e.topic {
			shown = append(shown, r)
		}
	}
	e.rules(c, s, shown, topics, top)
}

func (e *ruleEditor) newRule(u *UI, s *keywords.Set) {
	e.flush(u)
	topic := first(e.topic, firstIf(s.Builtin, "Yours", ""))
	id, err := u.a.SaveRule(s.ID, keywords.Rule{Name: "New rule", Pattern: "text", Color: "info", Topic: topic, Level: 1})
	if err != nil {
		u.problem(err)
		return
	}
	u.reloadRules()
	e.topic, e.rule, e.colors, e.draft = topic, id, false, nil
	e.pat = patternEditor{}
}

// texts finds an example of every rule in the sample.
func (e *ruleEditor) texts(lines []string) map[string]string {
	if e.examplesOf == e.all || !e.all.done() {
		return e.examples
	}
	e.examplesOf, e.examples = e.all, map[string]string{}
	for _, l := range lines {
		for _, s := range highlight(e.all.rules, l) {
			key := s.rule.Set + "/" + s.rule.ID
			if t := strings.TrimSpace(l[s.start:s.end]); t != "" && e.examples[key] == "" {
				e.examples[key] = t
			}
		}
	}
	return e.examples
}

func (e *ruleEditor) rules(c canvas, s *keywords.Set, list []keywords.Rule, left, top int) {
	u := c.UI
	w := c.width() - left
	examples := e.texts(e.output(u))
	const on, steps = 46, 118
	name := (w - on - steps - 40) * 54 / 100
	ex := w - on - steps - name - 40
	if ex < 120 { // an example of three letters says nothing
		name, ex = w-on-steps-20, 0
	}
	bg, fg, mode := (&tab{ui: u}).colors()
	c.box(left, top, w-1, 27, 0, blend(c.panel, c.fg, .05))
	c.small(left+13, top, 30, 27, c.sub, "On")
	c.small(left+on+8, top, name, 27, c.sub, "Rule")
	c.small(left+on+name+18, top, ex, 27, c.sub, "Example")
	c.small(left+w-steps-8, top, steps, 27, c.sub, "Shown from step")
	if len(list) == 0 {
		c.text(left+13, top+33, w-26, 24, c.sub, "No rules here.")
		return
	}
	compiled := map[string]*rule{}
	if e.all.done() {
		for _, r := range e.all.rules {
			compiled[r.Set+"/"+r.ID] = r
		}
	}
	c.list(e.k.scroll("rules:"+s.ID+e.topic), left, top+27, w-1, c.height()-top-28, len(list), func(c canvas, i int) int {
		const high = 31
		c.reach = true
		r := list[i]
		id := "rule-" + r.ID
		open := func() {
			e.flush(u)
			e.rule, e.colors, e.draft = r.ID, false, nil
			e.pat = patternEditor{}
		}
		over := c.hit(id, 0, 0, w, high-1, r.Description, open)
		if r.ID == e.rule {
			c.box(0, 0, w, high-1, 0, c.active)
		} else if over {
			c.box(0, 0, w, high-1, 0, blend(c.panel, c.hover, .6))
		}
		c.hit(id+"on", 8, 4, 38, 23, firstIf(r.Disabled, "Use it", "Do not use it"), func() { e.flush(u); e.draft = nil; r.Disabled = !r.Disabled; e.save(u, r) })
		c.drawSwitch(11, 6, !r.Disabled)
		col := c.fg
		if r.Disabled {
			col = c.sub
		}
		title := ruleName(r)
		c.text(on+8, 0, name-14, high-1, col, title)
		if r.Overridden || r.Own {
			tw := min(c.textW(title), name-26)
			c.dot(on+8+tw+9, high/2, 3, c.accent)
		}
		if t := examples[s.ID+"/"+r.ID]; t != "" && ex > 0 {
			f := face{fg: fg, bg: bg}
			if k := compiled[s.ID+"/"+r.ID]; k != nil {
				span{rule: k}.apply(&f, mode)
			}
			tw, _ := c.measure(t, 12, true, 0)
			c.box(on+name+13, 5, min(tw+11, ex), 21, 3, f.bg)
			c.area(on+name+13, 0, ex-2, high-1, func(c canvas) { c.mono(5, 0, ex-10, high-1, f.fg, t) })
		}
		level := max(1, r.Level)
		for n := range keywords.MaxLevel {
			x := w - steps - 8 + n*21
			c.touch(id+"s"+digits(n), x-2, 4, 21, 23, "From “"+levels[n]+"” on", touch{click: func() { e.flush(u); e.draft = nil; r.Level = n + 1; e.save(u, r) }})
			face := blend(c.panel, c.base, .8)
			if n+1 >= level {
				face = c.accent
			}
			c.outline(x, 7, 17, 17, 4, face, blend(c.border, c.fg, .15))
		}
		c.box(0, high-1, w, 1, 0, blend(c.panel, c.border, .7))
		return high
	})
}

func (e *ruleEditor) collection(c canvas, s *keywords.Set) {
	u, w := c.UI, c.width()
	set := *s
	put := func(list []keywords.Include) {
		set.Include = list
		if _, err := u.a.SaveRuleSet(set); err != nil {
			u.problem(err)
		}
		u.reloadRules()
	}
	c.scrolled(e.k, "collection", 0, 47, w, c.height()-48, 13, func(f *form) {
		f.table("files", len(s.Include), table{rowH: 36, sort: sorting{col: -1}},
			col{w: 24, draw: func(c canvas, i, w int) {
				if i > 0 {
					c.tool("cu"+s.Include[i].ID, 0, 6, 24, "up", "Move it up", false, func() {
						l := slices.Clone(s.Include)
						l[i-1], l[i] = l[i], l[i-1]
						put(l)
					})
				}
			}},
			col{name: "File, the top one wins", w: 120, fr: 1, text: func(i int) string {
				if x := u.set1(s.Include[i].ID); x != nil {
					return x.Name
				}
				return s.Include[i].ID + " is missing"
			}},
			col{name: "Rules at each step: click where it starts to show", w: 5*58 + 4, draw: func(c canvas, i, w int) {
				inc := s.Include[i]
				for n := range keywords.MaxLevel {
					on := n+1 >= max(1, inc.From)
					bg, fg, text := c.base, c.sub, ""
					if on {
						bg, fg, text = c.active, c.fg, digits(u.countRules(inc.ID, n+1, max(1, inc.From)))
						if n+1 <= e.step {
							bg, fg = c.accent, legibleOn(c.onAccent, c.accent, firstInk(brightness(c.accent) > .5, rgb(0x14161a), rgb(0xffffff)))
						}
					}
					c.outline(n*59, 5, 56, 26, 5, bg, c.border)
					c.hit("cs"+inc.ID+digits(n), n*59, 5, 56, 26, levels[n], func() {
						l := slices.Clone(s.Include)
						l[i].From = n + 1
						put(l)
					})
					tw := c.textW(text)
					c.text(n*59+(56-tw)/2, 5, tw+2, 26, fg, text)
				}
			}},
			col{w: 92, draw: func(c canvas, i, w int) {
				c.acts("cd"+s.Include[i].ID, w, btn{name: "Open", fn: func() { e.go1(u, s.Include[i].ID, "") }}, btn{icon: "x", tip: "Take it out", fn: func() { put(slices.Delete(slices.Clone(s.Include), i, i+1)) }})
			}})
		var opts []option
		opts = append(opts, option{name: "Add a set…"})
		for _, g := range setGroups(u.rules.Sets) {
			opts = append(opts, option{name: g.name, more: entry{kind: 'h'}})
			for _, x := range g.sets {
				if x.ID != s.ID && !slices.ContainsFunc(s.Include, func(i keywords.Include) bool { return i.ID == x.ID }) {
					opts = append(opts, option{value: x.ID, name: x.Name})
				}
			}
		}
		f.row(fix(220, func(f *form) {
			f.choose("", "", opts, func(id string) {
				if id != "" {
					put(append(slices.Clone(s.Include), keywords.Include{ID: id}))
				}
			})
		}), fix(110, func(f *form) {
			f.press(btn{name: "Load .ini…", fn: func() {
				u.loadSets(func(ids []string) {
					l := slices.Clone(s.Include)
					for _, id := range ids {
						l = append(l, keywords.Include{ID: id})
					}
					put(l)
				})
			}}, f.x, f.next(31), f.w, 31)
		}))
		f.note("Rules that have a step of their own inside a file keep it.")
	})
}

// output are the lines of the preview.
func (e *ruleEditor) output(u *UI) []string {
	if e.own != nil {
		return e.own
	}
	return e.samples(u, e.id)
}

func (e *ruleEditor) preview(c canvas, s *keywords.Set) {
	u, w := c.UI, c.width()
	f := c.form(e.k, 14, 0, w-28)
	c.label(14, 0, 80, 44, 14, c.fg, "Preview", font.Medium)
	x := w - 10
	put := func(b btn) {
		bw := f.widthOf(b)
		x -= bw
		f.press(b, x, 7, bw, 30)
		x -= 7
	}
	lines := e.output(u)
	var list []btn
	list = append(list, btn{name: firstIf(e.typing, "Done", "Paste your own"), pri: e.typing, fn: func() {
		if e.typing {
			e.own = strings.Split(strings.TrimRight(e.pasted, "\n"), "\n")
			e.own = e.own[:min(400, len(e.own))]
			e.examplesOf = nil
		} else {
			e.pasted = strings.Join(lines, "\n")
		}
		e.typing = !e.typing
	}})
	if t := u.current(); t != nil {
		list = append(list, btn{name: "Use this session", tip: "The last lines of the terminal", fn: func() { e.own, e.examplesOf, e.typing = t.lastLines(60), nil, false }})
	}
	if e.own != nil {
		list = append(list, btn{name: "Sample", tip: "Back to the sample", fn: func() { e.own, e.examplesOf, e.typing = nil, nil, false }})
	}
	need := 0
	for _, b := range list {
		need += f.widthOf(b) + 7
	}
	if need > w-260 && !e.typing {
		var menu []entry
		for _, b := range list {
			menu = append(menu, entry{name: b.name, note: b.tip, run: b.fn})
		}
		list = []btn{{name: "Text", icon: "more", fn: func() { u.openMenu(menu...) }}}
	}
	for _, b := range list {
		put(b)
	}
	f.slider("step", 88, 11, 150, e.step, 1, keywords.MaxLevel, func(n int) { e.step = n })
	about := levels[e.step-1] + ", " + digits(u.countRules(s.ID, e.step, 1)) + " of " + digits(u.countRules(s.ID, keywords.MaxLevel, 1)) + " rules"
	c.small(252, 0, x-260, 44, c.sub, about)
	bg, fg, mode := (&tab{ui: u}).colors()
	h := c.height() - 45
	c.box(1, 44, w-2, h, max(0, c.radius-1), bg)
	c.box(1, 44, w-2, 12, 0, bg)
	c.box(0, 44, w, 1, 0, c.border)
	if e.typing {
		b := f.bind(&e.pasted, true, opt{mono: true})
		f.field(b.ed, 1, 45, w-2, h-1, opt{mono: true})
		f.sync(b, &e.pasted)
		return
	}
	if !e.now.done() {
		return
	}
	if e.linesOf != e.now {
		e.linesOf, e.lines = e.now, map[string][]span{}
	}
	mark := func(r *rule) bool { return r.Set == e.id && r.ID == e.rule }
	pick := func(r *rule, word string) {
		if e.words && e.draft != nil {
			e.addWord(u, word)
			return
		}
		if r == nil {
			return
		}
		if r.Set != e.id {
			e.go1(u, r.Set, r.ID)
			return
		}
		e.flush(u)
		e.rule, e.topic, e.colors, e.draft = r.ID, "", false, nil
		e.pat = patternEditor{}
	}
	c.list(e.k.scroll("preview"), 1, 50, w-2, h-10, len(lines), func(c canvas, i int) int {
		spans, ok := e.lines[lines[i]]
		if !ok {
			spans = highlight(e.now.rules, lines[i])
			e.lines[lines[i]] = spans
		}
		c.reach = true
		c.painted("pv"+digits(i)+"-", 13, 0, w-28, 19, 12, bg, fg, mode, lines[i], spans, mark, pick)
		return 19
	})
}

// addWord puts text like a word that was clicked at the end of the pattern.
func (e *ruleEditor) addWord(u *UI, word string) {
	r := *e.draft
	next := rx.Row(rx.FromExample(strings.TrimSpace(word))).String()
	if r.Pattern != "text" && r.Pattern != "" {
		next = r.Pattern + `\s+` + next
	}
	r.Pattern, r.Literal = next, false
	*e.draft = r
	e.dirty = time.Now()
}

func (e *ruleEditor) right(c canvas, s *keywords.Set) {
	u := c.UI
	e.side.begin()
	if e.colors {
		c.scrolled(e.side, "colors", 0, 0, c.width(), c.height(), 15, e.palette)
		return
	}
	var now *keywords.Rule
	for i := range s.Rules {
		if s.Rules[i].ID == e.rule {
			now = &s.Rules[i]
		}
	}
	if now == nil {
		c.scrolled(e.side, "none", 0, 0, c.width(), c.height(), 15, func(f *form) {
			f.note("Choose a rule in the list, or click a colored word in the preview to see which rule did it.")
		})
		return
	}
	if e.draft == nil {
		r := *now
		e.draft = &r
	}
	c.scrolled(e.side, "rule:"+s.ID+"/"+e.rule, 0, 0, c.width(), c.height(), 15, func(f *form) { e.form(f, u, s, now) })
}

func (e *ruleEditor) form(f *form, u *UI, s *keywords.Set, now *keywords.Rule) {
	r := e.draft
	before := *r
	id := s.ID + "/" + e.rule
	y := f.named("Name", 31)
	f.inline("name:"+id, f.x, y, f.w, 31, r.Name, opt{hint: r.ID}, func(v string) { r.Name = v; e.dirty = time.Now().Add(450 * time.Millisecond) })
	if r.Description != "" {
		f.note(r.Description)
	}
	if r.Literal {
		y := f.named("Text", 31)
		f.inline("text:"+id, f.x, y, f.w, 31, r.Pattern, opt{mono: true}, func(v string) { r.Pattern = v; e.dirty = time.Now().Add(450 * time.Millisecond) })
	} else {
		f.pattern(&e.pat, "Pattern", &r.Pattern, false)
		f.toggle("Click words in the preview to add them", &e.words)
	}
	f.toggle("Match case", &r.MatchCase)
	groups := 0
	if !r.Literal {
		if re, err := rx.Compile(r.Pattern, false); err == nil {
			groups = len(re.Names()) - 1
		}
	}
	if groups > 0 {
		opts := options("0", "Everything that matches")
		for i := range groups {
			opts = append(opts, option{value: digits(i + 1), name: "Only the part in bracket " + digits(i+1)})
		}
		f.choose("Color", digits(r.Group), opts, func(v string) { r.Group = int(v[0] - '0'); e.dirty = time.Now() })
	}
	f.head("Color", "")
	what := firstIf(e.back, "b", "t")
	y = f.next(31)
	w := f.switchAt("What to color", f.x, y, 0, what, options("t", "Text", "b", "Background"), func(v string) { e.back = v == "b" })
	val := &r.Color
	if e.back {
		val = &r.Background
	}
	name := first(*val, "None")
	for _, p := range u.rules.Palette {
		if p.Name == *val {
			name = p.Label
		}
	}
	f.small(f.x+w+12, y, f.w-w-12, 31, f.sub, name)
	const size = 27
	per := max(1, (f.w+7)/(size+7))
	n := len(u.rules.Palette) + 1
	y = f.next((n+per-1)/per*(size+7) - 7)
	for i := range n {
		x, y := f.x+i%per*(size+7), y+i/per*(size+7)
		custom := i == n-1
		var col ink
		tip, on := "Any color", strings.HasPrefix(*val, "#")
		if !custom {
			p := u.rules.Palette[i]
			col, tip, on = u.tone(p.Name), p.Label, p.Name == *val
			f.hit(f.id("pc"), x, y, size, size, tip, func() { *val = p.Name; e.dirty = time.Now() })
		} else {
			if col = hex(*val, ink{}); !on {
				col = ink{}
			}
			f.hit(f.id("pc"), x, y, size, size, tip, func() {
				start := first(firstIf(on, *val, ""), "#ff8800")
				u.openForm(276, 260, func(f *form) {
					f.color(&e.pick, start, func(v string) { start = v; *val = v; e.dirty = time.Now().Add(200 * time.Millisecond) })
					f.buttons(btn{name: "Done", pri: true, right: true, fn: u.closePopover})
				})
			})
		}
		if on {
			f.canvas.box(x-3, y-3, size+6, size+6, 8, f.fg)
			f.canvas.box(x-1, y-1, size+2, size+2, 6, f.panel)
		}
		if col.A == 0 {
			f.outline(x, y, size, size, 5, f.base, f.sub)
			f.icon("plus", x+7, y+7, 13, f.sub)
		} else {
			f.canvas.box(x, y, size, size, 5, col)
		}
	}
	list := []btn{}
	for _, k := range [][2]string{{"bold", "Bold"}, {"underline", "Underline"}, {"reverse", "Reversed"}} {
		on := slices.Contains(strings.Split(r.Style, ","), k[0])
		list = append(list, btn{name: k[1], pri: on, fn: func() {
			l := slices.DeleteFunc(strings.Split(r.Style, ","), func(v string) bool { return v == "" || v == k[0] })
			if !on {
				l = append(l, k[0])
			}
			r.Style = strings.Join(l, ",")
			e.dirty = time.Now()
		}})
	}
	if e.back && *val != "" {
		list = append(list, btn{name: "No background", fn: func() { *val = ""; e.dirty = time.Now() }})
	}
	f.buttons(list...)
	level := max(1, r.Level)
	f.slide("Shown from step "+digits(level)+", "+levels[level-1], level, 1, keywords.MaxLevel, func(n int) { r.Level = n; e.dirty = time.Now().Add(60 * time.Millisecond) })
	if s.Builtin && !r.Own {
		f.note("Your changes are kept as your own version on top of the built-in set.")
	}
	drop := func() {
		e.draft, e.dirty = nil, time.Time{}
		if err := u.a.DeleteRule(s.ID, now.ID); err != nil {
			u.problem(err)
		}
		u.reloadRules()
	}
	if now.Own || !s.Builtin {
		f.button(btn{name: "Delete the rule…", danger: true, fn: func() {
			u.confirmDanger("Delete "+ruleName(*now)+"?", "", "Delete", func() { e.rule = ""; drop() })
		}})
	} else if now.Overridden {
		f.button(btn{name: "Restore the original", fn: drop})
	}
	f.later(func() {
		if e.draft == r && r.Pattern != before.Pattern && e.dirty.IsZero() {
			e.dirty = time.Now().Add(450 * time.Millisecond)
			u.wake()
		}
		if e.draft == r && r.MatchCase != before.MatchCase {
			e.dirty = time.Now()
		}
	})
}

// palette changes the colors that the rules use.
func (e *ruleEditor) palette(f *form) {
	u := f.UI
	f.head("Colors of the rules", "Every rule that uses a color follows. The left one is for dark terminals, the right one for light ones.")
	set := func(name, dark, light string) {
		if err := u.a.SetPaletteColor(name, dark, light); err != nil {
			u.problem(err)
		}
		u.reloadRules()
	}
	for _, p := range u.rules.Palette {
		f.gap = 0
		y := f.next(35)
		f.canvas.label(f.x, y, f.w-150, 34, 13, u.tone(p.Name), p.Label, font.Medium)
		x := f.x + f.w
		f.canvas.swatch("pal-"+p.Name+"l", x-34, y+4, 34, 26, hex(p.Light, ink{}), p.Label+", light", func(v string) { set(p.Name, p.Dark, v) })
		f.canvas.swatch("pal-"+p.Name+"d", x-74, y+4, 34, 26, hex(p.Dark, ink{}), p.Label+", dark", func(v string) { set(p.Name, v, p.Light) })
		if p.Changed {
			f.press(btn{name: "Reset", fn: func() { set(p.Name, "", "") }}, x-138, y+4, 56, 26)
		}
		f.canvas.box(f.x, y+34, f.w, 1, 0, blend(f.panel, f.border, .7))
	}
}

const paneTop = 41

// paneHead is the title of a pane, with the way to close it.
func (c canvas) paneHead(title, note string) {
	w := c.width()
	c.label(14, 0, w-60, paneTop, 15, c.fg, title, font.Medium)
	tw, _ := c.measure(title, 15, false, 0)
	c.small(tw+26, 1, w-tw-70, paneTop, c.sub, note)
	c.tool("pane-close", w-34, 7, 27, "x", "Hide this pane", false, c.hidePane)
	c.box(0, paneTop-1, w, 1, 0, c.border)
}

func firstTitle(t *tab) string {
	if t == nil {
		return ""
	}
	return t.title()
}

// monoText is text of the terminal font with a weight.
func (c canvas) monoText(x, y, w, h, size int, fg ink, s string, weight font.Weight) {
	c.area(x, y, w, h, func(c canvas) {
		l := c.labelOf(s, size, fg, monospace, false)
		l.Font.Weight = weight
		l.MaxLines = 1
		middle(c.gtx, l.Layout)
	})
}

// lastLines is the end of what the terminal has shown.
func (t *tab) lastLines(n int) []string {
	var out []string
	for l := range strings.SplitSeq(t.rowsText(max(-t.vt.ScrollbackLen(), t.vt.CursorPosition().Y-n+1), t.vt.CursorPosition().Y+1), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
