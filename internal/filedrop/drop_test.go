package filedrop

import (
	"errors"
	"image"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestURIs(t *testing.T) {
	root := "/"
	if runtime.GOOS == "windows" {
		root = "/C:/"
	}
	a, b := "file://"+root+"caf%C3%A9%20%231+foo.cfg", "file://localhost"+root+"other.txt"
	paths, err := URIs([]byte("#ignore me\r\n" + a + "\r\n\n" + b + "\n"))
	want := []string{filepath.FromSlash(root + "café #1+foo.cfg"), filepath.FromSlash(root + "other.txt")}
	if runtime.GOOS == "windows" {
		for i := range want {
			want[i] = want[i][1:]
		}
	}
	if err != nil || !slices.Equal(paths, want) {
		t.Fatalf("%q %v", paths, err)
	}
	for _, bad := range []string{"", "\r\n#comment\r\n", strings.Repeat("#", MaxPayload+1), a + "\n" + b + "\n" + a} {
		if paths, err := URIs([]byte(bad)); !errors.Is(err, ErrCount) || paths != nil {
			t.Fatal(len(bad), err)
		}
	}
	for _, bad := range []string{
		"/path", "file:relative", "file://server/share/a", "file:////host/b", "file://user@localhost/tmp",
		"file://localhost:80/x", "file:///tmp/%00", "file:///tmp/%0D", "file:///tmp/%0a", "file:///tmp/%ff",
		"file:///tmp/%ZZ", a + "?", a + "#frag", "https://example.invalid/", "data:text/plain,value",
	} {
		if paths, err := URIs([]byte(a + "\n" + bad)); !errors.Is(err, ErrLocal) || paths != nil {
			t.Errorf("accepted %q: %q %v", bad, paths, err)
		}
	}
}

func TestDropRejectsInvalidPaths(t *testing.T) {
	bad := []string{"", "relative.cfg", "//server/path", "/line\nbreak", "/nul\x00", "/" + strings.Repeat("a", MaxPayload)}
	if runtime.GOOS == "windows" {
		bad = append(bad, `\\server\share\foo`, `\\?\C:\foo`, `\\.\PhysicalDrive0`, `D:\a:b`, `C:\NUL.txt`, `C:\a\con .cfg`, `D:/Lpt2.log/test`, `C:\COM¹.txt`, `C:\..\foo`, `C:foo`, `C:\a\CON`)
	}
	for _, path := range bad {
		if !errors.Is(Validate([]string{path}), ErrLocal) {
			t.Errorf("accepted %q", path)
		}
	}
}

func TestDropWindowsTextFiles(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows drive paths")
	}
	for _, p := range []string{`C:\logs\console.txt`, `D:/etc/.config`, `C:\CONfig\nulled.cfg`, `C:\log\com10.txt`} {
		if err := Validate([]string{p}); err != nil {
			t.Errorf("rejected %q: %v", p, err)
		}
	}
}

func TestDropRouting(t *testing.T) {
	n := 0
	d := &Target{Wake: func() { n++ }}
	p := image.Pt(300, 250)
	if d.Move(p) || d.Take(p) != nil {
		t.Fatal("inactive target")
	}
	got := -5
	d.Set(&Area{Bounds: image.Rect(100, 200, 500, 400), Side: Split, Accept: func(side int, paths []string, err error) {
		got = side
		if paths != nil || err != ErrLocal {
			t.Errorf("invalid paths escaped: %q %v", paths, err)
		}
	}})
	for _, v := range []struct{ x, y, side int }{{100, 200, 0}, {299, 399, 0}, {300, 200, 1}, {499, 399, 1}, {500, 399, -2}, {300, 400, -2}, {99, 220, -2}, {100, 199, -2}} {
		ok := d.Move(image.Pt(v.x, v.y))
		side, on := d.Hover()
		if ok != on || side != v.side {
			t.Errorf("at %v got %d %t", v, side, on)
		}
	}
	if n != 3 {
		t.Fatal("redundant wakeups", n)
	}
	d.Move(p)
	send := d.Take(p)
	if _, on := d.Hover(); on {
		t.Fatal("stuck hover")
	}
	d.Set(nil)
	send([]string{"relative"}, nil)
	if got != 1 {
		t.Fatal("destination changed after release")
	}
}

func TestDropConcurrentHover(t *testing.T) {
	var d Target
	var wg sync.WaitGroup
	p := image.Pt(99, 9)
	for i := 0; i < 3; i++ {
		wg.Go(func() {
			for range 500 {
				d.Set(&Area{Bounds: image.Rect(0, 0, 120, 20), Side: Split})
				d.Move(p)
				d.Hover()
				d.Leave()
				d.Set(nil)
			}
		})
	}
	wg.Wait()
}
