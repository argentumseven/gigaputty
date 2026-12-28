package desktop

import (
	"image"
	"math"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"
	"gioui.org/op/clip"
)

// hit is a part of the window that reacts to the mouse. In dialogs and panes
// it can have the keyboard as well.
type hit struct {
	hover, pressed, focus, drag bool
	frame                       int
	place                       image.Rectangle
	from                        image.Point // of a press, in the window
	pid                         pointer.ID
	clicked                     time.Time
}

// touch says what a part of the window does.
type touch struct {
	click, double, menu, middle func()
	// drag is called while the mouse moves with the button down, drop when it
	// is let go. Escape or a lost pointer cancel, then ok is false.
	drag func()
	drop func(ok bool)
	// cursor replaces the pointing hand.
	cursor pointer.Cursor
	plain  bool // the usual arrow
	quiet  bool // no reaction to the mouse above it
}

const doubleClick = 400 * time.Millisecond

func (c canvas) dp(v float32) int {
	scale := c.gtx.Metric.PxPerDp
	if scale == 0 {
		scale = 1
	}
	return int(math.Round(float64(v / scale)))
}

func (c canvas) hit(id string, x, y, w, h int, tip string, fn func()) bool {
	if fn == nil {
		return false
	}
	return c.touch(id, x, y, w, h, tip, touch{click: fn})
}

func (c canvas) touch(id string, x, y, w, h int, tip string, t touch) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	a := c.buttons[id]
	if a == nil {
		a = &hit{}
		c.buttons[id] = a
	}
	if a.frame < c.frame-1 {
		*a = hit{}
	}
	a.frame = c.frame
	if !c.gtx.Enabled() { // below a dialog nobody tells when the mouse leaves
		a.hover, a.pressed = false, false
	}
	place := image.Rect(c.ox+x, c.oy+y, c.ox+x+w, c.oy+y+h)
	a.place = place
	run := func(fn func()) {
		c.later(func() {
			c.anchor = place
			fn()
		})
	}
	c.area(x, y, w, h, func(c canvas) {
		for {
			e, ok := c.gtx.Event(pointer.Filter{Target: a, Kinds: pointer.Enter | pointer.Leave | pointer.Press | pointer.Release | pointer.Drag | pointer.Cancel})
			if !ok {
				break
			}
			p := e.(pointer.Event)
			at := c.mouse
			if p.Kind != pointer.Cancel { // which has no position
				at = image.Pt(c.ox+c.dp(p.Position.X), c.oy+c.dp(p.Position.Y))
			}
			if c.pointed(p) {
				c.activeNow()
			}
			c.mouse = at
			switch p.Kind {
			case pointer.Enter:
				a.hover = true
			case pointer.Leave:
				a.hover = false
			case pointer.Cancel:
				if a.drag && t.drop != nil {
					c.later(func() { t.drop(false) })
				}
				a.pressed, a.hover, a.drag = false, false, false
			case pointer.Press:
				c.activeNow()
				c.tipSince = time.Time{}
				if p.Buttons.Contain(pointer.ButtonSecondary) {
					if t.menu != nil {
						c.mods = p.Modifiers
						c.later(func() { c.anchor = image.Rectangle{Min: at, Max: at}; t.menu() })
					}
					continue
				}
				if p.Buttons.Contain(pointer.ButtonTertiary) {
					if t.middle != nil {
						run(t.middle)
					}
					continue
				}
				a.hover = true
				a.pressed = p.Buttons.Contain(pointer.ButtonPrimary) || p.Source == pointer.Touch
				a.from, a.pid = at, p.PointerID
			case pointer.Drag:
				if !a.pressed || t.drag == nil || p.PointerID != a.pid {
					continue
				}
				if d := at.Sub(a.from); !a.drag && d.X*d.X+d.Y*d.Y > 25 {
					a.drag = true
					c.gtx.Execute(pointer.GrabCmd{Tag: a, ID: p.PointerID})
				}
				if a.drag {
					c.later(t.drag)
				}
			case pointer.Release:
				switch {
				case a.drag:
					if t.drop != nil {
						c.later(func() { t.drop(true) })
					}
				case a.pressed && at.In(place):
					c.activeNow()
					c.mods = p.Modifiers
					if t.double != nil && c.gtx.Now.Sub(a.clicked) < doubleClick {
						a.clicked = time.Time{}
						run(t.double)
						break
					}
					a.clicked = c.gtx.Now
					if t.click != nil {
						run(t.click)
					}
				}
				a.pressed, a.drag = false, false
			}
		}
		if c.reach && (t.click != nil || t.double != nil) {
			for {
				e, ok := c.gtx.Event(key.FocusFilter{Target: a}, key.Filter{Focus: a, Name: key.NameReturn}, key.Filter{Focus: a, Name: key.NameEnter}, key.Filter{Focus: a, Name: key.NameSpace})
				if !ok {
					break
				}
				switch e := e.(type) {
				case key.FocusEvent:
					a.focus = e.Focus
				case key.Event:
					if e.State != key.Press {
						continue
					}
					c.typing()
					fn := t.click
					if fn == nil {
						fn = t.double
					}
					run(func() { c.UI.from(a, fn) })
				}
			}
		}
		if !t.plain {
			if t.cursor == pointer.CursorDefault {
				t.cursor = pointer.CursorPointer
			}
			t.cursor.Add(c.gtx.Ops)
		}
		event.Op(c.gtx.Ops, a)
	})
	if a.focus && c.gtx.Focused(a) {
		c.ringAt(x, y, w, h)
	}
	hover := a.hover && c.gtx.Enabled() // not below a dialog
	if hover && tip != "" && !a.drag {
		if c.tipID != id {
			c.tipID, c.tipSince = id, c.gtx.Now
		}
		c.tipSeen, c.tipText, c.tipPlace = c.frame, tip, place
	}
	return hover && !t.quiet
}

// ringAt shows what has the keyboard.
func (c canvas) ringAt(x, y, w, h int) {
	r := min(c.radius, h/2, 7)
	outer := clip.UniformRRect(image.Rect(c.p(x-2), c.p(y-2), c.p(x+w+2), c.p(y+h+2)), c.p(r+2))
	c.stroke(outer.Path(c.gtx.Ops), 2, c.accent)
}

func (c canvas) pressed(id string) bool {
	b := c.buttons[id]
	return b != nil && b.frame == c.frame && b.hover && b.pressed && !b.drag && c.gtx.Enabled()
}

// Tips appear once the mouse has rested on something for a moment.
func (c canvas) tooltip() {
	if c.tipSeen != c.frame || c.tipText == "" || c.carry != nil || c.pop != nil {
		if c.tipSeen < c.frame-1 {
			c.tipID = ""
		}
		return
	}
	if c.tipSince.IsZero() { // after a click
		return
	}
	if c.mouse == c.tipHold {
		c.tipSince = c.gtx.Now
		return
	}
	if at := c.tipSince.Add(550 * time.Millisecond); c.gtx.Now.Before(at) {
		c.gtx.Execute(op.InvalidateCmd{At: at})
		return
	}
	w, h := c.measure(c.tipText, 12, false, 360)
	w, h = w+18, h+10
	p := c.tipPlace
	x := min(max(8, p.Min.X), c.width()-w-8)
	y := p.Max.Y + 7
	if p.Dy() > 60 {
		x, y = min(max(8, c.mouse.X+12), c.width()-w-8), c.mouse.Y+18
	}
	if y+h > c.height()-8 {
		y = p.Min.Y - h - 7
	}
	c.box(x-1, y+1, w+2, h+3, 7, ink{A: 80})
	c.outline(x, y, w, h, 6, c.panel, c.border)
	c.para(x+9, y+5, w-18, 12, c.fg, c.tipText, false)
}

// scroll is the state of a part that scrolls.
type scroll struct {
	off     float32 // in pixels
	heights []int   // of the rows, 0 for those not seen yet
	total   int
	view    int
	reveal  int // row to bring into view, counted from 1
	mid     int // row to put into the upper half, counted from 1
	flick   gesture.Scroll
	bar     bool // the handle has the mouse
	over    bool
	grip    float32
	pid     pointer.ID
}

func (s *scroll) top()           { s.off = 0 }
func (s *scroll) scrollTo(i int) { s.reveal = i + 1 }
func (s *scroll) center(i int)   { s.mid = i + 1 }
func (s *scroll) atEnd() bool    { return s.total <= s.view || int(s.off)+s.view >= s.total-2 }
func (s *scroll) clamp() (m float32) {
	m = float32(max(0, s.total-s.view))
	s.off = min(max(s.off, 0), m)
	return m
}

// choices observes the pointer once for the whole menu. A previous row can
// receive Leave at exactly the same coordinates as the next row's Enter.
// Use real motion and wheel events so a keyboard scroll cannot steal focus.
func (c canvas) choices(s *scroll, x, y, w, h int, cursor *int, row func(canvas, int)) {
	c.drawList(s, x, y, w, h, len(s.heights), cursor, func(c canvas, i int) int {
		row(c, i)
		return s.heights[i]
	})
}

func (c canvas) hoverChoice(s *scroll, cursor *int, off int) {
	for {
		e, ok := c.gtx.Event(pointer.Filter{Target: cursor, Kinds: pointer.Move | pointer.Scroll})
		if !ok {
			return
		}
		p := e.(pointer.Event)
		if p.Source != pointer.Mouse {
			continue
		}
		at := int(p.Position.Y) + off
		for i, height := range s.heights {
			at -= c.p(height)
			if at < 0 {
				*cursor = i
				break
			}
		}
	}
}

// list draws rows of any height that scroll. row draws one and returns its
// height. Rows out of view are not drawn.
func (c canvas) list(s *scroll, x, y, w, h, n int, row func(canvas, int) int) {
	c.drawList(s, x, y, w, h, n, nil, row)
}

func (c canvas) drawList(s *scroll, x, y, w, h, n int, cursor *int, row func(canvas, int) int) {
	if w <= 0 || h <= 0 {
		return
	}
	c.area(x, y, w, h, func(c canvas) {
		s.view = c.p(h)
		if len(s.heights) != n {
			s.heights = append(s.heights[:0:0], make([]int, n)...)
		}
		limit := s.clamp()
		r := pointer.ScrollRange{Min: -int(math.Ceil(float64(s.off))), Max: int(math.Ceil(float64(limit - s.off)))}
		if by := s.flick.Update(c.gtx.Metric, c.gtx.Source, c.gtx.Now, gesture.Vertical, pointer.ScrollRange{}, r); by != 0 {
			s.off += float32(by)
			c.activeNow()
		}
		if s.flick.State() == gesture.StateFlinging {
			c.gtx.Execute(op.InvalidateCmd{})
		}
		if c.scrollBar(s, w, h) {
			w -= 1
		}
		s.clamp()
		s.flick.Add(c.gtx.Ops)
		if s.reveal > 0 && s.reveal <= n {
			from := 0
			for _, v := range s.heights[:s.reveal-1] {
				from += c.p(first1(v, 24))
			}
			to := from + c.p(first1(s.heights[s.reveal-1], 24))
			if float32(from) < s.off {
				s.off = float32(from)
			} else if float32(to) > s.off+float32(s.view) {
				s.off = float32(to - s.view)
			}
		}
		if s.mid > 0 && s.mid <= n {
			from := 0
			for _, v := range s.heights[:s.mid-1] {
				from += c.p(first1(v, 24))
			}
			s.off = float32(max(0, from-s.view/3))
		}
		s.reveal, s.mid = 0, 0
		pos, seen := 0, 0
		off := int(math.Round(float64(s.off)))
		if cursor != nil {
			// Use the final scroll offset before painting even the first row.
			c.hoverChoice(s, cursor, off)
		}
		for i := range n {
			known := s.heights[i]
			if known > 0 && (pos+c.p(known) < off || pos > off+s.view) {
				pos += c.p(known)
				seen++
				continue
			}
			if known == 0 && pos > off+s.view {
				// Guess the height of what was never in view.
				pos += pos / max(1, seen) * (n - i)
				break
			}
			inner := c
			inner.gtx.Constraints.Max.Y = 1 << 20
			inner.gtx.Constraints.Min.Y = 0
			inner.oy += c.dp(float32(pos - off))
			move := op.Offset(image.Pt(0, pos-off)).Push(c.gtx.Ops)
			s.heights[i] = row(inner, i)
			move.Pop()
			pos += c.p(s.heights[i])
			seen++
		}
		if s.total != pos {
			s.total = pos
			if int(s.off) > max(0, pos-s.view) {
				c.gtx.Execute(op.InvalidateCmd{})
			}
		}
		if cursor != nil {
			// Observe the rows beneath the scrollbar. Pass clicks and all
			// scroll distance through to the controls that own them.
			pass := pointer.PassOp{}.Push(c.gtx.Ops)
			event.Op(c.gtx.Ops, cursor)
			pass.Pop()
		}
		c.drawScrollBar(s, w, h)
	})
}

func (s *scroll) thumb(h int) (at, size float32) {
	if s.total <= s.view || s.total == 0 {
		return 0, 0
	}
	size = max(28, float32(h)*float32(s.view)/float32(s.total))
	return s.off / float32(s.total-s.view) * (float32(h) - size), size
}

func (c canvas) scrollBar(s *scroll, w, h int) bool {
	at, size := s.thumb(h)
	if size == 0 {
		s.bar, s.over = false, false
		return false
	}
	for {
		e, ok := c.gtx.Event(pointer.Filter{Target: &s.bar, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		p := e.(pointer.Event)
		y := float32(c.dp(p.Position.Y))
		switch p.Kind {
		case pointer.Enter:
			s.over = true
		case pointer.Leave:
			s.over = false
		case pointer.Press:
			if p.Source == pointer.Mouse && !p.Buttons.Contain(pointer.ButtonPrimary) {
				continue
			}
			s.bar, s.pid, s.grip = true, p.PointerID, y-at
			if y < at || y > at+size { // beside the handle: go there
				s.grip = size / 2
			}
			c.gtx.Execute(pointer.GrabCmd{Tag: &s.bar, ID: p.PointerID})
		case pointer.Release, pointer.Cancel:
			s.bar = false
		}
		if s.bar && p.PointerID == s.pid && (p.Kind == pointer.Press || p.Kind == pointer.Drag) {
			s.off = (y - s.grip) / max(1, float32(h)-size) * float32(s.total-s.view)
			s.clamp()
		}
	}
	return true
}

func (c canvas) drawScrollBar(s *scroll, w, h int) {
	at, size := s.thumb(h)
	if size == 0 {
		return
	}
	area := clip.Rect(image.Rect(c.p(w-9), 0, c.p(w+1), c.p(h))).Push(c.gtx.Ops)
	pointer.CursorDefault.Add(c.gtx.Ops)
	event.Op(c.gtx.Ops, &s.bar)
	area.Pop()
	width, col := 4, blend(c.panel, c.fg, .22)
	if s.over || s.bar {
		width, col = 7, blend(c.panel, c.fg, .42)
	}
	c.box(w-width-1, int(at)+1, width, int(size)-2, width/2, col)
}
