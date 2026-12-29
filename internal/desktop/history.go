package desktop

import (
	"errors"
	"slices"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
)

// historyPane only receives filtered entries. In STIG mode it can navigate
// the terminal's existing positions without reading or keeping commands.
type historyPane struct {
	t         *tab
	positions bool // STIG mode, local scroll positions only
	strict    bool
	k         *keep
	from      string // window, earlier or device
	text      string // what is searched
	only      string // all, config or root
	at        string // the chosen command
	focused   bool
	marked    bool // the terminal draws a marker, without making a selection
	markRow   int  // absolute first physical row of the command
	seek      bool // wait for current occurrence counts before jumping
	missing   bool // terminal scrollback can be shorter than the command log
	foot      int  // height of the lower part

	mine    []history.Typed
	unsaved string
	busy    bool
	fresh   bool // mine is as the terminal is
	seq     int
	readAt  time.Time
	took    time.Duration

	earlier *app.EarlierCommands
	trouble string // why the earlier ones cannot be read
	reading bool

	theirs *app.DeviceHistory
	plan   *app.HistoryPlan
	planAt int
	planOn time.Time
	ask    string // the command that asks
	asking bool
	failed string

	// What the list shows, worked out again when one of these changes.
	stale  bool
	shown  string
	all    int
	levels []string
	rows   []typedRow
}

type typedRow struct {
	kind byte // 'v' an earlier session, 'p' a place, 'c' a command
	at   where
	e    given
	key  string
}

// STIG permits navigating the open terminal, never collecting commands.
// Private sessions and machine policy take precedence over these shortcuts.
func (u *UI) historyPositions(t *tab) bool {
	return u.security.Strict() && t != nil && !t.info.Private && !t.info.Deleted &&
		!model.FilesOnly(t.info.Session.Protocol) && !slices.Contains(app.MachineRestrictions(u.a), "commandHistory")
}

func (u *UI) history(t *tab) *historyPane {
	h := u.typed
	if h == nil || h.t != t || h.strict != u.security.Strict() || h.positions != u.historyPositions(t) {
		u.dropHistory()
		h = &historyPane{t: t, k: newKeep(), from: "window", only: "all"}
		h.strict, h.positions = u.security.Strict(), u.historyPositions(t)
		u.typed = h
	}
	return h
}

// dropHistory forgets what the pane has shown.
func (u *UI) dropHistory() {
	if h := u.typed; h != nil {
		h.unmark()
		u.typed = nil
	}
}

func (h *historyPane) unmark() {
	h.seek, h.missing = false, false
	h.marked = false
}

func (h *historyPane) key(e given) string {
	if h.from == "window" {
		// Locations change as old rows expire or a command is repeated.
		return digits(e.SessionRow())
	}
	return digits(e.visit) + "/" + digits(e.index)
}

// read fetches what was typed, not more often than it can be done with ease.
func (h *historyPane) read(c canvas) {
	u, t := c.UI, h.t
	if h.from != "window" || h.busy || h.fresh && h.seq == t.seq {
		return
	}
	if h.strict && !h.positions {
		return
	}
	if h.positions {
		h.readPositions()
		return
	}
	if at := h.readAt.Add(max(500*time.Millisecond, 10*h.took)); c.gtx.Now.Before(at) {
		c.wakeAt(at)
		return
	}
	h.busy, h.fresh, h.seq = true, true, t.seq
	id := t.info.ID
	go func() {
		began := time.Now()
		l, err := u.a.Commands(id)
		took := time.Since(began)
		u.post(func() {
			h.busy, h.took, h.readAt = false, took, time.Now()
			if err == nil && u.typed == h && h.from == "window" {
				h.mine, h.unsaved, h.stale = l.List, l.Unsaved, true
				slices.Reverse(h.mine)
				h.findCommand()
			}
		})
	}()
}

// readPositions reuses the last-output bookmarks. Rows that have scrolled
// away stay disabled until the oldest bookmark is dropped or the tab closes.
func (h *historyPane) readPositions() {
	h.mine = h.mine[:0]
	for _, line := range slices.Backward(h.t.marks) {
		h.mine = append(h.mine, history.HiddenLocation(line))
	}
	h.seq, h.fresh, h.stale = h.t.seq, true, true
	h.findCommand()
}

// readEarlier asks for the vault when that is locked.
func (h *historyPane) readEarlier(u *UI) {
	if h.reading {
		return
	}
	h.reading, h.trouble = true, ""
	id := h.t.info.ID
	go func() {
		l, err := u.a.EarlierCommands(id)
		u.post(func() {
			h.reading, h.stale = false, true
			if u.typed != h || h.from != "earlier" || u.state.Vault.Locked {
				return
			}
			if err != nil {
				h.earlier, h.trouble = nil, err.Error()
				return
			}
			h.earlier = &l
		})
	}()
}

// look follows the prompt, which can be another one after "enable" or "sudo -i".
func (h *historyPane) look(c canvas) {
	u, t := c.UI, h.t
	if h.plan != nil && h.planAt == t.seq {
		return
	}
	if at := h.planOn.Add(400 * time.Millisecond); c.gtx.Now.Before(at) {
		c.wakeAt(at)
		return
	}
	h.planAt, h.planOn = t.seq, c.gtx.Now
	id, seq := t.info.ID, t.seq
	go func() {
		p, err := u.a.PlanHistory(id)
		u.post(func() {
			if u.typed != h || h.planAt != seq {
				return
			}
			if err != nil {
				h.failed = err.Error()
				p.Why = "it cannot be asked now"
			}
			h.plan = &p
			known := slices.ContainsFunc(p.Sources, func(s history.Source) bool { return s.Command == h.ask })
			if !known && (h.ask == "" || len(p.Sources) > 0) {
				h.ask = ""
				if len(p.Sources) > 0 {
					h.ask = p.Sources[0].Command
				}
			}
		})
	}()
}

func (h *historyPane) source() []given {
	switch h.from {
	case "earlier":
		if h.earlier == nil {
			return nil
		}
		var out []given
		for i, v := range h.earlier.Visits {
			out = append(out, givens(v.List, i+1)...)
		}
		slices.Reverse(out)
		return out
	case "device":
		if h.theirs == nil {
			return nil
		}
		return givens(onceEach(h.theirs.Entries), 0)
	}
	return givens(h.mine, 0)
}

func (h *historyPane) words() []string { return strings.Fields(strings.ToLower(h.text)) }

// sort works out the rows of the list.
func (h *historyPane) sort() {
	if now := h.from + "\x00" + h.text + "\x00" + h.only; h.stale || now != h.shown {
		if now != h.shown {
			h.k.scroll("typed").top()
		}
		h.shown, h.stale = now, false
	} else {
		return
	}
	list := h.source()
	h.all, h.levels = len(list), nil
	for _, l := range []string{"config", "root"} {
		in := func(e given) bool { return atLevel(e.Typed, l) }
		if n := slices.IndexFunc(list, in); n >= 0 && slices.ContainsFunc(list, func(e given) bool { return !in(e) }) {
			h.levels = append(h.levels, l)
		}
	}
	only, words := h.only, h.words()
	if !slices.Contains(h.levels, only) {
		only = "all"
	}
	list = slices.DeleteFunc(list, func(e given) bool { return !atLevel(e.Typed, only) || !fitsWords(e.Typed, words) })
	h.rows = nil
	for _, p := range places(list) {
		if p.visit > 0 {
			h.rows = append(h.rows, typedRow{kind: 'v', at: p})
		}
		if p.who != "" || len(p.way) > 0 {
			h.rows = append(h.rows, typedRow{kind: 'p', at: p})
		}
		for _, e := range p.list {
			h.rows = append(h.rows, typedRow{kind: 'c', e: e, key: h.key(e)})
		}
	}
}

func (h *historyPane) commands() (out []given) {
	for _, r := range h.rows {
		if r.kind == 'c' {
			out = append(out, r.e)
		}
	}
	return
}

func (h *historyPane) copyable() string {
	var b strings.Builder
	for _, e := range slices.Backward(h.commands()) {
		if !e.Hidden {
			b.WriteString(e.Command + "\n")
		}
	}
	return b.String()
}

func (h *historyPane) choose(r typedRow, show bool) {
	if show || h.at != r.key {
		h.unmark()
	}
	h.at = r.key
	h.seek = show && h.from == "window" && (h.positions || r.e.RowsBack > 0)
	h.findCommand()
}

// Use the current count of identical lines, never the count from an old row
// or a menu opened before another copy of the command appeared.
func (h *historyPane) findCommand() {
	if !h.seek || h.busy || h.seq != h.t.seq {
		return
	}
	h.seek, h.missing = false, true
	t := h.t
	if t.vt == nil || t.vt.IsAltScreen() {
		return
	}
	for _, e := range h.mine {
		if digits(e.SessionRow()) != h.at {
			continue
		}
		var row int
		var ok bool
		if h.positions {
			row = e.SessionRow()
			ok = row >= t.vt.gone && slices.Contains(t.marks, row)
		} else {
			row, ok = t.locateLine(e)
		}
		if ok {
			h.marked, h.missing, h.markRow = true, false, row
			t.selected = false
			t.vt.SetScrollOffset(max(0, min(t.rows/3-t.rowOf(row), t.vt.ScrollbackLen())))
			t.ui.wake()
		}
		return
	}
}

func (h *historyPane) expired(r typedRow) bool {
	if h.positions {
		return h.t.vt == nil || r.e.SessionRow() < h.t.vt.gone || !slices.Contains(h.t.marks, r.e.SessionRow())
	}
	return h.from == "window" && (r.e.RowsBack == 0 || r.key == h.at &&
		(h.missing || h.marked && h.t.vt != nil && h.markRow < h.t.vt.gone))
}

// put types a command at the prompt, without Enter.
func (h *historyPane) put(u *UI, e given) {
	if e.Hidden {
		return
	}
	if e.Cut {
		u.toast("The device has shown only a part of this command")
		return
	}
	u.typeInto(h.t, e.Command)
}

func (h *historyPane) move(by int) {
	at := slices.IndexFunc(h.rows, func(r typedRow) bool { return r.kind == 'c' && r.key == h.at })
	for i := at + by; i >= 0 && i < len(h.rows); i += by {
		if h.rows[i].kind == 'c' {
			h.choose(h.rows[i], true)
			h.k.scroll("typed").scrollTo(i)
			return
		}
	}
}

// toggleHistory opens the pane, goes to its search, or closes it from there.
func (u *UI) toggleHistory() {
	h := u.typed
	if u.pane == "history" && h != nil && !h.focused {
		h.k.auto = nil
		u.focusOnSearch(h)
		return
	}
	if u.pane == "history" {
		u.hidePane()
		return
	}
	u.togglePane("history")
}

func (u *UI) focusOnSearch(h *historyPane) {
	if b := h.k.eds[&h.text]; b != nil {
		u.focus = b.ed
		b.ed.SetCaret(b.ed.Len(), 0)
		u.wake()
	}
}

// hidePane closes the pane, and gives the keyboard back to the terminal.
func (u *UI) hidePane() {
	u.pane = ""
	u.saveLook()
	u.refocus()
}

func (c canvas) historyPane() {
	u, t := c.UI, c.current()
	w, ht := c.width(), c.height()
	c.paneHead("Command history", "")
	if t == nil || model.FilesOnly(t.info.Session.Protocol) {
		f := c.form(newKeep(), 13, paneTop+13, w-26)
		f.note("Open a session to see its commands.")
		u.dropHistory()
		return
	}
	h := u.history(t)
	h.k.begin()
	if t.info.Commands != "saved" && h.from == "earlier" {
		h.from, h.earlier = "window", nil
	}
	if u.state.Vault.Locked && h.earlier != nil {
		// What came from the vault goes with it.
		h.earlier, h.trouble, h.stale = nil, "the vault is locked", true
	}
	h.read(c)
	h.sort()

	f := c.form(h.k, 13, paneTop+11, w-26)
	f.gap = 9
	if h.strict {
		if h.positions {
			f.note("STIG mode shows recent locations only. Select a row to go to the original terminal output.")
		} else {
			f.note("Command history is disabled for this session.")
			return
		}
	} else {
		from := []option{{value: "window", name: "This session"}}
		if t.info.Commands == "saved" {
			from = append(from, option{value: "earlier", name: "Earlier"})
		}
		from = append(from, option{value: "device", name: "On the device"})
		f.switchAt("from", f.x, f.next(31), f.w, h.from, from, func(v string) {
			h.from, h.at, h.fresh = v, "", false
			h.unmark()
			if h.from == "earlier" {
				h.readEarlier(u)
			} else {
				h.earlier = nil
			}
			h.sort()
		})
	}
	if h.from == "device" {
		h.look(c)
		h.question(f)
	}
	has := h.from == "window" || h.from == "earlier" && h.earlier != nil || h.from == "device" && h.theirs != nil
	if has {
		if !h.positions {
			h.search(f)
		}
		y := f.next(27)
		f.small(f.x, y, 120, 27, c.sub, "Newest first")
		cmds := h.commands()
		n := len(cmds)
		count := digits(n)
		if n != h.all {
			count += " of " + digits(h.all)
		}
		x := f.x + f.w
		if h.positions {
			x -= 27
			c.tool("typed-purge", x, y, 27, "trash", "Clear terminal locations", false, func() {
				t.marks = nil
				u.dropHistory()
			})
		} else if h.from != "device" {
			x -= 27
			c.tool("typed-purge", x, y, 27, "trash", "Purge the commands of this session", false, func() { u.purge(t) })
		}
		if slices.ContainsFunc(cmds, func(e given) bool { return !e.Hidden }) {
			x -= 27
			c.tool("typed-copy", x, y, 27, "copy", "Copy visible commands, skipping hidden entries", false, func() {
				if text := h.copyable(); text != "" {
					u.copy(text)
				}
			})
		}
		tw, _ := c.measure(count, 12, false, 0)
		f.small(x-tw-6, y, tw+4, 27, c.sub, count)
	}
	top := f.y + 4
	bottom := ht
	if h.from != "device" && !h.strict && !u.isOff("commandHistory") {
		bottom -= h.foot
		c.box(0, bottom, w, 1, 0, c.border)
		g := c.form(h.k, 13, bottom+11, w-26)
		g.gap = 8
		h.keeping(g)
		if n := g.y + 11 - bottom; n != h.foot {
			h.foot = n
			u.wake()
		}
	}
	if len(h.rows) == 0 {
		h.none(c.form(h.k, 13, top+4, w-26))
		return
	}
	c.list(h.k.scroll("typed"), 0, top, w-2, bottom-top, len(h.rows), func(c canvas, i int) int { return h.row(c, i, w-2) })
}

func (h *historyPane) search(f *form) {
	u := f.UI
	y := f.next(31)
	w := f.w
	if len(h.levels) > 0 {
		opts := options("all", "All levels")
		for _, l := range h.levels {
			opts = append(opts, option{value: l, name: firstIf(l == "config", "Configuration", "Privileged")})
		}
		w -= 140
		only := h.only
		if !slices.Contains(h.levels, only) {
			only = "all"
		}
		f.dropdown("level", f.x+w+8, y, 132, only, opts, func(v string) { h.only = v })
	}
	b := f.bind(&h.text, false, opt{focus: true})
	h.focused = f.gtx.Focused(b.ed)
	for {
		e, ok := f.gtx.Event(key.Filter{Focus: b.ed, Name: key.NameUpArrow}, key.Filter{Focus: b.ed, Name: key.NameDownArrow}, key.Filter{Focus: b.ed, Name: key.NameEscape})
		if !ok {
			break
		}
		if k, ok := e.(key.Event); ok && k.State == key.Press {
			switch k.Name {
			case key.NameUpArrow:
				h.move(-1)
			case key.NameDownArrow:
				h.move(1)
			default:
				if h.text == "" {
					f.later(u.hidePane)
				}
				h.text = ""
				b = f.bind(&h.text, false, opt{})
			}
		}
	}
	f.field(b.ed, f.x, y, w, 31, opt{hint: "Command or interface", icon: "search", submit: func() {
		for _, r := range h.rows {
			if r.kind == 'c' && r.key == h.at {
				h.put(u, r.e)
				return
			}
		}
		h.move(1)
	}})
	f.sync(b, &h.text)
	if h.text != "" {
		f.tool(f.id("clear"), f.x+w-28, y+3, 25, "x", "Clear the search", false, func() { h.text = ""; u.focusOnSearch(h) })
	}
}

// none says why there is nothing to see.
func (h *historyPane) none(f *form) {
	u, t := f.UI, h.t
	f.gap = 10
	switch {
	case h.from == "window" && h.all > 0, h.from == "earlier" && h.all > 0, h.from == "device" && h.all > 0:
		f.note("No command has all of these words.")
	case h.positions:
		f.note("No command locations yet.")
	case h.from == "window" && t.info.Commands != "off":
		f.note("Commands appear after Enter. Sensitive or unrecognized text is hidden.")
	case h.from == "window":
		f.note(firstIf(u.isOff("commandHistory"), "The administrator of this computer has turned off that commands are kept.", "The commands of this session are not kept.") + " The device may have a list of its own.")
	case h.from == "earlier" && h.reading:
		f.note("Reading…")
	case h.from == "earlier" && h.earlier == nil:
		f.note("They cannot be read: " + first(h.trouble, "the vault is locked") + ".")
		f.button(btn{name: "Unlock and show them", icon: "lock", fn: func() { h.readEarlier(u) }})
	case h.from == "earlier":
		f.note("Nothing was saved of earlier sessions yet.")
	case h.theirs != nil:
		f.note("The device has no commands in its list.")
	}
	if h.from == "earlier" && h.earlier != nil && h.earlier.Damaged > 0 {
		f.warns(capital(many(h.earlier.Damaged, "part", "parts")) + " of what was saved cannot be read. It was damaged, or sealed with a key that is gone.")
	}
}

func (h *historyPane) row(c canvas, i, w int) int {
	r := h.rows[i]
	const pad = 8
	switch r.kind {
	case 'v':
		c.label(pad+6, 8, w-2*pad-12, 24, 13, c.fg, visitTime(h.earlier.Visits[r.at.visit-1], c.gtx.Now), font.Medium)
		return 32
	case 'p':
		return h.placeRow(c, r.at, w)
	}
	u, e := c.UI, r.e
	on := r.key == h.at
	words := h.words()
	var time1 string
	if h.positions {
		time1 = "Line " + digits(e.SessionRow()+1)
	} else if e.At > 0 {
		time1 = clockTime(e.At, c.gtx.Now)
	} else {
		time1 = e.When
	}
	tw, _ := c.measure(time1, 12, false, 0)
	right := w - pad - 6 - tw
	if e.Refused != "" {
		rw, _ := c.measure("refused", 12, false, 0)
		right -= rw + 9
	}
	left, cw := pad+6, right-pad-6-9
	lines := 18
	if on {
		_, n := c.measure(e.Command, 12, true, cw)
		lines = max(18, n)
	}
	high := lines + 8
	expired := h.expired(r)
	if on && expired {
		high += 20
	}
	id := "typed" + h.t.info.ID + digits(i)
	if on {
		if !e.Hidden {
			high += 34
		}
		c.box(pad, 0, w-2*pad, high, min(c.radius, 5), c.active)
	}
	inner := c
	inner.reach = false
	if inner.touch(id, pad, 0, w-2*pad, high, e.Refused, touch{
		click:  func() { h.choose(r, true) },
		double: func() { h.put(u, e) },
		menu: func() {
			h.choose(r, false)
			items := []entry{heading("Command")}
			if h.from == "window" && !expired {
				items = append(items, entry{name: "Show in the window", icon: "search", run: func() { h.choose(r, true) }})
			}
			if e.Hidden {
				if len(items) > 1 {
					u.openMenu(items...)
				}
				return
			}
			items = append(items, entry{name: "Put at the prompt", icon: "note", off: e.Cut, run: func() { h.put(u, e) }}, entry{name: "Copy", icon: "copy", run: func() { u.copy(e.Command) }})
			if len(e.Path) > 0 && e.Known {
				items = append(items, entry{name: "Copy with context", icon: "copy", run: func() { u.copy(withWay(e.Typed)) }})
			}
			u.openMenu(items...)
		},
	}) && !on {
		c.box(pad, 0, w-2*pad, high, min(c.radius, 5), c.hover)
	}
	command := e.Command
	if e.Cut {
		command += "…"
	}
	if on {
		c.para(left, 4, cw, 12, c.fg, command, true)
	} else {
		c.found(left, 4, cw, 18, 12, c.fg, command, words, true)
	}
	if e.Refused != "" {
		c.small(right, 4, w, 18, c.warn, "refused")
	}
	c.small(w-pad-6-tw, 4, tw+3, 18, c.sub, time1)
	if on {
		if expired {
			c.small(left, lines+5, w-2*left, 18, c.sub, firstIf(e.Hidden, "No longer in scrollback.", "No longer in scrollback. Command kept."))
			lines += 20
		}
		if e.Hidden {
			return high
		}
		f := c.form(h.k, left, lines+9, w-2*left)
		list := []btn{{name: "Put at the prompt", off: e.Cut, fn: func() { h.put(u, e) }}, {name: "Copy", fn: func() { u.copy(e.Command) }}}
		if len(e.Path) > 0 && e.Known {
			list = append(list, btn{name: "Copy with context", tip: "With the commands that lead to its level", fn: func() { u.copy(withWay(e.Typed)) }})
		}
		x := left
		for _, b := range list {
			bw := f.widthOf(b)
			if x+bw > w-pad-6 {
				break
			}
			f.press(b, x, lines+9, bw, 26)
			x += bw + 6
		}
	}
	return high
}

// placeRow shows the privilege and configuration level.
func (h *historyPane) placeRow(c canvas, p where, w int) int {
	const pad, line = 8, 18
	words := h.words()
	type part struct {
		s    string
		mono bool
	}
	parts := []part{{p.who, false}}
	if p.who == "" {
		parts = nil
	}
	for _, s := range p.way {
		parts = append(parts, part{s, true})
	}
	x, y := pad+6, 0
	limit := w - pad - 6
	draw := func(c canvas) {
		x, y = pad+6, 0
		for i, s := range parts {
			pw, _ := c.measure(s.s, 12, s.mono, 0)
			lead := 0
			if i > 0 {
				lead = 16
			}
			if x+lead+pw > limit && x > pad+6 {
				x, y = pad+6, y+line
			}
			if i > 0 {
				c.small(x+4, 10+y, 10, line, blend(c.panel, c.sub, .6), "›")
				x += lead
			}
			c.found(x, 10+y, min(pw+4, limit-x), line, 12, c.sub, s.s, words, s.mono)
			x += pw + 2
		}
	}
	// The ground has the height of the lines, which are known afterwards.
	n := y
	for i, s := range parts {
		pw, _ := c.measure(s.s, 12, s.mono, 0)
		lead := firstInt(i > 0, 16, 0)
		if x+lead+pw > limit && x > pad+6 {
			x, n = pad+6, n+line
		}
		x += lead + pw + 2
	}
	c.box(pad, 7, w-2*pad, n+line+6, min(c.radius, 5), blend(c.panel, c.base, .6))
	draw(c)
	return n + line + 16
}

// found draws one line of text with the words that were searched for marked.
func (c canvas) found(x, y, w, h, size int, fg ink, s string, words []string, mono bool) {
	face := font.Typeface("")
	if mono {
		face = monospace
	}
	if len(words) > 0 {
		dot, _ := c.measureFont(".", size, face, 0)
		at, before := x, ""
		for _, p := range foundIn(s, words) {
			before += p.text
			to, _ := c.measureFont(before+".", size, face, 0)
			if to = x + to - dot; p.on && at < x+w {
				c.box(at-1, y+1, min(to, x+w)-at+2, h-2, 3, blend(c.panel, c.warn, .42))
			}
			at = to
		}
	}
	c.textFont(x, y, w, h, size, fg, s, face)
}

// question asks the device, and only when the button is pressed.
func (h *historyPane) question(f *form) {
	u, t := f.UI, h.t
	if h.theirs != nil {
		y := f.next(29)
		b := btn{name: "Ask again", fn: func() { h.theirs, h.failed, h.stale = nil, "", true }}
		bw := f.widthOf(b)
		f.press(b, f.x+f.w-bw, y, bw, 29)
		s := "Device history"
		if len(h.theirs.Entries) == 0 {
			s = "It has none. What you typed is under This session."
		}
		f.small(f.x, y, f.w-bw-8, 29, f.sub, s)
		return
	}
	p := h.plan
	if p == nil {
		return
	}
	var source *history.Source
	for i := range p.Sources {
		if p.Sources[i].Command == h.ask {
			source = &p.Sources[i]
		}
	}
	if len(p.Sources) > 1 {
		var opts []option
		for _, s := range p.Sources {
			opts = append(opts, option{value: s.Command, name: s.Name})
		}
		f.segAt("list", f.x, f.next(31), f.w, &h.ask, opts)
	}
	run := func() {
		if h.asking || p.Why != "" || strings.TrimSpace(h.ask) == "" {
			return
		}
		h.asking, h.failed = true, ""
		id, cmd := t.info.ID, h.ask
		go func() {
			got, err := u.a.AskHistory(id, cmd, p.Unsure)
			u.post(func() {
				h.asking = false
				if err != nil {
					h.failed = err.Error()
					return
				}
				h.theirs, h.stale, h.at = got, true, ""
			})
		}()
	}
	f.text("Command that shows the history", &h.ask, opt{mono: true, submit: run})
	note := ""
	if source != nil {
		note = source.Note + ". "
	} else if len(p.Sources) == 0 {
		note = "No command is known for this system. What you type here is remembered under This session. "
	}
	f.note(note + "The command is typed into this session for you. The answer appears only here, not in the terminal or the log, and is gone when you close this pane.")
	if p.Why != "" {
		f.warns(sentence(p.Why) + ".")
	} else if p.Unsure {
		f.warns("Check that the terminal is at a command prompt before asking.")
	}
	if h.failed != "" {
		f.warns(sentence(h.failed) + ".")
	}
	f.button(btn{name: firstIf(h.asking, "Asking…", firstIf(p.Unsure && p.Why == "", "It is the prompt, ask", "Ask the device")), pri: true, off: h.asking || p.Why != "" || strings.TrimSpace(h.ask) == "", fn: run})
}

// keepOptions are what can be chosen here: without a vault there is no place
// for the key.
func (u *UI) keepOptions(saved bool) []option {
	l := options("session", "Until the session is closed")
	if saved && !u.isOff("savedPasswords") {
		l = append(l, options("saved", "Between sessions, encrypted")...)
	}
	return append(l, options("off", "Not at all")...)
}

// keeping says how long the commands are kept, for this session.
func (h *historyPane) keeping(f *form) {
	u, t := f.UI, h.t
	if t.info.Commands != "off" && len(h.mine) > 0 && !slices.ContainsFunc(h.mine, func(e history.Typed) bool { return !e.Shell }) {
		f.note("Only as long as its output is there. A shell has a longer list of its own, on the device.")
		return
	}
	s := u.sessionByID(t.info.Session.ID)
	y := f.next(31)
	const name = "Keep them"
	nw := f.textW(name) + 12
	f.text1(f.x, y, nw, 31, f.sub, name)
	f.dropdown("keep", f.x+nw, y, f.w-nw, t.info.Commands, u.keepOptions(s != nil), func(v string) {
		if s == nil {
			u.set(func(x *model.Settings) { x.Terminal.Commands = v })
			return
		}
		x := clone(*s)
		x.Terminal.Commands = v
		u.task(func() error { _, err := u.a.SaveSession(x, app.Passwords{}); return err })
	})
	note := map[string]string{
		"off":   "Nothing is remembered.",
		"saved": "Encrypted in memory and on disk, safe from quantum computers too. The key is in the vault.",
	}[t.info.Commands]
	note = first(note, "Encrypted in memory, never on disk. Only this pane can read them.")
	if s == nil {
		note += " This goes for every session that has no choice of its own."
	}
	f.y -= 2
	f.y += f.para(f.x, f.y+f.gap, f.w, 12, f.sub, note, false) + f.gap
	if h.unsaved != "" && h.from == "window" && t.info.Commands == "saved" {
		f.warns("Not saved yet: " + h.unsaved + ".")
		f.button(btn{name: "Save them", fn: func() {
			u.task(func() error {
				err := u.a.SaveCommands(t.info.ID)
				u.post(func() { h.fresh = false })
				return err
			})
		}})
	}
}

// purge destroys the commands of one session, and its output when that is wanted.
func (u *UI) purge(t *tab) {
	d := u.show("Purge the commands of this session?")
	d.width, d.danger, d.safe = 500, true, true
	output := false
	d.body = func(f *form) {
		f.plain("They are destroyed in memory, and on disk if some were saved. They cannot be brought back. What the device itself has kept stays there.")
		f.toggle("Clear the output in this window too. The commands can be read there", &output)
	}
	d.ok("Purge", func() error {
		if u.tabs[t.info.ID] == nil {
			return errors.New("the session is closed")
		}
		u.task(func() error {
			if err := u.a.PurgeCommands(t.info.ID, output); err != nil {
				return err
			}
			u.post(func() {
				for _, other := range u.tabs {
					if other == t || t.info.Session.ID != "" && t.info.Session.ID == other.info.Session.ID {
						other.marks = nil
					}
				}
				u.dropHistory()
				u.toast("Commands purged")
			})
			return nil
		})
		return nil
	})
}
