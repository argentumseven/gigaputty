package desktop

import (
	"testing"

	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// The session list, worked with the mouse's menus and with the keyboard alone.
func TestSessionList(t *testing.T) {
	p := sit(t)
	p.side = true
	for _, s := range []model.Session{{Name: "alpha", Folder: "Lab"}, {Name: "beta", Folder: "Lab/Rack 1"}, {Name: "gamma"}} {
		s.Protocol, s.Host = "ssh", "192.0.2.1"
		if _, err := p.a.SaveSession(s, app.Passwords{}); err != nil {
			t.Fatal(err)
		}
	}
	p.wait("the sessions", func() bool { return p.sees("alpha") && p.sees("beta") && p.sees("gamma") })
	folderOf := func(name string) string {
		for _, s := range p.state.Sessions {
			if s.Name == name {
				return s.Folder
			}
		}
		return "none"
	}

	p.menu("Lab")
	p.click("New folder here…")
	p.write("Spare")
	p.click("Create")
	p.wait("the folder", func() bool { return p.sees("Spare") })
	p.menu("Lab")
	p.click("Rename or move…")
	p.key("A", key.ModShortcut)
	p.write("Site/Lab")
	p.key(key.NameReturn, 0)
	p.wait("the move of all in it", func() bool { return folderOf("beta") == "Site/Lab/Rack 1" && folderOf("alpha") == "Site/Lab" })
	p.menu("Spare")
	p.click("Delete…")
	p.wait("the empty folder to go", func() bool { return !p.sees("Spare") && p.top() == nil })

	// The keyboard: Site, Lab, Rack 1, beta, alpha, gamma.
	p.click("gamma")
	p.key(key.NameHome, 0)
	p.key(key.NameLeftArrow, 0)
	p.wait("a closed folder", func() bool { return !p.sees("alpha") })
	p.key(key.NameRightArrow, 0)
	p.wait("an open folder", func() bool { return p.sees("alpha") })
	p.key(key.NameEnd, 0)
	p.key(key.NameF2, 0)
	p.expect("192.0.2.1")
	if d := p.top(); d == nil {
		t.Fatal("F2 opens no window")
	}
	p.key(key.NameEscape, 0)
	p.wait("its end", func() bool { return p.top() == nil })
	p.key(key.NameF10, key.ModShift)
	p.expect("Move to a folder…")
	p.key(key.NameEscape, 0)
	p.wait("the end of the menu", func() bool { return p.pop == nil })
	p.key(key.NameDeleteForward, 0) // the list has the keyboard again
	p.expect("Delete gamma?")
	p.key(key.NameEscape, 0)
	p.wait("nothing deleted", func() bool { return p.top() == nil && p.sees("gamma") })
	p.key(key.NameDeleteForward, 0)
	p.click("Delete")
	p.wait("the session to go", func() bool { return !p.sees("gamma") && folderOf("gamma") == "none" })

	p.menu("alpha")
	p.click("Copy as a new session…")
	p.wait("the window", func() bool { return p.top() != nil })
	p.click("Create")
	p.wait("the copy", func() bool { return len(p.state.Sessions) == 3 })
	for _, s := range p.state.Sessions {
		if s.Name == "" || s.Folder == "" {
			t.Errorf("%+v", s)
		}
	}
	p.menu("Lab")
	p.click("Delete…")
	p.expect("The 3 sessions in it")
	p.click("Delete")
	p.wait("everything in it to go", func() bool { return len(p.state.Sessions) == 0 })
	if len(p.tabs) > 1 {
		t.Error("something connected by itself")
	}
}

// Closing the program asks when something would be lost.
func TestQuit(t *testing.T) {
	p := sit(t)
	if !p.CanClose() {
		t.Fatal("asks without a reason")
	}
	p.scripts("")
	p.wait("the scripts", func() bool { return p.sees("JavaScript") })
	p.click("JavaScript")
	p.wait("a new script", func() bool { return !p.CanClose() })
	p.AskQuit()
	p.expect("“Scripts” is not saved")
	p.click("Cancel")
	if p.quitting || p.CanClose() {
		t.Fatal("closes nevertheless")
	}
	p.click("Save")
	p.wait("the script saved", p.CanClose)
	p.click("Close")

	p.ran(app.Run{ID: "1", State: "running"})
	p.AskQuit()
	p.expect("A run on this computer is not finished")
	p.key(key.NameEscape, 0)
	p.ran(app.Run{ID: "1", State: "ok"})

	session, _ := simulatedSwitch(t, switchConfig{})
	p.signIn(p.launch(session, false))
	p.AskQuit()
	p.AskQuit() // a second click on the button of the window
	p.expect("One connection is still open")
	if len(p.modal) != 1 {
		t.Fatal("asks twice")
	}
	p.click("Close and exit")
	if !p.quitting {
		t.Fatal("stays")
	}
}
