package desktop

import (
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/model"
)

// Someone who waits for a long command works on something else meanwhile. So
// it can be heard, the system points at the window, and the tile tells it until
// someone comes back.
func TestCalledWhenTheOutputStops(t *testing.T) {
	heard, called := make(chan bool, 9), 0
	oldSound, oldFor := sound, quietFor
	sound, quietFor = func() { heard <- true }, 300*time.Millisecond
	defer func() { sound, quietFor = oldSound, oldFor }()
	p := sit(t)
	p.Attention = func() { called++ }
	s := p.terminal()
	other := p.launch(model.Session{Name: "other", Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "sh"}}, false)
	p.wait("the other shell", func() bool { return other.info.State == "open" })
	p.selectTab(other)
	p.look()

	s.tellWhenQuiet()
	p.look()
	if !p.reads("Waits for silence") {
		t.Error("the tile does not tell that it waits")
	}
	for range 4 { // output goes on
		time.Sleep(150 * time.Millisecond)
		s.heard()
		p.look()
	}
	if called != 0 || !s.silent.IsZero() {
		t.Fatal("it calls before the output stops")
	}
	stopped := func() bool { return !s.silent.IsZero() }
	p.wait("the call", stopped)
	p.look()
	select {
	case <-heard:
	case <-time.After(3 * time.Second):
		t.Error("nothing can be heard")
	}
	if called != 1 || !s.alert || s.quiet || !p.reads("Output stopped "+s.silent.Format("15:04")) {
		t.Errorf("called %d times, alert %v, still waits %v", called, s.alert, s.quiet)
	}
	// Work in another tile does not take it away, coming back does.
	other.typed()
	p.look()
	if !p.reads("Output stopped ") {
		t.Error("the tile forgets it too early")
	}
	p.selectTab(s)
	p.look()
	if p.reads("Output stopped ") || s.alert {
		t.Error("it stays when someone is there")
	}

	// In the tile itself the next key takes it away.
	s.tellWhenQuiet()
	p.wait("the next call", stopped)
	p.look()
	if !p.reads("Output stopped ") {
		t.Error("the tile in use does not tell it")
	}
	s.typed()
	p.look()
	if p.reads("Output stopped ") {
		t.Error("it stays after a key")
	}
	<-heard

	// Without a bell it is not heard, but still seen.
	p.state.Settings.BellStyle = "none"
	s.tellWhenQuiet()
	p.wait("the silent call", stopped)
	if called != 3 || len(heard) != 0 {
		t.Errorf("called %d times, heard %d", called, len(heard))
	}
	s.tellWhenQuiet()
	s.tellWhenQuiet() // changed their mind
	time.Sleep(2 * quietFor)
	p.look()
	if called != 3 {
		t.Error("it calls though nobody waits")
	}
}

// Wherever the tab is, something on screen tells that it calls, until someone
// goes there. Each of the themes keeps it readable.
func TestCallIsSeenFromElsewhere(t *testing.T) {
	oldSound, oldFor := sound, quietFor
	heard := make(chan bool, 99)
	sound, quietFor = func() { heard <- true }, 200*time.Millisecond
	defer func() { sound, quietFor = oldSound, oldFor }()
	p := sit(t)
	called := 0
	p.Attention = func() { called++ }
	shell := func(name string) *tab {
		s := p.launch(model.Session{Name: name, Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "sh"}}, false)
		p.wait("the shell", func() bool { return s.info.State == "open" })
		p.look()
		return s
	}
	calls := func(x *tab) {
		t.Helper()
		x.tellWhenQuiet()
		p.wait("the call", x.calls)
		p.toasts = nil
		p.look()
	}
	// marked are the names that stand on the color of a call.
	marked := func() (out []string) {
		p.look()
		for _, w := range p.words {
			if w.ink == inkOn(p.warn) && (strings.Contains(w.s, "-") || strings.HasPrefix(w.s, "Workspace ") || strings.HasPrefix(w.s, "Output ")) {
				out = append(out, w.s)
			}
		}
		return out
	}
	expect := func(what string, want ...string) {
		t.Helper()
		if got := marked(); !slices.Equal(got, want) {
			t.Errorf("%s: marked %q, want %q", what, got, want)
		}
	}
	a, b, c := shell("a-web"), shell("b-db"), shell("c-long")
	p.selectTab(a)
	expect("nobody waits")
	calls(c)
	at := "Output stopped " + c.silent.Format("15:04")
	expect("its own tile", at)
	p.command("fill")
	expect("another tile fills the workspace", "c-long")
	p.command("fill")
	p.ws().move(c, p.ws().of(a), sideCenter)
	p.selectTab(a)
	calls(c)
	expect("behind another tab", "c-long")
	p.addSpace()
	d := shell("d-other")
	expect("in another workspace", "Workspace 1")
	p.showSpace(0)
	expect("back in the workspace", "c-long")
	p.selectTab(c)
	expect("seen")
	if c.alert || c.calls() {
		t.Error("it still calls")
	}

	// What does not fit any more is behind a button, which tells it then.
	p.size = image.Pt(1000, 640)
	p.showSpace(1)
	calls(b)
	for range 3 {
		p.addSpace()
	}
	p.look()
	if p.sees("Workspace 1") {
		t.Fatal("all workspaces fit")
	}
	all := p.buttons["spaces-all"].place
	p.press((all.Min.X+all.Max.X)/2, (all.Min.Y+all.Max.Y)/2, pointer.ButtonPrimary, 0)
	if !p.sees("Workspace 1") || !p.sees("Output stopped") {
		t.Errorf("the menu of all workspaces does not tell it: %s", p.all())
	}
	p.closePopover()
	p.selectTab(b)

	// The end of the connection is the end of the output as well.
	p.selectTab(a)
	earlier := called
	b.tellWhenQuiet()
	p.a.Disconnect(b.info.ID)
	p.wait("the call after the end", b.calls)
	if called != earlier+1 {
		t.Errorf("called %d times", called-earlier)
	}
	// Nobody is called for a tab that is closed.
	d.tellWhenQuiet()
	p.closeTab(d)
	p.look()
	p.click("Close")
	p.wait("the end of the tab", func() bool { return p.spaceOf(d) < 0 })
	before := called
	time.Sleep(2 * quietFor)
	p.look()
	if called != before {
		t.Error("calls for a closed tab")
	}

	// It can be heard and not be read from a locked window.
	a.tellWhenQuiet()
	loud := len(heard)
	g := p.lockWindow()
	p.wait("the call while locked", a.calls)
	time.Sleep(50 * time.Millisecond)
	if called != before+1 || len(heard) != loud+1 || len(g.toasts) != 0 {
		t.Errorf("locked: called %d, heard %d, toasts %v", called-before, len(heard)-loud, g.toasts)
	}
}

// Dark letters on a light mark and light ones on a dark mark.
func TestMarksAreReadable(t *testing.T) {
	p := sit(t)
	for name := range themes {
		for _, light := range []bool{false, true} {
			p.UI.look = name
			p.setLight(light)
			p.look()
			for what, bg := range map[string]ink{"warn": p.warn, "keys": p.castMarker} {
				if n := contrast(inkOn(bg), bg); n < 4.5 {
					t.Errorf("%s, light %v, %s: contrast %.1f", name, light, what, n)
				}
			}
		}
	}
}
