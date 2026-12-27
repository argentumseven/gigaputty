package app

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// A loopback terminal is a device for production safeguards. A local
// process is deliberately ineligible for those labels.
func deviceTerminal(t *testing.T) model.Session {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	return model.Session{Name: "appliance", Protocol: model.ProtoRaw, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port}
}

func TestLiveInventoryIdentity(t *testing.T) {
	a, w := open(t)
	s := deviceTerminal(t)
	s.ID, s.Source, s.Production = "inventory", "test", true
	if err := a.store.SetFound(s.Source, []model.Session{s}); err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, s)
	tab, _ := a.tab(id)
	old := tab.info()
	s.Name, s.Host, s.Production = "replacement", "localhost", false
	if err := a.store.SetFound(s.Source, []model.Session{s}); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	got := tab.info()
	if !got.Session.Production || got.Session.Name != old.Session.Name || got.Pending == nil || got.Pending.Host != s.Host {
		t.Fatalf("changed active identity: %+v", got)
	}
	a.Disconnect(id)
	w.wait("closed", func() bool { return w.tabs[id].State == "closed" })
	if err := a.Start(id, 80, 24); err != nil {
		t.Fatal(err)
	}
	w.wait("new attempt", func() bool { return w.tabs[id].State == "open" && w.tabs[id].Generation > old.Generation })
	if got := tab.info(); got.Session.Production || got.Pending != nil || got.Session.Name != s.Name {
		t.Fatal("pending change not applied")
	}
	if a.InputAt(id, old.Generation, "echo stale\r") == nil {
		t.Fatal("accepted stale input")
	}
}

func TestLiveLabels(t *testing.T) {
	a, w := open(t)
	s := deviceTerminal(t)
	id := connect(t, a, w, s)
	tab, _ := a.tab(id)
	s.Name = "core-sw-01"
	s, err := a.SaveSession(s, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	if got := tab.info(); got.Session.ID != s.ID || got.Session.Name != "core-sw-01" || got.Pending != nil {
		t.Fatalf("saved a live connection: %+v", got)
	}
	level, marked := 8, true
	if err := a.EditSessions([]string{s.ID}, SessionPatch{Criticality: &level, Production: &marked}); err != nil {
		t.Fatal(err)
	}
	if got := tab.info(); got.Session.Criticality != 8 || !got.Session.Production || got.Pending != nil {
		t.Fatalf("marked a live connection: %+v", got)
	}
	// Another device keeps its labels to itself until it is connected to.
	s.Name, s.Host, s.Production, s.Criticality = "lab", "localhost", false, 0
	if _, err := a.SaveSession(s, Passwords{}); err != nil {
		t.Fatal(err)
	}
	if got := tab.info(); got.Session.Name != "core-sw-01" || !got.Session.Production || got.Pending == nil {
		t.Fatalf("took the labels of another device: %+v", got)
	}
}

func TestEndpoint(t *testing.T) {
	if got := endpoint(model.Session{Protocol: "ssh", Host: "::1"}); got != "[::1]:22" {
		t.Fatal(got)
	}
}

func TestRefreshManyTabs(t *testing.T) {
	a, _ := open(t)
	rows := make([]model.Session, 4000)
	for i := range rows {
		rows[i] = model.Session{ID: strconv.Itoa(i + 1), Source: "fleet", Name: "r", Protocol: "ssh", Host: "example.test"}
	}
	var tabs []*Tab
	for i := 0; i < len(rows); i += 20 {
		x, err := a.newTab(rows[i], nil, false)
		if err != nil {
			t.Fatal(err)
		}
		tab, _ := a.tab(x.ID)
		tab.mu.Lock()
		tab.state = "closed"
		tab.mu.Unlock()
		tabs = append(tabs, tab)
		rows[i].Name = "new"
	}
	if err := a.store.SetFound("fleet", rows); err != nil {
		t.Fatal(err)
	}
	a.refresh()
	for _, tab := range tabs {
		if got := tab.info(); got.Pending == nil || got.Pending.Name != "new" || got.Session.Name != "r" {
			t.Fatal(got)
		}
	}
}

type breakCounter struct {
	transport.Conn
	count int
}

func (c *breakCounter) SendBreak() error { c.count++; return nil }

func TestSignalAndScriptGeneration(t *testing.T) {
	a, _ := open(t)
	c := &breakCounter{}
	old, cancel := context.WithCancel(t.Context())
	defer cancel()
	tab := &Tab{ID: "signal", app: a, state: "open", life: t.Context(), gen: 2, conn: c}
	a.mu.Lock()
	a.tabs[tab.ID] = tab
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.tabs, tab.ID); a.mu.Unlock() }()
	stale := bindAttempt(t.Context(), tab, old)
	if !errors.Is(tab.runMacro(stale, "{{break}}", nil), errNotConnected) {
		t.Fatal("break crossed connections from macro")
	}
	api := &scriptAPI{a: a, t: tab}
	if _, err := api.call(stale, "term.break", nil); !errors.Is(err, errNotConnected) {
		t.Fatalf("script signal: %v", err)
	}
	if a.SendBreakAt(tab.ID, 1) == nil || !errors.Is(a.RunScriptAt(tab.ID, 1, "missing.js", nil), errNotConnected) || c.count != 0 {
		t.Fatal("stale UI operation reached new connection")
	}
	if err := a.SendBreakAt(tab.ID, 2); err != nil || c.count != 1 {
		t.Fatal(c.count, err)
	}
}
