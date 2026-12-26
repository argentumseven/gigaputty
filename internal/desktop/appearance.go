package desktop

import (
	"embed"
	"encoding/json"
	"image"
	"image/color"
	"io/fs"
	"math"
	"strings"
	"sync"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
)

// The original line icons (16-unit coordinates), theme stops and typefaces
// ship in the executable. No font or stylesheet server is needed.
//
//go:embed icons.json themes.json fonts/*/*.woff
var assets embed.FS

// Reuse one tile of Faceplate perforations across keypresses and cursor
// blinks. Only a theme or scale change needs a new texture.
type dotTexture struct {
	image paint.ImageOp
	step  int
	color ink
}

func (c canvas) drawDots(col ink) {
	step := max(2, c.p(8))
	size := step * 32
	if c.dots.step != step || c.dots.color != col {
		tile := image.NewRGBA(image.Rect(0, 0, size, size))
		r := float64(step) / 8
		for y := range step {
			for x := range step {
				dist := math.Hypot(float64(2*x+1-step)/2, float64(2*y+1-step)/2)
				opacity := min(1, max(0, r+.5-dist))
				if opacity == 0 {
					continue
				}
				dot := col
				dot.A = uint8(float64(col.A) * opacity)
				pixel := color.RGBAModel.Convert(dot).(color.RGBA)
				for j := y; j < size; j += step {
					for i := x; i < size; i += step {
						tile.SetRGBA(i, j, pixel)
					}
				}
			}
		}
		c.dots = dotTexture{paint.NewImageOp(tile), step, col}
	}
	bounds := c.gtx.Constraints.Max
	for y := 0; y < bounds.Y; y += size {
		for x := 0; x < bounds.X; x += size {
			move := op.Offset(image.Pt(x, y)).Push(c.gtx.Ops)
			c.dots.image.Add(c.gtx.Ops)
			paint.PaintOp{}.Add(c.gtx.Ops)
			move.Pop()
		}
	}
}

type surface struct{ top, bottom ink }
type schemeColors struct {
	BG, Field, Line, Ink, Sub, Acc, Sel, On, Thi, Edge string
	Bar, Side, Th, Thf, Raise, Fill                    [2]string
	Radius                                             int
}

var themes map[string][2]schemeColors
var paths map[string][]float32
var fonts []font.FontFace
var loadArtwork = sync.OnceFunc(func() {
	for file, v := range map[string]any{"themes.json": &themes, "icons.json": &paths} {
		b, err := assets.ReadFile(file)
		if err != nil {
			panic(err)
		}
		if err = json.Unmarshal(b, v); err != nil {
			panic(err)
		}
	}
	files, _ := fs.Glob(assets, "fonts/*/*.woff")
	for _, name := range files {
		b, err := assets.ReadFile(name)
		if err != nil {
			panic(err)
		}
		f, err := opentype.Parse(b)
		if err != nil {
			panic(err)
		}
		desc := f.Font()
		// The medium and semibold WOFF subsets include the style in the family name.
		for _, suffix := range []string{" Medium", " SemiBold", " Semi Bold"} {
			desc.Typeface = font.Typeface(strings.TrimSuffix(string(desc.Typeface), suffix))
		}
		fonts = append(fonts, font.FontFace{Font: desc, Face: f})
	}
})

// These names also occur in older window profiles and encrypted snapshots.
// Use the base theme for missing fields and preserve unknown keys on save.
type customTheme struct {
	ID, Name, From, Backdrop string
	Colors, Colours          map[string][2]string
	Shape                    map[string]int
}

func (t customTheme) color(name string, mode int, fallback ink) ink {
	colors := t.Colors
	if colors == nil {
		colors = t.Colours
	}
	return hex(colors[name][mode], fallback)
}

type palette struct {
	own                                                                                                                customTheme
	texture                                                                                                            string
	prod, castMarker, ring                                                                                             ink
	ansi                                                                                                               [2][16]ink
	base, panel, raised, hover, border, fg, sub, muted, accent, onAccent, warn, bad, active, up, backdrop, edge, title ink
	side, bar, buttonFace, primary, head, focused                                                                      surface
	radius                                                                                                             int
}

// Caption colors come from the same palette as the toolbar. An individual
// session may have a different terminal theme.
type Caption struct {
	Background, Text, Border color.NRGBA
	Dark                     bool
}

func (u *UI) Caption() Caption {
	return Caption{u.bar.top, u.fg, u.edge, u.state.Settings.Appearance != "light"}
}

func (u *UI) applyLook() {
	var own customTheme
	baseID := u.look
	for _, t := range u.custom {
		if t.ID == u.look {
			own, baseID = t, t.From
			break
		}
	}
	t, ok := themes[baseID]
	if !ok {
		t = themes["faceplate"]
	}
	mode := 0
	light := u.state.Settings.Appearance == "light"
	if light {
		mode = 1
	}
	s := t[mode]
	col := func(v string) ink { return hex(v, ink{}) }
	stops := func(v [2]string) surface { return surface{col(v[0]), col(v[1])} }
	p := palette{
		own: own, texture: first(own.Backdrop, map[string]string{"faceplate": "dots", "phosphor": "scan", "blueprint": "grid"}[baseID]),
		base: col(s.Field), panel: col(s.Side[0]), raised: col(s.Raise[0]), border: col(s.Line),
		fg: col(s.Ink), sub: col(s.Sub), accent: col(s.Acc), onAccent: col(s.On),
		warn: rgb(0xf2cc60), bad: rgb(0xff7b72), active: col(s.Sel), up: rgb(0x7ee787),
		prod: rgb(0xc4232f), castMarker: rgb(0xb87a00),
		backdrop: col(s.BG), edge: col(s.Edge), title: col(s.Thi), side: stops(s.Side),
		bar: stops(s.Bar), buttonFace: stops(s.Raise), primary: stops(s.Fill),
		head: stops(s.Th), focused: stops(s.Thf), radius: s.Radius,
	}
	if light {
		p.up = rgb(0x1a7f37)
		p.warn = rgb(0x8a5a00)
		p.bad = rgb(0xc0261c)
	}
	if own.ID != "" {
		for name, dst := range map[string]*ink{
			"field": &p.base, "line": &p.border, "ink": &p.fg, "sub": &p.sub, "acc": &p.accent, "on": &p.onAccent, "sel": &p.active,
			"bg": &p.backdrop, "edge": &p.edge, "thi": &p.title, "prod": &p.prod, "bcast": &p.castMarker, "alert": &p.warn, "up": &p.up,
		} {
			*dst = own.color(name, mode, *dst)
		}
		if radius, ok := own.Shape["r"]; ok {
			p.radius = min(16, max(0, radius))
		}
		shade := float64(min(16, max(0, own.Shape["sh"]))) / 100
		for name, dst := range map[string]*surface{"bar": &p.bar, "side": &p.side, "th": &p.head, "thf": &p.focused, "raise": &p.buttonFace, "fill": &p.primary} {
			if color := own.color(name, mode, ink{}); color.A != 0 {
				*dst = surface{blend(color, rgb(0xffffff), shade), blend(color, rgb(0), shade)}
			}
		}
	}
	p.panel, p.raised = p.side.top, p.buttonFace.top
	p.accent = hex(u.state.Settings.Accent, p.accent)
	p.ring = own.color("focus", mode, p.accent)
	p.muted = p.sub
	p.hover = blend(p.panel, p.fg, .11)
	for i, colors := range termColors {
		for j, color := range colors {
			p.ansi[i][j] = own.color("a"+digits(j), i, rgb(color))
		}
	}
	u.palette = p
	u.uiFont = map[string]font.Typeface{"inter": "Inter", "plex": "IBM Plex Sans", "atkinson": "Atkinson Hyperlegible", "system": "system-ui"}[u.fontName]
	if u.uiFont == "" {
		u.uiFont = "Barlow"
	}
}

func (u *UI) appearance() {
	d := u.menu("Theme")
	for _, name := range []string{"faceplate", "graphite", "blueprint", "phosphor", "glass", "copper", "classic", "contrast"} {
		d.item(firstIf(name == u.look, "ok", "palette"), strings.ToUpper(name[:1])+name[1:], "", func() { u.look = name; u.applyLook(); u.saveLook(); u.finish(d) })
	}
	for _, saved := range u.custom {
		d.item(firstIf(saved.ID == u.look, "ok", "palette"), saved.Name, "Custom", func() { u.look = saved.ID; u.applyLook(); u.saveLook(); u.finish(d) })
	}
	d.item(firstIf(u.reduceMotion, "ok", ""), "Reduce motion", firstIf(u.reduceMotion, "On", "Off"), func() {
		u.reduceMotion = !u.reduceMotion
		u.saveLook()
		u.finish(d)
	})
	d.item("script", "Terminal appearance", first(u.terminalMode, "follow"), func() {
		u.pick("Terminal appearance", []string{"follow", "dark", "light"}, func(mode string) {
			u.terminalMode = mode
			for _, t := range u.tabs {
				t.scheme = nil
			}
			u.saveLook()
			u.finish(d)
		})
	})
	d.item("edit", "Window font", string(u.uiFont), func() {
		u.pick("Window font", []string{"Barlow", "Inter", "IBM Plex Sans", "Atkinson Hyperlegible", "System"}, func(s string) {
			u.fontName = map[string]string{"Inter": "inter", "IBM Plex Sans": "plex", "Atkinson Hyperlegible": "atkinson", "System": "system"}[s]
			u.applyLook()
			u.saveLook()
			u.finish(d)
		})
	})
}

func (u *UI) setLight(light bool) {
	p := u.state.Settings
	s := p
	s.Appearance = firstIf(light, "light", "dark")
	if p.Appearance != s.Appearance {
		u.problem(u.a.ChangeSettings(p, s))
	}
}

func (c canvas) gradient(x, y, w, h, r int, s surface) {
	if w <= 0 || h <= 0 {
		return
	}
	if s.top == s.bottom {
		c.box(x, y, w, h, r, s.top)
		return
	}
	rect := image.Rect(c.p(x), c.p(y), c.p(x+w), c.p(y+h))
	defer clip.UniformRRect(rect, c.p(r)).Push(c.gtx.Ops).Pop()
	paint.LinearGradientOp{Stop1: f32.Pt(0, float32(rect.Min.Y)), Stop2: f32.Pt(0, float32(rect.Max.Y)), Color1: s.top, Color2: s.bottom}.Add(c.gtx.Ops)
	paint.PaintOp{}.Add(c.gtx.Ops)
}

func (c canvas) plate(x, y, w, h int, s surface, focus bool) {
	r := c.radius
	if focus {
		// Clip the glow to the exposed edges. The opaque tile hides the
		// entire center, especially on a maximized terminal.
		ops := c.gtx.Ops
		glow := op.Record(ops)
		for i := 12; i > 0; i-- {
			c.box(x-i, y-i, w+2*i, h+2*i, r+i, ink{R: c.accent.R, G: c.accent.G, B: c.accent.B, A: 3})
		}
		draw := glow.Stop()
		border := func(x1, y1, x2, y2 int) {
			if x2 <= x1 || y2 <= y1 {
				return
			}
			defer clip.Rect(image.Rect(c.p(x1), c.p(y1), c.p(x2), c.p(y2))).Push(ops).Pop()
			draw.Add(ops)
		}
		corner := min(r, h/2)
		border(x-12, y-12, x+w+12, y+corner)
		border(x-12, y+h-corner, x+w+12, y+h+12)
		border(x-12, y+corner, x, y+h-corner)
		border(x+w, y+corner, x+w+12, y+h-corner)
		c.box(x-1, y-1, w+2, h+2, r+1, c.ring)
	} else {
		c.box(x-1, y, w+2, h+3, r+2, ink{A: 90})
		c.box(x-1, y-1, w+2, h+2, r+1, c.edge)
	}
	c.gradient(x, y, w, h, r, s)
	if c.look == "faceplate" {
		c.box(x+r, y, w-2*r, 1, 0, ink{R: 255, G: 255, B: 255, A: 14})
	}
}

func (c canvas) bevel(x, y, w, h int, pri, hover bool) {
	s := c.buttonFace
	if pri {
		s = c.primary
	}
	if hover {
		s.top = blend(s.top, c.fg, .12)
		s.bottom = blend(s.bottom, c.fg, .09)
	}
	r := min(c.radius, h/2)
	if c.look == "faceplate" || c.look == "copper" || c.look == "classic" {
		c.box(x-1, y, w+2, h+2, r+1, ink{A: 65})
		c.box(x, y+1, w, h, r, ink{A: 130})
		c.gradient(x, y, w, h, r, s)
		c.box(x+r, y, w-r*2, 1, 0, ink{R: 255, G: 255, B: 255, A: 34})
	} else {
		c.gradient(x, y, w, h, r, s)
	}
}

var aliases = map[string]string{"add": "plus", "close": "x", "edit": "edit", "settings": "gear", "shell": "script", "commands": "script", "split": "split", "down": "chev", "right": "chevr", "file": "files", "refresh": "again", "ok": "check", "sessions": "folder", "grid": "all", "stop": "x", "palette": "eye", "arrow": "chevr", "upload": "up", "download": "down", "back": "chevu", "private": "shield", "serial": "link", "tools": "menu", "list": "menu", "flash": "link", "run": "chevr", "broadcast": "all", "save": "files", "globe": "link", "info": "help", "paste": "copy", "alert": "bell"}

func (c canvas) icon(name string, x, y, size int, col ink) {
	if key := aliases[name]; key != "" {
		name = key
	}
	v := paths[name]
	if len(v) == 0 {
		return
	}
	scale := float32(c.p(size)) / 16
	point := func() f32.Point {
		p := f32.Pt(float32(c.p(x))+scale*v[0], float32(c.p(y))+scale*v[1])
		v = v[2:]
		return p
	}
	var path clip.Path
	path.Begin(c.gtx.Ops)
	for len(v) > 0 {
		cmd := v[0]
		v = v[1:]
		switch cmd {
		case 0:
			path.MoveTo(point())
		case 1:
			path.LineTo(point())
		case 2:
			path.CubeTo(point(), point(), point())
		case 3:
			path.Close()
		}
	}
	spec := path.End()
	if name == "moon" {
		paint.FillShape(c.gtx.Ops, col, clip.Outline{Path: spec}.Op())
	} else {
		paint.FillShape(c.gtx.Ops, col, clip.Stroke{Path: spec, Width: 1.2 * scale}.Op())
	}
}

func newShaper() *text.Shaper { loadArtwork(); return text.NewShaper(text.WithCollection(fonts)) }
