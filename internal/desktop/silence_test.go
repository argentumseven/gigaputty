package desktop

import (
	"testing"
	"time"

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
