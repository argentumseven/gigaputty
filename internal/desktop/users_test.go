package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func usersWindow(t *testing.T, root, selected string, r profileRing) *person {
	t.Helper()
	u := New(func() {}, testCache())
	u.instanceRing = r
	if err := u.PrepareUsers(root, selected, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		u.Stop()
		if u.a != nil {
			u.a.Shutdown()
		}
		u.ProfileKey().Close()
	})
	return at(t, u)
}

func attachUser(t *testing.T, p *person) {
	t.Helper()
	p.waitFor(90*time.Second, "open selected user", func() bool { return !p.ProfilePending() })
	a, err := app.New(p.UI, app.Options{Dir: p.ProfileKey().Directory(), Profile: p.ProfileKey()})
	if err != nil {
		t.Fatal(err)
	}
	p.Attach(a)
	p.look()
}

// atStart is the first window of the program.
func atStart(t *testing.T, root string, r profileRing) *person {
	t.Helper()
	u := New(func() {}, testCache())
	u.instanceRing = r
	if err := u.OpenAtStart(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		u.Stop()
		if u.a != nil {
			u.a.Shutdown()
		}
		u.ProfileKey().Close()
	})
	return at(t, u)
}

func TestProfileOpensAtStart(t *testing.T) {
	dir, r := t.TempDir(), profileRing{}
	leave := func(p *person) {
		p.a.Shutdown()
		p.ProfileKey().Close()
	}
	p := atStart(t, dir, r)
	p.expect("Create a local user")
	p.fill("Profile name", "NOC")
	p.click("Create user")
	p.expect(startName)
	p.click("Create without passphrase")
	attachUser(t, p)
	noc := p.ProfileKey().Directory()
	leave(p)

	p = atStart(t, dir, r)
	if p.ProfilePending() || p.ProfileKey().Directory() != noc || p.top() != nil {
		t.Fatal("the first profile, without a passphrase, was not opened")
	}
	attachUser(t, p)
	p.setting("Profile security")
	p.click("Switch user…")
	p.click("Sign out")
	leave(p)

	// Signing out leads to the list, whatever opens at the start.
	p = usersWindow(t, dir, noc, r)
	p.expect("Sign in to GigaPuTTY")
	p.expect("No question at the start.")
	p.click("New user…")
	p.fill("Profile name", "Lab")
	p.click("Create user")
	p.click("Create without passphrase") // the second one is not opened unasked
	attachUser(t, p)
	lab := p.ProfileKey().Directory()
	p.setting("Profile security")
	p.expect("Another profile opens at the start now.")
	p.click(startName)
	p.saveSettings()
	leave(p)

	p = atStart(t, dir, r)
	if p.ProfilePending() || p.ProfileKey().Directory() != lab {
		t.Fatal("the other profile does not take the place")
	}
	attachUser(t, p)
	p.setting("Profile security")
	p.click("Set master passphrase…")
	pass := "X5+9vmRW2#kD8wZx"
	p.fill("New master passphrase", pass)
	p.fill("Repeat new master passphrase", pass)
	p.click("Set passphrase")
	p.waitFor(90*time.Second, "a passphrase", func() bool { return !p.ProfileKey().Automatic() })
	p.waitFor(90*time.Second, "no profile at the start", func() bool { return p.startDir == "" })
	leave(p)

	p = atStart(t, dir, r)
	if !p.ProfilePending() || p.ProfileKey() != nil {
		t.Fatal("opened a profile that has a passphrase")
	}
	p.expect("Sign in to GigaPuTTY")

	// A key that is gone leads to the list, with the reason.
	if err := vault.SetOpensAtStart(dir, noc); err != nil {
		t.Fatal(err)
	}
	p = atStart(t, dir, profileRing{})
	if !p.ProfilePending() || p.ProfileKey() != nil {
		t.Fatal("opened a profile without its key")
	}
	p.expect("Sign in to GigaPuTTY")
}

func TestLocalUserSignIn(t *testing.T) {
	dir, r := t.TempDir(), profileRing{}
	pass := "X5+9vmRW2#kD8wZx"
	p := usersWindow(t, dir, "", r)
	p.expect("Create a local user")
	p.write("Morgan")
	p.tab()
	p.write(pass)
	p.tab()
	p.write(pass)
	p.click("Create user")
	attachUser(t, p)
	one := p.ProfileKey().Directory()
	if one == dir || p.ProfileKey().UserName() != "Morgan" {
		t.Fatal("wrong user")
	}
	p.setting("Profile security")
	p.click("After 15 minutes")
	p.click("After 5 minutes")
	p.saveSettings()
	p.click("Change security preset…")
	p.click("Custom")
	p.click("Temporary credentials only")
	p.click("Apply and reopen")
	if !p.RestartForSecurity() {
		t.Fatal("preset did not request sign-out")
	}
	p.a.Shutdown()
	p.ProfileKey().Close()
	q := usersWindow(t, dir, one, r)
	q.expect("Morgan")
	q.write("wrong")
	q.click("Sign in")
	q.waitFor(90*time.Second, "denied login", func() bool { return q.reads("master passphrase or damaged") })
	if q.ProfileKey() != nil || q.a != nil || !q.ProfilePending() {
		t.Fatal("incorrect passphrase opened user")
	}
	q.click("New user…")
	q.write("Guest")
	q.click("Insecure sign-in…")
	q.click("Create without passphrase")
	attachUser(t, q)
	two := q.ProfileKey().Directory()
	if one == two || !q.ProfileKey().Automatic() || q.security.Volatile || q.state.Settings.VaultLockMin != 0 {
		t.Fatal("shared settings")
	}
	q.ProfileKey().Activity(time.Now().Add(-time.Hour), q.state.Settings.VaultLockMin)
	if q.ProfileKey().ScreenLocked() {
		t.Fatal("insecure profile timed out")
	}
	q.setting("Profile security")
	q.click("Never")
	q.click("After 30 minutes")
	q.saveSettings()
	q.click("Switch user…")
	q.click("Sign out")
	if !q.RestartForSecurity() {
		t.Fatal("switch user failed")
	}
	q.a.Shutdown()
	q.ProfileKey().Close()

	sign := usersWindow(t, dir, two, r)
	sign.expect("Insecure sign-in")
	sign.click("Guest")
	sign.click("Morgan")
	sign.write(pass)
	sign.key(key.NameReturn, 0)
	attachUser(t, sign)
	if !sign.security.Volatile || sign.state.Settings.VaultLockMin != 5 || sign.ProfileKey().Directory() != one {
		t.Fatal("lost user settings")
	}
	sign.ProfileKey().Activity(time.Now().Add(-6*time.Minute), 5)
	sign.look()
	if !sign.RestartForSecurity() || !sign.Quitting() || sign.gate != nil {
		t.Fatal("idle timer did not sign out")
	}
	sign.a.Shutdown()
	sign.ProfileKey().Close()

	after := usersWindow(t, dir, one, r)
	after.expect("Morgan")
	after.click("Morgan")
	after.click("Guest")
	after.click("Open profile")
	attachUser(t, after)
	if after.ProfileKey().Directory() != two || after.state.Settings.VaultLockMin != 30 {
		t.Fatal("wrong insecure user")
	}
	after.a.Shutdown()
	after.ProfileKey().Close()
	reset := usersWindow(t, dir, one, r)
	reset.click("Delete profile…")
	reset.expect("Morgan")
	reset.write("DELETE")
	reset.click("Delete profile")
	reset.wait("one user left", func() bool { return reset.reads("Guest") && !reset.reads("Morgan") })
	if _, err := os.Stat(one); !os.IsNotExist(err) {
		t.Fatal("reset left user folder")
	}
	if _, err := os.Stat(filepath.Join(two, "profile.key")); err != nil || len(r) != 1 {
		t.Fatal("reset affected sibling", err)
	}
	reset.click("Open profile")
	attachUser(t, reset)
}

// The preset is a setting of the profile and comes after the passphrase. What
// a new profile accepts has to be good enough for it.
func TestNewProfileCanBeHardened(t *testing.T) {
	p := usersWindow(t, t.TempDir(), "", profileRing{})
	const almost, pass = "Core-Switch-14", "Core-Switch-145"
	p.fill("Master passphrase", almost)
	p.fill("Repeat master passphrase", almost)
	p.click("Create user")
	p.expect("The passphrase needs 1 more character.")
	p.fill("Master passphrase", pass)
	p.fill("Repeat master passphrase", pass)
	p.click("Create user")
	attachUser(t, p)
	p.setting("Profile security")
	p.click("Change security preset…")
	p.click("STIG hardening")
	if why := p.top().ready(); why != "" || p.reads("needs an encrypted profile") {
		t.Fatal("the passphrase of a new profile is not enough: ", why)
	}
	p.click("Apply and reopen")
	if !p.RestartForSecurity() {
		t.Fatal("not applied")
	}
}

// The preset is chosen with the profile, and the first workspace has it.
func TestPresetOfNewProfile(t *testing.T) {
	dir, r := t.TempDir(), profileRing{}
	const pass = "Core-Switch-145"
	leave := func(p *person) {
		p.a.Shutdown()
		p.ProfileKey().Close()
	}
	p := usersWindow(t, dir, "", r)
	p.fill("Profile name", "NOC")
	p.expect("Insecure sign-in…")
	p.click("STIG hardening")
	p.expect("STIG hardening needs one.")
	if p.reads("Insecure sign-in…") || p.top().ready() == "" {
		t.Fatal("hardening without a passphrase is offered")
	}
	p.fill("Master passphrase", pass)
	p.fill("Repeat master passphrase", pass)
	p.click("Create user")
	attachUser(t, p)
	if !p.security.Strict() || p.state.Settings.VaultLockMin != 10 || p.ProfileKey().UserName() != "NOC" {
		t.Fatal("the new profile is not hardened")
	}
	leave(p)

	p = usersWindow(t, dir, "", r)
	p.click("New user…")
	p.fill("Profile name", "Lab")
	p.click("Custom")
	p.click("Choose features to turn off…")
	p.click(policy.Names["scripts"])
	p.click("Cancel")
	p.click("Choose features to turn off…")
	p.click(policy.Names["scripts"])
	p.click("Use these")
	p.expect("One feature is off. Change…")
	p.click("Create user")
	p.click("Create without passphrase")
	attachUser(t, p)
	if p.security.Mode != app.CustomSecurity || !slices.Equal(p.security.Off, []string{"scripts"}) || !p.ProfileKey().Automatic() {
		t.Fatalf("wrong preset: %+v", p.security)
	}
	leave(p)

	p = usersWindow(t, dir, "", r)
	p.click("New user…")
	p.fill("Profile name", "Stick")
	p.click("STIG hardening")
	p.click("Portable profile")
	p.fill("Master passphrase", pass)
	p.fill("Repeat master passphrase", pass)
	p.click("Create user")
	attachUser(t, p)
	if !p.security.Strict() || !p.ProfileKey().Portable() {
		t.Fatal("the portable profile is not hardened")
	}
	leave(p)

	// One that did not get its preset leaves nothing behind.
	users, err := vault.Users(dir, r)
	if err != nil {
		t.Fatal(err)
	}
	keys := len(r)
	n, err := vault.CreateUser(dir, "Half", pass, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := dropUser(n, r); err != nil {
		t.Fatal(err)
	}
	if now, err := vault.Users(dir, r); err != nil || len(now) != len(users) || len(r) != keys {
		t.Fatal("the profile is still there: ", len(now), len(users), len(r), keys, err)
	}
}

// The list at the left has every profile with its security preset, also while a
// new one is made.
func TestProfileList(t *testing.T) {
	dir, r := t.TempDir(), profileRing{}
	const pass = "Core-Switch-145"
	create := func(name, preset, pass string) {
		t.Helper()
		u, err := vault.CreateUser(dir, name, pass, r)
		if err != nil {
			t.Fatal(err)
		}
		if err := app.StartSecurity(u, app.Security{Mode: preset}); err != nil {
			t.Fatal(err)
		}
		u.Close()
	}
	p := usersWindow(t, dir, "", r)
	if p.reads("Profiles on this computer") {
		t.Fatal("a list without profiles")
	}
	create("Core", app.StrictSecurity, pass)
	create("Lab", app.DefaultSecurity, "")
	create("NOC", app.CustomSecurity, pass)
	stick, err := vault.CreatePortableUser(dir, "Stick", pass, r)
	if err != nil {
		t.Fatal(err)
	}
	stick.Close()
	kit, err := vault.CreatePortableUser(dir, "Road kit", pass, r)
	if err == nil {
		err = kit.ShowPreset(app.DefaultSecurity) // as when it was opened here
	}
	if err != nil {
		t.Fatal(err)
	}
	kit.Close()

	p = usersWindow(t, dir, "", r)
	// note is what is below a name in the list.
	note := func(name string) string {
		t.Helper()
		for i, w := range p.words {
			if w.s == name && i+1 < len(p.words) && p.words[i+1].at.Min.X == w.at.Min.X {
				return p.words[i+1].s
			}
		}
		t.Fatal("not in the list: ", name, p.all())
		return ""
	}
	all := func() {
		t.Helper()
		for name, want := range map[string]string{
			"Core": "STIG hardening", "Lab": "Default · no passphrase", "NOC": "Custom", "Portable · " + stick.PortableID(): "Preset unknown until sign-in",
			"Road kit": "Default · portable",
		} {
			if got := note(name); got != want {
				t.Errorf("%s: %q, not %q", name, got, want)
			}
		}
	}
	p.expect("Profiles on this computer")
	all()
	p.expect("Security preset · STIG hardening")
	p.key(key.NameDownArrow, 0)
	p.expect("Insecure sign-in")
	p.click(startName)
	if got := note("Lab"); got != "Default · opens at the start" {
		t.Error(got)
	}
	p.click(startName)
	p.click("NOC")
	p.expect("Security preset · Custom")
	p.write("secret")
	p.key(key.NameUpArrow, 0)
	p.expect("Security preset · Custom") // what was typed is not lost
	p.click("New user…")
	p.expect("Create a local user")
	all()
	p.click("Lab")
	p.expect("Insecure sign-in")
	p.key(key.NameUpArrow, 0)
	p.expect("Security preset · STIG hardening")
	p.write(pass)
	p.key(key.NameReturn, 0)
	attachUser(t, p)

	// The list follows a change of the preset.
	p.setting("Profile security")
	p.click("Change security preset…")
	p.click("Default")
	p.click("Apply and reopen")
	if !p.RestartForSecurity() {
		t.Fatal("not applied")
	}
	p.a.Shutdown()
	p.ProfileKey().Close()
	p = usersWindow(t, dir, "", r)
	if got := note("Core"); got != "Default" {
		t.Error(got)
	}
}

// A name is proposed and a passphrase is a choice, so that a first start takes
// a click and a confirmation.
func TestCreateUserWithoutTyping(t *testing.T) {
	dir, r := t.TempDir(), profileRing{}
	p := usersWindow(t, dir, "", r)
	want := proposedName(nil)
	if want == "" || p.top().ready() != "" {
		t.Fatal("something is missing at the start: ", p.top().ready())
	}
	p.write("x")
	p.key(key.NameDeleteBackward, 0)
	p.click("Create user")
	p.expect("Allow anyone to open " + want + "?")
	p.click("Go back")
	if !p.ProfilePending() || !p.reads("Create a local user") {
		t.Fatal("going back closed the setup")
	}
	p.fill("Master passphrase", "short")
	p.click("Create user")
	p.expect("The passphrase needs 10 more characters, an uppercase letter, a number and a symbol.")
	p.fill("Master passphrase", "")
	p.click("Portable profile")
	if why := p.top().ready(); !strings.Contains(why, "Enter a passphrase") {
		t.Fatal("a portable profile needs a passphrase: ", why)
	}
	p.click("Portable profile")
	p.click("Create user")
	p.click("Create without passphrase")
	attachUser(t, p)
	if !p.ProfileKey().Automatic() || p.ProfileKey().UserName() != want {
		t.Fatal("wrong profile", p.ProfileKey().UserName())
	}
	q := usersWindow(t, dir, "", r)
	q.click("New user…")
	q.fill("Profile name", strings.ToUpper(want))
	if why := q.top().ready(); why != "Another profile already has this name" {
		t.Fatal("no word about the other profile: ", why)
	}
	q.fill("Profile name", " Night\tshift ")
	q.click("Create user")
	q.expect("Allow anyone to open Night shift?")
}

func TestPerUserSecurity(t *testing.T) {
	dir, r := t.TempDir(), profileRing{}
	a, err := vault.CreateUser(dir, "Operator", "X5+9vmRW2#kD8wZx", r)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	p := usersWindow(t, dir, a.Directory(), r)
	p.write("X5+9vmRW2#kD8wZx")
	p.click("Sign in")
	attachUser(t, p)
	p.setting("Profile security")
	p.click("Change security preset…")
	p.click("STIG hardening")
	p.expect("10 minutes")
	p.click("Apply and reopen")
	if !p.RestartForSecurity() {
		t.Fatal("did not change security")
	}
	p.a.Shutdown()
	p.ProfileKey().Close()
	v := usersWindow(t, dir, a.Directory(), r)
	v.write("X5+9vmRW2#kD8wZx")
	v.click("Sign in")
	attachUser(t, v)
	if !v.security.Strict() || v.state.Settings.VaultLockMin != 10 {
		t.Fatal("hardening did not persist")
	}
	// What is colored stays a matter of taste, and is kept here as well.
	for _, n := range []int{5, 2} {
		v.setSubject("cisco-ios", func(r *model.RuleSet) { r.Level = n })
		v.saveSettings()
		v.look()
		if len(v.toasts) > 0 || v.a.State().Settings.Highlight.Subjects == nil || v.a.State().Settings.Highlight.Subjects[0].Level != n {
			t.Fatalf("the depth %d is not kept: %v", n, v.toasts)
		}
	}
	v.setting("Profile security")
	v.click("Change master passphrase…")
	v.expect("At least 15 characters")
	v.fill("Current master passphrase", "X5+9vmRW2#kD8wZx")
	v.fill("New master passphrase", "Core-Switch-14")
	v.fill("Repeat new master passphrase", "Core-Switch-14")
	v.expect("14 of 15 characters")
	if why := v.top().ready(); why != "The passphrase needs 1 more character." {
		t.Fatal(why)
	}
	v.fill("New master passphrase", "Core-Switch-145")
	v.fill("Repeat new master passphrase", "Core-Switch-145")
	v.expect("All requirements met.")
	if why := v.top().ready(); why != "" {
		t.Fatal(why)
	}
	v.click("Cancel")
	v.cancel()
	if _, err := v.a.NewTab("", &model.Session{Protocol: model.ProtoLocal}); err == nil {
		t.Fatal("local shell allowed")
	}
	v.command("open")
	v.look()
	v.expect("Request a one-time SSH maintenance exception")
	v.click("Request a one-time SSH maintenance exception")
	v.expect("Modern SSH is tried first")
	v.cancel()
	for _, id := range []string{"broadcast", "copy-all", "tunnels", "servers", "exchange", "config", "log", "history", "export", "scripts", "automation"} {
		if v.usable(commandByID[id]) {
			t.Fatal("enabled", id)
		}
	}
	for _, id := range []string{"buttons", "bar"} {
		if c := commandByID[id]; c != nil && !v.usable(c) {
			t.Fatal("disabled", id)
		}
	}
	terminal := &tab{ui: v.UI}
	terminal.info.Session.Protocol = model.ProtoSSH
	files := &filesState{ui: v.UI, t: terminal}
	if got := files.methods(); len(got) != 2 || got[0].value != "sftp" || got[1].value != "scp" {
		t.Fatal(got)
	}
	terminal.info.Session.Protocol = model.ProtoSerial
	if got := v.waysOf(terminal); len(got) != 0 {
		t.Fatal(got)
	}
	terminal.info.Session.Protocol = model.ProtoSSH
	terminal.info.Info.Weak = []string{"obsolete"}
	if got := v.waysOf(terminal); len(got) != 0 {
		t.Fatal(got)
	}
	v.setting("Profile security")
	if v.sees("Encrypted sync") || v.sees("Export readable copy…") || v.sees("Triggers") {
		t.Fatal("restricted settings available")
	}
}

// An open profile is deleted from its own settings: the program closes it and
// goes straight to the question.
func TestDeleteOpenProfile(t *testing.T) {
	dir, r := t.TempDir(), profileRing{}
	var folders []string
	for _, name := range []string{"Bench", "Lab"} {
		v, err := vault.CreateUser(dir, name, "", r)
		if err != nil {
			t.Fatal(err)
		}
		folders = append(folders, v.Directory())
		v.Close()
	}
	p := usersWindow(t, dir, folders[1], r)
	p.click("Open profile")
	attachUser(t, p)
	p.setting("Profile security")
	// The button is at the lower edge of the page.
	x, y := p.place("Change security preset…")
	p.point(pointer.Move, 0, x, y, 0)
	p.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, PointerID: 1, Position: p.mouse, Scroll: f32.Pt(0, 200*p.scale)})
	p.look()
	p.click("Delete profile…")
	p.expect("Nothing is deleted before that.")
	p.click("Close and continue")
	if !p.RestartForProfile() || !p.Quitting() {
		t.Fatal("the profile stays open")
	}
	p.a.Shutdown()
	p.ProfileKey().Close()

	next := func() *person {
		u := New(func() {}, testCache())
		u.instanceRing = r
		t.Cleanup(u.Stop)
		if err := u.PrepareUsers(dir, folders[1], p.RestartForProfile()); err != nil {
			t.Fatal(err)
		}
		return at(t, u)
	}
	q := next()
	q.expect("Delete this profile?")
	q.expect(folders[1])
	q.click("Cancel")
	q.expect("Sign in to GigaPuTTY")
	if _, err := os.Stat(folders[1]); err != nil {
		t.Fatal("deleted without an answer: ", err)
	}
	q = next()
	q.write("DELETE")
	q.click("Delete profile")
	q.wait("only Bench is left", func() bool { return q.reads("Bench") && !q.reads("Delete this profile?") })
	if _, err := os.Stat(folders[1]); !os.IsNotExist(err) {
		t.Fatal("the folder is still there: ", err)
	}
	if _, err := os.Stat(filepath.Join(folders[0], "profile.key")); err != nil {
		t.Fatal("the other profile is gone: ", err)
	}
}

// Nobody gets a hidden password out of its field.
func TestPasswordFieldsCannotBeCopied(t *testing.T) {
	p := usersWindow(t, t.TempDir(), "", profileRing{})
	copied := func(field, text string, name key.Name) string {
		t.Helper()
		p.fill(field, text)
		p.key("A", key.ModShortcut)
		p.key(name, key.ModShortcut)
		_, b, _ := p.router.WriteClipboard()
		return string(b)
	}
	if got := copied("Profile name", "Bench", "C"); got != "Bench" {
		t.Fatalf("a name cannot be copied: %q", got)
	}
	for _, name := range []key.Name{"C", "X"} {
		if got := copied("Master passphrase", "Core-Switch-145", name); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	p.fill("Repeat master passphrase", "Core-Switch-145")
	p.expect("All requirements met.") // and nothing was cut
}

// The buttons are there to be used, also with STIG hardening.
func TestButtonsWithHardening(t *testing.T) {
	const pass, enable = "X5+9vmRW2#kD8wZx", "Right-one-1"
	dir, r := t.TempDir(), profileRing{}
	a, err := vault.CreateUser(dir, "Operator", pass, r)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	open := func() *person {
		p := usersWindow(t, dir, a.Directory(), r)
		p.write(pass)
		p.click("Sign in")
		attachUser(t, p)
		return p
	}
	var answers []string
	var mu sync.Mutex
	session, _ := simulatedSwitch(t, switchConfig{prompts: true, enable: func(s string) bool {
		mu.Lock()
		defer mu.Unlock()
		answers = append(answers, s)
		return s == enable
	}})
	// The key of the device has to be known before.
	p := open()
	p.signIn(p.launch(session, false))
	p.setting("Profile security")
	p.click("Change security preset…")
	p.click("STIG hardening")
	p.expect("Buttons, macros and snippets work when you start them.")
	p.click("Apply and reopen")
	p.a.Shutdown()
	p.ProfileKey().Close()

	v := open()
	if !v.security.Strict() {
		t.Fatal("not hardened")
	}
	terminal := v.launch(session, false)
	v.signIn(terminal)
	v.wait("a prompt", func() bool { return strings.HasSuffix(strings.TrimSpace(terminal.all()), "lab-switch#") })
	terminal.bar = "cisco-ios"
	v.look()
	v.click("Int brief")
	v.wait("the command", func() bool { return strings.Contains(terminal.all(), "lab-switch# show ip interface brief") })
	// Enable has no password. It is typed in the terminal, which hides it.
	v.click("Enable")
	v.wait("the question", func() bool { return strings.HasSuffix(strings.TrimSpace(terminal.all()), "assword:") })
	if v.top() != nil {
		t.Error("the button asks for a password")
	}
	v.focus = terminal
	v.look()
	v.write(enable)
	v.key(key.NameReturn, 0)
	v.wait("the answer", func() bool { mu.Lock(); defer mu.Unlock(); return len(answers) > 0 })
	mu.Lock()
	if !slices.Equal(answers, []string{enable}) {
		t.Errorf("%q", answers)
	}
	mu.Unlock()
	if strings.Contains(terminal.all(), enable) {
		t.Error("the password is on the screen")
	}
	v.wait("the prompt", func() bool { return strings.HasSuffix(strings.TrimSpace(terminal.all()), "lab-switch#") })

	// A button with a password in it is neither saved nor sent.
	v.UI.press(model.Button{Label: "Bad", Action: "insert", Value: "snmp-server community Hunter2!"})
	v.expect("There is a password in the text")
	v.command("buttons")
	v.look()
	v.click("Button")
	v.expect("What it does")
	v.fill("Label", "Bad")
	v.click("Sends text or a macro")
	v.click("Inserts text without Enter")
	v.fill("Text to type into this terminal", "snmp-server community Hunter2!")
	v.expect("A button cannot have one")
	v.click("Save")
	v.expect("Bad: there is a password in the text")
}

func TestLocalShellSecurityControls(t *testing.T) {
	p := sit(t)
	if len(p.state.Shells) == 0 {
		t.Skip("no local shells")
	}
	p.click("Run as administrator…")
	// Never approve elevation as part of a test. An unsupported host should
	// report why instead of silently opening an unprivileged shell.
	if !p.reads("Administrator shell unavailable") {
		p.expect("Open an administrator shell?")
		if !p.top().safe || p.top().click == "" {
			t.Fatal("unsafe default")
		}
	}
	p.key(key.NameEscape, 0)
	if len(p.tabs) != 0 {
		t.Fatal("started without confirmation")
	}
	p.session(model.Session{Protocol: model.ProtoLocal, Name: "PowerShell"})
	p.look()
	if p.sees("Criticality") || p.reads("Production: mark") {
		t.Fatal("labels on local shell")
	}
	p.cancel()
	p.session(model.Session{Protocol: model.ProtoSSH})
	p.look()
	if !p.sees("Criticality") || !p.reads("Production: mark") {
		t.Fatal("device labels missing")
	}
}

func TestPortableUserDesktop(t *testing.T) {
	root, r, usb := t.TempDir(), profileRing{}, t.TempDir()
	pass := "X5+9vmRW2#kD8wZx"
	p := usersWindow(t, root, "", r)
	p.click("Portable profile")
	p.expect("Create a portable user")
	if p.sees("Insecure sign-in…") {
		t.Fatal("offered portable auto unlock")
	}
	p.fill("Profile name", "Road kit")
	p.fill("Master passphrase", pass)
	p.fill("Repeat master passphrase", pass)
	p.click("Create user")
	attachUser(t, p)
	if !p.ProfileKey().Portable() {
		t.Fatal("not portable")
	}
	for at, v := range r { // the name for the list, and no key
		if len(r) != 1 || v != `{"name":"Road kit","preset":"default"}` {
			t.Fatal("unexpected local key", at, v)
		}
	}
	p.setting("Profile security")
	p.expect("Portable · " + p.ProfileKey().PortableID())
	p.click("After 15 minutes")
	p.click("After 5 minutes")
	p.click("Export portable profile…")
	p.fill("Destination folder", usb)
	p.fill("Master passphrase", pass)
	p.click("Export profile")
	p.waitFor(90*time.Second, "portable export", func() bool { return p.reads("Portable profile saved") })
	files, err := os.ReadDir(usb)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	dir := filepath.Join(usb, files[0].Name())
	p.a.Shutdown()
	p.ProfileKey().Close()

	q := usersWindow(t, t.TempDir(), "", profileRing{})
	q.click("Import profile…")
	q.click("Browse…")
	q.expect("Choose the folder containing profile.key")
	q.cancel()
	q.fill("Portable folder", dir)
	q.fill("Profile name", "Imported")
	q.fill("Portable passphrase", pass)
	q.click("Import user")
	q.waitFor(90*time.Second, "imported user selected", func() bool { return q.reads("Sign in to GigaPuTTY") && q.reads("Imported") })
	if !q.ProfilePending() || q.a != nil {
		t.Fatal("import automatically started the backend")
	}
	q.write(pass)
	q.click("Sign in")
	attachUser(t, q)
	if q.ProfileKey().UserName() != "Imported" || q.ProfileKey().Portable() || q.state.Settings.VaultLockMin != 5 {
		t.Fatal("settings or protection changed")
	}
	s := usersWindow(t, dir, "", profileRing{})
	s.expect("Portable · ")
	s.write(pass)
	s.click("Sign in")
	attachUser(t, s)
	if !s.ProfileKey().Portable() || s.ProfileKey().UserName() != "Road kit" || s.state.Settings.VaultLockMin != 5 {
		t.Fatal("lost portable user")
	}
}

func TestRenameProfileDesktop(t *testing.T) {
	for _, mode := range []string{"local", "portable"} {
		t.Run(mode, func(t *testing.T) {
			root, r := t.TempDir(), profileRing{}
			const pass = "X5+9vmRW2#kD8wZx"
			create := vault.CreateUser
			if mode == "portable" {
				create = vault.CreatePortableUser
			}
			profile, err := create(root, "Before", pass, r)
			if err != nil {
				t.Fatal(err)
			}
			id, dir := profile.PortableID(), profile.Directory()
			profile.Close()
			p := usersWindow(t, root, dir, r)
			p.write(pass)
			p.click("Sign in")
			attachUser(t, p)
			backend := p.a
			p.setting("Profile security")
			p.click("Rename profile…")
			p.fill("Profile name", "Canceled")
			p.cancel()
			p.expect("User · Before")
			p.click("Rename profile…")
			p.fill("Profile name", "After")
			if mode == "portable" {
				p.expect(id)
				p.tab()
				p.write(pass)
			} else if p.sees("Current master passphrase") {
				t.Fatal("asked for passphrase to rename local user")
			}
			p.click("Rename")
			p.waitFor(90*time.Second, "profile name updated", func() bool { return p.reads("User · After") })
			if p.a != backend || p.Quitting() || p.ProfileKey().Directory() != dir || p.ProfileKey().PortableID() != id {
				t.Fatal("rename changed workspace")
			}
			p.click("Done")
			p.command("rename-profile")
			p.look()
			p.expect("Profile name")
			p.cancel()
			p.a.Shutdown()
			p.ProfileKey().Close()
			q := usersWindow(t, root, dir, r)
			q.expect("After")
			if mode == "portable" {
				q.expect(id)
				q = usersWindow(t, root, dir, profileRing{}) // another computer
				q.expect("Portable · " + id)
				if q.reads("After") {
					t.Fatal("revealed private name before sign-in")
				}
			}
		})
	}
}
