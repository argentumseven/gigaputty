package desktop

import (
	"fmt"
	"image"
	"regexp"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

func plainTab(cols, rows, most int) *tab {
	t := &tab{ui: &UI{wake: func() {}}, cols: cols, rows: rows, info: app.TabInfo{Terminal: model.TerminalOptions{Scrollback: most}}}
	t.reset(t.info)
	return t
}

// A selection stays on its text while more output comes in.
func TestSelectionFollowsText(t *testing.T) {
	v := plainTab(20, 5, 50)
	defer v.stop()
	for i := range 4 {
		v.output(fmt.Appendf(nil, "line %d\r\n", i))
	}
	v.from, v.to, v.selected = image.Pt(0, 1), image.Pt(5, 2), true
	want := "line 1\nline 2"
	if got := v.selection(); got != want {
		t.Fatalf("selected %q", got)
	}
	for i := 4; i < 40; i++ {
		v.output(fmt.Appendf(nil, "line %d\r\n", i))
		if got := v.selection(); got != want {
			t.Fatalf("after line %d the selection is %q", i, got)
		}
	}
	for i := 40; i < 80; i++ {
		v.output(fmt.Appendf(nil, "line %d\r\n", i))
	}
	if v.selected {
		t.Errorf("selected text that is gone: %q", v.selection())
	}
	v.from, v.to, v.selected = image.Pt(0, 1), image.Pt(5, 1), true
	v.output([]byte("\x1b[?1049h"))
	if v.selected {
		t.Error("the selection is still there on the other screen")
	}
}

// Matches are found again in new output, and the current one stays.
func TestFindFollowsOutput(t *testing.T) {
	v := plainTab(20, 5, 5000)
	defer v.stop()
	for i := range 30 {
		v.output(fmt.Appendf(nil, "port %d %s\r\n", i, map[bool]string{true: "down", false: "up"}[i%10 == 0]))
	}
	v.find = &find{text: "down"}
	v.lookUp()
	if v.find.n != 3 || v.selection() != "down" || !v.onMatch() {
		t.Fatalf("%d found, selected %q", v.find.n, v.selection())
	}
	v.step(-1)
	line := v.lineOf(v.from.Y)
	for i := range 2000 {
		v.output(fmt.Appendf(nil, "port %d %s\r\n", i, map[bool]string{true: "down", false: "up"}[i%10 == 0]))
	}
	v.found()
	if v.find.n != 203 || v.find.at != 1 || v.lineOf(v.from.Y) != line || v.selection() != "down" || !v.onMatch() {
		t.Errorf("%d found, at %d, line %d instead of %d, selected %q", v.find.n, v.find.at, v.lineOf(v.from.Y), line, v.selection())
	}
}

func BenchmarkFind(b *testing.B) {
	v := plainTab(120, 40, 20000)
	defer v.stop()
	for i := range 20000 {
		v.output(fmt.Appendf(nil, "GigabitEthernet1/0/%d is up, line protocol is up (connected), 0 input errors, 0 CRC\r\n", i))
	}
	re := regexp.MustCompile(`(?i)ethernet1/0/77`)
	b.ResetTimer()
	for range b.N {
		v.vt.Search(re)
	}
	b.ReportMetric(float64(b.Elapsed())/float64(b.N)/float64(time.Millisecond), "ms")
}

// With Enter the palette runs its first row, so nothing may be found by chance.
func TestPaletteFindsWords(t *testing.T) {
	kernels := found{name: "Kernels", note: "The one that runs, then those installed, latest first", sends: true}
	tunnel := found{name: "Reach something behind this host…", note: "Terminal", words: otherWords["tunnels"]}
	if n := kernels.rate("tunnel"); n != -1 {
		t.Errorf("a button is found by scattered letters: %d", n)
	}
	if tunnel.rate("tunnel") <= 0 || tunnel.rate("port forw") <= 0 {
		t.Error("the tunnels are not found")
	}
	if a, b := kernels.rate("runs"), tunnel.rate("reach"); a != 0 || b <= a {
		t.Errorf("what is sent to a device is before other things: %d %d", a, b)
	}
	sw := found{name: "sw-01", note: "Campus/Core admin@10.0.0.1"}
	if sw.rate("sw01") <= sw.rate("campus") || sw.rate("core sw") <= 0 || sw.rate("sw-02") != -1 {
		t.Error("sessions are not found as expected")
	}
}
