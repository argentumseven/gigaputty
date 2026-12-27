package desktop

import (
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
)

// side is a list at the left of a dialog. What is chosen there decides what the
// rest of the dialog is about.
type side struct {
	title string
	n     int
	item  func(int) sideItem
	at    int // -1 for the last line
	pick  func(int)
	last  btn // stays in view below the list
	k     *keep
	shown bool
}

type sideItem struct {
	name, note string
	icon       string
	tone       func(canvas) ink
}

const sideWidth, sideRow, sideTitle, sideLast = 244, 48, 30, 49

// replaces puts a dialog where the one before it was, so that the list stays.
func (d *dialog) replaces(old *dialog) {
	if d != nil && d.side != nil {
		d.win, d.step = old.win, old.step
	}
}

// width is what a dialog of this width has for the list.
func (s *side) width(w int) int {
	if s == nil {
		return 0
	}
	return min(sideWidth, w/3)
}

// height has room for a few entries, more of them scroll.
func (s *side) height() int {
	if s == nil {
		return 0
	}
	return sideTitle + min(max(s.n, 3), 7)*sideRow + sideLast + 8
}

func (s *side) choose(u *UI, i int) {
	if i == s.at || i < 0 || i >= s.n {
		return
	}
	s.shown = false
	s.pick(i)
	u.wake()
}

// key moves through the list. It tells if the key was for that.
func (s *side) key(u *UI, name key.Name) bool {
	switch {
	case name == key.NameUpArrow && s.at < 0:
		s.choose(u, s.n-1)
	case name == key.NameUpArrow:
		s.choose(u, s.at-1)
	case name == key.NameDownArrow && s.at >= 0:
		s.choose(u, s.at+1)
	default:
		return false
	}
	return true
}

// sideKeys lets the arrows work from a field as long as it is empty.
func (f *form) sideKeys(s *side, field *string) {
	b := f.k.eds[field]
	if s == nil || b == nil || *field != "" {
		return
	}
	for {
		ev, ok := f.gtx.Event(key.Filter{Focus: event.Tag(b.ed), Name: key.NameUpArrow}, key.Filter{Focus: event.Tag(b.ed), Name: key.NameDownArrow})
		if !ok {
			return
		}
		if k, ok := ev.(key.Event); ok && k.State == key.Press {
			f.later(func() { s.key(f.UI, k.Name) })
		}
	}
}

func (s *side) draw(c canvas, x, y, w, h int) {
	if s.k == nil {
		s.k = newKeep()
	}
	bg := blend(c.panel, c.base, .35)
	c.gradient(x, y, w, h, 0, surface{bg, bg})
	c.box(x+w-1, y, 1, h, 0, c.border)
	c.small(x+18, y+6, w-24, 24, c.sub, s.title)
	room := h - sideTitle
	if s.last.name != "" {
		room -= sideLast
		at := y + h - sideLast
		c.box(x, at, w-1, 1, 0, c.border)
		on := s.at < 0
		if over := c.hit(s.k.id+".last", x+8, at+8, w-17, 33, s.last.tip, s.last.fn); over || on {
			c.box(x+8, at+8, w-17, 33, min(c.radius, 7), firstInk(on, c.active, c.hover))
		}
		c.icon(s.last.icon, x+18, at+16, 16, c.fg)
		c.label(x+43, at+8, w-60, 33, 13, c.fg, s.last.name, font.Medium)
	}
	list := s.k.scroll("side")
	if !s.shown && s.at >= 0 { // the chosen one is in view
		s.shown = true
		list.total = c.p(s.n * sideRow)
		start := s.at * sideRow
		list.off = max(float32(c.p(start+sideRow)-c.p(room)), min(list.off, float32(c.p(start))))
	}
	c.list(list, x, y+sideTitle, w-1, room, s.n, func(c canvas, i int) int {
		c.reach = true
		v := s.item(i)
		on := i == s.at
		tip := ""
		if tw, _ := c.measure(v.name, 13, false, 0); tw > w-61 {
			tip = v.name
		}
		if over := c.hit(s.k.id+".row"+digits(i), 8, 1, w-17, sideRow-3, tip, func() { s.choose(c.UI, i) }); over || on {
			c.box(8, 1, w-17, sideRow-3, min(c.radius, 7), firstInk(on, c.active, c.hover))
		}
		c.icon(v.icon, 18, 15, 16, v.tone(c))
		weight := font.Normal
		if on {
			weight = font.Medium
		}
		c.label(43, 6, w-61, 19, 13, c.fg, v.name, weight)
		c.small(43, 24, w-61, 17, c.sub, v.note)
		return sideRow
	})
}
