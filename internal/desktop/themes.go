package desktop

import (
	"maps"
	"math"
	"slices"
	"strings"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/importer"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
)

// themeNames are the themes that come with the program.
var themeNames = []option{
	{value: "faceplate", name: "Faceplate"}, {value: "graphite", name: "Graphite"}, {value: "blueprint", name: "Blueprint"}, {value: "phosphor", name: "Phosphor"},
	{value: "glass", name: "Glass"}, {value: "copper", name: "Copper"}, {value: "classic", name: "Classic"}, {value: "contrast", name: "High contrast"},
}

func themeName(id string) string {
	for _, t := range themeNames {
		if t.value == id {
			return t.name
		}
	}
	return "Faceplate"
}

type themeColor struct{ id, name, dark, light string }

var (
	windowColors = []themeColor{
		{"bg", "Backdrop", "", ""}, {"bar", "Top and status bar", "", ""}, {"side", "Panels", "", ""}, {"th", "Title bar", "", ""}, {"thf", "Title bar, focused", "", ""}, {"thi", "Title text, focused", "", ""},
		{"raise", "Buttons", "", ""}, {"field", "Input fields", "", ""}, {"fill", "Main button, active tab", "", ""}, {"on", "Text on the main button", "", ""}, {"sel", "Selected row", "", ""},
		{"ink", "Text", "", ""}, {"sub", "Secondary text", "", ""}, {"line", "Lines", "", ""}, {"edge", "Border of the parts", "", ""}, {"focus", "Border with the focus", "", ""}, {"acc", "Accent", "", ""},
	}
	terminalColors = []themeColor{
		{"term", "Background", "#0b0d0f", "#fdfdfb"}, {"tink", "Text", "#e6e8ea", "#1a1d20"}, {"cur", "Cursor", "#62c6ee", "#0c6f98"}, {"curt", "Text under the cursor", "#0b0d0f", "#ffffff"},
		{"selb", "Selection", "#264f6b", "#b9dcec"}, findColor,
	}
	markerColors = []themeColor{
		{"prod", "Production", "#c4232f", "#c4232f"}, {"crit1", "Criticality, low", "", ""}, {"crit2", "Criticality, medium", "", ""}, {"crit3", "Criticality, high", "", ""}, {"crit4", "Criticality, critical", "", ""},
		{"bcast", "Shares the keyboard", "#b87a00", "#b87a00"}, {"up", "Connected", "#7ee787", "#1a7f37"}, {"alert", "Needs attention", "#f2cc60", "#8a5a00"},
	}
	findColor = themeColor{"find", "Search match", "#6b5200", "#ffe28a"}
	ansiNames = []string{"Black", "Red", "Green", "Yellow", "Blue", "Magenta", "Cyan", "White", "Bright black", "Bright red", "Bright green", "Bright yellow", "Bright blue", "Bright magenta", "Bright cyan", "Bright white"}
)

type shapeOf struct {
	id, name    string
	least, most int
	unit        string
}

var shapeRange = []shapeOf{
	{"r", "Corners", 0, 16, "px"}, {"gap", "Room between the parts", 0, 18, "px"}, {"bw", "Border", 0, 4, "px"}, {"fw", "Border with the focus", 1, 5, "px"}, {"sh", "Shading", 0, 16, "%"},
}

type plainLook struct {
	shape    map[string]int
	backdrop string
	glow     bool
}

// plainShape is the form of a built-in theme.
func plainShape(id string) plainLook {
	t, ok := themes[id]
	if !ok {
		id, t = "faceplate", themes["faceplate"]
	}
	l := plainLook{shape: map[string]int{"r": t[0].Radius, "gap": 8, "bw": 1, "fw": 1, "sh": 0}, backdrop: "none"}
	l.backdrop = first(map[string]string{"faceplate": "dots", "phosphor": "scan", "blueprint": "grid"}[id], "none")
	l.glow = id == "faceplate" || id == "phosphor" || id == "copper"
	if t[0].Bar[0] != t[0].Bar[1] {
		l.shape["sh"] = 8
	}
	if id == "contrast" {
		l.shape["fw"] = 3
	}
	return l
}

// plainColors has one color for each part of a built-in theme, which is where a
// theme of one's own starts.
func (u *UI) plainColors(id string) map[string][2]string {
	t, ok := themes[id]
	if !ok {
		t = themes["faceplate"]
	}
	out := map[string][2]string{}
	put := func(name string, mode int, c ink) {
		v := out[name]
		v[mode] = hexOf(c)
		out[name] = v
	}
	for mode, s := range t {
		p := paletteOf(id, nil, mode == 1, "")
		for name, v := range map[string]string{"bg": s.BG, "field": s.Field, "line": s.Line, "ink": s.Ink, "sub": s.Sub, "acc": s.Acc, "sel": s.Sel, "on": s.On, "thi": s.Thi, "edge": s.Edge} {
			put(name, mode, hex(v, ink{}))
		}
		for name, v := range map[string][2]string{"bar": s.Bar, "side": s.Side, "th": s.Th, "thf": s.Thf, "raise": s.Raise, "fill": s.Fill} {
			put(name, mode, blend(hex(v[0], ink{}), hex(v[1], ink{}), .5))
		}
		put("focus", mode, p.ring)
		for i := range termColors[mode] {
			put("a"+digits(i), mode, rgb(termColors[mode][i]))
		}
		for i, name := range []string{"green", "yellow", "orange", "red"} {
			put("crit"+digits(i+1), mode, markerOf(name, mode == 1))
		}
		// The cursor of the terminal has the accent.
		put("cur", mode, p.accent)
	}
	for _, list := range [][]themeColor{terminalColors, markerColors} {
		for _, c := range list {
			if c.dark != "" && c.id != "cur" {
				out[c.id] = [2]string{c.dark, c.light}
			}
		}
	}
	return out
}

func (u *UI) fontSize() float64 {
	n := u.state.Settings.Terminal.FontSize
	return firstFloat(n == 0, 13, n)
}

// ownFrom starts a theme of one's own.
func ownFrom(id string) customTheme {
	if _, ok := themes[id]; !ok {
		id = "faceplate"
	}
	return customTheme{ID: store.NewID(), Name: "My " + strings.ToLower(themeName(id)), From: id, Colors: map[string][2]string{}, Shape: map[string]int{}}
}

// themeWith makes a theme of the terminal colors of another program. They go to
// the dark or to the light side, whichever they fit.
func (u *UI) themeWith(name string, colors map[string]string, base string) customTheme {
	t := ownFrom(base)
	t.Name = name
	plain := u.plainColors(t.From)
	side := 0
	if brightness(hex(colors["term"], rgb(0))) > .55 {
		side = 1
	}
	for id, v := range colors {
		if c := hex(v, ink{}); c.A != 0 && plain[id] != [2]string{} {
			pair := plain[id]
			pair[side] = hexOf(c)
			t.Colors[id] = pair
		}
	}
	return t
}

func brightness(c ink) float64 {
	return (.299*float64(c.R) + .587*float64(c.G) + .114*float64(c.B)) / 255
}

// legibleOn is col, or other where that would be hard to read on bg.
func legibleOn(col, bg, other ink) ink { return firstInk(contrast(col, bg) < 3, other, col) }

// inkOn is what reads best on a colored mark.
func inkOn(bg ink) ink {
	dark, light := rgb(0x14161a), rgb(0xffffff)
	return firstInk(contrast(dark, bg) >= contrast(light, bg), dark, light)
}

// contrast of two colors, from 1 to 21, as the accessibility guidelines count it.
func contrast(a, b ink) float64 {
	light := func(c ink) float64 {
		one := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= .04045 {
				return x / 12.92
			}
			return math.Pow((x+.055)/1.055, 2.4)
		}
		return .2126*one(c.R) + .7152*one(c.G) + .0722*one(c.B)
	}
	x, y := light(a), light(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// fromFile is a theme that was read from a file. Schemes of other terminals
// only bring terminal colors.
func (u *UI) fromFile(l importer.Look, base string) customTheme {
	if l.Format == "" {
		colors := map[string]string{}
		for k, v := range l.Colors {
			if len(v) > 0 {
				colors[k] = v[0]
			}
		}
		return u.themeWith(l.Name, colors, base)
	}
	t := ownFrom(l.From)
	t.Name = first(l.Name, t.Name)
	plain := u.plainColors(t.From)
	for k, v := range l.Colors {
		if len(v) == 2 && plain[k] != [2]string{} && hex(v[0], ink{}).A != 0 && hex(v[1], ink{}).A != 0 {
			t.Colors[k] = [2]string{v[0], v[1]}
		}
	}
	for _, r := range shapeRange {
		if n, ok := l.Shape[r.id]; ok {
			t.Shape[r.id] = min(r.most, max(r.least, n))
		}
	}
	if slices.Contains([]string{"none", "dots", "grid", "scan"}, l.Backdrop) {
		t.Backdrop = l.Backdrop
	}
	t.Glow = l.Glow
	return t
}

// fileName leaves out what cannot be in the name of a file.
func fileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, strings.TrimSpace(s))
	return first(strings.Trim(s, ". "), "theme")
}

// with draws something in the colors of another theme.
func (u *UI) with(p palette, draw func()) {
	old := u.palette
	u.palette = p
	defer func() { u.palette = old }()
	draw()
}

// ---- the menu

func (u *UI) setTheme(id string) {
	u.look = id
	u.applyLook()
	u.saveLook()
	u.wake()
}

func (u *UI) themes() {
	const across, tall = 4, 70
	list := slices.Clone(themeNames)
	for _, t := range u.custom {
		list = append(list, option{value: t.ID, name: t.Name})
	}
	placed := false
	u.openForm(604, 420, func(f *form) {
		f.gap = 14
		y := f.next(20)
		f.label(f.x, y, f.w, 20, 15, f.fg, "Window theme", font.Medium)
		w := (f.w - (across-1)*12) / across
		rows := (len(list) + across - 1) / across
		rowH := tall + 34
		s := f.k.scroll("list")
		if !placed {
			placed = true
			s.scrollTo(max(0, slices.IndexFunc(list, func(o option) bool { return o.value == u.look })) / across)
		}
		h := min(rows, 4)*rowH + 4
		y = f.next(h - 8)
		f.canvas.list(s, f.x-4, y-4, f.w+14, h, rows, func(c canvas, row int) int {
			for i := row * across; i < min(len(list), (row+1)*across); i++ {
				c.themeCard(list[i], 4+i%across*(w+12), 4, w, tall)
			}
			return rowH
		})
		f.canvas.box(f.x, f.next(1), f.w, 1, 0, f.border)
		y = f.next(31)
		f.text1(f.x, y, 200, 31, f.fg, "Terminal colors")
		mode := first(u.terminalMode, "follow")
		opts := options("follow", "Follow", "dark", "Always dark", "light", "Always light")
		f.switchAt("term", f.x+f.w-f.segWidth(opts), y, 0, mode, opts, func(v string) {
			u.terminalMode = v
			u.saveLook()
		})
		f.buttons(btn{name: "Change every color…", icon: "edit", fn: func() { u.closePopover(); u.colors() }}, btn{name: "Done", pri: true, right: true, fn: u.closePopover})
	})
}

// themeCard is a small picture of the window in a theme.
func (c canvas) themeCard(t option, x, y, w, h int) {
	on := t.value == c.look
	over := c.hit("theme"+t.value, x, y, w, h+22, "", func() { c.setTheme(t.value) })
	if on {
		c.box(x-3, y-3, w+6, h+6, 8, c.accent)
		c.box(x-1, y-1, w+2, h+2, 6, c.panel)
	} else if over {
		c.box(x-2, y-2, w+4, h+4, 7, blend(c.panel, c.fg, .4))
	}
	fg := c.sub
	if on || over {
		fg = c.fg
	}
	c.label(x+1, y+h+5, w-2, 18, 12, fg, t.name, font.Normal)
	p := paletteOf(t.value, c.custom, c.light(), "")
	mode := firstInt(c.light(), 1, 0)
	if c.terminalMode == "dark" || c.terminalMode == "light" {
		mode = firstInt(c.terminalMode == "light", 1, 0)
	}
	c.with(p, func() {
		c.area(x, y, w, h, func(c canvas) {
			c.box(0, 0, w, h, 5, c.backdrop)
			r, r2 := min(p.radius, 4), min(p.radius, 2)
			c.box(4, 4, w-8, 12, r, c.edge)
			c.gradient(5, 5, w-10, 10, r, c.bar)
			c.gradient(8, 7, 18, 6, r2, c.primary)
			half := (w - 12) * 3 / 5
			for i, v := range [][2]int{{4, half}, {8 + half, w - 12 - half}} {
				edge, head := c.ring, c.focused
				if i > 0 {
					edge, head = c.edge, c.head
				}
				bg, _ := terminalTheme(firstIf(mode == 1, "light", ""))
				c.box(v[0], 20, v[1], h-24, r, edge)
				c.box(v[0]+1, 21, v[1]-2, h-26, r, c.own.color("term", mode, bg))
				c.gradient(v[0]+1, 21, v[1]-2, 9, r, head)
				_, fg := terminalTheme(firstIf(mode == 1, "light", ""))
				fg = c.own.color("tink", mode, fg)
				for k, l := range []float32{.55, .8, .4} {
					n := int(float32(v[1]-12) * l)
					c.box(v[0]+5, 36+k*7, n, 2, 1, blend(c.own.color("term", mode, bg), fg, .6))
					c.box(v[0]+5, 36+k*7, n/3, 2, 1, c.ansi[mode][[]int{4, 2, 1}[k]])
				}
			}
		})
	})
}

// ---- the editor

type themeEditor struct {
	u        *UI
	d        *dialog
	t        customTheme
	rules    map[string][2]string // changed colors of the highlighting
	page     string
	dirty    bool
	list     *keep
	was      string
	fontSize float64
}

func (e *themeEditor) stored() bool {
	return slices.ContainsFunc(e.u.custom, func(t customTheme) bool { return t.ID == e.t.ID })
}

func (e *themeEditor) load(id string) {
	for _, t := range e.u.custom {
		if t.ID == id {
			e.take(t, false)
			return
		}
	}
	e.take(ownFrom(id), false)
}

func (e *themeEditor) take(t customTheme, dirty bool) {
	if t.Colors == nil {
		t.Colors = t.Colours
	}
	t.Colours = nil
	t = clone(t)
	if t.Colors == nil {
		t.Colors = map[string][2]string{}
	}
	if t.Shape == nil {
		t.Shape = map[string]int{}
	}
	e.t, e.rules, e.dirty = t, map[string][2]string{}, dirty
	e.fontSize = e.u.fontSize()
}

// guard asks before changes are lost.
func (e *themeEditor) guard(run func()) {
	if !e.dirty {
		run()
		return
	}
	e.u.confirmDanger("Discard the changes?", "The theme \""+e.t.Name+"\" has changes that are not saved.", "Discard", run)
}

func (e *themeEditor) save() error {
	u, t := e.u, clone(e.t)
	t.Name = first(strings.TrimSpace(t.Name), "My "+strings.ToLower(themeName(t.From)))
	list := slices.Clone(u.custom)
	if i := slices.IndexFunc(list, func(x customTheme) bool { return x.ID == t.ID }); i >= 0 {
		list[i] = t
	} else {
		list = append(list, t)
	}
	u.custom, u.look = list, t.ID
	u.applyLook()
	u.saveThemes()
	for name, v := range e.rules {
		if err := u.a.SetPaletteColor(name, v[0], v[1]); err != nil {
			return err
		}
	}
	if len(e.rules) > 0 {
		u.reloadRules()
	}
	if u.fontSize() != e.fontSize {
		u.set(func(s *model.Settings) { s.Terminal.FontSize = e.fontSize })
	}
	e.take(t, false)
	u.toast(t.Name + " saved")
	return nil
}

func (e *themeEditor) remove() {
	u := e.u
	u.confirmDanger("Delete the theme?", "\""+e.t.Name+"\" is removed for good.", "Delete", func() {
		u.custom = slices.DeleteFunc(slices.Clone(u.custom), func(t customTheme) bool { return t.ID == e.t.ID })
		if u.look == e.t.ID {
			u.look = e.t.From
		}
		u.applyLook()
		u.saveThemes()
		e.load(e.t.From)
	})
}

func (e *themeEditor) read() {
	u := e.u
	u.picker("Themes and terminal colors", "", false, false, false, func(paths []string) {
		if len(paths) == 0 {
			return
		}
		fetch(u, func() ([]importer.Look, error) { return u.a.Themes(paths[0]) }, func(found []importer.Look) {
			if len(found) == 0 {
				u.toast("There are no colors in that file.")
				return
			}
			e.guard(func() {
				var list []customTheme
				for _, l := range found {
					list = append(list, u.fromFile(l, e.t.From))
				}
				if len(list) > 1 {
					u.custom = append(slices.Clone(u.custom), list[1:]...)
					u.saveThemes()
				}
				e.take(list[0], true)
				for _, p := range u.rules.Palette {
					if v := found[0].Rules[p.Name]; len(v) == 2 {
						e.rules[p.Name] = [2]string{v[0], v[1]}
					}
				}
				u.toast(firstIf(len(list) > 1, digits(len(list))+" themes read. The others are in the theme menu.", list[0].Name+" read. Save it to keep it."))
			})
		})
	})
}

func (e *themeEditor) write() {
	u := e.u
	t := clone(e.t)
	l := importer.Look{Name: t.Name, From: t.From, Colors: map[string][]string{}, Shape: t.Shape, Backdrop: t.Backdrop, Glow: t.Glow, Rules: map[string][]string{}}
	for k, v := range t.Colors {
		l.Colors[k] = v[:]
	}
	for _, p := range u.rules.Palette {
		if v, ok := e.rules[p.Name]; ok {
			l.Rules[p.Name] = v[:]
		} else if p.Changed {
			l.Rules[p.Name] = []string{p.Dark, p.Light}
		}
	}
	u.picker("Save the theme", fileName(t.Name)+".json", false, false, true, func(paths []string) {
		if len(paths) == 0 {
			return
		}
		u.task(func() error {
			err := u.a.SaveTheme(paths[0], l)
			if err == nil {
				u.post(func() { u.toast("Theme saved to the file") })
			}
			return err
		})
	})
}

func (u *UI) colors() *themeEditor {
	e := &themeEditor{u: u, page: "window", list: newKeep()}
	e.load(u.look)
	d := u.show("Themes and colors")
	e.d = d
	d.big, d.private = true, false
	d.closed = e.list.clear
	d.unsaved = func() bool { return e.dirty }
	d.leave = func() bool {
		if !e.dirty {
			return true
		}
		e.guard(func() { u.finish(d) })
		return false
	}
	d.body = e.draw
	d.no = "Close"
	d.stay = true
	d.ok("Save theme", e.save)
	d.ready = func() string { return "" }
	return e
}

func (e *themeEditor) draw(f *form) {
	u, t := e.u, &e.t
	e.d.left = []btn{
		{name: "Import…", tip: "A theme of this program, or the colors of another terminal", fn: e.read},
		{name: "Export…", fn: e.write},
	}
	if e.stored() {
		e.d.left = append(e.d.left, btn{name: "Delete…", fn: e.remove})
	}
	list := slices.Clone(themeNames)
	for _, c := range u.custom {
		list = append(list, option{value: c.ID, name: c.Name})
	}
	at := t.From
	if e.stored() {
		at = t.ID
	}
	name := t.Name
	f.row(fix(230, func(f *form) {
		f.choose("Start from", at, list, func(id string) { e.guard(func() { e.load(id) }) })
	}), fix(260, func(f *form) { f.text("Name", &t.Name) }), fix(200, func(f *form) {
		f.y += 22
		f.fresh = true
		f.buttons(btn{name: "Reset", tip: "Take back every change to the theme it started from", off: len(t.Colors)+len(t.Shape) == 0 && t.Backdrop == "" && t.Glow == nil, fn: func() {
			t.Colors, t.Shape, t.Backdrop, t.Glow, e.dirty = map[string][2]string{}, map[string]int{}, "", nil, true
		}})
	}))
	if t.Name != name {
		e.dirty = true
	}
	h := f.rest(300)
	y := f.next(h)
	left := f.w
	if f.w > 760 {
		left = 440
	}
	f.outline(f.x, y, left, h, min(f.radius, 7), blend(f.panel, f.base, .5), f.border)
	f.canvas.area(f.x+1, y+1, left-2, h-2, func(c canvas) { e.colorList(c, left-2, h-2) })
	if left < f.w {
		x, w := f.x+left+12, f.w-left-12
		weak := e.weak()
		foot := 0
		if weak != "" {
			_, n := f.measure(weak, 13, false, w)
			foot = n + 10
			f.para(x, y+h-n, w, 13, f.warn, weak, false)
		}
		half := (h - foot - 10) / 2
		for i, light := range []bool{false, true} {
			f.canvas.area(x, y+i*(half+10), w, half, func(c canvas) { e.preview(c, w, half, light) })
		}
	}
}

// weak names what would be hard to read.
func (e *themeEditor) weak() string {
	colors := e.colors()
	var list []string
	for mode, side := range []string{"dark", "light"} {
		for _, p := range [][3]string{{"ink", "side", "text on panels"}, {"sub", "side", "secondary text on panels"}, {"ink", "raise", "text on buttons"}, {"on", "fill", "text on the main button"}, {"thi", "thf", "the focused title"}, {"tink", "term", "text in the terminal"}, {"curt", "cur", "text under the cursor"}} {
			if contrast(hex(colors[p[0]][mode], ink{}), hex(colors[p[1]][mode], ink{})) < 3 {
				list = append(list, p[2]+", "+side)
			}
		}
	}
	if len(list) == 0 {
		return ""
	}
	more := ""
	if len(list) > 4 {
		more = " and " + digits(len(list)-4) + " more"
		list = list[:4]
	}
	return "Hard to read: " + strings.Join(list, "; ") + more + "."
}

func (e *themeEditor) colors() map[string][2]string {
	c := e.u.plainColors(e.t.From)
	maps.Copy(c, e.t.Colors)
	return c
}

func (e *themeEditor) colorList(c canvas, w, h int) {
	u, t := e.u, &e.t
	pages := options("window", "Window", "terminal", "Terminal", "rules", "Highlighting", "shape", "Shape")
	page := e.page
	head := c.form(e.list, 13, 11, w-26)
	head.segAt("page", 13, 11, w-26, &page, pages)
	c.later(func() { e.page = page })
	const top = 53
	if e.page != "shape" {
		c.label(w-109, top, 40, 20, 12, c.sub, "Dark", font.Normal)
		c.label(w-60, top, 40, 20, 12, c.sub, "Light", font.Normal)
	}
	colors := e.colors()
	row := func(f *form, id, name string, v [2]string, changed bool, set func([2]string), undo func()) {
		f.gap = 0
		y := f.next(33)
		f.text1(f.x, y, f.w-150, 32, f.fg, name)
		if changed {
			f.tool("undo-"+id, f.x+f.w-136, y+4, 24, "again", "Undo "+name, false, undo)
		}
		for i, side := range []string{"dark", "light"} {
			f.canvas.swatch("own-"+id+side, f.x+f.w-98+i*50, y+4, 38, 25, hex(v[i], ink{}), name+", "+side, func(s string) {
				v[i] = s
				set(v)
				e.dirty = true
			})
		}
		f.canvas.box(f.x, y+32, f.w, 1, 0, blend(f.panel, f.border, .6))
	}
	own := func(f *form, title string, list []themeColor) {
		if title != "" {
			f.gap = 16
			y := f.next(24)
			f.label(f.x, y, f.w, 24, 13, f.fg, title, font.Medium)
		}
		for _, x := range list {
			_, changed := t.Colors[x.id]
			row(f, x.id, x.name, colors[x.id], changed, func(v [2]string) { t.Colors[x.id] = v }, func() { delete(t.Colors, x.id); e.dirty = true })
		}
	}
	y := top + firstInt(e.page == "shape", 0, 22)
	c.scrolled(e.list, e.page, 0, y, w, h-y, 13, func(f *form) {
		f.y = 0
		switch e.page {
		case "window":
			own(f, "", windowColors)
			own(f, "Markers", markerColors)
		case "terminal":
			own(f, "", terminalColors)
			var ansi []themeColor
			for i, n := range ansiNames {
				ansi = append(ansi, themeColor{id: "a" + digits(i), name: n})
			}
			own(f, "The 16 colors of programs", ansi)
		case "rules":
			for _, p := range u.rules.Palette {
				v, mine := e.rules[p.Name]
				if !mine {
					v = [2]string{p.Dark, p.Light}
				}
				row(f, "r-"+p.Name, p.Label, v, mine || p.Changed, func(v [2]string) { e.rules[p.Name] = v }, func() {
					if _, ok := e.rules[p.Name]; ok {
						delete(e.rules, p.Name)
						return
					}
					u.problem(u.a.SetPaletteColor(p.Name, "", ""))
					u.reloadRules()
				})
			}
			f.gap = 12
			f.note("All rule sets and all themes share these. A single rule can still have a color of its own.")
		case "shape":
			f.y, f.gap = 6, 14
			base := plainShape(t.From)
			for _, r := range shapeRange {
				n, ok := t.Shape[r.id]
				if !ok {
					n = base.shape[r.id]
				}
				f.measured(r.name, digits(n)+" "+r.unit, n, r.least, r.most, func(v int) { t.Shape[r.id] = v; e.dirty = true })
			}
			back := first(t.Backdrop, base.backdrop)
			f.choose("Backdrop", back, options("none", "Plain", "dots", "Dots", "grid", "Grid", "scan", "Lines"), func(v string) { t.Backdrop = v; e.dirty = true })
			glow := base.glow
			if t.Glow != nil {
				glow = *t.Glow
			}
			f.toggled("The part with the focus glows", glow, func(on bool) { t.Glow = &on; e.dirty = true })
			f.canvas.box(f.x, f.next(1), f.w, 1, 0, f.border)
			f.measured("Text of the terminal", number1(e.fontSize)+" px", int(e.fontSize+.5), 7, 28, func(v int) { e.fontSize = float64(v); e.dirty = true })
			f.note("The size applies to all terminals that have none of their own, whatever the theme.")
		}
	})
}

// measured is a slider with its name and value above.
func (f *form) measured(name, value string, v, least, most int, fn func(int)) {
	y := f.next(18)
	f.text1(f.x, y, f.w-70, 18, f.fg, name)
	w := f.textW(value)
	f.text1(f.x+f.w-w, y, w+2, 18, f.sub, value)
	f.y -= f.gap - 5
	y = f.next(20)
	f.slider(name, f.x, y, f.w, v, least, most, fn)
}

var themeSample = [][][2]string{
	{{"prompt", "core-sw-01#"}, {"", "show ip interface brief"}},
	{{"interface", "Vlan10    "}, {"address", " 10.20.10.1 "}, {"", " YES NVRAM "}, {"good", "up    up"}},
	{{"interface", "Gi1/0/14  "}, {"muted", " unassigned "}, {"", " YES unset "}, {"bad", "down  down"}},
	{{"protocol", "O E2  "}, {"address", "10.40.0.0/16 "}, {"route", "[110/20]"}, {"", " via "}, {"address", "172.16.0.1"}},
	{{"info", "%OSPF-5-ADJCHG"}, {"", ": Nbr "}, {"address", "10.255.0.2"}, {"", " to "}, {"good", "FULL"}},
	{{"bad", "     12 input errors, 12 CRC"}, {"", ", "}, {"muted", "0 frame"}},
	{{"", " switchport access "}, {"vlan", "vlan 10"}},
	{{"good", "Success rate is 80 percent (4/5)"}},
}

// preview is the window in small, in the colors of the theme.
func (e *themeEditor) preview(c canvas, w, h int, light bool) {
	mode := firstInt(light, 1, 0)
	p := paletteOf(e.t.ID, []customTheme{e.t}, light, "")
	word := func(name string) ink {
		v, ok := e.rules[name]
		if !ok {
			for _, x := range e.u.rules.Palette {
				if x.Name == name {
					v = [2]string{x.Dark, x.Light}
				}
			}
		}
		return hex(v[mode], ink{})
	}
	c.with(p, func() {
		bg, fg := terminalTheme(firstIf(light, "light", ""))
		bg, fg = c.own.color("term", mode, bg), c.own.color("tink", mode, fg)
		sel := c.own.color("selb", mode, hex(terminalColors[4].side(mode), ink{}))
		find := c.own.color("find", mode, hex(terminalColors[5].side(mode), ink{}))
		cursor := c.own.color("cur", mode, c.accent)
		c.wall()
		gap := c.between
		m := max(gap, 2)
		c.plate(m, m, w-2*m, 36, c.bar, false)
		r := min(c.radius, 7)
		c.gradient(m+6, m+6, 58, 24, r, c.primary)
		mid := func(x, w int, fg ink, s string) {
			n, _ := c.measure(s, 12, false, 0)
			c.label(x+(w-n)/2, m+6, n+3, 24, 12, fg, s, font.Normal)
		}
		mid(m+6, 58, c.onAccent, "1 Core")
		c.label(m+76, m+6, 60, 24, 12, c.sub, "2 Servers", font.Normal)
		c.outline(w-m-134, m+6, 60, 24, r, c.base, c.border)
		mid(w-m-134, 60, c.fg, "Field")
		c.bevel(w-m-68, m+6, 62, 24, false, false)
		mid(w-m-68, 62, c.fg, "Button")
		y, side := m+36+gap, 112
		c.plate(m, y, side, h-y-m, c.side, false)
		c.label(m+12, y+6, 80, 20, 12, c.sub, "Core", font.Normal)
		c.box(m+5, y+28, side-10, 24, min(r, 5), c.active)
		c.glow(m+17, y+40, c.up)
		c.label(m+28, y+28, 80, 24, 12, c.fg, "core-sw-01", font.Normal)
		c.glow(m+17, y+66, c.warn)
		c.label(m+28, y+54, 80, 24, 12, c.fg, "web-02", font.Normal)
		c.label(m+12, y+82, 80, 24, 12, c.accent, "Accent", font.Normal)
		x := m + side + gap
		tw := w - x - m
		const small = 58
		th := h - y - m - gap - small
		tile := func(y, h int, title string, focus bool, body func(canvas)) {
			c.plate(x, y, tw, h, surface{bg, bg}, focus)
			head := c.head
			ink := c.fg
			if focus {
				head, ink = c.focused, c.title
			}
			c.gradient(x, y, tw, 26, c.radius, head)
			c.box(x, y+20, tw, 6, 0, head.bottom)
			c.box(x, y+26, tw, h-26-c.radius, 0, bg)
			c.label(x+11, y, 100, 26, 12, ink, title, font.Medium)
			c.area(x+10, y+32, tw-16, h-36, body)
		}
		// Clicking the focus of the real window does nothing here.
		tile(y, th, "core-sw-01", true, func(c canvas) {
			size := int(e.fontSize + .5)
			step := size * 135 / 100
			line := func(i int, parts [][2]string) int {
				x := 0
				for _, v := range parts {
					col := fg
					if n := word(v[0]); n.A != 0 {
						col = n
					}
					n, _ := c.measureFont(v[1], size, monospace, 0)
					c.textFont(x, i*step, n+4, step, size, col, v[1], monospace)
					x += n
				}
				return x
			}
			for i, l := range themeSample {
				if (i+1)*step > c.height() {
					return
				}
				line(i, l)
			}
			i := len(themeSample)
			if (i+1)*step > c.height() {
				return
			}
			x := line(i, themeSample[0][:1])
			for _, v := range []struct {
				s      string
				bg, fg ink
			}{{"selected", sel, firstInk(light, fg, rgb(0xffffff))}, {"match", find, fg}, {"x", cursor, c.own.color("curt", mode, bg)}} {
				n, _ := c.measureFont(v.s, size, monospace, 0)
				c.box(x, i*step, n, step, 0, v.bg)
				c.textFont(x, i*step, n+4, step, size, v.fg, v.s, monospace)
				x += n + size/2
			}
		})
		n, _ := c.measure("PRODUCTION", 11, false, 0)
		c.box(x+88, y+6, n+13, 15, 3, c.prod)
		c.label(x+94, y+6, n+4, 15, 11, rgb(0xffffff), "PRODUCTION", font.Medium)
		tile(y+th+gap, small, "web-02", false, func(c canvas) {
			step := (c.width() - 4) / 16
			for i, col := range c.ansi[mode] {
				c.box(i*step, 4, step-3, 12, 2, col)
			}
		})
		n, _ = c.measure("Shares keys", 11, false, 0)
		c.box(x+tw-n-19, y+th+gap+5, n+12, 16, 3, c.castMarker)
		c.label(x+tw-n-13, y+th+gap+5, n+4, 16, 11, rgb(0x0b0d0f), "Shares keys", font.Medium)
	})
}

func (t themeColor) side(mode int) string {
	if mode == 1 {
		return t.light
	}
	return t.dark
}
