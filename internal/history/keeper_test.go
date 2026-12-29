package history

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// feed gives the output to a Keeper in parts of step lines, of which only the
// last ones stay in memory.
func feed(k *Keeper, lines []Line, spots []Spot, step, memory int) (base int) {
	for n := step; ; n += step {
		n = min(n, len(lines))
		base = max(0, n-memory)
		from := max(k.From(), base)
		var there []Spot
		for _, s := range spots {
			if s.Line < n {
				there = append(there, s)
			}
		}
		k.Take(from, lines[from:n], there, "", 0, base, false)
		if n == len(lines) {
			return base
		}
	}
}

func texts(list []Typed) (out []string) {
	for _, e := range list {
		out = append(out, fmt.Sprint(show(e), e.Known, e.At, e.Shell))
	}
	return out
}

// In whatever parts the output comes, the commands are the same as when all of
// it is read at once, also when most of it is gone from memory.
func TestKeeper(t *testing.T) {
	for _, x := range transcripts {
		t.Run(x.name, func(t *testing.T) {
			lines, spots, now := transcript(x.text)
			want := Window(lines, spots, now, 0)
			for step := 1; step < len(lines)+2; step++ {
				for _, memory := range []int{8 + step, 1000} {
					var k Keeper
					base := feed(&k, lines, spots, step, memory)
					got := k.All(base, lines[base:], spots, now, 0)
					kept := slices.DeleteFunc(slices.Clone(want), func(e Typed) bool { return e.Shell && e.at < base })
					if a, b := strings.Join(texts(got), "\n"), strings.Join(texts(kept), "\n"); a != b {
						t.Fatalf("in parts of %d lines, %d in memory:\n%s\n\nwant\n%s", step, memory, a, b)
					}
					for i, e := range got { // the window can only go to what is there
						if there := kept[i].at >= base; there != (e.RowsBack > 0) || there && (e.RowsBack != kept[i].RowsBack || !e.MatchesLine(lines[e.at].Text) || e.After != kept[i].After) {
							t.Fatalf("%s: line %d, %d after", e.Command, e.RowsBack, e.After)
						}
					}
				}
			}
		})
	}
}

func TestKeeperForget(t *testing.T) {
	lines, spots, now := transcript("\nsw-01#show version\nCisco\nsw-01#username a secret Hunter2\nsw-01#show clock\n09:00\nsw-01#")
	var k Keeper
	k.Take(0, lines, spots, now, 0, 0, true)
	if n := len(k.All(0, lines, spots, now, 0)); n != 3 {
		t.Fatal(n)
	}
	k.Forget(len(lines))
	if got := k.All(0, lines, spots, now, 0); len(got) != 0 || len(k.blocks) != 0 {
		t.Fatal(texts(got))
	}
	lines = append(lines, Line{Text: "sw-01#show users"}, Line{Text: "con 0"})
	spots = append(spots, Spot{Line: 5, Col: 6}, Spot{Line: 5, Enters: 1})
	if got := texts(k.All(0, lines, spots, now, 0)); len(got) != 1 || !strings.Contains(got[0], "show users") {
		t.Fatal(got)
	}
}

// A long output costs nothing, and does not push the commands out.
func TestKeeperLong(t *testing.T) {
	lines := []Line{{Text: "sw-01#show tech"}}
	for i := range 200000 {
		lines = append(lines, Line{Text: fmt.Sprintf("line %d of the output # > of sw-01", i)})
	}
	spots := []Spot{{Line: 0, Col: 6}, {Line: 0, Enters: 1}}
	var k Keeper
	base := feed(&k, lines, spots, 4000, 21000)
	got := k.All(base, lines[base:], spots, "sw-01#", 0)
	if len(got) != 1 || got[0].Command != "show tech" || got[0].RowsBack != 0 {
		t.Fatal(texts(got))
	}
}

// Nothing that was typed can be found in what a Keeper has in memory.
func TestKeeperSealed(t *testing.T) {
	lines, spots, now := transcript("\nsw-01#conf t\nsw-01(config)#username a secret Hunter2\nsw-01(config)#interface Gi1/0/3\nsw-01(config-if)#shutdown\nsw-01(config-if)#")
	var k Keeper
	k.Take(0, lines, spots, now, 0, 0, true)
	see := func() string {
		s := string(k.next)
		for _, b := range k.blocks {
			s += string(b.data)
		}
		return s
	}
	if len(k.blocks) != 1 || k.blocks[0].n != 4 {
		t.Fatal(k.blocks)
	}
	for _, x := range []string{"Hunter2", "sw-01", "Gi1/0", "command"} {
		if strings.Contains(see(), x) {
			t.Errorf("%s is there", x)
		}
	}
	old := k.blocks[0].data
	box := k.box
	k.Forget(len(lines))
	if len(k.blocks) != 0 || k.box == box {
		t.Error("the key is still there")
	}
	if _, err := k.box.Open(old); err == nil {
		t.Error("what was purged can be read")
	}
	if got := k.All(0, lines, spots, now, 0); len(got) != 0 {
		t.Error(texts(got))
	}
	k.Close()
	k.Take(0, lines, spots, now, 0, 0, true)
	if len(k.blocks) != 0 || k.All(0, lines, spots, now, 0) != nil || k.box != nil {
		t.Error("it goes on after the end")
	}
}

// Many small parts are put together, and the oldest commands go at some time.
func TestKeeperMany(t *testing.T) {
	var k Keeper
	var lines []Line
	var spots []Spot
	const n = 25000
	for i := range n {
		spots = append(spots, Spot{Line: len(lines), Col: 6}, Spot{Line: len(lines), Enters: 1})
		lines = append(lines, Line{Text: fmt.Sprintf("sw-01#show route 10.0.%d.%d", i/256, i%256)}, Line{Text: "ok"})
	}
	// Only the lines near the end matter, so that the test is quick.
	for i := 0; i < len(lines); i += 500 {
		from := k.From()
		to := min(i+500, len(lines))
		k.Take(from, lines[from:to], spots[from:to], "sw-01#", 0, max(0, to-100), to == len(lines))
	}
	got := k.All(len(lines)-10, lines[len(lines)-10:], spots, "sw-01#", 0)
	if len(k.blocks) > mostIn+1 || len(got) < mostKept || len(got) > mostKept+mostKept/16+500 || got[len(got)-1].Command != fmt.Sprintf("show route 10.0.%d.%d", (n-1)/256, (n-1)%256) {
		t.Fatalf("%d blocks, %d commands", len(k.blocks), len(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i].at <= got[i-1].at {
			t.Fatal("not in order")
		}
	}
}

// Messages that a console writes between the prompt and what is typed.
func TestConsoleMessages(t *testing.T) {
	const message = "\n*Mar  1 00:12:01.003: %LINK-3-UPDOWN: Interface GigabitEthernet1/0/3, changed state to down"
	type typed struct{ text string } // sent with Enter
	run := func(parts ...any) []string {
		var lines []Line
		var spots []Spot
		now, begun := "", false
		finish := func() {
			lines = append(lines, Line{Text: strings.TrimRight(now, " ")})
			now = ""
		}
		for _, x := range parts {
			switch x := x.(type) {
			case string: // the device writes a line, or goes to a new one first
				if text, ok := strings.CutPrefix(x, "\n"); ok {
					if now != "" {
						finish()
					}
					x = text
				}
				now += x
				finish()
			case rune: // the device writes a prompt
				now += map[rune]string{'#': "sw-01#", 'c': "sw-01(config)#", 'i': "sw-01(config-if)#", 'u': "Username: "}[x]
			case typed:
				if text, enter := strings.CutSuffix(x.text, "\r"); true {
					if !begun && (text != "" || !enter) { // the echo can be late
						spots = append(spots, Spot{Line: len(lines), Col: len(now)})
					}
					now, begun = now+text, !enter
					if enter {
						spots = append(spots, Spot{Line: len(lines), Enters: 1})
						finish()
					}
				}
			}
		}
		whole := parseWindow(lines, spots, now, 0)
		var k Keeper // and in small parts
		for n := 1; n <= len(lines); n++ {
			line := now // the one without an end at that time, before something is typed
			if n < len(lines) {
				line = ""
				if p, ok := read(lines[n].Text); ok {
					line = string([]rune(lines[n].Text)[:p.start])
				}
			}
			k.Take(k.From(), lines[k.From():n], spots, line, 0, 0, n == len(lines))
		}
		parts2 := k.All(0, lines, spots, now, 0)
		if a, b := strings.Join(texts(protect(slices.Clone(whole))), "\n"), strings.Join(texts(parts2), "\n"); a != b {
			t.Errorf("at once:\n%s\nin parts:\n%s", a, b)
		}
		var out []string
		for _, e := range whole {
			out = append(out, show(e))
		}
		return out
	}
	check := func(name string, got []string, want ...string) {
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	check("typed below a message", run('#', message, typed{"show clock\r"}, "10:00", '#', typed{"conf t\r"}, 'c'), "enable: show clock", "enable: conf t")
	check("the way goes on", run('#', typed{"conf t\r"}, 'c', message, message, typed{"interface Gi1/0/3\r"}, 'i', message, typed{"shutdown\r"}, 'i'),
		"enable: conf t", "config: interface Gi1/0/3", "config [interface Gi1/0/3]: shutdown")
	check("typed while the message came", run('#', typed{"conf t\r"}, 'c', typed{""}, message, typed{"interface Gi1/0/3\r"}, 'i'), "enable: conf t", "config: interface Gi1/0/3")
	check("cut in two", run('#', typed{"show ip int"}, message, typed{" brief\r"}, "Interface", '#'), "enable CUT: show ip int brief")
	check("the line is written again", run('#', typed{"show ip int"}, message, "sw-01#show ip int", '#', typed{"show clock\r"}, "10:00", '#'), "enable: show clock")
	check("behind the prompt", run('#', message[1:], typed{"show clock\r"}, "10:00", '#'), "enable: show clock")
	check("behind the first half", run('#', typed{"show ip int"}, message[1:], typed{" brief\r"}, "Interface", '#'), "enable CUT: show ip int brief")
	check("a message of the kernel", run('#', "[  123.456789] usb 1-1: new device", typed{"show clock\r"}, '#'), "enable: show clock")
	check("two messages in one command", run('#', typed{"show ip"}, message, "sw-01#show ip", message, typed{" route\r"}, '#'), "enable CUT: show ip route")
	check("logged out by a timeout", run('#', "\nsw-01 con0 is now available", "Press RETURN to get started.", 'u', typed{"lab\r"}, "Password:", '#', typed{"show users\r"}, '#'), "enable: show users")
	check("Enter to get the prompt back", run('#', message, typed{"\r"}, '#', message, typed{"show clock\r"}, '#'), "enable: show clock")
	check("a password that is not shown", run('#', message, typed{"\r"}, '#', typed{"show users\r"}, '#'), "enable: show users")
}
