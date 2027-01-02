package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
)

// hereAsPod takes this computer for a container.
func hereAsPod(t *testing.T, shell string) *podSet {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell")
	}
	if _, err := exec.LookPath(shell); err != nil {
		t.Skip("no " + shell)
	}
	ctx, stop := context.WithCancel(t.Context())
	s := &podSet{ctx: ctx, feed: func(ctx context.Context, in io.Reader, out io.Writer, script string) error {
		script = strings.Replace(script, "exec sh", "echo Welcome; exec "+shell, 1)
		c := exec.CommandContext(ctx, shell, "-c", script)
		var errs bytes.Buffer
		c.Stdin, c.Stdout, c.Stderr = in, out, &errs
		err := c.Run()
		if e, ok := errors.AsType[*exec.ExitError](err); ok {
			return &automation.ExitError{Program: "kubectl", Code: e.ExitCode(), Text: strings.TrimSpace(errs.String())}
		}
		return err
	}}
	t.Cleanup(func() { s.close(); stop() })
	return s
}

func TestPodFiles(t *testing.T) {
	for _, shell := range []string{"sh", "bash", "busybox"} {
		t.Run(shell, func(t *testing.T) {
			if shell == "busybox" { // as in most small images, with nothing else there
				box, err := exec.LookPath("busybox")
				if err != nil {
					t.Skip("busybox is not installed")
				}
				bin := t.TempDir()
				out, _ := exec.Command(box, "--list").Output()
				for _, n := range strings.Fields(string(out)) {
					os.Symlink(box, filepath.Join(bin, n))
				}
				t.Setenv("PATH", bin)
				shell = "sh"
			}
			s := hereAsPod(t, shell)
			dir := t.TempDir()
			p := func(n string) string { return filepath.Join(dir, n) }
			os.WriteFile(p("-rf"), []byte("a"), 0o640)
			os.WriteFile(p("it's $(touch pwned) `x` \"q\" *"), []byte("bb"), 0o600)
			os.WriteFile(p(".hidden"), nil, 0o600)
			os.WriteFile(p("broken\n81a4 5 5 ./fake"), nil, 0o600)
			os.Mkdir(p("folder"), 0o755)
			os.Symlink("folder", p("to folder"))
			os.Symlink("nowhere", p("to nothing"))
			list, err := s.list(dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, i := range list {
				names = append(names, i.Name()+" "+i.Mode().String())
				if i.Name() == "to folder" && !i.(podInfo).target().IsDir() || i.Name() == "to nothing" && i.(podInfo).target() != nil {
					t.Errorf("%+v", i)
				}
			}
			slices.Sort(names)
			if got, want := strings.Join(names, "|"), "-rf -rw-r-----|.hidden -rw-------|folder drwxr-xr-x|it's $(touch pwned) `x` \"q\" * -rw-------|to folder Lrwxrwxrwx|to nothing Lrwxrwxrwx"; got != want {
				t.Errorf("%s\nnot %s", got, want)
			}
			os.Symlink("../"+filepath.Base(dir)+"/-rf", p("to file"))
			for from, to := range map[string]string{"to file": "-rf", "to folder": "to folder", "to nothing": "to nothing", "-rf": "-rf", "none": "none"} {
				if got := followed(s, p(from)); filepath.Base(got) != to {
					t.Errorf("%s leads to %s", from, got)
				}
			}
			if _, err := s.lstat(p("none")); !errors.Is(err, os.ErrNotExist) {
				t.Error(err)
			}
			if _, err := s.list(p("none")); !errors.Is(err, os.ErrNotExist) {
				t.Error(err)
			}

			// What a file holds can be anything, such as commands or other marks.
			b := make([]byte, 300<<10)
			rand.Read(b)
			b = append(b, "\x1e\x1eABC 0\x1e\n) ; touch "+p("pwned")+"\n\x1e"...)
			w, err := s.stage(p("new"), 0)
			if err != nil {
				t.Fatal(err)
			}
			w.Write(b[:1000])
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if i, _ := os.Stat(p("new")); i.Mode().Perm() != 0o600 {
				t.Error("others can read it before it is finished", i.Mode())
			}
			w, _ = s.stage(p("new"), 1000)
			w.Write(b[1000:])
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			for _, at := range []int64{0, 1, 70000} {
				r, err := s.open(p("new"), at)
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(r)
				if r.Close(); err != nil || !bytes.Equal(got, b[at:]) {
					t.Errorf("from %d: %d bytes of %d, %v", at, len(got), len(b), err)
				}
			}
			r, _ := s.open(p("new"), 0)
			r.Read(make([]byte, 10))
			r.Close() // in the middle of it
			if i, err := s.lstat(p("new")); err != nil || i.Size() != int64(len(b)) {
				t.Error(i, err)
			}
			if _, err := s.stage(p("new"), 0); err == nil {
				w, _ := s.stage(p("new"), 0)
				if w.Close() == nil {
					t.Error("it took the place of a file that was there")
				}
			}

			at := time.Unix(1700000000, 0)
			os.Chtimes(p("-rf"), at, at)
			from, _ := os.Stat(p("-rf"))
			s.finish(p("new"), from)
			if i, _ := os.Stat(p("new")); !i.ModTime().Equal(at) || i.Mode().Perm() != 0o640 {
				t.Error(i.Mode(), i.ModTime())
			}
			if err := s.rename(p("new"), p(".hidden"), false); !errors.Is(err, os.ErrExist) {
				t.Error(err)
			}
			if err := s.rename(p("new"), p("folder"), true); err == nil {
				t.Error("it took the place of a folder")
			}
			if err := s.rename(p("new"), p(".hidden"), true); err != nil {
				t.Error(err)
			}
			if i, _ := os.Stat(p(".hidden")); i.Size() != int64(len(b)) || i.Mode().Perm() != 0o600 {
				t.Error("the rights of the file before are lost", i)
			}
			if err := errors.Join(s.mkdir(p("x/y z")), s.chmod(p("x"), 0o700), s.remove(p("-rf")), s.removeDir(p("x/y z")), s.removeAll(p("x"))); err != nil {
				t.Error(err)
			}
			for _, n := range []string{"x", "-rf", "pwned"} {
				if _, err := os.Lstat(p(n)); err == nil {
					t.Error(n + " is there")
				}
			}
			if _, err := s.open(p("folder"), 0); err == nil {
				t.Error("a folder was read as a file")
			}
			if wd, err := s.home(); err != nil || !filepath.IsAbs(wd) {
				t.Error(wd, err)
			}
		})
	}
}

// A container is not ours. What it says must not reach other files.
// kubectl can lose the end of what it is given, and say that all went well.
func TestPodFilesTellWhatWasLost(t *testing.T) {
	s := hereAsPod(t, "sh")
	feed := s.feed
	s.feed = func(ctx context.Context, in io.Reader, out io.Writer, script string) error {
		if strings.Contains(script, "cat >") {
			b, _ := io.ReadAll(in)
			in = bytes.NewReader(b[:len(b)/2])
		}
		return feed(ctx, in, out, script)
	}
	w, err := s.stage(filepath.Join(t.TempDir(), "a"), 0)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(make([]byte, 5000))
	if err := w.Close(); err == nil || !strings.Contains(err.Error(), "2500 of 5000 bytes") {
		t.Error(err)
	}
}

func TestPodFilesOfAnImageWithoutShell(t *testing.T) {
	s := &podSet{ctx: t.Context(), feed: func(ctx context.Context, in io.Reader, out io.Writer, script string) error {
		return &automation.ExitError{Program: "kubectl", Code: 1, Text: `exec: "sh": executable file not found in $PATH`}
	}}
	if _, err := s.list("/"); err == nil || !strings.Contains(err.Error(), "no shell") {
		t.Error(err)
	}
}
