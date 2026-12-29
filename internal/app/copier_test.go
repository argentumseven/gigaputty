package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testRoot(t *testing.T) localSet {
	t.Helper()
	r, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return localSet{r}
}

func trialCopy(from, to fileSet) *copier {
	return &copier{ctx: context.Background(), from: from, to: to, policy: keepBoth, progress: func(string, int64, int64) {}}
}

type unsafeListing struct{ localSet }

// The fixture stores data locally but presents remote names. On Windows
// filepath.Base would strip a backslash before the copier could reject it.
func (unsafeListing) base(p string) string { return remoteSet{}.base(p) }

type renamedInfo struct {
	os.FileInfo
	n string
}

func (i renamedInfo) Name() string { return i.n }
func (s unsafeListing) list(p string) ([]os.FileInfo, error) {
	i, err := s.lstat("file")
	return []os.FileInfo{renamedInfo{i, "..\\outside"}}, err
}

func TestTransferBoundary(t *testing.T) {
	from, to := testRoot(t), testRoot(t)
	for _, n := range []string{"", ".", "..", "/", "../file", "..\\outside", "C:\\boot", "folder/evil", "bad\x00", "name:stream", ".. ", "x\ncommand"} {
		if checkTransferName(n) == nil {
			t.Errorf("accepted name %q", n)
		}
	}
	if err := from.root.WriteFile("file", []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := from.root.Mkdir("folder", 0700); err != nil {
		t.Fatal(err)
	}
	c := trialCopy(unsafeListing{from}, to)
	if err := c.selected("/..\\outside", "."); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatal(err)
	}
	if err := c.selected("folder", "."); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(from.root.Name(), "folder", "link")); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("no"), 0600); err != nil {
		t.Fatal(err)
	}
	c = trialCopy(from, to)
	if err := c.selected("folder", "."); err != nil || c.skipped != 1 {
		t.Fatal(err, c.skipped)
	}
	if _, err := to.lstat("folder/link"); !os.IsNotExist(err) {
		t.Fatal("followed upload link", err)
	}
	if err := os.Symlink(outside, filepath.Join(to.root.Name(), "escape")); err != nil {
		t.Fatal(err)
	}
	if err := c.selected("file", "escape"); err == nil {
		t.Fatal("escaped root")
	}
	if _, err := os.Stat(filepath.Join(outside, "file")); !os.IsNotExist(err) {
		t.Fatal("outside write", err)
	}
}

type stagingFixture struct {
	localSet
	offset        int64
	corrupt, deny bool
}

func (f *stagingFixture) stage(p string, at int64) (io.WriteCloser, error) {
	f.offset = at
	if at == 0 {
		return f.localSet.stage(p, 0)
	}
	return f.root.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0600)
}
func (f *stagingFixture) rename(a, b string, replace bool) error {
	if f.deny {
		return os.ErrPermission
	}
	return f.localSet.rename(a, b, replace)
}
func (f *stagingFixture) open(p string, at int64) (io.ReadCloser, error) {
	if f.corrupt {
		return io.NopCloser(strings.NewReader("bad-data")), nil
	}
	return f.localSet.open(p, at)
}
func TestPartialIntegrity(t *testing.T) {
	for _, prefix := range []string{"abcd", "xxxx"} {
		from, to := testRoot(t), &stagingFixture{localSet: testRoot(t)}
		c := trialCopy(from, to)
		const file = "firmware"
		if err := from.root.WriteFile(file, []byte("abcdefgh"), 0600); err != nil {
			t.Fatal(err)
		}
		i, _ := from.lstat(file)
		c.identity = "peer A"
		a := c.partial(file, file, i)
		c.identity = "peer B"
		b := c.partial(file, file, i)
		if a == b || b == c.partial("elsewhere", file, i) {
			t.Fatal("shared partial")
		}
		if err := to.root.WriteFile(b, []byte(prefix), 0600); err != nil {
			t.Fatal(err)
		}
		if err := c.selected(file, "."); err != nil {
			t.Fatal(err)
		}
		if (to.offset == 4) != (prefix == "abcd") {
			t.Fatal("wrong resume offset", to.offset)
		}
		check := func() {
			data, err := to.root.ReadFile(file)
			if err != nil || string(data) != "abcdefgh" {
				t.Fatalf("bad destination %q, %v", data, err)
			}
		}
		check()
		c.policy = overwrite
		to.deny = true
		if err := c.selected(file, "."); !errors.Is(err, os.ErrPermission) {
			t.Fatal(err)
		}
		check()
		to.deny, to.corrupt = false, true
		if err := c.selected(file, "."); err == nil {
			t.Fatal("reported success despite corruption")
		}
		check()
	}
}

type occupiedSet struct{ localSet }

func (s occupiedSet) lstat(string) (os.FileInfo, error) { return s.localSet.lstat("taken") }
func TestKeepBothExhaustion(t *testing.T) {
	root := testRoot(t)
	if err := root.root.WriteFile("taken", []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	c := trialCopy(root, occupiedSet{root})
	if err := c.selected("taken", "."); err == nil || !strings.Contains(err.Error(), "no unused") {
		t.Fatal(err)
	}
	if err := root.root.WriteFile("new", []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.rename("new", "taken", false); err == nil {
		t.Fatal("overwrote existing name")
	}
	got, _ := root.root.ReadFile("taken")
	if string(got) != "original" {
		t.Fatal(string(got))
	}
}

type changedSource struct {
	localSet
	data string
}

func (s changedSource) open(string, int64) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(s.data)), nil
}

func TestIncompleteDownload(t *testing.T) {
	from, to := testRoot(t), testRoot(t)
	if err := from.root.WriteFile("image", []byte("123456"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"image", "image.gppart"} {
		if err := to.root.WriteFile(p, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"123", "1234567"} {
		c := trialCopy(changedSource{from, bad}, to)
		c.policy = overwrite
		if err := c.selected("image", "."); err == nil {
			t.Fatal("unexpected transfer length was accepted")
		}
		for _, p := range []string{"image", "image.gppart"} {
			got, err := to.root.ReadFile(p)
			if err != nil || string(got) != "original" {
				t.Fatal("damaged original", p, string(got), err)
			}
		}
		if entries, err := to.list("."); err != nil || len(entries) != 2 {
			t.Fatal("leaked a staging file", entries, err)
		}
	}
}
