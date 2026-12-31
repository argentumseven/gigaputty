package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
)

func configuration(n int) (out []string) {
	out = append(out, "conf t")
	for i := range n {
		out = append(out, fmt.Sprintf("interface GigabitEthernet1/0/%d", i+1), fmt.Sprintf(" description uplink %d to the core, port %d", i, i*3), " no shutdown")
	}
	return append(out, "end")
}

// said is for use within wait, which holds the lock.
func (w *window) said(text string) bool {
	return slices.ContainsFunc(w.told, func(s string) bool { return strings.Contains(s, text) })
}

// A slow console with little room gets everything, a certificate too, while all
// at once loses much.
func TestPasteOnAConsole(t *testing.T) {
	start := func(t *testing.T, c *console, s model.Session) (*App, *window, string) {
		a, w := open(t)
		id := connect(t, a, w, s)
		w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
		return a, w, id
	}
	// 64 characters of room, and 30 ms for a command, on a line of 115200.
	slow := func() *console { return &console{baud: 115200, room: 64, work: 30 * time.Millisecond} }
	config := configuration(12)
	cert := append(append([]string{"conf t", "crypto ca certificate chain"}, fakeCertificate(20)...), "quit", "end", "show clock")

	t.Run("all at once loses something", func(t *testing.T) {
		t.Parallel()
		c := slow()
		a, w, id := start(t, c, c.serial(t))
		if err := a.Paste(id, strings.Join(config, "\n")+"\n", false, paceFast); err != nil {
			t.Fatal(err)
		}
		w.finished("Paste")
		time.Sleep(time.Second)
		if c.mu.Lock(); c.lost == 0 {
			t.Error("the device is too good for this test")
		}
		c.mu.Unlock()
	})
	for name, text := range map[string][]string{"configuration": config, "certificate": cert} {
		for _, kind := range []string{"serial", "telnet"} {
			t.Run(name+" "+kind, func(t *testing.T) {
				t.Parallel()
				c := slow()
				s := c.serial
				if kind == "telnet" {
					s = c.telnet
				}
				a, w, id := start(t, c, s(t))
				begun := time.Now()
				if err := a.Paste(id, strings.Join(text, "\r\n")+"\r\n", false, ""); err != nil {
					t.Fatal(err)
				}
				if j := w.finished("Paste"); j.State != "done" {
					t.Fatalf("%s: %s", j.State, j.Error)
				}
				w.wait("the last line", func() bool { return len(c.lines()) == len(text) })
				if got := c.lines(); !slices.Equal(got, text) || c.lost != 0 {
					t.Fatalf("%d lost\n%s", c.lost, strings.Join(got, "\n"))
				}
				w.wait("the report", func() bool { return w.said(fmt.Sprintf("All %d lines came back as they were sent", len(text))) })
				t.Logf("%s: %d lines in %v", name, len(text), time.Since(begun).Round(time.Millisecond))
			})
		}
	}
	t.Run("messages in between", func(t *testing.T) {
		t.Parallel()
		c := slow()
		a, w, id := start(t, c, c.telnet(t))
		stop := make(chan bool)
		go func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(37 * time.Millisecond):
					c.message()
				}
			}
		}()
		a.Paste(id, strings.Join(config, "\n")+"\n", false, "")
		j := w.finished("Paste")
		close(stop)
		w.wait("the last line", func() bool { return len(c.lines()) == len(config) })
		if got := c.lines(); j.State != "done" || !slices.Equal(got, config) {
			t.Fatalf("%s %s\n%s", j.State, j.Error, strings.Join(got, "\n"))
		}
	})
	t.Run("a command that takes long", func(t *testing.T) {
		t.Parallel()
		c := slow()
		a, w, id := start(t, c, c.telnet(t))
		text := []string{"conf t", "hostname sw-01", "end", "write memory", "show clock", "show version"}
		a.Paste(id, strings.Join(text, "\n")+"\n", false, "")
		w.wait("the command", func() bool { return len(c.lines()) == 4 })
		j := w.finished("Paste")
		// Best effort finishes after writing the last Enter. The device may
		// still be reading it, just as in the other console cases above.
		if j.State == "done" {
			w.wait("the last line", func() bool { return len(c.lines()) >= len(text) })
		}
		if got := c.lines(); j.State != "done" || !slices.Equal(got, text) || len(w.questions()) != 0 {
			t.Errorf("%s %s %q %v", j.State, j.Error, got, w.questions())
		}
	})
	t.Run("a single long line", func(t *testing.T) {
		t.Parallel()
		c := slow()
		a, w, id := start(t, c, c.telnet(t))
		long := "description " + strings.Repeat("0123456789", 60)
		a.Paste(id, long+"\n", false, "")
		w.wait("the line", func() bool { return len(c.lines()) == 1 })
		if got := c.lines(); got[0] != long || c.lost != 0 {
			t.Errorf("%d lost: %q", c.lost, got)
		}
	})
	t.Run("keys do not get in between", func(t *testing.T) {
		t.Parallel()
		c := slow()
		a, w, id := start(t, c, c.telnet(t))
		a.Paste(id, strings.Join(config, "\n")+"\n", false, "")
		w.wait("the first lines", func() bool { return len(c.lines()) > 4 })
		a.Input(id, "xyz")
		w.wait("the hint", func() bool { return w.said("keys do not get through") })
		w.wait("more lines", func() bool { return len(c.lines()) > 9 })
		a.Input(id, "\x03")
		if j := w.finished("Paste"); j.State != "stopped" {
			t.Error(j.State)
		}
		time.Sleep(200 * time.Millisecond) // the device is still at the last one
		n := len(c.lines())
		if got := c.lines(); n >= len(config) || !slices.Equal(got, config[:n]) {
			t.Errorf("%q", got)
		}
		w.wait("where it stopped", func() bool { return w.said(fmt.Sprintf("Stopped after %d of %d lines", n, len(config))) })
		a.Input(id, "abc")
		w.wait("keys again", func() bool { return strings.HasSuffix(w.text(id), "abc") })
	})
}

// A line that has not arrived whole is not sent off before somebody has seen it.
func TestPasteGoesWrong(t *testing.T) {
	config := configuration(4)
	for _, how := range []string{"again", "on", "stop"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			a, w := open(t)
			w.says("wrong-line", how)
			c := &console{eat: 100} // one character is gone, whatever one does
			id := connect(t, a, w, c.telnet(t))
			w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
			a.Paste(id, strings.Join(config, "\n")+"\n", false, "")
			j := w.finished("Paste")
			if how != "stop" { // the last line can still be on its way
				w.wait("the last line", func() bool { return len(c.lines()) == len(config) })
			}
			got := c.lines()
			at := slices.IndexFunc(config, func(l string) bool { return !slices.Contains(got, l) })
			switch how {
			case "again":
				if j.State != "done" || !slices.Equal(got, config) {
					t.Errorf("%s %s\n%s", j.State, j.Error, strings.Join(got, "\n"))
				}
			case "on":
				if j.State != "done" || len(got) != len(config) || at < 0 || len(got[at]) != len(config[at])-1 {
					t.Errorf("%s %s\n%s", j.State, j.Error, strings.Join(got, "\n"))
				}
			case "stop":
				if j.State != "stopped" || at != len(got) || at == 0 {
					t.Errorf("%s %s\n%s", j.State, j.Error, strings.Join(got, "\n"))
				}
			}
			w.mu.Lock()
			told := strings.Join(w.told, "\n")
			w.mu.Unlock()
			if strings.Contains(told, "came back as they were sent") != (how == "again") || how == "on" && !strings.Contains(told, "One of them had not come back whole") {
				t.Error(told)
			}
			if q := w.questions(); len(q) != 1 {
				t.Errorf("%q", q)
			}
		})
	}
}

// The usual speed of a console, with a device that is slow as well.
func TestPasteAt9600(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	c := &console{baud: 9600, room: 32, work: 60 * time.Millisecond}
	id := connect(t, a, w, c.serial(t))
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
	text := append(append([]string{"conf t", "crypto ca certificate chain"}, fakeCertificate(26)...), "quit", "end")
	begun := time.Now()
	a.Paste(id, strings.Join(text, "\n")+"\n", false, "")
	w.wait("half of it", func() bool { return len(c.lines()) > len(text)/2 })
	if j := w.finished("Paste"); j.State != "done" {
		t.Fatal(j.State, j.Error)
	}
	w.wait("all", func() bool { return len(c.lines()) == len(text) })
	if got := c.lines(); !slices.Equal(got, text) || c.lost != 0 {
		t.Errorf("%d lost, %q", c.lost, got)
	}
	n := len(strings.Join(text, "\n"))
	took := time.Since(begun)
	t.Logf("%d characters in %v, the line needs %v", n, took.Round(time.Millisecond), (time.Duration(n) * time.Second / 960).Round(time.Millisecond))
}

// A real shell, as on the console of a Linux server: a file is written whole.
func TestPasteIntoAShell(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	s := shell(t)
	s.Terminal.Pace = paceEcho
	id := connect(t, a, w, s)
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01# ") })
	file := filepath.Join(t.TempDir(), "cert.pem")
	cert := strings.Join(fakeCertificate(40), "\n") + "\n"
	text := "cat > " + file + " <<'EOF'\n" + cert + "EOF\nif true; then\n\techo a$((40+2))\nfi\nsleep 1.3\nprintf 'secret: '; read -rs x\nHunter2\necho \"<$x>\"\n"
	a.Paste(id, text, false, "")
	if j := w.finished("Paste"); j.State != "done" {
		t.Fatalf("%s %s\n%s\n%v", j.State, j.Error, w.text(id), w.questions())
	}
	w.wait("the last line", func() bool { return strings.Contains(w.text(id), "<Hunter2>") })
	if got, err := os.ReadFile(file); err != nil || string(got) != cert {
		t.Errorf("%v\n%s", err, got)
	}
	if !strings.Contains(w.text(id), "a42") {
		t.Error("the commands after it did not run")
	}
}

// A device that shows nothing gets it slowly, and nobody says that it arrived.
func TestPasteWithoutEcho(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	w.says("wrong-line", "on") // explicitly allow unverified delivery
	c := &console{baud: 115200, room: 64, mute: true}
	id := connect(t, a, w, c.telnet(t))
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
	text := fakeCertificate(5)
	a.Paste(id, strings.Join(text, "\n")+"\n", false, "")
	if j := w.finished("Paste"); j.State != "done" {
		t.Fatal(j.State, j.Error)
	}
	w.wait("all", func() bool { return len(c.lines()) == len(text) })
	if got := c.lines(); !slices.Equal(got, text) {
		t.Errorf("%q", got)
	}
	w.wait("the report", func() bool { return w.said("nobody knows whether they arrived whole") })
}

func TestPace(t *testing.T) {
	a, _ := open(t)
	many := "a\rb\r"
	for _, x := range []struct {
		s    model.Session
		text string
		want string
	}{
		{model.Session{Protocol: "serial"}, many, paceEcho},
		{model.Session{Protocol: "serial"}, "show clock\r", paceFast},
		{model.Session{Protocol: "serial", Terminal: model.TerminalOptions{Pace: paceEcho}}, "show clock\r", paceEcho},
		{model.Session{Protocol: "serial"}, strings.Repeat("x", 100), paceEcho},
		{model.Session{Protocol: "telnet", Port: 23}, many, paceFast},
		{model.Session{Protocol: "telnet", Port: 2003}, many, paceEcho},
		{model.Session{Protocol: "ssh", Port: 22}, many, paceFast},
		{model.Session{Protocol: "ssh", Terminal: model.TerminalOptions{Pace: paceEcho}}, many, paceEcho},
		{model.Session{Protocol: "serial", Terminal: model.TerminalOptions{Pace: paceFast}}, many, paceFast},
		{model.Session{Protocol: "serial", Terminal: model.TerminalOptions{LineDelayMs: 50}}, many, paceFixed},
		{model.Session{Protocol: "serial", Terminal: model.TerminalOptions{LineDelayMs: 50, Pace: paceEcho}}, many, paceEcho},
	} {
		tab := &Tab{app: a, session: x.s, term: x.s.Terminal}
		if got := tab.pace(x.text); got != x.want {
			t.Errorf("%+v %q: %s", x.s, x.text, got)
		}
	}
	for text, want := range map[string]bool{
		"\r\nsw-01 con0 is now available\r\n\r\nPress RETURN to get started.\r\n": true,
		"Ubuntu 24.04.1 LTS web-01 ttyS0\r\n\r\nweb-01 login: ":                   true,
		"srx-1 (ttyu0)\r\n\r\nlogin: ":                                            true,
		"$ dmesg | grep tty\r\n[ 0.1] printk: console [ttyS0] enabled\r\n$ ":      false,
		"RP/0/RP0/CPU0:xr-1#": false,
	} {
		tab := &Tab{app: a, session: model.Session{Protocol: "ssh"}}
		tab.stream.Write([]byte(text))
		if tab.console() != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
	tab := &Tab{app: a, session: model.Session{Protocol: "serial", Serial: model.SerialOptions{Baud: 9600}}}
	if d := tab.wire(); d != time.Second/960 {
		t.Error(d)
	}
}

func TestTakesText(t *testing.T) {
	for _, x := range []struct {
		now, answer, next string
		want              bool
	}{
		{"crypto pki authenticate LAB", "\r\nEnter the base 64 encoded certificate.\r\nEnd with a blank line or the word \"quit\" on a line by itself\r\n\r\n", "abc", true},
		{"banner motd #", "Enter TEXT message.  End with the character '#'.\r\n", "Keep out", true},
		{"load merge terminal", "[Type ^D at a new line to end input]\r\n", "system {", true},
		{"cat > /tmp/x", "", "hello", true},
		{"cat", "", "hello", true},
		{"openssl x509 -text", "", "-----BEGIN CERTIFICATE-----", true},
		{" certificate ca 01", "", "  30820377 3082025F A0030201 02020402 0000B930", true},
		{"cat /etc/hosts", "", "ls", false},
		{"write memory", "Building configuration...\r\n", "show clock", false},
		{"sleep 5", "", "echo done", false},
		{"apt-get update", "Hit:1 http://archive.example InRelease\r\n", "apt-get install -y tcpdump", false},
	} {
		tab := &Tab{}
		s := &sender{t: tab, now: x.now, next: x.next}
		tab.stream.Write([]byte("# " + x.now))
		pos := tab.stream.Mark()
		tab.stream.Write([]byte("\r\n" + x.answer))
		if got := s.takesText(pos); got != x.want {
			t.Errorf("%q: %v", x.now, got)
		}
	}
	for line, want := range map[string]bool{"Destination filename [startup-config]?": true, "Password:": true, "Proceed with reload? [confirm]": true, "Are you sure (y/n)": true, "ftp>": true, "!!!!!!!!": false, "Working...": false, "Generating keys": false, "Copied 45%": false} {
		if waitsFor(line) != want {
			t.Error(line)
		}
	}
}

func TestStrictPasteWithholdsEnter(t *testing.T) {
	for _, c := range []*console{{eat: 5}, {mute: true}} {
		a, w := open(t)
		id := connect(t, a, w, c.telnet(t))
		w.wait("prompt", func() bool { return strings.HasSuffix(w.text(id), "sw-01#") })
		if err := a.Paste(id, strings.Repeat("a", 95)+"end of line 123\n", false, paceStrict); err != nil {
			t.Fatal(err)
		}
		if j := w.finished("Paste"); j.State != "stopped" || len(c.lines()) != 0 || len(w.questions()) != 1 {
			t.Fatalf("unverified submission: %+v, %d lines", j, len(c.lines()))
		}
	}
}

func TestStrictBareEnter(t *testing.T) {
	a, w := open(t)
	c := &console{}
	id := connect(t, a, w, c.telnet(t))
	w.wait("prompt", func() bool { return strings.HasSuffix(w.text(id), "sw-01#") })
	if err := a.Input(id, "unfinished"); err != nil {
		t.Fatal(err)
	}
	w.wait("partial input", func() bool { return strings.HasSuffix(w.text(id), "unfinished") })
	if err := a.Paste(id, "\n", false, paceStrict); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("Paste"); j.State != "stopped" || len(c.lines()) != 0 || len(w.questions()) != 1 {
		t.Fatalf("submitted pending input: %+v", j)
	}
}

// A device log can interrupt an echo just after a space, before the sender
// has finished typing the line. Losing that space stalls the next chunk.
func TestIntermediateEchoInterruptedAfterSpace(t *testing.T) {
	const sent = " description uplink 3 to the cor" // two 16-byte writes
	const message = "\r\n*Mar  1 00:12:01.003: %LINK-3-UPDOWN: Interface Gi1/0/3, changed state to down\r\n"
	for _, strict := range []bool{false, true} {
		tab := &Tab{}
		s := sender{t: tab, strict: strict, most: mostOut}
		tab.stream.Write([]byte("sw-01(config-if)#"))
		from := tab.stream.Cursor()
		tab.stream.Write([]byte(" description " + message + "uplink 3 to the cor"))
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := s.back(ctx, from, sent, false)
		cancel()
		if err != nil {
			t.Fatalf("strict %v: failed to recognize intermediate echo: %v", strict, err)
		}
		const rest = "e, port 9"
		tab.stream.Write([]byte(rest))
		if !s.whole(from, sent+rest) || s.whole(from, sent+"e, port 8") {
			t.Fatal("final echo must still match the complete command")
		}
	}
}

func TestCompleteEcho(t *testing.T) {
	for _, strict := range []bool{false, true} {
		tab := &Tab{cols: 20}
		s := sender{t: tab, strict: strict}
		tab.stream.Write([]byte("same suffix# "))
		p := tab.stream.Cursor()
		if s.whole(p, "suffix# ") || s.whole(p, "\t") {
			t.Fatal("trusted stale output")
		}
		tab.stream.Write([]byte("lost prefix 123456789012"))
		if s.whole(p, "different prefix 123456789012") {
			t.Fatal("accepted suffix")
		}
		p = tab.stream.Cursor()
		tab.stream.Write([]byte("é界\r\nsecond"))
		if !s.whole(p, "é界second") {
			t.Fatal("lost wrapped Unicode")
		}
	}
}

func TestBracketedPasteEnter(t *testing.T) {
	a, w := open(t)
	c := &console{}
	id := connect(t, a, w, c.telnet(t))
	tab, _ := a.tab(id)
	g := tab.info().Generation
	w.wait("prompt", func() bool { return strings.HasSuffix(w.text(id), "sw-01#") })
	if err := a.PasteInputAt(id, g, "show ", true, false, paceFast, "insert"); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("Paste"); j.State != "done" {
		t.Fatal(j.Error)
	}
	if err := a.PasteInputAt(id, g, "clock", true, true, paceFast, "submit"); err != nil {
		t.Fatal(err)
	}
	w.wait("Enter after the second paste", func() bool { return len(c.lines()) > 0 })
	want := "\x1b[200~show \x1b[201~\x1b[200~clock\x1b[201~"
	if got := c.lines(); !slices.Equal(got, []string{want}) {
		t.Fatalf("wrong bracketed paste or misplaced Enter: %q", got)
	}
}

func TestPasteGenerationAndOutcome(t *testing.T) {
	a, w := open(t)
	id := connect(t, a, w, shell(t))
	tab, _ := a.tab(id)
	g := tab.info().Generation
	if err := a.PasteAt(id, g+1, "wrong\n", false, paceFast, "old"); err == nil {
		t.Fatal("stale paste accepted")
	}
	if err := a.PasteAt(id, g, "echo hello\n", false, paceFixed, "this"); err != nil {
		t.Fatal(err)
	}
	w.wait("unverified submission", func() bool {
		return slices.ContainsFunc(w.jobs, func(j job) bool {
			return j.Operation == "this" && j.State == "done" && j.Submitted == 1 && j.Delivery == "unverified"
		})
	})
}

func TestBroadcastMacroGeneration(t *testing.T) {
	a, w := open(t)
	one, two := connect(t, a, w, shell(t)), connect(t, a, w, shell(t))
	targets := []MacroTarget{{Tab: one, Generation: 1, Operation: "one"}, {Tab: two, Generation: 99, Operation: "two"}}
	if err := a.RunMacroAt(targets, "Check", "echo stale\r", ""); err == nil {
		t.Fatal("reconnected target")
	}
	targets[1].Generation = 1
	if err := a.RunMacroAt(targets, "Check", "echo fresh\r", ""); err != nil {
		t.Fatal(err)
	}
	w.wait("both deliveries", func() bool {
		for _, dest := range targets {
			if !slices.ContainsFunc(w.jobs, func(j job) bool { return j.Operation == dest.Operation && j.State == "done" && j.Done == 1 }) {
				return false
			}
		}
		return true
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	if strings.Contains(w.text(one), "stale") {
		t.Error("sent a partial batch")
	}
}

// Fixed pauses: keys stay out of the text, Ctrl+C stops it, and the count is right.
func TestFixedPaste(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	c := &console{baud: 115200, room: 4000}
	id := connect(t, a, w, c.telnet(t))
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
	text := configuration(20)
	a.Paste(id, strings.Join(text, "\n")+"\n", false, paceFixed)
	w.wait("some lines and their count", func() bool {
		return slices.ContainsFunc(w.jobs, func(j job) bool {
			return j.Name == "Paste" && j.State == "running" && j.Done > 3 && j.Size == int64(len(text))
		})
	})
	a.Input(id, "x")
	w.wait("the word about keys", func() bool { return w.said("keys do not get through") })
	a.Input(id, "\x03")
	j := w.finished("Paste")
	// The sender can stop before the console processes the last line.
	// Wait for the next command on the same connection before counting.
	if err := a.Input(id, "show clock\r"); err != nil {
		t.Fatal(err)
	}
	var got []string
	w.wait("keys afterwards", func() bool {
		got = c.lines()
		return len(got) > 0 && got[len(got)-1] == "show clock"
	})
	got = got[:len(got)-1]
	if j.State != "stopped" || j.Submitted != len(got) || len(got) < 4 || len(got) >= len(text) || !slices.Equal(got, text[:len(got)]) {
		t.Fatalf("%s, %d submitted, %q", j.State, j.Submitted, got)
	}
	w.wait("the word about stopping", func() bool { return w.said(fmt.Sprintf("Stopped after %d of %d lines", len(got), len(text))) })
}
