package desktop

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"regexp"
	"slices"
	"strings"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// screen is a terminal whose older lines are kept in little memory. The
// emulator needs more than 100 bytes for each character. That is fine for what
// is in view, but not for 20000 lines in every session.
//
// The emulator holds the newest lines, as it rewraps them together with the
// screen. The older ones are packed. Rows are numbered as in the emulator: -1
// is the newest one that has left the screen.
type screen struct {
	*cvt.Emulator
	most   int
	offset int
	past   [][]byte // packed rows, from the oldest to the newest
	gone   int      // how many rows were let go of
	open   map[int]uv.Line
}

const (
	newest  = 512 // so many lines stay in the emulator
	surplus = 512 // and so many are packed at a time
)

func newScreen(cols, rows, most int) *screen {
	s := &screen{Emulator: cvt.NewEmulator(cols, rows), most: max(0, most), open: map[int]uv.Line{}}
	s.Emulator.SetScrollbackSize(1 << 30)
	s.RegisterCsiHandler('J', func(p ansi.Params) bool {
		if n, _, _ := p.Param(0, 0); n == 3 {
			s.forget()
		}
		return false // the emulator does its part
	})
	s.RegisterEscHandler('c', func() bool {
		s.offset = 0
		return false
	})
	return s
}

func (s *screen) forget() {
	s.gone += len(s.past) + s.Emulator.ScrollbackLen()
	s.past, s.offset = nil, 0
	clear(s.open)
}

func (s *screen) ClearScrollback() {
	s.forget()
	s.Emulator.ClearScrollback()
}

// leave goes back from a pager or an editor, and out of a sequence that broke
// off.
func (s *screen) leave() {
	s.Write([]byte("\x18\x1b[?2026l\x1b[?1049l\x1b[?1047l\x1b[?47l"))
}

// carry takes over what another screen shows and remembers. All that a remote
// program has set, as colors, margins and modes, is left behind. The lines keep
// their numbers. It tells whether there was anything.
func (s *screen) carry(old *screen) bool {
	if old.Width() != s.Width() || old.Height() != s.Height() {
		old.Resize(s.Width(), s.Height())
	}
	back := old.Emulator.Scrollback()
	n := back.Len()
	s.past, s.gone = slices.Clone(old.past), old.gone
	for i := range n {
		s.past = append(s.past, packRow(back.Line(i), old.goesOn(i-n)))
	}
	s.offset = min(old.offset, len(s.past))
	var b strings.Builder
	last := -1
	for y := range old.Height() {
		l := make(uv.Line, old.Width())
		for x := range l {
			if c := old.CellAt(x, y); c != nil {
				l[x] = *c
			}
		}
		on := y+1 < old.Height() && old.goesOn(y)
		if end := len(l) - 1; on && l[end].Equal(&uv.EmptyCell) {
			if c := old.CellAt(0, y+1); c != nil && c.Width > 1 {
				l = l[:end] // had no room for a wide character
			}
		}
		for !on && len(l) > 0 && (l[len(l)-1].IsZero() || l[len(l)-1].Equal(&uv.EmptyCell)) {
			l = l[:len(l)-1]
		}
		if len(l) > 0 {
			last = y
		}
		b.WriteString(l.Render())
		if !on {
			b.WriteByte('\n')
		}
	}
	if last >= 0 {
		text := strings.TrimRight(b.String(), "\n") + "\n"
		s.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n")))
	}
	s.pack()
	return last >= 0 || len(s.past) > 0
}

func (s *screen) ScrollbackLen() int { return len(s.past) + s.Emulator.ScrollbackLen() }

func (s *screen) ScrollOffset() int { return s.offset }

func (s *screen) SetScrollOffset(n int) {
	if !s.IsAltScreen() {
		s.offset = max(0, min(n, s.ScrollbackLen()))
	}
}

func (s *screen) Write(p []byte) (n int, err error) {
	for len(p) > 0 && err == nil {
		// In parts, but only between lines, to not take apart a character.
		k := len(p)
		if k > 64<<10 {
			if i := bytes.IndexByte(p[64<<10:], '\n'); i >= 0 {
				k = 64<<10 + i + 1
			}
		}
		alt, first := s.IsAltScreen(), s.gone+s.ScrollbackLen()
		var m int
		m, err = s.Emulator.Write(p[:k])
		n += m
		p = p[k:]
		if s.IsAltScreen() != alt {
			s.offset = 0
		}
		if s.offset > 0 { // the view stays on the same text
			s.offset += max(0, s.gone+s.ScrollbackLen()-first)
		}
		s.pack()
	}
	return n, err
}

func (s *screen) Resize(cols, rows int) {
	narrow := cols != s.Width()
	s.Emulator.Resize(cols, rows)
	s.offset = 0
	if narrow {
		s.rewrap(cols)
	}
	s.pack()
}

// goesOn tells whether a row of the emulator goes on in the next one.
func (s *screen) goesOn(y int) bool {
	return !bytes.Contains([]byte(s.Emulator.Text(uv.Pos(s.Width()-1, y), uv.Pos(0, y+1))), []byte("\n"))
}

// pack takes the older lines from the emulator, and lets go of the oldest.
func (s *screen) pack() {
	back := s.Emulator.Scrollback()
	if n := back.Len(); n > newest+surplus && !s.IsAltScreen() {
		k := n - newest
		// A line that goes over several rows is not divided if possible.
		for i := k; i > k-surplus/2; i-- {
			if !s.goesOn(i - 1 - n) {
				k = i
				break
			}
		}
		for i := range k {
			s.past = append(s.past, packRow(back.Line(i), s.goesOn(i-n)))
		}
		back.SetMaxLines(n - k)
		back.SetMaxLines(1 << 30)
	}
	if more := s.ScrollbackLen() - s.most; more > 0 {
		k := min(more, len(s.past))
		clear(s.past[:k])
		s.past = s.past[k:]
		if k = more - k; k > 0 {
			if left := back.Len() - k; left > 0 {
				back.SetMaxLines(left)
				back.SetMaxLines(1 << 30)
			} else {
				back.Clear()
			}
		}
		s.gone += more
		s.offset = min(s.offset, s.most)
	}
}

// line returns a packed row.
func (s *screen) line(i int) uv.Line {
	l, ok := s.open[s.gone+i]
	if !ok {
		if len(s.open) > 400 {
			clear(s.open)
		}
		l = unpackRow(s.past[i])
		s.open[s.gone+i] = l
	}
	return l
}

func (s *screen) ScrollbackCellAt(x, y int) *uv.Cell {
	if y >= len(s.past) {
		return s.Emulator.ScrollbackCellAt(x, y-len(s.past))
	}
	if y < 0 {
		return nil
	}
	if l := s.line(y); x >= 0 && x < len(l) {
		return &l[x]
	}
	return nil
}

// Text is like that of the emulator, also for the packed rows.
func (s *screen) Text(start, end uv.Position) string {
	if end.Y < start.Y || end.Y == start.Y && end.X < start.X {
		start, end = end, start
	}
	near, w := -s.Emulator.ScrollbackLen(), s.Width()
	if s.IsAltScreen() || start.Y >= near || len(s.past) == 0 {
		return s.Emulator.Text(start, end)
	}
	top := near - len(s.past)
	start.Y, start.X = max(start.Y, top), min(max(start.X, 0), w-1)
	end.Y, end.X = max(end.Y, top), min(max(end.X, 0), w-1)
	var b []byte
	for y := start.Y; y <= min(end.Y, near-1); y++ {
		row := s.past[y-top]
		on := rowGoesOn(row)
		if y == start.Y && start.X > 0 || y == end.Y {
			l := s.line(y - top)
			from, to := 0, len(l)
			if !on {
				to = textEnd(l)
			}
			if y == end.Y {
				to = min(to, end.X+1)
			}
			if y == start.Y {
				from = start.X
			}
			if from > 0 && from < to && l[from].Width == 0 && l[from-1].Width > 1 {
				from-- // the second half of a wide character
			}
			if from < to {
				b = lineText(b, l[from:to])
			}
		} else {
			b, _ = rowText(b, row, nil)
		}
		if !on && y < end.Y {
			b = append(b, '\n')
		}
	}
	if end.Y >= near {
		b = append(b, s.Emulator.Text(uv.Pos(0, near), end)...)
	}
	return string(b)
}

// Search is like that of the emulator, also for the packed rows.
func (s *screen) Search(re *regexp.Regexp) []cvt.Match {
	all := s.Emulator.Search(re)
	if s.IsAltScreen() || len(s.past) == 0 {
		return all
	}
	var found []cvt.Match
	var b []byte
	ends, starts := []int{}, []int{} // as in the emulator
	top := -s.ScrollbackLen()
	for i := 0; i < len(s.past); {
		b, ends, starts = b[:0], ends[:0], starts[:0]
		first := i
		for {
			starts = append(starts, len(ends))
			b, ends = rowText(b, s.past[i], ends)
			i++
			if i == len(s.past) || !rowGoesOn(s.past[i-1]) {
				break
			}
		}
		pos := func(c int) uv.Position {
			r, _ := slices.BinarySearch(starts, c+1)
			return uv.Pos(c-starts[r-1], top+first+r-1)
		}
		for _, loc := range re.FindAllIndex(b, -1) {
			if loc[0] == loc[1] {
				continue
			}
			a, _ := slices.BinarySearch(ends, loc[0]+1)
			z, _ := slices.BinarySearch(ends, loc[1])
			for z+1 < len(ends) && ends[z+1] == ends[z] {
				z++
			}
			found = append(found, cvt.Match{Start: pos(a), End: pos(z)})
		}
	}
	return append(found, all...)
}

// rewrap divides the packed lines again for another width.
func (s *screen) rewrap(cols int) {
	clear(s.open)
	out := make([][]byte, 0, len(s.past))
	for i := 0; i < len(s.past); {
		first := i
		for i++; i < len(s.past) && rowGoesOn(s.past[i-1]); i++ {
		}
		if n, _ := binary.Uvarint(s.past[first][1:]); i == first+1 && int(n) <= cols {
			out = append(out, s.past[first])
			continue
		}
		var l uv.Line
		for _, r := range s.past[first:i] {
			l = append(l, unpackRow(r)...)
		}
		on := rowGoesOn(s.past[i-1]) // in the emulator
		if !on {
			l = l[:textEnd(l)]
		}
		for {
			n := min(cols, len(l))
			if n < len(l) && n > 1 && l[n].Width == 0 && l[n-1].Width > 1 {
				n-- // a wide character needs both cells
			}
			out = append(out, packRow(l[:n], n < len(l) || on))
			if l = l[n:]; len(l) == 0 {
				break
			}
		}
	}
	s.past = out
}

// ---- a row in few bytes

const (
	rowOn    = 1 << iota // goes on in the next row
	rowPlain             // one byte for each character
)

const (
	styleFg = 1 << iota
	styleBg
	styleUnder
	styleAttrs
	styleLink
)

// A row is a byte of flags, the number of cells, of those that are text and of
// runs, the runs with the number of their cells and their style, and then the
// characters.
func packRow(l uv.Line, on bool) []byte {
	var flags byte
	if on {
		flags = rowOn
	}
	plain := true
	var few [32]int
	runs, size := few[:0], 0 // where each run begins
	for i := range l {
		c := &l[i]
		plain = plain && c.Width == 1 && len(c.Content) == 1
		size += len(c.Content)
		if i == 0 || !sameStyle(c, &l[i-1]) {
			runs = append(runs, i)
		}
	}
	if plain {
		flags |= rowPlain
	} else {
		size += 2 * len(l)
	}
	b := make([]byte, 0, size+10+len(runs)*8)
	b = append(b, flags)
	b = binary.AppendUvarint(b, uint64(len(l)))
	if on {
		b = binary.AppendUvarint(b, uint64(len(l)))
	} else {
		b = binary.AppendUvarint(b, uint64(textEnd(l)))
	}
	b = binary.AppendUvarint(b, uint64(len(runs)))
	for i, at := range runs {
		end := len(l)
		if i+1 < len(runs) {
			end = runs[i+1]
		}
		b = binary.AppendUvarint(b, uint64(end-at))
		b = packStyle(b, &l[at])
	}
	for i := range l {
		if !plain {
			b = append(b, byte(l[i].Width))
			b = binary.AppendUvarint(b, uint64(len(l[i].Content)))
			b = append(b, l[i].Content...)
		} else {
			b = append(b, l[i].Content[0])
		}
	}
	if cap(b)-len(b) > 32 {
		b = slices.Clip(slices.Clone(b))
	}
	return b
}

func sameStyle(a, b *uv.Cell) bool {
	x, y := &a.Style, &b.Style
	return x.Attrs == y.Attrs && x.Underline == y.Underline && sameColor(x.Fg, y.Fg) && sameColor(x.Bg, y.Bg) &&
		sameColor(x.UnderlineColor, y.UnderlineColor) && len(a.Link.URL) == len(b.Link.URL) && a.Link == b.Link
}

func sameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a == b
}

func packStyle(b []byte, c *uv.Cell) []byte {
	at := len(b)
	b = append(b, 0)
	put := func(v color.Color, bit byte) {
		if v == nil {
			return
		}
		b[at] |= bit
		switch v := v.(type) {
		case ansi.BasicColor:
			b = append(b, 1, byte(v))
		case ansi.IndexedColor:
			b = append(b, 2, byte(v))
		default:
			r, g, l, _ := v.RGBA()
			b = append(b, 3, byte(r>>8), byte(g>>8), byte(l>>8))
		}
	}
	put(c.Style.Fg, styleFg)
	put(c.Style.Bg, styleBg)
	put(c.Style.UnderlineColor, styleUnder)
	if c.Style.Attrs != 0 || c.Style.Underline != 0 {
		b[at] |= styleAttrs
		b = append(b, c.Style.Attrs, byte(c.Style.Underline))
	}
	if n := len(c.Link.URL) + len(c.Link.Params); n > 0 && n < 4096 {
		b[at] |= styleLink
		for _, s := range []string{c.Link.URL, c.Link.Params} {
			b = binary.AppendUvarint(b, uint64(len(s)))
			b = append(b, s...)
		}
	}
	return b
}

// packed reads a row from its beginning.
type packed []byte

func (p *packed) byte() byte {
	v := (*p)[0]
	*p = (*p)[1:]
	return v
}

func (p *packed) int() int {
	v, n := binary.Uvarint(*p)
	*p = (*p)[n:]
	return int(v)
}

func (p *packed) take(n int) []byte {
	v := (*p)[:n]
	*p = (*p)[n:]
	return v
}

func (p *packed) color() color.Color {
	switch p.byte() {
	case 1:
		return ansi.BasicColor(p.byte())
	case 2:
		return ansi.IndexedColor(p.byte())
	}
	v := p.take(3)
	return color.RGBA{v[0], v[1], v[2], 255}
}

func (p *packed) style() (c uv.Cell) {
	has := p.byte()
	if has&styleFg != 0 {
		c.Style.Fg = p.color()
	}
	if has&styleBg != 0 {
		c.Style.Bg = p.color()
	}
	if has&styleUnder != 0 {
		c.Style.UnderlineColor = p.color()
	}
	if has&styleAttrs != 0 {
		c.Style.Attrs, c.Style.Underline = p.byte(), uv.Underline(p.byte())
	}
	if has&styleLink != 0 {
		c.Link.URL = string(p.take(p.int()))
		c.Link.Params = string(p.take(p.int()))
	}
	return c
}

func rowGoesOn(row []byte) bool { return row[0]&rowOn != 0 }

const plainBytes = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~"

func unpackRow(row []byte) uv.Line {
	p := packed(row)
	plain := p.byte()&rowPlain != 0
	l := make(uv.Line, p.int())
	p.int()
	runs := p.int()
	for at := 0; runs > 0; runs-- {
		n := p.int()
		c := p.style()
		for i := range n {
			l[at+i] = c
		}
		at += n
	}
	for i := range l {
		n := 1
		if l[i].Width = 1; !plain {
			l[i].Width = int(p.byte())
			n = p.int()
		}
		b := p.take(n)
		if n == 1 && b[0] >= ' ' && b[0] <= '~' {
			l[i].Content = plainBytes[b[0]-' ' : b[0]-' '+1]
		} else {
			l[i].Content = string(b)
		}
	}
	return l
}

// rowText appends the text of a row, and if wanted where that of each cell
// ends in it.
func rowText(b, row []byte, ends []int) (text []byte, _ []int) {
	p := packed(row)
	plain := p.byte()&rowPlain != 0
	p.int()
	cells := p.int()
	for range p.int() {
		p.int()
		p.style()
	}
	for range cells {
		if plain {
			b = append(b, p.byte())
		} else {
			w := p.byte()
			v := p.take(p.int())
			if w > 0 && len(v) == 0 {
				b = append(b, ' ')
			} else if w > 0 {
				b = append(b, v...)
			}
		}
		if ends != nil {
			ends = append(ends, len(b))
		}
	}
	return b, ends
}

func lineText(b []byte, l uv.Line) []byte {
	for i := range l {
		switch c := &l[i]; {
		case c.Width == 0:
		case c.Content == "":
			b = append(b, ' ')
		default:
			b = append(b, c.Content...)
		}
	}
	return b
}

// textEnd is where the text of a row ends that does not go on. What erasing
// left there is not text, also when it has a background.
func textEnd(l uv.Line) int {
	n := len(l)
	for ; n > 0; n-- {
		c := &l[n-1]
		if c.Width > 1 || c.Width == 1 && c.Content != " " || c.Width == 0 && c.Content != "" ||
			c.Style.Fg != nil || c.Style.UnderlineColor != nil || c.Style.Attrs != 0 || c.Style.Underline != 0 || c.Link != (uv.Link{}) {
			break
		}
	}
	if n > 0 && l[n-1].Width > 1 {
		n = min(n-1+l[n-1].Width, len(l))
	}
	return n
}
