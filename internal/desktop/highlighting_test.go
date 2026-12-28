package desktop

import (
	"image"
	"io"
	"net"
	"slices"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
)

// What some systems say about themselves.
var banners = map[string]string{
	"cisco-ios":     "Cisco IOS XE Software, Version 17.09.04a\r\n\r\nsw-01#",
	"linux-admin":   "Welcome to Ubuntu 24.04.3 LTS (GNU/Linux 6.8.0-88-generic x86_64)\r\n\r\nops@web-01:~$ ",
	"juniper-junos": "--- JUNOS 23.4R2-S3.9 Kernel 64-bit\r\n\r\nnetops@fw-01> ",
}

// recognized opens connections to devices, and waits until the program knows
// what they are.
func (p *person) recognized(kinds ...string) []*tab {
	p.t.Helper()
	var out []*tab
	for i, kind := range kinds {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			p.t.Fatal(err)
		}
		p.t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				p.t.Cleanup(func() { c.Close() })
				_, _ = io.WriteString(c, banners[kind])
			}
		}()
		t := p.launch(model.Session{Protocol: "raw", Name: kind + "-" + digits(i), Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port}, false)
		p.wait(kind+" to be recognized", func() bool { return t.info.Detected == kind })
		out = append(out, t)
	}
	return out
}

// settled waits until what was chosen is saved, and every window knows it.
func (p *person) settled() {
	p.t.Helper()
	p.wait("the settings to be saved", func() bool { return p.before == nil })
	p.drain()
	p.look()
}

func levelOf(t *tab, id string) int {
	for _, r := range t.refs() {
		if r.ID == id {
			return r.Level
		}
	}
	return 0
}

func (p *person) levels(want ...int) {
	p.t.Helper()
	var got []int
	for _, t := range p.ws().ordered() {
		got = append(got, levelOf(t, t.info.Detected))
	}
	if !slices.Equal(got, want) {
		p.t.Fatalf("the levels are %v, not %v", got, want)
	}
}

// What is chosen for one kind of system holds for all of that kind, now, later
// and after a restart. The others stay as they are.
func TestDepthIsKeptForEachSystem(t *testing.T) {
	p := sit(t)
	kinds := []string{"cisco-ios", "cisco-ios", "linux-admin", "cisco-ios", "linux-admin", "juniper-junos"}
	p.recognized(kinds[:3]...)
	p.levels(3, 3, 3)
	p.setSubject("cisco-ios", func(r *model.RuleSet) { r.Level = 5 })
	p.setSubject("linux-admin", func(r *model.RuleSet) { r.Level = 1 })
	p.levels(5, 5, 1)
	p.recognized(kinds[3:]...)
	p.levels(5, 5, 1, 5, 1, 3)
	p.setSubject("cisco-ios", func(r *model.RuleSet) { r.Off = true })
	p.levels(0, 0, 1, 0, 1, 3)

	p.settled()
	p.levels(0, 0, 1, 0, 1, 3)
	q := New(func() {}, testCache())
	again, err := app.New(q, app.Options{Dir: p.state.Dir}) // the program is started once more
	if err != nil {
		t.Fatal(err)
	}
	defer again.Shutdown()
	q.state = again.State()
	for id, want := range map[string]model.RuleSet{"cisco-ios": {ID: "cisco-ios", Level: 5, Off: true}, "linux-admin": {ID: "linux-admin", Level: 1}, "windows-admin": {ID: "windows-admin", Level: keywords.DefaultLevel}} {
		if got := q.subject(id); got != want {
			t.Errorf("after a restart %+v, not %+v", got, want)
		}
	}
	p.setSubject("cisco-ios", func(r *model.RuleSet) { r.Off = false })
	p.levels(5, 5, 1, 5, 1, 3)
}

func TestHighlightingOffEverywhere(t *testing.T) {
	p := sit(t)
	list := p.recognized("cisco-ios", "linux-admin")
	p.setSubject("cisco-ios", func(r *model.RuleSet) { r.Level = 4 })
	chosen := p.open("by hand")[0]
	p.wait("the attempt to end", func() bool { return chosen.info.State == "closed" })
	p.highlight(chosen, model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{{ID: "juniper-junos", Level: 5}}})
	bar := p.fittingBar(chosen).ID
	p.command("color-all")
	p.look()
	for _, x := range append(list, chosen) {
		if len(x.refs()) != 0 || x.colorMode() != "off" {
			t.Errorf("%s is still colored", x.title())
		}
	}
	if !p.sees("Highlighting is off") {
		t.Error("nothing says why there are no colors: " + p.all())
	}
	if now := p.fittingBar(chosen).ID; now != bar || bar != "juniper" {
		t.Errorf("button bar %s without colors, %s before", now, bar)
	}
	p.command("color-all")
	p.look()
	if levelOf(list[0], "cisco-ios") != 4 || levelOf(list[1], "linux-admin") != 3 || levelOf(chosen, "juniper-junos") != 5 {
		t.Error("not as before")
	}
	// One kind of system.
	p.selectTab(list[0])
	p.command("color-kind")
	p.look()
	if len(list[0].refs()) != 0 || levelOf(list[1], "linux-admin") != 3 {
		t.Error("that was not one kind")
	}
	p.expect("Highlighting is off for this system")
	p.command("color-kind")
	p.look()
	if levelOf(list[0], "cisco-ios") != 4 {
		t.Error("the depth is forgotten")
	}
	// One session.
	other := p.recognized("cisco-ios")[0]
	p.command("color-session")
	p.look()
	if len(other.refs()) != 0 || levelOf(list[0], "cisco-ios") != 4 {
		t.Error("that was not one session")
	}
	p.command("color-session")
	if levelOf(other, "cisco-ios") != 4 {
		t.Error("the session does not come back")
	}
}

// What a connection said before its colors were changed does not bring the old
// ones back, and of many quick changes the last one counts.
func TestOldNewsKeepsTheColors(t *testing.T) {
	p := sit(t)
	saved, err := p.a.SaveSession(model.Session{Name: "saved", Protocol: "raw", Host: "127.0.0.1", Port: 1}, app.Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	p.look()
	for _, x := range []*tab{p.recognized("cisco-ios")[0], p.launch(saved, false)} {
		p.wait("the state to settle", func() bool { return x.info.State == "open" || x.info.State == "closed" })
		for n := range 40 {
			level := 1 + n%5
			p.Emit("tab", x.info) // on its way
			p.highlight(x, model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{{ID: "juniper-junos", Level: level, Own: true}}})
			p.drain()
			if got := levelOf(x, "juniper-junos"); got != level {
				t.Fatalf("%s: change %d is gone: %d, not %d", x.title(), n, got, level)
			}
		}
		p.wait("the colors to be stored", func() bool { return x.coloring == nil })
		if got := levelOf(x, "juniper-junos"); got != 5 {
			t.Errorf("%s: %d is left of the last change", x.title(), got)
		}
	}
	if err := p.a.EditSessions(nil, app.SessionPatch{}); err != nil { // tells everything once more
		t.Fatal(err)
	}
	p.look()
	for _, x := range p.tabs {
		if got := levelOf(x, "juniper-junos"); got != 5 {
			t.Errorf("%s: %d is stored", x.title(), got)
		}
	}
	for _, s := range p.a.State().Sessions {
		if s.ID == saved.ID && (len(s.Highlight.Sets) != 1 || s.Highlight.Sets[0].Level != 5) {
			t.Errorf("saved as %+v", s.Highlight)
		}
	}
}

// A session can have its own, and goes along with the others again.
func TestOneSessionHasItsOwnDepth(t *testing.T) {
	p := sit(t)
	list := p.recognized("cisco-ios", "cisco-ios")
	a, b := list[0], list[1]
	p.togglePane("eye")
	p.look()
	p.selectTab(b)
	p.look()
	slide := func(part float64) {
		t.Helper()
		for id, h := range p.buttons {
			if h.frame == p.UI.frame && h.place.Dy() == 22 && h.place.Dx() > 150 && h.place.Min.X > 1000 && strings.Contains(id, "sl:") {
				p.clicks(h.place.Min.Add(image.Pt(int(float64(h.place.Dx())*part), 11)))
				return
			}
		}
		t.Fatal("no slider: " + p.all())
	}
	slide(.97)
	p.levels(5, 5)
	p.click("Only in this session")
	slide(.03)
	p.levels(5, 1)
	p.settled()
	p.levels(5, 1)
	if !b.stack()[0].Own || !b.stack()[0].detected {
		t.Fatalf("%+v", b.stack())
	}
	// Another system on the same address is still recognized.
	b.info.Detected = "linux-admin"
	if levelOf(b, "linux-admin") != 3 {
		t.Error("it sticks to the first system")
	}
	b.info.Detected = "cisco-ios"
	p.click("Only in this session")
	p.levels(5, 5)
	if o := b.info.Session.Highlight; o.Mode != "" || len(o.Sets) != 0 {
		t.Errorf("something is left of the exception: %+v", o)
	}
	// A second set, off and on again.
	p.wears(b, append(b.stack(), activeSet{RuleSet: model.RuleSet{ID: "linux-logs"}}))
	p.colorHere(b, false)
	p.colorHere(b, true)
	if len(b.refs()) != 2 || b.refs()[0].ID != "cisco-ios" || b.colorMode() != "auto" {
		t.Errorf("%+v", b.refs())
	}
	_ = a
}

// What earlier versions wrote. A level that somebody chose for a session stays
// there, the usual one that was written along does not count as a choice.
func TestLevelsOfEarlierVersions(t *testing.T) {
	p := sit(t)
	list := p.recognized("cisco-ios", "cisco-ios", "cisco-ios")
	p.highlight(list[0], model.HighlightOptions{Mode: "auto", Level: 2})
	p.highlight(list[1], model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{{ID: "cisco-ios", Level: 3}}})
	p.highlight(list[2], model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{{ID: "cisco-ios", Level: 4}}})
	p.setSubject("cisco-ios", func(r *model.RuleSet) { r.Level = 5 })
	p.levels(2, 5, 4)
	p.settled() // connections that are not saved keep their own as well
	p.levels(2, 5, 4)
}

func TestPageWithEverySystem(t *testing.T) {
	p := sit(t)
	p.recognized("cisco-ios", "linux-admin")
	p.setting("Highlighting")
	for _, s := range p.rules.Sets {
		if p.set1(s.ID) == nil {
			t.Error(s.ID)
		}
	}
	seen := map[string]bool{}
	x, y := p.place("Every system")
	roll := func(by float32) {
		p.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(float32(x), float32(y)), Scroll: f32.Pt(0, by)})
		p.look()
	}
	for range 12 {
		for _, w := range p.words {
			seen[w.s] = true
		}
		roll(200)
	}
	for _, s := range p.rules.Sets {
		if !seen[s.Name] {
			t.Errorf("%s is missing", s.Name)
		}
	}
	roll(-9999)
	p.click(p.setName("linux-admin"))
	p.levels(3, 0)
	p.click(p.setName("linux-admin"))
	p.levels(3, 3)
	p.setSubject("cisco-ios", func(r *model.RuleSet) { r.Level = 1 })
	p.levels(1, 3)
	roll(9999)
	p.click("Back to the usual")
	p.levels(3, 3)
	roll(-9999)
	p.click("Color what devices and systems print")
	p.levels(0, 0)
	p.reads("Highlighting is off in every session")
	p.click("Color what devices and systems print")
	p.levels(3, 3)
}

func TestColorsMenu(t *testing.T) {
	p := sit(t)
	p.recognized("cisco-ios", "linux-admin")
	x, y := p.place("Highlighting")
	p.press(x, y, pointer.ButtonSecondary, 0)
	p.click("For " + p.setName("linux-admin"))
	p.levels(3, 0)
	x, y = p.place("Highlighting is off for this system")
	p.press(x, y, pointer.ButtonSecondary, 0)
	p.click("In every session")
	p.levels(0, 0)
	x, y = p.place("Highlighting is off")
	p.press(x, y, pointer.ButtonSecondary, 0)
	p.click("In every session")
	p.levels(3, 0)
}
