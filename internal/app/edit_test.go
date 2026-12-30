package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pkg/sftp"
)

// A remote server with deterministic faults. Only the staging handle can
// write. No code path here can reopen or truncate the original.
type editingDisk struct {
	localSet
	fail string
}
type editingStat struct{ os.FileInfo }

func (s editingStat) Sys() any { return &sftp.FileStat{UID: 42, GID: 12} }
func (s editingStat) Mode() os.FileMode {
	if runtime.GOOS == "windows" { // Unix permissions reported by the SFTP endpoint.
		if s.IsDir() {
			return os.ModeDir | 0700
		}
		return 0600
	}
	return s.FileInfo.Mode()
}
func (s editingDisk) lstat(p string) (os.FileInfo, error) {
	i, err := s.localSet.lstat(p)
	if err != nil {
		return nil, err
	}
	return editingStat{i}, nil
}
func (s editingDisk) mkdirEdit(p string) error            { return s.root.Mkdir(p, 0700) }
func (s editingDisk) chmod(p string, m os.FileMode) error { return s.root.Chmod(p, m) }
func (s editingDisk) removeDir(p string) error            { return s.root.Remove(p) }
func (s editingDisk) stage(p string, at int64) (io.WriteCloser, error) {
	if s.fail == "full" {
		return nil, errors.New("no space")
	}
	w, err := s.localSet.stage(p, at)
	if err != nil {
		return nil, err
	}
	return &editHandle{w.(*os.File), s.fail}, nil
}
func (s editingDisk) remove(p string) error {
	if s.fail == "cleanup" {
		return os.ErrPermission
	}
	return s.localSet.remove(p)
}
func (s editingDisk) rename(a, b string, replace bool) error {
	if s.fail == "rename" || s.fail == "cleanup" {
		return os.ErrPermission
	}
	return s.localSet.rename(a, b, replace)
}

type editHandle struct {
	*os.File
	fail string
}

func (h *editHandle) Stat() (os.FileInfo, error) {
	i, err := h.File.Stat()
	if err != nil {
		return nil, err
	}
	return editingStat{i}, nil
}
func (h *editHandle) WriteString(s string) (int, error) {
	switch h.fail {
	case "short":
		return 1, nil
	case "write":
		return 0, errors.New("disk full")
	case "corrupt":
		return h.File.WriteString(strings.Repeat("?", len(s)))
	}
	return h.File.WriteString(s)
}
func (h *editHandle) Sync() error {
	if h.fail == "flush" {
		return errors.New("flush failed")
	}
	return h.File.Sync()
}
func (h *editHandle) Close() error {
	err := h.File.Close()
	if h.fail == "close" {
		return errors.New("close failed")
	}
	return err
}
func TestStageEdit(t *testing.T) {
	for _, failure := range []string{"", "full", "write", "short", "flush", "close", "corrupt", "rename", "cleanup", "superseded", "disconnected"} {
		t.Run("save-"+failure, func(t *testing.T) {
			d := editingDisk{testRoot(t), failure}
			if err := d.root.WriteFile("conf", []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			st, err := checkEdit(d, "conf", "old")
			if err != nil {
				t.Fatal(err)
			}
			want := "old"
			if failure == "superseded" {
				want = "alt"
				if err := d.root.WriteFile("conf", []byte(want), 0600); err != nil {
					t.Fatal(err)
				}
			}
			current := func() error {
				if failure == "disconnected" {
					return errNotConnected
				}
				return nil
			}
			err = stageEdit(d, "conf", "old", "new", st, true, current)
			if (err == nil) != (failure == "") {
				t.Fatalf("result: %v", err)
			}
			if failure == "" {
				want = "new"
			}
			if got, e := d.root.ReadFile("conf"); e != nil || string(got) != want {
				t.Fatalf("original %q, %v", got, e)
			}
			files, e := d.list(".")
			if e != nil {
				t.Fatal(e)
			}
			if failure == "cleanup" {
				if len(files) != 2 || !strings.Contains(err.Error(), "cleanup failed") {
					t.Fatal(files, err)
				}
				for _, f := range files {
					if f.IsDir() {
						if !strings.Contains(err.Error(), f.Name()+"/edit") {
							t.Fatal("missing cleanup path", err)
						}
						got, e := d.root.ReadFile(f.Name() + "/edit")
						if string(got) != "new" || e != nil {
							t.Fatal("unexpected leftover", e)
						}
					}
				}
			} else if len(files) != 1 {
				t.Errorf("left staging files %v", files)
			}
		})
	}
}

func TestDirectEditRefusedInSTIG(t *testing.T) {
	a := &App{security: Security{Mode: StrictSecurity}}
	if err := a.confirmDirectEdit(t.Context(), "test", "conf", "No atomic rename."); err == nil || !strings.Contains(err.Error(), "STIG") {
		t.Fatal(err)
	}
}

func TestDirectSFTPEdit(t *testing.T) {
	a, w := open(t)
	id := connect(t, a, w, sshd(t))
	f, err := a.remote(id)
	if err != nil {
		t.Fatal(err)
	}
	r := f.(remoteSet)
	p := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(p, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := checkEdit(f, p, "original")
	if err != nil {
		t.Fatal(err)
	}
	current := func() error { return nil }
	if err := os.Chmod(p, 0644); err != nil {
		t.Fatal(err)
	}
	if err := r.writeInPlace(p, "original", "new", before, current); !errors.Is(err, errEditChanged) {
		t.Fatalf("ignored changed permissions: %v", err)
	}
	before, err = checkEdit(f, p, "original")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.writeInPlace(p, "outdated", "new", before, current); !errors.Is(err, errEditChanged) {
		t.Fatalf("did not verify open file contents: %v", err)
	}
	if err := r.writeInPlace(p, "original", "new", before, func() error { return errNotConnected }); !errors.Is(err, errNotConnected) {
		t.Fatalf("ignored disconnect: %v", err)
	}
	if _, err := checkEdit(f, p, "original"); err != nil {
		t.Fatal(err)
	}
	if err := r.writeInPlace(p, "original", "new", before, current); err != nil {
		t.Fatal(err)
	}
	if _, err := checkEdit(f, p, "new"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := r.writeInPlace(p, "original", "new", before, current); err == nil {
		t.Fatal("saved to a missing file")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("recreated a missing file", err)
	}
}
