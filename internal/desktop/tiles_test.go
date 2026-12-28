package desktop

import (
	"encoding/json"
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// open starts sessions that never answer.
func (p *person) open(names ...string) []*tab {
	p.t.Helper()
	var out []*tab
	for _, n := range names {
		t := p.launch(model.Session{Protocol: "ssh", Name: n, Host: "offline.test", Port: 22}, false)
		if t == nil {
			p.t.Fatal("no tab for " + n)
		}
		p.look()
		out = append(out, t)
	}
	return out
}

// plan is what is on screen, and what waits.
func (p *person) plan() string {
	w := p.ws()
	s := w.drawn()
	if why := p.sound(); why != "" {
		p.t.Helper()
		p.t.Fatalf("%s: %s", why, s)
	}
	return s
}

func (w *space) drawn() string {
	var walk func(n *node) string
	walk = func(n *node) string {
		if n == nil {
			return "-"
		}
		var parts []string
		if n.dir == "" {
			for _, t := range n.tabs {
				parts = append(parts, firstIf(t.blank, "_", t.title()))
			}
			return strings.Join(parts, "+")
		}
		for _, k := range n.kids {
			parts = append(parts, walk(k))
		}
		return n.dir + "(" + strings.Join(parts, " ") + ")"
	}
	s := walk(w.root)
	if w.full {
		s = "full " + s
	}
	for i, l := range w.wait {
		s += firstIf(i == 0, " | ", " ") + walk(l)
	}
	return s
}

func (p *person) planned(want string) {
	p.t.Helper()
	if got := p.plan(); got != want {
		p.t.Fatalf("the tiles are %s, not %s", got, want)
	}
}

// inBar is where a session is in the bar above the tiles.
func (p *person) inBar(t *tab) image.Point {
	p.t.Helper()
	b := p.buttons["session"+digits(t.order)]
	if b == nil || b.frame != p.UI.frame {
		p.t.Fatalf("%s is not in the bar: %s", t.label(), p.all())
	}
	return b.place.Min.Add(image.Pt(30, 13))
}

// at is a place in the tile of a tab, as shares of its size.
func (p *person) at(t *tab, x, y float64) image.Point {
	p.t.Helper()
	b := p.buttons["tile"+p.ws().root.of(t).id+"head"]
	if b == nil || b.frame != p.UI.frame {
		p.t.Fatalf("%s is not on screen", t.label())
	}
	h, all := 0.0, float64(p.area.Y)
	if p.ws().hides() {
		all -= float64(listHigh + p.between)
	}
	for _, l := range p.ws().root.places(0, 0, float64(p.area.X), all) {
		if slices.Contains(l.n.tabs, t) {
			h = l.h
		}
	}
	if p.ws().full {
		h = all
	}
	return b.place.Min.Add(image.Pt(int(float64(b.place.Dx())*x), int(h*y)))
}

func (p *person) drags(from, to image.Point) {
	p.point(pointer.Move, 0, from.X, from.Y, 0)
	p.point(pointer.Press, pointer.ButtonPrimary, from.X, from.Y, 0)
	for i := 1; i <= 4; i++ {
		d := to.Sub(from)
		p.point(pointer.Move, pointer.ButtonPrimary, from.X+d.X*i/4, from.Y+d.Y*i/4, 0)
	}
	p.point(pointer.Move, pointer.ButtonPrimary, to.X, to.Y, 0)
	p.point(pointer.Release, 0, to.X, to.Y, 0)
	p.look()
}

func (p *person) clicks(at image.Point) { p.press(at.X, at.Y, pointer.ButtonPrimary, 0) }

// Whatever is opened gets a tile, or an entry of its own in the bar. Two
// sessions never share a tile without being told to.
func TestSessionsNeverShareATile(t *testing.T) {
	for _, size := range []image.Point{{1360, 860}, {1920, 1080}, {1024, 700}, {720, 460}} {
		p := sit(t)
		p.size = size
		p.look()
		var all []*tab
		for i := range 14 {
			all = append(all, p.open("host-"+digits(i))...)
			w := p.ws()
			p.plan()
			for _, l := range w.tiles() {
				if len(l.tabs) > 1 {
					t.Fatalf("%v: %d sessions share a tile: %s", size, len(l.tabs), w.drawn())
				}
			}
			if w.focus != all[i] || w.root.of(all[i]) == nil {
				t.Fatalf("%v: what was just opened is not on screen: %s", size, w.drawn())
			}
			for _, l := range w.root.places(0, 0, float64(p.area.X), float64(p.area.Y)) {
				if len(w.root.leaves()) > 1 && (l.w < float64(usable.X) || l.h < float64(usable.Y)) {
					t.Fatalf("%v: %s is only %.0f by %.0f: %s", size, l.n.active.title(), l.w, l.h, w.drawn())
				}
			}
			for _, x := range all {
				if w.root.of(x) == nil && !p.sees(x.title()) && p.buttons["sessions-all"] == nil {
					t.Fatalf("%v: %s waits, but nothing shows it: %s", size, x.title(), p.all())
				}
			}
		}
		t.Logf("%v: %s", size, p.plan())
		// All of them connect, also those that are not on screen.
		p.wait("every session to be tried", func() bool {
			return !slices.ContainsFunc(all, func(x *tab) bool { return x.info.State == "new" })
		})
		// Closing one lets the next one in, until nothing is left.
		for len(all) > 0 {
			x := p.ws().focus
			p.command("close")
			p.look()
			if p.sees("still open") {
				p.key(key.NameReturn, 0)
			}
			p.wait("the tab to be gone", func() bool { return p.spaceOf(x) < 0 })
			p.plan()
			all = slices.DeleteFunc(all, func(o *tab) bool { return o == x })
			if n := len(p.ws().wait); n > 0 && len(all) <= 1 {
				t.Fatalf("%d wait without a reason", n)
			}
		}
	}
}

func TestBarAboveTheTiles(t *testing.T) {
	p := sit(t)
	list := p.open("aa", "bb", "cc", "dd")
	a, b, c, d := list[0], list[1], list[2], list[3]
	if p.ws().hides() {
		t.Fatal("a bar without a need: " + p.plan())
	}
	p.showAll()
	p.arrange("cols")
	p.look()
	for i, x := range list { // to a known order
		if at := p.ws().root.leaves()[i]; at != p.ws().root.of(x) {
			swapTiles(at, p.ws().root.of(x))
		}
	}
	p.look()
	p.planned("row(aa bb cc dd)")

	// One fills the workspace: all four are in the bar, each by its own name.
	p.selectTab(b)
	p.fill1full()
	p.planned("full row(aa bb cc dd)")
	for _, x := range list {
		p.inBar(x)
	}
	p.clicks(p.inBar(c))
	if p.ws().focus != c || !p.ws().full {
		t.Fatal("a click does not show it: " + p.plan())
	}
	// Drag another one beside it: just those two, the others wait.
	p.drags(p.inBar(a), p.at(c, .95, .5))
	p.planned("row(cc aa) | bb dd")
	p.inBar(b)
	p.inBar(d)
	// A click on one that waits takes the place of the one with the keys.
	p.clicks(p.inBar(d))
	p.planned("row(cc dd) | bb aa")
	// Drop one in the middle of the other: it takes that place.
	p.drags(p.inBar(b), p.at(c, .5, .5))
	p.planned("row(bb dd) | aa cc")
	// And below.
	p.drags(p.inBar(a), p.at(d, .5, .95))
	p.planned("row(bb col(dd aa)) | cc")
	// Back into the bar.
	p.drags(p.at(d, .3, .02), p.inBar(c))
	p.planned("row(bb aa) | cc dd")
	// The order in the bar stays as it was, whatever is on screen.
	if x := []int{p.inBar(a).X, p.inBar(b).X, p.inBar(c).X, p.inBar(d).X}; !slices.IsSorted(x) {
		t.Fatalf("the bar is out of order: %v", x)
	}
	p.drags(p.inBar(d), p.inBar(a).Sub(image.Pt(22, 0)))
	if p.inBar(d).X > p.inBar(a).X {
		t.Fatal("an entry cannot be moved in the bar")
	}
	p.planned("row(bb aa) | cc dd")
	p.showAll()
	p.look()
	if p.ws().hides() || len(p.ws().root.leaves()) != 4 {
		t.Fatal("not all have a tile: " + p.plan())
	}
	// Two tiles are swapped in the middle, and nothing is stacked by a near miss.
	p.arrange("cols")
	p.look()
	was := p.plan()
	p.drags(p.at(a, .3, .02), p.at(b, .5, .5))
	if got := p.plan(); got == was || strings.Contains(got, "+") {
		t.Fatal("no swap: " + got)
	}
}

// A tile is moved by any part of its title bar.
func TestTileMovesByItsWholeTitleBar(t *testing.T) {
	p := sit(t)
	list := p.open("aa", "bb")
	a, b := list[0], list[1]
	a.info.Session.Criticality, a.info.Session.Production = 7, true
	p.look()
	for x := .02; x < .75; x += .02 {
		was := p.plan()
		p.drags(p.at(a, x, .02), p.at(b, .5, .5))
		if got := p.plan(); got == was {
			t.Errorf("not from %.0f%% of its width", x*100)
		}
		if p.top() != nil || p.pop != nil {
			t.Fatalf("it opens something at %.0f%%: %s", x*100, p.all())
		}
	}
}

func (p *person) fill1full() { p.command("fill"); p.look() }

// Opening while one tile fills the workspace keeps it that way, unless it is
// told to go beside.
func TestOpenBesideTheFullTile(t *testing.T) {
	p := sit(t)
	p.open("aa", "bb", "cc")
	p.fill1full()
	p.open("dd")
	if w := p.ws(); !w.full || w.focus.title() != "dd" || len(w.tiles()) != 4 {
		t.Fatal(p.plan())
	}
	p.launchAt(model.Session{Protocol: "ssh", Name: "ee", Host: "offline.test", Port: 22}, false, sideRight)
	p.look()
	if s := p.plan(); !strings.HasPrefix(s, "row(dd ee) | ") {
		t.Fatal("the two are not side by side: " + s)
	}
	// Alt+Z has all of them on screen again.
	p.fill1full()
	p.fill1full()
	if len(p.ws().all()) != 5 {
		t.Fatal(p.plan())
	}
}

func TestStackComesApart(t *testing.T) {
	p := sit(t)
	list := p.open("aa", "bb")
	for _, n := range []string{"cc", "dd"} {
		p.launchAt(model.Session{Protocol: "ssh", Name: n, Host: "offline.test", Port: 22}, false, sideCenter)
		p.look()
	}
	p.planned("row(aa bb+cc+dd)")
	l := p.ws().root.of(list[1])
	if b := p.buttons["tile"+l.id+"split"]; b == nil {
		t.Fatal("no button to take the stack apart")
	} else {
		p.clicks(b.place.Min.Add(image.Pt(8, 8)))
	}
	for _, l := range p.ws().tiles() {
		if len(l.tabs) > 1 {
			t.Fatal("still stacked: " + p.plan())
		}
	}
	// A layout gives each a tile, also when they were stacked.
	for _, how := range []string{"cols", "grid", "main", "left"} {
		for _, x := range p.ws().all() {
			if x != list[0] {
				p.ws().move(x, p.ws().of(list[0]), sideCenter)
			}
		}
		p.look()
		p.arrange(how)
		p.look()
		if w := p.ws(); len(w.root.leaves()) != 4 || len(w.wait) != 0 {
			t.Fatalf("%s: %s", how, p.plan())
		}
	}
}

// Many in one layout: as many as stay legible, the rest is in the bar.
func TestLayoutOfMany(t *testing.T) {
	p := sit(t)
	var names []string
	for i := range 16 {
		names = append(names, fmt.Sprintf("host-%02d", i))
	}
	list := p.open(names...)
	for _, how := range []string{"cols", "grid", "main", "left"} {
		p.selectTab(list[13])
		p.arrange(how)
		p.look()
		w := p.ws()
		if w.focus != list[13] || w.root.of(list[13]) == nil {
			t.Errorf("%s hides the focused one: %s", how, p.plan())
		}
		if len(w.all()) != 16 {
			t.Errorf("%s: %s", how, p.plan())
		}
		for _, l := range w.root.places(0, 0, float64(p.area.X), float64(p.area.Y-listHigh)) {
			if l.w < float64(smallest.X)-1 || l.h < float64(smallest.Y)-1 {
				t.Errorf("%s: a tile of %.0f by %.0f", how, l.w, l.h)
			}
		}
	}
	// The menu at the end of the bar has those without room.
	p.size = image.Pt(900, 700)
	p.look()
	b := p.buttons["sessions-all"]
	if b == nil || b.frame != p.UI.frame {
		t.Fatal("no menu for the others")
	}
	p.clicks(b.place.Min.Add(image.Pt(10, 10)))
	for _, n := range names {
		p.expect(n)
	}
	p.click("host-05")
	if p.ws().focus != list[5] {
		t.Error("the menu does not go there")
	}
	p.plan()
}

// What waits is still there after a restart, in the same order. Stacks of
// earlier versions come apart.
func TestWaitingTilesAreSaved(t *testing.T) {
	p := sit(t)
	cfg := p.state.Settings
	cfg.RestoreTabs = true
	if err := p.a.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	p.drain()
	for i := range 8 {
		s, err := p.a.SaveSession(model.Session{Protocol: "ssh", Name: "host-" + digits(i), Host: "offline.test", Port: 22}, app.Passwords{})
		if err != nil {
			t.Fatal(err)
		}
		p.launch(s, false)
		p.look()
	}
	w := p.ws()
	w.reorder(w.ordered()[7], w.ordered()[0])
	p.look()
	was, order := p.plan(), ""
	for _, x := range w.ordered() {
		order += x.title() + " "
	}
	if len(w.wait) == 0 {
		t.Fatal("none waits: " + was)
	}
	again := func() {
		p.save()
		for id := range p.tabs {
			p.a.CloseTab(id)
		}
		p.look()
		p.restore()
		p.look()
	}
	again()
	p.planned(was)
	got := ""
	for _, x := range p.ws().ordered() {
		got += x.title() + " "
	}
	if got != order {
		t.Errorf("the bar was %s, now it is %s", order, got)
	}
	for _, x := range p.tabs {
		if x.info.State != "closed" || x.started {
			t.Errorf("%s connects by itself after a restart", x.title())
		}
	}
	// As an earlier version saved it: two sessions in one tile, by accident.
	var m map[string]any
	if err := json.Unmarshal(p.memory(), &m); err != nil {
		t.Fatal(err)
	}
	var ids []any
	for id := range m["tabs"].(map[string]any) {
		ids = append(ids, id)
	}
	m["spaces"] = []any{map[string]any{"name": "Old", "focus": ids[1], "root": map[string]any{"kind": "leaf", "tabs": ids, "active": ids[1]}}}
	raw, _ := json.Marshal(m)
	if err := p.a.SetUIState("open", raw); err != nil {
		t.Fatal(err)
	}
	for id := range p.tabs {
		p.a.CloseTab(id)
	}
	p.look()
	p.restore()
	p.look()
	if w := p.ws(); strings.Contains(p.plan(), "+") || len(w.all()) != 8 || len(w.wait) != 7 {
		t.Errorf("the old stack is now %s", p.plan())
	}
}
