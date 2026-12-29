package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A minimized window draws no frames. What sessions send is still dealt with,
// but never while the window is in use.
func TestWorkWithoutFrames(t *testing.T) {
	u := New(func() {}, testCache())
	release := u.Hold()
	defer release()
	defer u.Stop()
	n, using := 0, true // the race detector looks at these too
	add := func() {
		if using {
			t.Error("two at once")
		}
		n++
	}
	u.post(add)
	time.Sleep(3 * noFrame)
	if n != 0 {
		t.Fatal("work was done while the window was in use")
	}
	for i := range 3 {
		using = false
		u.Idle(func() { time.Sleep(4 * noFrame) })
		using = true
		if n != i+1 {
			t.Fatalf("%d of %d done", n, i+1)
		}
		u.post(add)
	}
}

// The same with a real session, that sends more than may wait unread.
func TestOutputWithoutFrames(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{reply: strings.Repeat(strings.Repeat("x", 78)+"\r\n", 80_000) + "the-end\r\n", prompts: true})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	release := p.Hold()
	defer release()
	if err := p.a.Input(v.info.ID, "show\r"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); !strings.Contains(v.all(), "the-end"); {
		if time.Now().After(end) {
			t.Fatal("the output stopped")
		}
		p.Idle(func() { time.Sleep(100 * time.Millisecond) })
	}
}

func TestHiddenFilesAreNotChosen(t *testing.T) {
	s := &filesState{hidden: true}
	s.there.picked, s.there.cursor = []string{".ssh", "notes", ".profile"}, ".ssh"
	s.toggleHidden()
	if s.hidden || strings.Join(s.there.picked, " ") != "notes" || s.there.cursor != "" {
		t.Errorf("%+v", s.there)
	}
}

// Production asks before a script, wherever it is started.
func TestScriptAsksOnProduction(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	session.Production = true
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	path := filepath.Join(t.TempDir(), "hello.js")
	if err := os.WriteFile(path, []byte("print('it ran')"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.runScript(v, v.info.Generation, path, nil)
	p.wait("approval", func() bool { return p.sees("Run script on production?") })
	if len(p.jobs) != 0 {
		t.Fatal("it did not ask")
	}
	p.click("No")
	p.runScript(v, v.info.Generation, path, nil)
	p.wait("second approval", func() bool { return p.sees("Run the script") })
	p.click("Run the script")
	p.wait("the script", func() bool { return p.lastScript.State == "done" })
}

// What was said while the window was minimized can still be read afterwards.
func TestNoticeWithoutFrames(t *testing.T) {
	p := sit(t)
	release := p.Hold()
	defer release()
	p.post(func() { p.say("the copy failed", true) })
	p.Idle(func() { time.Sleep(4 * noFrame) })
	if len(p.toasts) != 1 {
		t.Fatal("nothing was said")
	}
	// As if that was a minute ago.
	n := &p.toasts[0]
	n.made, n.till = n.made.Add(-time.Minute), n.till.Add(-time.Minute)
	p.frame()
	if len(p.toasts) != 1 {
		t.Fatal("the notice is gone before anybody saw it")
	}
	if left := time.Until(p.toasts[0].till); left < 8*time.Second || left > 9*time.Second {
		t.Errorf("it stays for %v", left)
	}
	p.toasts[0].till = time.Now()
	p.frame()
	if len(p.toasts) != 0 {
		t.Error("it stays for good")
	}
}
