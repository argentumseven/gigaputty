package desktop

import (
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func protectedWindow(t *testing.T, dir, pass string, create bool) *person {
	t.Helper()
	u := New(func() {}, testCache())
	profile, err := vault.OpenProfile(dir, pass, create)
	if err != nil {
		t.Fatal(err)
	}
	u.profileKey = profile
	a, err := app.New(u, app.Options{Dir: dir, Profile: profile})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { u.Stop(); a.Shutdown(); profile.Close() })
	u.Attach(a)
	return at(t, u)
}

func TestProfileAppLock(t *testing.T) {
	pass := vault.Suggest()
	p := protectedWindow(t, t.TempDir(), pass, true)
	notice := make(chan string, 1)
	defer close(notice)
	session, attempts := simulatedSwitch(t, switchConfig{notice: notice})
	terminal := p.launch(session, false)
	p.signIn(terminal)
	p.wait("shell", func() bool { return strings.Contains(terminal.all(), "lab-switch#") })
	p.key("L", key.ModShortcut|key.ModShift)
	p.expect("GigaPuTTY locked")
	if p.reads("Switch") || p.reads("Delete profile") || !p.profileKey.ScreenLocked() || p.CanClose() {
		t.Fatal("unprotected workspace", p.all())
	}
	p.key(key.NameEscape, 0)
	p.key("W", key.ModShortcut)
	p.write("invalid value")
	p.key(key.NameReturn, 0)
	p.wait("failed authentication", func() bool { return p.reads("master passphrase or damaged") })
	// A real SSH channel can still deliver output. User input must never
	// reach the shell or the application underneath the lock screen.
	if p.a.Input(terminal.info.ID, "injected input\r") == nil {
		t.Fatal("accepted backend input while locked")
	}
	notice <- "still connected\r\n"
	p.wait("output behind lock", func() bool { return strings.Contains(terminal.all(), "still connected") })
	if strings.Contains(terminal.all(), "invalid value") || p.reads("still connected") || !p.profileKey.ScreenLocked() || p.top() != nil {
		t.Fatal("lock allowed interaction", p.all())
	}
	p.AskQuit()
	p.look()
	p.expect("Quit GigaPuTTY?")
	p.click("Cancel")
	p.fill("Master passphrase", pass)
	p.key(key.NameReturn, 0)
	// The lock screen finishes its frame before the workspace takes input.
	p.wait("terminal focus after unlock", func() bool {
		return p.gate == nil && p.router.Source().Focused(terminal)
	})
	p.write("continued")
	p.wait("typing after unlock", func() bool { return strings.Contains(terminal.all(), "continued") })
	if attempts.Load() != 1 || p.current() != terminal || terminal.info.State != "open" {
		t.Fatal("lost the original connection")
	}
	// An open dialog and pending actions are isolated on the first frame
	// after sleep, before a key or clipboard callback can reach them.
	accepted := false
	d := p.confirm("Private editing", "Confidential content", "Accept", func() { accepted = true })
	p.look()
	p.clipWrite = "unsubmitted copy"
	p.profileKey.Activity(time.Now().Add(-time.Hour), 1)
	p.key(key.NameReturn, 0)
	p.expect("GigaPuTTY locked")
	if p.top() != d || accepted || p.reads("Confidential") || p.clipWrite != "" {
		t.Fatal("lock did not isolate the dialog", p.all())
	}
	p.copy("hidden data")
	p.read(func(string) { t.Fatal("delayed clipboard callback") })
	if p.clipWrite != "" || p.clipPending {
		t.Fatal("clipboard active while locked")
	}
	p.write(pass)
	p.key(key.NameReturn, 0)
	p.wait("return to editor", func() bool { return p.gate == nil && p.reads("Confidential") })
	if p.top() != d || accepted {
		t.Fatal("unlock submitted the underlying dialog")
	}
}

// Nobody should lose a console because the timer ran out unseen.
func TestIdleWarning(t *testing.T) {
	dir, r := t.TempDir(), profileRing{}
	one, err := vault.CreateUser(dir, "Operator", vault.Suggest(), r)
	if err != nil {
		t.Fatal(err)
	}
	home := one.Directory()
	one.Close()
	other, err := vault.CreateUser(dir, "Automatic", "", r)
	if err != nil {
		t.Fatal(err)
	}
	other.Close()
	p := usersWindow(t, dir, other.Directory(), r)
	if p.reads("Signed out at") {
		t.Fatal("a reason without a cause")
	}
	p.click("Open profile")
	attachUser(t, p)
	p.set(func(s *model.Settings) { s.VaultLockMin = 15 })
	session, _ := simulatedSwitch(t, switchConfig{})
	p.signIn(p.launch(session, false))
	left := func(d time.Duration) {
		p.profileKey.Activity(time.Now(), 0) // the clock cannot go back while the timer runs
		p.profileKey.Activity(time.Now().Add(d-15*time.Minute), 15)
		p.look()
	}
	if left(70 * time.Second); p.reads("Signing out in") {
		t.Fatal("too early")
	}
	left(40500 * time.Millisecond)
	if !p.reads("Signing out in 41 seconds") || !p.reads("One connection ends with it") {
		t.Fatal("no warning: ", p.all())
	}
	p.point(pointer.Move, 0, 400, 300, 0)
	p.point(pointer.Move, 0, 420, 310, 0)
	if p.look(); p.reads("Signing out in") || p.Quitting() {
		t.Fatal("the mouse did not count")
	}
	left(20 * time.Second)
	p.key(key.NameLeftArrow, 0)
	if p.look(); p.reads("Signing out in") || p.Quitting() {
		t.Fatal("a key did not count")
	}
	// Terminal output is not a person. A minimized window is not drawn at the
	// end, and still has to tell when that was and what it has cost.
	p.profileKey.Activity(time.Now(), 0)
	p.profileKey.Activity(time.Now().Add(-15*time.Minute), 15)
	for end := time.Now().Add(20 * time.Second); app.OpenCount(p.a) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still connected")
		}
	}
	last := time.Now()
	time.Sleep(1100 * time.Millisecond)
	p.look()
	if at, _ := app.IdleEnd(p.a); at.After(last) || !strings.Contains(p.SignedOut(), at.Format(time.TimeOnly)) {
		t.Fatal("wrong time: ", p.SignedOut())
	}
	if !p.Quitting() || !p.RestartForSecurity() || !strings.Contains(p.SignedOut(), "after 15 minutes without input. One open connection was ended.") {
		t.Fatal("no reason: ", p.SignedOut())
	}
	u := New(func() {}, testCache())
	u.instanceRing = r
	u.Greet(p.SignedOut())
	if err := u.PrepareUsers(dir, home, false); err != nil {
		t.Fatal(err)
	}
	defer u.Stop()
	at(t, u).expect("without input. One open connection was ended.")
}

func TestOptionalProfileLock(t *testing.T) {
	plain := sit(t)
	plain.lastActive = time.Now().Add(-time.Hour)
	plain.look()
	if plain.gate != nil || plain.usable(commandByID["profile-lock"]) {
		t.Fatal("lock available without a master passphrase")
	}
	plain.setting("Profile security")
	if plain.reads("Lock now") || plain.reads("Lock GigaPuTTY after") {
		t.Fatal("idle lock offered without master passphrase")
	}
	dir, pass := t.TempDir(), vault.Suggest()
	t.Run("disable", func(t *testing.T) {
		p := protectedWindow(t, dir, pass, true)
		p.setting("Profile security")
		p.click("After 15 minutes")
		p.click("Never")
		p.saveSettings()
		p.look()
		if locked, deadline := p.profileKey.ScreenState(); locked || !deadline.IsZero() {
			t.Fatal("idle deadline still set", deadline)
		}
	})
	t.Run("restart", func(t *testing.T) {
		p := protectedWindow(t, dir, pass, false)
		if p.state.Settings.VaultLockMin != 0 {
			t.Fatal("timeout was not saved")
		}
		p.profileKey.Activity(time.Now().Add(-24*time.Hour), 0)
		p.look()
		if p.gate != nil || p.profileKey.ScreenLocked() {
			t.Fatal("Never still locked the window")
		}
		p.setting("Profile security")
		p.click("Lock now")
		p.expect("GigaPuTTY locked")
	})
}
