package desktop

import (
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/keywords"
)

// Drive the same lookup and worker as a frame, without timing assumptions
// about the display, platform, or keyboard repeat rate.
func TestPromptWhileTyping(t *testing.T) {
	u := window(t)
	for _, tc := range []struct{ set, prompt, command string }{
		{"linux-admin", "lab@console:~$", "echo test"},
		{"windows-admin", `PS C:\Users\lab>`, "Get-Location"},
		{"windows-admin", `C:\Windows>`, "dir"},
		{"cisco-ios", "edge-01#", "show version"},
		{"juniper-junos", "ops@lab>", "show version"},
	} {
		t.Run(tc.set+" "+tc.prompt, func(t *testing.T) {
			v := &tab{ui: u, info: app.TabInfo{ID: "typing", Detected: tc.set}}
			u.tabs[v.info.ID] = v
			defer delete(u.tabs, v.info.ID)
			v.loadScheme()
			s := v.scheme
			waitFor(t, u, func() bool { return !s.busy })
			s.begin(3, 90, 0, false)
			s.lookup(0, tc.prompt, true)
			s.run(false)
			waitFor(t, u, func() bool { return !s.busy })
			check := func(text string) {
				t.Helper()
				spans := s.lookup(0, text, true)
				if len(spans) == 0 || spans[0].start != 0 || spans[0].end != len(tc.prompt) || spans[0].rule.Color != "prompt" {
					t.Fatalf("prompt lost styles for %q: %+v", text, spans)
				}
			}
			check(tc.prompt)
			// The first draw of each echo must already contain the colored prompt.
			// A single in-flight match can span many edits.
			for i := 1; i <= len(tc.command); i++ {
				check(tc.prompt + " " + tc.command[:i])
				s.run(false)
			}
			waitFor(t, u, func() bool { return !s.busy })
			line := tc.prompt + " " + tc.command
			check(line)
			s.run(false)
			waitFor(t, u, func() bool { return !s.busy })
			check(line)
			for i := len(line) - 1; i > len(tc.prompt); i-- {
				check(line[:i])
			}
			if got := s.lookup(0, "completely different", true); len(got) > 0 {
				t.Fatal("stale prompt applied to a rewritten row")
			}
		})
	}
}

func TestRetainOnlyUnchangedText(t *testing.T) {
	r := &rule{Rule: keywords.Rule{Color: "command"}}
	line := paintedLine{text: "中 echo 127.0.0.1", spans: []span{{0, 3, r}, {4, 8, r}, {9, 18, r}}}
	for _, tc := range []struct{ next, want string }{
		{"中 echo 127.0.0.1 more", "中|echo|127.0.0.1"},
		{"中 ec", "中|ec"},
		{"中 e你好cho 127.0.0.1", "中|e|cho|127.0.0.1"},
		{"中 dir 127.0.0.1", "中|127.0.0.1"},
		{"丰", ""}, // a shared first UTF-8 byte isn't a shared character
		{"", ""},
	} {
		var painted []string
		for _, span := range line.retain(tc.next) {
			painted = append(painted, tc.next[span.start:span.end])
		}
		if got := strings.Join(painted, "|"); got != tc.want {
			t.Errorf("%q: painted %q, want %q", tc.next, got, tc.want)
		}
	}
}

func TestHighlightPendingAndEviction(t *testing.T) {
	r := &rule{}
	s := scheme{rules: []*rule{r}, cache: map[string][]span{}}
	s.begin(3, 80, 0, false)
	s.remember("lab#", []span{{0, 4, r}})
	s.lookup(0, "lab#", false)
	s.lookup(1, "lab#", true)
	for i := range highlightCacheSize {
		s.remember(digits(i), nil)
	}
	if _, ok := s.cache["lab#"]; ok || len(s.cache) != highlightCacheSize {
		t.Fatal("cache did not evict the oldest entry")
	}
	if len(s.lookup(0, "lab#", false)) != 1 || len(s.lookup(1, "lab#s", true)) != 1 {
		t.Fatal("eviction removed visible styles")
	}
	if len(s.waiting) != 2 || s.waiting[0] != "lab#s" {
		t.Fatalf("wrong priority: %v", s.waiting)
	}
	s.waiting = nil
	s.busy = true
	if len(s.lookup(1, "lab#sh", true)) != 1 || len(s.waiting) != 0 {
		t.Fatal("edits while busy should keep the prompt without queueing stale work")
	}
	s.remember("lab#s", nil)
	if len(s.lookup(1, "lab#s", true)) != 0 {
		t.Fatal("completed empty result did not replace provisional styles")
	}
	s.begin(3, 80, 1, false)
	if len(s.lookup(0, "lab#show", true)) != 0 {
		t.Fatal("styles leaked into a different viewport")
	}
}

func TestPrepareVisibleEcho(t *testing.T) {
	u := window(t)
	v := &tab{ui: u, info: app.TabInfo{ID: "typed", Detected: "linux-admin"}, cols: 80, rows: 3}
	u.tabs[v.info.ID] = v
	defer delete(u.tabs, v.info.ID)
	v.reset(v.info)
	defer v.stop()
	v.loadScheme()
	s := v.scheme
	waitFor(t, u, func() bool { return !s.busy })
	s.begin(3, 80, 0, false)
	const line = "lab@console:~$ e"
	v.output([]byte(line))
	v.prepareHighlight()
	if s.ready == nil {
		t.Fatal("no early match for the cursor line")
	}
	s.begin(3, 80, 0, false)
	waitFor(t, u, func() bool { return !s.busy })
	spans := s.lookup(0, line, true)
	if len(spans) != 2 || spans[1].start != len(line)-1 || spans[1].end != len(line) {
		t.Fatalf("missing first character in %q: %+v", line, spans)
	}
}

func TestEchoCompletion(t *testing.T) {
	u := window(t)
	v := &tab{ui: u, info: app.TabInfo{ID: "echo"}}
	u.tabs[v.info.ID] = v
	defer delete(u.tabs, v.info.ID)
	s := &scheme{tab: v, cache: map[string][]span{}}
	v.scheme = s
	// Force both orderings, without relying on how quickly a regex runs.
	ready := make(chan map[string][]span, 1)
	ready <- map[string][]span{"fast": nil}
	s.ready, s.busy = ready, true
	s.begin(2, 80, 0, false)
	if _, ok := s.cache["fast"]; !ok || s.busy {
		t.Fatal("ready result not available on the first frame")
	}
	s.ready, s.busy = ready, true
	s.begin(2, 80, 0, false) // expired with no result
	if !s.busy || s.ready != nil {
		t.Fatal("late match should finish in the background")
	}
	ready <- map[string][]span{"slow": nil}
	waitFor(t, u, func() bool { return !s.busy })
	if _, ok := s.cache["slow"]; !ok {
		t.Fatal("lost late match")
	}
	v.scheme = nil
	s.complete(map[string][]span{"stale": nil})
	if _, ok := s.cache["stale"]; ok {
		t.Fatal("applied match from previous scheme")
	}
}

func TestTypingCursorAndModifiers(t *testing.T) {
	v := &tab{ui: window(t), cols: 26, rows: 2}
	v.reset(app.TabInfo{})
	defer v.stop()
	v.vt.SetScrollbackSize(10)
	v.output([]byte("line1\r\nline2\r\nline3\r\nline4"))
	v.vt.SetScrollOffset(1)
	v.selected = true
	now := time.Unix(100, 0)
	if on, next := v.cursorPhase(now); !on || next != now.Add(blinkInterval) {
		t.Fatal("wrong initial blink")
	}
	now = now.Add(blinkInterval)
	v.special(key.Event{Name: key.NameCtrl, Modifiers: key.ModCtrl})
	v.special(key.Event{Name: key.NameShift, Modifiers: key.ModCtrl | key.ModShift})
	if on, _ := v.cursorPhase(now); on || !v.selected || v.vt.ScrollOffset() != 1 {
		t.Fatal("modifier keys changed the selection, scroll position or blink")
	}
	v.special(key.Event{Name: key.NameDeleteBackward})
	if on, _ := v.cursorPhase(now); !on || v.selected || v.vt.ScrollOffset() != 0 {
		t.Fatal("backspace did not resume input with a visible cursor")
	}
	for range 10 {
		now = now.Add(blinkInterval / 2)
		v.typed()
		if on, next := v.cursorPhase(now); !on || next != now.Add(blinkInterval) {
			t.Fatal("cursor blinked while typing")
		}
	}
	if on, _ := v.cursorPhase(now.Add(blinkInterval)); on {
		t.Fatal("cursor did not resume blinking after typing stopped")
	}
}

func TestHighlightRespectsANSI(t *testing.T) {
	if !allowHighlight(uv.Style{}, false) {
		t.Fatal("unstyled cells must accept highlighting")
	}
	for _, style := range []uv.Style{
		{Fg: rgb(0xff0000)}, {Bg: rgb(0x00ff00)}, {Attrs: uv.AttrReverse}, {Attrs: uv.AttrBold}, {Underline: 1},
	} {
		if allowHighlight(style, false) || !allowHighlight(style, true) {
			t.Errorf("incorrect ANSI override for %+v", style)
		}
	}
}

func BenchmarkEchoHighlight(b *testing.B) {
	u := window(b)
	for _, id := range []string{"windows-admin", "linux-admin", "cisco-ios", "juniper-junos"} {
		b.Run(id, func(b *testing.B) {
			v := &tab{ui: u, info: app.TabInfo{ID: "bench", Detected: id}}
			u.tabs[v.info.ID] = v
			defer delete(u.tabs, v.info.ID)
			v.loadScheme()
			waitFor(b, u, func() bool { return !v.scheme.busy })
			input := map[string]string{"windows-admin": `PS C:\Users\lab> Get-Item .`, "linux-admin": "lab@console:~$ echo hello", "cisco-ios": "edge-01#show ip interface brief", "juniper-junos": "ops@lab> show interfaces terse"}[id]
			b.ReportAllocs()
			for b.Loop() {
				highlight(v.scheme.rules, input)
			}
		})
	}
}
