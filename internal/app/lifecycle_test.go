package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

func TestLockedDeleteAndRollback(t *testing.T) {
	a, w := open(t)
	w.says("vault-new", protection)
	secret, next := "initial", "replacement"
	s, err := a.SaveSession(model.Session{Folder: "Devices/One", Host: "sw"}, Passwords{Login: &secret, Enable: &secret})
	if err != nil {
		t.Fatal(err)
	}
	cp, err := a.DuplicateSession(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	key := transport.PasswordKey(&s)
	if v, ok := a.vault.Get(transport.PasswordKey(&cp)); !ok || v != secret {
		t.Fatal("missing copy")
	}
	path := filepath.Join(a.store.Dir, "sessions.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = a.SaveSession(s, Passwords{Login: &next, Enable: new(string)}); err == nil {
		t.Fatal("accepted damaged file")
	}
	for _, k := range []string{key, transport.EnableKey(&s)} {
		if v, _ := a.vault.Get(k); v != secret {
			t.Error("lost credential on rollback")
		}
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	a.VaultLock()
	if err = a.DeleteSessions([]string{s.ID}); err == nil {
		t.Fatal("discarded locked credential")
	}
	if _, err = a.session(s.ID); err != nil {
		t.Fatal(err)
	}
	w.says("vault", protection.Passphrase)
	if err = a.DeleteFolder("/Devices/"); err != nil {
		t.Fatal(err)
	}
	if a.vault.Has(key) || a.vault.Has(transport.EnableKey(&cp)) || len(a.State().Sessions) != 0 {
		t.Fatal("incomplete deletion")
	}
}

func TestTemporaryLogin(t *testing.T) {
	a, _ := open(t)
	pw := "once"
	info, err := a.ConnectOnce(model.Session{Host: "sw", Protocol: "ssh", Logging: model.LogOptions{Auto: "on"}}, Passwords{Login: &pw}, true)
	if err != nil {
		t.Fatal(err)
	}
	tab, _ := a.tab(info.ID)
	o := tab.options(a.ctx)
	if err := o.Prepare(a.ctx, o); err != nil {
		t.Fatal(err)
	}
	key := transport.PasswordKey(o.Session)
	if v, ok := o.Secrets.Get(key); !ok || v != pw {
		t.Fatal("lost temporary credential")
	}
	if err := o.Secrets.Set(key, "updated"); err != nil {
		t.Fatal(err)
	}
	if !info.Private || info.Commands != keepOff || a.vault.Has(key) {
		t.Fatal("private settings leaked")
	}
	if _, err = a.StartLog(tab.ID, LogStart{}); err == nil {
		t.Fatal("private log")
	}
	a.CloseTab(tab.ID)
	if _, ok := o.Secrets.Get(key); ok {
		t.Fatal("credential survived closure")
	}
}

func TestPurgeSiblingTabs(t *testing.T) {
	a, _ := open(t)
	s, err := a.SaveSession(model.Session{Name: "saved"}, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	var tabs []*Tab
	for range 2 {
		i, err := a.NewTab(s.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		tab, _ := a.tab(i.ID)
		tab.stream.Write([]byte("sensitive"))
		tabs = append(tabs, tab)
	}
	if err := a.PurgeCommands(tabs[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if tabs[1].stream.Current() != "" {
		t.Fatal("sibling not purged")
	}
	if err = a.DeleteSessions([]string{s.ID}); err != nil {
		t.Fatal(err)
	}
	for _, tab := range tabs {
		if tab.info().Commands != keepOff {
			t.Fatal("deleted session can still keep history")
		}
	}
}

func TestRecoverOwnPlan(t *testing.T) {
	a, _ := open(t)
	root := t.TempDir()
	rel := ".terraform/gigaputty/plan-ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	file := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.trackPlan(root)(rel, true); err != nil {
		t.Fatal(err)
	}
	other := &App{store: a.store}
	other.recoverPlans()
	if _, err := os.Stat(file); err != nil {
		t.Fatal("a second window removed an active plan", err)
	}
	// A marker from an earlier build has no active owner.
	marker := filepath.Join(a.store.Dir, "pending-plans", filepath.Base(rel))
	if err := os.WriteFile(marker, []byte(file), 0600); err != nil {
		t.Fatal(err)
	}
	a.recoverPlans()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("crash left plan behind")
	}
}

func TestCSVNotesAreOptional(t *testing.T) {
	a, _ := open(t)
	if _, err := a.store.SaveSessions(model.Session{Host: "box", Notes: "private-notes"}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "sessions.csv")
	for _, notes := range []bool{false, true} {
		if err := a.ExportCSV(p, nil, notes); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(p)
		if err != nil || strings.Contains(string(b), "private-notes") != notes {
			t.Fatal(err, "unexpected notes")
		}
	}
}
