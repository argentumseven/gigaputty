package desktop

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/font/opentype"
	"github.com/go-text/typesetting/di"
	fontapi "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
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
	if runtime.GOOS == "darwin" {
		p.AskQuit()
	} else {
		p.key(key.NameF4, key.ModAlt) // for the program, not for the device
	}
	p.expect("One connection is still open")
	p.AskQuit() // a click on the button of the window
	p.expect("One connection is still open")
	if len(p.modal) != 1 {
		t.Fatal("asks twice")
	}
	p.click("Close and exit")
	if !p.quitting {
		t.Fatal("stays")
	}
}

// Only the user keeps the vault open: not output, drawing or what runs by itself.
func TestVaultActivity(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	long := time.Now().Add(-time.Hour)
	p.lastActive = long
	p.a.Input(v.info.ID, "echo of the device\r")
	p.wait("output", func() bool { return strings.Contains(v.all(), "echo of the device") })
	p.toast("something happened")
	p.later(func() { p.info("Something", "opened by itself") })
	p.look()
	p.scheduleSave()
	p.finish(p.top())
	p.refocus()
	p.look()
	if p.lastActive != long {
		t.Error("the program keeps the vault open by itself")
	}
	p.press(700, 400, pointer.ButtonPrimary, 0)
	if p.lastActive == long {
		t.Error("a click does not count")
	}
	p.lastActive = long
	p.write("a")
	if p.lastActive == long {
		t.Error("typing does not count")
	}
	p.quickConnect()
	p.look()
	p.lastActive = long
	p.write("b")
	if p.lastActive == long {
		t.Error("typing into a field does not count")
	}
}

// What the vault is asked for: a wrong passphrase, then the right one.
func TestUnlockOnDemand(t *testing.T) {
	p := sit(t)
	if err := p.a.VaultProtect("", vault.Protection{Passphrase: "Only 4 this test!"}); err != nil {
		t.Fatal(err)
	}
	if err := p.a.VaultLock(); err != nil {
		t.Fatal(err)
	}
	p.wait("the lock", func() bool { return p.sees("Vault locked") && p.state.Vault.Locked })
	p.unlock()
	p.look()
	p.expect("Unlock the vault")
	p.click("Unlock")
	p.expect("Enter the passphrase first.")
	p.below("Passphrase")
	p.write("wrong")
	p.key(key.NameReturn, 0)
	p.expect("This is not the passphrase")
	p.below("Passphrase")
	p.key("A", key.ModShortcut)
	p.write("Only 4 this test!")
	p.key(key.NameReturn, 0)
	p.wait("an open vault", func() bool { return p.top() == nil && !p.state.Vault.Locked })
}

// The find bar opens as it was left.
func TestFindAgain(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	p.a.Input(v.info.ID, "one two three\r")
	p.wait("output", func() bool { return strings.Contains(v.all(), "one two three") })
	p.command("find")
	p.look()
	p.click(".*")
	p.write("t[wh].*e")
	p.wait("a match", func() bool { return v.find.n > 0 })
	p.key(key.NameEscape, 0)
	if v.find != nil {
		t.Fatal("still open")
	}
	p.command("find")
	p.look()
	p.wait("the same matches", func() bool { return v.find != nil && v.find.regex && v.find.n > 0 })
	p.write("three")
	p.wait("a new search", func() bool { return v.find.text == "three" })
}

// After signing in, the terminal has the keyboard, however fast the questions
// come. Letters that are typed into the list go to the filter in their order.
func TestKeyboardAfterSignIn(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	session.Name = "delta"
	if _, err := p.a.SaveSession(session, app.Passwords{}); err != nil {
		t.Fatal(err)
	}
	p.changed()
	p.wait("the session", func() bool { return p.sees("delta") })
	p.double("delta")
	p.wait("a tab", func() bool { return p.front() != nil && !p.front().blank })
	v := p.front()
	p.held, p.heldFor, p.heldAt = &p.tree.focus, v, p.UI.frame // as when both come in one frame
	p.signIn(v)
	p.look()
	if !p.router.Source().Focused(v) {
		t.Fatal("the terminal does not have the keyboard")
	}
	p.focus = &p.tree.focus
	p.look()
	for _, r := range "alpha" { // fast, one letter for each picture
		p.types(string(r))
		p.frame()
	}
	p.look()
	if p.tree.find != "alpha" {
		t.Fatalf("the filter is %q", p.tree.find)
	}
}

// Enter has to open the device that was typed, not one that looks like it, and
// with what is known about it.
func TestTypedAddressIsTheSavedSession(t *testing.T) {
	p := sit(t)
	add := func(name, host, user string, port int) model.Session {
		s, err := p.a.SaveSession(model.Session{Protocol: "ssh", Name: name, Host: host, Port: port, Username: user, Production: true}, app.Passwords{})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	add("a-dist", "192.0.2.10", "ops", 22)
	add("edge10", "edge10.test", "ops", 22)
	core := add("core", "192.0.2.1", "ops", 0)
	edge := add("edge1", "edge1.test", "ops", 22)
	p.changed()
	p.wait("the sessions", func() bool { return len(p.state.Sessions) == 4 })
	for text, want := range map[string]model.Session{
		"192.0.2.1": core, "ops@192.0.2.1": core, "192.0.2.1:22": core, "edge1": edge, "EDGE1.test": edge,
		"192.0.2.1:2222": {Host: "192.0.2.1", Port: 2222}, "me@192.0.2.1": {Host: "192.0.2.1", Port: 22, Username: "me"},
		"192.0.2.100": {Host: "192.0.2.100", Port: 22}, "192.0.2": {}, // no address yet
	} {
		check := func(way string, s model.Session) {
			t.Helper()
			if want.Host == "" {
				if s.ID == "" {
					t.Errorf("%s: %q opens %q, not a session with it", way, text, s.Host)
				}
			} else if s.ID != want.ID || s.Host != want.Host || want.ID == "" && (s.Port != want.Port || s.Username != want.Username) {
				t.Errorf("%s: %q opens %s, %s@%s:%d", way, text, first(s.Name, "a new one"), s.Username, s.Host, s.Port)
			}
		}
		l := newLauncher()
		l.text = text
		rows := p.launchRows(l, strings.Fields(strings.ToLower(text)), nil)
		seen := map[string]bool{}
		for _, r := range rows {
			if k := r.s.ID + r.s.Host; seen[k] {
				t.Errorf("%q: twice in the list", text)
			} else {
				seen[k] = true
			}
		}
		check("quick connect", rows[0].s)
		if want.Host == "" {
			continue
		}
		before := len(p.tabs)
		p.tree.k.eds[&p.tree.find].ed.SetText(text)
		p.focus = p.tree.k.eds[&p.tree.find].ed
		p.look()
		p.key(key.NameReturn, 0)
		p.look()
		if len(p.tabs) != before+1 {
			t.Fatalf("%q opened nothing", text)
		}
		check("the list", p.current().info.Session)
		p.a.CloseTab(p.current().info.ID)
		p.wait("closed", func() bool { return len(p.tabs) == before })
	}
}

// Windows without a field can be used from the keyboard too.
func TestTabToButtons(t *testing.T) {
	p := sit(t)
	done := 0
	order := func(want ...string) {
		t.Helper()
		p.look()
		for i, w := range want {
			for p.tab(); p.focused() == ""; p.tab() {
			}
			if at := p.focused(); !strings.Contains(at, ":"+w+".") {
				t.Fatalf("%d. Tab leads to %s, not to %s", i+1, at, w)
			}
		}
	}
	p.confirm("Delete it?", "It cannot be undone.", "Delete", func() { done++ })
	order("Cancel", "Delete")
	p.key(key.NameReturn, 0)
	if p.look(); done != 1 || p.top() != nil {
		t.Fatal("Enter does not press the button")
	}
	// Tab and Enter that were meant for a terminal do not agree to anything.
	for _, safe := range []bool{false, true} {
		d := p.show("First connection")
		d.askID, d.no, d.safe = "x", "Do not connect", safe
		d.foot = []btn{{name: "Just this once", fn: func() { done++ }}}
		d.body = func(f *form) { f.plain("Compare the fingerprint.") }
		d.ok("Trust and connect", func() error { done++; return nil })
		p.look()
		p.key(key.NameReturn, 0)
		if p.top() != d {
			t.Fatal("Enter answers a question that came by itself")
		}
		order("Do not connect")
		p.key(key.NameReturn, 0)
		if p.look(); done != 1 || p.top() != nil {
			t.Fatal("Tab and Enter agree to a question")
		}
	}
}

// Menus and windows give the keyboard back to the control that opened them.
func TestKeyboardComesBack(t *testing.T) {
	p := sit(t)
	size, on := "13", false
	d := p.show("Parts")
	d.body = func(f *form) {
		f.toggle("First", &on)
		f.pick("Size", &size, options("12", "12", "13", "13", "14", "14"))
		f.button(btn{name: "Remove", fn: func() {
			p.confirm("Remove it?", "", "Remove", func() {})
		}})
		f.toggle("Last", &on)
	}
	p.look()
	to := func(part string) string {
		t.Helper()
		for range 12 {
			if at := p.focused(); strings.Contains(at, part) {
				return at
			}
			p.tab()
		}
		t.Fatal("Tab does not reach ", part)
		return ""
	}
	menu := to("Size")
	p.key(key.NameSpace, 0)
	if p.pop == nil {
		t.Fatal("no menu")
	}
	p.key(key.NameDownArrow, 0)
	p.key(key.NameReturn, 0)
	if p.look(); size != "14" || p.pop != nil || p.focused() != menu {
		t.Fatalf("size %s, and the keyboard is at %q", size, p.focused())
	}
	p.key(key.NameSpace, 0)
	p.key(key.NameEscape, 0)
	if p.look(); p.top() != d || p.pop != nil || p.focused() != menu {
		t.Fatalf("after Escape the keyboard is at %q", p.focused())
	}
	remove := to("Remove")
	p.key(key.NameReturn, 0)
	if p.top() == d {
		t.Fatal("no question")
	}
	p.key(key.NameEscape, 0)
	if p.look(); p.top() != d || p.focused() != remove {
		t.Fatalf("after the question the keyboard is at %q", p.focused())
	}
	// What had the keyboard goes away: the window has it then.
	d.body = func(f *form) { f.plain("Nothing left.") }
	p.look()
	p.look()
	if !p.router.Source().Focused(d) {
		t.Fatal("the keyboard is lost")
	}
}

// Signs that are next to each other stay as they are in code.
func TestNoLigatures(t *testing.T) {
	loadArtwork()
	n := 0
	for _, f := range fonts {
		face := f.Face.(opentype.Face).Face()
		one := func(s string) (out []fontapi.GID) {
			r := []rune(s)
			var h shaping.HarfbuzzShaper
			for _, g := range h.Shape(shaping.Input{Text: r, RunEnd: len(r), Face: face, Size: 16 << 6, Script: language.Latin, Direction: di.DirectionLTR}).Glyphs {
				out = append(out, g.GlyphID)
			}
			return out
		}
		if len(one("i")) == 0 || f.Font.Typeface != "Own JetBrains Mono" && !strings.Contains(string(f.Font.Typeface), "Code") {
			continue
		}
		n++
		for _, s := range []string{"!=", "=>", ":=", "--", "=:", "->", "www", "===", "||", "<!--"} {
			var each []fontapi.GID
			for _, r := range s {
				each = append(each, one(string(r))...)
			}
			if got := one(s); !slices.Equal(got, each) {
				t.Errorf("%s %q: %v and not %v", f.Font.Typeface, s, got, each)
			}
		}
	}
	if n < 4 {
		t.Errorf("only %d fonts looked at", n)
	}
}

// Commands that are kept between sessions: they come back after closing, are
// marked by when they were typed, and are gone after a purge.
func TestEarlierCommands(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{prompts: true})
	p := sit(t)
	if err := p.a.VaultProtect("", vault.Protection{Passphrase: "Only 4 this test!"}); err != nil {
		t.Fatal(err)
	}
	session.Name, session.Terminal.Commands = "delta", "saved"
	if _, err := p.a.SaveSession(session, app.Passwords{}); err != nil {
		t.Fatal(err)
	}
	p.changed()
	p.wait("the session", func() bool { return p.sees("delta") })
	saved := p.state.Sessions[0]
	v := p.launch(saved, false)
	p.signIn(v)
	p.a.Input(v.info.ID, "show the first thing")
	p.wait("the echo", func() bool { return strings.Contains(v.all(), "show the first thing") })
	p.a.Input(v.info.ID, "\r")
	p.togglePane("history")
	p.expect("show …")
	if p.sees("show the first thing") {
		t.Fatal("history exposed an unknown argument")
	}
	p.a.CloseTab(v.info.ID)
	p.wait("the end", func() bool { return p.current() == nil })

	v = p.launch(saved, false)
	p.signIn(v)
	p.look()
	if p.pane != "history" {
		t.Fatal("the pane is gone")
	}
	if p.sees("show …") {
		t.Error("a command of another session is among those of this one")
	}
	p.click("Earlier")
	p.expect("show …")
	if p.sees("show the first thing") {
		t.Fatal("history exposed an unknown argument")
	}
	if err := p.a.VaultLock(); err != nil {
		t.Fatal(err)
	}
	p.wait("the lock", func() bool { return p.state.Vault.Locked })
	p.look()
	if p.sees("show …") {
		t.Error("still there after locking the vault")
	}
	if err := p.a.VaultUnlock("Only 4 this test!"); err != nil {
		t.Fatal(err)
	}
	p.wait("the vault", func() bool { return !p.state.Vault.Locked })
	p.click("This session")
	p.click("Earlier")
	p.expect("show …")
	if p.sees("show the first thing") {
		t.Fatal("history exposed an unknown argument")
	}
	p.purgeAll()
	p.look()
	p.click("Purge all")
	p.wait("the end of the question", func() bool { return p.top() == nil })
	p.wait("nothing left", func() bool { return !p.sees("show …") })
	p.click("This session")
	p.click("Earlier")
	p.expect("Nothing was saved of earlier sessions yet.")
}

// Saving a connection that was opened by its address takes the name from the
// prompt, and the open tab goes by it at once.
func TestSaveOpenConnection(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	session.Name = session.Host
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	p.wait("a prompt", func() bool { return strings.HasSuffix(strings.TrimSpace(v.all()), "lab-switch#") })
	p.terminalMenu(v)
	p.look()
	p.click("Save as a session…")
	p.expect("New session")
	p.click("Create")
	p.wait("the tab has its name", func() bool { return v.title() == "lab-switch" && v.info.Session.ID != "" })
	if p.look(); p.reads("Reconnect to apply") || v.info.Pending != nil {
		t.Fatal("a name needs no new connection: ", p.all())
	}
	p.terminalMenu(v)
	p.look()
	p.click("More")
	p.expect("Settings of this session…")
}
