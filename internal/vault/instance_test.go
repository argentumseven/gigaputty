package vault

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInstanceLifecycle(t *testing.T) {
	dir := t.TempDir()
	secret := []byte("canary literal enable password, username, token")
	for _, name := range []string{"sessions.json", "buttons.json", "automation.json", "security.json"} {
		must(t, os.WriteFile(filepath.Join(dir, name), secret, 0600))
	}
	if _, err := OpenInstance(dir, "", true, noRing{}); err == nil || IsAutomaticProfile(dir) {
		t.Fatal("converted despite missing OS store")
	}
	r := ring()
	p, err := OpenInstance(dir, "", true, r)
	must(t, err)
	defer p.Close()
	p.Activity(time.Now().Add(-time.Hour), 0)
	if p.HasPassphrase() || !p.Automatic() || !IsAutomaticProfile(dir) || p.ScreenLocked() {
		t.Fatal("wrong access mode")
	}
	for _, name := range []string{"sessions.json", "buttons.json", "automation.json", "security.json"} {
		path := filepath.Join(dir, name)
		b, err := os.ReadFile(path)
		must(t, err)
		if bytes.Contains(b, secret) || !sealedData(b) {
			t.Fatalf("plaintext at rest in %s", name)
		}
		b, err = p.Read(path)
		must(t, err)
		if !bytes.Equal(b, secret) {
			t.Fatal(name)
		}
	}
	v := Open(filepath.Join(dir, "vault.json"), r)
	v.Profile = p
	must(t, v.InitProfile())
	must(t, v.Set("enable", "secret"))
	v.Lock()
	p.Close()
	if _, err := p.Read(filepath.Join(dir, "buttons.json")); err == nil {
		t.Fatal("read after close")
	}
	if _, err := OpenProfile(dir, "", false); err == nil {
		t.Fatal("blank password decrypted account profile")
	}
	if _, err := OpenInstance(dir, "", false, ring()); err == nil {
		t.Fatal("profile copied across OS accounts")
	}
	if ChoosePlain(dir) == nil {
		t.Fatal("downgraded to plaintext")
	}
	p, err = OpenInstance(dir, "", false, r)
	must(t, err)
	defer p.Close()
	previous, err := os.ReadFile(filepath.Join(dir, profileFile))
	must(t, err)
	must(t, p.ChangePassphrase("", better))
	if len(r.m) != 1 {
		t.Fatal("old instance key still present")
	}
	if _, _, err := openInstanceKey(dir, previous, r, ""); err == nil {
		t.Fatal("used pre-passphrase backup")
	}
	if !p.HasPassphrase() || IsAutomaticProfile(dir) {
		t.Fatal("did not remove automatic unlock")
	}
	p.Close()
	if _, err := OpenInstance(dir, "", false, r); err == nil {
		t.Fatal("account bypassed app passphrase")
	}
	next, err := OpenInstance(dir, better, false, r)
	must(t, err)
	defer next.Close()
	v.Profile = next
	defer v.Lock()
	if got, ok := v.Get("enable"); !ok || got != "secret" {
		t.Fatal("lost enable password")
	}
}

func TestInstanceCopyAndReset(t *testing.T) {
	for _, pass := range []string{"", better} {
		t.Run(map[bool]string{true: "passphrase", false: "automatic"}[pass != ""], func(t *testing.T) {
			r := ring()
			dir, copyDir := t.TempDir(), t.TempDir()
			p, err := OpenInstance(dir, pass, true, r)
			must(t, err)
			must(t, p.Write(filepath.Join(dir, "sessions.json"), []byte("private data")))
			p.Close()
			for _, file := range []string{profileFile, "sessions.json"} {
				data, err := os.ReadFile(filepath.Join(dir, file))
				must(t, err)
				must(t, os.WriteFile(filepath.Join(copyDir, file), data, 0600))
			}
			if _, err := OpenInstance(copyDir, pass, false, r); err == nil {
				t.Fatal("copy opened with the original account and correct passphrase")
			}
			if _, err := OpenInstance(dir, pass, false, ring()); err == nil {
				t.Fatal("another account could open original")
			}
			if _, err := OpenProfile(dir, pass, false); err == nil {
				t.Fatal("passphrase bypassed binding")
			}
			plan, err := PlanReset(copyDir)
			must(t, err)
			must(t, plan.ResetWithKeyring(r))
			if len(r.m) != 1 {
				t.Fatal("copy reset erased original key")
			}
			original, err := OpenInstance(dir, pass, false, r)
			must(t, err)
			original.Close()
			before, err := os.ReadFile(filepath.Join(dir, profileFile))
			must(t, err)
			plan, err = PlanReset(dir)
			must(t, err)
			must(t, plan.ResetWithKeyring(r))
			if len(r.m) != 0 {
				t.Fatal("instance key survived reset")
			}
			must(t, os.WriteFile(filepath.Join(dir, profileFile), before, 0600))
			if _, err := OpenInstance(dir, pass, false, r); err == nil {
				t.Fatal("old key was reusable after reset")
			}
		})
	}
}
func TestLegacyBinding(t *testing.T) {
	dir, r := t.TempDir(), ring()
	p, err := OpenProfile(dir, good, true)
	must(t, err)
	p.Close()
	if _, err := OpenInstance(dir, "wrong", false, r); err == nil || !LegacyProfile(dir) || len(r.m) > 0 {
		t.Fatal("bound without authenticating")
	}
	if _, err := OpenInstance(dir, good, false, noRing{}); err == nil || !LegacyProfile(dir) {
		t.Fatal("changed legacy format on missing credential store")
	}
	p, err = OpenInstance(dir, good, false, r)
	must(t, err)
	defer p.Close()
	p.LockScreen()
	must(t, p.UnlockScreen(good))
	if LegacyProfile(dir) {
		t.Fatal("remained portable")
	}
	must(t, p.ChangePassphrase(good, better))
	p.LockScreen()
	if p.UnlockScreen(good) == nil {
		t.Fatal("old passphrase usable")
	}
	must(t, p.UnlockScreen(better))
}

func TestInstanceAdoptsPreviousVault(t *testing.T) {
	for _, pass := range []string{"", good} {
		r, dir := ring(), t.TempDir()
		path := filepath.Join(dir, "vault.json")
		v := Open(path, r)
		must(t, v.Protect("", Protection{Passphrase: pass}))
		must(t, v.Set("login", "canary one"))
		must(t, v.Set("enable", "canary two"))
		v.Lock()
		must(t, ChoosePlain(dir))
		if PreviousVault(dir) != (pass != "") {
			t.Fatal("wrong authentication prompt")
		}
		if pass != "" {
			if _, err := OpenWithVault(dir, better, true, r, "wrong"); err == nil {
				t.Fatal("accepted wrong vault password")
			}
			if on, _, _ := ProfileState(dir); on {
				t.Fatal("installed a key before verifying previous password")
			}
		}
		p, err := OpenWithVault(dir, better, true, r, pass)
		must(t, err)
		if len(r.m) != 1 || PreviousVault(dir) {
			t.Fatal("old password wrapper survived migration")
		}
		p.Close()
		p, err = OpenInstance(dir, better, false, r)
		must(t, err)
		v.Profile = p
		for name, expected := range map[string]string{"login": "canary one", "enable": "canary two"} {
			if s, ok := v.Get(name); !ok || s != expected {
				t.Fatal("lost previous credential", name)
			}
		}
		v.Lock()
		p.Close()
	}
}

func TestTemporaryProfile(t *testing.T) {
	p, err := NewTemporary()
	must(t, err)
	defer p.Close()
	dir := p.Directory()
	t.Cleanup(func() { os.RemoveAll(dir) })
	must(t, p.CheckDir(dir))
	path := filepath.Join(dir, "commands.json")
	must(t, p.Write(path, []byte("canary example")))
	before, err := os.ReadFile(path)
	must(t, err)
	if !sealedData(before) || bytes.Contains(before, []byte("canary")) {
		t.Fatal("temporary profile not sealed")
	}
	if _, err := os.Stat(filepath.Join(dir, profileFile)); !os.IsNotExist(err) {
		t.Fatal("temporary session persisted a key")
	}
	p.Close()
	if _, err := p.Read(path); err == nil {
		t.Fatal("key survived exit")
	}
}

func TestResetRetriesKeyRemoval(t *testing.T) {
	dir, r := t.TempDir(), ring()
	p, err := OpenInstance(dir, "", true, r)
	must(t, err)
	p.Close()
	plan, err := PlanReset(dir)
	must(t, err)
	if err := plan.ResetWithKeyring(noRing{}); err == nil {
		t.Fatal("claimed success with inaccessible key")
	}
	if _, _, err := ProfileState(dir); err == nil {
		t.Fatal("opened half-reset profile")
	}
	if _, err := os.Stat(filepath.Join(dir, profileFile)); err != nil {
		t.Fatal("could not retry key removal")
	}
	plan, err = PlanReset(dir)
	must(t, err)
	must(t, plan.ResetWithKeyring(r))
	if len(r.m) > 0 {
		t.Fatal("failed to erase key")
	}
}
