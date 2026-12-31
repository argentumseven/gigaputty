// Package filedrop passes explicit, local file drops from native window
// callbacks to Compare. It never reads file contents or sends terminal input.
package filedrop

import (
	"errors"
	"image"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

const (
	Any        = -1 // start a comparison
	Split      = -2 // choose the side from the actual panel bounds
	MaxPayload = 256 << 10
)

var (
	ErrCount = errors.New("drop one file on either side or two files together")
	ErrLocal = errors.New("drop local files from your file manager")
)

// Receive is bound to the window, profile and destination at the moment of
// release. Some systems send the actual file names asynchronously.
type Receive func([]string, error)

type Area struct {
	Bounds image.Rectangle // client pixels
	Scale  float32         // pixels per logical unit for surface-relative events
	Side   int
	Accept func(int, []string, error)
}

type Target struct {
	Wake func()
	// Frame and Closing are only accessed on the window event loop. They
	// allow native completions to run while their display is still valid.
	Frame   func()
	Closing bool
	area    atomic.Pointer[Area]
	hover   atomic.Int32
}

func (t *Target) Set(a *Area) {
	t.area.Store(a)
	if a == nil {
		t.Leave()
	}
}

func (a *Area) side(p image.Point) (int, bool) {
	if a == nil || !p.In(a.Bounds) {
		return Any, false
	}
	if a.Side != Split {
		return a.Side, true
	}
	if p.X < a.Bounds.Min.X+a.Bounds.Dx()/2 {
		return 0, true
	}
	return 1, true
}

func (t *Target) Move(p image.Point) bool {
	side, ok := t.area.Load().side(p)
	if !ok {
		t.Leave()
		return false
	}
	t.highlight(int32(side + 2))
	return true
}

func (t *Target) highlight(v int32) {
	if t.hover.Swap(v) != v && t.Wake != nil {
		t.Wake()
	}
}
func (t *Target) Leave() { t.highlight(0) }
func (t *Target) Hover() (int, bool) {
	v := int(t.hover.Load())
	return v - 2, v != 0
}

func (t *Target) Take(p image.Point) Receive {
	t.Leave()
	a := t.area.Load()
	side, ok := a.side(p)
	if !ok {
		return nil
	}
	return func(paths []string, err error) {
		if err == nil {
			err = Validate(paths)
		}
		if err != nil {
			paths = nil
		}
		a.Accept(side, paths, err)
	}
}

func Validate(paths []string) error {
	if len(paths) < 1 || len(paths) > 2 {
		return ErrCount
	}
	for _, p := range paths {
		if len(p) > MaxPayload || !utf8.ValidString(p) || strings.IndexFunc(p, unicode.IsControl) >= 0 || !filepath.IsAbs(p) || strings.HasPrefix(p, "//") {
			return ErrLocal
		}
		// Reject UNC/device paths and alternate streams before even statting a
		// dragged path. An unsolicited network share can trigger authentication.
		if runtime.GOOS == "windows" && !localDriveFile(p) {
			return ErrLocal
		}
	}
	return nil
}

// Windows 11 can treat NUL.txt as a regular file where earlier versions
// resolve it as a device. Check each stem separately so all versions agree.
func localDriveFile(p string) bool {
	if len(p) < 4 || len(filepath.VolumeName(p)) != 2 || p[1] != ':' || !filepath.IsLocal(p[3:]) {
		return false
	}
	for part := range strings.SplitSeq(filepath.ToSlash(p[3:]), "/") {
		stem, _, _ := strings.Cut(part, ".")
		if stem = strings.TrimRight(stem, " "); stem != "" && !filepath.IsLocal(stem) {
			return false
		}
	}
	return true
}

// URIs accepts the file manager's text/uri-list only. Never interpret
// clipboard text, shell arguments, URL queries or remote authorities as files.
func URIs(data []byte) ([]string, error) {
	if len(data) > MaxPayload {
		return nil, ErrCount
	}
	var paths []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(paths) == 2 {
			return nil, ErrCount
		}
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" || u.Opaque != "" || u.User != nil || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) || strings.ContainsAny(line, "?#") || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
			return nil, ErrLocal
		}
		p := u.Path
		if runtime.GOOS == "windows" {
			p = filepath.FromSlash(strings.TrimPrefix(p, "/"))
		}
		paths = append(paths, p)
	}
	if err := Validate(paths); err != nil {
		return nil, err
	}
	return paths, nil
}

// SurfacePoint converts Wayland surface coordinates at the integer buffer
// scale. Native Windows and X11 points are already in client pixels.
func (t *Target) SurfacePoint(p image.Point) image.Point {
	if a := t.area.Load(); a != nil {
		return p.Mul(max(1, int(a.Scale+.5)))
	}
	return p
}
