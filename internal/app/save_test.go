package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// brittle is a server whose disk fills up.
type brittle struct {
	remoteFS
	disk   localSet
	room   int // writes that still work
	sealed bool
	public bool // it does not keep the mode of a file
}

type modeInfo struct {
	os.FileInfo
	mode os.FileMode
}

func (i modeInfo) Mode() os.FileMode { return i.mode }

type brittleFile struct {
	io.WriteCloser
	b *brittle
}

func (f brittleFile) Write(b []byte) (int, error) {
	if f.b.room--; f.b.room < 0 {
		return 0, errors.New("disk full")
	}
	return f.WriteCloser.Write(b)
}
func (b *brittle) create(p string, _ int64) (io.WriteCloser, error) {
	if b.sealed && p == "conf" {
		return nil, os.ErrPermission
	}
	f, err := b.disk.root.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	return brittleFile{f, b}, err
}
func (b *brittle) stage(p string, at int64) (io.WriteCloser, error) { return b.disk.stage(p, at) }
func (b *brittle) remove(p string) error                            { return b.disk.remove(p) }
func (b *brittle) base(p string) string                             { return b.disk.base(p) }
func (b *brittle) lstat(p string) (os.FileInfo, error) {
	st, err := b.disk.lstat(p)
	if b.public {
		return modeInfo{st, 0o644}, err
	}
	return modeInfo{st, 0o600}, err
}
func (b *brittle) chmod(p string, m os.FileMode) error { return b.disk.root.Chmod(p, m) }

func TestSaveKeepsWhatWasThere(t *testing.T) {
	for _, x := range []struct {
		room          int
		sealed        bool
		public        bool
		conf, problem string
		copies        int
	}{
		{room: 9, conf: "new"},
		{room: 0, conf: "old", problem: "nothing was changed"},
		{room: 1, conf: "", problem: "What was in it is in gp-", copies: 1},
		{room: 9, sealed: true, conf: "old", problem: "permission denied"},
		{room: 9, public: true, conf: "new"},
		{room: 0, public: true, conf: "", problem: "Keep this window open"},
	} {
		b := &brittle{disk: testRoot(t), room: x.room, sealed: x.sealed, public: x.public}
		b.disk.root.WriteFile("conf", []byte("old"), 0o600)
		err := replaceText(b, "conf", "old", "new")
		if got := errText(err); (got == "") != (x.problem == "") || !strings.Contains(got, x.problem) {
			t.Errorf("%+v: %v", x, err)
		}
		if got, _ := b.disk.root.ReadFile("conf"); string(got) != x.conf {
			t.Errorf("%+v: %q", x, got)
		}
		left, _ := filepath.Glob(filepath.Join(b.disk.root.Name(), "gp-*"))
		if len(left) != x.copies {
			t.Errorf("%+v: %v", x, left)
		}
		for _, p := range left {
			if got, _ := os.ReadFile(p); string(got) != "old" {
				t.Errorf("copy holds %q", got)
			}
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
