package desktop

import (
	"errors"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
)

func TestDeleteAutomation(t *testing.T) {
	p := sit(t)
	link, err := p.a.SaveConnection(model.Connection{Kind: model.ConnNetBox, Name: "Lab inventory", URL: "https://inventory.example.com"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.a.SaveConnection(model.Connection{Kind: model.ConnVault, Name: "Lab vault", URL: "https://vault.example.com"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	req, err := p.a.SaveRequest(model.Request{Name: "Maintenance", URL: "https://example.com"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.automation(link.ID)
	p.look()
	p.menu("Lab vault")
	p.click("Delete connection…")
	p.expect("Delete Lab vault?")
	p.click("Cancel")
	if len(p.a.Automation().Connections) != 2 {
		t.Fatal("cancelled deletion")
	}
	p.menu("Lab vault")
	p.click("Delete connection…")
	p.click("Delete")
	p.wait("vault gone", func() bool { return p.top() == p.automated.d && len(p.auto.Connections) == 1 })
	if p.automated.at != link.ID || p.sees("Lab vault") {
		t.Fatal("lost selection")
	}
	p.click("Delete…")
	p.click("Delete")
	p.wait("inventory gone", func() bool { return p.top() == p.automated.d && len(p.auto.Connections) == 0 })
	p.click("Web requests")
	p.expect(req.Name)
	p.click("Delete…")
	p.click("Delete")
	p.wait("request gone", func() bool { return p.top() == p.automated.d && len(p.auto.Requests) == 0 })
	if v := p.a.Automation(); len(v.Connections)+len(v.Requests) != 0 {
		t.Fatal("deletion did not persist")
	}
	p.click("Activity log")
	p.expect("Connection deleted")
	p.click("Clear activity…")
	p.click("Delete")
	p.expect("Nothing has happened yet")
	if list, err := p.a.ActivityLog(100); err != nil || len(list) > 0 {
		t.Fatal(list, err)
	}
}

func TestFailedDeletionStaysVisible(t *testing.T) {
	p := sit(t)
	removed := false
	p.confirmDelete("Delete file?", "Permanent", func() error { return errors.New("access denied") }, func() { removed = true })
	p.look()
	p.click("Delete")
	p.expect("Access denied")
	if removed || p.top() == nil || p.top().busy {
		t.Fatal("failed deletion removed the item or left the dialog busy")
	}
	p.click("Cancel")
}
