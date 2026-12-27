package vault

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPortableUserWithoutKeyring(t *testing.T) {
	root := t.TempDir()
	if _, err := CreatePortableUser(root, "Portable", "", noRing{}); err == nil {
		t.Fatal("portable sign-in without a passphrase")
	}
	p, err := CreatePortableUser(root, "Travel crew", good, noRing{})
	must(t, err)
	dir, id := p.Directory(), p.PortableID()
	if id == "" || !p.HasPassphrase() || p.Automatic() {
		t.Fatal("not a portable user")
	}
	must(t, p.Write(filepath.Join(dir, "buttons.json"), []byte("private command")))
	p.Close()
	dest := t.TempDir()
	must(t, os.Rename(filepath.Join(root, userSpace), filepath.Join(dest, userSpace)))
	users, err := Users(dest, noRing{})
	must(t, err)
	if len(users) != 1 || users[0].Name != "Portable · "+id || !users[0].Portable || users[0].Problem != "" || users[0].Automatic {
		t.Fatal(users)
	}
	dir = users[0].Dir
	key, err := os.ReadFile(filepath.Join(dir, profileFile))
	must(t, err)
	if bytes.Contains(key, []byte("Travel crew")) {
		t.Fatal("readable portable name")
	}
	for _, pass := range []string{"", "wrong"} {
		if _, err := OpenInstance(dir, pass, false, noRing{}); err == nil {
			t.Fatal("wrong password passed")
		}
	}
	p, err = OpenInstance(dir, good, false, noRing{})
	must(t, err)
	if p.UserName() != "Travel crew" {
		t.Fatal("lost encrypted user name")
	}
	p.LockScreen()
	must(t, p.UnlockScreen(good))
	must(t, p.ChangePassphrase(good, better))
	if !p.Portable() || p.PortableID() == id {
		t.Fatal("portable key did not rotate")
	}
	p.Close()
	if _, err := OpenInstance(dir, good, false, noRing{}); err == nil {
		t.Fatal("old password passed")
	}
	p, err = OpenInstance(dir, better, false, noRing{})
	must(t, err)
	raw, err := p.Read(filepath.Join(dir, "buttons.json"))
	must(t, err)
	if string(raw) != "private command" {
		t.Fatal("wrong data")
	}
	p.Activity(time.Now().Add(-time.Hour), 1)
	p.LockScreen()
	if !p.IdleSignOut() || p.UnlockScreen(better) == nil || !p.ScreenLocked() {
		t.Fatal("timed out profile resumed")
	}
	p.Close()
	plan, err := PlanReset(dir)
	must(t, err)
	must(t, plan.ResetWithKeyring(noRing{}))
	users, err = Users(dest, noRing{})
	must(t, err)
	if len(users) != 0 {
		t.Fatal(users)
	}
}

func TestPortableTransfer(t *testing.T) {
	root, usb, other := t.TempDir(), t.TempDir(), t.TempDir()
	r, another := ring(), ring()
	p, err := CreateUser(root, "Operator", "", r)
	must(t, err)
	defer p.Close()
	user := p.Directory()
	private := []byte("sensitive tenant data")
	for _, name := range []string{"settings.json", "buttons.json", "automation.json", "security.json", "scripts/run.py", "configurations/saved.txt", "highlight/keywords/set.ini", "authorities/ca.pem", "pending-plans/old"} {
		must(t, p.Write(filepath.Join(user, name), private))
	}
	must(t, p.Write(filepath.Join(user, "logs.json"), []byte(`{"items":[{"path":"logs/test.log"},{"path":"/elsewhere/private.log"},{"path":"C:/logs/external.log"}]}`)))
	must(t, os.WriteFile(filepath.Join(user, "manual-export.txt"), private, 0600))
	must(t, os.Mkdir(filepath.Join(user, "logs"), 0700))
	f, err := os.Create(filepath.Join(user, "logs", "test.log"))
	must(t, err)
	w, err := p.Log(f, 0)
	must(t, err)
	long := bytes.Repeat(private, 6000)
	_, err = w.Write(long)
	must(t, err)
	w.Close()
	must(t, f.Close())
	v := Open(filepath.Join(user, "vault.json"), r)
	v.Profile = p
	must(t, v.InitProfile())
	must(t, v.Set("enable", "private enable secret"))
	v.Remember("temporary", "one time")
	defer v.Lock()
	if _, err := p.ExportUser(usb, "", nil); err == nil {
		t.Fatal("unprotected export")
	}
	if _, err := p.ExportUser(user, good, nil); err == nil {
		t.Fatal("nested export")
	}
	copyDir, err := p.ExportUser(usb, good, nil)
	must(t, err)
	if len(r.m) != 1 {
		t.Fatal("portable copy touched the local key storage")
	}
	for _, rel := range []string{"manual-export.txt", "pending-plans/old"} {
		if _, err := os.Stat(filepath.Join(copyDir, rel)); !os.IsNotExist(err) {
			t.Fatal("unexpected exported file", rel)
		}
	}
	if _, err := ImportUser(other, user, "Test", good, another, nil); err == nil {
		t.Fatal("imported local profile")
	}
	if _, err := ImportUser(other, copyDir, "Test", "wrong", another, nil); err == nil {
		t.Fatal("imported with wrong passphrase")
	}
	dst, err := ImportUser(other, copyDir, "New operator", good, another, nil)
	must(t, err)
	if len(another.m) != 1 {
		t.Fatal("expected one new local key")
	}
	if _, err := ImportUser(other, copyDir, "New operator", good, another, nil); err == nil {
		t.Fatal("overwrote existing user")
	}
	if _, err := OpenInstance(dst, good, false, r); err == nil {
		t.Fatal("opened imported user with original local key store")
	}
	for _, dir := range []string{copyDir, dst} {
		var store Keyring = noRing{}
		if dir == dst {
			store = another
		}
		q, err := OpenInstance(dir, good, false, store)
		must(t, err)
		defer q.Close()
		if q.Portable() != (dir == copyDir) || bytes.Equal(p.private.bytes(), q.private.bytes()) {
			t.Fatal("wrong protection or shared data key")
		}
		for _, name := range []string{"settings.json", "buttons.json", "automation.json", "security.json", "scripts/run.py", "configurations/saved.txt", "highlight/keywords/set.ini", "authorities/ca.pem"} {
			path := filepath.Join(dir, name)
			raw, err := os.ReadFile(path)
			must(t, err)
			if bytes.Contains(raw, private) {
				t.Fatal("plaintext", name)
			}
			if _, err := p.decrypt(name, raw); err == nil {
				t.Fatal("other user decrypted", name)
			}
			plain, err := q.Read(path)
			must(t, err)
			if !bytes.Equal(plain, private) {
				t.Fatal("data changed", name)
			}
		}
		index, err := q.Read(filepath.Join(dir, "logs.json"))
		must(t, err)
		if string(index) != `{"items":[{"path":"logs/test.log"}]}` {
			t.Fatal("transferred external log", string(index))
		}
		data, err := q.ReadSelected(filepath.Join(dir, "logs", "test.log"))
		must(t, err)
		if !bytes.Equal(data, long) {
			t.Fatal("truncated log")
		}
		saved := Open(filepath.Join(dir, "vault.json"), store)
		saved.Profile = q
		if val, ok := saved.Get("enable"); !ok || val != "private enable secret" || saved.Has("temporary") {
			t.Fatal("wrong saved credentials")
		}
		if bytes.Equal(v.key.bytes(), saved.key.bytes()) {
			t.Fatal("shared vault key")
		}
		saved.Lock()
		q.Close()
	}
	bad := filepath.Join(copyDir, "vault.json")
	data, err := os.ReadFile(bad)
	must(t, err)
	data[len(data)-1] ^= 128
	must(t, os.WriteFile(bad, data, 0600))
	if _, err := ImportUser(other, copyDir, "Damaged", good, another, nil); err == nil {
		t.Fatal("accepted damaged backup")
	}
	entries, err := os.ReadDir(filepath.Join(other, userSpace))
	must(t, err)
	if len(entries) != 1 || len(another.m) != 1 {
		t.Fatal("failed import left partial user")
	}
	plan, err := PlanReset(copyDir)
	must(t, err)
	must(t, plan.ResetWithKeyring(r))
	if len(r.m) != 1 || len(another.m) != 1 {
		t.Fatal("reset crossed user boundary")
	}
}
