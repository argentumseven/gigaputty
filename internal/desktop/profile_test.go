package desktop

import (
	"image"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func TestProfilePromptAndReminder(t *testing.T) {
	dir := t.TempDir()
	start := func(force bool) *UI {
		u := New(func() {}, testCache())
		if err := u.PrepareProfile(dir, force); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			u.Stop()
			if u.a != nil {
				u.a.Shutdown()
			}
			u.ProfileKey().Close()
		})
		return u
	}
	p := at(t, start(false))
	if !p.ProfilePending() || !p.reads("Button commands") {
		t.Fatal(p.all())
	}
	p.click("Continue without encryption…")
	p.click("Go back")
	if !p.ProfilePending() {
		t.Fatal("going back accepted unencrypted mode")
	}
	p.click("Continue without encryption…")
	p.click("Use unencrypted profile")
	if p.ProfilePending() || start(false).ProfilePending() {
		t.Fatal("opt-out did not persist")
	}
	q := sit(t)
	if q.buttons["profile-security"] != nil || q.sees("Profile encrypted") {
		t.Fatal("unencrypted profile has an encrypted badge")
	}
	q.click("Profile unencrypted")
	q.click("Set master passphrase…")
	q.click("Reopen for setup")
	if !q.RestartForProfile() {
		t.Fatal("did not reopen settings")
	}
	p = at(t, start(true))
	pass := vault.Suggest()
	p.write(pass)
	p.tab()
	p.write(pass)
	p.key(key.NameReturn, 0)
	p.wait("profile created", func() bool { return !p.ProfilePending() })
	if p.ProfileKey() == nil {
		t.Fatal("missing profile key")
	}
	p.ProfileKey().Close()
	p = at(t, start(false))
	if !p.ProfilePending() || p.reads("Continue without") {
		t.Fatal("no unlock prompt")
	}
	p.write("incorrect")
	p.key(key.NameReturn, 0)
	p.wait("unlock rejected", func() bool { return p.reads("incorrect master passphrase") })
	if !p.ProfilePending() || p.ProfileKey() != nil {
		t.Fatal("wrong password accepted")
	}
	p.write(pass)
	p.key(key.NameReturn, 0)
	p.wait("profile unlocked", func() bool { return !p.ProfilePending() })
	if p.ProfileKey() == nil {
		t.Fatal("missing key after unlock")
	}
	a, err := app.New(p.UI, app.Options{Dir: dir, Profile: p.ProfileKey()})
	if err != nil {
		t.Fatal(err)
	}
	p.Attach(a)
	p.look()
	if badge := p.find("Profile encrypted"); badge == nil || badge.at.Min.Y > 55 || p.sees("Profile unencrypted") {
		t.Fatalf("expected encrypted profile in the top bar: %s", p.all())
	}
	p.click("Profile encrypted")
	p.expect("Profile encryption is on")
	p.click("Done")
	p.size = image.Pt(800, 640)
	p.look()
	if p.sees("Profile encrypted") {
		t.Fatal("expected compact profile shield")
	}
	p.press(332, 31, pointer.ButtonPrimary, 0)
	p.expect("Change master passphrase…")
}
