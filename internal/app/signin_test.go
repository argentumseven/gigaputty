package app

import (
	"os/user"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
)

// A session without a user name asks for it, remembers it for a reconnect, and
// keeps it only when told to.
func TestNameIsAskedAndKept(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	a, w := open(t)
	s := sshd(t)
	s.Username = ""
	saved, err := a.SaveSession(s, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	asked := func() (n int) {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, q := range w.asked {
			if strings.HasPrefix(q, "login ") {
				n++
			}
		}
		return n
	}
	w.reply["login"] = map[string]any{"username": me.Username}
	id := connect(t, a, w, saved)
	a.Disconnect(id)
	w.wait("the end", func() bool { return w.tabs[id].State == "closed" && !w.tabs[id].Ended })
	if err := a.Start(id, 80, 24); err != nil {
		t.Fatal(err)
	}
	w.wait("the connection again", func() bool { return w.tabs[id].State == "open" })
	if n := asked(); n != 1 {
		t.Errorf("asked %d times", n)
	}
	if x, _ := a.session(saved.ID); x.Username != "" {
		t.Error("the name was saved without being asked to")
	}
	// Another tab is a new question, with the answer already in it.
	w.mu.Lock()
	w.reply["login"] = map[string]any{"username": me.Username, "saveName": true}
	w.mu.Unlock()
	id = connect(t, a, w, saved)
	if n := asked(); n != 2 || !strings.Contains(w.asked[len(w.asked)-1], `"suggest":"`+me.Username+`"`) {
		t.Errorf("asked %d times, the last with %s", n, w.asked[len(w.asked)-1])
	}
	if x, _ := a.session(saved.ID); x.Username != me.Username {
		t.Error("the name was not saved")
	}
	// Leaving the shell is a usual end, losing the connection is not.
	time.Sleep(2100 * time.Millisecond)
	a.Input(id, "exit\r")
	w.wait("the shell to end", func() bool { return w.tabs[id].State == "closed" })
	if i := w.tabs[id]; !i.Ended || i.Error != "" {
		t.Errorf("%+v", i)
	}
}

func TestCodesAreChecked(t *testing.T) {
	a, _ := open(t)
	bad, good := "not a secret!", "otpauth://totp/Fw:admin?secret=GEZDGNBVGY3TQOJQ&issuer=Fw"
	if _, err := a.SaveSession(model.Session{Host: "fw"}, Passwords{Code: &bad}); err == nil || strings.Contains(err.Error(), bad) {
		t.Error(err)
	}
	if tree, _ := a.store.Sessions(); len(tree.Sessions) != 0 {
		t.Error("the session was saved")
	}
	if c, err := a.TryCode(good); err != nil || len(c.Code) != 6 || c.Issuer != "Fw" || c.Name != "admin" {
		t.Error(c, err)
	}
}
