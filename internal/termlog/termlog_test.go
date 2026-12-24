package termlog

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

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
