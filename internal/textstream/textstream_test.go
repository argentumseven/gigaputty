package textstream

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/rx"
)

func TestCleaning(t *testing.T) {
	for in, want := range map[string]string{
		"plain\r\n":                         "plain",
		"\x1b[1;32mgreen\x1b[0m text\r\n":   "green text",
		"shwo\b\bow ver\r\n":                "show ver",
		"router#abc\b \b\b \b\b \bshow\r\n": "router#show",
		" --More-- \b\b\b\b\b\b\b\b\b\b          \b\b\b\b\b\b\b\b\b\bnext line\r\n": "next line",
		"10%\r50%\r100%\r\n":                           "100%",
		"abcdef\r\x1b[Kxy\r\n":                         "xy",
		"abc\x1b[2D\x1b[P\r\n":                         "ac",
		"abc\x1b[2D\x1b[@X\r\n":                        "aXbc",
		"\x1b]0;title\x07ok\r\n":                       "ok",
		"\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\\r\n": "link",
		"a\tb\r\n":     "a       b",
		"\x1b(Bé✓\r\n": "é✓",
		"x\x1b[?1049hhidden\r\nstuff\x1b[?1049ly\r\n": "xy",
	} {
		// Every split point must give the same result.
		for i := 0; i <= len(in); i++ {
			var got []string
			s := &Stream{OnLine: func(l string) { got = append(got, l) }}
			s.Write([]byte(in[:i]))
			s.Write([]byte(in[i:]))
			if len(got) != 1 || got[0] != want {
				t.Fatalf("%q split at %d: got %q, want %q", in, i, got, want)
			}
		}
	}
}

func TestWait(t *testing.T) {
	s := &Stream{}
	re := func(p string) *rx.Regexp {
		r, err := rx.Compile(p, false)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	s.Write([]byte("old password:\r\nrouter#"))
	at := s.Mark()
	go func() {
		time.Sleep(20 * time.Millisecond)
		s.Write([]byte("show clock\r\n12:00"))
		time.Sleep(20 * time.Millisecond)
		s.Write([]byte(":01\r\nrouter#"))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	m, err := s.Wait(ctx, at, re("password:"), re(`^(\w+)#`))
	if err != nil || m.Index != 1 || m.Groups[1] != "router" || m.Before != "show clock\n12:00:01\n" {
		t.Fatalf("%v %+v", err, m)
	}
	s.Write([]byte("x#"))
	if m, err = s.Wait(ctx, m.Next, re(`.#`)); err != nil || m.Text != "x#" {
		t.Fatalf("continued wait: %v %+v", err, m)
	}
	if err := s.WaitIdle(ctx, 30*time.Millisecond, func(l string) bool { return l == "router#x#" }); err != nil {
		t.Error(err)
	}
	// Nobody sees the blank at the end of a prompt.
	var prompt Stream
	prompt.Write([]byte("Password:  "))
	for p, text := range map[string]string{`word:$`: "word:", `word: +$`: "word:  "} {
		if m, err := prompt.Wait(ctx, Pos{}, re("nope$"), re(p)); err != nil || m.Text != text {
			t.Errorf("%s: %v %+v", p, err, m)
		}
	}
	short, cancel2 := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel2()
	if _, err := s.Wait(short, s.Mark(), re("nope")); err == nil {
		t.Error("no timeout")
	}
	if got := s.Tail(2); got != "12:00:01\nrouter#x#" {
		t.Errorf("%q", got)
	}
	for range maxLines + 5000 {
		s.Write([]byte("l\n"))
	}
	if n := len(s.lines); n > maxLines+1000 {
		t.Errorf("%d lines kept", n)
	}
	if m, err := s.Wait(ctx, Pos{}, re("^l$")); err != nil || m.Text != "l" {
		t.Error("wait from a dropped position failed")
	}
}

func TestExact(t *testing.T) {
	var s Stream
	s.Write([]byte("sw# "))
	p := s.Cursor()
	s.Write([]byte(" description \r\nmessage\r\nuplink  \r\n 1"))
	if got := s.Exact(p); got != " description \nmessage\nuplink  \n 1" {
		t.Errorf("%q", got)
	}
	if got := s.Since(p); got != " description\nmessage\nuplink\n 1" {
		t.Errorf("%q", got)
	}
	// Only a blank has come, and then a message.
	var b Stream
	b.Write([]byte("sw# "))
	p = b.Cursor()
	b.Write([]byte("  \r\nmessage\r\n"))
	if got := b.Exact(p); got != "  \nmessage\n" {
		t.Errorf("%q", got)
	}
	// More lines than are remembered.
	var c Stream
	p = c.Cursor()
	c.Write([]byte(strings.Repeat("a \r\n", 100)))
	if got := c.Exact(p); got != strings.Repeat("a\n", 36)+strings.Repeat("a \n", 64) {
		t.Errorf("%q", got)
	}
}

func TestLinesAndDrop(t *testing.T) {
	var s Stream
	s.Write([]byte("one\r\ntwo\r\nthr"))
	first, lines, oldest := s.Lines(1)
	if first != 1 || len(lines) != 1 || lines[0].Text != "two" || lines[0].At == 0 || oldest != 0 {
		t.Error(first, lines, oldest)
	}
	line, quiet, more := s.Next()
	if line != "thr" || quiet > time.Second {
		t.Errorf("%q %v", line, quiet)
	}
	s.Write([]byte("ee\b\b \b"))
	select {
	case <-more:
	case <-time.After(time.Second):
		t.Error("nobody said that there is more")
	}
	if c, m := s.Cursor(), s.Mark(); c.Line != 2 || c.Col != 3 || m.Col != 5 {
		t.Error(c, m) // it goes back by two, and forward and back by one
	}
	s.Drop()
	if first, lines, oldest := s.Lines(0); len(lines) != 0 || first != oldest || first < 2 || s.Current() != "" && strings.Contains(s.Current(), "one") {
		t.Error(first, lines, oldest)
	}
}

func TestNegativeColumn(t *testing.T) {
	var s Stream
	s.Write([]byte("example"))
	if got := s.Since(Pos{0, -1}); got != "example" {
		t.Fatal(got)
	}
}

// A device can insert blanks again and again.
func TestInsertLimit(t *testing.T) {
	s := &Stream{}
	s.Write([]byte("ab\x1b[D\x1b[2@"))
	if got := s.Current(); got != "a  b" {
		t.Errorf("%q", got)
	}
	start := time.Now()
	s.Write([]byte(strings.Repeat("\x1b[1000@", 20_000)))
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v", took)
	}
	if n := len(s.line); n > maxLine {
		t.Errorf("%d characters in a line", n)
	}
}
