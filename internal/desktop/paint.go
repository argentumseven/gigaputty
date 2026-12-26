package desktop

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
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

type canvas struct {
	*UI
	gtx layout.Context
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
func (c canvas) label(x, y, w, h, size int, fg ink, s string, weight font.Weight) {
	if s == "" || w < 1 {
		return
	}
	c.area(x, y, w, h, func(c canvas) {
		a := material.Label(c.theme, unit.Sp(size), s)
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

type hit struct {
	hover, pressed bool
	frame          int
}

func (c canvas) hit(id string, x, y, w, h int, tip string, fn func()) bool {
	if fn == nil || w <= 0 || h <= 0 {
		return false
	}
	a := c.buttons[id]
	if a == nil {
		a = &hit{}
		c.buttons[id] = a
	}
	if a.frame < c.frame-1 {
		a.pressed = false
		a.hover = false
	}
	a.frame = c.frame
	c.area(x, y, w, h, func(c canvas) {
		for {
			e, ok := c.gtx.Event(pointer.Filter{Target: a, Kinds: pointer.Enter | pointer.Leave | pointer.Press | pointer.Release | pointer.Cancel})
			if !ok {
				break
			}
			p := e.(pointer.Event)
			switch p.Kind {
			case pointer.Enter:
				a.hover = true
			case pointer.Leave:
				a.hover = false
			case pointer.Cancel:
				a.pressed = false
				a.hover = false
			case pointer.Press:
				a.pressed = p.Buttons.Contain(pointer.ButtonPrimary)
			case pointer.Release:
				if a.pressed && a.hover {
					c.later(fn)
				}
				a.pressed = false
			}
		}
		pointer.CursorPointer.Add(c.gtx.Ops)
		event.Op(c.gtx.Ops, a)
	})
	if a.hover && tip != "" {
		c.tip = tip
	}
	return a.hover
}

func (c canvas) pressed(id string) bool {
	b := c.buttons[id]
	return b != nil && b.frame == c.frame && b.hover && b.pressed && c.gtx.Enabled()
}

func (c canvas) button(id string, x, y, w, h int, icon, label, tip string, pri bool, fn func()) {
	fg := c.fg
	if pri {
		fg = c.onAccent
	}
	over := c.hit(id, x, y, w, h, tip, fn)
	if c.pressed(id) {
		y++
		h--
		face := c.buttonFace
		if pri {
			face = c.primary
		}
		c.gradient(x, y, w, h, c.radius, surface{face.bottom, face.top})
	} else {
		c.bevel(x, y, w, h, pri, over)
	}
	if fn == nil {
		fg = blend(c.panel, fg, .47)
		c.box(x, y, w, h, min(h/2, c.radius), ink{R: c.panel.R, G: c.panel.G, B: c.panel.B, A: 153})
	}
	off := 7
	if icon != "" {
		start := x + max(5, (w-20-textWidth(label))/2)
		if label == "" {
			start = x + (w-14)/2
		}
		c.icon(icon, start, y+(h-14)/2, 14, fg)
		off = start + 20 - x
	}
	if label != "" {
		c.area(x+off, y, w-off-7, h, func(c canvas) {
			l := material.Label(c.theme, 13, label)
			l.Font = font.Font{Typeface: c.uiFont, Weight: font.Medium}
			l.MaxLines = 1
			l.Color = fg
			if icon == "" {
				layout.Center.Layout(c.gtx, l.Layout)
			} else {
				middle(c.gtx, l.Layout)
			}
		})
	}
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

func (c canvas) input(e *widget.Editor, x, y, w, h int, hint, icon string, submit func()) {
	edge := c.border
	if c.gtx.Focused(e) {
		c.box(x-3, y-3, w+6, h+6, c.radius+3, c.accent)
		c.box(x-1, y-1, w+2, h+2, c.radius+1, c.base)
	}
	c.outline(x, y, w, h, 6, c.base, edge)
	off := 11
	if icon != "" {
		c.icon(icon, x+11, y+(h-17)/2, 17, c.muted)
		off = 36
	}
	c.area(x+off, y+3, w-off-8, h-6, func(c canvas) {
		for {
			ev, ok := e.Update(c.gtx)
			if !ok {
				break
			}
			c.activeNow()
			if _, ok := ev.(widget.SubmitEvent); ok {
				c.later(submit)
			}
		}
		ed := material.Editor(c.theme, e, hint)
		ed.TextSize = 13
		ed.Color = c.fg
		ed.HintColor = c.muted
		ed.SelectionColor = c.active
		ed.Font.Typeface = c.uiFont
		ed.Font.Weight = font.Medium
		if e == &c.quick {
			ed.Font.Typeface = "JetBrains Mono"
			ed.Font.Weight = font.Normal
		}
		if !e.SingleLine {
			ed.Font.Typeface = "JetBrains Mono"
			ed.Font.Weight = font.Normal
			ed.TextSize = 13
			ed.Layout(c.gtx)
		} else {
			middle(c.gtx, ed.Layout)
		}
	})
}

func (c canvas) list(l *widget.List, x, y, w, h, n int, row func(canvas, int) int) {
	c.area(x, y, w, h, func(c canvas) {
		l.Axis = layout.Vertical
		l.List.Layout(c.gtx, n, func(gtx layout.Context, i int) layout.Dimensions {
			inner := canvas{c.UI, gtx}
			inner.gtx.Constraints.Max.Y = gtx.Dp(2000)
			height := row(inner, i)
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, c.p(height))}
		})
		pos := l.Position
		if pos.Length > c.p(h)+1 {
			thumb := min(h, max(20, h*c.p(h)/pos.Length))
			y := int(math.Round(float64(pos.First) * float64(h) / float64(max(n, 1))))
			if pos.First+pos.Count >= n && pos.OffsetLast >= 0 {
				y = h - thumb
			}
			c.box(w-4, min(y, h-thumb), 3, thumb, 1, c.border)
		}
	})
}

func (c canvas) row(id string, x, y, w, h int, icon, label, note, hint string, fn func()) {
	if c.hit(id, x, y, w, h, hint, fn) {
		c.box(x, y, w, h, 5, c.hover)
	}
	off := 10
	if icon != "" {
		c.icon(icon, x+10, y+(h-18)/2, 18, c.sub)
		off = 37
	}
	if note == "" {
		c.text(x+off, y, w-off-12, h, c.fg, label)
	} else {
		c.strong(x+off, y+(h-37)/2, w-off-20, 20, c.fg, label)
		c.small(x+off, y+(h-37)/2+20, w-off-20, 17, c.muted, note)
	}
}

func digits(n int) string      { return strconv.Itoa(n) }
func buttonWidth(s string) int { return max(72, min(190, 28+utf8.RuneCountInString(s)*8)) }
func tag(d *dialog, id any) string {
	if f, ok := id.(*field); ok {
		return fmt.Sprintf("%p.%p", d, f)
	}
	return fmt.Sprintf("%p.%v", d, id)
}

func (u *UI) wants(e *widget.Editor) { u.focus = e; u.wake() }

// Center the baseline vertically while keeping the editor's full click area.
func middle(g layout.Context, fn layout.Widget) layout.Dimensions {
	return layout.Center.Layout(g, func(g layout.Context) layout.Dimensions { g.Constraints.Min.X = g.Constraints.Max.X; return fn(g) })
}

func textWidth(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case strings.ContainsRune("iltjr .,:;!|", r):
			n += 4
		case strings.ContainsRune("MWmw@…", r):
			n += 10
		default:
			n += 7
		}
	}
	return n
}
