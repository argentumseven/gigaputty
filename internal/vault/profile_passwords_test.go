package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProfilePasswords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "portable")
	must(t, os.Mkdir(dir, 0700))
	path := filepath.Join(dir, "vault.json")
	v := Open(path, noRing{})
	if v.InitProfile() == nil {
		t.Fatal("allowed an unencrypted profile")
	}
	p, err := OpenProfile(dir, good, true)
	must(t, err)
	defer p.Close()
	v.Profile = p
	v.Forbid(errors.New("disabled by administrator"))
	if v.InitProfile() == nil {
		t.Fatal("storage policy ignored")
	}
	v.Forbid(nil)
	if v.Protect("", Protection{Passphrase: better}) == nil || v.Protect("", Protection{Bound: true}) == nil {
		t.Fatal("ambiguous protection")
	}
	must(t, v.InitProfile())
	const secret = "saved-test-value-133"
	must(t, v.Set("device:primary", secret))
	if v.InitProfile() == nil {
		t.Fatal("replaced vault on a second initialization")
	}
	v.Lock()
	if s := v.Status(); s.Error != "" || s.Mode != ModeProfile || s.Locked || s.Bound || s.Items != 1 {
		t.Fatal(s)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	inner, err := p.Read(path)
	must(t, err)
	if !sealedData(data) || bytes.Contains(inner, []byte(secret)) || bytes.Contains(inner, []byte("device:primary")) || bytes.Contains(inner, []byte(good)) {
		t.Fatal("unsealed data")
	}
	if _, _, err := Open(path, noRing{}).Lookup("device:primary"); err == nil {
		t.Fatal("credentials available without the profile")
	}
	must(t, p.ChangePassphrase(good, better))
	p.Close()
	if _, _, err := v.Lookup("device:primary"); err == nil {
		t.Fatal("read after profile close")
	}
	v.Lock()
	moved := filepath.Join(filepath.Dir(dir), "moved")
	must(t, os.Rename(dir, moved))
	p2, err := OpenProfile(moved, better, false)
	must(t, err)
	defer p2.Close()
	next := Open(filepath.Join(moved, "vault.json"), noRing{})
	next.Profile = p2
	defer next.Lock()
	if val, ok := next.Get("device:primary"); !ok || val != secret {
		t.Fatal("password did not travel with profile")
	}
	data[len(data)-1] ^= 1
	must(t, os.WriteFile(next.path, data, 0600))
	if err := next.Set("new", "value"); err == nil {
		t.Fatal("rewrote a damaged vault")
	}
}

func TestSeparatePasswordsPreserved(t *testing.T) {
	dir := t.TempDir()
	v := Open(filepath.Join(dir, "vault.json"), noRing{})
	defer v.Lock()
	must(t, v.Protect("", Protection{Passphrase: good}))
	must(t, v.Set("example", "old value"))
	v.Lock()
	original, err := os.ReadFile(v.path)
	must(t, err)
	if _, err := OpenProfile(dir, better, true); err == nil {
		t.Fatal("converted a separate vault without warning")
	}
	unchanged, err := os.ReadFile(v.path)
	must(t, err)
	if !bytes.Equal(original, unchanged) {
		t.Fatal("overwrote standalone vault")
	}
	// Simulate an older encrypted profile containing a separate password file.
	must(t, os.Rename(v.path, v.path+".backup"))
	profile, err := OpenProfile(dir, better, true)
	must(t, err)
	defer profile.Close()
	v.Profile = profile
	must(t, profile.Write(v.path, original))
	if v.Status().Error == "" || v.InitProfile() == nil || v.Unlock(good) == nil {
		t.Fatal("separate vault silently opened or replaced")
	}
	if _, _, err := v.Lookup("example"); !errors.Is(err, errSeparate) {
		t.Fatal(err)
	}
	after, err := profile.Read(v.path)
	must(t, err)
	if !bytes.Equal(after, original) {
		t.Fatal("old credentials changed")
	}
	must(t, v.Reset())
	must(t, v.InitProfile())
	if v.Status().Mode != ModeProfile {
		t.Fatal("cannot start fresh")
	}
}

func TestScreenLock(t *testing.T) {
	dir := t.TempDir()
	profile, err := OpenProfile(dir, good, true)
	must(t, err)
	defer profile.Close()
	v := Open(filepath.Join(dir, "vault.json"), noRing{})
	v.Profile = profile
	defer v.Lock()
	must(t, v.InitProfile())
	must(t, v.Set("saved", "value"))
	v.Remember("temp", "temporary")
	profile.Activity(time.Now(), 1)
	if locked, at := profile.ScreenState(); locked || at.IsZero() {
		t.Fatal("missing deadline")
	}
	profile.LockScreen()
	profile.Activity(time.Now(), 0)
	for _, name := range []string{"temp", "saved"} {
		if _, ok, err := v.Lookup(name); ok || !errors.Is(err, errScreenLocked) || v.Has(name) {
			t.Fatal("lookup during lock", err)
		}
	}
	if !errors.Is(v.Set("saved", "second"), errScreenLocked) || v.Reset() == nil {
		t.Fatal("write during lock")
	}
	if profile.UnlockScreen("wrong") == nil || !profile.ScreenLocked() {
		t.Fatal("dismissed lock with wrong passphrase")
	}
	other := t.TempDir()
	second, err := OpenProfile(other, better, true)
	must(t, err)
	second.Close()
	path := filepath.Join(dir, profileFile)
	original, err := os.ReadFile(path)
	must(t, err)
	replacement, err := os.ReadFile(filepath.Join(other, profileFile))
	must(t, err)
	must(t, os.WriteFile(path, replacement, 0600))
	if profile.UnlockScreen(better) == nil || !profile.ScreenLocked() {
		t.Fatal("a different key unlocked the original profile")
	}
	must(t, os.WriteFile(path, original, 0600))
	must(t, profile.UnlockScreen(good))
	if got, ok := v.Get("saved"); !ok || got != "value" {
		t.Fatal("lost saved credential")
	}
	if got, ok := v.Get("temp"); !ok || got != "temporary" {
		t.Fatal("lost temporary credential")
	}
	profile.Activity(time.Now().Add(time.Second*10), 1)
	if !profile.ScreenLocked() {
		t.Fatal("clock rollback bypassed lock")
	}
}
