package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResetProfileStorage(t *testing.T) {
	dir := t.TempDir()
	put := func(name string) {
		t.Helper()
		path := filepath.Join(dir, name)
		must(t, os.MkdirAll(filepath.Dir(path), 0700))
		must(t, os.WriteFile(path, []byte("original"), 0600))
	}
	for _, name := range []string{"unrelated.txt", "other/keep", "notes.lock", ".window.lock", "scripts/mine.py"} {
		put(name)
	}
	if _, err := PlanReset(dir); err == nil {
		t.Fatal("accepted a folder without a profile")
	}
	profile, err := OpenProfile(dir, good, true)
	must(t, err)
	profile.Close()
	for _, name := range []string{"sessions.json", "state.json", "vault.json", "commands/a.sealed", "server_ed25519", "activity.log.1", "crash-2026-04-01-101010.log", "known_hosts", "authorities/ca.pem", "shared/test", "highlight/keywords/set.ini", "settings.json.513.tmp", "profile.key.lock", "logs/file.log", "python/data", "cache/fonts", "pending-plans/plan"} {
		put(name)
	}
	outside := t.TempDir()
	other := filepath.Join(outside, "keep")
	must(t, os.WriteFile(other, []byte("original"), 0600))
	if err := os.Symlink(outside, filepath.Join(dir, "configurations")); err != nil {
		t.Log("links unavailable", err)
	}
	plan, err := PlanReset(dir)
	must(t, err)
	if err := plan.Reset("wrong"); !errors.Is(err, errProfile) {
		t.Fatal("incorrect passphrase authorized reset", err)
	}
	if _, err := os.Stat(filepath.Join(dir, resetMarker)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed authorization left a marker")
	}
	if _, err := os.Stat(filepath.Join(dir, "logs/file.log")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, profileFile)
	key, err := os.ReadFile(path)
	must(t, err)
	put(profileFile)
	if err := plan.Reset(good); err == nil {
		t.Fatal("ignored replacement of the key")
	}
	if _, err := PlanReset(dir); err == nil {
		t.Fatal("accepted damaged key")
	}
	must(t, os.WriteFile(path, key, 0600))
	put("automation.json")
	if err := plan.Reset(good); err == nil {
		t.Fatal("ignored a change since preview")
	}
	put(resetMarker)
	if _, _, err := ProfileState(dir); err == nil {
		t.Fatal("incomplete reset was not detected")
	}
	plan, err = PlanReset(dir)
	must(t, err)
	must(t, plan.Reset(good))
	for _, path := range []string{other, filepath.Join(dir, "unrelated.txt"), filepath.Join(dir, "other/keep"), filepath.Join(dir, "notes.lock"), filepath.Join(dir, ".window.lock")} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "original" {
			t.Errorf("unrelated file changed at %s", path)
		}
	}
	entries, err := os.ReadDir(dir)
	must(t, err)
	if len(entries) != 4 {
		t.Errorf("unexpected survivors: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(dir, resetMarker)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("marker left behind")
	}
	if on, asked, err := ProfileState(dir); on || asked || err != nil {
		t.Fatal("profile not fresh", err)
	}
}
