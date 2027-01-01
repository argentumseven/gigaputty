package vault

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

type fakeRing struct {
	mu sync.Mutex
	m  map[string]string
}

func ring() *fakeRing { return &fakeRing{m: map[string]string{}} }

func (f *fakeRing) Get(s, u string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.m[u]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}
func (f *fakeRing) Set(s, u, v string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[u] = v
	return nil
}
func (f *fakeRing) Delete(s, u string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.m, u)
	return nil
}

type noRing struct{}

func (noRing) Get(string, string) (string, error) { return "", errors.New("no store") }
func (noRing) Set(string, string, string) error   { return errors.New("no store") }
func (noRing) Delete(string, string) error        { return errors.New("no store") }

const good, better = "Purple otter climbs 47 fjords!", "Granite waffle, orbit 9 lemurs"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func onDisk(t *testing.T, path string) (f file, raw []byte) {
	t.Helper()
	raw, err := os.ReadFile(path)
	must(t, err)
	must(t, json.Unmarshal(raw, &f))
	return f, raw
}

func TestVault(t *testing.T) {
	t.Parallel()
	path, r := filepath.Join(t.TempDir(), "vault.json"), ring()
	v := Open(path, r)
	// Nothing is stored before the user has chosen, not even with a store at hand.
	if err := v.Set("a", "b"); !errors.Is(err, ErrSetup) || len(r.m) != 0 {
		t.Fatalf("stored without a choice: %v %v", err, r.m)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("there is a file already")
	}
	for _, p := range []string{"short", "Sh0rt!", "Password1234!", "password1234567!", "PASSWORD1234567!", "Password12345678", "Password!!!!!!!!", "only words in here"} {
		if err := v.Protect("", Protection{Passphrase: p}); err == nil {
			t.Errorf("%q was accepted", p)
		}
	}
	must(t, v.Protect("", Protection{Passphrase: good}))
	must(t, v.Set("session:1:password", "hunter2"))
	must(t, v.Set("session:2:password", ""))
	must(t, v.Set("a-long-one", strings.Repeat("ü", 5000))) // a hyphen is never in the encoded data by chance
	if len(r.m) != 0 {
		t.Error("something is in the store of the system")
	}
	f, raw := onDisk(t, path)
	for _, s := range []string{"session", "hunter2", "a-long-one", good, base64.StdEncoding.EncodeToString([]byte("hunter2"))} {
		if bytes.Contains(raw, []byte(s)) {
			t.Errorf("%q can be read", s)
		}
	}
	if f.Memory != 256<<10 || f.Time != 3 || len(f.Salt) != 32 {
		t.Errorf("%+v", f)
	}
	if st, _ := os.Stat(path); st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("others may read it: %v", st.Mode())
	}

	v = Open(path, r)
	if s := v.Status(); !s.Locked || s.Items != 0 || s.Error != "" {
		t.Errorf("%+v", s)
	}
	if err := v.Set("a", "b"); !errors.Is(err, ErrLocked) {
		t.Errorf("Set on a locked vault: %v", err)
	}
	if _, ok := v.Get("session:1:password"); ok || v.Has("session:1:password") {
		t.Error("a locked vault gives something out")
	}
	if err := v.Unlock(better); !errors.Is(err, ErrPassphrase) || !v.Status().Locked {
		t.Errorf("wrong passphrase: %v", err)
	}
	must(t, v.Unlock(good))
	if s := v.Status(); s.Locked || s.Items != 3 || s.Weak {
		t.Errorf("%+v", s)
	}
	for k, want := range map[string]string{"session:1:password": "hunter2", "session:2:password": "", "a-long-one": strings.Repeat("ü", 5000)} {
		if got, ok := v.Get(k); !ok || got != want {
			t.Errorf("%s: %q %v", k, got, ok)
		}
	}
	must(t, v.Delete("a-long-one"))
	if v.Has("a-long-one") || v.Delete("nothing") != nil {
		t.Error("delete")
	}

	// Without the passphrase in use nothing about the protection can change.
	for _, p := range []Protection{{}, {Passphrase: better}, {Passphrase: better, Bound: true}} {
		if err := v.Protect("not this one at all 88", p); !errors.Is(err, ErrPassphrase) {
			t.Errorf("changed with a wrong passphrase: %v", err)
		}
	}
	before, _ := onDisk(t, path)
	must(t, v.Protect(good, Protection{Passphrase: better}))
	after, _ := onDisk(t, path)
	if bytes.Equal(before.Salt, after.Salt) || bytes.Equal(before.Data, after.Data) {
		t.Error("nothing is new after the change")
	}
	v.Remember("x", "for now")
	if got, _ := v.Get("x"); got != "for now" || !v.Has("x") || bytes.Contains(v.memory["x"], []byte("for now")) {
		t.Error("remember")
	}
	key := v.key
	v.Lock()
	if v.Has("x") || !v.Status().Locked || key.page != nil {
		t.Error("lock kept something")
	}
	if err := v.Unlock(good); !errors.Is(err, ErrPassphrase) {
		t.Error("the old passphrase still works")
	}
	must(t, v.Unlock(better))
	must(t, v.Protect(better, Protection{}))
	if got, _ := Open(path, r).Get("session:1:password"); got != "hunter2" || len(r.m) != 1 {
		t.Errorf("with the store: %q %v", got, r.m)
	}
	must(t, v.Reset())
	if len(r.m) != 0 || v.Status().Mode != ModeNone {
		t.Error("reset left something")
	}
}

// A vault bound to the computer needs both.
func TestBound(t *testing.T) {
	t.Parallel()
	path, r := filepath.Join(t.TempDir(), "vault.json"), ring()
	v := Open(path, r)
	must(t, v.Protect("", Protection{Passphrase: good, Bound: true}))
	must(t, v.Set("a", "b"))
	if err := Open(path, ring()).Unlock(good); err == nil {
		t.Error("opened on another computer")
	}
	if err := Open(path, r).Unlock(better); !errors.Is(err, ErrPassphrase) {
		t.Errorf("opened without the passphrase: %v", err)
	}
	w := Open(path, r)
	if s := w.Status(); !s.Locked || !s.Bound {
		t.Errorf("%+v", s)
	}
	must(t, w.Unlock(good))
	if got, _ := w.Get("a"); got != "b" {
		t.Errorf("%q", got)
	}
	// Claiming that it is not bound does not help.
	f, _ := onDisk(t, path)
	f.Bound, f.ID = false, ""
	b, _ := json.Marshal(f)
	os.WriteFile(path, b, 0o600)
	if err := Open(path, r).Unlock(good); err == nil {
		t.Error("the file could be changed to need less")
	}
}

// Without a store that works nothing is lost, and nothing is stored in the open.
func TestNoStore(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "vault.json")
	v := Open(path, noRing{})
	if v.CheckStore() == nil || Open(path, ring()).CheckStore() != nil {
		t.Error("CheckStore")
	}
	if err := v.Protect("", Protection{}); err == nil {
		t.Error("used a store that does not work")
	}
	must(t, v.Protect("", Protection{Passphrase: good}))
	must(t, v.Set("a", "b"))
	for _, p := range []Protection{{}, {Passphrase: better, Bound: true}} {
		if err := v.Protect(good, p); !errors.Is(err, errNoStore) {
			t.Errorf("%+v: %v", p, err)
		}
	}
	if got, _ := v.Get("a"); got != "b" {
		t.Error("a failed change lost something")
	}
	v.Lock()
	must(t, v.Unlock(good))
}

func TestMovePassphraseVault(t *testing.T) {
	parent := t.TempDir()
	first, next := filepath.Join(parent, "gigaputty-data"), filepath.Join(parent, "moved [1]")
	must(t, os.Mkdir(first, 0o700))
	v := Open(filepath.Join(first, "vault.json"), ring())
	must(t, v.Protect("", Protection{Passphrase: good}))
	must(t, v.Set("session:1:password", "test value"))
	v.Lock()
	must(t, os.Rename(first, next))

	// The destination has no shared credential store with the first one.
	v = Open(filepath.Join(next, "vault.json"), noRing{})
	must(t, v.Unlock(good))
	defer v.Lock()
	if got, ok := v.Get("session:1:password"); !ok || got != "test value" {
		t.Fatal("the moved profile could not read its saved password")
	}
}

// Every change of the file is noticed. Nothing is given out, nothing crashes.
func TestTampering(t *testing.T) {
	t.Parallel()
	dir, r := t.TempDir(), ring()
	path := filepath.Join(dir, "vault.json")
	v := Open(path, r)
	must(t, v.Protect("", Protection{}))
	must(t, v.Set("a", "secret a"))
	must(t, v.Set("b", "secret b"))
	f, raw := onDisk(t, path)
	try := func(what string, change func(f *file)) {
		t.Helper()
		g := f
		g.Salt, g.Wrapped, g.Data = bytes.Clone(f.Salt), bytes.Clone(f.Wrapped), bytes.Clone(f.Data)
		change(&g)
		b, _ := json.Marshal(g)
		os.WriteFile(path, b, 0o600)
		for _, x := range []*Vault{Open(path, r), v} { // a new one, and one that has the key
			if s, ok := x.Get("a"); ok {
				t.Errorf("%s: gave out %q", what, s)
			}
			if st := x.Status(); st.Mode != ModeNone && st.Error == "" && !st.Locked {
				t.Errorf("%s: %+v", what, st)
			}
			if err := x.Set("c", "new"); err == nil {
				t.Errorf("%s: written to", what)
			}
		}
	}
	for i := 0; i < len(f.Data); i += 97 {
		try(fmt.Sprint("list, byte ", i), func(g *file) { g.Data[i] ^= 1 })
	}
	for i := range f.Wrapped {
		try(fmt.Sprint("key, byte ", i), func(g *file) { g.Wrapped[i] ^= 0x80 })
	}
	try("short list", func(g *file) { g.Data = g.Data[:len(g.Data)-1] })
	try("tiny list", func(g *file) { g.Data = g.Data[:10] })
	try("no list", func(g *file) { g.Data = nil })
	try("another mode", func(g *file) { g.Mode = "open" })
	try("no mode", func(g *file) { g.Mode = "" })
	try("newer", func(g *file) { g.Version = 3 })
	try("the first format", func(g *file) { g.Version = 1 })
	try("bound", func(g *file) { g.Bound = true })
	try("salt", func(g *file) { g.Salt = make([]byte, 32) })
	try("key for the list", func(g *file) { g.Data, g.Wrapped = g.Wrapped, g.Data })
	os.WriteFile(path, []byte("{"), 0o600)
	if s := v.Status(); s.Error == "" {
		t.Errorf("%+v", s)
	}

	// An entry cannot take the place of another one.
	os.WriteFile(path, raw, 0o600)
	v = Open(path, r)
	must(t, v.change(func(m map[string][]byte) error { m["a"] = m["b"]; return nil }))
	if s, ok := v.Get("a"); ok {
		t.Errorf("b was given out as a: %q", s)
	}
	if s, _ := v.Get("b"); s != "secret b" {
		t.Errorf("%q", s)
	}

	// Cheaper parameters are refused before a passphrase meets them.
	p := Open(filepath.Join(dir, "p.json"), r)
	must(t, p.Protect("", Protection{Passphrase: good}))
	for _, change := range []func(g *file){func(g *file) { g.Memory = 8 }, func(g *file) { g.Time = 1 }, func(g *file) { g.Memory = 1 << 31 }, func(g *file) { g.Threads = 0 }, func(g *file) { g.Salt = g.Salt[:4] }} {
		g, _ := onDisk(t, p.path)
		change(&g)
		b, _ := json.Marshal(g)
		weak := filepath.Join(dir, "weak.json")
		os.WriteFile(weak, b, 0o600)
		if err := Open(weak, r).Unlock(good); !errors.Is(err, errDamaged) {
			t.Errorf("%d KiB, %d passes: %v", g.Memory, g.Time, err)
		}
	}
	// A list that was changed is not mistaken for a wrong passphrase.
	g, _ := onDisk(t, p.path)
	g.Data[50] ^= 1
	b, _ := json.Marshal(g)
	os.WriteFile(p.path, b, 0o600)
	if err := Open(p.path, r).Unlock(good); !errors.Is(err, errDamaged) {
		t.Error(err)
	}
}

func TestSizesAndNonces(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "vault.json")
	v := Open(path, ring())
	must(t, v.Protect("", Protection{}))
	sizes, nonces := map[int]bool{}, map[string]bool{}
	for i := range 60 {
		must(t, v.Set("a", strings.Repeat("x", i)))
		f, _ := onDisk(t, path)
		sizes[len(f.Data)] = true
		nonces[string(f.Data[:24])] = true
	}
	if len(sizes) != 1 {
		t.Errorf("the size tells the length of a password: %v", sizes)
	}
	if len(nonces) != 60 {
		t.Errorf("%d nonces for 60 writes", len(nonces))
	}
	for _, n := range []int{0, 1, 62, 63, 64, 65, 128, 1000} {
		for _, s := range []string{strings.Repeat("\x00", n), strings.Repeat("\x80", n), strings.Repeat("\x80\x00", n)} {
			k := random()
			b, err := sealEntry(k, "n", s)
			must(t, err)
			if got, err := openEntry(k, "n", b); got != s || err != nil {
				t.Errorf("%d: %q %v", n, got, err)
			}
		}
	}
}

// oldVault writes a file the way the first version did.
func oldVault(t *testing.T, path string, r Keyring, pass string, items map[string]string) {
	t.Helper()
	box := func(key, plain []byte, aad string) []byte {
		c, _ := chacha20poly1305.NewX(key)
		nonce := random()[:24]
		return c.Seal(slices.Clone(nonce), nonce, plain, []byte(aad))
	}
	key := random()
	f := map[string]any{"version": 1, "id": "old", "mode": ModeKeyring}
	if pass == "" {
		must(t, r.Set(service, "vault-old", base64.StdEncoding.EncodeToString(key)))
	} else {
		salt := random()[:16]
		f = map[string]any{"version": 1, "id": "", "mode": ModePassphrase, "time": 3, "memory": 64 << 10, "threads": 4, "salt": salt, "wrapped": box(argon2.IDKey([]byte(pass), salt, 3, 64<<10, 4, 32), key, "key")}
	}
	if items != nil {
		b, _ := json.Marshal(items)
		f["data"] = box(key, b, "items")
	}
	b, _ := json.Marshal(f)
	must(t, os.WriteFile(path, b, 0o600))
}

func TestFirstFormat(t *testing.T) {
	t.Parallel()
	for _, pass := range []string{"", good, "open sesame"} {
		for _, items := range []map[string]string{{"a": "b", "c": "d"}, nil} {
			path, r := filepath.Join(t.TempDir(), "vault.json"), ring()
			oldVault(t, path, r, pass, items)
			v := Open(path, r)
			if pass != "" {
				if s := v.Status(); !s.Locked || s.Mode != ModePassphrase || s.Error != "" {
					t.Fatalf("%+v", s)
				}
				if err := v.Unlock(better); !errors.Is(err, ErrPassphrase) {
					t.Error(err)
				}
				must(t, v.Unlock(pass))
			}
			must(t, v.Set("new", "one"))
			for k, want := range items {
				if got, _ := v.Get(k); got != want {
					t.Errorf("%s: %q", k, got)
				}
			}
			if s := v.Status(); s.Items != len(items)+1 || s.Weak != (pass == "open sesame") {
				t.Errorf("%q: %+v", pass, s)
			}
			f, _ := onDisk(t, path)
			if _, left := r.m["vault-old"]; f.Version != 2 || left || pass != "" && f.Memory != costMemory {
				t.Errorf("not brought up to date: %+v %v", f, r.m)
			}
			v = Open(path, r)
			if pass != "" {
				must(t, v.Unlock(pass))
			}
			if got, _ := v.Get("new"); got != "one" {
				t.Errorf("%q", got)
			}
		}
	}
	// Going from an old file straight to a passphrase.
	path, r := filepath.Join(t.TempDir(), "vault.json"), ring()
	oldVault(t, path, r, "", map[string]string{"a": "b"})
	v := Open(path, r)
	must(t, v.Protect("", Protection{Passphrase: good}))
	if got, _ := v.Get("a"); got != "b" || len(r.m) != 0 {
		t.Errorf("%q %v", got, r.m)
	}
}

// Two windows use the same file.
func TestTwoWindows(t *testing.T) {
	t.Parallel()
	path, r := filepath.Join(t.TempDir(), "vault.json"), ring()
	a, b := Open(path, r), Open(path, r)
	must(t, a.Protect("", Protection{}))
	var wg sync.WaitGroup
	for i := range 20 {
		for n, v := range []*Vault{a, b} {
			wg.Go(func() {
				if err := v.Set(fmt.Sprint(n, "-", i), "x"); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if s := b.Status(); s.Items != 40 {
		t.Errorf("%+v", s)
	}
	must(t, a.Protect("", Protection{Passphrase: good}))
	if _, ok := b.Get("0-1"); ok || !b.Status().Locked {
		t.Error("the other window went on with the old key")
	}
	must(t, b.Unlock(good))
	if s, _ := b.Get("0-1"); s != "x" {
		t.Error(s)
	}
}

func TestAccents(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "vault.json")
	must(t, Open(path, noRing{}).Protect("", Protection{Passphrase: "Bl\u00fcten kr\u00e4hen 47 Fjorde!"}))
	must(t, Open(path, noRing{}).Unlock("Blu\u0308ten kra\u0308hen 47 Fjorde!"))
}

func TestRateAndSuggest(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		p := Suggest()
		if r := Rate(p); len(p) != 23 || seen[p] || !r.OK || r.Share != 1 || r.Hint != "" || !StrongEnough(p) {
			t.Fatalf("%q %+v", p, r)
		}
		seen[p] = true
	}
	for p, ok := range map[string]bool{"": false, good: true, "correct horse battery staple": false, "Sommer2026!Sommer": true, "gigaputty vault": false, "12345678901234567890": false, strings.Repeat("ab", 5000): false, strings.Repeat("aB1!", 5000): true} {
		if r := Rate(p); r.OK != ok || r.Text == "" || r.Share < 0 || r.Share > 1 || ok != (r.Share == 1) {
			t.Errorf("%.40q: %+v", p, r)
		}
	}
}

func TestPassphraseGuidance(t *testing.T) {
	for _, test := range []struct {
		pass          string
		ok            bool
		message, hint string
	}{
		{"", false, "at least 15", ""},
		{"vmZ!93d?qT*5rB", false, "needs 1 more character.", ""},
		{"Ab1!567890123界", false, "needs 1 more character.", ""},
		{"short", false, "needs 10 more characters, an uppercase letter, a number and a symbol.", ""},
		{"river shark pelican island", false, "needs an uppercase letter, a number and a symbol.", ""},
		{"RIVER SHARK 77!", false, "needs a lowercase letter.", ""},
		{"River shark pelican 7", false, "needs a symbol.", ""}, // a space is none
		{"vmZ!93d?qT*5rBx", true, "requirements met", ""},
		{"tMw!49d?rB*8xQ2z", true, "requirements met", ""},
		{"River shark pelican island 7!", true, "requirements met", ""},
		// Words, names, dates and patterns are no reason to refuse one.
		{"Password123456!", true, "requirements met", "a common password"},
		{"Jennifer-2026-!", true, "requirements met", "Allowed"},
		{"Cisco-Switch-01", true, "requirements met", "Allowed"},
		{strings.Repeat("Ab1!", 60), true, "requirements met", "repeated text"},
		{strings.Repeat("a", 128) + "River shark pelican island 7!", true, "requirements met", ""},
		// The 100th byte is in the middle of a Unicode character.
		{"River shark pelican island 7!" + strings.Repeat("界", 40), true, "requirements met", ""},
		{"Bad\xff bytes 12!", false, "Invalid text", ""},
	} {
		r := Rate(test.pass)
		if r.OK != test.ok || !strings.Contains(r.Text, test.message) || r.OK != (r.Share == 1) || (r.Hint != "") != (test.hint != "") || !strings.Contains(r.Hint, test.hint) {
			t.Errorf("expected %q and %q, got %+v", test.message, test.hint, r)
		}
		if test.pass != "" && strings.Contains(r.Text+r.Hint, test.pass) {
			t.Error("rating disclosed the passphrase")
		}
	}
	// STIG hardening asks for nothing that a new passphrase does not have.
	for pass, ok := range map[string]bool{"Password123!": false, "Password12345!": false, "Password123456!": true, "password123456!": false, "Password abcdef!": false, "Password1234567": false} {
		if StrongEnough(pass) != ok || Rate(pass).OK != ok {
			t.Errorf("%q: %+v", pass, Rate(pass))
		}
	}
}

// The real store of the system, where one is at hand.
func TestSystemStore(t *testing.T) {
	if os.Getenv("GP_KEYRING") == "" {
		t.Skip("GP_KEYRING not set")
	}
	path := filepath.Join(t.TempDir(), "vault.json")
	v := Open(path, nil)
	if v.CheckStore() != nil {
		t.Fatal("it cannot be used")
	}
	must(t, v.Protect("", Protection{}))
	must(t, v.Set("a", "b"))
	if got, _ := Open(path, nil).Get("a"); got != "b" {
		t.Errorf("%q", got)
	}
	must(t, v.Protect("", Protection{Passphrase: good, Bound: true}))
	w := Open(path, nil)
	must(t, w.Unlock(good))
	if got, _ := w.Get("a"); got != "b" {
		t.Errorf("%q", got)
	}
	f, _ := onDisk(t, path)
	must(t, w.Reset())
	if _, err := (osKeyring{}).Get(service, "vault-"+f.ID); err == nil {
		t.Error("something is left in the store")
	}
}

func BenchmarkUnlock(b *testing.B) {
	path := filepath.Join(b.TempDir(), "vault.json")
	v := Open(path, noRing{})
	if err := v.Protect("", Protection{Passphrase: good}); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if err := v.Unlock(good); err != nil {
			b.Fatal(err)
		}
	}
}

func addr(b []byte) int64 { return int64(uintptr(unsafe.Pointer(unsafe.SliceData(b)))) }

type lockedRing struct{ *fakeRing }

func (lockedRing) Delete(string, string) error { return os.ErrPermission }

func TestSystemKeyCleanupError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	v := Open(path, lockedRing{ring()})
	must(t, v.Protect("", Protection{}))
	if err := v.Reset(); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("discarded keyring error: %v", err)
	}
	must(t, os.WriteFile(path, []byte("broken"), 0600))
	if err := v.Reset(); err == nil {
		t.Fatal("overwrote damaged vault")
	}
	if b, _ := os.ReadFile(path); string(b) != "broken" {
		t.Fatal(string(b))
	}
}

// Another window reads the vault while an address and its secret change. It must
// never find the new secret before the new address is written.
func TestEditHidesSecretsUntilSaved(t *testing.T) {
	path, r := filepath.Join(t.TempDir(), "vault.json"), ring()
	v := Open(path, r)
	if err := v.Protect("", Protection{Passphrase: good}); err != nil {
		t.Fatal(err)
	}
	if err := v.Set("session:1:password", "old"); err != nil {
		t.Fatal(err)
	}
	other := Open(path, r)
	if err := other.Unlock(good); err != nil {
		t.Fatal(err)
	}
	next := "new"
	edit := func(result error) error {
		return v.Edit(map[string]*string{"session:1:password": &next}, nil, false, func() error {
			if s, ok := other.Get("session:1:password"); ok {
				t.Errorf("another window reads %q before the address is saved", s)
			}
			return result
		})
	}
	failed := errors.New("disk full")
	if err := edit(failed); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if s, _ := other.Get("session:1:password"); s != "old" {
		t.Fatalf("%q after a failed change", s)
	}
	if err := edit(nil); err != nil {
		t.Fatal(err)
	}
	if s, _ := other.Get("session:1:password"); s != next {
		t.Fatalf("%q after the change", s)
	}
}
