package app

import (
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
)

func TestRestoredSessionsWaitForConnect(t *testing.T) {
	a, _ := open(t)
	s := model.Session{Name: "Test", Protocol: "ssh", Host: "192.0.2.5", Port: 22}
	saved, err := a.store.SaveSessions(s)
	if err != nil {
		t.Fatal(err)
	}
	for id, quick := range map[string]*model.Session{"": &s, saved[0].ID: nil} {
		tab, err := a.RestoreTab(id, quick)
		if err != nil || tab.State != "closed" || tab.Generation != 0 || tab.Status != "From last time, not connected" || tab.Session.Host != s.Host {
			t.Fatalf("restored tab: %+v %v", tab, err)
		}
		a.CloseTab(tab.ID)
	}
	if tab, err := a.NewTab("", &s); err != nil || tab.State != "new" {
		t.Fatalf("explicit connect: %+v %v", tab, err)
	}
}

func TestSavedInventoryStartsPaused(t *testing.T) {
	a, _ := open(t)
	c := model.Connection{ID: "saved", Name: "Test", Kind: model.ConnNetBox, URL: "https://example.invalid", RefreshMin: 1, Fills: []model.Fill{{Folder: "devices"}}}
	if err := a.store.SaveConnection(c); err != nil {
		t.Fatal(err)
	}
	a.refreshDue()
	a.links.mu.Lock()
	tried := len(a.links.tried)
	a.links.mu.Unlock()
	if tried != 0 || a.Automation().Schedules {
		t.Fatal("inventory refresh enabled on startup")
	}
	if err := a.store.DeleteConnection(c.ID); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		if err := a.SetInventorySchedules(on); err != nil || a.Automation().Schedules != on {
			t.Fatalf("schedules %t: %v", on, err)
		}
	}
}
