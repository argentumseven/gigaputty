package desktop

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const monospace font.Typeface = "Own JetBrains Mono, JetBrains Mono"

type sizeOf struct {
	text  string
	face  font.Typeface
	size  int
	width int
	scale float32
	bold  bool
}

// drawable replaces what has no letter in any font, such as a tab in the message
// of a device.
func drawable(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return r < ' ' && r != '\n' || r == 0x7f }) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if r < ' ' && r != '\n' || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

func (c canvas) labelOf(s string, size int, fg ink, face font.Typeface, bold bool) material.LabelStyle {
	l := material.Label(c.theme, unit.Sp(size), drawable(s))
	l.Color = fg
	l.Font.Typeface, l.Font.Weight = c.uiFont, font.Medium
	if face != "" {
		l.Font.Typeface, l.Font.Weight = face, font.Normal
	}
	if bold {
		l.Font.Weight = font.SemiBold
	}
	return l
}

// measure returns the size of a text in dp. It breaks lines at the width, if
// there is one.
func (c canvas) measure(s string, size int, mono bool, width int) (w, h int) {
	face := font.Typeface("")
	if mono {
		face = monospace
	}
	return c.measureFont(s, size, face, width)
}

func (c canvas) measureFont(s string, size int, face font.Typeface, width int) (w, h int) {
	if s == "" {
		return 0, 0
	}
	if face == "" {
		face = c.uiFont
	}
	k := sizeOf{s, face, size, width, c.gtx.Metric.PxPerDp, false}
	if v, ok := c.sizes[k]; ok {
		return v.X, v.Y
	}
	if c.sizes == nil || len(c.sizes) > 6000 {
		c.UI.sizes = map[sizeOf]image.Point{}
	}
	g := c.gtx
	g.Constraints = layout.Constraints{Max: image.Pt(1<<20, 1<<20)}
	own := face
	if own == c.uiFont {
		own = ""
	}
	l := c.labelOf(s, size, c.fg, own, false)
	if width > 0 {
		g.Constraints.Max.X = c.p(width)
	} else {
		l.MaxLines = 1
	}
	m := op.Record(g.Ops)
	d := l.Layout(g)
	m.Stop()
	scale := max(c.gtx.Metric.PxPerDp, .1)
	v := image.Pt(int(math.Ceil(float64(float32(d.Size.X)/scale)))+1, int(math.Ceil(float64(float32(d.Size.Y)/scale))))
	c.UI.sizes[k] = v
	return v.X, v.Y
}

// para draws a text of any number of lines and returns its height.
func (c canvas) para(x, y, w, size int, fg ink, s string, mono bool) int {
	if s == "" || w <= 0 {
		return 0
	}
	_, h := c.measure(s, size, mono, w)
	c.shows(x, y, w, h, 0, "", s, fg)
	c.area(x, y, w, h+3, func(c canvas) {
		face := font.Typeface("")
		if mono {
			face = monospace
		}
		c.gtx.Constraints.Min = image.Point{}
		c.gtx.Constraints.Max.Y = 1 << 20
		c.labelOf(s, size, fg, face, false).Layout(c.gtx)
	})
	return h
}

func (c canvas) textFont(x, y, w, h, size int, fg ink, s string, face font.Typeface) {
	if s == "" || w <= 0 {
		return
	}
	c.shows(x, y, w, h, size, face, s, fg)
	c.area(x, y, w, h, func(c canvas) {
		l := c.labelOf(s, size, fg, face, false)
		l.MaxLines = 1
		middle(c.gtx, l.Layout)
	})
}

func (c canvas) mono(x, y, w, h int, fg ink, s string) { c.textFont(x, y, w, h, 12, fg, s, monospace) }

func (c canvas) stroke(path clip.PathSpec, width float32, col ink) {
	paint.FillShape(c.gtx.Ops, col, clip.Stroke{Path: path, Width: width * max(c.gtx.Metric.PxPerDp, 1)}.Op())
}

// keep remembers the state of the controls of a window or pane.
type keep struct {
	id      string
	eds     map[any]*bound
	scrolls map[string]*scroll
	sorted  map[string]sorting
	vals    map[string]string
	used    map[string]int
	bad     map[string]string // what is wrong with the fields that are shown
	auto    any               // the field that gets the keyboard first
	started bool
	lines   bool // there is a field of several lines, where Enter breaks the line
}

type bound struct {
	ed     *widget.Editor
	last   string
	auto   bool
	secret bool
}

type sorting struct {
	col  int
	down bool
}

var keeps int

func newKeep() *keep {
	keeps++
	return &keep{id: "k" + digits(keeps), eds: map[any]*bound{}, scrolls: map[string]*scroll{}, sorted: map[string]sorting{}, vals: map[string]string{}, used: map[string]int{}, bad: map[string]string{}}
}

// clear forgets what was typed, passwords above all.
func (k *keep) clear() {
	for p, b := range k.eds {
		if s, ok := p.(*string); ok && b.secret {
			*s = ""
		}
		b.ed.SetText("")
		b.last = ""
	}
}

func (k *keep) scroll(id string) *scroll {
	s := k.scrolls[id]
	if s == nil {
		s = &scroll{}
		k.scrolls[id] = s
	}
	return s
}

// problem tells which number cannot be read.
func (k *keep) problem() error {
	for _, v := range k.bad {
		return fmt.Errorf("%s", v)
	}
	return nil
}

// form lays out controls from top to bottom.
type form struct {
	canvas
	k         *keep
	x, y, w   int
	gap       int
	fresh     bool // nothing drawn yet
	room, pad int  // height of the window around it
}

func (c canvas) form(k *keep, x, y, w int) *form {
	return &form{canvas: c, k: k, x: x, y: y, w: w, gap: 14, fresh: true}
}

// begin starts a new frame of a window or pane.
func (k *keep) begin() { clear(k.used); clear(k.bad) }

func (f *form) id(name string) string {
	n := f.k.used[name]
	f.k.used[name] = n + 1
	return f.k.id + "." + name + "." + digits(n)
}

// next leaves room for something of this height and returns where it starts.
func (f *form) next(h int) int {
	if !f.fresh {
		f.y += f.gap
	}
	f.fresh = false
	y := f.y
	f.y += h
	return y
}

func (f *form) space(n int) { f.y += n }

// cell is a part of a row. fr shares what is left, w is the least width.
type cell struct {
	w  int
	fr float32
	fn func(*form)
}

func fix(w int, fn func(*form)) cell              { return cell{w: w, fn: fn} }
func flex(fr float32, w int, fn func(*form)) cell { return cell{w, fr, fn} }

// row puts cells next to each other, and into several lines where the window
// is too narrow for them.
func (f *form) row(cells ...cell) {
	const gap = 12
	for len(cells) > 0 {
		n, least := 0, -gap
		for n < len(cells) && (n == 0 || least+gap+cells[n].w <= f.w) {
			least += gap + cells[n].w
			n++
		}
		var fr float32
		for _, v := range cells[:n] {
			fr += v.fr
		}
		y := f.next(0)
		x, bottom, left := f.x, y, max(0, f.w-least)
		for i, v := range cells[:n] {
			w := min(v.w, f.w)
			if fr > 0 {
				w += int(float32(left) * v.fr / fr)
			}
			if i == n-1 && fr > 0 {
				w = f.x + f.w - x
			}
			sub := *f
			sub.x, sub.y, sub.w, sub.fresh, sub.gap = x, y, w, true, 8
			v.fn(&sub)
			bottom = max(bottom, sub.y)
			x += w + gap
		}
		f.y = bottom
		cells = cells[n:]
	}
}

// box draws a border around what fn draws.
func (f *form) box(fn func(*form)) { f.frameBox(f.border, fn) }

func (f *form) frameBox(edge ink, fn func(*form)) {
	y := f.next(0)
	sub := *f
	sub.x, sub.y, sub.w, sub.fresh, sub.gap = f.x+13, y+12, f.w-26, true, 10
	m := op.Record(f.gtx.Ops)
	fn(&sub)
	call := m.Stop()
	h := sub.y - y + 12
	f.outline(f.x, y, f.w, h, min(f.radius, 7), blend(f.panel, f.base, .5), edge)
	call.Add(f.gtx.Ops)
	f.y = y + h
}

// recorded is what fn draws, to be drawn after something that goes below it.
func (f *form) recorded(fn func()) (draw func()) {
	m := op.Record(f.gtx.Ops)
	fn()
	call := m.Stop()
	return func() { call.Add(f.gtx.Ops) }
}

func (f *form) head(title, note string) {
	if !f.fresh {
		y := f.next(1)
		f.canvas.box(f.x, y, f.w, 1, 0, f.border)
		f.y = y + 13 - f.gap
	}
	y := f.next(21)
	f.label(f.x, y, f.w, 21, 15, f.fg, title, font.Medium)
	if note != "" {
		f.y += 2 + f.para(f.x, f.y+2, f.w, 12, f.sub, note, false)
	}
}

func (f *form) says(col ink, s string) {
	if s == "" {
		return
	}
	y := f.next(0)
	f.y = y + f.para(f.x, y, f.w, 13, col, s, false)
}

func (f *form) note(s string)  { f.says(f.sub, s) }
func (f *form) warns(s string) { f.says(f.warn, s) }
func (f *form) fails(s string) { f.says(f.canvas.bad, s) }
func (f *form) plain(s string) { f.says(f.fg, s) }
func (f *form) code(s string)  { f.codeIn(f.fg, s) }
func (f *form) codeIn(col ink, s string) {
	if s == "" {
		return
	}
	y := f.next(0)
	f.y = y + f.para(f.x, y, f.w, 13, col, s, true)
}

// named draws the name above a control.
func (f *form) named(label string, h int) (y int) {
	if label == "" {
		return f.next(h)
	}
	y = f.next(h + 22)
	f.small(f.x, y-1, f.w, 18, f.sub, label)
	return y + 22
}

// opt changes a text field.
type opt struct {
	hint, icon          string
	mono, secret, focus bool
	submit              func()
	done                func(string) // left with another value
	height              int
	read                bool
	wait                bool // does not get the keyboard by itself
	width               int
}

func (f *form) bind(p *string, multi bool, o opt) *bound {
	b := f.k.eds[p]
	if b == nil {
		b = &bound{ed: newEditor(*p, multi), last: *p, secret: o.secret}
		if multi || !o.focus && f.k.auto != nil {
			b.ed.SetCaret(0, 0) // so that the start of a long text is in view
		}
		if o.secret {
			b.ed.InputHint = key.HintPassword
		}
		f.k.eds[p] = b
		if o.focus {
			f.UI.focus = b.ed
		}
		if (f.k.auto == nil || o.focus) && !o.read && !o.wait {
			f.k.auto = b.ed
			if !multi && !o.secret && *p != "" {
				// Typing replaces what is proposed, and continues the start of a path.
				b.ed.SetCaret(b.ed.Len(), firstInt(strings.HasSuffix(*p, "/"), b.ed.Len(), 0))
			}
		}
	}
	b.ed.ReadOnly, b.ed.Mask = o.read, 0
	if o.secret {
		b.ed.Mask = '•'
	}
	if *p != b.last {
		b.ed.SetText(*p)
		b.last = *p
	}
	return b
}

func (f *form) sync(b *bound, p *string) {
	if t := b.ed.Text(); t != b.last {
		b.last, *p = t, t
		f.gtx.Execute(op.InvalidateCmd{}) // for what was drawn before it
	}
}

func (f *form) text(label string, p *string, more ...opt) {
	var o opt
	if len(more) > 0 {
		o = more[0]
	}
	b := f.bind(p, false, o)
	y := f.named(label, 31)
	w := f.w
	if o.width > 0 {
		w = min(w, o.width)
	}
	f.field(b.ed, f.x, y, w, 31, o)
	before := *p
	f.sync(b, p)
	if o.done != nil && f.k.blurred(b, f.gtx.Focused(b.ed), before) {
		v := *p
		f.later(func() { o.done(v) })
	}
}

func (k *keep) blurred(b *bound, focused bool, _ string) bool {
	was := b.auto
	b.auto = focused
	return was && !focused
}

func (f *form) area(label string, p *string, height int, more ...opt) {
	var o opt
	if len(more) > 0 {
		o = more[0]
	}
	o.mono = true
	b := f.bind(p, true, o)
	if d := f.top(); d != nil && d.k == f.k && !o.read {
		f.k.lines = true
		for {
			ev, ok := f.gtx.Event(key.Filter{Focus: b.ed, Name: key.NameReturn, Required: key.ModShortcut}, key.Filter{Focus: b.ed, Name: key.NameEnter, Required: key.ModShortcut})
			if !ok {
				break
			}
			if k, ok := ev.(key.Event); ok && k.State == key.Press {
				f.later(func() { f.submit(d) })
			}
		}
	}
	y := f.named(label, height)
	f.field(b.ed, f.x, y, f.w, height, o)
	f.sync(b, p)
}

// view shows a text that can be read and copied, not changed.
func (f *form) view(label, s string, height int) {
	id := "view:" + label
	p := f.k.vals[id]
	if p != s {
		f.k.vals[id] = s
	}
	ptr := f.k.ptr(id)
	*ptr = s
	f.area(label, ptr, height, opt{read: true})
}

type viewKey struct{ id string }

// ptr is a place for a text that belongs to no field of its own.
func (k *keep) ptr(id string) *string {
	b := k.eds[viewKey{id}]
	if b == nil {
		b = &bound{ed: newEditor("", false)}
		k.eds[viewKey{id}] = b
	}
	return &b.last
}

// port is a field for the number of a port. Empty means zero, for which the
// hint says what is used then.
func (f *form) port(label string, p *int, o opt) {
	id := f.id("port:" + label)
	ptr := f.k.ptr(id)
	show := func() string { return "=" + firstIf(*p == 0, "", digits(*p)) }
	if f.k.vals[id] != show() { // it was changed elsewhere
		f.k.vals[id] = show()
		*ptr = show()[1:]
	}
	f.text(label, ptr, o)
	text := strings.TrimSpace(*ptr)
	n, err := strconv.Atoi(first(text, "0"))
	if err != nil || text != "" && n < 1 || n > 65535 {
		f.k.bad[id] = label + ": use a number from 1 to 65535"
		w := firstInt(o.width > 0, min(f.w, o.width), f.w)
		for _, e := range [][4]int{{0, 0, w, 1}, {0, 30, w, 1}, {0, 0, 1, 31}, {w - 1, 0, 1, 31}} {
			f.canvas.box(f.x+e[0], f.y-31+e[1], e[2], e[3], 0, f.bad)
		}
		return
	}
	*p = n
	f.k.vals[id] = show()
}

// field draws an editor with its frame, and a menu for the right button.
func (c canvas) field(e *widget.Editor, x, y, w, h int, o opt) {
	edge := c.border
	r := min(c.radius, 7)
	if c.gtx.Focused(e) {
		c.box(x-2, y-2, w+4, h+4, r+2, c.accent)
		edge = c.accent
	}
	c.outline(x, y, w, h, r, c.base, edge)
	off := 10
	if o.icon != "" {
		c.icon(o.icon, x+10, y+(h-14)/2, 14, c.sub)
		off = 32
	}
	if c.reader != nil && e.Mask == 0 {
		c.shows(x+off, y+1, w-off-6, h-2, 0, "", first(e.Text(), o.hint), c.fg)
	}
	c.area(x+off, y+1, w-off-6, h-2, func(c canvas) {
		for e.Mask != 0 { // the editor would copy what is behind the dots
			if _, ok := c.gtx.Event(key.Filter{Focus: e, Required: key.ModShortcut, Optional: key.ModShift, Name: "C"}, key.Filter{Focus: e, Required: key.ModShortcut, Optional: key.ModShift, Name: "X"}); !ok {
				break
			}
		}
		for {
			ev, ok := e.Update(c.gtx)
			if !ok {
				break
			}
			c.typing()
			if _, ok := ev.(widget.SubmitEvent); ok {
				if o.submit != nil {
					c.later(o.submit)
				} else if d := c.top(); d != nil && c.pop == nil {
					c.later(func() { c.submit(d) })
				}
			}
		}
		ed := material.Editor(c.theme, e, o.hint)
		ed.TextSize = 13
		ed.Color, ed.HintColor = c.fg, blend(c.base, c.sub, .75)
		ed.SelectionColor = c.active
		ed.Font.Typeface, ed.Font.Weight = c.uiFont, font.Medium
		if o.mono {
			ed.Font.Typeface, ed.Font.Weight = monospace, font.Normal
		}
		if e.SingleLine {
			middle(c.gtx, ed.Layout)
		} else {
			ed.LineHeightScale = 1.3
			layout.Inset{Top: 7, Bottom: 4}.Layout(c.gtx, ed.Layout)
		}
		c.editorMenu(e)
	})
}

type fieldMenu struct{ e *widget.Editor }

// button draws one of a row of buttons.
type btn struct {
	name, icon, tip string
	pri, danger     bool
	alarm           bool // filled with the color of production
	off             bool
	why             string // what is still missing
	needs           bool   // in the footer of a dialog: only when nothing is missing
	right           bool   // this one and those after it stand on the right
	fn              func()
}

func (f *form) widthOf(b btn) int {
	w, _ := f.measure(b.name, 13, false, 0)
	w += 24
	if b.icon != "" {
		w += 19
		if b.name == "" {
			w = 31
		}
	}
	return w
}

func (f *form) buttons(list ...btn) {
	y := f.next(29)
	x, edge := f.x, f.x+f.w
	right := 0
	for i, b := range list {
		if b.right || right > 0 {
			right += f.widthOf(list[i]) + 8
		}
	}
	for _, b := range list {
		w := f.widthOf(b)
		if b.right {
			x = max(x, edge-right+8)
		}
		if x+w > edge && x > f.x {
			x = f.x
			y = f.y + 7
			f.y = y + 29
		}
		f.press(b, x, y, w, 29)
		x += w + 8
	}
}

func (f *form) press(b btn, x, y, w, h int) {
	fn := b.fn
	if b.off {
		fn = nil
	} else if b.why != "" {
		why := b.why
		fn = func() { f.say(why, true) }
	}
	f.canvas.push(f.id("b:"+b.name+b.icon), b, x, y, w, h, fn, b.off || b.why != "")
}

// push draws a button with the size it is given.
func (c canvas) push(id string, b btn, x, y, w, h int, fn func(), dim bool) {
	if b.off {
		fn = nil
	}
	if b.off || b.why != "" && fn == nil {
		dim = true
	}
	over := fn != nil && c.hit(id, x, y, w, h, first(b.why, b.tip), fn)
	fg := c.fg
	if b.pri {
		fg = c.onAccent
	} else if b.danger {
		fg = c.canvasBad()
	}
	if b.alarm {
		fg = rgb(0xffffff)
	}
	if b.alarm {
		col := c.prod
		if over && !dim {
			col = blend(col, rgb(0xffffff), .12)
		}
		c.box(x, y, w, h, min(c.radius, 7), col)
	} else if !dim && c.pressed(id) {
		face := c.buttonFace
		if b.pri {
			face = c.primary
		}
		c.box(x, y, w, h, min(c.radius, 7), c.border)
		c.gradient(x+1, y+1, w-2, h-2, max(0, min(c.radius, 7)-1), surface{face.bottom, face.top})
	} else {
		c.bevel(x, y, w, h, b.pri, over && !dim)
	}
	if dim {
		c.box(x-1, y, w+2, h+2, min(c.radius, 7)+1, ink{R: c.panel.R, G: c.panel.G, B: c.panel.B, A: 130})
		fg = blend(c.panel, fg, .55)
	}
	// Icon and text stand in the middle together.
	tw := 0
	if b.name != "" {
		tw, _ = c.measure(b.name, 13, false, 0)
	}
	left := x + max(5, (w-tw)/2)
	if b.icon != "" {
		at := x + (w-14)/2
		if b.name != "" {
			at = x + max(6, (w-tw-20)/2)
			left = at + 20
		}
		c.icon(b.icon, at, y+(h-14)/2, 14, fg)
	}
	if b.name != "" {
		c.shows(left, y, x+w-left-3, h, 13, "", b.name, c.fg)
		c.area(left, y, x+w-left-3, h, func(c canvas) {
			l := c.labelOf(b.name, 13, fg, "", false)
			l.MaxLines = 1
			middle(c.gtx, l.Layout)
		})
	}
}

func (c canvas) canvasBad() ink { return c.palette.bad }

func (f *form) button(b btn) { f.buttons(b) }

// option is one of the values of a choice.
type option struct {
	value, name string
	more        entry // note, font, color or heading
}

func options(pairs ...string) []option {
	var out []option
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, option{value: pairs[i], name: pairs[i+1]})
	}
	return out
}

func (f *form) pick(label string, p *string, opts []option) {
	f.choose(label, *p, opts, func(v string) { *p = v })
}

func (f *form) pickInt(label string, p *int, opts []option) {
	f.choose(label, digits(*p), opts, func(v string) { *p, _ = strconv.Atoi(v) })
}

// numbers are the values of a choice between numbers. The one that is set is
// always among them.
func numbers(now float64, list ...float64) []option {
	if !slices.Contains(list, now) {
		list = append(slices.Clone(list), now)
		slices.Sort(list)
	}
	var out []option
	for _, n := range list {
		s := strconv.FormatFloat(n, 'f', -1, 64)
		name := s
		if i := len(s) - 3; !strings.Contains(s, ".") && i > 0 {
			name = s[:i] + "," + s[i:]
		}
		out = append(out, option{value: s, name: name})
	}
	return out
}

func (f *form) pickFloat(label string, p *float64, opts []option) {
	f.choose(label, strconv.FormatFloat(*p, 'f', -1, 64), opts, func(v string) { *p, _ = strconv.ParseFloat(v, 64) })
}

// choose is a drop-down list. fn gets what was chosen.
func (f *form) choose(label, value string, opts []option, fn func(string)) {
	y := f.named(label, 31)
	f.dropdown(label, f.x, y, f.w, value, opts, fn)
}

func (f *form) dropdown(label string, x, y, w int, value string, opts []option, fn func(string)) {
	now := option{value: value, name: first(value, "Not chosen")}
	known := false
	for _, o := range opts {
		if o.value == value && o.more.kind != 'h' {
			now, known = o, true
			break
		}
	}
	edge := f.border
	id := f.id("d:" + label)
	if f.hit(id, x, y, w, 31, "", func() {
		var items []entry
		if !known {
			items = append(items, entry{name: now.name, kind: 't', on: true})
		}
		for _, o := range opts {
			e := o.more
			e.name = o.name
			if e.kind == 0 {
				e.kind, e.on = 't', o.value == value
				e.run = func() { fn(o.value) }
			}
			items = append(items, e)
		}
		f.openMenu(items...)
	}) {
		edge = f.accent
	}
	f.outline(x, y, w, 31, min(f.radius, 7), f.base, edge)
	left := x + 10
	if now.more.color.A != 0 {
		f.canvas.box(left, y+10, 11, 11, 3, now.more.color)
		left += 19
	}
	f.textFont(left, y, x+w-left-26, 31, 13, f.fg, now.name, now.more.face)
	f.icon("chev", x+w-20, y+10, 11, f.sub)
}

// toggle is a switch with its text.
func (f *form) toggle(name string, p *bool) { f.toggled(name, *p, func(v bool) { *p = v }) }
func (f *form) toggled(name string, on bool, fn func(bool)) {
	_, h := f.measure(name, 13, false, f.w-44)
	h = max(h, 20)
	y := f.next(h)
	f.hit(f.id("t:"+name), f.x-3, y-3, min(f.w+3, f.textW(name)+52), h+6, "", func() { fn(!on) })
	f.drawSwitch(f.x, y+(min(h, 20)-18)/2, on)
	f.para(f.x+42, y+1, f.w-42, 13, f.fg, name, false)
}

func (c canvas) textW(s string) int { w, _ := c.measure(s, 13, false, 0); return w }

func (c canvas) drawSwitch(x, y int, on bool) {
	bg, dx := blend(c.panel, c.fg, .28), 0
	if on {
		bg, dx = c.accent, 14
	}
	c.box(x, y, 32, 18, 9, bg)
	c.dot(x+9+dx, y+10, 7, ink{A: 60})
	c.dot(x+9+dx, y+9, 7, rgb(0xffffff))
}

// check is a box with a tick, for rows of a list.
func (c canvas) check(id string, x, y int, on bool, fn func()) {
	edge := blend(c.base, c.fg, .45)
	if fn != nil && c.hit(id, x-5, y-5, 25, 25, "", fn) {
		edge = c.accent
	}
	if on {
		c.box(x, y, 15, 15, 4, c.accent)
		c.icon("check", x+2, y+2, 11, legibleOn(c.onAccent, c.accent, firstInk(brightness(c.accent) > .5, rgb(0x14161a), rgb(0xffffff))))
		return
	}
	c.outline(x, y, 15, 15, 4, c.base, edge)
}

// seg is a row of choices of which one is on.
func (f *form) seg(label string, p *string, opts []option) {
	y := f.named(label, 31)
	f.segAt(label, f.x, y, 0, p, opts)
}

func (f *form) segWidth(opts []option) int {
	n := 6
	for _, o := range opts {
		n += f.textW(o.name) + 22
	}
	return n
}

func (f *form) segAt(label string, x, y, w int, p *string, opts []option) int {
	return f.switchAt(label, x, y, w, *p, opts, func(v string) { *p = v })
}

// switchAt calls fn when another choice is clicked, after the frame.
func (f *form) switchAt(label string, x, y, w int, now string, opts []option, fn func(string)) int {
	total, widths := 6, make([]int, len(opts))
	for i, o := range opts {
		widths[i] = f.textW(o.name) + 22
		total += widths[i]
	}
	if w > total {
		for i := range widths {
			widths[i] += (w - total) / len(widths)
		}
		total = w
	}
	f.outline(x, y, total, 31, min(f.radius, 9), f.base, f.border)
	at := x + 3
	for i, o := range opts {
		fg := f.sub
		if f.hit(f.id("s:"+label+o.value), at, y+3, widths[i], 25, "", func() {
			if o.value != now {
				fn(o.value)
			}
		}) {
			fg = f.fg
		}
		if now == o.value {
			f.gradient(at, y+3, widths[i], 25, min(f.radius, 7), f.primary)
			fg = f.onAccent
		}
		tw := f.textW(o.name)
		f.textFont(at+(widths[i]-tw)/2, y+3, tw+4, 25, 13, fg, o.name, "")
		at += widths[i]
	}
	return total
}

// slide is a slider with whole steps.
func (f *form) slide(label string, value, least, most int, fn func(int)) {
	y := f.named(label, 22)
	f.slider("sl:"+label, f.x, y, f.w, value, least, most, fn)
}

func (f *form) slider(name string, x, y, w, value, least, most int, fn func(int)) {
	id := f.id(name)
	at := func() int {
		return min(most, max(least, least+int(math.Round(float64(f.UI.mouse.X-f.ox-x-9)/float64(max(1, w-18))*float64(most-least)))))
	}
	set := func() {
		if v := at(); v != value {
			fn(v)
		}
	}
	f.touch(id, x, y, w, 22, "", touch{click: set, drag: set, drop: func(bool) { set() }})
	if a := f.UI.buttons[id]; a != nil && a.focus {
		for {
			e, ok := f.gtx.Event(key.Filter{Focus: a, Name: key.NameLeftArrow}, key.Filter{Focus: a, Name: key.NameRightArrow})
			if !ok {
				break
			}
			if k, ok := e.(key.Event); ok && k.State == key.Press {
				f.typing()
				by := firstInt(k.Name == key.NameLeftArrow, -1, 1)
				f.later(func() { fn(min(most, max(least, value+by))) })
			}
		}
	}
	knob := x + 9 + (w-18)*(value-least)/max(1, most-least)
	f.canvas.box(x, y+8, w, 6, 3, blend(f.panel, f.fg, .2))
	f.canvas.box(x, y+8, knob-x, 6, 3, f.accent)
	for i := range firstInt(most-least > 24, 0, most-least+1) {
		f.dot(x+9+(w-18)*i/max(1, most-least), y+11, 1, blend(f.panel, f.fg, .5))
	}
	f.dot(knob, y+12, 9, ink{A: 90})
	f.dot(knob, y+11, 9, f.accent)
	f.dot(knob, y+11, 7, rgb(0xffffff))
}

// col is a column of a table. w is its width, fr its share of what is left.
type col struct {
	name string
	w    int
	fr   float32
	num  bool // numbers stand on the right, and so does their heading
	mono bool
	dim  bool
	text func(i int) string
	ink  func(i int) ink
	tip  func(i int) string
	// draw replaces the text.
	draw func(c canvas, i, w int)
	// by compares two rows. Without it the column cannot be sorted.
	by func(i, j int) int
}

type table struct {
	height   int // at most
	rowH     int
	none     string
	sort     sorting
	fill     bool // as high as it may be, also with fewer rows
	click    func(i int)
	double   func(i int)
	drag     func(i int)
	drop     func(i int, ok bool)
	first    func(i int) bool  // these stay at the top, however it is sorted
	sorted   func(order []int) // tells how the rows stand
	menu     func(i int)
	tip      func(i int) string
	selected func(i int) bool
}

func byText(text func(i int) string) func(i, j int) int {
	return func(i, j int) int { return natural(text(i), text(j)) }
}

func byNumber[T cmp.Ordered](v func(i int) T) func(i, j int) int {
	return func(i, j int) int { return cmp.Compare(v(i), v(j)) }
}

// natural orders names so that port 2 comes before port 10.
func natural(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	for i, j := 0, 0; ; {
		if i == len(a) || j == len(b) {
			return cmp.Compare(len(a)-i, len(b)-j)
		}
		if digit(a[i]) && digit(b[j]) {
			x, y := i, j
			for i < len(a) && digit(a[i]) {
				i++
			}
			for j < len(b) && digit(b[j]) {
				j++
			}
			n, m := strings.TrimLeft(a[x:i], "0"), strings.TrimLeft(b[y:j], "0")
			if v := cmp.Or(cmp.Compare(len(n), len(m)), strings.Compare(n, m)); v != 0 {
				return v
			}
			continue
		}
		if a[i] != b[j] {
			return cmp.Compare(a[i], b[j])
		}
		i++
		j++
	}
}

// table shows rows of values. Every value stands below the heading of its
// column, and a click on a heading sorts.
func (f *form) table(label string, n int, t table, cols ...col) {
	const headH = 28
	rowH := first1(t.rowH, 32)
	h := headH + max(1, n)*rowH + 2
	if t.fill {
		h = t.height
	} else if t.height > 0 {
		h = min(h, t.height)
	}
	y := f.next(h)
	s, ok := f.k.sorted[label]
	if !ok {
		s = t.sort
		if s.col < 0 || s.col >= len(cols) || cols[s.col].by == nil {
			s.col = -1
		}
		f.k.sorted[label] = s
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	if s.col >= 0 && s.col < len(cols) && cols[s.col].by != nil {
		by := cols[s.col].by
		slices.SortStableFunc(order, func(i, j int) int {
			if s.down {
				return by(j, i)
			}
			return by(i, j)
		})
	}
	if t.first != nil {
		slices.SortStableFunc(order, func(i, j int) int {
			if t.first(i) == t.first(j) {
				return 0
			}
			return firstInt(t.first(i), -1, 1)
		})
	}
	if t.sorted != nil {
		t.sorted(order)
	}
	const gap, edge = 14, 11
	least, fr := edge*2-gap, float32(0)
	for _, v := range cols {
		least += v.w + gap
		fr += v.fr
	}
	widths := make([]int, len(cols))
	for i, v := range cols {
		widths[i] = v.w
		if fr > 0 {
			widths[i] += int(float32(max(0, f.w-2-least)) * v.fr / fr)
		}
	}
	// Texts give way when there is too little room, so that nothing is lost
	// at the right.
	const short = 48
	give := 0
	for _, v := range cols {
		if v.text != nil && !v.num {
			give += max(0, v.w-short)
		}
	}
	if over := least - (f.w - 2); over > 0 && give > 0 {
		for i, v := range cols {
			if v.text != nil && !v.num {
				widths[i] -= min(over, give) * max(0, v.w-short) / give
			}
		}
	}
	r := min(f.radius, 7)
	f.outline(f.x, y, f.w, h, r, f.base, f.border)
	f.canvas.box(f.x+1, y+1, f.w-2, headH-1, max(0, r-1), blend(f.base, f.fg, .06))
	f.canvas.box(f.x+1, y+headH, f.w-2, 1, 0, f.border)
	x := f.x + edge
	for i, v := range cols {
		tw, _ := f.measure(v.name, 12, false, 0)
		at := x
		if v.num {
			at = x + widths[i] - tw
		}
		fg := f.sub
		if v.by != nil {
			if f.hit(f.id("th:"+label+v.name), x-4, y+1, widths[i]+8, headH-2, "", func() {
				f.k.sorted[label] = sorting{i, s.col == i && !s.down}
			}) {
				fg = f.fg
			}
			if s.col == i {
				arrow := at + tw + 5
				if v.num {
					at -= 14
					arrow = x + widths[i] - 9
				}
				f.icon(firstIf(s.down, "chev", "chevu"), arrow, y+10, 9, fg)
			}
		}
		f.small(at, y+1, max(tw+2, 1), headH-2, fg, v.name)
		x += widths[i] + gap
	}
	if n == 0 {
		f.text1(f.x+edge, y+headH, f.w-2*edge, rowH, f.sub, first(t.none, "Nothing here."))
		return
	}
	id := f.id("tr:" + label)
	f.canvas.list(f.k.scroll("t:"+label), f.x+1, y+headH+1, f.w-2, h-headH-2, n, func(c canvas, k int) int {
		i := order[k]
		c.reach = false
		var tip string
		if t.tip != nil {
			tip = t.tip(i)
		}
		if t.selected != nil && t.selected(i) {
			c.box(0, 0, f.w-2, rowH, 0, c.active)
		}
		if t.click != nil || t.double != nil || t.menu != nil || tip != "" {
			do := touch{plain: t.click == nil}
			if t.click != nil {
				do.click = func() { t.click(i) }
			}
			if t.double != nil {
				do.double = func() { t.double(i) }
			}
			if t.menu != nil {
				do.menu = func() { t.menu(i) }
			}
			if t.drag != nil {
				do.drag = func() { t.drag(i) }
				do.drop = func(ok bool) { t.drop(i, ok) }
			}
			if c.touch(id+digits(i), 0, 0, f.w-2, rowH, tip, do) && (t.click != nil || t.double != nil) {
				c.box(0, 0, f.w-2, rowH, 0, ink{R: c.fg.R, G: c.fg.G, B: c.fg.B, A: 14})
			}
		}
		c.reach = f.reach
		x := edge - 1
		for j, v := range cols {
			w := widths[j]
			if v.draw != nil {
				c.area(x, 0, w, rowH, func(c canvas) { v.draw(c, i, w) })
			} else if v.text != nil {
				s, fg := v.text(i), c.fg
				if v.dim {
					fg = c.sub
				}
				if v.ink != nil {
					if col := v.ink(i); col.A != 0 {
						fg = col
					}
				}
				face := font.Typeface("")
				if v.mono {
					face = monospace
				}
				size := firstInt(v.mono, 12, 13)
				at, aw := x, w
				if v.num {
					tw, _ := c.measureFont(s, size, face, 0)
					if tw < w {
						at, aw = x+w-tw, tw+1
					}
				}
				c.textFont(at, 0, aw, rowH, size, fg, s, face)
			}
			x += w + gap
		}
		if k < n-1 {
			c.box(0, rowH-1, f.w-2, 1, 0, blend(c.base, c.border, .7))
		}
		return rowH
	})
}

func (f *form) text1(x, y, w, h int, fg ink, s string) { f.canvas.text(x, y, w, h, fg, s) }

// acts draws small buttons at the right end of a table row.
func (c canvas) acts(id string, w int, list ...btn) {
	x := w
	for i := len(list) - 1; i >= 0; i-- {
		b := list[i]
		tw, _ := c.measure(b.name, 13, false, 0)
		bw := tw + 20
		if b.name == "" {
			bw = 27
		}
		x -= bw
		fn := b.fn
		if b.off {
			fn = nil
		}
		c.push(id+b.name+b.icon, b, x, 4, bw-1, 24, fn, b.off)
		x -= 6
	}
}

// link is a text that can be clicked.
func (f *form) link(s string, fn func()) {
	y := f.next(18)
	w := f.textW(s)
	fg := f.accent
	if f.hit(f.id("a:"+s), f.x, y, w, 18, "", fn) {
		f.canvas.box(f.x, y+17, w, 1, 0, fg)
	}
	f.textFont(f.x, y, w+2, 18, 13, fg, s, "")
}

func when(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.Local()
	now := time.Now()
	switch {
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("Jan 2, 15:04")
	}
	return t.Format("Jan 2, 2006")
}

func size(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1000<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1000<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return digits(n) + " " + many
}

// caption is the name above something that is no control.
func (f *form) caption(s string) {
	y := f.next(18)
	f.small(f.x, y, f.w, 18, f.sub, s)
	f.y -= f.gap - 5
}

// marked shows a text of which the middle is different.
func (f *form) marked(before, middle, after string) {
	y := f.next(19)
	x := f.x
	for i, s := range []string{before, middle, after} {
		if i == 1 && s == "" {
			s = " "
		}
		if i == 1 {
			w, _ := f.measure(s, 13, true, 0)
			f.canvas.box(x-1, y, w+1, 19, 3, blend(f.base, f.warn, .4))
		}
		w, _ := f.measure(s, 13, true, 0)
		f.textFont(x, y, min(w+2, f.x+f.w-x), 19, 13, f.fg, s, monospace)
		x += w - firstInt(w > 0, 1, 0)
	}
}

// card is one of a few choices that need a word of explanation.
func (f *form) card(title, text string, on bool, fn func()) {
	_, h := f.measure(text, 12, false, f.w-54)
	h += 41
	y := f.next(h)
	edge, bg := f.border, blend(f.panel, f.base, .5)
	if f.hit(f.id("c:"+title), f.x, y, f.w, h, "", fn) {
		edge = blend(f.border, f.accent, .6)
	}
	if on {
		edge, bg = f.accent, f.active
	}
	f.outline(f.x, y, f.w, h, min(f.radius, 7), bg, edge)
	fg, sub := f.fg, f.sub
	if fn == nil {
		fg, sub = blend(f.panel, fg, .5), blend(f.panel, sub, .7)
	}
	ring := sub
	if on {
		ring = f.accent
	}
	f.dot(f.x+21, y+20, 7, ring)
	f.dot(f.x+21, y+20, 6, f.base)
	if on {
		f.dot(f.x+21, y+20, 4, f.accent)
	}
	f.strong(f.x+40, y+10, f.w-52, 20, fg, title)
	f.para(f.x+40, y+31, f.w-54, 12, sub, text, false)
}
