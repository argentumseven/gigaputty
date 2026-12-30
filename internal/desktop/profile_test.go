package desktop

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/vault"
)

type profileRing map[string]string

func (r profileRing) Get(_, id string) (string, error) {
	if value, ok := r[id]; ok {
		return value, nil
	}
	return "", os.ErrNotExist
}
func (r profileRing) Set(_, id, value string) error { r[id] = value; return nil }
func (r profileRing) Delete(_, id string) error     { delete(r, id); return nil }

func TestProfilePromptAndReminder(t *testing.T) {
	dir := t.TempDir()
	ring := profileRing{}
	start := func(force bool) *UI {
		u := New(func() {}, testCache())
		u.instanceRing = ring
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
	p.click("Without passphrase…")
	p.click("Go back")
	if !p.ProfilePending() {
		t.Fatal("going back accepted unencrypted mode")
	}
	p.click("Without passphrase…")
	p.click("Use without passphrase")
	p.wait("automatic setup", func() bool { return !p.ProfilePending() })
	if !p.ProfileKey().Automatic() || start(false).ProfilePending() {
		t.Fatal("opt-out did not persist")
	}
	a0, err := app.New(p.UI, app.Options{Dir: dir, Profile: p.ProfileKey()})
	if err != nil {
		t.Fatal(err)
	}
	p.Attach(a0)
	p.look()
	p.click("No passphrase")
	p.expect("Encrypted storage")
	p.click("Set master passphrase…")
	p.expect("New master passphrase")
	p.click("Cancel")
	p.click("Done")
	a0.Shutdown()
	q := sit(t)
	if badge := q.find("Profile unencrypted"); badge == nil || badge.at.Min.Y > 55 || q.buttons["profile-security"] == nil || q.sees("Profile encrypted") {
		t.Fatal("expected unencrypted badge in the top bar")
	}
	q.click("Profile unencrypted")
	q.click("Set master passphrase…")
	q.click("Reopen for setup")
	if !q.RestartForProfile() {
		t.Fatal("did not reopen settings")
	}
	p = at(t, start(true))
	// A new passphrase must meet the same requirements on screen and at
	// commit time. Feedback must not reveal its contents.
	if !p.reads("At least 15 characters") || !p.reads("Uppercase letter") || !p.reads("Lowercase letter") || !p.reads("Number") || !p.reads("Symbol") || !p.reads("Repeat exactly") {
		t.Fatal("missing setup requirements")
	}
	p.write("short")
	p.expect("needs 10 more characters")
	p.fill("Master passphrase", "passwordpassword")
	p.expect("needs an uppercase letter, a number and a symbol")
	if p.reads("passwordpassword") || !strings.Contains(p.top().ready(), "a symbol") {
		t.Fatal("expected private, actionable feedback")
	}
	p.fill("Repeat master passphrase", "passwordpassword")
	p.key(key.NameReturn, 0)
	if !p.ProfilePending() || p.top().busy || p.ProfileKey() != nil {
		t.Fatal("weak passphrase started conversion")
	}
	pass := "vmZ!93d?qT*5rBx"
	p.fill("Master passphrase", pass)
	p.expect("Entries differ")
	p.tab()
	p.key("A", key.ModShortcut)
	p.write(pass)
	p.expect("All requirements met.")
	if p.reads(pass) || p.top().ready() != "" {
		t.Fatal("valid input leaked or could not be submitted")
	}
	p.key(key.NameReturn, 0)
	p.wait("profile created", func() bool { return !p.ProfilePending() })
	if p.ProfileKey() == nil {
		t.Fatal("missing profile key")
	}
	p.ProfileKey().Close()
	p = at(t, start(false))
	if !p.ProfilePending() || p.reads("Continue without") || p.reads("Uppercase letter") {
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
	p.click("Change master passphrase…")
	p.expect("At least 15 characters")
	p.write(pass)
	p.tab()
	p.write("gigaputty vault")
	p.expect("needs an uppercase letter, a number and a symbol")
	p.fill("New master passphrase", "Gigaputty-Vault1")
	p.expect("Allowed, but")
	p.fill("New master passphrase", "tMw!49d?rB*8xQ2z")
	p.tab()
	p.write("tMw!49d?rB*8xQ2z")
	p.expect("All requirements met.")
	p.click("Change passphrase")
	p.wait("change saved", func() bool { return !p.reads("Current master passphrase") })
	check, err := vault.OpenInstance(dir, "tMw!49d?rB*8xQ2z", false, ring)
	if err != nil {
		t.Fatal(err)
	}
	check.Close()
}

func TestVaultPassphraseFeedback(t *testing.T) {
	p := sit(t)
	p.setting("Passwords")
	p.click("Set it up…")
	p.expect("At least 15 characters")
	p.fill("New passphrase", "passwordpassword")
	p.expect("needs an uppercase letter, a number and a symbol")
	p.click("Make one")
	p.expect("23 characters (min. 15)")
	p.expect("Save the suggestion")
	p.fill("New passphrase", "short")
	p.expect("needs 10 more characters")
	if p.reads("Save the suggestion") {
		t.Fatal("stale guidance after changing a generated passphrase")
	}
	p.fill("New passphrase", "vmZ!93d?qT*5rBx")
	p.fill("The same again", "vmZ!93d?qT*5rBx")
	p.expect("All requirements met.")
}

func TestStartFresh(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profile.key")
	ring := profileRing{}
	before, err := vault.OpenInstance(dir, vault.Suggest(), true, ring)
	if err != nil {
		t.Fatal(err)
	}
	before.Close()
	if err := os.WriteFile(filepath.Join(dir, ".arbitrary"), []byte("delete this"), 0600); err != nil {
		t.Fatal(err)
	}
	u := New(func() {}, testCache())
	u.instanceRing = ring
	t.Cleanup(func() {
		u.Stop()
		if u.a != nil {
			u.a.Shutdown()
		}
		u.ProfileKey().Close()
	})
	if err := u.PrepareProfile(dir, false); err != nil {
		t.Fatal(err)
	}
	p := at(t, u)
	p.write("incorrect")
	p.key(key.NameReturn, 0)
	p.wait("failure", func() bool { return p.reads("incorrect master passphrase") })
	p.click("Delete profile…")
	p.expect("Type DELETE to confirm")
	if p.reads("Current master passphrase") {
		t.Fatal("reset asks for the forgotten passphrase")
	}
	p.write("reset")
	p.click("Delete profile")
	p.key(key.NameReturn, 0)
	p.expect("Type DELETE to confirm")
	p.click("Cancel")
	p.expect("Unlock GigaPuTTY")
	if _, err := os.Stat(path); err != nil {
		t.Fatal("erased before confirmation")
	}
	p.click("Delete profile…")
	p.write("DELETE")
	for _, mod := range []key.Modifiers{0, key.ModShortcut} {
		p.key(key.NameReturn, mod)
		if p.top().busy || !p.reads("Type DELETE to confirm") {
			t.Fatal("erase accepted on Enter", mod)
		}
	}
	p.click("Delete profile")
	p.wait("clean setup", func() bool { return p.reads("Protect your GigaPuTTY profile") })
	if p.reads("Delete profile…") {
		t.Fatal("offered reset on an empty profile")
	}
	if !p.ProfilePending() || p.a != nil || p.ProfileKey() != nil {
		t.Fatal("opened the old profile")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("key still exists")
	}
	if len(ring) != 0 {
		t.Fatal("reset left the instance key")
	}
	if _, err := os.Stat(filepath.Join(dir, ".arbitrary")); !os.IsNotExist(err) {
		t.Fatal("hidden file left behind")
	}
	pass := "vmZ!93d?qT*5rBx"
	p.write(pass)
	p.tab()
	p.write(pass)
	p.click("Set passphrase")
	p.wait("new profile", func() bool { return !p.ProfilePending() })
	a, err := app.New(u, app.Options{Dir: dir, Profile: p.ProfileKey()})
	if err != nil {
		t.Fatal(err)
	}
	u.Attach(a)
	p.look()
	p.setting("Passwords")
	p.expect("Protected by your master passphrase")
	if p.reads("Set it up…") || p.reads("Change the protection…") || p.reads("Lock it now") {
		t.Fatal("standalone vault controls in encrypted profile")
	}
}

func TestPlainProfileReset(t *testing.T) {
	workspace := sit(t)
	workspace.setting("Profile security")
	workspace.click("Delete profile…")
	workspace.click("Close and continue")
	if !workspace.RestartForProfile() {
		t.Fatal("reset did not return to startup")
	}

	dir := t.TempDir()
	if err := vault.ChoosePlain(dir); err != nil {
		t.Fatal(err)
	}
	u := New(func() {}, testCache())
	u.instanceRing = profileRing{}
	t.Cleanup(u.Stop)
	if err := u.PrepareProfile(dir, true); err != nil {
		t.Fatal(err)
	}
	p := at(t, u)
	p.click("Delete profile…")
	p.expect("Type DELETE to confirm")
	p.write("DELETE")
	p.click("Delete profile")
	p.wait("clean setup", func() bool { return !p.reads("Delete profile…") && !p.reads("Delete profile") })
	if on, asked, err := vault.ProfileState(dir); on || asked || err != nil {
		t.Fatal("failed to reset plain profile", err)
	}
	p.expect("Set passphrase")
	p.click("Without passphrase…")
	p.click("Use without passphrase")
	p.wait("automatic setup", func() bool { return !u.ProfilePending() })
	if !u.ProfileKey().Automatic() {
		t.Fatal("no instance key")
	}
	u.ProfileKey().Close()
	if err := u.PrepareProfile(dir, false); err != nil || u.ProfilePending() {
		t.Fatal("unexpected startup prompt", err)
	}
	u.ProfileKey().Close()
}

func TestLogRecoveryApproval(t *testing.T) {
	p := sit(t)
	key, err := vault.CreateUser(t.TempDir(), "Operator", "", profileRing{})
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	original := p.profileKey
	defer func() { p.profileKey = original }()
	p.profileKey = key
	p.offerLogRecovery(key, "switch.cast")
	p.expect("Recover part of this log?")
	if !p.reads("unencrypted") || !p.reads("original is unchanged") {
		t.Fatal(p.all())
	}
	p.click("Cancel")
	p.security.Mode = app.StrictSecurity
	p.offerLogRecovery(key, "switch.cast")
	if p.top() != nil {
		t.Fatal("recovery available under STIG")
	}
}
