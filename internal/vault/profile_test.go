package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/argentumseven/gigaputty/internal/disk"
)

func TestProfileConversionAndRecovery(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "old")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := func(name string) string { return filepath.Join(dir, name) }
	write := func(name string, data []byte) {
		t.Helper()
		if err := disk.Write(path(name), data); err != nil {
			t.Fatal(err)
		}
	}
	raw := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	files := []string{"buttons.json", "snippets.json", "triggers.json", "automation.json", "credentials.json", "settings.json", "sessions.json", "found.json", "configs.json", "logs.json", "state.json", "known_hosts", "server_ed25519", "server_rsa", "vault.json.123.tmp", "scripts/one/a.py", "scripts/b.js", "logs/out.log", "logs/one/session.cast", "configurations/router.cfg", "highlight/keywords/abc.ini", "highlight/highlight.json", "activity.log", "activity.log.1", "pending-plans/test", "authorities/test.pem", "crash.log", "crash-2025.log", "sessions.json.2345.tmp"}
	canary := []byte("local-private-material-83651")
	for _, name := range files {
		write(name, canary)
	}
	write("shared/leave.py", canary)
	if err := ChoosePlain(dir); err != nil {
		t.Fatal(err)
	}
	if on, asked, err := ProfileState(dir); on || !asked || err != nil {
		t.Fatal(on, asked, err)
	}
	if _, err := OpenProfile(dir, "short", true); err == nil {
		t.Fatal("accepted weak master passphrase")
	}
	pass, next := Suggest(), Suggest()
	p, err := OpenProfile(dir, pass, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := ChoosePlain(dir); err == nil {
		t.Fatal("permitted downgrade")
	}
	if err := (*Profile)(nil).CheckDir(dir); err == nil {
		t.Fatal("allowed locked profile")
	}
	if !bytes.Equal(raw("shared/leave.py"), canary) {
		t.Fatal("changed external data")
	}
	for _, name := range files {
		if bytes.Contains(raw(name), canary) {
			t.Errorf("plaintext in %s", name)
		}
		if v, err := p.ReadSelected(path(name)); err != nil || !bytes.Equal(v, canary) {
			t.Errorf("reading %s: %v", name, err)
		}
	}
	if bytes.Contains(raw(profileFile), []byte(pass)) {
		t.Fatal("master passphrase persisted")
	}
	// Simulate a restart between two atomic replacements.
	key := raw(profileFile)
	secret, wrapping, err := unwrapProfile(key, pass)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := wrapProfile(secret, wrapping, key[len(keyMagic)+1:len(keyMagic)+33], 'P')
	clear(secret)
	clear(wrapping)
	if err != nil {
		t.Fatal(err)
	}
	write(profileFile, pending)
	write("buttons.json", canary)
	p.Close()
	if _, err := p.Read(path("settings.json")); !errors.Is(err, ErrLocked) {
		t.Fatal(err)
	}
	if _, err := OpenProfile(dir, next, false); err == nil {
		t.Fatal("wrong passphrase unlocked")
	}
	if !bytes.Equal(raw("buttons.json"), canary) || !bytes.Equal(raw(profileFile), pending) {
		t.Fatal("failed unlock modified files")
	}
	p, err = OpenProfile(dir, pass, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if bytes.Contains(raw("buttons.json"), canary) || raw(profileFile)[len(keyMagic)] != 'R' {
		t.Fatal("conversion did not resume")
	}
	orig := raw("buttons.json")
	for _, bad := range [][]byte{raw("snippets.json"), canary, orig[:len(orig)-1]} {
		write("buttons.json", bad)
		if _, err := p.Read(path("buttons.json")); err == nil {
			t.Fatal("accepted wrong file")
		}
		if err := p.Write(path("buttons.json"), canary); err == nil || !bytes.Equal(raw("buttons.json"), bad) {
			t.Fatal("overwrote damaged file")
		}
	}
	write("buttons.json", orig)
	if err := p.ChangePassphrase(pass, next); err != nil {
		t.Fatal(err)
	}
	p.Close()
	moved := filepath.Join(filepath.Dir(dir), "new folder")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	dir = moved
	if _, err := OpenProfile(dir, pass, false); err == nil {
		t.Fatal("old passphrase unlocked after change")
	}
	p, err = OpenProfile(dir, next, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if v, err := p.Read(path("buttons.json")); err != nil || !bytes.Equal(v, canary) || !bytes.Equal(raw("buttons.json"), orig) {
		t.Fatal("rewrap or move lost data", err)
	}
	p.Close()
	if err := os.Remove(path(profileFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenProfile(dir, next, true); err == nil {
		t.Fatal("overwrote missing key")
	}
	if err := ChoosePlain(dir); err == nil {
		t.Fatal("downgraded damaged profile")
	}
}

func TestProfilePreflight(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "scripts")); err != nil {
		t.Skip(err)
	}
	if _, err := OpenProfile(dir, Suggest(), true); err == nil {
		t.Fatal("converted symlink")
	}
	if on, _, err := ProfileState(dir); err != nil || on {
		t.Fatal("created key before preflight", err)
	}
}

func TestProfileExportLocations(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	dir := filepath.Join(parent, "profile")
	src := filepath.Join(dir, "configurations", "switch.cfg")
	if err := disk.Write(src, []byte("test configuration")); err != nil {
		t.Fatal(err)
	}
	pass := Suggest()
	p, err := OpenProfile(dir, pass, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	reject := func(t *testing.T, p *Profile, dst string) {
		t.Helper()
		src := filepath.Join(p.dir, "configurations", "switch.cfg")
		if err := p.ExportCopy(src, dst); err == nil {
			t.Errorf("exported inside protected profile at %q", dst)
		}
		if err := p.ExportText(dst, "unprotected output"); err == nil {
			t.Errorf("saved text inside protected profile at %q", dst)
		}
		if _, err := os.Lstat(dst); !os.IsNotExist(err) {
			t.Errorf("export left a file at %q: %v", dst, err)
		}
	}
	reject(t, p, filepath.Join("profile", "clear.cfg"))
	reject(t, p, filepath.Join("profile", "configurations", "copy.cfg"))
	reject(t, p, filepath.Join(dir, "configurations", "absolute.cfg"))
	if err := p.ExportCopy(src, "profile-backup.cfg"); err != nil {
		t.Fatal("export to a sibling file", err)
	}
	t.Run("alias", func(t *testing.T) {
		alias := filepath.Join(parent, "alias")
		if err := os.Symlink(parent, alias); err != nil {
			t.Skip(err)
		}
		reject(t, p, filepath.Join(alias, "profile", "configurations", "via-alias.cfg"))
		// The profile can also have been opened through an alias of its parent.
		other, err := OpenProfile(filepath.Join(alias, "profile"), pass, false)
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		reject(t, other, filepath.Join(dir, "configurations", "via-real-path.cfg"))
	})
}
