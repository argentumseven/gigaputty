package desktop

import (
	"cmp"
	"embed"
	"encoding/json"
	"image"
	"image/color"
	"io"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	fontapi "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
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
var builtIn = map[string]bool{}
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
		plainCode(f.Face())
		desc := f.Font()
		// The medium and semibold WOFF subsets include the style in the family name.
		for _, suffix := range []string{" Medium", " SemiBold", " Semi Bold"} {
			desc.Typeface = font.Typeface(strings.TrimSuffix(string(desc.Typeface), suffix))
		}
		// An installed font with the same name would take its place, and look a
		// little different on every computer.
		builtIn[strings.ToLower(string(desc.Typeface))] = true
		desc.Typeface = "Own " + desc.Typeface
		fonts = append(fonts, font.FontFace{Font: desc, Face: f})
	}
})

// typeface finds a font by its name. An installed one with that name is only
// asked for what the built-in one does not have.
func typeface(name string) font.Typeface {
	if builtIn[strings.ToLower(name)] {
		return font.Typeface("Own " + name + ", " + name)
	}
	return font.Typeface(name)
}

// plainCode takes the ligatures out of a font for code. In a command or a
// pattern, != has to look like the two characters that it is.
func plainCode(f *fontapi.Face) {
	narrow, _ := f.NominalGlyph('i')
	wide, _ := f.NominalGlyph('M')
	if f.HorizontalAdvance(narrow) != f.HorizontalAdvance(wide) {
		return
	}
	for i, x := range f.GSUB.Features {
		if tag := x.Tag.String(); tag == "calt" || tag == "liga" || tag == "clig" {
			f.GSUB.Features[i].LookupListIndices = nil
		}
	}
}

// These names also occur in older window profiles and encrypted snapshots.
// Use the base theme for missing fields and preserve unknown keys on save.
type customTheme struct {
	ID       string               `json:"id"`
	Name     string               `json:"name"`
	From     string               `json:"from"`
	Colors   map[string][2]string `json:"colors"`
	Colours  map[string][2]string `json:"colours,omitempty"`
	Shape    map[string]int       `json:"shape,omitempty"`
	Backdrop string               `json:"backdrop,omitempty"`
	Glow     *bool                `json:"glow,omitempty"`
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
	kind                                                                                                               string // the built-in theme, with its own way of drawing
	texture                                                                                                            string
	glows                                                                                                              bool
	between, edgeW, ringW                                                                                              int // the room between the parts, and how thick their borders are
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

// paletteOf works out all colors of a theme, for the light or the dark side.
func paletteOf(id string, custom []customTheme, light bool, accent string) palette {
	var own customTheme
	baseID := id
	for _, t := range custom {
		if t.ID == id {
			own, baseID = t, t.From
			break
		}
	}
	t, ok := themes[baseID]
	if !ok {
		baseID, t = "faceplate", themes["faceplate"]
	}
	mode := 0
	if light {
		mode = 1
	}
	s := t[mode]
	col := func(v string) ink { return hex(v, ink{}) }
	stops := func(v [2]string) surface { return surface{col(v[0]), col(v[1])} }
	base := plainShape(baseID)
	p := palette{
		own: own, kind: baseID, texture: first(own.Backdrop, base.backdrop), glows: base.glow, between: 8, edgeW: 1, ringW: base.shape["fw"],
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
		p.kind = ""
		for name, dst := range map[string]*ink{
			"field": &p.base, "line": &p.border, "ink": &p.fg, "sub": &p.sub, "acc": &p.accent, "on": &p.onAccent, "sel": &p.active,
			"bg": &p.backdrop, "edge": &p.edge, "thi": &p.title, "prod": &p.prod, "bcast": &p.castMarker, "alert": &p.warn, "up": &p.up,
		} {
			*dst = own.color(name, mode, *dst)
		}
		size := func(name string) int {
			n, ok := own.Shape[name]
			if !ok {
				n = base.shape[name]
			}
			for _, r := range shapeRange {
				if r.id == name {
					n = min(r.most, max(r.least, n))
				}
			}
			return n
		}
		p.radius, p.between, p.edgeW, p.ringW = size("r"), size("gap"), size("bw"), size("fw")
		if own.Glow != nil {
			p.glows = *own.Glow
		}
		shade := float64(size("sh")) / 100
		for name, dst := range map[string]*surface{"bar": &p.bar, "side": &p.side, "th": &p.head, "thf": &p.focused, "raise": &p.buttonFace, "fill": &p.primary} {
			_, shaded := own.Shape["sh"]
			color := own.color(name, mode, ink{})
			if color.A == 0 && shaded {
				color = blend(dst.top, dst.bottom, .5)
			}
			if color.A != 0 {
				*dst = surface{blend(color, rgb(0xffffff), shade), blend(color, rgb(0), shade)}
			}
		}
	}
	p.panel, p.raised = p.side.top, p.buttonFace.top
	p.accent = hex(accent, p.accent)
	p.ring = own.color("focus", mode, p.accent)
	p.muted = p.sub
	p.hover = blend(p.panel, p.fg, .11)
	for i, colors := range termColors {
		for j, color := range colors {
			p.ansi[i][j] = own.color("a"+digits(j), i, rgb(color))
		}
	}
	return p
}

func (u *UI) applyLook() {
	u.palette = paletteOf(u.look, u.custom, u.state.Settings.Appearance == "light", u.state.Settings.Accent)
	u.uiFont = map[string]font.Typeface{"inter": "Inter", "plex": "IBM Plex Sans", "atkinson": "Atkinson Hyperlegible", "system": "system-ui"}[u.fontName]
	u.uiFont = typeface(first(string(u.uiFont), "Barlow"))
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
	if focus && !c.glows {
		c.box(x-c.ringW, y-c.ringW, w+2*c.ringW, h+2*c.ringW, r+c.ringW, c.ring)
	} else if focus {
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
		c.box(x-c.ringW, y-c.ringW, w+2*c.ringW, h+2*c.ringW, r+c.ringW, c.ring)
	} else {
		n := c.edgeW
		c.box(x-n, y, w+2*n, h+2+n, r+1+n, ink{A: 90})
		if n > 0 {
			c.box(x-n, y-n, w+2*n, h+2*n, r+n, c.edge)
		}
	}
	c.gradient(x, y, w, h, r, s)
	if c.kind == "faceplate" {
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
	if c.kind == "faceplate" || c.kind == "copper" || c.kind == "classic" {
		c.box(x-1, y, w+2, h+2, r+1, ink{A: 65})
		c.box(x, y+1, w, h, r, ink{A: 130})
		c.gradient(x, y, w, h, r, s)
		c.box(x+r, y, w-r*2, 1, 0, ink{R: 255, G: 255, B: 255, A: 34})
	} else if pri {
		c.gradient(x, y, w, h, r, s)
	} else {
		c.box(x, y, w, h, r, c.border)
		c.gradient(x+1, y+1, w-2, h-2, max(0, r-1), s)
	}
}

type fitted struct {
	name string
	size int
	line float32
}

// icons are the paths in the sizes that were needed, fitted to the pixels:
// those of straight lines, and those with curves and slopes.
var icons = map[fitted][2][]float32{}

func (c canvas) icon(name string, x, y, size int, col ink) {
	if len(paths[name]) == 0 {
		return
	}
	px := c.p(size)
	scale := float32(px) / 16
	line := max(1, float32(math.Floor(1.2*float64(c.gtx.Metric.PxPerDp)+.4))) // the same for all
	parts, ok := icons[fitted{name, px, line}]
	if !ok {
		parts = straight(fit(paths[name], scale, line))
		icons[fitted{name, px, line}] = parts
	}
	at := f32.Pt(float32(c.p(x)), float32(c.p(y)))
	for i, v := range parts {
		if len(v) == 0 {
			continue
		}
		point := func() f32.Point {
			p := at.Add(f32.Pt(v[0], v[1]))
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
		} else { // what covers its pixels only partly looks thinner
			paint.FillShape(c.gtx.Ops, col, clip.Stroke{Path: spec, Width: line + .3*float32(i)}.Op())
		}
	}
}

// steps goes through the commands of a path: each has n points from i on.
func steps(v []float32, each func(cmd float32, i, n int)) {
	for i := 0; i < len(v); {
		n := [...]int{1, 1, 3, 0}[int(v[i])]
		each(v[i], i+1, n)
		i += 1 + 2*n
	}
}

// straight parts a path into its shapes with level and upright lines only,
// and the others.
func straight(v []float32) (out [2][]float32) {
	begin, slope := 0, 0
	var from, start [2]float32
	steps(v, func(cmd float32, i, n int) {
		to := start
		if n > 0 {
			to = [2]float32{v[i+2*n-2], v[i+2*n-1]}
		}
		if cmd == 0 {
			out[slope] = append(out[slope], v[begin:i-1]...)
			begin, slope, start = i-1, 0, to
		} else if cmd == 2 || !near(from[0], to[0]) && !near(from[1], to[1]) {
			slope = 1
		}
		from = to
	})
	out[slope] = append(out[slope], v[begin:]...)
	return out
}

// fit scales a path and moves its horizontal and vertical lines onto whole
// pixels, so that they are sharp. What lies between them goes along.
func fit(v []float32, scale, line float32) []float32 {
	out := slices.Clone(v)
	var lines [2][]float32 // where upright and level lines are, before
	var from, start [2]float32
	steps(out, func(cmd float32, i, n int) {
		for k := range 2 * n {
			out[i+k] *= scale
		}
		to := start
		if n > 0 {
			to = [2]float32{out[i+2*n-2], out[i+2*n-1]}
		}
		if cmd == 0 {
			start = to
		} else if cmd != 2 {
			for a := range 2 {
				if near(from[a], to[a]) && !near(from[1-a], to[1-a]) {
					lines[a] = append(lines[a], to[a])
				}
			}
		}
		from = to
	})
	snap := func(v float32) float32 {
		if int(line)%2 == 0 {
			return float32(math.Round(float64(v)))
		}
		return float32(math.Floor(float64(v)+.001)) + .5
	}
	for a := range lines {
		slices.Sort(lines[a])
		lines[a] = slices.CompactFunc(lines[a], near)
	}
	steps(out, func(_ float32, i, n int) {
		for k := range 2 * n {
			at := lines[k%2]
			if len(at) == 0 {
				continue
			}
			p := &out[i+k]
			j, found := slices.BinarySearchFunc(at, *p, func(a, b float32) int {
				if near(a, b) {
					return 0
				}
				return cmp.Compare(a, b)
			})
			switch {
			case found:
				*p = snap(at[j])
			case j == 0:
				*p += snap(at[0]) - at[0]
			case j == len(at):
				*p += snap(at[j-1]) - at[j-1]
			default:
				a, b := at[j-1], at[j]
				*p = snap(a) + (*p-a)/(b-a)*(snap(b)-snap(a))
			}
		}
	})
	return out
}

func near(a, b float32) bool { return a-b < .02 && b-a < .02 }

// loadFonts gives the window its fonts. Looking through the installed ones
// takes a while the first time, when there are many. The window does not wait
// for that, and they are used as soon as they are known.
func (u *UI) loadFonts() {
	loadArtwork()
	all := make(chan *text.Shaper, 1)
	go func() {
		dir, err := os.UserCacheDir()
		if err == nil {
			dir = filepath.Join(dir, "gigaputty")
			err = os.MkdirAll(dir, 0o700)
		}
		// This fills the index that every shaper uses from then on. It is never
		// read from a folder that others can write to.
		if err == nil {
			_, err = fontscan.SystemFonts(log.New(io.Discard, "", 0), dir)
		}
		if err != nil {
			all <- nil
			return
		}
		all <- text.NewShaper(text.WithCollection(fonts))
	}()
	select {
	case s := <-all:
		if s != nil {
			u.theme.Shaper = s
			return
		}
	case <-time.After(80 * time.Millisecond):
		go func() {
			if s := <-all; s != nil {
				u.post(func() { u.theme.Shaper = s; clear(u.sizes); u.wake() })
			}
		}()
	}
	u.theme.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(fonts))
}
