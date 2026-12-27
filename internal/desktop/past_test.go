package desktop

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
)

// scramble is output of any kind.
func scramble(r *rand.Rand, lines int) string {
	var b strings.Builder
	words := []string{"Gi1/0/1", "up", "down", "日本語", "é", "e\u0301", "👩‍💻", "   ", "10.0.0.1", "\t", "x", strings.Repeat("long", 70)}
	styles := []string{"\x1b[0m", "\x1b[31m", "\x1b[1;4m", "\x1b[38;5;200m", "\x1b[48;2;10;20;30m", "\x1b[7m", "\x1b[44m\x1b[K", "\x1b]8;;http://a/b\x1b\\", "\x1b]8;;\x1b\\", "\x1b[58;5;3m\x1b[4:3m"}
	for range lines {
		for range r.IntN(9) {
			if r.IntN(3) == 0 {
				b.WriteString(styles[r.IntN(len(styles))])
			}
			b.WriteString(words[r.IntN(len(words))])
		}
		b.WriteString("\r\n")
	}
	return b.String()
}

func sameScreen(t *testing.T, what string, a *screen, b *cvt.Emulator) {
	t.Helper()
	n := b.ScrollbackLen()
	if a.ScrollbackLen() != n || a.ScrollOffset() != b.ScrollOffset() {
		t.Fatalf("%s: %d lines at %d, not %d at %d", what, a.ScrollbackLen(), a.ScrollOffset(), n, b.ScrollOffset())
	}
	for y := range n {
		for x := range b.Width() {
			p, q := a.ScrollbackCellAt(x, y), b.ScrollbackCellAt(x, y)
			// A missing cell looks like a blank one.
			if p == nil {
				p = &uv.EmptyCell
			}
			if q == nil {
				q = &uv.EmptyCell
			}
			if !p.Equal(q) {
				t.Fatalf("%s: cell %d, %d of %d is %+v, not %+v", what, x, y, n, p, q)
			}
		}
	}
	all := [2]uv.Position{uv.Pos(0, -n), uv.Pos(b.Width()-1, b.Height()-1)}
	if x, y := a.Text(all[0], all[1]), b.Text(all[0], all[1]); x != y {
		t.Fatalf("%s: the text is different", what)
	}
}

// The packed lines are to be the same in every way.
func TestScrollback(t *testing.T) {
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			compareScrollback(t, seed)
		})
	}
}

func compareScrollback(t *testing.T, seed uint64) {
	{
		r := rand.New(rand.NewPCG(seed, 1))
		const most = 3000
		a, b := newScreen(80, 24, most), cvt.NewEmulator(80, 24)
		b.SetScrollbackSize(most)
		for step := range 14 {
			what := fmt.Sprint("seed ", seed, " step ", step)
			switch r.IntN(8) {
			case 0:
				cols, rows := 20+r.IntN(150), 5+r.IntN(60)
				a.Resize(cols, rows)
				b.Resize(cols, rows)
			case 1:
				n := r.IntN(b.ScrollbackLen() + 10)
				a.SetScrollOffset(n)
				b.SetScrollOffset(n)
			case 2:
				a.Write([]byte("\x1b[?1049h full screen \x1b[2J"))
				b.Write([]byte("\x1b[?1049h full screen \x1b[2J"))
				if a.Text(uv.Pos(0, -5), uv.Pos(79, 5)) != b.Text(uv.Pos(0, -5), uv.Pos(79, 5)) {
					t.Fatal(what)
				}
				a.Write([]byte("\x1b[?1049l"))
				b.Write([]byte("\x1b[?1049l"))
			case 3:
				if r.IntN(4) == 0 {
					a.Write([]byte("\x1b[3J"))
					b.Write([]byte("\x1b[3J"))
				}
			}
			for range 1 + r.IntN(4) {
				s := []byte(scramble(r, r.IntN(900)))
				a.Write(s)
				b.Write(s)
			}
			if len(a.past) > 0 && a.Emulator.ScrollbackLen() > newest+surplus {
				t.Fatal("nothing was packed")
			}
			sameScreen(t, what, a, b)
			for range 60 {
				p, q := uv.Pos(r.IntN(b.Width()), -r.IntN(b.ScrollbackLen()+1)), uv.Pos(r.IntN(b.Width()), b.Height()-r.IntN(b.ScrollbackLen()+20))
				if x, y := a.Text(p, q), b.Text(p, q); x != y {
					t.Fatalf("%s: %v to %v is %q, not %q", what, p, q, x, y)
				}
			}
			for _, re := range []string{"up", "日本語|10\\.0", "longlong", "^x", "down$"} {
				re := regexp.MustCompile(re)
				if x, y := a.Search(re), b.Search(re); !slices.Equal(x, y) {
					t.Fatalf("%s: %d matches of %s, not %d", what, len(x), re, len(y))
				}
			}
		}
	}
}

// A new connection goes on below what the last one has shown.
func TestCarriedOver(t *testing.T) {
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 7))
		cols, rows, most := 20+r.IntN(120), 3+r.IntN(50), 500+r.IntN(3000)
		a := newScreen(cols, rows, most)
		a.Write([]byte(scramble(r, r.IntN([]int{4, 60, 2500}[seed%3]+1))))
		a.Write([]byte("switch#"))
		if seed%4 == 0 {
			a.Write([]byte("\x1b[5;10r\x1b[?1049h\x1b[31mpager\x1b[?2026h more \x1b]0;broken"))
		}
		a.leave()
		b := newScreen(cols, rows, most)
		if !b.carry(a) {
			t.Fatal("nothing was carried over")
		}
		text := func(s *screen) string {
			return strings.TrimRight(s.Text(uv.Pos(0, -s.ScrollbackLen()), uv.Pos(cols-1, rows-1)), "\n")
		}
		x, y := text(a), text(b)
		if a.gone == b.gone && x != y || !strings.HasSuffix(x, y) || !strings.HasSuffix(y, "switch#") {
			t.Fatalf("seed %d: the text is different:\n%q\n%q", seed, x[max(0, len(x)-300):], y[max(0, len(y)-300):])
		}
		// The same line has the same number, and the same look.
		for line := b.gone; line < b.gone+b.ScrollbackLen()+rows-1; line++ {
			row, was := line-b.gone-b.ScrollbackLen(), line-a.gone-a.ScrollbackLen()
			for col := range cols {
				at := func(s *screen, y int) uv.Cell {
					c := s.CellAt(col, max(y, 0))
					if y < 0 {
						c = s.ScrollbackCellAt(col, s.ScrollbackLen()+y)
					}
					if c == nil || c.Content == "" && c.Width == 1 {
						return uv.EmptyCell
					}
					return *c
				}
				if p, q := at(a, was), at(b, row); !p.Equal(&q) {
					t.Fatalf("seed %d: cell %d of line %d is %+v, not %+v", seed, col, line, q, p)
				}
			}
		}
		if pos := b.CursorPosition(); pos.X != 0 || b.IsAltScreen() || b.ScrollbackLen() > most {
			t.Fatal("the new connection does not begin on a line of its own", pos, b.ScrollbackLen())
		}
		n := b.ScrollbackLen()
		c := newScreen(cols, rows, most)
		if c.carry(b); text(c) != y || c.ScrollbackLen() != n || c.CursorPosition() != b.CursorPosition() {
			t.Fatal("it changes when it is carried over again")
		}
		// A line that was wrapped is still one line.
		c.Resize(cols*2, rows)
		c.Resize(cols, rows)
		if z := text(c); !strings.HasSuffix(z, "switch#") {
			t.Fatal("lost after another width")
		}
	}
	if newScreen(80, 24, 100).carry(newScreen(80, 24, 100)) {
		t.Fatal("there was nothing")
	}
}

func TestScrollbackMemory(t *testing.T) {
	heap := func() float64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return float64(m.HeapAlloc) / 1e6
	}
	before := heap()
	v := newScreen(120, 40, 20000)
	for i := range 30000 {
		fmt.Fprintf(v, "\x1b[32m%08d\x1b[0m GigabitEthernet1/0/%d is up, line protocol is up, %d packets\r\n", i, i%48, i*7919)
	}
	if v.ScrollbackLen() != 20000 {
		t.Error(v.ScrollbackLen())
	}
	if n := heap() - before; n > 25 {
		t.Errorf("20000 lines need %.0f MB", n)
	}
	runtime.KeepAlive(v)
	if v = newScreen(80, 24, 0); true {
		fmt.Fprint(v, strings.Repeat("a\r\n", 3000))
		if v.ScrollbackLen() != 0 {
			t.Error("lines were kept")
		}
	}
}

func BenchmarkOutput(b *testing.B) {
	var s strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&s, "\x1b[32m%08d\x1b[0m GigabitEthernet1/0/%d is up, line protocol is up, %d packets\r\n", i, i%48, i*7919)
	}
	v := newScreen(120, 40, 20000)
	b.SetBytes(int64(s.Len()))
	for b.Loop() {
		v.Write([]byte(s.String()))
	}
}
