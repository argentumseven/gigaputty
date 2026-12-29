package textstream

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/rx"
)

// slow is the plain way to find something: look at everything each time.
func (s *Stream) slow(p Pos, res []*rx.Regexp) *Match {
	lines := s.from(p)
	for i, line := range lines {
		for k, re := range res {
			l := line
			g, end := re.Find(l)
			if g == nil && i == len(lines)-1 {
				l = strings.TrimRight(l, " ")
				g, end = re.Find(l)
			}
			if g == nil {
				continue
			}
			before := append(append([]string(nil), lines[:i]...), strings.TrimSuffix(l[:end], g[0]))
			next := Pos{Line: max(p.Line, s.base) + i, Col: utf8.RuneCountInString(l[:end])}
			if i == 0 && p.Line >= s.base {
				next.Col += p.Col
			}
			return &Match{Index: k, Text: g[0], Groups: g, Before: strings.Join(before, "\n"), Next: next}
		}
	}
	return nil
}

// Looking only at what is new finds the same as looking at everything.
func TestFindOnlyNew(t *testing.T) {
	var res []*rx.Regexp
	for _, p := range []string{`sw\d#$`, `(ü+)x`, `^done`} {
		re, err := rx.Compile(p, true)
		if err != nil {
			t.Fatal(err)
		}
		res = append(res, re)
	}
	parts := []string{"a", "ü", "üx", "x", " ", "  ", "\r", "\n", "\r\n", "\r\n", "sw", "1", "#", "# ", "done", "\b", "\x1b[K", "\x1b[2D", "text"}
	found := 0
	for seed := range int64(3000) {
		r := rand.New(rand.NewSource(seed))
		var s Stream
		for range r.Intn(6) {
			s.Write([]byte(parts[r.Intn(len(parts))]))
		}
		p, seen := s.Cursor(), 0
		if r.Intn(4) == 0 {
			p = Pos{}
		}
		for step := range 40 {
			var got *Match
			want := s.slow(p, res)
			got, seen = s.find(p, seen, res)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d, step %d:\n%+v\n%+v", seed, step, got, want)
			}
			if want != nil {
				found++
				p, seen = want.Next, 0
				continue
			}
			for range 1 + r.Intn(3) {
				s.Write([]byte(parts[r.Intn(len(parts))]))
			}
			if r.Intn(25) == 0 {
				s.Drop()
			}
		}
	}
	if found < 1000 {
		t.Error("found only", found)
	}
}

// Four times the output takes about four times as long, not sixteen.
func TestLongWait(t *testing.T) {
	re, _ := rx.Compile(`^sw-01#\s*$`, true)
	chunk := []byte(strings.Repeat(strings.Repeat("interface is up ", 4)+"\r\n", 16))
	took := func(lines int) time.Duration {
		best := time.Hour
		for range 3 {
			var s Stream
			seen := 0
			begin := time.Now()
			for range lines / 16 {
				s.Write(chunk)
				_, seen = s.find(Pos{}, seen, []*rx.Regexp{re})
			}
			best = min(best, time.Since(begin))
		}
		return best
	}
	small, large := took(4000), took(16000)
	t.Log(small, large)
	if large > 10*small+20*time.Millisecond {
		t.Error("the time grows faster than the output:", small, large)
	}
	var s Stream
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		for i := range 100 {
			s.Write([]byte(fmt.Sprintf("line %d\r\n", i)))
		}
		s.Write([]byte("sw-01# "))
	}()
	if m, err := s.Wait(ctx, Pos{}, re); err != nil || !strings.HasPrefix(m.Before, "line 0\nline 1\n") || !strings.HasSuffix(m.Before, "line 99\n") {
		t.Errorf("%+v %v", m, err)
	}
}

// A server that only moves the cursor cannot make a line of any length.
func TestCursorStays(t *testing.T) {
	for _, move := range []string{"\x1b[99999G", "\x1b[99999C", "\x1b[99999B"} {
		var s Stream
		s.Resize(80)
		s.Write([]byte("x" + strings.Repeat(move, 50)))
		if s.col > 2*maxLine {
			t.Errorf("%q leads to column %d", move, s.col)
		}
	}
}
