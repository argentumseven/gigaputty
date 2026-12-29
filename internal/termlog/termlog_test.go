package termlog

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/model"
)

func TestExpand(t *testing.T) {
	s := &model.Session{Name: "core/sw:1", Host: "10.0.0.1", Username: "..", Folder: "DC 1/../x", Protocol: "ssh"}
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if got, want := Expand("%F/%N_%H_%U/%Y-%M-%D_%h%m%s_%P%%.log", s, now), "DC 1/_/x/core_sw_1_10.0.0.1__/2026-03-04_050607_ssh%.log"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFormats(t *testing.T) {
	dir := t.TempDir()
	in := []byte("\x1b[31mred\x1b[0m\r\nab\bc\r\nlast")
	for name, tc := range map[string]struct {
		o    Options
		want string
	}{
		"clean": {Options{Format: Clean}, "^red\nac\n--- bye ---\n$"},
		"raw":   {Options{Format: Raw}, regexp.QuoteMeta(string(in))},
		"stamp": {Options{Format: Clean, Timestamps: true}, `^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d{3} red\n`},
		"rawts": {Options{Format: Raw, Timestamps: true}, `^\d{4}\S+ \S+ \x1b\[31mred\x1b\[0m\r\n\d{4}\S+ \S+ ab\x08c\r\n\d{4}\S+ \S+ last$`},
	} {
		tc.o.Path = filepath.Join(dir, "sub", name)
		l, err := Open(tc.o)
		if err != nil {
			t.Fatal(err)
		}
		l.Write(in[:10], in[:10])
		l.Write(in[10:], in[10:])
		if name == "clean" {
			l.stream.Write([]byte("\r\x1b[K"))
			l.Note("bye")
		}
		if err := l.Close(); err != nil {
			t.Error(err)
		}
		got, _ := os.ReadFile(tc.o.Path)
		if !regexp.MustCompile(tc.want).Match(got) {
			t.Errorf("%s: %q does not match %q", name, got, tc.want)
		}
	}
	p := filepath.Join(dir, "x.cast")
	l, _ := Open(Options{Path: p, Format: Cast, Cols: 80, Rows: 24, Title: "t"})
	l.Write(in, in)
	l.Resize(100, 30)
	l.Close()
	f, _ := os.Open(p)
	defer f.Close()
	rec, err := ReadCast(f)
	if err != nil || rec.Width != 80 || len(rec.Events) != 2 || rec.Events[0].Data != string(in) || rec.Events[1].Data != "100x30" {
		t.Errorf("%v %+v", err, rec)
	}
}

func lower(t *testing.T, size int64) {
	old := largest
	largest = size
	t.Cleanup(func() { largest, diskSpace = old, disk.Space })
}

func TestLargeLogs(t *testing.T) {
	lower(t, 100_000)
	dir := t.TempDir()
	line := []byte(strings.Repeat("0123456789", 10) + "\n")
	os.WriteFile(filepath.Join(dir, "a (2).log"), []byte("of someone else\n"), 0o600)
	for _, format := range []string{Raw, Clean, Cast} {
		var moved []string
		path := filepath.Join(dir, format+".log")
		if format == Raw {
			path = filepath.Join(dir, "a.log")
		}
		l, err := Open(Options{Path: path, Format: format, Overwrite: true, Cols: 80, Rows: 24, Moved: func(p string) { moved = append(moved, p) }})
		if err != nil {
			t.Fatal(err)
		}
		for range 2500 {
			if err := l.Write(line, line); err != nil {
				t.Fatal(err)
			}
		}
		l.Resize(100, 30)
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		if len(moved) < 2 || l.Path() != moved[len(moved)-1] {
			t.Fatalf("%s: %v", format, moved)
		}
		var all []byte
		for _, p := range append([]string{path}, moved...) {
			b, _ := os.ReadFile(p)
			if len(b) > 101_000 || len(b) == 0 {
				t.Errorf("%s has %d bytes", p, len(b))
			}
			if format == Cast {
				f, _ := os.Open(p)
				r, err := ReadCast(f)
				f.Close()
				if err != nil || r.Width != 80 {
					t.Fatal(p, err)
				}
				for _, e := range r.Events {
					if e.Kind == "o" {
						all = append(all, e.Data...)
					}
				}
			} else {
				all = append(all, b...)
			}
		}
		if !bytes.Equal(all, bytes.Repeat(line, 2500)) {
			t.Errorf("%s: %d bytes in all", format, len(all))
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a (2).log")); string(b) != "of someone else\n" {
		t.Error("another file was replaced")
	}
	// A large file that is added to is left alone, the last part is continued.
	add := filepath.Join(dir, "add.log")
	os.WriteFile(add, bytes.Repeat(line, 1000), 0o600)
	for range 2 {
		l, err := Open(Options{Path: add, Format: Raw})
		if err != nil {
			t.Fatal(err)
		}
		l.Write(line, line)
		l.Close()
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "add (2).log")); len(b) != 2*len(line) {
		t.Error(len(b))
	}
}

func TestFullDisk(t *testing.T) {
	lower(t, maxFile)
	free := uint64(10 << 30)
	diskSpace = func(string) (uint64, uint64, bool) { return free, 100 << 30, true }
	l, err := Open(Options{Path: filepath.Join(t.TempDir(), "a.log"), Format: Raw})
	if err != nil {
		t.Fatal(err)
	}
	free = 400 << 20
	b := make([]byte, 64<<10)
	n := 0
	for ; err == nil && n < 200; n++ {
		err = l.Write(b, b)
	}
	if !errors.Is(err, ErrSpace) || n < 60 || n > 80 {
		t.Error(n, err)
	}
	l.Close()
	if l.Write(b, b) == nil {
		t.Error("a closed log takes output")
	}
	if _, err := Open(Options{Path: filepath.Join(t.TempDir(), "a.log")}); !errors.Is(err, ErrSpace) {
		t.Error(err)
	}
}

func TestPlayer(t *testing.T) {
	head := `{"version":2,"width":90,"height":20}` + "\n"
	p := filepath.Join(t.TempDir(), "x.cast")
	for name, tc := range map[string]struct {
		text string
		n    int
		end  float64
	}{
		"empty":    {head, 0, 0},
		"cut":      {head + `[1,"o","a"]` + "\n" + `[2.5,"o","b"]` + "\n" + `[3,"o","c`, 2, 2.5},
		"backward": {head + `[5,"o","a"]` + "\n" + `[2,"o","b"]` + "\n" + `[6,"o","b"]`, 3, 6},
		"other":    {head + "\n# note\n" + `[1,"i","key"]` + "\n" + `[1e300,"o","b"]` + "\n" + `[1]`, 1, maxTime},
		"long":     {head + `[1,"o","` + strings.Repeat("x", maxLine+10) + `"]` + "\n" + `[2,"o","b"]`, 1, 2},
		"far":      {head + `[4,"o","b"]` + "\n" + strings.Repeat("\n", 3<<20), 1, 4},
	} {
		os.WriteFile(p, []byte(tc.text), 0o600)
		r, err := OpenCast(p)
		if err != nil {
			t.Fatal(name, err)
		}
		for range 2 {
			n, last := 0, 0.
			for {
				e, err := r.Next()
				if err != nil {
					break
				}
				if e.Time < last {
					t.Error(name, "time runs backwards")
				}
				n, last = n+1, e.Time
			}
			if n != tc.n || r.End != tc.end || r.Width != 90 {
				t.Errorf("%s: %d events, ends at %v", name, n, r.End)
			}
			r.Rewind()
		}
		r.Close()
	}
	os.WriteFile(p, bytes.Repeat([]byte("x"), 20<<20), 0o600)
	if _, err := OpenCast(p); err == nil {
		t.Error("anything is a recording")
	}
}
