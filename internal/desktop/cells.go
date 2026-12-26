package desktop

import (
	"hash/maphash"
	"image"
	"math"
	"slices"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"
)

// grid is the size of a character cell, in pixels, and of the letters in it.
// A cell is a whole number of pixels wide. The letters are scaled to fill it
// exactly, so a column stays a column no matter how a row is colored.
type grid struct {
	w, h, base int
	em         fixed.Int26_6
	family     font.Typeface
	line       int // thickness of lines
}

type face struct {
	fg, bg                     ink
	bold, italic, line, strike bool
}

// cellPaint is one character as it is painted.
type cellPaint struct {
	x, w int
	text string
	face face
}

type letterKey struct {
	em           fixed.Int26_6
	family       font.Typeface
	bold, italic bool
	cells        int
	text         string
}

// letters remembers the glyphs of single characters. Each is shaped on its own:
// signs such as != and -> must stay what they are in a terminal.
type letters struct {
	shaper *text.Shaper
	glyphs map[letterKey][]text.Glyph
	sizes  map[sizeKey]grid
}

type sizeKey struct {
	family font.Typeface
	size   float32
	line   float32
	px     int
}

func (l *letters) use(s *text.Shaper) {
	if l.shaper != s {
		*l = letters{s, map[letterKey][]text.Glyph{}, map[sizeKey]grid{}}
	}
}

func (l *letters) shape(k letterKey) []text.Glyph {
	f := font.Font{Typeface: k.family}
	if k.bold {
		f.Weight = font.Bold
	}
	if k.italic {
		f.Style = font.Italic
	}
	l.shaper.LayoutString(text.Parameters{Font: f, PxPerEm: k.em, MaxWidth: 1 << 20, MaxLines: 1}, k.text)
	var out []text.Glyph
	for {
		g, ok := l.shaper.NextGlyph()
		if !ok {
			return out
		}
		if g.Flags&(text.FlagParagraphBreak|text.FlagTruncator) == 0 {
			out = append(out, g)
		}
	}
}

// grid measures a font. size is in pixels, height is a multiple of the usual
// distance between two lines and px the width of a thin line.
func (l *letters) grid(family font.Typeface, size, height float32, px int) grid {
	k := sizeKey{family, size, height, px}
	if g, ok := l.sizes[k]; ok {
		return g
	}
	if len(l.sizes) > 100 {
		clear(l.sizes)
	}
	em := fixed.Int26_6(math.Round(float64(size) * 64))
	g := grid{w: max(4, int(math.Round(float64(size)*.6))), em: em, family: family, line: max(1, px)}
	up, down := size*.95, size*.24
	if m := l.shape(letterKey{em: em, family: family, text: "0"}); len(m) > 0 && m[0].Advance > 0 {
		wide := float64(m[0].Advance) / 64
		g.w = max(4, int(math.Round(wide)))
		g.em = fixed.Int26_6(math.Round(float64(em) * float64(g.w) / wide))
		scale := float32(g.w) / float32(wide) / 64
		up, down = float32(m[0].Ascent)*scale, float32(m[0].Descent)*scale
	}
	g.h = max(g.w+2, int(math.Round(float64(size*1.19*height))))
	g.base = int(math.Round(float64((float32(g.h)-up-down)/2 + up)))
	l.sizes[k] = g
	return g
}

// letter returns the glyphs of one character, placed for a cell that starts at
// zero. What a substitute font draws too wide is made smaller.
func (l *letters) letter(g grid, bold, italic bool, cells int, s string) []text.Glyph {
	k := letterKey{g.em, g.family, bold, italic, cells, s}
	if v, ok := l.glyphs[k]; ok {
		return v
	}
	width := func(list []text.Glyph) (n fixed.Int26_6) {
		for _, v := range list {
			n += v.Advance
		}
		return n
	}
	room := fixed.I(cells * g.w)
	list := l.shape(k)
	if n := width(list); n > room+room/20 {
		small := k
		small.em = max(64, k.em*room/n)
		list = l.shape(small)
	}
	if len(list) > 0 {
		// The offset between fonts of different width goes to both sides.
		shift := max(0, room-width(list))/2 - list[0].X
		if len(s) == 1 {
			shift = -list[0].X
		}
		for i := range list {
			list[i].X += shift
		}
	}
	if len(l.glyphs) > 20000 {
		clear(l.glyphs)
	}
	l.glyphs[k] = list
	return list
}

// rowPaint keeps the drawing of a row. The next frames reuse it for as long as
// the row stays the same, also when it moves up.
type rowPaint struct {
	cells []cellPaint
	ops   op.Ops
	call  op.CallOp
	hash  uint64
	used  bool
}

type rowCache struct {
	grid   grid
	letter *text.Shaper
	bg     ink
	rows   map[uint64]*rowPaint
	free   []*rowPaint
	drawn  int // rows drawn anew, for tests
}

var rowSeed = maphash.MakeSeed()

func hashRow(cells []cellPaint) uint64 {
	var h maphash.Hash
	h.SetSeed(rowSeed)
	var last face
	for i := range cells {
		c := &cells[i]
		h.WriteString(c.text)
		h.WriteByte(byte(c.w))
		if i == 0 || c.face != last {
			last = c.face
			f := &c.face
			flags := byte(0)
			for i, on := range []bool{f.bold, f.italic, f.line, f.strike} {
				if on {
					flags |= 1 << i
				}
			}
			h.Write([]byte{f.fg.R, f.fg.G, f.fg.B, f.bg.R, f.bg.G, f.bg.B, flags, byte(c.x), byte(c.x >> 8)})
		}
	}
	return h.Sum64()
}

func (r *rowCache) begin(g grid, bg ink, s *text.Shaper) {
	if r.grid != g || r.bg != bg || r.letter != s || r.rows == nil {
		*r = rowCache{grid: g, bg: bg, letter: s, rows: map[uint64]*rowPaint{}, drawn: r.drawn}
	}
	for _, v := range r.rows {
		v.used = false
	}
}

// end lets go of the rows that are no longer in view.
func (r *rowCache) end() {
	for h, v := range r.rows {
		if !v.used {
			delete(r.rows, h)
			if len(r.free) < len(r.rows)+20 {
				r.free = append(r.free, v)
			}
		}
	}
}

func (r *rowCache) row(l *letters, cells []cellPaint) op.CallOp {
	hash := hashRow(cells)
	for {
		v := r.rows[hash]
		if v == nil {
			break
		}
		if slices.Equal(v.cells, cells) {
			v.used = true
			return v.call
		}
		hash++
	}
	v := &rowPaint{}
	if n := len(r.free); n > 0 {
		v, r.free = r.free[n-1], r.free[:n-1]
	}
	v.cells = append(v.cells[:0], cells...)
	v.ops.Reset()
	m := op.Record(&v.ops)
	paintRow(&v.ops, l, r.grid, r.bg, v.cells)
	v.call, v.hash, v.used = m.Stop(), hash, true
	r.rows[hash] = v
	r.drawn++
	return v.call
}

// paintRow draws the backgrounds, then the letters, one shape for each color.
func paintRow(ops *op.Ops, l *letters, g grid, bg ink, cells []cellPaint) {
	rect := func(x0, y0, x1, y1 int, col ink) {
		if x1 > x0 && y1 > y0 {
			paint.FillShape(ops, col, clip.Rect(image.Rect(x0, y0, x1, y1)).Op())
		}
	}
	// runs visits neighbors that look the same.
	runs := func(same func(a, b *cellPaint) bool, draw func(x0, x1 int, c *cellPaint)) {
		for i := 0; i < len(cells); {
			j := i + 1
			for j < len(cells) && cells[j].x == cells[j-1].x+cells[j-1].w && same(&cells[i], &cells[j]) {
				j++
			}
			draw(cells[i].x*g.w, (cells[j-1].x+cells[j-1].w)*g.w, &cells[i])
			i = j
		}
	}
	runs(func(a, b *cellPaint) bool { return a.face.bg == b.face.bg }, func(x0, x1 int, c *cellPaint) {
		if c.face.bg != bg {
			rect(x0, 0, x1, g.h, c.face.bg)
		}
	})
	var colors []ink
	for i := range cells {
		if f := &cells[i].face; cells[i].text != " " && f.fg != f.bg && !slices.Contains(colors, f.fg) {
			colors = append(colors, f.fg)
		}
	}
	var line []text.Glyph
	for _, col := range colors {
		line = line[:0]
		for i := range cells {
			c := &cells[i]
			if c.text == " " || c.face.fg != col || c.face.bg == col {
				continue
			}
			if r, n := utf8.DecodeRuneInString(c.text); n == len(c.text) && r >= 0x2500 && drawn(ops, g, c.x*g.w, r, col) {
				continue
			}
			for _, v := range l.letter(g, c.face.bold, c.face.italic, c.w, c.text) {
				v.X += fixed.I(c.x * g.w)
				line = append(line, v)
			}
		}
		if len(line) == 0 {
			continue
		}
		at := op.Affine(f32.AffineId().Offset(f32.Pt(float32(line[0].X)/64, float32(g.base)))).Push(ops)
		paint.FillShape(ops, col, clip.Outline{Path: l.shaper.Shape(line)}.Op())
		if slices.ContainsFunc(line, func(v text.Glyph) bool { return v.Bounds.Empty() }) {
			if call := l.shaper.Bitmaps(line); call != (op.CallOp{}) {
				call.Add(ops)
			}
		}
		at.Pop()
	}
	runs(func(a, b *cellPaint) bool {
		return a.face.line == b.face.line && a.face.strike == b.face.strike && a.face.fg == b.face.fg
	}, func(x0, x1 int, c *cellPaint) {
		if c.face.line {
			y := min(g.h-g.line, g.base+max(1, g.h/12))
			rect(x0, y, x1, y+g.line, c.face.fg)
		}
		if c.face.strike {
			y := g.base - g.h/5
			rect(x0, y, x1, y+g.line, c.face.fg)
		}
	})
}

// Lines of a box from U+2500: the way from the middle to the left, up, to the
// right and down. 0 is nothing, 1 a thin, 2 a thick and 3 a double line.
const boxes = "" +
	"1010 2020 0101 0202 1010 2020 0101 0202 " + // ─━│┃┄┅┆┇
	"1010 2020 0101 0202 0011 0021 0012 0022 " + // ┈┉┊┋┌┍┎┏
	"1001 2001 1002 2002 0110 0120 0210 0220 " + // ┐┑┒┓└┕┖┗
	"1100 2100 1200 2200 0111 0121 0211 0112 " + // ┘┙┚┛├┝┞┟
	"0212 0221 0122 0222 1101 2101 1201 1102 " + // ┠┡┢┣┤┥┦┧
	"1202 2201 2102 2202 1011 2011 1021 2021 " + // ┨┩┪┫┬┭┮┯
	"1012 2012 1022 2022 1110 2110 1120 2120 " + // ┰┱┲┳┴┵┶┷
	"1210 2210 1220 2220 1111 2111 1121 2121 " + // ┸┹┺┻┼┽┾┿
	"1211 1112 1212 2211 1221 2112 1122 2221 " + // ╀╁╂╃╄╅╆╇
	"2122 2212 1222 2222 1010 2020 0101 0202 " + // ╈╉╊╋╌╍╎╏
	"3030 0303 0031 0013 0033 3001 1003 3003 " + // ═║╒╓╔╕╖╗
	"0130 0310 0330 3100 1300 3300 0131 0313 " + // ╘╙╚╛╜╝╞╟
	"0333 3101 1303 3303 3031 1013 3033 3130 " + // ╠╡╢╣╤╥╦╧
	"1310 3330 3131 1313 3333 0011 1001 1100 " + // ╨╩╪╫╬╭╮╯
	"0110 0000 0000 0000 1000 0100 0010 0001 " + // ╰╱╲╳╴╵╶╷
	"2000 0200 0020 0002 1020 0102 2010 0201" // ╸╹╺╻╼╽╾╿

// drawn paints the signs that have to meet their neighbors: lines, blocks and
// the arrows of status lines. It reports whether it knew the sign.
func drawn(ops *op.Ops, g grid, x int, r rune, col ink) bool {
	w, h := g.w, g.h
	rect := func(x0, y0, x1, y1 int, col ink) {
		if x1 > x0 && y1 > y0 {
			paint.FillShape(ops, col, clip.Rect(image.Rect(x+x0, y0, x+x1, y1)).Op())
		}
	}
	part := func(size, n, of int) int { return (size*n + of/2) / of }
	switch {
	case r <= 0x257f:
		return drawnBox(ops, g, x, int(r-0x2500), rect, col)
	case r == 0x2580:
		rect(0, 0, w, part(h, 1, 2), col)
	case r <= 0x2588:
		rect(0, h-part(h, int(r-0x2580), 8), w, h, col)
	case r <= 0x258f:
		rect(0, 0, max(1, part(w, int(0x2590-r), 8)), h, col)
	case r == 0x2590:
		rect(w-part(w, 1, 2), 0, w, h, col)
	case r <= 0x2593:
		col.A = uint8(int(col.A) * int(r-0x2590) / 4)
		rect(0, 0, w, h, col)
	case r == 0x2594:
		rect(0, 0, w, part(h, 1, 8), col)
	case r == 0x2595:
		rect(w-max(1, part(w, 1, 8)), 0, w, h, col)
	case r <= 0x259f:
		// Quarters: 1 upper left, 2 upper right, 4 lower left, 8 lower right.
		q := []int{4, 8, 1, 13, 9, 7, 11, 2, 6, 14}[r-0x2596]
		mx, my := part(w, 1, 2), part(h, 1, 2)
		for i, v := range []image.Rectangle{image.Rect(0, 0, mx, my), image.Rect(mx, 0, w, my), image.Rect(0, my, mx, h), image.Rect(mx, my, w, h)} {
			if q&(1<<i) != 0 {
				rect(v.Min.X, v.Min.Y, v.Max.X, v.Max.Y, col)
			}
		}
	case r == 0xe0b0 || r == 0xe0b2:
		a, b := float32(x), float32(x+w)
		if r == 0xe0b2 {
			a, b = b, a
		}
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(f32.Pt(a, 0))
		p.LineTo(f32.Pt(b, float32(h)/2))
		p.LineTo(f32.Pt(a, float32(h)))
		p.Close()
		paint.FillShape(ops, col, clip.Outline{Path: p.End()}.Op())
	default:
		return false
	}
	return true
}

func drawnBox(ops *op.Ops, g grid, x, sign int, rect func(x0, y0, x1, y1 int, col ink), col ink) bool {
	w, h, thin := g.w, g.h, g.line
	arms := boxes[sign*5 : sign*5+4]
	arm := func(i int) int { return int(arms[i] - '0') }
	thick := func(kind int) int {
		if kind == 2 {
			return max(2*thin, thin+1)
		}
		return thin
	}
	if arms == "0000" {
		return false // the diagonals
	}
	if sign >= 0x6d && sign <= 0x70 { // the round corners
		mx, my := float32(x)+float32((w-thin)/2)+float32(thin)/2, float32((h-thin)/2)+float32(thin)/2
		ex, ey := float32(x+w), float32(h)
		if arm(0) > 0 {
			ex = float32(x)
		}
		if arm(1) > 0 {
			ey = 0
		}
		r := min(float32(w), float32(h)) / 2
		tx, ty := mx+r, my+r
		if ex < mx {
			tx = mx - r
		}
		if ey < my {
			ty = my - r
		}
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(f32.Pt(mx, ey))
		p.LineTo(f32.Pt(mx, ty))
		p.QuadTo(f32.Pt(mx, my), f32.Pt(tx, my))
		p.LineTo(f32.Pt(ex, my))
		paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: float32(thin)}.Op())
		return true
	}
	dash := 0
	switch {
	case sign >= 0x04 && sign <= 0x07:
		dash = 3
	case sign >= 0x08 && sign <= 0x0b:
		dash = 4
	case sign >= 0x4c && sign <= 0x4f:
		dash = 2
	}
	for i := range dash {
		if n := thick(arm(0)); arm(0) > 0 {
			rect(w*i/dash, (h-n)/2, max(w*i/dash+1, w*(i+1)/dash-max(1, w/8)), (h-n)/2+n, col)
		} else {
			n = thick(arm(1))
			rect((w-n)/2, h*i/dash, (w-n)/2+n, h*(i+1)/dash-max(1, h/12), col)
		}
	}
	if dash > 0 {
		return true
	}
	gap := max(thin, w/8) + thin/2 // from the middle to a line of a double one
	for i := range 4 {
		kind := arm(i)
		if kind == 0 {
			continue
		}
		before, after := arm(1), arm(3) // the lines across
		if i%2 == 1 {
			before, after = arm(0), arm(2)
		}
		through := arm((i+2)%4) > 0
		sides := []int{0}
		if kind == 3 {
			sides = []int{-1, 1}
		}
		for _, s := range sides {
			n := thick(kind)
			// How far the line goes past the middle, or stays away from it.
			from := 0
			across := max(before, after)
			if across == 3 {
				switch {
				case s < 0 && before > 0, s > 0 && after > 0, s == 0 && before > 0 && after > 0 && !through:
					from = gap
				case !through:
					from = -gap
				}
			}
			a := thick(across) // the line across is covered as well
			mid := func(size, n int) int { return (size-n)/2 + s*gap }
			switch i {
			case 0:
				rect(0, mid(h, n), (w-a)/2+a-from, mid(h, n)+n, col)
			case 1:
				rect(mid(w, n), 0, mid(w, n)+n, (h-a)/2+a-from, col)
			case 2:
				rect((w-a)/2+from, mid(h, n), w, mid(h, n)+n, col)
			case 3:
				rect(mid(w, n), (h-a)/2+from, mid(w, n)+n, h, col)
			}
		}
	}
	return true
}
