package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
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
	reset.click("Reset user…")
	reset.expect("Reset user · Morgan")
	reset.write("RESET")
	reset.click("Erase profile")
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
	if _, err := v.a.NewTab("", &model.Session{Protocol: model.ProtoLocal}); err == nil {
		t.Fatal("local shell allowed")
	}
	v.command("open")
	v.look()
	v.expect("Request a one-time SSH maintenance exception")
	v.click("Request a one-time SSH maintenance exception")
	v.expect("Modern SSH is tried first")
	v.cancel()
	for _, id := range []string{"broadcast", "copy-all", "tunnels", "servers", "exchange", "config", "log", "buttons", "history", "export", "scripts", "automation"} {
		if v.usable(commandByID[id]) {
			t.Fatal("enabled", id)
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
	p.fill("User name", "Road kit")
	p.fill("Master passphrase", pass)
	p.fill("Repeat master passphrase", pass)
	p.click("Create user")
	attachUser(t, p)
	if !p.ProfileKey().Portable() || len(r) != 0 {
		t.Fatal("unexpected local key")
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
	q.fill("New user name", "Imported")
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
			if mode == "portable" {
				q.expect("Portable · " + id)
				if q.reads("After") {
					t.Fatal("revealed private name before sign-in")
				}
			} else {
				q.expect("After")
			}
		})
	}
}
