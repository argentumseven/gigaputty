package vault

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSeparateUsers(t *testing.T) {
	dir, r := t.TempDir(), ring()
	one, err := CreateUser(dir, "Tenant A", good, r)
	must(t, err)
	defer one.Close()
	two, err := CreateUser(dir, "Tenant B", better, r)
	must(t, err)
	defer two.Close()
	for _, name := range []string{"", "   ", "\n\x00", "TENANT b", " tenant  B\n", "Original profile", "Portable · ABC", strings.Repeat("x", nameSize+1)} {
		if _, err := CreateUser(dir, name, "", r); err == nil {
			t.Fatal("accepted duplicate or missing name", name)
		}
	}
	if len(r.m) != 2 {
		t.Fatal("expected two independent keys")
	}
	a := filepath.Join(one.Directory(), "buttons.json")
	b := filepath.Join(two.Directory(), "buttons.json")
	must(t, one.Write(a, []byte("login-one")))
	must(t, two.Write(b, []byte("login-two")))
	raw, err := os.ReadFile(a)
	must(t, err)
	must(t, os.WriteFile(b, raw, 0600))
	if _, err := two.Read(b); err == nil {
		t.Fatal("read the other user's record")
	}
	if _, err := OpenInstance(one.Directory(), better, false, r); err == nil {
		t.Fatal("wrong tenant password")
	}
	raw, err = os.ReadFile(filepath.Join(one.Directory(), profileFile))
	must(t, err)
	if bytes.Contains(raw, []byte("Tenant A")) || bytes.Contains(raw, []byte(good)) {
		t.Fatal("readable profile name or password")
	}
	must(t, one.ChangePassphrase(good, "3-T9!uB+2ZmQ19pw"))
	users, err := Users(dir, r)
	must(t, err)
	if len(users) != 2 || users[0].Name != "Tenant A" || users[1].Name != "Tenant B" {
		t.Fatal("lost names", users)
	}
	other, err := Users(dir, ring())
	must(t, err)
	for _, u := range other {
		if u.Problem == "" || u.Name == "Tenant A" || u.Name == "Tenant B" {
			t.Fatal("exposed user without key")
		}
	}
}

// A name is only a label. Whatever can be shown and stored is fine.
func TestAnyProfileName(t *testing.T) {
	for in, want := range map[string]string{
		"s": "s", " sam ": "sam", "NOC 2nd shift (nights) – core, access & firewalls": "NOC 2nd shift (nights) – core, access & firewalls",
		"new\nname": "new name", "a\tb\x00\x1b[31m": "a b[31m", "👩\u200d💻": "👩\u200d💻", "\u200esam\u200f": "sam", "sam\xff": "sam",
		strings.Repeat("界", 50): strings.Repeat("界", 50),
	} {
		got, err := UserName(in, []User{{Name: "Someone"}})
		if err != nil || got != want {
			t.Errorf("%q became %q, not %q: %v", in, got, want, err)
		}
	}
	taken := []User{{Name: "Sam"}, {Name: "sam 2"}}
	for in, want := range map[string]string{"sam": "sam 3", "root": "root", "": "My profile", "original profile": "My profile", strings.Repeat("x", 500): "My profile"} {
		if got := FreeName(in, taken); got != want {
			t.Errorf("%q: proposed %q, not %q", in, got, want)
		}
	}
	long := strings.Repeat("x", nameSize)
	if got := FreeName(long, []User{{Name: long}, {Name: "My profile"}}); got != "My profile 2" {
		t.Error(got)
	}
	dir, r := t.TempDir(), ring()
	p, err := CreateUser(dir, long, "", r)
	must(t, err)
	p.Close()
	users, err := Users(dir, r)
	must(t, err)
	if len(users) != 1 || users[0].Name != long {
		t.Fatal("lost the longest name", users)
	}
}

func TestOriginalProfileResetPreservesNewUsers(t *testing.T) {
	root, r := t.TempDir(), ring()
	first, err := OpenInstance(root, good, true, r)
	must(t, err)
	first.Close()
	second, err := CreateUser(root, "Operations", "", r)
	must(t, err)
	second.Close()
	plan, err := PlanReset(root)
	must(t, err)
	must(t, plan.ResetWithKeyring(r))
	users, err := Users(root, r)
	must(t, err)
	if len(users) != 1 || users[0].Name != "Operations" || len(r.m) != 1 {
		t.Fatal("other user damaged")
	}
	second, err = OpenInstance(users[0].Dir, "", false, r)
	must(t, err)
	second.Close()
}

// Run against an actual platform credential service only in the opt-in job.
func TestSystemInstanceReset(t *testing.T) {
	if os.Getenv("GP_KEYRING") == "" {
		t.Skip("GP_KEYRING not set")
	}
	root := t.TempDir()
	p, err := CreateUser(root, "Reset test", "", nil)
	must(t, err)
	dir := p.Directory()
	p.Close()
	key, err := os.ReadFile(filepath.Join(dir, profileFile))
	must(t, err)
	ref, err := instanceRef(dir, key, osKeyring{})
	must(t, err)
	t.Cleanup(func() { _ = ref.remove() })
	p, err = OpenInstance(dir, "", false, nil)
	must(t, err)
	p.Close()
	plan, err := PlanReset(dir)
	must(t, err)
	must(t, plan.Reset())
	if _, err := ref.ring.Get(service, ref.label); err == nil {
		t.Fatal("instance secret remains in the credential service")
	}
	must(t, os.WriteFile(filepath.Join(dir, profileFile), key, 0600))
	if p, err := OpenInstance(dir, "", false, nil); err == nil {
		p.Close()
		t.Fatal("an old key file opened after reset")
	}
}

func TestRenameProfileInPlace(t *testing.T) {
	for _, mode := range []string{"local", "automatic", "portable"} {
		t.Run(mode, func(t *testing.T) {
			root, r := t.TempDir(), ring()
			create, pass, confirm := CreateUser, good, ""
			switch mode {
			case "automatic":
				pass = ""
			case "portable":
				create, confirm = CreatePortableUser, good
			}
			p, err := create(root, "Field team", pass, r)
			must(t, err)
			defer p.Close()
			dir, id := p.Directory(), p.PortableID()
			keyPath := filepath.Join(dir, profileFile)
			keyBefore, err := os.ReadFile(keyPath)
			must(t, err)
			held := maps.Clone(r.m)
			must(t, p.Write(filepath.Join(dir, "settings.json"), []byte("private settings")))
			v := Open(filepath.Join(dir, "vault.json"), r)
			v.Profile = p
			must(t, v.InitProfile())
			must(t, v.Set("enable", "saved password"))
			defer v.Lock()
			files := map[string][]byte{}
			for _, file := range []string{"settings.json", "vault.json"} {
				files[file], err = os.ReadFile(filepath.Join(dir, file))
				must(t, err)
			}
			if p.Portable() {
				for _, bad := range []string{"", "incorrect"} {
					if p.Rename(root, "New team", bad) == nil {
						t.Fatal("renamed without the portable passphrase")
					}
				}
				same, err := os.ReadFile(keyPath)
				must(t, err)
				if !bytes.Equal(same, keyBefore) || p.UserName() != "Field team" {
					t.Fatal("failed rename changed the profile")
				}
			}
			must(t, p.Rename(root, "  Cafe\u0301 crew  ", confirm))
			const want = "Café crew"
			keys := maps.Clone(r.m)
			delete(keys, rememberedAs(id)) // a name for the list, not a key
			if p.UserName() != want || p.Directory() != dir || p.PortableID() != id || p.Automatic() != (mode == "automatic") || !maps.Equal(keys, held) {
				t.Fatal("identity, mode, or local key changed")
			}
			after, err := os.ReadFile(keyPath)
			must(t, err)
			if !bytes.Equal(keyBefore[:instanceHeader], after[:instanceHeader]) || bytes.Contains(after, []byte(want)) {
				t.Fatal("changed key header or stored name in plaintext")
			}
			for file, before := range files {
				got, err := os.ReadFile(filepath.Join(dir, file))
				must(t, err)
				if !bytes.Equal(before, got) {
					t.Fatal("rewrote", file)
				}
			}
			users, err := Users(root, r)
			must(t, err)
			if len(users) != 1 || !users[0].Matches(p) || users[0].Name != want {
				t.Fatal("wrong picker label", users)
			}
			if pass != "" {
				p.LockScreen()
				if p.Rename(root, "Locked", confirm) == nil {
					t.Fatal("renamed while locked")
				}
				must(t, p.UnlockScreen(pass))
			}
			v.Lock()
			p.Close()
			if p.Rename(root, "Closed", confirm) == nil {
				t.Fatal("renamed while signed out")
			}
			if mode == "portable" {
				moved := filepath.Join(t.TempDir(), "moved")
				must(t, os.Rename(dir, moved))
				dir = moved
			}
			q, err := OpenInstance(dir, pass, false, r)
			must(t, err)
			defer q.Close()
			if q.UserName() != want || q.PortableID() != id {
				t.Fatal("rename did not persist")
			}
			saved := Open(filepath.Join(dir, "vault.json"), r)
			saved.Profile = q
			defer saved.Lock()
			if got, ok := saved.Get("enable"); !ok || got != "saved password" {
				t.Fatal("lost saved credential")
			}
		})
	}
}

func TestRenameProfileValidation(t *testing.T) {
	root, r := t.TempDir(), ring()
	one, err := OpenInstance(root, "", true, r)
	must(t, err)
	defer one.Close()
	stale, err := OpenInstance(root, "", false, r)
	must(t, err)
	defer stale.Close()
	other, err := CreateUser(root, "Guest", "", r)
	must(t, err)
	defer other.Close()
	must(t, one.Rename(root, "Operator", ""))
	must(t, one.Rename(root, "OPERATOR", ""))
	for _, bad := range []string{"", "   ", "OPERATOR", " guest ", "GueST", "Original profile", "Portable · 123", "\n\t", strings.Repeat("n", nameSize+1)} {
		if one.Rename(root, bad, "") == nil {
			t.Fatal("accepted", bad)
		}
	}
	if stale.Rename(root, "Overwritten", "") == nil {
		t.Fatal("stale session overwrote renamed profile")
	}
	if one.Rename(t.TempDir(), "Wrong root", "") == nil {
		t.Fatal("renamed outside the active root")
	}
	users, err := Users(root, r)
	must(t, err)
	if len(users) != 2 || !users[0].Matches(other) || !users[1].Matches(one) || one.UserName() != "OPERATOR" {
		t.Fatal(users)
	}
}

// The sign-in list has the security preset of a local profile without opening
// it. On the disk it can be read no more than the name.
func TestPresetInUserList(t *testing.T) {
	root, r := t.TempDir(), ring()
	preset := func(name string) string {
		t.Helper()
		users, err := Users(root, r)
		must(t, err)
		for _, u := range users {
			if u.Name == name {
				return u.Preset
			}
		}
		t.Fatal("no user ", name, users)
		return ""
	}
	long := strings.Repeat("x", nameSize)
	p, err := CreateUser(root, long, "", r)
	must(t, err)
	if got := preset(long); got != "" {
		t.Fatal("made up a preset: ", got)
	}
	must(t, p.ShowPreset("custom"))
	if preset(long) != "custom" {
		t.Fatal("not in the list")
	}
	must(t, p.Rename(root, "NOC", ""))
	must(t, p.ChangePassphrase("", good))
	if preset("NOC") != "custom" {
		t.Fatal("lost with another name or passphrase")
	}
	must(t, p.ShowPreset("stig"))
	if p.ShowPreset("far too long") == nil {
		t.Fatal("took what does not fit")
	}
	raw, err := os.ReadFile(filepath.Join(p.Directory(), profileFile))
	must(t, err)
	if bytes.Contains(raw, []byte("stig")) || bytes.Contains(raw, []byte("NOC")) {
		t.Fatal("readable on the disk")
	}
	p.Close()
	q, err := OpenInstance(p.Directory(), good, false, r)
	must(t, err)
	q.Close()
	if preset("NOC") != "stig" {
		t.Fatal("lost after a sign-in")
	}
}

// A computer where a portable profile was open lists it by name, another one by
// its ID.
func TestPortableNameInUserList(t *testing.T) {
	root, here := t.TempDir(), ring()
	lists := func(r Keyring, name, preset string) {
		t.Helper()
		users, err := Users(root, r)
		must(t, err)
		if len(users) != 1 || !users[0].Portable || users[0].Problem != "" || users[0].Name != name || users[0].Preset != preset {
			t.Fatalf("%+v, not %q with %q", users, name, preset)
		}
	}
	p, err := CreatePortableUser(root, "Stick", good, here)
	must(t, err)
	id := p.PortableID()
	lists(here, "Portable · "+id, "")
	must(t, p.ShowPreset("stig"))
	lists(here, "Stick", "stig")
	lists(noRing{}, "Portable · "+id, "")
	must(t, p.Rename(root, "Road kit", good))
	lists(here, "Road kit", "stig")
	must(t, p.ChangePassphrase(good, better))
	lists(here, "Road kit", "stig")
	if len(here.m) != 1 || p.PortableID() == id {
		t.Fatal("kept the entry of the previous ID", here.m)
	}
	raw, err := os.ReadFile(filepath.Join(p.Directory(), profileFile))
	must(t, err)
	if bytes.Contains(raw, []byte("Road kit")) || bytes.Contains(raw, []byte("stig")) {
		t.Fatal("readable in the folder")
	}
	if _, err := CreateUser(root, "road kit", good, here); err == nil {
		t.Fatal("two profiles with one name in the list")
	}
	users, err := Users(root, here)
	must(t, err)
	if !users[0].Matches(p) {
		t.Fatal("not the profile that was selected")
	}
	p.Close()

	// What is no name is not shown.
	for at := range here.m {
		for _, bad := range []string{"", "Road kit", `{"name":""}`, `{"name":"two\nlines"}`} {
			here.m[at] = bad
			lists(here, "Portable · "+p.PortableID(), "")
		}
	}
	plan, err := PlanReset(p.Directory())
	must(t, err)
	must(t, plan.ResetWithKeyring(here))
	if len(here.m) != 0 {
		t.Fatal("remembers an erased profile", here.m)
	}
}
