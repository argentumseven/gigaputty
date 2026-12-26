package desktop

import (
	"image"
	"math"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/op"
	"gioui.org/op/clip"
)

// Positions are relative to the workspace in dp. A child picker leaves its
// parent's geometry, selection and scroll position intact.
type dialogWindow struct {
	navFrom, navTarget int
	navStart           time.Time
	bounds             image.Rectangle
	displayed, from    image.Rectangle
	zoomStart          time.Time
	placed             bool
	size               image.Point
	maximized          bool
	moving, sizing     bool
	pointer            pointer.ID
	grip, lastPress    image.Point
	pressed, opened    time.Time
}

func (w *dialogWindow) toggleMaximize(now time.Time) {
	w.maximized = !w.maximized
	w.from, w.zoomStart = w.displayed, now
	w.pressed = time.Time{}
}

func (c canvas) progress(start time.Time, duration time.Duration) float64 {
	if c.reduceMotion || start.IsZero() {
		return 1
	}
	t := max(0, float64(c.gtx.Now.Sub(start))/float64(duration))
	if t >= 1 {
		return 1
	}
	c.gtx.Execute(op.InvalidateCmd{})
	return 1 - (1-t)*(1-t)*(1-t)
}

// Move the page highlight from its current position, including when a
// second page is selected while the first transition is still in flight.
func (c canvas) pageOffset(d *dialog) int {
	win := &d.win
	target := d.page * 32
	t := c.progress(win.navStart, 125*time.Millisecond)
	current := win.navFrom + int(math.Round(float64(win.navTarget-win.navFrom)*t))
	if win.navTarget != target {
		if c.reduceMotion || win.bounds.Empty() {
			current = target
		}
		win.navFrom, win.navTarget, win.navStart = current, target, c.gtx.Now
		c.gtx.Execute(op.InvalidateCmd{})
	}
	return current
}

func (c canvas) overlays() {
	d := c.top()
	if d == nil {
		// Remove all dialog fields immediately on dismissal, especially
		// password fields. Only the dimming layer needs to fade away.
		if c.dim != 0 {
			if c.fade.IsZero() {
				c.fade = c.gtx.Now
			}
			a := uint8(float64(c.dim) * (1 - c.progress(c.fade, 95*time.Millisecond)))
			if a == 0 {
				c.dim = 0
			}
			c.box(0, 0, c.width(), c.height(), 0, ink{A: a})
		}
		return
	}
	c.fade = time.Time{}
	if d.win.opened.IsZero() {
		d.win.opened = c.gtx.Now
	}
	progress := c.progress(d.win.opened, 145*time.Millisecond)
	c.dim = uint8(62 + 52*progress)
	c.box(0, 0, c.width(), c.height(), 0, ink{A: c.dim})
	if n := len(c.modal); n > 1 {
		parent := c.modal[n-2]
		parent.win.moving, parent.win.sizing = false, false
		back := c
		back.gtx = back.gtx.Disabled()
		back.dialog(parent)
		c.box(0, 0, c.width(), c.height(), 0, ink{A: uint8(40 + 56*progress)})
	}
	// Give the top window a separate input area, including its backdrop.
	defer clip.Rect{Max: c.gtx.Constraints.Max}.Push(c.gtx.Ops).Pop()
	pointer.CursorDefault.Add(c.gtx.Ops)
	c.dialog(d)
}

// Keep the original coordinate system when installing handles. Drag events
// then have stable positions even while their hit area moves under the mouse.
func (c canvas) handle(tag *bool, r image.Rectangle, cursor pointer.Cursor) {
	defer clip.Rect(image.Rect(c.p(r.Min.X), c.p(r.Min.Y), c.p(r.Max.X), c.p(r.Max.Y))).Push(c.gtx.Ops).Pop()
	cursor.Add(c.gtx.Ops)
	event.Op(c.gtx.Ops, tag)
}

func (c canvas) drag(w *dialogWindow, resize, expandable bool) {
	active := &w.moving
	if resize {
		active = &w.sizing
	}
	g := c.gtx
	for {
		ev, ok := g.Event(pointer.Filter{Target: active, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		e := ev.(pointer.Event)
		dp := func(v float32) int {
			scale := g.Metric.PxPerDp
			if scale == 0 {
				scale = 1
			}
			return int(math.Round(float64(v / scale)))
		}
		pos := image.Pt(dp(e.Position.X), dp(e.Position.Y))
		switch e.Kind {
		case pointer.Press:
			if w.moving || w.sizing || e.Source == pointer.Mouse && !e.Buttons.Contain(pointer.ButtonPrimary) {
				continue
			}
			if !resize && expandable {
				distance := pos.Sub(w.lastPress)
				if !w.pressed.IsZero() && g.Now.Sub(w.pressed) < 350*time.Millisecond && distance.X*distance.X+distance.Y*distance.Y <= 16 {
					w.toggleMaximize(g.Now)
					continue
				}
				w.pressed, w.lastPress = g.Now, pos
			}
			if w.maximized {
				continue
			}
			if !w.zoomStart.IsZero() {
				// Start a new gesture exactly where the transition is now.
				w.bounds, w.size, w.placed = w.displayed, w.displayed.Size(), true
				w.zoomStart = time.Time{}
			}
			*active = true
			w.pointer = e.PointerID
			w.grip = pos.Sub(w.bounds.Min)
			if resize {
				w.grip = pos.Sub(w.bounds.Max)
			}
			g.Execute(pointer.GrabCmd{Tag: active, ID: e.PointerID})
		case pointer.Drag, pointer.Release:
			if *active && e.PointerID == w.pointer {
				if resize {
					end := pos.Sub(w.grip)
					end.X = min(end.X, c.width()-10)
					end.Y = min(end.Y, c.height()-10)
					w.size = end.Sub(w.bounds.Min)
				} else {
					w.bounds = w.bounds.Add(pos.Sub(w.grip).Sub(w.bounds.Min))
				}
				w.placed = true
				if e.Kind == pointer.Release {
					*active = false
				}
			}
		case pointer.Cancel:
			*active = false
		}
	}
}

func (c canvas) windowFrame(d *dialog, width, height int) (x, y, w, h int) {
	win := &d.win
	editor := len(d.pages) > 0
	expandable := editor || d.wide
	top := c.top() == d
	if top {
		c.drag(win, false, expandable)
		if expandable {
			c.drag(win, true, true)
		}
	}
	w, h = width, height
	ww, wh := c.width(), c.height()
	x, y = (ww-w)/2, (wh-h)/2
	if d.quick || d.compact {
		y = min(77, wh/10)
	}
	if win.placed {
		x, y = win.bounds.Min.X, win.bounds.Min.Y
	}
	if win.maximized {
		x, y, w, h = 10, 10, ww-20, wh-20
	} else {
		if win.size != (image.Point{}) {
			minW, minH := 460, 300
			if editor {
				minW, minH = 680, 450
			}
			w = min(max(win.size.X, minW), ww-20)
			h = min(max(win.size.Y, minH), wh-20)
		}
		if !win.placed && !win.moving && top {
			y += int(math.Round(12 * (1 - c.progress(win.opened, 145*time.Millisecond))))
		}
	}
	x = min(max(x, 10), ww-w-10)
	y = min(max(y, 10), wh-h-10)
	if !win.maximized {
		win.bounds = image.Rect(x, y, x+w, y+h)
	}
	if !win.zoomStart.IsZero() {
		t := c.progress(win.zoomStart, 155*time.Millisecond)
		if t == 1 {
			win.zoomStart = time.Time{}
		} else {
			step := func(a, b int) int { return a + int(math.Round(float64(b-a)*t)) }
			x, y = step(win.from.Min.X, x), step(win.from.Min.Y, y)
			w, h = step(win.from.Dx(), w), step(win.from.Dy(), h)
		}
	}
	win.displayed = image.Rect(x, y, x+w, y+h)
	c.plate(x, y, w, h, c.side, false)
	grab := pointer.CursorGrab
	if win.moving {
		grab = pointer.CursorGrabbing
	}
	if win.maximized {
		grab = pointer.CursorDefault
	}
	if d.quick || d.compact {
		if d.quick {
			c.box(x+w/2-16, y+7, 32, 3, 2, c.border)
			c.handle(&win.moving, image.Rect(x, y, x+w, y+17), grab)
		} else {
			c.handle(&win.moving, image.Rect(x, y, x+38, y+45), grab)
		}
		return
	}
	// Keep window controls outside the draggable area.
	defer clip.UniformRRect(image.Rect(c.p(x), c.p(y), c.p(x+w), c.p(y+h)), c.p(c.radius)).Push(c.gtx.Ops).Pop()
	bar := c.bar
	if top {
		bar = c.focused
	}
	c.gradient(x, y, w, 44, 0, bar)
	c.box(x, y+43, w, 1, 0, c.edge)
	edge := x + w - 41
	if !d.busy {
		c.tool(tag(d, "x"), edge, y+6, 31, "close", "Close · Esc", false, c.cancel)
	}
	if expandable {
		edge -= 35
		c.tool(tag(d, "zoom"), edge, y+6, 31, firstIf(win.maximized, "copy", "fill"), firstIf(win.maximized, "Restore", "Maximize"), false, func() { win.toggleMaximize(c.gtx.Now) })
		if !win.maximized {
			for i := range 3 {
				for j := range 3 - i {
					c.dot(x+w-6-4*i, y+h-6-4*j, 1, c.sub)
				}
			}
			c.handle(&win.sizing, image.Rect(x+w-17, y+h-17, x+w, y+h), pointer.CursorNorthWestSouthEastResize)
		}
	}
	color := c.fg
	if top {
		color = c.title
	}
	c.label(x+18, y, edge-x-26, 43, 16, color, d.title, font.SemiBold)
	c.handle(&win.moving, image.Rect(x, y, edge, y+43), grab)
	return
}
