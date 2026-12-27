package desktop

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// marker is a color for buttons and sessions. Named ones follow the light and
// the dark look.
type marker struct {
	id, name    string
	dark, light uint32
}

var markers = []marker{
	{"red", "Red", 0xff6b60, 0xcf2d22}, {"coral", "Coral", 0xff8b72, 0xd1492c}, {"orange", "Orange", 0xff9f4a, 0xc95f00}, {"amber", "Amber", 0xffbe45, 0xb37400}, {"yellow", "Yellow", 0xf5dc55, 0x968000}, {"lime", "Lime", 0xb9e04f, 0x648a00},
	{"green", "Green", 0x6fd97e, 0x1f8537}, {"mint", "Mint", 0x6fe0b4, 0x0f8562}, {"teal", "Teal", 0x4bcfc3, 0x0b7d76}, {"cyan", "Cyan", 0x58d2ea, 0x0a7c97}, {"sky", "Sky", 0x6cbcff, 0x1672be}, {"blue", "Blue", 0x6f9dff, 0x2458d3},
	{"indigo", "Indigo", 0x8f8cff, 0x4b43d6}, {"violet", "Violet", 0xb38cff, 0x7438cc}, {"purple", "Purple", 0xcf83f2, 0x9130b8}, {"magenta", "Magenta", 0xf07ad8, 0xb6259a}, {"pink", "Pink", 0xff86b3, 0xc92a6b}, {"rose", "Rose", 0xf79ba5, 0xb8485a},
	{"brown", "Brown", 0xc69a74, 0x84552f}, {"sand", "Sand", 0xd9cba3, 0x7d6c3c}, {"slate", "Slate", 0x93a5bb, 0x52657c}, {"gray", "Gray", 0xa9adb3, 0x6a6f76}, {"white", "White", 0xf2f4f6, 0xffffff}, {"black", "Black", 0x3a3f46, 0x15181b},
}
var oldMarkers = map[string]string{"info": "blue", "good": "green", "warn": "amber", "bad": "red", "keyword": "pink", "grey": "gray"}

func markerID(c string) string { return first(oldMarkers[c], c) }

func (u *UI) light() bool { return u.state.Settings.Appearance == "light" }

// markerInk is the color of a marker: a name, or a color of one's own.
func (u *UI) markerInk(c string) ink {
	if strings.HasPrefix(c, "#") {
		return hex(c, u.sub)
	}
	if col := markerOf(markerID(c), u.light()); col.A != 0 {
		return col
	}
	return u.sub
}

func markerOf(id string, light bool) ink {
	for _, m := range markers {
		if m.id == id {
			return rgb(firstOf(light, m.light, m.dark))
		}
	}
	return ink{}
}

func firstOf[T any](ok bool, a, b T) T {
	if ok {
		return a
	}
	return b
}

func markerName(c string) string {
	if c == "" {
		return "None"
	}
	for _, m := range markers {
		if m.id == markerID(c) {
			return m.name
		}
	}
	return c
}

// hsv has the hue in degrees, the others go from 0 to 1.
type hsv struct{ h, s, v float64 }

func toHSV(c ink) hsv {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	v := max(r, g, b)
	d := v - min(r, g, b)
	h := 0.0
	switch {
	case d == 0:
	case v == r:
		h = math.Mod((g-b)/d+6, 6)
	case v == g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	s := 0.0
	if v > 0 {
		s = d / v
	}
	return hsv{h * 60, s, v}
}

func (x hsv) ink() ink {
	f := func(n float64) byte {
		k := math.Mod(n+x.h/60, 6)
		return byte(math.Round(255 * (x.v - x.v*x.s*max(0, min(k, 4-k, 1)))))
	}
	return ink{R: f(5), G: f(3), B: f(1), A: 255}
}

func hexOf(c ink) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// picker is the state of the color picker.
type colorPick struct {
	now          hsv
	text, before string
	set          bool
	shades, hues shading
}

// shading is a picture with a color for each place, kept until it changes.
type shading struct {
	image paint.ImageOp
	of    string
	size  image.Point
}

func (c canvas) shaded(s *shading, of string, x, y, w, h int, at func(u, v float64) color.RGBA) {
	if size := image.Pt(c.p(w), c.p(h)); s.size != size || s.of != of {
		m := image.NewRGBA(image.Rectangle{Max: size})
		for j := range size.Y {
			for i := range size.X {
				m.SetRGBA(i, j, at((float64(i)+.5)/float64(size.X), (float64(j)+.5)/float64(size.Y)))
			}
		}
		*s = shading{paint.NewImageOp(m), of, size}
	}
	defer op.Offset(image.Pt(c.p(x), c.p(y))).Push(c.gtx.Ops).Pop()
	defer clip.UniformRRect(image.Rectangle{Max: s.size}, c.p(4)).Push(c.gtx.Ops).Pop()
	s.image.Add(c.gtx.Ops)
	paint.PaintOp{}.Add(c.gtx.Ops)
}

// color draws a field of shades, a slider for the hue, and the value to type.
func (f *form) color(p *colorPick, value string, change func(string)) {
	if !p.set || value != "" && value != p.text && hexOf(p.now.ink()) != strings.ToLower(value) {
		if value != "" {
			n := toHSV(hex(value, f.accent))
			if n.s == 0 && p.set { // gray has no hue, so the slider stays
				n.h = p.now.h
			}
			p.now, p.text = n, value
		} else if !p.set {
			p.now = toHSV(f.accent)
		}
		if !p.set {
			p.before = value
		}
		p.set = true
	}
	put := func(n hsv) {
		p.now = n
		p.text = hexOf(n.ink())
		change(p.text)
	}
	const h = 132
	y := f.next(h)
	w := f.w
	// The shades: from white to the color, and darker towards the bottom.
	full := hsv{p.now.h, 1, 1}.ink()
	f.shaded(&p.shades, digits(int(p.now.h*10)), f.x, y, w, h, func(u, v float64) color.RGBA {
		to := func(b byte) byte { return byte(math.Round((255 - u*float64(255-b)) * (1 - v))) }
		return color.RGBA{to(full.R), to(full.G), to(full.B), 255}
	})
	id := f.id("shades")
	pick := func() {
		put(hsv{p.now.h, min(1, max(0, float64(f.UI.mouse.X-f.ox-f.x)/float64(w))), min(1, max(0, 1-float64(f.UI.mouse.Y-f.oy-y)/h))})
	}
	f.touch(id, f.x, y, w, h, "", touch{click: pick, drag: pick, plain: true})
	if a := f.UI.buttons[id]; a != nil && a.focus {
		for _, k := range f.arrows(a) {
			n := p.now
			switch k {
			case key.NameLeftArrow:
				n.s = max(0, n.s-.02)
			case key.NameRightArrow:
				n.s = min(1, n.s+.02)
			case key.NameUpArrow:
				n.v = min(1, n.v+.02)
			case key.NameDownArrow:
				n.v = max(0, n.v-.02)
			}
			f.later(func() { put(n) })
		}
	}
	kx, ky := f.x+int(p.now.s*float64(w)), y+int((1-p.now.v)*h)
	f.dot(kx, ky, 8, ink{A: 120})
	f.dot(kx, ky, 7, rgb(0xffffff))
	f.dot(kx, ky, 5, p.now.ink())
	y = f.next(18)
	f.shaded(&p.hues, "", f.x, y+3, w, 12, func(u, _ float64) color.RGBA {
		c := hsv{u * 360, 1, 1}.ink()
		return color.RGBA{c.R, c.G, c.B, 255}
	})
	hue := func() {
		n := p.now
		n.h = min(359, max(0, float64(f.UI.mouse.X-f.ox-f.x)*360/float64(w)))
		if n.s == 0 {
			n.s = .7
		}
		if n.v == 0 {
			n.v = .8
		}
		put(n)
	}
	id = f.id("hue")
	f.touch(id, f.x, y, w, 18, "", touch{click: hue, drag: hue, plain: true})
	if a := f.UI.buttons[id]; a != nil && a.focus {
		for _, k := range f.arrows(a) {
			n := p.now
			n.h = math.Mod(n.h+firstFloat(k == key.NameLeftArrow || k == key.NameDownArrow, 356, 4), 360)
			f.later(func() { put(n) })
		}
	}
	kx = f.x + int(p.now.h/360*float64(w))
	f.canvas.box(kx-4, y, 8, 18, 4, ink{A: 120})
	f.canvas.box(kx-3, y+1, 6, 16, 3, rgb(0xffffff))
	y = f.next(31)
	left := f.x
	if b := hex(p.before, ink{}); b.A != 0 && !strings.EqualFold(p.before, hexOf(p.now.ink())) {
		f.canvas.box(left, y+2, 27, 27, 5, b)
		f.hit(f.id("before"), left, y+2, 27, 27, "Before: "+p.before, func() { put(toHSV(b)) })
		left += 25
	}
	f.canvas.box(left, y+2, 27, 27, 5, p.now.ink())
	left += 37
	b := f.bind(&p.text, false, opt{mono: true})
	f.field(b.ed, left, y, f.x+w-left, 31, opt{mono: true})
	before := p.text
	f.sync(b, &p.text)
	if p.text != before {
		t := strings.TrimPrefix(strings.TrimSpace(p.text), "#")
		if c := hex("#"+t, ink{}); c.A != 0 && (len(t) == 3 || len(t) == 6) {
			p.now = toHSV(c)
			change("#" + strings.ToLower(t))
		}
	}
}

func (f *form) area1(x, y, w, h int, fn func(canvas)) { f.canvas.area(x, y, w, h, fn) }

func firstFloat(ok bool, a, b float64) float64 {
	if ok {
		return a
	}
	return b
}

// arrows are the arrow keys that something with the keyboard got.
func (c canvas) arrows(a *hit) []key.Name {
	var out []key.Name
	for {
		e, ok := c.gtx.Event(key.Filter{Focus: a, Name: key.NameLeftArrow}, key.Filter{Focus: a, Name: key.NameRightArrow}, key.Filter{Focus: a, Name: key.NameUpArrow}, key.Filter{Focus: a, Name: key.NameDownArrow}, key.Filter{Focus: a, Name: key.NameHome}, key.Filter{Focus: a, Name: key.NameEnd})
		if !ok {
			return out
		}
		if k, ok := e.(key.Event); ok && k.State == key.Press {
			out = append(out, k.Name)
		}
	}
}

// swatches are the marker colors, none of them, and any other.
func (f *form) swatches(p *colorPick, value string, change func(string)) {
	y := f.next(29)
	id := f.id("none")
	over := f.hit(id, f.x, y, f.w, 29, "", func() { change(""); p.set = false })
	edge, bg := f.border, f.base
	if value == "" {
		edge, bg = f.accent, f.active
	} else if over {
		edge = blend(f.border, f.accent, .6)
	}
	f.outline(f.x, y, f.w, 29, min(f.radius, 7), bg, edge)
	w := f.textW("No color")
	f.text1(f.x+(f.w-w)/2, y, w+3, 29, f.fg, "No color")
	const per = 8
	step := (f.w + 6) / per
	n := (len(markers) + per - 1) / per
	y = f.next(n*step - 6)
	for i, m := range markers {
		x, y := f.x+i%per*step, y+i/per*step
		size := step - 6
		if m.id == markerID(value) {
			f.canvas.box(x-3, y-3, size+6, size+6, 8, f.accent)
			f.canvas.box(x-2, y-2, size+4, size+4, 7, f.panel)
		}
		f.canvas.box(x, y, size, size, 5, blend(f.markerInk(m.id), f.fg, .2))
		f.canvas.box(x+1, y+1, size-2, size-2, 4, f.markerInk(m.id))
		f.hit(f.id("m"), x, y, size, size, m.name, func() { change(m.id); p.set = false })
	}
	shown := value
	if value != "" && !strings.HasPrefix(value, "#") {
		shown = hexOf(f.markerInk(value))
	}
	f.color(p, shown, change)
}

// marker is the choice of a color for a session or a button.
func (f *form) marker(label string, p *string) {
	y := f.named(label, 31)
	edge := f.border
	if f.hit(f.id("mk:"+label), f.x, y, f.w, 31, "", func() { f.pickMarker(*p, func(v string) { *p = v }) }) {
		edge = f.accent
	}
	f.outline(f.x, y, f.w, 31, min(f.radius, 7), f.base, edge)
	left := f.x + 10
	if *p != "" {
		f.canvas.box(left, y+10, 11, 11, 3, f.markerInk(*p))
		left += 19
	}
	f.text1(left, y, f.x+f.w-left-26, 31, f.fg, markerName(*p))
	f.icon("chev", f.x+f.w-20, y+10, 11, f.sub)
}

// small window with a form in it, at the control that was clicked.
func (u *UI) openForm(w, h int, body func(*form)) *popover {
	k := newKeep()
	p := &popover{at: u.anchor, w: w, h: h, cursor: -1}
	p.draw = func(c canvas) {
		k.begin()
		f := c.form(k, 14, 14, w-28)
		f.gap = 10
		body(f)
		if f.y+14 != p.h {
			p.h = f.y + 14
			c.wake()
		}
	}
	p.closed = k.clear
	u.openPopover(p)
	return p
}

func (u *UI) pickMarker(value string, change func(string)) {
	var p colorPick
	u.openForm(276, 420, func(f *form) {
		f.swatches(&p, value, func(v string) { value = v; change(v) })
		f.buttons(btn{name: "Done", pri: true, right: true, fn: u.closePopover})
	})
}

// swatch opens the picker for a color of a theme or of the rules.
func (c canvas) swatch(id string, x, y, w, h int, value ink, label string, change func(string)) {
	c.box(x, y, w, h, 5, blend(c.panel, c.fg, .35))
	c.box(x+1, y+1, w-2, h-2, 4, value)
	c.hit(id, x, y, w, h, label+"  "+hexOf(value), func() {
		var p colorPick
		now := hexOf(value)
		c.openForm(276, 260, func(f *form) {
			f.gap = 9
			f.note(label)
			f.color(&p, now, func(v string) { now = v; change(v) })
			f.buttons(btn{name: "Done", pri: true, right: true, fn: f.closePopover})
		})
	})
}

func (u *UI) askColor(title, value string, run func(string)) {
	d := u.show(title)
	d.width = 320
	var p colorPick
	d.body = func(f *form) { f.swatches(&p, value, func(v string) { value = v }) }
	d.ok("Use it", func() error { run(value); return nil })
}

// ---- how critical a device is

func levelName(n int) string {
	switch {
	case n > 8:
		return "critical"
	case n > 6:
		return "high"
	case n > 3:
		return "medium"
	}
	return "low"
}

func (u *UI) levelInk(n int) ink {
	at, col := "1", "green"
	switch {
	case n > 8:
		at, col = "4", "red"
	case n > 6:
		at, col = "3", "orange"
	case n > 3:
		at, col = "2", "yellow"
	}
	return u.own.color("crit"+at, firstInt(u.light(), 1, 0), u.markerInk(col))
}

func levelTip(n int) string { return fmt.Sprintf("Criticality %d of 10, %s", n, levelName(n)) }

// level draws "crit 9" and returns its width. It ends at right.
func (c canvas) level(right, y, h, n int) int {
	num := digits(n)
	nw, _ := c.measure(num, 12, false, 0)
	nw += 1
	w, _ := c.measure("crit", 11, false, 0)
	col := blend(c.fg, c.levelInk(n), .72)
	c.label(right-nw, y, nw+2, h, 12, col, num, font.Medium)
	c.label(right-nw-w-4, y, w+2, h, 11, blend(c.panel, col, .82), "crit", font.Normal)
	return nw + w + 4
}

// scale chooses a level, or none.
func (f *form) scale(p *int) {
	y := f.next(18)
	f.small(f.x, y, 90, 18, f.sub, "Criticality")
	if *p > 0 {
		name := strings.ToUpper(levelName(*p)[:1]) + levelName(*p)[1:]
		w, _ := f.measure(name, 13, false, 0)
		f.strong(f.x+f.w-w-6, y, w+8, 18, blend(f.fg, f.levelInk(*p), .72), name)
	}
	f.y -= f.gap - 5
	y = f.next(42)
	f.outline(f.x, y, f.w, 42, min(f.radius, 20), f.base, f.border)
	const none = 92
	step := (f.w - none - 14) / 10
	size := min(31, step-2)
	id := f.id("level")
	a := f.UI.buttons[id+"0"]
	for i := range 11 {
		if a = f.UI.buttons[id+digits(i)]; a != nil && a.focus {
			for _, k := range f.arrows(a) {
				n := *p
				switch k {
				case key.NameRightArrow, key.NameUpArrow:
					n++
				case key.NameLeftArrow, key.NameDownArrow:
					n--
				case key.NameHome:
					n = 0
				case key.NameEnd:
					n = 10
				}
				*p = min(10, max(0, n))
			}
		}
	}
	over := f.hit(id+"0", f.x+6, y+6, none-8, 30, "", func() { *p = 0 })
	if *p == 0 {
		f.canvas.box(f.x+6, y+6, none-8, 30, min(f.radius, 15), blend(f.base, f.sub, .3))
	} else if over {
		f.canvas.box(f.x+6, y+6, none-8, 30, min(f.radius, 15), blend(f.base, f.sub, .16))
	}
	w := f.textW("Not marked")
	fg := f.sub
	if *p == 0 {
		fg = f.fg
	}
	f.text1(f.x+6+(none-8-w)/2, y+6, w+3, 30, fg, "Not marked")
	for n := 1; n <= 10; n++ {
		cx := f.x + none + 6 + step*(n-1) + step/2
		over := f.hit(id+digits(n), cx-size/2, y+(42-size)/2, size, size, levelTip(n), func() { *p = n })
		fg, weight := f.sub, font.Medium
		if n == *p {
			f.canvas.box(cx-size/2, y+(42-size)/2, size, size, min(f.radius*9, size/2), f.levelInk(n))
			fg = rgb(0x14161a)
		} else if over {
			f.canvas.box(cx-size/2, y+(42-size)/2, size, size, min(f.radius*9, size/2), blend(f.base, f.levelInk(n), .22))
			fg = f.fg
		}
		w, _ := f.measureFont(digits(n), 14, "", 0)
		f.label(cx-(w+1)/2, y, w+3, 42, 14, fg, digits(n), weight)
	}
}

func (u *UI) askCriticality(list []model.Session, name string) {
	var ids []string
	levels := map[int]bool{}
	n := 0
	for _, s := range list {
		if s.ID != "" && s.Protocol != model.ProtoLocal {
			ids = append(ids, s.ID)
			levels[s.Criticality] = true
			n = s.Criticality
		}
	}
	if len(ids) == 0 {
		u.toast("Save the session first.")
		return
	}
	if len(ids) < len(list) {
		name = plural(len(ids), "device", "devices")
	}
	d := u.show("Criticality of " + name)
	d.width = 510
	note := ""
	if len(levels) > 1 {
		n, note = 0, "They have different levels now. "
	}
	d.body = func(f *form) {
		f.scale(&n)
		f.note(note + "Type crit:7 into the filter of the session list to see 7 and higher.")
	}
	d.ok(firstIf(len(ids) > 1, "Set for "+digits(len(ids))+" sessions", "Set"), func() error {
		u.edit(ids, app.SessionPatch{Criticality: &n}, "")
		return nil
	})
}

// ---- fonts

var terminalFonts = []string{"JetBrains Mono", "Cascadia Code", "Fira Code", "Source Code Pro", "IBM Plex Mono", "Roboto Mono", "Ubuntu Mono", "Inconsolata", "Geist Mono", "Commit Mono", "Space Mono"}
var windowFonts = []option{{value: "", name: "Barlow"}, {value: "inter", name: "Inter"}, {value: "plex", name: "IBM Plex Sans"}, {value: "atkinson", name: "Atkinson Hyperlegible, easy to read"}, {value: "system", name: "The font of the system"}}

// font chooses the font of the terminal. Every one is shown as it looks.
// inherit is what applies when none is chosen, where that is possible.
func (f *form) font(label, value, inherit string, change func(string)) {
	if f.UI.installed == nil {
		f.UI.installed = []string{}
		u := f.UI
		go func() {
			list := u.a.Fonts()
			u.post(func() { u.installed = append(u.installed, list...) })
		}()
	}
	y := f.named(label, 31)
	name := first(value, inherit)
	now, face := value, typeface(value)
	if value == "" {
		now = terminalFonts[0]
		face = monospace
		if inherit != "" {
			now, face = "As in the settings, "+name, ""
		}
	}
	edge := f.border
	if f.hit(f.id("font:"+label), f.x, y, f.w, 31, "", func() {
		var items []entry
		add := func(name string) {
			items = append(items, entry{name: name, note: "0O 1lI {}", face: typeface(name), noteFace: typeface(name), kind: 't', on: name == first(value, firstIf(inherit == "", terminalFonts[0], "")), run: func() { change(name) }})
		}
		if inherit != "" {
			items = append(items, entry{name: "As in the settings, " + inherit, kind: 't', on: value == "", run: func() { change("") }})
		}
		items = append(items, heading("Come with the program"))
		for _, n := range terminalFonts {
			add(n)
		}
		var more []string
		for _, n := range f.UI.installed {
			if !slices.Contains(terminalFonts, n) {
				more = append(more, n)
			}
		}
		if len(more) > 0 {
			items = append(items, heading("On this computer"))
			for _, n := range more {
				add(n)
			}
		}
		items = append(items, ruleLine, entry{name: "Another one by its name…", icon: "edit", run: func() {
			f.askText("Font of the terminal", "Name of an installed font", value, func(v string) {
				if v != "" {
					change(v)
				}
			})
		}})
		f.openMenu(items...)
	}) {
		edge = f.accent
	}
	f.outline(f.x, y, f.w, 31, min(f.radius, 7), f.base, edge)
	f.textFont(f.x+10, y, f.w-36, 31, 13, f.fg, now, face)
	f.icon("chev", f.x+f.w-20, y+10, 11, f.sub)
}
