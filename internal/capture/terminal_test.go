package capture

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// device answers like one, page by page.
type device struct {
	t      *Terminal
	prompt string
	pages  []string // what comes after each key for the next page
	at     int
	got    strings.Builder
	line   string
	answer map[string]func()
}

func (d *device) send(s string) error {
	d.got.WriteString(s)
	go func() {
		for _, r := range s {
			if d.at < len(d.pages) && (r == ' ' || r == 'y' || r == 'q') && d.line == "" {
				p := d.pages[d.at]
				d.at++
				d.write(p)
				continue
			}
			if r != '\r' {
				d.line += string(r)
				d.write(string(r))
				continue
			}
			cmd := d.line
			d.line = ""
			d.write("\r\n")
			if f := d.answer[cmd]; f != nil {
				f()
			} else if cmd == "" {
				d.write(d.prompt)
			}
		}
	}()
	return nil
}

// write sends in small pieces, as a slow line does.
func (d *device) write(s string) {
	for len(s) > 0 {
		n := min(len(s), 7)
		d.t.Write([]byte(s[:n]))
		s = s[n:]
	}
}

func connect(prompt string) *device {
	t := &Terminal{Settle: 40 * time.Millisecond, Patience: 400 * time.Millisecond}
	d := &device{t: t, prompt: prompt, answer: map[string]func(){}}
	t.Send = d.send
	return d
}

func TestPages(t *testing.T) {
	config := []string{}
	for i := range 30 {
		config = append(config, fmt.Sprintf("interface Gi1/0/%d", i), " description to the hall", "  trailing blank ", "!", "")
	}
	config = append(config, "banner motd ^C --More-- is no question here ^C", "end")
	for name, x := range map[string]struct{ ask, wipe string }{
		"ios":      {" --More-- ", "\b\b\b\b\b\b\b\b\b        \b\b\b\b\b\b\b\b\b"},
		"asa":      {"<--- More --->", "\r              \r"},
		"junos":    {"---(more 45%)---", "\r                                        \r"},
		"huawei":   {"  ---- More ----", "\x1b[42D                                          \x1b[42D"},
		"procurve": {"-- MORE --, next page: Space, next line: Enter, quit: Control-C", "\r\x1b[K"},
		"nokia":    {"Press any key to continue (Q to quit)", "\r                                      \r"},
		"plain":    {"--More--", "\r\n"},
		"eos":      {"\x1b[7m--More--\x1b[27m", "\r\x1b[K"},
		"smb":      {"More: <space>,  Quit: q or CTRL+Z, One line: <return> ", "\r                                                           \r"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := connect("sw-1#")
			var pages []string
			for i := 0; i < len(config); i += 24 {
				p := strings.Join(config[i:min(i+24, len(config))], "\r\n") + "\r\n"
				if i > 0 {
					p = x.wipe + p
				}
				if i+24 < len(config) {
					p += x.ask
				} else {
					p += "\r\n" + d.prompt
				}
				pages = append(pages, p)
			}
			d.pages = pages[1:]
			d.answer["show running-config"] = func() { d.write(pages[0]) }
			go d.write("\r\nHello\r\n\r\n" + d.prompt)
			prompt, err := d.t.Prompt(t.Context())
			if err != nil || prompt != "sw-1#" {
				t.Fatal(prompt, err)
			}
			got, err := d.t.Run(t.Context(), prompt, "show running-config")
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.Join(config, "\n") + "\n"; got != want {
				a, b := strings.Split(got, "\n"), strings.Split(want, "\n")
				for i := range min(len(a), len(b)) {
					if a[i] != b[i] {
						t.Fatalf("line %d: %q, want %q", i+1, a[i], b[i])
					}
				}
				t.Fatalf("%d lines, want %d", len(a), len(b))
			}
			if n := strings.Count(d.got.String(), " "); n != 1+len(pages)-1 {
				t.Errorf("asked for %d pages, there are %d", n-1, len(pages)-1)
			}
		})
	}
}

func TestPrompts(t *testing.T) {
	d := connect("sw-1#")
	n := 0
	d.answer[""] = func() { n++; d.write(fmt.Sprintf("[02:00:%02d] admin@fw%d> ", n, 1)) }
	d.answer["show"] = func() { d.write("config system global\r\n    set hostname \"fw\"\r\nend\r\n[02:01:07] admin@fw1> ") }
	go d.write("Press any key to continue")
	p, err := d.t.Prompt(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.t.Run(t.Context(), p, "show")
	if err != nil || got != "config system global\n    set hostname \"fw\"\nend\n" {
		t.Errorf("%q %v", got, err)
	}
}

func TestRefused(t *testing.T) {
	for _, x := range []struct{ answer, want string }{
		{"            ^\r\n% Invalid input detected at '^' marker.\r\n\r\n", "% Invalid input detected at '^' marker."},
		{"% Authorization failed.\r\n", "% Authorization failed."},
		{"error: syntax error, expecting <command>\r\n", "error: syntax error, expecting <command>"},
		{"unknown command: show\r\n", "unknown command: show"},
		{"\r\n", "it answered nothing"},
		{"-bash: show: command not found\r\n", "-bash: show: command not found"},
	} {
		d := connect("sw-1>")
		d.answer["show running-config"] = func() { d.write(x.answer + d.prompt) }
		_, err := d.t.Run(t.Context(), "sw-1>", "show running-config")
		var r Refused
		if !errors.As(err, &r) || r.Answer != x.want {
			t.Errorf("%q: %v", x.answer, err)
		}
	}
}

func TestBreaksOff(t *testing.T) {
	d := connect("sw-1#")
	d.answer["show running-config"] = func() {
		d.write("version 17.9\r\nhostname sw-1\r\ninterf")
		d.t.Close(nil)
	}
	if got, err := d.t.Run(t.Context(), "sw-1#", "show running-config"); err == nil || !strings.Contains(err.Error(), "ended before") {
		t.Errorf("%q %v", got, err)
	}
	d = connect("sw-1#")
	d.answer["show running-config"] = func() { d.write("version 17.9\r\nhostname sw-1\r\ninterf") }
	if got, err := d.t.Run(t.Context(), "sw-1#", "show running-config"); err == nil || !strings.Contains(err.Error(), `"interf"`) {
		t.Errorf("%q %v", got, err)
	}
	d = connect("sw-1#")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := d.t.Run(ctx, "sw-1#", "show running-config"); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}

func TestBytesStay(t *testing.T) {
	d := connect("#")
	want := "banner ^C caf\xe9 ü \t tab ^C\n"
	d.answer["show run"] = func() { d.write(strings.ReplaceAll(want, "\n", "\r\n") + "#") }
	got, err := d.t.Run(t.Context(), "#", "show run")
	if err != nil || got != want {
		t.Errorf("%q %v", got, err)
	}
}

// A device that only moves the cursor cannot make a line of any length.
func TestCursorStays(t *testing.T) {
	var c Terminal
	c.Write([]byte(strings.Repeat("\x1b[1000C", 5000)))
	if c.col > maxLine {
		t.Errorf("column %d", c.col)
	}
	c.Write([]byte("x"))
	if len(c.line) > maxLine {
		t.Errorf("a line of %d", len(c.line))
	}
}
