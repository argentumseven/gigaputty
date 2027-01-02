package desktop

import (
	"image"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

type ink = color.NRGBA

func rgb(n uint32) ink { return ink{R: byte(n >> 16), G: byte(n >> 8), B: byte(n), A: 255} }
func hex(s string, fallback ink) ink {
	s = strings.TrimPrefix(s, "#")
	if len(s) == 6 {
		if n, e := strconv.ParseUint(s, 16, 32); e == nil {
			return rgb(uint32(n))
		}
	}
	return fallback
}

// word is a text on the window, for tests.
type word struct {
	at         image.Rectangle
	s          string
	room, need int // in width, need is 0 when it has several lines
	ink        ink
}

type canvas struct {
	*UI
	gtx    layout.Context
	ox, oy int             // where it is in the window
	seen   image.Rectangle // the part of the window that shows it
	reach  bool            // its buttons can have the keyboard
}

func (c canvas) p(n int) int { return c.gtx.Dp(unit.Dp(n)) }
func (c canvas) width() int  { return int(c.gtx.Metric.PxToDp(c.gtx.Constraints.Max.X)) }
func (c canvas) height() int { return int(c.gtx.Metric.PxToDp(c.gtx.Constraints.Max.Y)) }
func (c canvas) area(x, y, w, h int, fn func(canvas)) {
	if w <= 0 || h <= 0 {
		return
	}
	r := image.Rect(c.p(x), c.p(y), c.p(x+w), c.p(y+h))
	c.gtx.Constraints = layout.Exact(r.Size())
	c.ox, c.oy = c.ox+x, c.oy+y
	c.seen = c.seen.Intersect(image.Rect(c.ox, c.oy, c.ox+w, c.oy+h))
	defer op.Offset(r.Min).Push(c.gtx.Ops).Pop()
	defer clip.Rect{Max: r.Size()}.Push(c.gtx.Ops).Pop()
	fn(c)
}

func (c canvas) box(x, y, w, h, r int, col ink) {
	if w <= 0 || h <= 0 || col.A == 0 {
		return
	}
	rect := image.Rect(c.p(x), c.p(y), c.p(x+w), c.p(y+h))
	paint.FillShape(c.gtx.Ops, col, clip.UniformRRect(rect, c.p(r)).Op(c.gtx.Ops))
}

func (c canvas) outline(x, y, w, h, r int, bg, edge ink) {
	c.box(x, y, w, h, r, edge)
	c.box(x+1, y+1, w-2, h-2, max(0, r-1), bg)
}

func (c canvas) dot(x, y, r int, col ink) { c.box(x-r, y-r, r*2, r*2, r, col) }

// shows tells a test which text is where, as far as it can be seen, and
// whether it fits.
func (c canvas) shows(x, y, w, h, size int, face font.Typeface, s string, col ink) {
	if c.reader == nil {
		return
	}
	need := 0
	if size > 0 {
		need, _ = c.measureFont(s, size, face, 0)
	}
	if at := image.Rect(c.ox+x, c.oy+y, c.ox+x+w, c.oy+y+h).Intersect(c.seen); !at.Empty() {
		c.reader(word{at: at, s: s, room: w, need: need, ink: col})
	}
}

func (c canvas) label(x, y, w, h, size int, fg ink, s string, weight font.Weight) {
	if s == "" || w < 1 {
		return
	}
	c.shows(x, y, w, h, size, "", s, fg)
	if s == c.tipText && c.tipSeen == c.frame { // no need to say what can be read
		if at := image.Rect(c.ox+x, c.oy+y, c.ox+x+w, c.oy+y+h); at.In(c.tipPlace) && at.In(c.seen) {
			if need, _ := c.measure(s, size, false, 0); need+4 <= w {
				c.tipText = ""
			}
		}
	}
	c.area(x, y, w, h, func(c canvas) {
		a := material.Label(c.theme, unit.Sp(size), drawable(s))
		a.Font.Typeface = c.uiFont
		a.Font.Weight = weight
		if weight == font.Normal {
			a.Font.Weight = font.Medium
		} else if weight == font.Medium {
			a.Font.Weight = font.SemiBold
		}
		a.Color = fg
		a.MaxLines = 1
		middle(c.gtx, a.Layout)
	})
}

func (c canvas) text(x, y, w, h int, fg ink, s string)   { c.label(x, y, w, h, 13, fg, s, font.Normal) }
func (c canvas) small(x, y, w, h int, fg ink, s string)  { c.label(x, y, w, h, 12, fg, s, font.Normal) }
func (c canvas) strong(x, y, w, h int, fg ink, s string) { c.label(x, y, w, h, 13, fg, s, font.Medium) }
func (c canvas) heading(x, y, w, h int, fg ink, s string) {
	c.label(x, y, w, h, 11, fg, strings.ToUpper(s), font.Bold)
}

func (c canvas) tool(id string, x, y, sz int, name, tip string, on bool, fn func()) {
	fg := c.fg
	over := c.hit(id, x, y, sz, sz, tip, fn)
	if on || c.pressed(id) {
		fg = c.accent
		c.box(x, y, sz, sz, 7, c.active)
	} else if over {
		fg = c.fg
		c.box(x, y, sz, sz, 7, c.hover)
	}
	if fn == nil {
		fg = c.muted
	}
	c.icon(name, x+(sz-16)/2, y+(sz-16)/2, 16, fg)
}

func blend(a, b ink, f float64) ink {
	mix := func(a, b byte) byte { return byte(float64(a)*(1-f) + float64(b)*f) }
	return ink{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 255}
}

func digits(n int) string { return strconv.Itoa(n) }

// Center the baseline vertically while keeping the editor's full click area.
func middle(g layout.Context, fn layout.Widget) layout.Dimensions {
	return layout.Center.Layout(g, func(g layout.Context) layout.Dimensions { g.Constraints.Min.X = g.Constraints.Max.X; return fn(g) })
}
