package desktop

import (
	"image"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op/clip"
)

// entry is a line of a menu.
type entry struct {
	name, note, keys, icon string
	kind                   byte // 'h' is a heading, 'l' a line, 't' can have a tick
	on, off, danger        bool
	color                  ink // a colored mark in front
	face, noteFace         font.Typeface
	run                    func()
}

func heading(s string) entry { return entry{name: s, kind: 'h'} }

var ruleLine = entry{kind: 'l'}

// popover is the menu that is open, or another small window that belongs to
// a control and goes away with a click beside it.
type popover struct {
	place  image.Rectangle
	items  []entry
	at     image.Rectangle // of the control, in the window
	least  int
	cursor int
	list   scroll
	typed  string
	when   time.Time
	w, h   int
	draw   func(canvas) // instead of items
	closed func()
	back   event.Tag
	first  bool
	bg     bool
}

func (u *UI) openMenu(items ...entry) *popover { return u.openMenuAt(u.anchor, items...) }

// openMenuAt opens a menu below a control, or at a point. Lines that separate
// nothing are left out.
func (u *UI) openMenuAt(at image.Rectangle, items ...entry) *popover {
	var list []entry
	for i, v := range items {
		if v.kind == 'l' && (len(list) == 0 || i == len(items)-1 || list[len(list)-1].kind == 'l') {
			continue
		}
		if v.kind == 'l' && !hasMore(items[i+1:]) {
			continue
		}
		list = append(list, v)
	}
	p := &popover{items: list, at: at, cursor: -1, first: true}
	if at.Dx() > 0 {
		p.least = at.Dx()
	}
	for i, v := range list {
		if v.on && !v.off {
			p.cursor = i
			p.list.scrollTo(i)
			break
		}
	}
	u.openPopover(p)
	return p
}

func hasMore(items []entry) bool {
	for _, v := range items {
		if v.kind != 'l' {
			return true
		}
	}
	return false
}

func (u *UI) openPopover(p *popover) {
	u.closePopover()
	if p.back == nil && u.by != nil {
		p.back = u.by
	}
	u.pop, u.focus = p, p
	u.wake()
}

func (u *UI) closePopover() {
	p := u.pop
	if p == nil {
		return
	}
	u.pop = nil
	if by, ok := p.back.(*hit); p.back != nil && (!ok || u.shown(by)) {
		u.focus = p.back
	} else if d := u.top(); d != nil {
		u.focus = d
	} else {
		u.giveBack()
	}
	if p.closed != nil {
		p.closed()
	}
	u.wake()
}

func (p *popover) usable(i int) bool {
	return i >= 0 && i < len(p.items) && !p.items[i].off && p.items[i].kind != 'h' && p.items[i].kind != 'l'
}

func (p *popover) step(from, by int) {
	n := len(p.items)
	if from < 0 && by < 0 {
		from = n
	}
	for i := 1; i <= n; i++ {
		if j := ((from+by*i)%n + n) % n; p.usable(j) {
			p.cursor = j
			p.list.scrollTo(j)
			return
		}
	}
}

func (u *UI) choose1(p *popover, i int) {
	if p != u.pop || !p.usable(i) {
		return
	}
	fn := p.items[i].run
	u.anchor = p.at
	u.closePopover()
	if fn != nil {
		by, _ := p.back.(*hit)
		u.from(by, fn)
	}
}

// from does what somebody asked for with the keyboard. A menu or a window that
// opens then gives the keyboard back to that control.
func (u *UI) from(by *hit, fn func()) {
	u.by = by
	defer func() { u.by = nil }()
	fn()
}

// shown tells whether a control is still there.
func (u *UI) shown(b *hit) bool { return b != nil && u.frame-b.frame <= 1 }

func (c canvas) popoverKeys(p *popover) {
	for {
		e, ok := c.gtx.Event(key.FocusFilter{Target: p}, key.Filter{Focus: p, Optional: key.ModShift})
		if !ok {
			return
		}
		k, ok := e.(key.Event)
		if !ok || k.State != key.Press {
			continue
		}
		c.typing()
		switch k.Name {
		case key.NameEscape, key.NameTab:
			c.later(c.closePopover)
		case key.NameDownArrow:
			p.step(p.cursor, 1)
		case key.NameUpArrow:
			p.step(p.cursor, -1)
		case key.NameHome:
			p.step(-1, 1)
		case key.NameEnd:
			p.step(len(p.items), -1)
		case key.NameReturn, key.NameEnter:
			i := p.cursor
			c.later(func() { c.choose1(p, i) })
		default:
			s := strings.ToLower(string(k.Name))
			if k.Name == key.NameSpace {
				if p.typed == "" {
					i := p.cursor
					c.later(func() { c.choose1(p, i) })
					continue
				}
				s = " "
			}
			if len([]rune(s)) != 1 || len(p.items) == 0 {
				continue
			}
			if c.gtx.Now.Sub(p.when) > 800*time.Millisecond {
				p.typed = ""
			}
			p.typed, p.when = p.typed+s, c.gtx.Now
			from := p.cursor
			if len(p.typed) == 1 {
				from++
			}
			for i := range p.items {
				j := (max(from, 0) + i) % len(p.items)
				if p.usable(j) && strings.HasPrefix(strings.ToLower(p.items[j].name), p.typed) {
					p.cursor = j
					p.list.scrollTo(j)
					break
				}
			}
		}
	}
}

func (c canvas) popover() {
	p := c.pop
	if p == nil {
		return
	}
	c.popoverKeys(p)
	// A click anywhere else closes it.
	for {
		e, ok := c.gtx.Event(pointer.Filter{Target: &p.bg, Kinds: pointer.Press | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1000, Max: 1000}})
		if !ok {
			break
		}
		// What is in it tells of a press too.
		press := e.(pointer.Event)
		if at := image.Pt(c.dp(press.Position.X), c.dp(press.Position.Y)); press.Kind == pointer.Press && !at.In(p.place) {
			c.later(func() {
				if c.pop == p {
					c.closePopover()
				}
			})
		}
	}
	defer clip.Rect{Max: c.gtx.Constraints.Max}.Push(c.gtx.Ops).Pop()
	pointer.CursorDefault.Add(c.gtx.Ops)
	event.Op(c.gtx.Ops, &p.bg)
	event.Op(c.gtx.Ops, p) // without a place it would not get any keys
	ww, wh := c.width(), c.height()
	icons := false
	if p.draw == nil && p.w == 0 {
		names, notes := 0, 0
		p.list.heights = make([]int, len(p.items))
		for i, v := range p.items {
			p.list.heights[i] = firstInt(v.kind == 'l', 12, 28) // whole pixels at every scale, or it would scroll by one
			p.h += p.list.heights[i]
			if v.kind == 'l' {
				continue
			}
			w, _ := c.measureFont(v.name, 13, v.face, 0)
			n, _ := c.measureFont(v.note, 12, v.noteFace, 0)
			k, _ := c.measure(v.keys, 12, false, 0)
			if k > 0 {
				n += k + 14
			}
			names, notes = max(names, w), max(notes, n)
		}
		p.w = min(460, max(p.least, 150, names+notes+firstInt(notes > 0, 24, 0)+58))
		p.h += 10
	}
	for _, v := range p.items {
		icons = icons || v.icon != "" || v.kind == 't' || v.color.A != 0
	}
	x := min(max(8, p.at.Min.X), max(8, ww-p.w-8))
	y, h := p.at.Max.Y+4, p.h
	if p.at.Dx() == 0 { // at the mouse
		h = min(h, wh-16)
		y = min(max(8, p.at.Min.Y), wh-h-8)
	} else if below, above := wh-y-8, p.at.Min.Y-12; h > below && above > below {
		h = min(h, above)
		y = p.at.Min.Y - 4 - h
	} else {
		h = min(h, max(below, 80))
	}
	p.place = image.Rect(x, y, x+p.w, y+h)
	for i := range 6 {
		c.box(x-i*2, y+4-i, p.w+i*4, h+i*3, c.radius+i*2, ink{A: 22})
	}
	c.outline(x-1, y-1, p.w+2, h+2, min(c.radius, 9)+1, c.panel, c.edgeLine())
	c.box(x, y, p.w, h, min(c.radius, 9), c.panel)
	c.reach = true
	if p.draw != nil {
		c.area(x, y, p.w, h, p.draw)
		return
	}
	c.choices(&p.list, x+5, y+5, p.w-10, h-10, &p.cursor, func(c canvas, i int) {
		v, w := p.items[i], p.w-10
		switch v.kind {
		case 'l':
			c.box(4, 5, w-8, 1, 0, c.border)
			return
		case 'h':
			c.small(10, 3, w-20, 25, c.sub, v.name)
			return
		}
		c.reach = false
		if !v.off {
			c.hit("menu"+digits(i), 0, 0, w, 28, "", func() { c.choose1(p, i) })
		}
		fg, sub := c.fg, c.sub
		if v.danger {
			fg = c.bad
		}
		if v.off {
			fg = blend(c.panel, fg, .45)
			sub = blend(c.panel, sub, .5)
		} else if p.cursor == i {
			c.box(0, 0, w, 28, 5, c.active)
		}
		left := 10
		if icons {
			switch {
			case v.on:
				c.icon("check", left, 8, 13, fg)
			case v.color.A != 0:
				c.box(left+1, 8, 11, 11, 3, v.color)
			case v.icon != "":
				c.icon(v.icon, left, 7, 14, fg)
			}
			left += 24
		}
		right := w - 10
		if v.keys != "" {
			k, _ := c.measure(v.keys, 12, false, 0)
			c.small(right-k, 0, k+2, 28, sub, v.keys)
			right -= k + 14
		}
		if v.note != "" {
			n, _ := c.measureFont(v.note, 12, v.noteFace, 0)
			n = min(n, (right-left)*3/5)
			c.textFont(right-n, 0, n+2, 28, 12, sub, v.note, v.noteFace)
			right -= n + 10
		}
		c.textFont(left, 0, right-left, 28, 13, fg, v.name, v.face)
	})
}

func firstInt(ok bool, a, b int) int {
	if ok {
		return a
	}
	return b
}

// edgeLine is the border of something that lies over the rest.
func (p *palette) edgeLine() ink { return blend(p.panel, p.fg, .24) }
