package app

import (
	"os/user"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
)

// What was connected to is kept, also when it is not saved. A failed attempt is not.
func TestRecent(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	a, w := open(t)
	s := sshd(t)
	s.ID, s.Username = "", ""
	w.reply["login"] = map[string]any{"username": me.Username}
	id := connect(t, a, w, s)
	r := a.store.Recent()
	if len(r) != 1 || r[0].Session == nil || r[0].Session.Username != me.Username || r[0].Session.Port != s.Port {
		t.Fatalf("%+v", r)
	}
	bad := model.Session{Name: "gone", Protocol: "ssh", Host: "127.0.0.1", Port: 1, Username: "x"}
	info, _ := a.NewTab("", &bad)
	a.Start(info.ID, 80, 24)
	w.wait("the failure", func() bool { return w.tabs[info.ID].State == "closed" })
	connect(t, a, w, shell(t))
	if r = a.store.Recent(); len(r) != 1 {
		t.Errorf("a failure or a local shell is kept: %+v", r)
	}
	// Saving it makes the open tab one of the session.
	x := *r[0].Session
	x.Name, x.Username = "server", ""
	saved, err := a.SaveSession(x, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	if w.wait("the tab", func() bool { return w.tabs[id].Session.ID == saved.ID }); w.tabs[id].State != "open" {
		t.Error(w.tabs[id].State)
	}
	if r = a.store.Recent(); len(r) != 1 || r[0].ID != saved.ID || r[0].Session != nil {
		t.Errorf("%+v", r)
	}
	if err := a.ForgetRecent([]model.Session{saved}); err != nil || len(a.store.Recent()) != 0 {
		t.Error(err, a.store.Recent())
	}
}

// slow delays what was read while a connection was open, as a busy window does.
type slow struct{ *window }

func (w slow) Emit(event string, data any) {
	if i, ok := data.(TabInfo); ok && i.State == "open" {
		time.Sleep(30 * time.Millisecond)
	}
	w.window.Emit(event, data)
}

// After a disconnect the window shows it, and nothing connects again by itself.
func TestDisconnectIsShown(t *testing.T) {
	a, w := open(t)
	a.shell = slow{w}
	w.reply["secret"] = map[string]any{"value": "pw"}
	s := model.Session{Name: "sw-01", Protocol: "ssh", Host: "127.0.0.1", Port: talker(t, "SSH-2.0-Cisco-1.25", "sw-01#", 0), Username: "admin", AutoReconnect: true}
	id := connect(t, a, w, s)
	for range 3 {
		a.Disconnect(id)
		time.Sleep(200 * time.Millisecond)
		w.mu.Lock()
		if i := w.tabs[id]; i.State != "closed" || i.Status != "" {
			t.Errorf("%s, %q", i.State, i.Status)
		}
		w.mu.Unlock()
		a.Start(id, 80, 24)
		w.wait("the connection", func() bool { return w.tabs[id].State == "open" })
	}
}
