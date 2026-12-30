package desktop

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"gioui.org/op"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/store"
)

// ---- text on its way to a terminal

// Whole escape sequences, so that no rest of them stays.
var escapes = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|[\\]PX^_][^\x07\x1b]*(?:\x07|\x1b\\\\)?|[ -/]*[0-~])?")

func hiddenRune(r rune) bool {
	switch {
	case r == 0xad, r == 0x61c, r == 0x180e, r == 0x200b, r == 0x200e, r == 0x200f, r == 0xfeff:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2060 && r <= 0x2069, r >= 0xe0000 && r <= 0xe007f:
		return true
	}
	return false
}

// cleanText takes out what must not reach a terminal from the clipboard: control
// characters, and characters that cannot be seen.
func cleanText(text string) (out string, controls, hidden int) {
	controls = len(escapes.FindAllString(text, -1))
	text = escapes.ReplaceAllString(text, "")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	out = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == 0x2028 || r == 0x2029 || unicode.IsControl(r):
			controls++
			return -1
		case hiddenRune(r):
			hidden++
			return -1
		}
		return r
	}, text)
	return out, controls, hidden
}

// Some input methods deliver a paste as a text edit instead of a clipboard event.
func needsPasteCheck(r rune) bool {
	return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || hiddenRune(r)
}

var keyLine = regexp.MustCompile(`^[A-Za-z0-9+/]{77,}={0,2}$`)

// longLines counts lines of a certificate or key that are too long for many
// devices.
func longLines(text string) int {
	n := 0
	for l := range strings.SplitSeq(text, "\n") {
		if keyLine.MatchString(l) {
			n++
		}
	}
	return n
}

// breakUp is the same certificate with lines of 64 characters, as RFC 7468
// wants them.
func breakUp(text string) string {
	var out []string
	for l := range strings.SplitSeq(text, "\n") {
		for keyLine.MatchString(l) || len(out) > 0 && len(l) > 64 && len(out[len(out)-1]) == 64 && isKey(l) {
			out = append(out, l[:64])
			l = l[64:]
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func isKey(l string) bool {
	return strings.Trim(strings.TrimRight(l, "="), "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/") == ""
}

// lasts says how long something takes, for a person.
func lasts(s float64) string {
	switch {
	case s < 5:
		return "a few seconds"
	case s < 90:
		return "about " + digits(int(math.Ceil(s/5))*5) + " seconds"
	}
	return "about " + digits(int(math.Round(s/60))) + " minutes"
}

var sleeps = regexp.MustCompile(`\{\{sleep:(\d+)\}\}`)

// readable is a macro as a person reads it.
func readable(macro string) string {
	macro = strings.NewReplacer(`\r`, "\n", `\n`, "\n", `\t`, "\t", `\x03`, "^C", `\x1a`, "^Z", `\x1A`, "^Z").Replace(macro)
	macro = sleeps.ReplaceAllStringFunc(macro, func(s string) string {
		var ms int
		fmt.Sscanf(sleeps.FindStringSubmatch(s)[1], "%d", &ms)
		return fmt.Sprintf("(waits %g s)", float64(ms)/1000)
	})
	return strings.TrimSuffix(macro, "\n")
}

// ---- where it goes

func (u *UI) uncast(t *tab) {
	if _, ok := u.cast[t.info.ID]; !ok {
		return
	}
	delete(u.cast, t.info.ID)
	if len(u.cast) < 2 {
		u.cast = nil
		u.toast("Typing into several sessions has stopped.")
	} else {
		u.toast(t.title() + " does not get the shared keys any more.")
	}
}

// targets are the tabs that text typed into this one goes to.
func (u *UI) targets(t *tab) []*tab {
	if t == nil || !t.online() {
		return nil
	}
	if _, cast := u.cast[t.info.ID]; !cast || u.security.Strict() {
		return []*tab{t}
	}
	var tabs []*tab
	for _, v := range u.tabsInOrder() {
		if v.online() && u.cast[v.info.ID] == v.info.Generation {
			tabs = append(tabs, v)
		}
	}
	return tabs
}

func destinations(tabs []*tab) []app.MacroTarget {
	var ids []app.MacroTarget
	for _, t := range tabs {
		ids = append(ids, app.MacroTarget{Tab: t.info.ID, Generation: t.info.Generation, Guarded: t.info.Guarded(), Operation: store.NewID()})
	}
	return ids
}

// unchanged tells whether all destinations are still the connections that
// were looked at.
func (u *UI) unchanged(ids []app.MacroTarget) bool {
	return !slices.ContainsFunc(ids, func(id app.MacroTarget) bool {
		t := u.tabs[id.Tab]
		return t == nil || !t.online() || t.info.Generation != id.Generation || id.Operation != "" && t.info.Guarded() != id.Guarded
	})
}

const changedSince = "A connection changed. Look at the targets again before sending."

func anyProduction(tabs []*tab) bool {
	return slices.ContainsFunc(tabs, func(t *tab) bool { return t.info.Guarded() })
}

// into names one session, or counts several.
func into(tabs []*tab) string {
	if len(tabs) == 1 {
		return tabs[0].title()
	}
	return digits(len(tabs)) + " sessions"
}

// goesTo lists the sessions that get something, when that is worth a look.
func (f *form) goesTo(tabs []*tab) {
	if len(tabs) < 2 && !slices.ContainsFunc(tabs, func(t *tab) bool { return t.info.Guarded() || t.info.Session.Criticality > 0 }) {
		return
	}
	y := f.next(0)
	x := f.x
	for _, t := range tabs {
		name := t.title()
		if e := t.info.Endpoint; e != "" && e != name {
			name += " · " + e
		}
		w := min(f.textW(name)+31, f.w)
		s := t.info.Session
		more := 0
		if s.Criticality > 0 {
			more += 46
		}
		if t.info.Guarded() {
			more += 96
		}
		if x+w+more > f.x+f.w && x > f.x {
			x, y = f.x, y+33
		}
		w = min(w, f.w-more)
		f.outline(x, y, w+more, 27, 6, f.base, f.border)
		f.led(x+13, y+13, t)
		f.canvas.text(x+24, y, w-26, 27, f.fg, name)
		at := x + w + more - 8
		if t.info.Guarded() {
			at -= f.production(at, y+4, t.info.ProductionCheck != "") + 8
		}
		if s.Criticality > 0 {
			f.level(at, y, 27, s.Criticality)
		}
		x += w + more + 7
	}
	f.y = y + 27
}

// ---- several sessions at once

// broadcast types into several sessions, or ends that.
func (u *UI) broadcast() {
	if u.security.Strict() {
		return
	}
	if len(u.cast) > 0 {
		u.cast = nil
		return
	}
	var list []*tab
	for _, t := range u.ws().all() {
		if !t.blank && t.online() {
			list = append(list, t)
		}
	}
	if len(list) < 2 {
		u.toast("Connect at least two sessions in this workspace first.")
		return
	}
	d := u.show("Type into several sessions at once")
	d.width = 540
	ids := destinations(list)
	on := map[string]bool{}
	production := false
	for _, t := range list {
		on[t.info.ID] = !t.info.Guarded() // never chosen beforehand
		production = production || t.info.Guarded()
	}
	chosen := func() []*tab {
		var out []*tab
		for _, t := range list {
			if on[t.info.ID] {
				out = append(out, t)
			}
		}
		return out
	}
	all := func(v bool) func() {
		return func() {
			for _, t := range list {
				on[t.info.ID] = v
			}
		}
	}
	d.body = func(f *form) {
		f.plain("Every key goes to all of the chosen ones until you turn it off again, passwords as well." + firstIf(production, " Production is never chosen beforehand.", ""))
		f.table("share", len(list), table{height: 300, click: func(i int) { id := list[i].info.ID; on[id] = !on[id] }},
			col{w: 15, draw: func(c canvas, i, w int) { c.check("", 0, 8, on[list[i].info.ID], nil) }},
			col{name: "Session", w: 120, fr: 1, text: func(i int) string { return list[i].title() }},
			col{name: "Address", w: 100, fr: 1, dim: true, text: func(i int) string { return list[i].info.Endpoint }},
			col{w: 140, draw: func(c canvas, i, w int) {
				s := list[i].info.Session
				if list[i].info.Guarded() {
					w -= c.production(w, 7, list[i].info.ProductionCheck != "") + 8
				}
				if s.Criticality > 0 {
					c.level(w, 0, 32, s.Criticality)
				}
			}})
		if len(list) > 2 {
			f.buttons(btn{name: "Choose all", fn: all(true)}, btn{name: "Choose none", fn: all(false)})
		}
		now := chosen()
		d.danger = anyProduction(now)
		d.accept = firstIf(len(now) > 1, "Type into "+digits(len(now)), "Type into them")
		if d.danger {
			d.accept += ", with production"
		}
	}
	d.ready = func() string { return firstIf(len(chosen()) < 2, "Choose two or more", "") }
	d.ok("Type", func() error {
		if !u.unchanged(ids) {
			return errors.New(changedSince)
		}
		u.cast = map[string]int{}
		for _, t := range chosen() {
			u.cast[t.info.ID] = t.info.Generation
		}
		u.ws().full = false
		if t := u.current(); t == nil || u.cast[t.info.ID] == 0 {
			u.selectTab(chosen()[0])
		}
		return nil
	})
}

// share takes one session in or out of what is typed into several.
func (u *UI) share(t *tab) {
	if _, in := u.cast[t.info.ID]; in {
		delete(u.cast, t.info.ID)
		if len(u.cast) < 2 {
			u.cast = nil
		}
		return
	}
	run := func() {
		if len(u.cast) > 0 && t.online() {
			u.cast[t.info.ID] = t.info.Generation
		}
	}
	if t.info.Guarded() {
		u.confirmDanger("Type into "+t.title()+" as well?", "Production safeguards are on. Every key goes there too.", "Type into it", run)
		return
	}
	run()
}

// ---- results

// delivery is what one of several sessions made of a text.
type delivery struct {
	key, tab   string
	generation int
	name       string
	text       string
	macro      string
	job        *job
	err        string
	till       time.Time // the text is forgotten then
}

func (d *delivery) failed() bool {
	return d.err != "" || d.job != nil && (d.job.State == "failed" || d.job.State == "stopped" || d.job.Delivery == "rejected")
}

func (d *delivery) status() string {
	j := d.job
	switch {
	case d.err != "":
		return sentence(d.err)
	case j == nil:
		return "Queued"
	case j.State == "running":
		if j.File != "" {
			return j.File
		}
		if j.Size > 0 {
			return fmt.Sprintf("Line %d of %d", min(j.Done+1, j.Size), j.Size)
		}
		return "Sending"
	}
	s := first(sentence(j.Error), j.State)
	if j.State == "stopped" {
		s = "Canceled"
	} else if j.State == "done" {
		s = "Done"
	}
	if j.Submitted > 0 {
		s += ", " + plural(j.Submitted, "one line", "lines") + " sent"
	}
	if j.Delivery != "" {
		s += ", " + j.Delivery
	}
	return s
}

// deliver remembers what goes to several sessions, to show how it went.
func (u *UI) deliver(ids []app.MacroTarget, text, macro, retry string) bool {
	if len(ids) < 2 && retry == "" {
		return false
	}
	var rows []*delivery
	for _, id := range ids {
		t := u.tabs[id.Tab]
		d := &delivery{key: id.Operation, tab: id.Tab, generation: id.Generation, name: t.title() + " · " + t.info.Endpoint, macro: macro, till: time.Now().Add(5 * time.Minute)}
		if !t.info.Private {
			d.text = text
		}
		rows = append(rows, d)
	}
	for _, d := range u.deliveries {
		if retry != "" && d.key != retry || retry == "" && d.err == "" && (d.job == nil || d.job.State == "running") {
			rows = append(rows, d)
		}
	}
	u.deliveries = rows
	return true
}

func (u *UI) recordJob(j job) {
	for _, d := range u.deliveries {
		if d.key != "" && d.key == j.Operation {
			d.job = &j
			if j.State == "done" && j.Delivery != "rejected" {
				d.text = ""
			}
		}
	}
}

func (u *UI) failDelivery(ids []app.MacroTarget, tracked bool, err error) {
	u.post(func() {
		if !tracked {
			u.problem(err)
			return
		}
		for _, d := range u.deliveries {
			if slices.ContainsFunc(ids, func(id app.MacroTarget) bool { return id.Operation == d.key }) {
				d.err = err.Error()
			}
		}
	})
}

func (c canvas) resultsHeight() int {
	if len(c.deliveries) == 0 {
		return 0
	}
	return min(160, 34+len(c.deliveries)*27)
}

func (c canvas) results() {
	w, h := c.width(), c.height()
	c.strong(12, 3, 200, 28, c.fg, "Broadcast results")
	c.push("results", btn{name: "Dismiss"}, w-86, 5, 78, 24, func() { c.UI.deliveries = nil }, false)
	if c.sent == nil {
		c.UI.sent = newKeep()
	}
	list := c.deliveries
	c.list(c.UI.sent.scroll("rows"), 6, 32, w-12, h-34, len(list), func(c canvas, i int) int {
		d, w := list[i], w-12
		if !d.till.IsZero() && c.gtx.Now.After(d.till) {
			d.text = ""
		}
		t := c.tabs[d.tab]
		c.led(12, 13, t)
		c.text(24, 0, w/3, 27, c.fg, d.name)
		right := w - 6
		if d.job != nil && d.job.State == "running" {
			c.push("stopd"+d.key, btn{name: "Stop"}, right-54, 1, 54, 24, func() { c.a.StopJob(d.job.ID) }, false)
			right -= 62
		}
		if d.failed() && d.text != "" && c.unchanged([]app.MacroTarget{{Tab: d.tab, Generation: d.generation}}) {
			c.push("retry"+d.key, btn{name: "Look at it again"}, right-124, 1, 124, 24, func() { c.retry(d) }, false)
			right -= 132
		}
		fg := c.sub
		if d.failed() {
			fg = c.warn
		}
		c.text(24+w/3+10, 0, right-44-w/3, 27, fg, d.status())
		return 27
	})
}

func (u *UI) retry(d *delivery) {
	t := u.tabs[d.tab]
	if t == nil {
		return
	}
	if d.macro == "" {
		u.pasteDialog([]*tab{t}, d.text, d.key, u.pasteEnter())
		return
	}
	text, macro := d.text, d.macro
	u.sendDialog("Repeat all of "+macro+", after a look at what already ran, on ", []*tab{t}, readable(text), "Send", true, func() {
		u.runMacro(destinations([]*tab{t}), macro, text, "", d.key)
	})
}

func (u *UI) runMacro(ids []app.MacroTarget, name, text, selection, retry string) {
	if !u.unchanged(ids) {
		u.say(changedSince, true)
		return
	}
	tracked := u.deliver(ids, text, first(name, "Macro"), retry)
	for _, id := range ids {
		u.tabs[id.Tab].mark()
	}
	go func() {
		if err := u.a.RunMacroAt(ids, name, text, selection); err != nil {
			u.failDelivery(ids, tracked, err)
		}
	}()
}

// ---- paste

// paste reads the clipboard. What deserves a look is shown first.
func (u *UI) paste(t *tab, look bool) {
	tabs := u.targets(t)
	ids := destinations(tabs)
	if len(ids) == 0 {
		return
	}
	u.read(func(s string) {
		if u.current() != t || u.top() != nil || u.pop != nil {
			return
		}
		if !u.unchanged(ids) || !slices.Equal(tabs, u.targets(t)) {
			u.say(changedSince, true)
			return
		}
		u.pasteInto(t, s, look)
	})
}

func (u *UI) pasteText(t *tab, s string) { u.pasteInto(t, s, false) }

// History and "Type it" explicitly promise insertion without Enter. They
// target one session even when clipboard pastes go to several.
func (u *UI) typeInto(t *tab, s string) {
	tabs := []*tab{t}
	if u.needsLook(s, tabs) {
		u.pasteDialog(tabs, s, "", false)
		return
	}
	u.sendPaste(destinations(tabs), s, "", "", false)
	u.focusOn(t)
}

func (u *UI) pasteEnter() bool {
	return u.state.Settings.PasteEnter && !u.security.Strict()
}

func (u *UI) pasteInto(t *tab, s string, look bool) {
	tabs := u.targets(t)
	if s == "" || len(tabs) == 0 {
		return
	}
	// Review the original clipboard before stripping trailing line breaks.
	// An Enter added by the profile must also trigger production review.
	enter := u.pasteEnter()
	if look || u.needsLook(s, tabs) || enter && anyProduction(tabs) {
		u.pasteDialog(tabs, s, "", enter)
		return
	}
	u.sendPaste(destinations(tabs), s, "", "", enter)
}

// needsLook goes by what can be known, never by what a text may mean.
func (u *UI) needsLook(s string, tabs []*tab) bool {
	guard := u.state.Settings.PasteGuard
	if u.security.Strict() || guard == "always" || len(tabs) > 1 {
		return true
	}
	text, controls, hidden := cleanText(s)
	if controls > 0 || hidden > 0 {
		return true
	}
	// Include even a single, trailing Enter. "production" is the existing
	// opt-out for ordinary pastes. It cannot turn off production checks.
	return strings.Contains(text, "\n") && (guard != "production" || anyProduction(tabs))
}

// Apply the same ending to direct, edited and retried pastes. Never turn a
// blank or filtered clipboard into an Enter on an existing command line.
func pastePayload(s string, enter bool) (string, bool) {
	text, _, _ := cleanText(s)
	text = strings.TrimRight(text, "\n")
	return text, enter && strings.TrimSpace(text) != ""
}

func (u *UI) sendPaste(ids []app.MacroTarget, s, pace, retry string, enter bool) {
	if !u.unchanged(ids) {
		u.say(changedSince, true)
		return
	}
	text, submit := pastePayload(s, enter)
	if text == "" {
		return
	}
	tracked := u.deliver(ids, text, "", retry)
	for _, id := range ids {
		t := u.tabs[id.Tab]
		if submit || strings.Contains(text, "\n") {
			t.mark()
		}
		t.typed()
		bracket := t.bracket
		op := id.Operation
		if !tracked {
			op = ""
		}
		go func() {
			if err := u.a.PasteInputAt(id.Tab, id.Generation, text, bracket, submit, pace, op); err != nil {
				u.failDelivery([]app.MacroTarget{id}, tracked, err)
			}
		}()
	}
}

func (u *UI) pasteDialog(tabs []*tab, raw, retry string, enter bool) {
	ids := destinations(tabs)
	d := u.show("Paste into " + into(tabs) + "?")
	d.width = 740
	text, controls, hidden := cleanText(raw)
	trailing := strings.HasSuffix(text, "\n")
	text = strings.TrimRight(text, "\n")
	production := anyProduction(tabs)
	review := retry != "" || production && len(tabs) > 1
	approved := false
	var pace string
	var how *app.PaceInfo
	// PaceOf reads local session state. Choose the console, if any, before
	// layout so the buttons don't move as the user starts clicking.
	for _, id := range ids {
		if p, err := u.a.PaceOf(id.Tab); err == nil && (how == nil || p.Console) {
			how = &p
			if p.Console {
				break
			}
		}
	}
	// Base the initial size on the clipboard, not the changing dialog height.
	editorHeight := min(330, max(120, 20*(strings.Count(text, "\n")+2)))
	bracketed := !slices.ContainsFunc(tabs, func(t *tab) bool { return !t.bracket })
	d.body = func(f *form) {
		f.goesTo(tabs)
		body := strings.TrimRight(text, "\n")
		switch {
		case body == "":
			f.warns("No text to paste. Type a command or cancel.")
		case enter && strings.TrimSpace(body) != "":
			f.warns("This profile sends Enter after every paste. All commands can run immediately.")
		case strings.Contains(body, "\n"):
			f.warns("Line breaks can run commands immediately. The last line stays at the prompt.")
		case trailing || body != text:
			f.warns("Trailing line breaks will be removed. The command stays at the prompt.")
		}
		if controls+hidden > 0 {
			var what []string
			if controls > 0 {
				what = append(what, plural(controls, "one control character", "control characters"))
			}
			if hidden > 0 {
				what = append(what, plural(hidden, "one invisible character", "invisible characters"))
			}
			f.warns(sentence(strings.Join(what, " and ")) + " taken out. Such characters can hide what a text really does.")
		}
		if !u.unchanged(ids) {
			f.fails("A destination disconnected or reconnected. Close this window and choose the targets again.")
		}
		if review {
			f.toggle(firstIf(retry != "", "I checked which lines already ran, and what is left to send below", "Send this to the production devices above"), &approved)
		}
		before := text
		height := editorHeight
		if d.win.maximized || d.win.size.Y > 0 {
			height = max(120, f.room-225)
		}
		f.area("Text to paste (editable)", &text, height, opt{wait: true})
		if text != before {
			clean, removed, invisible := cleanText(text)
			text = clean
			controls += removed
			hidden += invisible
			trailing = strings.HasSuffix(text, "\n")
		}
		if n := longLines(text); n > 0 {
			f.warns(firstIf(n == 1, "One line of the certificate or key is", digits(n)+" lines of the certificate or key are") + " longer than usual. Many devices cut long lines.")
			f.button(btn{name: "Break it into lines of 64", fn: func() { text = breakUp(text) }})
		}
		if bracketed {
			f.note("The receiving program requested bracketed paste. It decides how to handle line breaks.")
		}
		if how != nil {
			f.box(func(f *form) {
				now := first(pace, how.Pace)
				y := f.next(31)
				f.canvas.text(f.x, y, 200, 31, f.fg, firstIf(how.Console, "Console paste speed", "Paste speed"))
				opts := options("strict", "Strict", "echo", "Best effort", "fixed", "Fixed delay", "fast", "All at once")
				f.switchAt("pace", f.x+f.w-f.segWidth(opts), y, 0, now, opts, func(v string) { pace = v })
				switch now {
				case "strict":
					f.note("Waits for the device to echo each line before sending Enter. Asks you if a line can’t be verified.")
				case "echo":
					s := "Checks the device’s echo when possible. A prompt alone doesn’t confirm success."
					if how.PerSecond > 0 {
						s += " Estimated time at this speed is " + lasts(float64(len(text))/float64(how.PerSecond)*1.4) + "."
					}
					f.note(s)
				case "fixed":
					f.note("Uses the delays configured for this session without checking the device’s echo.")
				default:
					if how.Console {
						f.warns("A slow console may drop characters or merge lines at this speed.")
					} else {
						f.note("Sends the text without waiting for the device to echo it.")
					}
				}
			})
		}
		n := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
		d.accept = "Paste " + plural(n, "the line", "lines")
	}
	d.danger = production
	d.click = firstIf(production, "This is production. "+shortcut("Ctrl+Enter")+" or the button pastes it.", "")
	d.ready = func() string {
		switch {
		case !u.unchanged(ids):
			return "A destination changed"
		case review && !approved:
			return "Confirm it with the switch above"
		case strings.TrimRight(text, "\n") == "":
			return "Nothing to paste"
		}
		return ""
	}
	d.ok("Paste", func() error {
		s, p := text, pace
		u.later(func() { u.sendPaste(ids, s, p, retry, enter) })
		return nil
	})
}

// sendDialog is the question before a button runs.
func (u *UI) sendDialog(title string, tabs []*tab, text, accept string, danger bool, run func()) {
	ids := destinations(tabs)
	d := u.show(title + into(tabs) + "?")
	d.width = 580
	d.body = func(f *form) {
		if !u.unchanged(ids) {
			f.fails("A destination changed. Close this window and try again.")
		}
		f.goesTo(tabs)
		if text != "" {
			f.view("", text, min(240, 24+18*(strings.Count(text, "\n")+1+len(text)/90)))
		} else if len(tabs) < 2 {
			f.plain("It runs in " + into(tabs) + ".")
		}
	}
	d.danger = danger
	d.ready = func() string { return firstIf(u.unchanged(ids), "", "A destination changed") }
	d.ok(firstIf(len(tabs) > 1, "Send to all "+digits(len(tabs)), accept), func() error { u.later(run); return nil })
}

func (c canvas) wakeAt(t time.Time) { c.gtx.Execute(op.InvalidateCmd{At: t}) }
