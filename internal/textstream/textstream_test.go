package textstream

import (
	"context"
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
