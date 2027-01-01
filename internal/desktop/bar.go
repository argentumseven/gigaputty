package desktop

import (
	"slices"
	"strings"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// Only systems that take the commands. The others get the buttons for the
// program itself.
var families = []struct{ part, bar string }{
	{"juniper", "juniper"}, {"windows", "windows"}, {"linux", "linux"}, {"cisco-asa", "cisco-asa"}, {"cisco", "cisco-ios"}, {"arista", "arista"}, {"paloalto", "paloalto"},
	{"fortinet", "fortinet"}, {"checkpoint", "checkpoint"}, {"f5", "f5"}, {"nokia", "nokia"}, {"mikrotik", "mikrotik"}, {"ruckus", "ruckus"},
}

func (u *UI) barByID(id string) *model.ButtonBar {
	if id == "" {
		return nil
	}
	if u.barDraft != nil && u.barDraft.ID == id {
		return u.barDraft
	}
	for i := range u.state.Bars {
		if u.state.Bars[i].ID == id {
			return &u.state.Bars[i]
		}
	}
	return nil
}

// fittingBar fits what the device is.
func (u *UI) fittingBar(t *tab) *model.ButtonBar {
	if t != nil && !t.blank {
		kind := t.info.Detected
		if b := u.barByID(t.info.Bar); b != nil && kind != "" {
			return b
		}
		if kind == "" {
			// Also when nothing is colored.
			if sets := t.info.Session.Highlight.Sets; len(sets) > 0 {
				kind = sets[0].ID
			}
		}
		for _, f := range families {
			if strings.Contains(kind, f.part) {
				if b := u.barByID(f.bar); b != nil {
					return b
				}
			}
		}
	}
	if b := u.barByID("general"); b != nil || len(u.state.Bars) == 0 {
		return b
	}
	return &u.state.Bars[0]
}

// fixedBar was set for the session for good.
func (u *UI) fixedBar(t *tab) *model.ButtonBar {
	if t == nil {
		return nil
	}
	return u.barByID(t.info.Session.ButtonBar)
}

// barFor is the bar on screen: picked by hand just now, set for the session, or
// fitting the device.
func (u *UI) barFor(t *tab) *model.ButtonBar {
	x := t
	if x == nil {
		x = &u.empty
	}
	if b := u.barByID(x.bar); b != nil {
		return b
	}
	if b := u.fixedBar(t); b != nil {
		return b
	}
	return u.fittingBar(t)
}

func (u *UI) pickBar(id string) {
	if t := u.current(); t != nil {
		t.bar = id
	} else {
		u.empty.bar = id
	}
}

type barGroup struct {
	name string
	bars []model.ButtonBar
}

func barGroups(bars []model.ButtonBar) []barGroup {
	var out []barGroup
	for _, b := range bars {
		name := b.Group
		if !b.Builtin {
			name = "Yours"
		}
		i := slices.IndexFunc(out, func(g barGroup) bool { return g.name == name })
		if i < 0 {
			i = len(out)
			out = append(out, barGroup{name: name})
		}
		out[i].bars = append(out[i].bars, b)
	}
	return out
}

func (u *UI) barMenu() {
	t := u.current()
	now, fit, fixed := u.barFor(t), u.fittingBar(t), u.fixedBar(t)
	own := u.empty.bar
	name := ""
	if t != nil {
		own, name = t.bar, t.title()
	}
	pick := func(b model.ButtonBar) entry {
		e := entry{name: b.Name, kind: 't', on: b.ID == own, run: func() { u.pickBar(b.ID) }}
		if fixed != nil && b.ID == fixed.ID {
			e.icon = "pin"
			e.run = func() { u.pickBar("") }
		}
		return e
	}
	var items []entry
	if fixed != nil {
		items = append(items, entry{name: "Set for " + name, note: fixed.Name, kind: 't', on: own == "", run: func() { u.pickBar("") }})
	}
	if t != nil && fit != nil {
		items = append(items, entry{name: "Fits the device", note: fit.Name, kind: 't', on: fixed != nil && own == fit.ID || fixed == nil && own == "", run: func() { u.pickBar(firstIf(fixed != nil, fit.ID, "")) }})
	}
	var rest []model.ButtonBar
	for _, b := range u.state.Bars {
		if b.ID != "general" {
			rest = append(rest, b)
		} else if t == nil || fit == nil || fit.ID != "general" {
			e := pick(b)
			e.on = e.on || t == nil && own == ""
			items = append(items, e)
		}
	}
	for _, g := range barGroups(rest) {
		items = append(items, heading(g.name))
		for _, b := range g.bars {
			items = append(items, pick(b))
		}
	}
	items = append(items, ruleLine)
	if t != nil && now != nil {
		// It counts for all tabs of this session, from now on.
		always := func(id, done string) func() {
			sid := t.info.Session.ID
			return func() {
				for _, o := range u.tabsOf(sid) {
					o.bar = ""
				}
				u.edit([]string{sid}, app.SessionPatch{ButtonBar: &id}, done)
			}
		}
		switch {
		case u.sessionByID(t.info.Session.ID) == nil:
			items = append(items, entry{name: "Always use " + now.Name + " here", note: "Save the session first", icon: "pin", off: true})
		case fixed != nil && now.ID == fixed.ID:
			items = append(items, entry{name: "Stop always using " + now.Name + " for " + name, icon: "pin", run: always("", name+" opens with the bar that fits the device")})
		default:
			items = append(items, entry{name: "Always use " + now.Name + " for " + name, icon: "pin", run: always(now.ID, name+" always opens with "+now.Name)})
		}
	}
	if now != nil {
		items = append(items, entry{name: "Edit " + now.Name + "…", icon: "edit", run: func() { u.editBar(now.ID, "") }})
	}
	items = append(items, entry{name: "New bar…", icon: "plus", run: u.newBar})
	u.openMenu(items...)
}

func (u *UI) newBar() {
	u.askText("New button bar", "Name", "", func(v string) {
		if v != "" {
			u.saveAndEdit(model.ButtonBar{Name: v, Buttons: []model.Button{freshButton()}}, 0)
		}
	})
}

func freshButton() model.Button {
	return model.Button{Label: "New button", Action: "send", Value: `\r`}
}

// saveAndEdit saves a bar and opens one of its buttons.
func (u *UI) saveAndEdit(b model.ButtonBar, at int) {
	u.barDraft = nil
	fetch(u, func() (model.ButtonBar, error) { return u.a.SaveBar(b) }, func(b model.ButtonBar) {
		u.changed()
		id := ""
		if at >= 0 && at < len(b.Buttons) {
			id = b.Buttons[at].ID
		}
		u.editBar(b.ID, id)
	})
}

func (u *UI) stepBar(by int) {
	b := u.barFor(u.current())
	if b == nil {
		return
	}
	i := slices.IndexFunc(u.state.Bars, func(v model.ButtonBar) bool { return v.ID == b.ID })
	n := len(u.state.Bars)
	u.pickBar(u.state.Bars[(i+by+n)%n].ID)
}

func (u *UI) stepPage(by int, around bool) {
	b := u.barFor(u.current())
	if b == nil || u.barPages < 1 {
		return
	}
	to := min(u.barPage[b.ID], u.barPages-1) + by
	if around {
		to = (to + u.barPages) % u.barPages
	}
	u.barPage[b.ID] = min(u.barPages-1, max(0, to))
}

// ---- the ribbon

const (
	barSlot = 118 // the least width of a button, enough for the names of the prebuilt ones
	barHigh = 29
	barGap  = 6
)

func (c canvas) barHeight(w int) int {
	if c.barFor(c.current()) == nil {
		return 0
	}
	h := 18 + c.barLines*(barHigh+barGap) - barGap
	if c.barUnlocked {
		h += 48
	}
	return h
}

func (u *UI) changeBar(b *model.ButtonBar, list []model.Button, at int) {
	d := *b
	d.Buttons = list
	u.barDraft, u.barAt = &d, at
	u.barSave = time.Now().Add(400 * time.Millisecond)
	u.wake()
}

func (u *UI) dropButton(b *model.ButtonBar, list []model.Button, i int) {
	id, v := b.ID, list[i]
	u.changeBar(b, slices.Delete(slices.Clone(list), i, i+1), max(0, i-1))
	u.undo(first(v.Label, "The button")+" is removed from "+b.Name, func() {
		for k := range u.state.Bars {
			if now := &u.state.Bars[k]; now.ID == id {
				if u.barDraft != nil && u.barDraft.ID == id {
					now = u.barDraft
				}
				at := min(i, len(now.Buttons))
				u.changeBar(now, slices.Insert(slices.Clone(now.Buttons), at, v), at)
			}
		}
	})
}

func (u *UI) saveBar() {
	d := u.barDraft
	u.barSave = time.Time{}
	if d == nil {
		return
	}
	saved := clone(*d)
	fetch(u, func() (model.ButtonBar, error) { return u.a.SaveBar(saved) }, func(b model.ButtonBar) {
		u.state = u.a.State()
		if u.barDraft == d {
			u.barDraft = nil
		}
	})
}

// moveTo puts an element at another place.
func moveTo[T any](list []T, from, to int) []T {
	if to < 0 || to >= len(list) {
		return list
	}
	out := slices.Delete(slices.Clone(list), from, from+1)
	return slices.Insert(out, to, list[from])
}

func (c canvas) ribbon() {
	t := c.current()
	bar := c.barFor(t)
	w := c.width()
	list := bar.Buttons
	open := c.barUnlocked
	fixed := c.fixedBar(t)

	// The bar, and what is at the right end
	pick := min(146, max(118, w-149-2*96)) // leaves room for buttons in a narrow window
	pinned := fixed != nil && fixed.ID == bar.ID
	edge := c.border
	tip := "Switch to another bar"
	if c.textW(bar.Name) > pick-34 {
		tip = bar.Name + "\n" + tip
	}
	if pinned {
		tip = bar.Name + " is set for " + t.title() + ". Click to switch to another bar"
	}
	if c.hit("bar-pick", 9, 9, pick, barHigh, tip, c.barMenu) {
		edge = c.accent
	}
	c.outline(9, 9, pick, barHigh, min(c.radius, 7), c.base, edge)
	x := 19
	if pinned {
		c.icon("pin", x, 17, 12, c.sub)
		x += 18
	}
	c.text(x, 9, 9+pick-x-24, barHigh, c.fg, bar.Name)
	c.icon("chev", 9+pick-19, 18, 11, c.sub)
	right := w - 9 - 26
	c.tool("bar-hide", right, 10, 26, "bottom", "Hide the button bar", false, c.toggleBar)
	right -= 28
	c.tool("bar-lock", right, 10, 26, firstIf(open, "unlock", "lock"), firstIf(open, "Lock the bar", "Unlock to move, add or edit buttons"), open, func() { c.UI.barUnlocked = !open })
	// Without room for the pages the wheel still turns them.
	const pager = 58
	left := 9 + pick + 9
	turns := right-pager-4-left-6 >= 90
	if turns {
		right -= pager + 4
	}
	room := right - left - 6
	cols := max(1, (room+barGap)/(barSlot+barGap))
	per := cols * c.barLines
	pages := max(1, (len(list)+per-1)/per)
	c.UI.barPages = pages
	page := min(c.barPage[bar.ID], pages-1)
	if open && c.barAt/per != page && c.barAt < len(list) && c.barShown != c.barAt {
		page = c.barAt / per
		c.barPage[bar.ID] = page
	}
	c.UI.barShown = c.barAt
	if pages > 1 && turns {
		up, down := func() { c.stepPage(-1, false) }, func() { c.stepPage(1, false) }
		if page == 0 {
			up = nil
		}
		if page == pages-1 {
			down = nil
		}
		c.flip("bar-up", right, 9, "chevu", "Previous page. The mouse wheel does the same", up)
		c.flip("bar-down", right, 24, "chev", "Next page. The mouse wheel does the same", down)
		s := digits(page+1) + "/" + digits(pages)
		c.small(right+27, 9, 34, barHigh, c.sub, s)
	}
	// The wheel turns the pages. A touchpad sends many small steps for one move.
	c.area(left, 0, room, 18+c.barLines*(barHigh+barGap)-barGap, func(c canvas) {
		d := c.UI.barWheel.Update(c.gtx.Metric, c.gtx.Source, c.gtx.Now, gesture.Vertical, pointer.ScrollRange{}, pointer.ScrollRange{Min: -1000, Max: 1000})
		if d != 0 && pages > 1 {
			if c.gtx.Now.Sub(c.barWheelAt) > 250*time.Millisecond || c.barWheelSum*d < 0 {
				c.UI.barWheelSum = 0
			}
			c.UI.barWheelAt = c.gtx.Now
			c.UI.barWheelSum += c.dp(float32(d))
			if n := c.barWheelSum; n > 45 || n < -45 {
				c.UI.barWheelSum = 0
				c.later(func() { c.stepPage(firstInt(n > 0, 1, -1), false) })
			}
		}
		c.UI.barWheel.Add(c.gtx.Ops)
	})
	slot := (room - (cols-1)*barGap) / cols
	place := func(k int) (x, y int) {
		return left + k%cols*(slot+barGap), 9 + k/cols*(barHigh+barGap)
	}
	if len(list) == 0 {
		c.text(left+4, 9, room, barHigh, c.sub, "This bar is empty.")
	}
	for i := page * per; i < min(len(list), (page+1)*per); i++ {
		b := list[i]
		x, y := place(i - page*per)
		c.barButton(bar, i, b, t, x, y, slot, func() int {
			col := min(cols-1, max(0, (c.mouse.X-c.ox-left)/(slot+barGap)))
			line := min(c.barLines-1, max(0, (c.mouse.Y-c.oy-9)/(barHigh+barGap)))
			return min(len(list)-1, page*per+line*cols+col)
		})
	}
	if open {
		for k := len(list) - page*per; k < per; k++ {
			x, y := place(k)
			c.outline(x, y, slot, barHigh, min(c.radius, 7), c.panel, blend(c.panel, c.border, .7))
		}
		c.barTools(bar, w)
	}
}

func (c canvas) flip(id string, x, y int, icon, tip string, fn func()) {
	fg := c.sub
	if fn == nil {
		fg = blend(c.panel, c.sub, .35)
	} else if c.hit(id, x, y, 22, 14, tip, fn) {
		c.box(x, y, 22, 14, 4, c.hover)
		fg = c.fg
	}
	c.icon(icon, x+6, y+2, 10, fg)
}

func (c canvas) barButton(bar *model.ButtonBar, i int, b model.Button, t *tab, x, y, w int, over func() int) {
	open := c.barUnlocked
	var cmd *command
	if b.Action == "command" {
		cmd = commandByID[b.Value]
	}
	why := ""
	if !open {
		why = c.unavailable(b, t)
	}
	off := why != "" || !open && cmd != nil && !c.usable(cmd)
	keys := b.Hotkey
	if keys == "" && cmd != nil {
		keys = c.keysFor(cmd.id)
	}
	var tip []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			tip = append(tip, s)
		}
	}
	if !open {
		if c.textW(b.Label) > w-26 {
			add(b.Label)
		}
		add(why)
		more := c.buttonTip(b)
		if more == "" && cmd != nil {
			more = cmd.name
		} else if more == "" && b.Action == "send" {
			more = readable(b.Value)
		}
		add(more)
		add(keys)
	}
	id := "bar" + bar.ID + digits(i)
	do := touch{menu: func() { c.UI.barAt = i; c.buttonMenu(bar, i) }}
	if open {
		do.click = func() { c.UI.barAt = i }
		do.double = func() { c.editBar(bar.ID, b.ID) }
		do.drag = func() {
			from := c.barAt
			if c.barDrag < 0 {
				from = i
				c.UI.barDrag = i
				c.UI.barAt = i
			}
			if to := over(); to != from && to >= 0 {
				now := c.barByID(bar.ID)
				c.changeBar(now, moveTo(now.Buttons, from, to), to)
				c.UI.barShown = to
				c.UI.barDrag = to
			}
		}
		do.drop = func(bool) { c.UI.barDrag = -1 }
	} else {
		do.click = func() { c.press(b) }
	}
	hover := c.touch(id, x, y, w, barHigh, strings.Join(tip, "\n"), do)
	on := !open && cmd != nil && cmd.on != nil && cmd.on(c.UI, t)
	fg := c.fg
	switch {
	case open && i == c.barAt:
		c.outline(x, y, w, barHigh, min(c.radius, 7), c.active, c.accent)
	case on:
		c.outline(x, y, w, barHigh, min(c.radius, 7), c.active, blend(c.active, c.accent, .7))
	case !off && !open && c.pressed(id):
		c.box(x, y, w, barHigh, min(c.radius, 7), c.border)
		c.gradient(x+1, y+1, w-2, barHigh-2, max(0, min(c.radius, 7)-1), surface{c.buttonFace.bottom, c.buttonFace.top})
	default:
		c.bevel(x, y, w, barHigh, false, hover && !off)
	}
	if off {
		c.box(x-1, y, w+2, barHigh+2, min(c.radius, 7)+1, ink{R: c.panel.R, G: c.panel.G, B: c.panel.B, A: 120})
		fg = blend(c.panel, fg, .55)
	}
	c.buttonLabel(b, x, y, w, fg)
}

// buttonLabel draws the marker, the icon and the name of a button.
func (c canvas) buttonLabel(b model.Button, x, y, w int, fg ink) {
	var cmd *command
	if b.Action == "command" {
		cmd = commandByID[b.Value]
	}
	least := x + 7
	if b.Color != "" {
		c.box(x+5, y+7, 4, barHigh-14, 2, c.markerInk(b.Color))
		least = x + 14
	}
	icon := ""
	if b.Action == "insert" {
		icon = "edit"
	} else if cmd != nil {
		icon = cmd.icon
	}
	wide := c.textW(b.Label)
	if icon != "" {
		wide += 19
	}
	left := max(least, x+(w-wide)/2)
	if icon != "" {
		c.icon(icon, left, y+8, 13, fg)
		left += 19
	}
	c.text(left, y, x+w-left-5, barHigh, fg, b.Label)
}

func (u *UI) buttonMenu(bar *model.ButtonBar, i int) {
	list := bar.Buttons
	b := list[i]
	copied := b
	copied.ID, copied.Hotkey, copied.Label = "", "", b.Label+" copy"
	u.openMenu(
		entry{name: "Edit…", icon: "edit", run: func() { u.editBar(bar.ID, b.ID) }},
		entry{name: "Duplicate", icon: "copy", run: func() { u.changeBar(bar, slices.Insert(slices.Clone(list), i+1, copied), i+1) }},
		entry{name: "Remove", icon: "trash", danger: true, run: func() { u.dropButton(bar, list, i) }},
		ruleLine,
		entry{name: "Add a button here…", icon: "plus", run: func() {
			d := clone(*bar)
			d.Buttons = slices.Insert(d.Buttons, i+1, freshButton())
			u.saveAndEdit(d, i+1)
		}},
	)
}

func (c canvas) barTools(bar *model.ButtonBar, w int) {
	list := bar.Buttons
	y := c.height() - 48
	c.box(9, y, w-18, 1, 0, c.border)
	y += 10
	x := 9
	i := min(c.barAt, len(list)-1)
	f := form{canvas: c, k: c.UI.tree.k}
	put := func(b btn) {
		bw := f.widthOf(b)
		if x+bw > w-9 {
			return
		}
		c.push("bt-"+b.name+b.icon, b, x, y, bw, barHigh, b.fn, b.off)
		x += bw + 7
	}
	put(btn{name: "Add button", icon: "plus", fn: func() { c.changeBar(bar, slices.Insert(slices.Clone(list), i+1, freshButton()), i+1) }})
	if i >= 0 {
		b := list[i]
		c.box(x+2, y+5, 1, 18, 0, c.border)
		x += 12
		tw := min(150, c.textW(b.Label)+4)
		c.strong(x, y, tw+4, barHigh, c.fg, b.Label)
		x += tw + 8
		s := digits(i+1) + " of " + digits(len(list))
		c.text(x, y, 60, barHigh, c.sub, s)
		x += c.textW(s) + 12
		put(btn{name: "←", tip: "Move it to the left", off: i == 0, fn: func() { c.changeBar(bar, moveTo(list, i, i-1), i-1) }})
		put(btn{name: "→", tip: "Move it to the right", off: i == len(list)-1, fn: func() { c.changeBar(bar, moveTo(list, i, i+1), i+1) }})
		put(btn{name: "Edit", fn: func() {
			if c.barDraft != nil {
				c.saveAndEdit(clone(*bar), i)
			} else {
				c.editBar(bar.ID, b.ID)
			}
		}})
		put(btn{name: "Duplicate", fn: func() {
			n := b
			n.ID, n.Hotkey, n.Label = "", "", b.Label+" copy"
			c.changeBar(bar, slices.Insert(slices.Clone(list), i+1, n), i+1)
		}})
		put(btn{name: "Remove", fn: func() { c.dropButton(bar, list, i) }})
	}
	right := w - 9 - 96
	if x < right-50 {
		n := digits(c.barLines)
		f.x, f.w = right, 96
		f.k.begin()
		f.switchAt("lines", right, y-1, 96, n, options("1", "1", "2", "2", "3", "3"), func(v string) {
			c.UI.barLines = int(v[0] - '0')
			c.saveLook()
		})
		c.text(right-44, y, 40, barHigh, c.sub, "Lines")
		right -= 60
	}
	const hint = "Drag to rearrange. Nothing is sent while unlocked."
	if tw := c.textW(hint); x+tw+20 < right {
		c.text(right-tw-6, y, tw+4, barHigh, c.sub, hint)
	}
}

// ---- what a button does

// Leaving part of a command in several terminals is particularly risky: the
// user will finish it at the keyboard, where broadcast also applies.
func singleTarget(b model.Button) bool {
	return b.Action == "insert" || (b.Action == "send" || b.Action == "") && b.Target == "single"
}

func (u *UI) unavailable(b model.Button, t *tab) string {
	switch {
	case b.Action == "script" && u.isOff("scripts"):
		return "Scripts are off" + firstIf(u.security.Strict(), " with STIG hardening.", ".")
	case b.Action == "request" && u.isOff("automation"):
		return "Web requests are off" + firstIf(u.security.Strict(), " with STIG hardening.", ".")
	}
	if !singleTarget(b) {
		return ""
	}
	if t == nil || !t.online() {
		return "Open a terminal first."
	}
	if _, cast := u.cast[t.info.ID]; cast {
		return "Stop typing into several sessions before using this button."
	}
	if b.Action == "insert" && !b.ValidInsert() {
		return "Enter one line of visible text in the button editor."
	}
	return ""
}

func (u *UI) buttonTip(b model.Button) string {
	switch {
	case b.Action == "insert":
		return strings.TrimSuffix("Inserts without Enter: "+strings.TrimSpace(b.Value)+"\n"+b.Tooltip, "\n")
	case b.Action == "send" && b.Target == "single":
		return strings.TrimSpace(readable(b.Value) + "\n" + b.Tooltip)
	}
	return b.Tooltip
}

// asks tells whether a button asks before it runs. This goes by where it goes
// and by what the user chose, never by a guess about the commands in it.
func asks(b model.Button, tabs []*tab) bool {
	prod := anyProduction(tabs)
	switch {
	case len(tabs) > 1 && prod, b.Ask == "always", b.Confirm:
		return true
	case b.Ask == "never":
		return false
	}
	return len(tabs) > 1 || b.Ask != "many" && prod
}

// press does what a button is for.
func (u *UI) press(b model.Button) {
	if u.profileKey.ScreenLocked() {
		u.say("Unlock GigaPuTTY first.", true)
		return
	}
	t := u.current()
	if why := u.unavailable(b, t); why != "" && !singleTarget(b) {
		u.say(why, true)
		return
	}
	switch b.Action {
	case "command":
		u.command(b.Value)
		return
	case "session":
		if s := u.sessionByID(b.Value); s != nil {
			u.launch(*s, false)
		} else {
			u.say("The session of this button does not exist any more.", true)
		}
		return
	case "request":
		u.pressRequest(b, t)
		return
	}
	if why := u.unavailable(b, t); why != "" {
		u.say(why, true)
		return
	}
	single := singleTarget(b)
	var tabs []*tab
	switch {
	case single || b.Action == "script" && t != nil:
		tabs = []*tab{t}
	case b.Target == "all":
		for _, v := range u.tabsInOrder() {
			if v.online() {
				tabs = append(tabs, v)
			}
		}
	default:
		tabs = u.targets(t)
	}
	if len(tabs) == 0 || !tabs[0].online() {
		switch {
		case b.Target == "all":
			u.toast("No session is connected.")
		case t == nil:
			u.toast("Open a session first.")
		case t.info.Session.Kube.View():
			u.toast(t.title() + " is there to read. Nothing can be typed into it.")
		default:
			u.toast(t.title() + " is not connected.")
		}
		return
	}
	ids := destinations(tabs)
	run := func() {
		if !u.unchanged(ids) || single && u.current() != t {
			u.say("The terminal in front changed. Try again.", true)
			return
		}
		if why := u.unavailable(b, t); why != "" {
			u.say(why, true)
			return
		}
		switch b.Action {
		case "insert":
			if err := app.CheckInsert(u.a, ids[0].Tab, b.Value); err != nil {
				u.problem(err)
				return
			}
			t.typed()
			t.vt.SendText(b.Value)
		case "script":
			u.task(func() error { return u.a.RunScriptAt(ids[0].Tab, ids[0].Generation, b.Value, nil) })
		case "send", "":
			selection := ""
			if t != nil && strings.Contains(b.Value, "{{") {
				selection = t.selection()
			}
			u.runMacro(ids, b.Label, b.Value, selection, "")
		default:
			u.say("This button does something that this version does not know.", true)
		}
		if t != nil {
			u.focusOn(t)
		}
	}
	// Hardening does not type into several sessions without a look at them.
	// Production script approval belongs to the shared execution path.
	if b.Action == "script" && len(tabs) == 1 && anyProduction(tabs) || !asks(b, tabs) && !(u.security.Strict() && len(tabs) > 1) {
		run()
		return
	}
	text := readable(b.Value)
	accept := "Send"
	switch b.Action {
	case "script":
		text, accept = "", "Run the script"
	case "insert":
		text, accept = b.Value, "Insert without Enter"
	}
	u.sendDialog(strings.TrimSuffix(b.Label, "…")+" on ", tabs, text, accept, anyProduction(tabs), run)
}

func (u *UI) pressRequest(b model.Button, t *tab) {
	id := ""
	if t != nil {
		id = t.info.ID
	}
	run := func() {
		go func() {
			a, err := u.a.SendRequest(b.Value, id)
			u.post(func() {
				if err != nil {
					u.problem(err)
				} else if a != nil {
					u.say(b.Label+": "+a.Text+", "+digits(int(a.Ms))+" ms", a.Status >= 400)
				}
			})
		}()
	}
	if b.Ask == "always" || b.Confirm {
		u.confirm(strings.TrimSuffix(b.Label, "…")+"?", "Sends a web request.", "Send", run)
	} else {
		run()
	}
}
