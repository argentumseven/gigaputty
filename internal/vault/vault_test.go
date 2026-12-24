package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type fakeRing map[string]string

func (f fakeRing) Get(s, u string) (string, error) {
	if v, ok := f[s+u]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}
func (f fakeRing) Set(s, u, v string) error { f[s+u] = v; return nil }
func (f fakeRing) Delete(s, u string) error { delete(f, s+u); return nil }

type noRing struct{ fakeRing }

func (noRing) Set(s, u, v string) error { return errors.New("no keyring") }

func TestVault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	ring := fakeRing{}
	v := Open(path, ring)
	if err := v.Set("session:1:password", "hunter2"); err != nil {
		t.Fatal(err)
	}
	if got, _ := Open(path, ring).Get("session:1:password"); got != "hunter2" {
		t.Fatalf("got %q", got)
	}
	data, _ := os.ReadFile(path)
	if bytes.Contains(data, []byte("session:1")) || bytes.Contains(data, []byte("hunter2")) {
		t.Fatal("plain text on disk")
	}
	if err := v.SetPassphrase("short"); err == nil {
		t.Error("accepted a short passphrase")
	}
	if err := v.SetPassphrase("correct horse"); err != nil {
		t.Fatal(err)
	}
	if len(ring) != 0 {
		t.Error("old key left in the keyring")
	}
	v2 := Open(path, ring)
	if s := v2.Status(); !s.Locked || s.Mode != ModePassphrase {
		t.Errorf("%+v", s)
	}
	if err := v2.Set("a", "b"); !errors.Is(err, ErrLocked) {
		t.Errorf("Set on a locked vault: %v", err)
	}
	if err := v2.Unlock("wrong"); !errors.Is(err, ErrPassphrase) {
		t.Errorf("wrong passphrase: %v", err)
	}
	if err := v2.Unlock("correct horse"); err != nil {
		t.Fatal(err)
	}
	if got, _ := v2.Get("session:1:password"); got != "hunter2" {
		t.Errorf("got %q", got)
	}
	if err := v2.Delete("session:1:password"); err != nil || v2.Has("session:1:password") {
		t.Errorf("delete: %v", err)
	}
	v2.Remember("x", "y")
	v2.Lock()
	if v2.Has("x") || !v2.Status().Locked {
		t.Error("lock kept secrets")
	}
	v2.Unlock("correct horse")
	if err := v2.UseKeyring(); err != nil || len(ring) != 1 {
		t.Errorf("keyring: %v", err)
	}

	p := Open(filepath.Join(t.TempDir(), "v.json"), noRing{})
	if err := p.Set("a", "b"); !errors.Is(err, ErrSetup) {
		t.Errorf("without a keyring: %v", err)
	}
	if err := p.SetPassphrase("passphrase"); err != nil {
		t.Fatal(err)
	}
	if err := p.Set("a", "b"); err != nil {
		t.Fatal(err)
	}
	if err := p.UseKeyring(); err == nil {
		t.Error("switched to a broken keyring")
	}
	if got, _ := p.Get("a"); got != "b" {
		t.Error("failed switch lost data")
	}
}
