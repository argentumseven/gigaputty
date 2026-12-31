package desktop

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/io/key"
	"github.com/argentumseven/gigaputty/internal/filedrop"
)

func dropFixture(t *testing.T) (*person, string, string) {
	t.Helper()
	p := sit(t)
	p.FileDrops(&filedrop.Target{Wake: p.wake})
	p.lastDir = t.TempDir()
	a, b := filepath.Join(p.lastDir, "café #1.cfg"), filepath.Join(p.lastDir, "B.cfg")
	for path, body := range map[string]string{a: standardConfig, b: deployedConfig} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p.look()
	return p, a, b
}

func (p *person) dropPoint(side int) image.Point {
	r := p.dropBounds
	if d := p.top(); d != nil {
		r = d.win.displayed
	} else if !p.comparing() {
		r = image.Rectangle{Max: p.size}
	}
	pt := r.Min.Add(image.Pt(r.Dx()*(1+2*side)/4, r.Dy()/2))
	return image.Pt(int(float32(pt.X)*p.scale), int(float32(pt.Y)*p.scale))
}

func (p *person) dropFiles(side int, paths ...string) {
	p.t.Helper()
	pt := p.dropPoint(side)
	send := p.drops.Take(pt)
	if send == nil {
		p.t.Fatal("drop rejected", pt, p.dropBounds, p.all())
	}
	send(paths, nil)
}

func TestCompareDropColdAndReplace(t *testing.T) {
	p, a, b := dropFixture(t)
	if !p.drops.Move(p.dropPoint(0)) {
		t.Fatal("workspace refused a pair")
	}
	p.expect("Release to compare")
	p.dropFiles(1, a, b)
	p.wait("cold pair", func() bool { return p.comparing() && p.comparison.ready() })
	x := p.comparison
	if !x.expanded || x.sides[0].name != filepath.Base(a) || x.sides[1].name != filepath.Base(b) || x.changes() != 5 {
		t.Fatal(p.all())
	}
	p.compareClick("line-1-6")
	p.compareClick("line-0-2")
	baseline, right := x.sides[0].document, x.sides[1].document
	p.drops.Move(p.dropPoint(0))
	p.look()
	if side, on := p.drops.Hover(); !on || side != 0 {
		t.Fatal("wrong hover")
	}
	p.dropFiles(1, a) // release on the opposite side without another Move
	p.wait("right replaced", func() bool { return x.sides[1].document != right })
	if x.sides[0].document != baseline || x.skipped() != 1 || !x.sides[0].ignored[2] || x.sides[1].name != baseline.name {
		t.Fatal("wrong source or exclusions replaced")
	}
	p.compareClick("undo")
	if x.sides[1].document != right || x.skipped() != 2 {
		t.Fatal("undo lost right source")
	}
	p.dropFiles(0, b)
	p.wait("left replaced", func() bool { return x.sides[0].document != baseline })
	if x.sides[1].document != right || x.skipped() != 1 || !x.sides[1].ignored[6] || x.sides[0].name != right.name {
		t.Fatal("wrong left replacement")
	}
	p.dropFiles(1, b, a)
	p.wait("reverse pair", func() bool { return x.sides[0].name == right.name && x.sides[1].name == baseline.name })
	if x.skipped() != 0 || x.changes() != 5 {
		t.Fatal("pair retained exclusions")
	}
	for path, want := range map[string]string{a: standardConfig, b: deployedConfig} {
		if body, err := os.ReadFile(path); err != nil || string(body) != want {
			t.Fatal("source changed", path, err)
		}
	}
}

func TestCompareDropEitherSideFirst(t *testing.T) {
	p, a, b := dropFixture(t)
	p.scale = 1.5
	p.size = image.Pt(733, 493)
	p.key(key.NameF8, key.ModCtrl)
	x := p.comparison
	p.dropFiles(1, b)
	p.wait("right first", func() bool { return x.populated() })
	if x.ready() || x.nextSide() != 0 || x.sides[1].name != "B.cfg" {
		t.Fatal(p.all())
	}
	p.dropFiles(0, a)
	p.wait("add left", func() bool { return x.ready() })
	if x.changes() != 5 {
		t.Fatal(x.report())
	}
	p.compareClick("new")
	p.dropFiles(0, a)
	p.dropFiles(1, b)
	p.wait("both quick singles", func() bool { return x.ready() })
	if x.changes() != 5 || x.sides[0].name != filepath.Base(a) {
		t.Fatal("lost one rapid drop")
	}
	p.key(key.NameEscape, 0)
	p.dropFiles(1, b)
	p.wait("single file opens closed panel", func() bool { return p.comparing() && !x.ready() && x.sides[0].document != nil })
	if x.sides[0].name != "B.cfg" {
		t.Fatal("cold single is a baseline")
	}
}

func TestCompareDropRejectsWholePair(t *testing.T) {
	p, a, b := dropFixture(t)
	p.dropFiles(1, a, b)
	p.wait("initial", func() bool { return p.comparing() && p.comparison.ready() })
	x := p.comparison
	p.compareClick("line-1-6")
	v := x.version
	bad := filepath.Join(p.lastDir, "bad.cfg")
	if err := os.WriteFile(bad, []byte("x\x00y"), 0600); err != nil {
		t.Fatal(err)
	}
	large := filepath.Join(p.lastDir, "oversize")
	if err := os.WriteFile(large, []byte(strings.Repeat("a", maxCompareBytes+1)), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		files []string
		msg   string
	}{
		{[]string{b, bad}, "binary data"},
		{[]string{large, a}, "8 MiB"},
		{[]string{b, p.lastDir}, "regular text"},
		{[]string{a, b, a}, "one file on either side"},
		{[]string{b, "relative"}, "local files"},
		{[]string{filepath.Join(p.lastDir, "absent.cfg")}, "absent.cfg"},
	} {
		p.dropFiles(0, tc.files...)
		p.expect(tc.msg)
		if x.version != v || x.skipped() != 1 || x.sides[0].name != filepath.Base(a) || x.sides[1].name != filepath.Base(b) {
			t.Fatalf("damaged comparison for %v", tc.files)
		}
	}
}

func TestCompareDropGuardAndCancellation(t *testing.T) {
	p, a, b := dropFixture(t)
	pt := p.dropPoint(0)
	p.drops.Move(pt)
	p.drops.Leave()
	p.look()
	if p.reads("Release to compare") || p.comparing() {
		t.Fatal("drag cancelled")
	}
	p.info("Unrelated question", "Drop must be disabled here")
	p.look()
	if p.drops.Move(pt) || p.drops.Take(pt) != nil {
		t.Fatal("dropped through modal")
	}
	p.cancel()
	p.look()
	p.click("Compare files")
	p.expect("B.cfg")
	p.dropFiles(0, a, b)
	p.wait("drop into picker", func() bool { return p.top() == nil && p.comparing() && p.comparison.ready() })
	x := p.comparison
	delayed := p.drops.Take(p.dropPoint(0))
	p.compareClick("new")
	delayed([]string{a, b}, nil)
	p.look()
	if x.populated() || x.loading[0] != nil {
		t.Fatal("previous drop populated a new comparison")
	}
	p.compareClick("undo")
	delayed = p.drops.Take(p.dropPoint(0))
	p.hideCompare()
	delayed([]string{b, a}, nil)
	p.look()
	if p.comparing() || x.loading[0] != nil {
		t.Fatal("stale transfer reopened panel")
	}
	delayed = p.drops.Take(pt)
	p.FileDrops(nil)
	delayed([]string{b}, nil)
	p.look()
	if p.comparing() || x.loading[0] != nil {
		t.Fatal("delivery after detach")
	}
	p.loadCompareFiles(x, -1, []string{b, a})
	p.loadCompareFiles(x, 0, []string{a})
	if x.loading[1] != nil {
		t.Fatal("part of a superseded pair still pending")
	}
	p.hideCompare()
	p.look()
	if p.comparing() || x.loading != [2]*fileRead{} {
		t.Fatal("cancel during read")
	}
}

func TestCompareDropDockedTerminal(t *testing.T) {
	p, a, b := dropFixture(t)
	commands := make(chan string, 16)
	session, _ := simulatedSwitch(t, switchConfig{commands: commands, prompts: true})
	v := p.launch(session, false)
	p.signIn(v)
	p.wait("ready", func() bool { return strings.Contains(v.all(), "lab-switch#") })
	p.scale = 1.25
	p.key(key.NameF8, key.ModCtrl)
	x := p.comparison
	if !x.docked {
		t.Fatal("failed to dock")
	}
	terminal := image.Pt(100, 250)
	if p.drops.Move(terminal) || p.drops.Take(terminal) != nil {
		t.Fatal("terminal accepted a drop")
	}
	for _, side := range []int{0, 1} {
		if !p.drops.Move(p.dropPoint(side)) {
			t.Fatal("missed pane", side)
		}
		p.look()
		if marked, on := p.drops.Hover(); !on || marked != side {
			t.Fatal("wrong pane", side, marked)
		}
	}
	p.dropFiles(1, b)
	p.wait("right next to session", func() bool { return x.populated() })
	p.dropFiles(0, a)
	p.wait("both next to session", func() bool { return x.ready() })
	if !x.docked || x.sides[1].name != "B.cfg" || x.changes() != 5 || strings.Contains(v.all(), ".cfg") {
		t.Fatal("bad docked comparison")
	}
	select {
	case got := <-commands:
		t.Fatal("sent terminal input", got)
	default:
	}
}
