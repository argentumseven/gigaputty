package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
)

func (t *tab) testRules(tb testing.TB) *scheme {
	tb.Helper()
	sheet := t.ui.sheet(t.refs())
	select {
	case <-sheet.ready:
	case <-time.After(20 * time.Second):
		tb.Fatal("the rules are not ready")
	}
	t.scheme = newScheme(t, sheet)
	return t.scheme
}

// Every line has its colors the first time it is painted.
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
			s := v.testRules(t)
			s.begin(3, 90, 0, false)
			line := tc.prompt + " " + tc.command
			for i := range len(line) - len(tc.prompt) + 1 {
				text := line[:len(tc.prompt)+i]
				s.match([]string{text})
				if s.late != nil {
					t.Skip("this computer is too slow or too busy to match a line within a frame")
				}
				spans := s.spans(0, text, true)
				if len(spans) == 0 || spans[0].start != 0 || spans[0].end != len(tc.prompt) || spans[0].rule.Color != "prompt" {
					t.Fatalf("no prompt in %q: %+v", text, spans)
				}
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

// A pattern that takes too long must not hold up the window. Its line keeps
// the colors it had, and gets the new ones when they are there.
func TestLateColors(t *testing.T) {
	u := window(t)
	v := &tab{ui: u, info: app.TabInfo{ID: "late"}}
	r := &rule{}
	s := newScheme(v, &sheet{rules: []*rule{r}})
	s.begin(3, 80, 0, false)
	s.remember("lab#", []span{{0, 4, r}})
	if len(s.spans(1, "lab#", true)) != 1 {
		t.Fatal("no colors for a line that is known")
	}
	late := &batch{lines: []string{"lab#s"}, spans: [][]span{nil}, finish: make(chan struct{})}
	s.late = late
	s.match([]string{"lab#sh"})
	if s.late != late {
		t.Fatal("more work while the last is still running")
	}
	if len(s.spans(1, "lab#s", true)) != 1 {
		t.Fatal("the prompt lost its color")
	}
	s.begin(3, 80, 0, false)
	if s.late == nil {
		t.Fatal("collected before it was done")
	}
	close(late.finish)
	s.begin(3, 80, 0, false)
	if s.late != nil || len(s.spans(1, "lab#s", true)) != 0 {
		t.Fatal("the late result was not used")
	}
	s.spans(1, "lab#", true)
	s.begin(3, 80, 1, false)
	if len(s.spans(1, "lab#show", true)) != 0 {
		t.Fatal("colors leaked into another view")
	}
	for i := range highlightCacheSize {
		s.remember(digits(i), nil)
	}
	if _, ok := s.cache["lab#"]; ok || len(s.cache) != highlightCacheSize {
		t.Fatal("the oldest entry was not dropped")
	}
}

// Other rules replace the old ones once they are compiled, never sooner.
func TestRulesChangeWithoutFlash(t *testing.T) {
	u := window(t)
	v := &tab{ui: u, info: app.TabInfo{ID: "flash", Detected: "network-generic"}, firstText: time.Now()}
	old := v.testRules(t)
	v.info.Detected = "cisco-ios"
	slow := &sheet{ready: make(chan struct{})}
	u.sheets = map[string]*sheet{fmt.Sprint(v.refs()): slow}
	v.restyle()
	for range 3 {
		if v.pickScheme(); v.scheme != old {
			t.Fatal("the colors were taken away before the others were ready")
		}
	}
	slow.rules = []*rule{{}}
	close(slow.ready)
	if v.pickScheme(); v.scheme.sheet != slow || v.coming != nil {
		t.Fatal("the other rules are not in use")
	}
	scheme := v.scheme
	v.restyle()
	if v.pickScheme(); v.scheme != scheme {
		t.Fatal("a change that has nothing to do with the rules emptied the cache")
	}
}

func TestTypingCursorAndModifiers(t *testing.T) {
	v := &tab{ui: window(t), cols: 26, rows: 2}
	v.reset(app.TabInfo{Terminal: model.TerminalOptions{Scrollback: 10}})
	defer v.stop()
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
	if on, next := v.cursorPhase(now.Add(blinkFor + blinkInterval)); !on || !next.IsZero() {
		t.Fatal("cursor still blinks long after the last key")
	}
	v.typed()
	if on, next := v.cursorPhase(now.Add(blinkFor + blinkInterval)); !on || next.IsZero() {
		t.Fatal("cursor does not blink after a key")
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
			rules := v.testRules(b).sheet.rules
			input := map[string]string{"windows-admin": `PS C:\Users\lab> Get-Item .`, "linux-admin": "lab@console:~$ echo hello", "cisco-ios": "edge-01#show ip interface brief", "juniper-junos": "ops@lab> show interfaces terse"}[id]
			b.ReportAllocs()
			for b.Loop() {
				highlight(rules, input)
			}
		})
	}
}
