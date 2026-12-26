package app

import (
	"strconv"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
)

func TestLiveInventoryIdentity(t *testing.T) {
	a, w := open(t)
	s := shell(t)
	s.ID, s.Source, s.Production = "inventory", "test", true
	if err := a.store.SetFound(s.Source, []model.Session{s}); err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, s)
	tab, _ := a.tab(id)
	old := tab.info()
	s.Name, s.Host, s.Production = "replacement", "example.org", false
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
