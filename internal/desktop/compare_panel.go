package desktop

import (
	"fmt"
	"image"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// Keep the active terminal live beside Compare without rearranging the
// workspace's tiles. Hiding Compare returns to the original layout.
func (c canvas) compareWorkspace(left, top, w, h int) {
	x := c.comparison
	t := c.current()
	x.docked = term(c.UI, t) && !x.expanded && w >= 790
	if x.docked {
		gap := max(c.between, 6)
		usual := max(278, min(w*34/100, 620))
		width := min(max(265, first1(x.width, usual)), w-510-gap)
		c.stage = image.Rect(left, top, left+width, top+h-41)
		c.tile(c.ws(), c.ws().of(t), left, top, width, h-41)
		c.plate(left, top+h-35, width, 35, c.bar, false)
		c.area(left, top+h-35, width, 35, func(c canvas) {
			bw := 0
			if c.canCapture(t) {
				bw = min(width-44, firstInt(x.populated(), 190, 132))
				label := c.captureName()
				span, focus := x.terminalSelection(t)
				if focus {
					label = "Focus selection"
				}
				c.push("compare-current", btn{name: label, icon: "split", pri: true, tip: "Use the selection or latest command output"}, width-bw-4, 3, bw, 29, func() {
					if focus {
						x.setScope("", span)
						c.openCompare()
						return
					}
					c.captureCurrent()
				}, false)
			}
			if c.hit("compare-sessions", 4, 3, width-bw-12, 29, "Switch terminal", func() {
				var list []entry
				for _, v := range c.tabsInOrder() {
					if term(c.UI, v) {
						list = append(list, entry{name: v.title(), kind: 't', on: v == t, run: func() { c.selectTab(v) }})
					}
				}
				c.openMenu(list...)
			}) {
				c.box(4, 3, width-bw-12, 29, 5, c.hover)
			}
			c.icon("chev", 12, 12, 12, c.sub)
			label := t.title()
			if width-bw >= 242 {
				label += "   ·   Switch session"
			}
			c.small(29, 0, width-bw-39, 35, c.fg, label)
		})
		c.grab("compare", left+width, top, gap, h, "Resize the terminal", width, 1, 265, w-510-gap, func(n int) { x.width = n }, usual)
		left += width + gap
		w -= width + gap
	} else {
		c.stage = image.Rect(left, top, left+w, top+h-31)
		if t != nil && !t.started && t.info.State == "new" {
			t.begin()
		}
	}
	c.plate(left, top, w, h, c.side, false)
	c.dropBounds = image.Rect(left, top, left+w, top+h)
	c.area(left+1, top+1, w-2, h-2, func(c canvas) { x.panel(c) })
}

func (x *comparing) terminalSelection(t *tab) ([3]int, bool) {
	if t != nil && t.selected && x.ready() && (!x.clips() || x.full) {
		lo, hi := min(t.from.Y, t.to.Y), max(t.from.Y, t.to.Y)
		for _, p := range t.outputSpans() {
			if lo < p.from || hi >= p.end {
				continue
			}
			for i, s := range x.sides {
				if s.origin != p.id {
					continue
				}
				a, b := 1, 1
				for row := p.from; row < hi; row++ {
					if !t.wraps(row) {
						if row < lo {
							a++
						}
						b++
					}
				}
				if b <= len(s.lines) {
					return [3]int{i, a, b}, true
				}
			}
		}
	}
	return [3]int{}, false
}

func (x *comparing) keys(c canvas) {
	g := c.gtx
	// The panel owns the keyboard. In particular no paste shortcut, broadcast
	// or user button hotkey can run in the terminal while reading a diff.
	for {
		ev, ok := g.Event(key.FocusFilter{Target: x}, key.Filter{Name: key.NameTab, Optional: mods}, key.Filter{Optional: mods})
		if !ok {
			return
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		c.typing()
		k := chord{e.Modifiers, e.Name}
		is := func(id string) bool { b, ok := parseChord(c.keysFor(id)); return ok && k == b }
		switch {
		case is("profile-lock") && c.profileKey.HasPassphrase():
			c.later(c.lockNow)
		case is("compare") || k == (chord{0, key.NameEscape}):
			c.later(c.hideCompare)
		case is("palette"):
			c.later(c.palette1)
		case k == (chord{key.ModShortcut, "Z"}):
			c.later(c.undoComparison)
		case k == (chord{key.ModShortcut, "C"}):
			c.later(func() { x.copySelection(c.UI) })
		case k == (chord{key.ModShortcut, "V"}) && !x.ready():
			c.later(func() { x.paste(c.UI, x.nextSide()) })
		case e.Modifiers == 0:
			switch e.Name {
			case key.NameUpArrow, key.NameDownArrow, key.NameLeftArrow, key.NameRightArrow, key.NameSpace:
				c.later(func() { x.moveCursor(c.UI, e.Name) })
			case key.NamePageDown, key.NamePageUp:
				x.scroll.off += float32(firstInt(e.Name == key.NamePageDown, 1, -1)*x.scroll.view) * .9
			case key.NameHome:
				x.scroll.top()
			case key.NameEnd:
				x.scroll.off = float32(x.scroll.total)
			case key.NameF3:
				x.step(1)
			}
		}
	}
}

func (x *comparing) panel(c canvas) {
	w, h := c.width(), c.height()
	// Observe presses even on non-interactive margins, without consuming them.
	for {
		_, ok := c.gtx.Event(pointer.Filter{Target: x, Kinds: pointer.Press})
		if !ok {
			break
		}
		c.focus = x
	}
	defer func() { pass := pointer.PassOp{}.Push(c.gtx.Ops); event.Op(c.gtx.Ops, x); pass.Pop() }()
	c.remembers(x)
	if c.gtx.Focused(x) {
		c.box(0, 0, w, 2, 0, c.accent)
	}
	c.box(0, 43, w, 1, 0, c.border)
	c.box(0, h-31, w, 1, 0, c.border)
	u := c.UI
	edge := w - 6
	icon := func(id, name, tip string, on bool, fn func()) {
		edge -= 32
		c.tool("compare-"+id, edge, 6, 31, name, tip, on, fn)
	}
	icon("close", "x", joined("Hide Compare", c.keysFor("compare")), false, c.hideCompare)
	if term(u, u.current()) && (x.docked || x.expanded) {
		icon("expand", firstIf(x.expanded, "layout-cols", "fill"), firstIf(x.expanded, "Show terminal", "Expand comparison"), false, func() {
			x.expanded = !x.expanded
			u.openCompare()
		})
	}
	if x.populated() {
		icon("new", "plus", "New comparison", false, func() {
			u.dropEpoch++
			x.replace(compareState{metadata: true})
			x.expanded = false
		})
	}
	if len(x.undo) > 0 {
		icon("undo", "history", "Undo comparison change · "+shortcut("Ctrl+Z"), false, c.undoComparison)
	}
	if x.ready() {
		edge -= 5
		c.box(edge+2, 10, 1, 23, 0, c.border)
		copyFn := func() { x.copyReport(u) }
		if x.changes() == 0 || x.invalid != "" {
			copyFn = nil
		}
		if w >= 765 {
			edge -= 92
			c.push("compare-copy", btn{name: "Copy diff", icon: "copy", off: copyFn == nil}, edge, 7, 88, 29, copyFn, copyFn == nil)
		} else {
			icon("copy", "copy", "Preview and copy the differences", false, copyFn)
		}
		icon("layout", firstIf(x.unified, "layout-cols", "layout-full"), firstIf(x.unified, "Side by side", "Unified view"), false, func() {
			x.layout = firstInt(x.unified, 1, 2)
			x.cols = 0
		})
		if w >= 765 {
			edge -= 84
			c.push("compare-filter", btn{name: "Filters", icon: "gear"}, edge, 7, 79, 29, func() { x.filterDialog(u) }, false)
		} else {
			icon("filter", "gear", "Comparison filters", false, func() { x.filterDialog(u) })
		}
		if x.metadata || x.spaces || x.pattern != "" {
			c.dot(edge+26, 10, 3, c.accent)
		}
	}
	start := 12
	if !x.ready() || edge > 310 {
		c.icon("split", start, 14, 16, c.accent)
		c.strong(start+23, 0, 68, 43, c.fg, "Compare")
		start += 94
	}
	if x.ready() {
		width := min(edge-start-8, 300)
		if x.scoped() {
			width -= 30
			c.tool("compare-back", start+width, 7, 29, "x", "Show full config", false, func() { x.setScope("", [3]int{}) })
		}
		label := x.scopeName()
		if !x.scoped() && (!x.clips() || x.full) && len(x.sections) > 0 && width >= 160 {
			label = "Full config  ·  Section"
		}
		hover := c.hit("compare-scope", start, 7, width, 29, "Choose a section or focus selected lines", func() { x.scopeMenu(u) })
		c.outline(start, 7, width, 29, 5, firstInk(hover, c.hover, c.base), c.border)
		c.text(start+9, 7, width-30, 29, c.fg, label)
		c.icon("chev", start+width-18, 16, 12, c.sub)
		x.sourceBar(c)
		x.summary(c)
		top := 140
		if x.scoped() {
			c.box(0, top, w, 32, 0, c.active)
			msg := plural(x.outside, "1 more change outside", "more changes outside")
			if x.outside == 0 {
				msg = "No changes elsewhere"
			}
			c.small(12, top, w-162, 32, c.fg, x.scopeName()+"   ·   "+msg)
			c.push("compare-full", btn{name: "Show full config"}, w-144, top+2, 132, 27, func() { x.setScope("", [3]int{}) }, false)
			top += 32
		}
		if x.invalid != "" || x.changes() == 0 {
			msg := x.invalid
			if msg == "" {
				msg = "No differences in this view"
				if x.skipped() > 0 || x.spaces || x.metadata || x.pattern != "" {
					msg += " after exclusions and filters"
				}
			}
			c.small(12, top, w-24, 30, firstInk(x.invalid != "", c.warn, c.up), msg)
			top += 30
		}
		c.area(0, top, w, h-top-31, x.table)
	} else {
		c.area(0, 44, w, h-75, x.setup)
	}
	tone := c.sub
	msg := firstIf(c.drops != nil, "Read-only · Drop files on either side", "Read-only · In memory")
	if x.follow && x.canFollow(u) {
		msg = "Read-only · Following " + u.tabs[x.sides[1].origin.tab].title()
		tone = c.up
	}
	c.icon("shield", 10, h-22, 14, tone)
	c.small(30, h-30, min(203, w-148), 30, tone, msg)
	if x.ready() && w > 530 {
		if c.hit("compare-status", 235, h-30, w-356, 30, x.filters(), func() { x.filterDialog(u) }) {
			c.box(235, h-28, w-356, 26, 4, c.hover)
		}
		c.small(242, h-30, w-366, 30, c.sub, x.filters())
	}
	if len(x.undo) > 0 || x.populated() {
		if c.hit("compare-clear", w-118, h-29, 116, 28, "Discard this comparison and its undo history", u.clearCompare) {
			c.box(w-118, h-29, 116, 27, 4, c.hover)
		}
		c.small(w-111, h-30, 108, 30, c.sub, "Clear comparison")
	}
}

func (x *comparing) setup(c canvas) {
	u, w, h := c.UI, c.width(), c.height()
	pad := min(28, w/27)
	width := w - 2*pad
	have := x.populated()
	side := x.nextSide()
	top := pad
	line := func(step int, label, hint string) {
		c.dot(pad+12, top+12, 12, c.active)
		c.strong(pad+8, top, 14, 24, c.accent, digits(step))
		c.strong(pad+36, top, width-38, 24, c.fg, label)
		top += 29
		c.text(pad, top, width, 21, c.sub, hint)
		top += 33
	}
	if have {
		s := x.sides[1-side]
		c.strong(pad, top, width-110, 24, c.accent, firstIf(side == 1, "1   Baseline · Fixed", "Comparison · Choose the baseline next"))
		c.push("compare-change", btn{name: "Change", icon: "chev"}, w-pad-97, top, 97, 29, func() { x.sources(u, 1-side) }, false)
		top += 25
		c.text(pad, top, width-100, 23, c.fg, s.name+" · "+s.extent(false))
		top += 30
		ph := min(max(30, h-top-160), 220)
		c.box(pad, top, width, ph, 6, c.base)
		lines := s.lines
		if s.start > 0 {
			lines = s.excerpt
		}
		c.list(&x.preview, pad+3, top+3, width-6, ph-6, len(lines), func(c canvas, i int) int {
			c.numeral(4, 0, 42, 21, c.muted, digits(max(1, s.start)+i))
			c.mono(57, 0, width-82, 21, c.fg, expand(lines[i]))
			return 21
		})
		top += ph + pad
		line(2, firstIf(side == 1, "Compare with", "Choose a baseline"), firstIf(x.docked, "Run the command again, switch sessions or choose another source.", "Open another file, paste text or choose a recent output."))
	} else {
		line(1, "Choose a baseline", "Use the last output, select terminal text or open a local file.")
	}
	left := pad
	add := func(id, name, icon string, wide int, pri bool, fn func()) {
		if left+wide > w-pad && left > pad {
			top += 38
			left = pad
		}
		c.push("compare-"+id, btn{name: name, icon: icon, pri: pri}, left, top, wide, 31, fn, false)
		left += wide + 8
	}
	if t := u.current(); u.canCapture(t) && !x.docked {
		add("take", firstIf(side == 1, "Compare with baseline", "Set baseline"), "split", firstInt(have, 190, 135), true, u.captureCurrent)
	}
	add("file", "Open file", "files", 102, left == pad, func() { u.compareFiles(side) })
	add("paste", "Paste", "note", 85, false, func() { x.paste(u, side) })
	if len(u.tabs) > 0 {
		add("recent", "Recent", "history", 90, false, func() { x.sources(u, side) })
	}
	if !have {
		top += 65
		c.box(pad, top-16, width, 1, 0, c.border)
		line(2, "Choose the comparison", "Your baseline stays fixed while you choose the second source.")
		c.push("compare-pair", btn{name: "Compare files", icon: "files", tip: "Choose two files at once"}, pad, top, 136, 31, func() { u.compareFiles(-1) }, false)
		c.small(pad+149, top, width-150, 31, c.sub, firstIf(c.drops != nil, "Or drop two files here.", "Select two files in one step."))
	}
}

func (x *comparing) sourceBar(c canvas) {
	w := c.width()
	half := w / 2
	c.box(0, 44, w, 58, 0, blend(c.panel, c.base, .4))
	c.box(0, 102, w, 1, 0, c.border)
	for i, s := range x.sides {
		at := firstInt(i == 0, 6, half+21)
		width := half - 30
		if i == 1 && x.canFollow(c.UI) {
			bw := firstInt(w >= 620, 86, 31)
			width -= bw
			label := firstIf(x.follow, "Following", "Follow")
			c.push("compare-follow", btn{pri: x.follow, name: firstIf(bw > 31, label, ""), icon: firstIf(bw > 31, "", "again"), tip: label + " future runs of the same command in this session. No command is sent."}, w-bw-6, 58, bw, 29, func() { x.setFollow(c.UI) }, false)
		}
		tag := sideNames[i]
		details := s.extent(x.full) + firstIf(i == 0, " · Fixed", "")
		if c.hit("compare-source"+digits(i), at, 48, width, 49, s.name+" · "+details+"\nChange source", func() { x.sources(c.UI, i) }) {
			c.box(at, 48, width, 49, 6, c.hover)
		}
		tone := firstInk(i == 0, c.accent, c.up)
		if width > 305 {
			chip := firstInt(i == 0, 66, 88)
			c.outline(at+6, 60, chip, 25, 5, blend(c.panel, tone, .13), blend(c.panel, tone, .4))
			c.small(at+13, 60, chip-10, 25, legibleOn(tone, c.panel, c.fg), tag)
			at += chip + 8
			width -= chip + 8
		} else {
			details = tag + " · " + s.extent(x.full)
		}
		c.strong(at+8, 52, width-30, 20, c.fg, s.name)
		c.small(at+8, 72, width-30, 19, c.sub, details)
		c.icon("chev", at+width-18, 66, 12, c.sub)
	}
	c.push("compare-swap", btn{tip: "Swap baseline and comparison"}, half-16, 57, 32, 31, func() {
		c.dropEpoch++
		x.swap()
	}, false)
	for j := range 2 {
		y := 68 + j*8
		c.box(half-8, y, 16, 1, 0, c.fg)
		for k := range 4 {
			at := half + firstInt(j == 0, 7-k, -8+k)
			c.box(at, y-k, 1, 1, 0, c.fg)
			c.box(at, y+k, 1, 1, 0, c.fg)
		}
	}
}

func (x *comparing) summary(c canvas) {
	w := c.width()
	c.box(0, 103, w, 37, 0, blend(c.panel, c.base, .63))
	c.box(0, 139, w, 1, 0, c.border)
	count := plural(x.changes(), "1 change", "changes")
	if x.at >= 0 {
		count = fmt.Sprintf("%d of %d", x.at+1, len(x.starts))
	}
	tw, _ := c.measure(count, 13, false, 0)
	c.strong(12, 103, tw+8, 36, c.fg, count)
	at := tw + 21
	for _, d := range []int{-1, 1} {
		fn := func() { x.step(d) }
		if x.changes() == 0 {
			fn = nil
		}
		c.tool("compare-nav"+digits(d+1), at, 107, 28, firstIf(d < 0, "chevu", "chev"), firstIf(d < 0, "Previous change", "Next change"), false, fn)
		at += 30
	}
	mode := firstInt(w >= 580, 176, 121)
	right := w - mode - 10
	if x.skipped() > 0 {
		name := digits(x.skipped()) + " ignored"
		tw, _ := c.measure(name, 12, false, 0)
		right -= tw + 39
		tone := violet(c)
		hover := c.hit("compare-ignored", right, 109, tw+30, 24, "Review or restore ignored lines", func() { x.review(c.UI) })
		c.outline(right, 109, tw+30, 24, 6, blend(c.panel, tone, firstFloat(hover, .23, .12)), blend(c.panel, tone, .45))
		c.dot(right+10, 121, 4, tone)
		c.small(right+20, 109, tw+6, 24, tone, name)
	}
	at += 6
	verbose := right-at > 290
	for i, n := range []int{x.changed, x.removed, x.added} {
		s := []string{"~ ", "− ", "+ "}[i] + thousands(n)
		if verbose {
			s += " " + []string{"changed", "removed", "added"}[i]
		}
		wide, _ := c.measure(s, 12, false, 0)
		if at+wide+5 > right {
			break
		}
		c.small(at, 103, wide+5, 36, []ink{c.warn, c.canvasBad(), c.up}[i], s)
		at += wide + 14
	}
	left := w - mode - 7
	c.outline(left, 106, mode, 30, 6, c.base, c.border)
	for i, label := range []string{firstIf(mode < 160, "Changes", "Changes only"), firstIf(mode < 160, "All", "All lines")} {
		wide := firstInt(i == 0, mode*57/100, mode*43/100)
		at := firstInt(i == 0, left+3, left+mode-wide)
		on := x.all == (i == 1)
		over := c.hit("compare-mode"+digits(i), at, 109, wide-3, 24, "", func() { x.all = i == 1; x.folds = map[int]bool{}; x.cols = 0; x.at = -1; x.scroll.top() })
		if on || over {
			c.box(at, 109, wide-3, 24, 4, firstInk(on, c.active, c.hover))
		}
		c.small(at+7, 109, wide-9, 24, firstInk(on, c.fg, c.sub), label)
	}
}

func (x *comparing) step(by int) {
	n := len(x.starts)
	if n == 0 {
		return
	}
	x.at = firstInt(x.at < 0 && by < 0, n-1, (x.at+n+by)%n)
	x.scroll.center(x.starts[x.at])
}
