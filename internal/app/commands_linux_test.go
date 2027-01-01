package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/history"

	"github.com/argentumseven/gigaputty/internal/vault"
)

func commands(a *App, id string) (out []string) {
	l, _ := a.Commands(id)
	for _, e := range l.List {
		s := e.Command
		if len(e.Path) > 0 {
			s = strings.Join(e.Path, " > ") + " > " + s
		}
		if e.Cut {
			s += " (cut)"
		}
		out = append(out, e.Level+": "+s)
	}
	return out
}

// give types a command and waits for the next prompt.
func give(a *App, w *window, id string, all ...string) {
	w.t.Helper()
	for _, c := range all {
		n := len(w.text(id))
		a.Input(id, c)
		w.wait("the echo of "+c, func() bool { return strings.Contains(w.text(id)[n:], c) })
		n = len(w.text(id))
		a.Input(id, "\r")
		w.wait("the prompt after "+c, func() bool { return strings.Contains(w.text(id)[n:], "sw-01") && strings.HasSuffix(w.text(id), "#") })
	}
}

func alike(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The commands of a device on a serial line, also with messages in between, and
// after far more output than what stays in memory.
func TestCommandsOnAConsole(t *testing.T) {
	for _, kind := range []string{"serial", "telnet"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			a, w := open(t)
			c := &console{}
			s := c.serial
			if kind == "telnet" {
				s = c.telnet
			}
			id := connect(t, a, w, s(t))
			w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
			give(a, w, id, "conf t")
			c.message() // the prompt is not written again
			give(a, w, id, "interface Gi1/0/3")
			a.Input(id, "shut")
			w.wait("the echo", func() bool { return strings.HasSuffix(w.text(id), "shut") })
			c.message()
			give(a, w, id, "down")
			give(a, w, id, "end", "username a secret Hunter2")
			want := []string{"enable: conf t", "config: interface Gi1/0/3", ": COMMAND HIDDEN", "config: interface Gi1/0/3 > end", ": COMMAND HIDDEN"}
			alike(t, commands(a, id), want...)
			a.Input(id, "long x\r")
			w.wait("the long answer", func() bool { return strings.HasSuffix(w.text(id), "29999 x\r\nsw-01#") })
			want = append(want, ": COMMAND HIDDEN")
			alike(t, commands(a, id), want...)
			tab, _ := a.tab(id)
			if _, _, oldest := tab.stream.Lines(0); oldest < 1000 {
				t.Fatalf("the first output is still there: %d", oldest)
			}
			// Connecting again keeps them, closing the tab does not.
			a.Disconnect(id)
			w.wait("the end", func() bool { return w.tabs[id].State == "closed" })
			alike(t, commands(a, id), want...)
			a.CloseTab(id)
			tab.mu.Lock()
			if got := tab.kept.All(0, nil, nil, "", 0); len(got) != 0 || tab.spots != nil || tab.stream.Tail(100) != "" && strings.Contains(tab.stream.Tail(100), "x") {
				t.Errorf("something is left: %v %q", got, tab.stream.Tail(100))
			}
			tab.mu.Unlock()
			nothingOnDisk(t, a, "Hunter2", "Gi1/0/3")
			if n := files(a); n != 0 {
				t.Errorf("%d files", n)
			}
		})
	}
}

func files(a *App) int {
	l, _ := filepath.Glob(filepath.Join(a.memory.saved.Dir, "*"))
	return len(l)
}

func nothingOnDisk(t *testing.T, a *App, secrets ...string) {
	t.Helper()
	filepath.WalkDir(a.store.Dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			for _, s := range secrets {
				if strings.Contains(string(b), s) {
					t.Errorf("%s is in %s", s, p)
				}
			}
		}
		return nil
	})
}

func TestPurgeCommands(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	c, d := &console{}, &console{}
	id, other := connect(t, a, w, c.telnet(t)), connect(t, a, w, d.telnet(t))
	for _, x := range []string{id, other} {
		w.wait("the prompt", func() bool { return strings.Contains(w.text(x), "sw-01#") })
	}
	give(a, w, id, "username a secret Hunter2", "conf t")
	give(a, w, other, "show clock")
	if err := a.PurgeCommands(id, false); err != nil {
		t.Fatal(err)
	}
	alike(t, commands(a, id))
	alike(t, commands(a, other), "enable: show clock")
	give(a, w, id, "end")
	alike(t, commands(a, id), "config: end")
	tab, _ := a.tab(id)
	if !strings.Contains(tab.stream.Tail(100), "Hunter2") {
		t.Error("the output went too")
	}
	a.PurgeCommands(id, true)
	if strings.Contains(tab.stream.Tail(100), "Hunter2") {
		t.Error("the output is still there")
	}
	give(a, w, id, "show users")
	// Clearing the output keeps the commands.
	if err := a.ClearOutput(id); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(tab.stream.Tail(100), "show") {
		t.Error("the output is still there")
	}
	give(a, w, id, "show clock")
	alike(t, commands(a, id), "enable: show users", "enable: show clock")
	if err := a.ClearKept("commands"); err != nil {
		t.Fatal(err)
	}
	alike(t, commands(a, id))
	alike(t, commands(a, other))
}

// Nothing is remembered when the user or the administrator does not want it.
func TestCommandsOff(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	c := &console{}
	id := connect(t, a, w, c.telnet(t))
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
	give(a, w, id, "show clock")
	set := func(how string) {
		s := a.settings()
		s.Terminal.Commands = how
		if err := a.SaveSettings(s); err != nil {
			t.Fatal(err)
		}
	}
	set(keepOff)
	give(a, w, id, "show users")
	alike(t, commands(a, id))
	tab, _ := a.tab(id)
	tab.mu.Lock()
	if len(tab.spots) != 0 {
		t.Error("it remembers where something was typed")
	}
	tab.mu.Unlock()
	if w.tabs[id].Commands != keepOff {
		t.Error("the window does not know")
	}
	set("")
	alike(t, commands(a, id))
	give(a, w, id, "show version")
	alike(t, commands(a, id), "enable: show version")
	a.admin.Off = []string{"commandHistory"}
	set("")
	alike(t, commands(a, id))
	// Without a place for the key nothing is saved.
	a.admin.Off = []string{"savedPasswords"}
	tab.mu.Lock()
	tab.session.ID, tab.term.Commands = "x", keepSaved
	if tab.keeps() != keepSession {
		t.Error(tab.keeps())
	}
	tab.mu.Unlock()
}

// Between sessions, encrypted.
func TestSavedCommands(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	w.says("vault-new", protection)
	w.says("vault", protection.Passphrase)
	start := func() (string, *console) {
		c := &console{}
		s := c.telnet(t)
		s.Terminal.Commands = keepSaved
		if l := a.State().Sessions; len(l) > 0 {
			s.ID = l[0].ID
		}
		saved, err := a.SaveSession(s, Passwords{})
		if err != nil {
			t.Fatal(err)
		}
		info, err := a.NewTab(saved.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		a.Start(info.ID, 100, 30)
		w.wait("the prompt", func() bool { return strings.Contains(w.text(info.ID), "sw-01#") })
		w.wait("the vault", func() bool { return a.vault.Status().Mode != vault.ModeNone })
		return info.ID, c
	}
	id, _ := start()
	give(a, w, id, "conf t", "interface Gi1/0/3", "end", "username a secret Hunter2")
	if w.tabs[id].Commands != keepSaved {
		t.Error(w.tabs[id].Commands)
	}
	a.VaultLock() // what comes later is saved all the same
	a.CloseTab(id)
	if files(a) != 1 {
		t.Fatalf("%d files", files(a))
	}
	nothingOnDisk(t, a, "Hunter2", "Gi1/0/3", "interface")

	id, _ = start()
	give(a, w, id, "show clock")
	alike(t, commands(a, id), "enable: show clock")
	list := func() (out []string, x EarlierCommands) {
		x, err := a.EarlierCommands(id)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range x.Visits {
			for _, e := range r.List {
				out = append(out, e.Command)
			}
			out = append(out, "--")
		}
		return out, x
	}
	got, x := list()
	alike(t, got, "conf t", "interface Gi1/0/3", "end", "COMMAND HIDDEN", "--")
	if e := x.Visits[0].List[2]; e.Level != "config" || !slices.Equal(e.Path, []string{"interface Gi1/0/3"}) || time.Since(time.UnixMilli(e.At)) > time.Minute || e.RowsBack != 0 {
		t.Errorf("%+v", e)
	}
	// What this tab has saved is not among the earlier ones.
	tab, _ := a.tab(id)
	tab.mu.Lock()
	tab.take(true)
	tab.mu.Unlock()
	tab.save()
	got, _ = list()
	alike(t, got, "conf t", "interface Gi1/0/3", "end", "COMMAND HIDDEN", "--")
	key, _ := a.vault.Get(commandKey)
	k, err := history.ParseKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if visits, _, _ := a.memory.saved.Read(k, tab.session.ID); len(visits) != 2 {
		t.Errorf("%d", len(visits))
	}
	// It asks for the passphrase when the vault is locked.
	a.VaultLock()
	n := len(w.asked)
	if got, _ := list(); len(got) != 5 || len(w.asked) != n+1 {
		t.Errorf("%v, asked %d times", got, len(w.asked)-n)
	}
	for _, s := range must(a.SavedSecrets()) {
		if s.Key == commandKey && (s.Gone || s.Kind != "Key of saved commands") {
			t.Errorf("%+v", s)
		}
	}
	for _, x := range must(a.Kept()) {
		if x.ID == "commands" && (x.Count != 1 || x.Size == 0) {
			t.Errorf("%+v", x)
		}
	}
	// Purging the tab takes them as well.
	if err := a.PurgeCommands(id, false); err != nil {
		t.Fatal(err)
	}
	got, _ = list()
	alike(t, got)
	if files(a) != 0 {
		t.Error("the file is still there")
	}
	// And so do deleting the session, and emptying the vault.
	give(a, w, id, "show users")
	a.CloseTab(id)
	if files(a) != 1 {
		t.Fatal("not saved")
	}
	if err := a.DeleteSessions([]string{tab.session.ID}); err != nil || files(a) != 0 {
		t.Errorf("%v, %d files", err, files(a))
	}
	id, _ = start()
	give(a, w, id, "show users")
	a.CloseTab(id)
	if err := a.VaultReset(); err != nil || files(a) != 0 {
		t.Errorf("%v, %d files", err, files(a))
	}
	nothingOnDisk(t, a, "Hunter2")
}

// Without the vault nothing is saved, and the pane can say so.
func TestCommandsWithoutTheVault(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	c := &console{}
	s := c.telnet(t)
	s.Terminal.Commands = keepSaved
	saved, err := a.SaveSession(s, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	info, _ := a.NewTab(saved.ID, nil)
	a.Start(info.ID, 100, 30)
	w.wait("the question", func() bool { return len(w.asked) > 0 && strings.HasPrefix(w.asked[0], "vault-new") })
	w.wait("the prompt", func() bool { return strings.Contains(w.text(info.ID), "sw-01#") })
	give(a, w, info.ID, "show clock")
	tab, _ := a.tab(info.ID)
	tab.mu.Lock()
	tab.take(true)
	tab.mu.Unlock()
	tab.save()
	if l, _ := a.Commands(info.ID); l.Unsaved == "" || len(l.List) != 1 {
		t.Errorf("%+v", l)
	}
	// Once it is there, they are saved.
	if err := a.vault.Protect("", protection); err != nil {
		t.Fatal(err)
	}
	tab.save()
	if l, _ := a.Commands(info.ID); l.Unsaved != "" || files(a) != 1 {
		t.Errorf("%+v, %d files", l, files(a))
	}
	// Files of sessions that are gone go after a day.
	os.WriteFile(filepath.Join(a.memory.saved.Dir, "gone.sealed"), nil, 0o600)
	a.tidyCommands(time.Now())
	if files(a) != 2 {
		t.Error("too soon")
	}
	a.tidyCommands(time.Now().Add(25 * time.Hour))
	if files(a) != 1 {
		t.Errorf("%d files", files(a))
	}
}

func must[T any](x T, err error) T {
	if err != nil {
		panic(fmt.Sprint(err))
	}
	return x
}

// What keeps a quiet connection open takes no key from what is typed next.
func TestKeepAliveTakesNoKeys(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	c := &console{}
	s := c.telnet(t)
	s.KeepAlive.Seconds = 1
	id := connect(t, a, w, s)
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
	for range 2 {
		time.Sleep(2500 * time.Millisecond)
		give(a, w, id, "show users")
	}
	if got := c.lines(); !slices.Equal(got, []string{"show users", "show users"}) {
		t.Errorf("the device got %q", got)
	}
}
