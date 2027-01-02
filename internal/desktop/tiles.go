package desktop

import (
	"image"
	"regexp"
	"slices"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

const headHigh = 32 // of a tile

// carry is what the mouse drags: a tab, or sessions of the list.
type carry struct {
	tab  *tab
	ids  []string
	name string
	// where it would go
	to     *node
	side   string
	space  *space
	folder *string
	bar    bool // it comes from the bar above the tiles
	before *tab // where it would go there
}

func (c canvas) tiles(x, y, w, h int) {
	ws := c.ws()
	c.UI.area = image.Pt(w, h)
	if d := c.UI.carry; d != nil {
		d.to, d.side, d.space, d.before = nil, "", nil, nil
	}
	if ws.root == nil {
		c.plate(x, y, w, h, c.side, false)
		c.area(x, y, w, h, func(c canvas) { c.launcher(c.start, nil, "") })
		if d := c.UI.carry; d != nil && c.mouse.In(image.Rect(x, y, x+w, y+h)) {
			d.side = sideCenter
			c.zone(x+8, y+8, w-16, h-16, firstIf(len(d.ids) > 1, "Open "+digits(len(d.ids))+" sessions here", "Open it here"))
		}
		return
	}
	if ws.hides() {
		// What was opened connects, also when it is not on screen.
		for _, t := range ws.all() {
			if l := ws.root.of(t); !t.blank && (l == nil || ws.full && t != ws.focus) {
				t.begin()
			}
		}
		c.plate(x, y, w, listHigh, c.bar, false)
		c.area(x, y, w, listHigh, func(c canvas) { c.sessions(ws) })
		y += listHigh + c.between
		h -= listHigh + c.between
	}
	if ws.full && ws.root.of(ws.focus) != nil {
		c.tile(ws, ws.root.of(ws.focus), x, y, w, h)
		return
	}
	c.view(ws, ws.root, x, y, w, h)
}

func (c canvas) view(ws *space, n *node, x, y, w, h int) {
	if n.dir == "" {
		c.tile(ws, n, x, y, w, h)
		return
	}
	row, gap := n.dir == "row", c.between
	room := h
	if row {
		room = w
	}
	room -= gap * (len(n.kids) - 1)
	at, used := 0, 0.0
	for i, k := range n.kids {
		from := int(used*float64(room) + .5)
		used += n.sizes[i]
		size := int(used*float64(room)+.5) - from
		if i == len(n.kids)-1 {
			size = room - from
		}
		if row {
			c.view(ws, k, x+at, y, size, h)
		} else {
			c.view(ws, k, x, y+at, w, size)
		}
		at += size
		if i < len(n.kids)-1 {
			id := "split" + ws.name + k.leaves()[0].id + digits(i) + n.dir
			more := max(2, 8-gap) / 2 // a theme can have no room there
			box := image.Rect(x+at-more, y, x+at+gap+more, y+h)
			cursor := pointer.CursorColResize
			if !row {
				box = image.Rect(x, y+at-more, x+w, y+at+gap+more)
				cursor = pointer.CursorRowResize
			}
			over := c.touch(id, box.Min.X, box.Min.Y, box.Dx(), box.Dy(), "", touch{
				cursor: cursor,
				drag: func() {
					a := c.buttons[id]
					if a == nil {
						return
					}
					if c.grabFrom != a.from {
						c.grabFrom, c.grabShare = a.from, n.sizes[i]
					}
					d := c.mouse.Y - a.from.Y
					if row {
						d = c.mouse.X - a.from.X
					}
					n.resize(i, c.grabShare+float64(d)/float64(max(1, room))-n.sizes[i])
				},
				drop: func(bool) { c.grabFrom = image.Point{}; c.scheduleSave() },
				double: func() {
					n.sizes = even(len(n.kids))
					c.scheduleSave()
				},
			})
			if a := c.buttons[id]; over || a != nil && a.drag {
				if row {
					c.box(x+at+gap/2-1, y+h/2-18, 3, 36, 1, c.accent)
				} else {
					c.box(x+w/2-18, y+at+gap/2-1, 36, 3, 1, c.accent)
				}
			}
			at += gap
		}
	}
}

func (t *tab) label() string {
	if t.blank {
		return "Empty tile"
	}
	return t.title()
}

// production is the mark of a production system, right is where it ends.
func (c canvas) production(right, y int, matched bool) int {
	name := firstIf(matched, "PROD CHECK", "PRODUCTION")
	tw, _ := c.measureFont(name, 11, "", 0)
	c.box(right-tw-15, y, tw+15, 18, 3, c.prod)
	c.label(right-tw-8, y, tw+8, 18, 11, rgb(0xffffff), name, font.Bold)
	return tw + 15
}

// ledOn is a led on a title bar. In some themes that has a color of its own.
func (c canvas) ledOn(x, y int, t *tab, bg ink) {
	if contrast(bg, c.panel) > 1.6 {
		c.dot(x, y, 7, c.panel)
	}
	c.led(x, y, t)
}

// led shows the state of a tab: open, on its way, failed or neither.
func (c canvas) led(x, y int, t *tab) {
	switch {
	case t != nil && t.alert:
		c.glow(x, y, c.warn)
	case t == nil || t.blank:
		c.ringDot(x, y)
	case t.info.State == "open":
		c.glow(x, y, c.up)
	case t.info.State == "connecting":
		c.glow(x, y, c.warn)
	case t.info.Error != "":
		c.glow(x, y, c.palette.bad)
	default:
		c.ringDot(x, y)
	}
}

func (c canvas) glow(x, y int, col ink) {
	for r := 8; r > 4; r-- {
		c.dot(x, y, r, ink{R: col.R, G: col.G, B: col.B, A: 14})
	}
	c.dot(x, y, 4, col)
}

func (c canvas) ringDot(x, y int) {
	r := float32(c.p(7)) / 2
	at := f32.Pt(float32(c.p(x)), float32(c.p(y)))
	oval := clip.Ellipse{Min: image.Pt(int(at.X-r), int(at.Y-r)), Max: image.Pt(int(at.X+r), int(at.Y+r))}
	c.stroke(oval.Path(c.gtx.Ops), max(1, c.gtx.Metric.PxPerDp)*1.4, blend(c.panel, c.sub, .8))
}

// listHigh is the height of the bar above the tiles.
const listHigh = 36

// sessions is the bar above the tiles. It has every session of the workspace
// by its own name, whenever some of them are not on screen.
func (c canvas) sessions(ws *space) {
	list := ws.ordered()
	shown, total := len(ws.root.leaves()), len(ws.tiles())
	name, act := "Show all "+digits(len(list)), c.showAll
	if ws.full {
		name, act = "Show "+digits(shown)+" tiles", c.fill
		if shown == total {
			name = "Show all " + digits(shown) + " tiles"
		}
	}
	w := c.width()
	if w < 360 {
		name = ""
	}
	bw := firstInt(name == "", 32, c.textW(name)+43)
	c.push("showall", btn{name: name, icon: "all", pri: true, tip: joined(firstIf(ws.full, "Back to the tiles", "A tile of its own for every session"), c.keysFor("fill"))}, w-bw-5, 5, bw, 26, act, false)

	// All get what their names need, or else the longest give way first.
	const least, more = 92, 30
	room := w - bw - 16
	widths := make([]int, len(list))
	wide := 0
	for i, t := range list {
		widths[i] = min(c.textW(t.label()), 220) + 52
		wide = max(wide, widths[i])
	}
	sum := func() int {
		n := 0
		for _, v := range widths {
			n += min(v, wide) + 4
		}
		return n
	}
	for wide > least && sum() > room {
		wide--
	}
	from, to := 0, len(list)
	if sum() > room {
		// Those around the focused one stay, a menu has all.
		room -= more
		at := max(0, slices.Index(list, ws.focus))
		from, to = at, at+1
		used := min(widths[at], wide) + 4
		for {
			if to < len(list) && used+min(widths[to], wide)+4 <= room {
				used += min(widths[to], wide) + 4
				to++
			} else if from > 0 && used+min(widths[from-1], wide)+4 <= room {
				from--
				used += min(widths[from], wide) + 4
			} else {
				break
			}
		}
	}
	d := c.UI.carry
	in := d != nil && d.tab != nil && ws.of(d.tab) != nil && c.mouse.In(image.Rect(c.ox, c.oy, c.ox+w-bw-10, c.oy+listHigh))
	x := 5
	for i := from; i < to; i++ {
		t, tw := list[i], min(widths[i], wide)
		l := ws.of(t)
		on := t == ws.focus
		there := !ws.full && l.active == t && !slices.Contains(ws.wait, l)
		id := "session" + digits(t.order)
		tip := firstIf(on || there, "", "Click to show it here. Drag it beside a tile to see both")
		menu := func() { c.tileMenu(t) }
		if !on && !there {
			menu = func() { c.waitingMenu(t) }
		}
		more := c.dragTab(t, touch{click: func() { c.selectTab(t) }, menu: menu, middle: func() { c.closeTab(t) }})
		more.drag = func() {
			if c.UI.carry == nil {
				c.UI.carry = &carry{tab: t, name: t.label(), bar: true}
			}
		}
		over := c.touch(id, x, 5, tw-22, 26, strings.TrimSpace(t.tip()+"\n"+tip), more)
		fg := c.fg
		switch {
		case !there && t.calls():
			c.box(x, 5, tw, 26, min(c.radius, 7), c.warn)
			fg = inkOn(c.warn)
		case on:
			c.outline(x, 5, tw, 26, min(c.radius, 7), c.active, blend(c.active, c.fg, .12))
		case over:
			c.box(x, 5, tw, 26, min(c.radius, 7), c.hover)
		case there:
			c.box(x, 5, tw, 26, min(c.radius, 7), blend(c.bar.top, c.fg, .07))
		default:
			fg = blend(c.panel, c.fg, .8)
		}
		if !there && t.calls() {
			c.icon("bell", x+8, 12, 12, fg)
		} else {
			c.led(x+14, 18, t)
		}
		c.text(x+26, 5, tw-48, 26, fg, t.label())
		c.toolOn(id+"x", x+tw-22, 9, 18, "x", "Close "+t.label(), firstInk(!there && t.calls(), fg, c.fg), func() { c.closeTab(t) })
		if in && (d.bar || ws.full || shown < 2) && c.mouse.X < c.ox+x+tw/2 && d.side == "" {
			d.side, d.before = sideOrder, t
			c.box(x-3, 6, 2, 24, 1, c.accent)
		}
		x += tw + 4
	}
	if to-from < len(list) {
		hidden := slices.Concat(list[:from], list[to:])
		c.rest("sessions-all", x, 6, 24, "All "+digits(len(list))+" sessions of the workspace", slices.ContainsFunc(hidden, (*tab).calls), func() {
			var items []entry
			for _, t := range list {
				items = append(items, entry{name: t.label(), kind: 't', on: t == ws.focus, note: callNote(t), run: func() { c.selectTab(t) }})
			}
			c.openMenu(items...)
		})
	}
	if in {
		c.zoned = c.frame
		switch {
		case !d.bar && !ws.full && shown > 1:
			d.side = sideBar
			c.zone(4, 3, w-bw-14, listHigh-6, "Let it wait here")
		case d.side == "":
			d.side = sideOrder // behind all of them
			c.box(x-3, 6, 2, 24, 1, c.accent)
		}
	}
}

// waitingMenu is for a session in the bar that is not on screen. It stays where
// it is until something is chosen.
func (u *UI) waitingMenu(t *tab) {
	w := u.ws()
	to := w.root.of(w.focus)
	if to == nil {
		return
	}
	beside := func(side string) func() {
		return func() {
			if w.of(t) != nil && w.root.of(w.focus) == to {
				w.move(t, to, side)
				u.selectTab(t)
			}
		}
	}
	name := to.active.label()
	items := []entry{
		{name: "Show it here", icon: "chevr", keys: "Click", run: func() { u.selectTab(t) }},
		{name: "Show it beside " + name, icon: "right2", run: beside(sideRight)},
		{name: "Show it below " + name, icon: "below2", run: beside(sideDown)},
		ruleLine,
	}
	items = append(items, u.moves(w, t)...)
	items = append(items, ruleLine, entry{name: "Close", icon: "x", run: func() { u.closeTab(t) }})
	u.openMenu(items...)
}

// moves are the other workspaces that a tab can go to.
func (u *UI) moves(w *space, t *tab) []entry {
	var items []entry
	for i, x := range u.spaces {
		if x != w && i < 10 {
			items = append(items, entry{name: "Move to " + x.name, icon: "chevr", run: func() { u.sendTo(t, x) }})
		}
	}
	if len(w.all()) > 1 {
		items = append(items, entry{name: "Move to a new workspace", icon: "plus", run: func() { u.sendTo(t, nil) }})
	}
	return items
}

// reorder puts a tab in front of another one in the bar, or behind all.
func (w *space) reorder(t, before *tab) {
	if t == before {
		return
	}
	list := slices.DeleteFunc(w.ordered(), func(o *tab) bool { return o == t })
	var orders []int
	for _, o := range w.ordered() {
		orders = append(orders, o.order)
	}
	at := slices.Index(list, before)
	if at < 0 {
		at = len(list)
	}
	for i, o := range slices.Insert(list, at, t) {
		o.order = orders[i]
	}
}

func (c canvas) tile(ws *space, l *node, x, y, w, h int) {
	if w < 24 || h < headHigh {
		return
	}
	t := l.active
	on := slices.Contains(l.tabs, ws.focus)
	c.plate(x, y, w, h, c.side, on)
	place := image.Rect(x, y, x+w, y+h)
	c.area(x, y, w, h, func(c canvas) {
		defer clip.UniformRRect(image.Rectangle{Max: c.gtx.Constraints.Max}, c.p(c.radius)).Push(c.gtx.Ops).Pop()
		if c.comparing() {
			c.compareTerminalHead(t, w)
		} else {
			c.tileHead(ws, l, on, w)
		}
		if t.blank {
			c.area(0, headHigh, w, h-headHigh, func(c canvas) { c.launcher(t.launch, t, "") })
			return
		}
		bg, _, _ := t.colors()
		if model.FilesOnly(t.info.Session.Protocol) {
			c.box(0, headHigh, w, h-headHigh, 0, c.panel)
			if t.info.State == "open" {
				c.area(0, headHigh, w, h-headHigh, func(c canvas) { c.filesOf(t) })
				return
			}
			if !t.started && t.info.State == "new" {
				t.cols, t.rows = 80, 24
				t.start()
			}
		} else {
			c.box(0, headHigh, w, h-headHigh, 0, bg)
			c.area(9, headHigh+7, w-19, h-headHigh-12, func(c canvas) { c.terminal(t) })
			c.termBar(t, w-10, headHigh+3, 9, h-headHigh-6)
			c.finder(t, w)
		}
		if t.info.State != "open" && t.info.State != "new" {
			c.status(t, w, h)
		}
	})
	if d := c.UI.carry; !c.comparing() && d != nil && c.mouse.In(place) && !(d.tab != nil && len(l.tabs) == 1 && t == d.tab) && (d.tab == nil || ws.of(d.tab) != nil) {
		c.dropOn(d, l, x, y, w, h)
	}
}

// dropOn shows where something that is dragged would go.
func (c canvas) dropOn(d *carry, l *node, x, y, w, h int) {
	px, py := float64(c.mouse.X-x)/float64(w), float64(c.mouse.Y-y)/float64(h)
	side := sideCenter
	middle := px > .3 && px < .7 && py > .3 && py < .7
	ws := c.ws()
	hidden := d.tab != nil && (ws.full || ws.root.of(d.tab) == nil)
	switch {
	case d.tab == nil && l.active.blank, c.mouse.Y-y < headHigh:
	case middle && d.tab != nil && !slices.Contains(l.tabs, d.tab) && (hidden || len(ws.of(d.tab).tabs) == 1):
		side = sideSwap
	default:
		best := px
		side = sideLeft
		for _, v := range []struct {
			at   float64
			side string
		}{{1 - px, sideRight}, {py, sideUp}, {1 - py, sideDown}} {
			if v.at < best {
				best, side = v.at, v.side
			}
		}
	}
	d.to, d.side = l, side
	text := map[string]string{sideLeft: "Put it on the left", sideRight: "Put it on the right", sideUp: "Put it above", sideDown: "Put it below", sideCenter: "Share this tile, as a tab", sideSwap: firstIf(hidden, "Show it here", "Swap the two tiles")}[side]
	if d.tab == nil {
		text = map[string]string{sideLeft: "Open it on the left", sideRight: "Open it on the right", sideUp: "Open it above", sideDown: "Open it below", sideCenter: "Open it in this tile, as a tab"}[side]
		if l.active.blank {
			c.zone(x+8, y+8, w-16, h-16, "Open it here")
			return
		}
	}
	switch side {
	case sideLeft:
		c.zone(x+8, y+8, w/2-12, h-16, text)
	case sideRight:
		c.zone(x+w/2+4, y+8, w/2-12, h-16, text)
	case sideUp:
		c.zone(x+8, y+8, w-16, h/2-12, text)
	case sideDown:
		c.zone(x+8, y+h/2+4, w-16, h/2-12, text)
	case sideCenter:
		c.zone(x+8, y+4, w-16, 38, text)
	default:
		c.zone(x+8, y+8, w-16, h-16, text)
	}
}

func (c canvas) zone(x, y, w, h int, text string) {
	c.UI.zoned = c.frame
	a := c.accent
	c.box(x, y, w, h, 9, ink{R: a.R, G: a.G, B: a.B, A: 46})
	for _, r := range [][4]int{{x, y, w, 2}, {x, y + h - 2, w, 2}, {x, y, 2, h}, {x + w - 2, y, 2, h}} {
		c.box(r[0], r[1], r[2], r[3], 1, a)
	}
	tw := c.textW(text)
	c.outline(x+(w-tw-24)/2, y+(h-28)/2, tw+24, 28, 7, c.panel, a)
	c.strong(x+(w-tw)/2, y+(h-28)/2, tw+8, 28, c.fg, text)
}

// carried draws what is dragged beside the mouse.
func (c canvas) carried() {
	name := c.holds
	if d := c.UI.carry; d != nil {
		name = d.name
	}
	if c.zoned == c.frame {
		return // the place says enough
	}
	if name == "" {
		return
	}
	w := min(c.textW(name), 200) + 24
	x, y := c.mouse.X+12, c.mouse.Y+14
	c.box(x, y+2, w, 28, 7, ink{A: 90})
	c.outline(x, y, w, 28, 7, c.panel, c.accent)
	c.text(x+12, y, w-16, 28, c.fg, name)
	c.gtx.Execute(op.InvalidateCmd{})
}

// dragTab lets a tab be moved with the mouse.
func (c canvas) dragTab(t *tab, more touch) touch {
	u := c.UI
	more.drag = func() {
		if u.carry == nil {
			u.carry = &carry{tab: t, name: t.label()}
		}
	}
	more.drop = func(ok bool) {
		d := u.carry
		u.carry = nil
		if !ok || d == nil || u.spaceOf(t) < 0 {
			return
		}
		w := u.ws()
		switch {
		case d.space != nil:
			u.sendTo(t, d.space)
		case d.side == sideOrder:
			w.reorder(t, d.before)
			u.scheduleSave()
		case d.side == sideBar:
			u.setAside(t)
		case d.to != nil && w.of(t) != nil:
			switch from := w.root.of(t); {
			case d.side != sideSwap:
				w.move(t, d.to, d.side)
			case from == nil || w.full:
				w.focus = d.to.active // it takes this place
			case from.active == t:
				swapTiles(from, d.to)
			}
			u.selectTab(t)
		}
	}
	return more
}

// dropSessions opens what was dragged from the list, or moves it to a folder.
func (u *UI) dropSessions(d *carry) {
	var list []model.Session
	for _, id := range d.ids {
		if s := u.sessionByID(id); s != nil {
			list = append(list, *s)
		}
	}
	if d.side == "" || len(list) == 0 {
		return
	}
	side := d.side
	if d.to != nil {
		u.selectTab(d.to.active)
		if d.to.active.blank {
			side = ""
		}
	} else {
		side = ""
	}
	for i, s := range list {
		if i > 0 && side != sideCenter {
			side = ""
		}
		u.launchAt(s, false, side)
	}
}

func (c canvas) tileHead(ws *space, l *node, on bool, w int) {
	t := l.active
	face, fg := c.head, c.fg
	if on {
		face, fg = c.focused, c.title
	}
	c.gradient(0, 0, w, headHigh, 0, face)
	id := "tile" + l.id
	several := len(l.tabs) > 1
	tiles := len(ws.root.leaves())
	menu := func() { c.tileMenu(t) }
	fill := func() {
		if tiles > 1 || ws.hides() {
			c.selectTab(l.active)
			c.fill()
		}
	}
	c.touch(id+"head", 0, 0, w, headHigh, "", c.dragTab(t, touch{click: func() { c.selectTab(l.active) }, double: fill, menu: menu, plain: true, quiet: true}))

	// The tile can be moved by everything on its title bar, also where a click
	// does something.
	part := func(name string, x, y, w, h int, tip string, fn func()) bool {
		more := touch{click: fn, menu: menu}
		if fn == nil {
			more = touch{click: func() { c.selectTab(l.active) }, double: fill, menu: menu, plain: true}
		}
		return c.touch(id+name, x, y, w, h, tip, c.dragTab(t, more)) && fn != nil
	}

	edge := w - 27
	c.toolOn(id+"x", edge, 5, 22, "x", joined(firstIf(several, "Close this tab", firstIf(t.blank, "Close this tile", "Close "+t.label())), c.keysFor("close")), fg, func() { c.closeTab(l.active) })
	if tiles > 1 || ws.full || len(ws.wait) > 0 {
		edge -= 25
		c.toolOn(id+"fill", edge, 5, 22, firstIf(ws.full, "all", "fill"), joined(firstIf(ws.full, "Show all tiles", "Fill the workspace"), c.keysFor("fill")), fg, func() { c.selectTab(l.active); c.fill() })
	}
	if w > 330 {
		edge -= 25
		c.toolOn(id+"new", edge, 5, 22, "plus", "Open another session", fg, func() { c.selectTab(l.active); c.newMenu(true) })
	}
	if several {
		edge -= 25
		c.toolOn(id+"split", edge, 5, 22, "split", "Give each of these "+digits(len(l.tabs))+" a place of its own", fg, func() { c.separate(ws, l) })
	}
	edge -= 6
	sub := blend(face.top, fg, .72)
	if len(c.cast) > 0 && t.online() {
		// First of all, so that nothing ever pushes it out.
		_, in := c.cast[t.info.ID]
		name := firstIf(in, firstIf(edge > 240, "Shares keys", "Keys"), firstIf(edge > 240, "Left out", ""))
		if tw, _ := c.measureFont(name, 12, "", 0); name != "" {
			at := edge - tw - 18
			part("cast", at, 6, tw+17, 20, "Keys typed into one of these tiles go to all of them", func() { c.share(t) })
			if in {
				c.box(at, 6, tw+17, 20, 4, c.castMarker)
				c.label(at+8, 6, tw+8, 20, 12, inkOn(c.castMarker), name, font.Medium)
			} else {
				c.outline(at, 6, tw+17, 20, 4, face.top, sub)
				c.label(at+8, 6, tw+8, 20, 12, sub, name, font.Medium)
			}
			edge = at - 8
		}
	}
	if t.calls() || t.quiet {
		name, tip, fn := "Waits for silence", "You are called when nothing has come for 10 seconds. Click to stop that", t.tellWhenQuiet
		if t.calls() {
			name, tip, fn = "Output stopped "+t.silent.Format("15:04"), "Nothing came for 10 seconds", func() { c.selectTab(t) }
		}
		if edge < 300 {
			name = firstIf(t.quiet, "Waits", "Stopped")
		}
		tw, _ := c.measureFont(name, 12, "", 0)
		at := edge - tw - 18
		part("silent", at, 6, tw+17, 20, tip, fn)
		if t.quiet {
			c.outline(at, 6, tw+17, 20, 4, face.top, sub)
			c.label(at+8, 6, tw+8, 20, 12, sub, name, font.Medium)
		} else {
			c.box(at, 6, tw+17, 20, 4, c.warn)
			c.label(at+8, 6, tw+8, 20, 12, inkOn(c.warn), name, font.Medium)
		}
		edge = at - 8
	}
	x := 12
	if several {
		x = c.tabStrip(l, on, fg, face.top, edge)
	} else {
		if col := t.info.Session.Color; col != "" && !t.blank {
			c.box(0, 0, 4, headHigh, 0, c.markerInk(col))
			x += 2
		}
		c.ledOn(x+4, 16, t, face.top)
		name := t.label()
		tw, _ := c.measureFont(name, 13, "", 0)
		tw = min(tw+3, max(70, (edge-x)*3/5))
		c.strong(x+16, 0, tw, headHigh, fg, name)
		x += 16 + tw + 8
	}
	if t.blank {
		return
	}
	s := t.info.Session
	// What stands at the right end goes first, the address gets the rest.
	word := func(text, tip string, fg ink, medium bool, fn func()) {
		tw, _ := c.measure(text, 12, false, 0)
		if x+tw+6 > edge {
			return
		}
		weight := font.Normal
		if medium {
			weight = font.Medium
		}
		if tip != "" || fn != nil {
			if part(text, x-3, 5, tw+8, 22, tip, fn) {
				c.box(x-3, 6, tw+8, 20, 4, ink{R: fg.R, G: fg.G, B: fg.B, A: 30})
			}
		}
		c.label(x, 0, tw+5, headHigh, 12, fg, text, weight)
		x += tw + 12
	}
	if t.info.Private {
		word("Private", "Not in the recent connections, not restored, without logs, history or saved passwords", fg, true, nil)
	}
	if t.info.Logging != "" {
		word("Logging", t.info.Logging, sub, false, nil)
	}
	if t.info.Recording {
		word("Recording", "What you type becomes a button. Click to stop", legibleOn(blend(fg, c.palette.bad, .75), face.top, fg), true, func() { c.record(t) })
	}
	if t.info.Guarded() {
		name := firstIf(w > 520, "PRODUCTION", "PROD")
		if t.info.ProductionCheck != "" {
			name = firstIf(w > 520, "PROD CHECK", "PROD?")
		}
		tw, _ := c.measureFont(name, 11, "", 0)
		if x+tw+16 < edge {
			c.box(x, 7, tw+15, 18, 3, c.prod)
			c.label(x+7, 7, tw+8, 18, 11, rgb(0xffffff), name, font.Bold)
			x += tw + 23
		}
	}
	if n := s.Criticality; n > 0 && w > 230 {
		name := firstIf(w > 520, "CRITICALITY ", "CRIT ") + digits(n)
		tw, _ := c.measureFont(name, 11, "", 0)
		if x+tw+14 < edge {
			var fn func()
			if s.ID != "" {
				fn = func() { c.askCriticality([]model.Session{s}, t.title()) }
			}
			over := part("crit", x, 7, tw+13, 18, levelTip(n), fn)
			// On the color of the panels, so that every title bar leaves it legible.
			c.box(x, 7, tw+13, 18, 3, blend(c.panel, c.levelInk(n), firstFloat(over, .4, .26)))
			c.label(x+6, 7, tw+7, 18, 11, blend(c.fg, c.levelInk(n), .6), name, font.Medium)
			x += tw + 21
		}
	}
	if p := t.info.Pending; p != nil {
		word("Reconnect to apply", "The settings were changed. The next connection goes to "+summary(*p)+". Click to look at them", legibleOn(blend(fg, c.warn, .8), face.top, fg), true, func() { c.session(*p) })
	}
	if t.info.Deleted {
		word("Removed", "The saved session was deleted", legibleOn(blend(fg, c.palette.bad, .75), face.top, fg), true, nil)
	}
	if t.hasSecurity() && edge-x >= 40 {
		i := t.info.Info
		title := securityTitle(i)
		if c.security.Strict() && len(i.Weak) != 0 {
			title = "Maintenance · weak SSH"
		}
		label := title
		tip := title
		if i.KeyExchange != "" {
			tip += "\nKey exchange: " + i.KeyExchange
		}
		if i.CipherOut != "" {
			tip += "\nOutgoing cipher: " + i.CipherOut
		}
		tip += "\nOpen connection security"
		detail := i.CipherOut
		if i.PostQuantum {
			detail = hybridName(i.KeyExchange)
		}
		if detail != "" && len(i.Weak) == 0 {
			long := title + " · " + detail
			if tw, _ := c.measure(long, 12, false, 0); tw+210 <= edge-x {
				label = long
			}
		}
		tw, _ := c.measure(label, 12, false, 0)
		show := tw+120 <= edge-x
		width := firstInt(show, tw+49, 28)
		at := edge - width
		col := sub
		warning := !i.Encrypted || len(i.Weak) > 0
		if part("secure", at, 4, width, 24, tip, func() { c.securityDetails(t) }) {
			c.box(at, 4, width, 24, min(c.radius, 6), blend(face.top, fg, .12))
			col = fg
		}
		if warning {
			col = legibleOn(blend(fg, c.warn, .8), face.top, fg)
		}
		c.icon(firstIf(i.Encrypted, "lock", "unlock"), at+7, 9, 14, col)
		if show {
			c.small(at+26, 0, tw+4, headHigh, col, label)
			c.icon("chevr", edge-16, 11, 10, col)
		}
		edge = at - 6
	}
	address := t.address()
	aw, _ := c.measure(address, 12, false, 0)
	if room := edge - x; room > 60 {
		aw = min(aw+3, room)
		if part("address", x-3, 5, aw+6, 22, "Connection details", func() { c.details(t) }) {
			c.box(x, 23, aw-2, 1, 0, sub)
		}
		c.small(x, 0, aw, headHigh, sub, address)
	}
}

// address is what the connection goes to, with the peer when it is another one.
func (t *tab) address() string {
	s, i := t.info.Session, t.info.Info
	proto := first(i.Protocol, s.Protocol)
	if model.FilesOnly(s.Protocol) {
		proto = s.Protocol // not the ssh under it
	}
	switch s.Protocol {
	case "local":
		return "local shell"
	case model.ProtoKube:
		proto = "kubernetes"
	}
	to := first(t.info.Endpoint, summary(s))
	if s.Username != "" && !strings.Contains(to, "@") {
		to = s.Username + "@" + to
	}
	if i.Peer != "" && i.Peer != t.info.Endpoint {
		to += " · " + i.Peer
	}
	return proto + " " + to
}

// tabStrip draws the tabs of a tile and returns where it ends.
func (c canvas) tabStrip(l *node, on bool, fg, bg ink, edge int) int {
	n := len(l.tabs)
	room := edge - 150
	if edge < 420 {
		room = edge - 10
	}
	width := min(170, max(58, room/n))
	most := max(1, room/width)
	at := slices.Index(l.tabs, l.active)
	from := min(max(0, at-most+1), max(0, n-most))
	x := 0
	for i := from; i < min(n, from+most); i++ {
		t := l.tabs[i]
		w := width
		id := "tab" + l.id + "-" + digits(i)
		fg := fg
		over := c.touch(id, x, 0, w-22, headHigh, t.tip(), c.dragTab(t, touch{click: func() { c.selectTab(t) }, menu: func() { c.tileMenu(t) }, middle: func() { c.closeTab(t) }}))
		if t == l.active {
			c.box(x, 0, w, headHigh, 0, ink{R: fg.R, G: fg.G, B: fg.B, A: 34})
			c.box(x, headHigh-2, w, 2, 0, c.accent)
		} else if t.calls() {
			c.box(x, 0, w, headHigh, 0, c.warn)
			fg = inkOn(c.warn)
		} else if over {
			c.box(x, 0, w, headHigh, 0, ink{R: fg.R, G: fg.G, B: fg.B, A: 16})
		}
		if col := t.info.Session.Color; col != "" && !t.blank {
			c.box(x, 0, 3, headHigh, 0, c.markerInk(col))
		}
		if t != l.active && t.calls() {
			c.icon("bell", x+8, 10, 12, fg)
		} else {
			c.ledOn(x+14, 16, t, bg)
		}
		weight := font.Normal
		if t == l.active {
			weight = font.Medium
		}
		c.label(x+26, 0, w-46, headHigh, 13, fg, t.label(), weight)
		c.toolOn(id+"x", x+w-21, 7, 18, "x", "Close "+t.label(), fg, func() { c.closeTab(t) })
		c.box(x+w-1, 7, 1, headHigh-14, 0, ink{R: fg.R, G: fg.G, B: fg.B, A: 40})
		x += w
	}
	if n > most {
		hidden := slices.Concat(l.tabs[:from], l.tabs[min(n, from+most):])
		c.rest("tabs"+l.id, x+3, 5, 22, "All tabs of this tile", slices.ContainsFunc(hidden, (*tab).calls), func() {
			var items []entry
			for _, t := range l.tabs {
				items = append(items, entry{name: t.label(), kind: 't', on: t == l.active, note: callNote(t), run: func() { c.selectTab(t) }})
			}
			c.openMenu(items...)
		})
		x += 26
	}
	return x + 10
}

func (t *tab) tip() string {
	if t.blank {
		return ""
	}
	return t.title() + "\n" + t.address() + firstIf(t.calls(), "\nOutput stopped "+t.silent.Format("15:04"), "")
}

// calls reports whether the output that someone waits for has stopped, and
// nobody has come back yet.
func (t *tab) calls() bool { return !t.silent.IsZero() }

// rest is the button for those that do not fit beside it. It tells when one of
// them calls.
func (c canvas) rest(id string, x, y, sz int, tip string, calls bool, fn func()) {
	fg := c.fg
	if calls {
		c.box(x, y, sz, sz, min(c.radius, 5), c.warn)
		fg, tip = inkOn(c.warn), "Output stopped in one of them. "+tip
	}
	c.toolOn(id, x, y, sz, "chev", tip, fg, fn)
}

// callNote marks those in a menu that call.
func callNote(ts ...*tab) string {
	return firstIf(slices.ContainsFunc(ts, (*tab).calls), "Output stopped", "")
}

// toolOn is a small button on the head of a tile.
func (c canvas) toolOn(id string, x, y, sz int, icon, tip string, fg ink, fn func()) {
	if c.hit(id, x, y, sz, sz, tip, fn) {
		c.box(x, y, sz, sz, min(c.radius, 5), ink{R: fg.R, G: fg.G, B: fg.B, A: 38})
	}
	n := sz * 6 / 11
	c.icon(icon, x+(sz-n)/2, y+(sz-n)/2, n, blend(c.panel, fg, .85))
}

// tileMenu has everything that can be done with a tile.
func (u *UI) tileMenu(t *tab) {
	u.selectTab(t)
	w := u.ws()
	l := w.root.of(t)
	others := len(w.all()) > 1
	var items []entry
	if !t.blank {
		items = append(items, u.item(firstIf(t.connected(), "disconnect", "connect"), firstIf(t.info.State == "connecting", "Stop connecting", "")), u.item("connection"), u.item("duplicate"), u.settingsItem(t))
		for _, id := range []string{"config", "log-start", "log-to", "log-stop", "tunnels", "transfer"} {
			if u.usable(commandByID[id]) {
				items = append(items, u.item(id))
			}
		}
		items = append(items, ruleLine)
	}
	items = append(items, u.item("split-right"), u.item("split-below"), u.item("new-tab"), ruleLine)
	if len(w.tiles()) > 1 {
		items = append(items, u.item("fill", firstIf(w.full || len(w.root.leaves()) < 2, "Show all tiles", "Fill the workspace")))
		if !t.blank {
			items = append(items, u.item("set-aside"))
		}
	}
	if len(l.tabs) > 1 {
		items = append(items, entry{name: "Move beside the others of this tile", icon: "right2", run: func() {
			w.move(t, l, sideRight)
			u.selectTab(t)
		}}, entry{name: "Give each of them a place of its own", icon: "split", run: func() { u.separate(w, l) }})
	}
	items = append(items, u.moves(w, t)...)
	items = append(items, ruleLine, u.item("close", firstIf(t.blank, "Close this tile", "Close")))
	if others {
		items = append(items, u.item("close-others"))
	}
	u.openMenu(items...)
}

// clock is a time of today, or one with its date.
func clock(at, now time.Time) string {
	if at.Format(time.DateOnly) == now.Format(time.DateOnly) {
		return at.Format(time.TimeOnly)
	}
	return at.Format(time.DateTime)
}

// status tells why a tile has no connection, and what can be done about it.
func (c canvas) status(t *tab, w, h int) {
	id := "status" + t.info.ID
	busy := t.info.State == "connecting"
	if t.info.Hint {
		tw := min(w-40, c.textW(t.info.Status)+70)
		x, y := (w-tw)/2, headHigh+(h-headHigh-128)/2
		c.plate(x, y, tw, 128, c.side, false)
		c.icon("key", w/2-12, y+18, 24, c.warn)
		n := c.textW(t.info.Status)
		c.strong(w/2-n/2, y+52, n+10, 22, c.fg, t.info.Status)
		c.push(id+"stop", btn{name: "Stop"}, w/2-33, y+84, 66, 29, func() { go c.a.Disconnect(t.info.ID) }, false)
		return
	}
	if !busy && t.info.Error == "" && t.info.Session.Kube.Show == "crash" {
		return // a text that is complete has lost no connection
	}
	text := first(sentence(t.info.Error), t.info.Status, firstIf(busy, "Connecting…", firstIf(t.info.Ended, "The session has ended", "Not connected")))
	if !busy && !t.ended.IsZero() {
		text += "\nOffline since " + clock(t.ended, time.Now())
	}
	bw := min(w-24, 460)
	tw, th := c.measure(text, 13, false, bw-26)
	bw = min(bw, max(tw+28, 262))
	bh := th + 62
	x, y := w-bw-12, h-bh-12
	if bh > h-headHigh-16 {
		y = headHigh + 8
	}
	c.plate(x, y, bw, bh, c.side, false)
	fg := c.fg
	if t.info.Error != "" {
		fg = c.palette.bad
	}
	c.para(x+13, y+11, bw-26, 13, fg, text, false)
	at := x + bw - 11
	put := func(b btn) {
		width := c.textW(b.name) + 24
		if b.icon != "" {
			width += 19
		}
		at -= width
		c.push(id+b.name, b, at, y+bh-40, width, 29, b.fn, false)
		at -= 7
	}
	if busy {
		put(btn{name: "Stop", fn: func() { go c.a.Disconnect(t.info.ID) }})
		return
	}
	if t.info.Error == app.NoShell {
		put(btn{name: "Open one beside it…", icon: "server", pri: true, fn: func() { c.kubeBeside(t) }})
		put(btn{name: "Close", fn: func() { c.closeTab(t) }})
		return
	}
	put(btn{name: "Connect", icon: "again", pri: true, tip: "Enter connects again as well", fn: func() { c.selectTab(t); t.start() }})
	put(btn{name: "Close", fn: func() { c.closeTab(t) }})
	if b := t.info.Block; b != nil {
		put(btn{name: "Block details", fn: func() { c.blockedConnection(b) }})
	} else {
		put(btn{name: "Settings", fn: func() { c.session(t.settings()) }})
	}
}

// ---- find

// find is the search in the output of a tab.
type find struct {
	text         string
	regex, exact bool
	last         string
	n            int
	at           int
	bad          bool
	re           *regexp.Regexp
	lines        []int // of the matches, counted from the first line ever
	seq, cols    int   // what was searched
	next         time.Time
	k            *keep
}

func (t *tab) openFind() {
	if t.find == nil {
		t.find = &find{k: newKeep(), text: t.sought, regex: t.ui.findRegex, exact: t.ui.findExact, last: "\x00"}
	}
	if s := t.selection(); s != "" && !strings.Contains(s, "\n") && len(s) < 80 {
		t.find.text = s
	}
	if b := t.find.k.eds[&t.find.text]; b != nil {
		b.ed.SetCaret(0, 1<<30)
		t.ui.focus = b.ed
	}
	t.ui.wake()
}

func (t *tab) closeFind() {
	if t.find != nil {
		t.sought = t.find.text
	}
	t.find = nil
	t.selected = false
	t.ui.focusOn(t)
}

func (c canvas) finder(t *tab, w int) {
	s := t.find
	if s == nil {
		return
	}
	const h = 38
	bw := min(w-16, 444)
	x := w - bw - 14
	if bw < 200 {
		return
	}
	for i := range 4 {
		c.box(x-i, headHigh+9-i, bw+2*i, h+3*i, c.radius+i, ink{A: 30})
	}
	c.outline(x-1, headHigh+7, bw+2, h+2, min(c.radius, 9)+1, c.panel, c.edgeLine())
	c.reach = true
	s.k.begin()
	f := c.form(s.k, x, headHigh+8, bw)
	id := s.k.id
	at := x + bw - 30
	tool := func(name, icon, tip string, fn func()) {
		c.tool(id+name, at, headHigh+15, 24, icon, tip, false, fn)
		at -= 26
	}
	tool("x", "x", "Close the search   Escape", t.closeFind)
	tool("down", "down", "Later match   Shift+Enter", func() { t.step(1) })
	tool("up", "up", "Earlier match   Enter", func() { t.step(-1) })
	at += 26
	state := ""
	switch {
	case s.bad:
		state = "Not valid"
	case s.text == "":
	case s.n == 0:
		state = "No match"
	default:
		state = digits(s.at+1) + " of " + digits(s.n)
	}
	at -= 76
	if bw > 300 {
		fg := c.sub
		if s.bad {
			fg = c.warn
		}
		tw, _ := c.measure(state, 12, false, 0)
		c.small(at+(70-min(tw, 70))/2, headHigh+8, 74, h, fg, state)
	} else {
		at += 76
	}
	flag := func(name, tip string, on *bool) {
		at -= 32
		b := btn{name: name, tip: tip, pri: *on}
		c.push(id+name, b, at, headHigh+14, 29, 26, func() {
			*on = !*on
			s.last, c.findRegex, c.findExact = "\x00", s.regex, s.exact
		}, false)
	}
	flag(".*", "Regular expression", &s.regex)
	flag("Aa", "Match upper and lower case", &s.exact)
	b := f.bind(&s.text, false, opt{focus: true})
	before := s.text
	f.field(b.ed, x+7, headHigh+14, at-x-13, 26, opt{hint: "Find in the output", submit: func() { t.step(firstInt(c.mods == key.ModShift, 1, -1)) }})
	f.sync(b, &s.text)
	if c.gtx.Focused(b.ed) {
		for {
			e, ok := c.gtx.Event(key.Filter{Focus: b.ed, Name: key.NameEscape}, key.Filter{Focus: b.ed, Name: key.NameReturn, Required: key.ModShift})
			if !ok {
				break
			}
			if k, ok := e.(key.Event); ok && k.State == key.Press {
				if k.Name == key.NameEscape {
					c.later(t.closeFind)
				} else {
					c.later(func() { t.step(1) })
				}
			}
		}
	}
	if s.text != before || s.last == "\x00" {
		s.last = s.text
		c.later(func() { t.lookUp() })
	} else if s.text != "" && (s.seq != t.seq || s.cols != t.cols) {
		if c.gtx.Now.Before(s.next) {
			c.gtx.Execute(op.InvalidateCmd{At: s.next})
		} else {
			c.later(func() {
				if t.find == s && t.vt != nil {
					t.found()
					t.ui.wake()
				}
			})
		}
	}
}
