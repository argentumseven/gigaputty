package desktop

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/argentumseven/gigaputty/internal/app"
)

// person uses the window as people do: looks for a text, clicks on it, types.
type person struct {
	*UI
	t      testing.TB
	router input.Router
	ops    op.Ops
	size   image.Point
	scale  float32
	mouse  f32.Point
	words  []word
	side   bool // look at the session list, not at what is right of it
}

func window(t testing.TB) *UI {
	t.Helper()
	u := New(func() {}, testCache())
	a, err := app.New(u, app.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	u.Attach(a)
	t.Cleanup(func() { u.Stop(); a.Shutdown() })
	return u
}

func sit(t testing.TB) *person { return at(t, window(t)) }

func at(t testing.TB, u *UI) *person {
	p := &person{UI: u, t: t, size: image.Pt(1360, 860), scale: 1}
	u.reduceMotion, u.strict = true, true
	u.applyLook()
	u.reader = func(w word) { p.words = append(p.words, w) }
	p.look()
	return p
}

// look draws the window, twice because some things settle in the next picture.
func (p *person) look() {
	p.t.Helper()
	for range 2 {
		p.frame()
	}
}

func (p *person) frame() {
	p.drain()
	p.words = p.words[:0]
	p.ops.Reset()
	px := image.Pt(int(float32(p.size.X)*p.scale), int(float32(p.size.Y)*p.scale))
	p.Layout(layout.Context{Ops: &p.ops, Now: time.Now(), Constraints: layout.Exact(px), Source: p.router.Source(), Metric: unit.Metric{PxPerDp: p.scale, PxPerSp: p.scale}})
	p.router.Frame(&p.ops)
}

func (p *person) find(s string) *word {
	// What is drawn last is on top.
	for i := len(p.words) - 1; i >= 0; i-- {
		if p.words[i].s == s && (!p.side || p.top() != nil || p.pop != nil || p.words[i].at.Min.X < 215) {
			return &p.words[i]
		}
	}
	return nil
}

func (p *person) sees(s string) bool { return p.find(s) != nil }

func (p *person) reads(part string) bool {
	for _, w := range p.words {
		if strings.Contains(w.s, part) {
			return true
		}
	}
	return false
}

func (p *person) all() string {
	var s []string
	for _, w := range p.words {
		s = append(s, w.s)
	}
	return strings.Join(s, " | ")
}

// wait looks again and again until something is there.
func (p *person) wait(what string, ready func() bool) {
	p.t.Helper()
	p.waitFor(12*time.Second, what, ready)
}

func (p *person) waitFor(limit time.Duration, what string, ready func() bool) {
	p.t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if p.look(); ready() {
			return
		}
	}
	if v := p.UI.current(); v != nil {
		p.t.Log(v.info.State, v.info.Error, v.all())
	}
	p.t.Fatalf("%s: never happened. The window shows: %s", what, p.all())
}

func (p *person) expect(s string) {
	p.t.Helper()
	p.wait(s, func() bool { return p.reads(s) })
}

func (p *person) point(kind pointer.Kind, buttons pointer.Buttons, x, y int, mods key.Modifiers) {
	p.mouse = f32.Pt(float32(x)*p.scale, float32(y)*p.scale)
	p.router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, PointerID: 1, Buttons: buttons, Position: p.mouse, Modifiers: mods, Time: time.Duration(time.Now().UnixNano())})
	p.frame()
}

func (p *person) press(x, y int, b pointer.Buttons, mods key.Modifiers) {
	p.point(pointer.Move, 0, x, y, mods)
	p.point(pointer.Press, b, x, y, mods)
	p.point(pointer.Release, 0, x, y, mods)
	p.look()
}

func (p *person) place(s string) (x, y int) {
	p.t.Helper()
	w := p.find(s)
	if w == nil {
		p.t.Fatalf("%q is not to be seen in: %s", s, p.all())
	}
	return w.at.Min.X + min(12, w.at.Dx()/2), (w.at.Min.Y + w.at.Max.Y) / 2
}

func (p *person) click(s string) {
	p.t.Helper()
	x, y := p.place(s)
	p.press(x, y, pointer.ButtonPrimary, 0)
}

func (p *person) double(s string) {
	p.t.Helper()
	x, y := p.place(s)
	p.press(x, y, pointer.ButtonPrimary, 0)
	p.press(x, y, pointer.ButtonPrimary, 0)
}

func (p *person) menu(s string) {
	p.t.Helper()
	x, y := p.place(s)
	p.press(x, y, pointer.ButtonSecondary, 0)
}

// below clicks into the control under a caption.
func (p *person) below(caption string) {
	p.t.Helper()
	x, _ := p.place(caption)
	p.press(x+20, p.find(caption).at.Max.Y+18, pointer.ButtonPrimary, 0)
}

func (p *person) write(s string) {
	p.types(s)
	p.look()
}

// types sends letters as the window of the system does.
func (p *person) types(s string) {
	at := p.router.EditorState().Selection.Range // what is selected is replaced
	from := min(at.Start, at.End)
	to := from + utf8.RuneCountInString(s)
	p.router.Queue(key.EditEvent{Range: key.Range{Start: from, End: max(at.Start, at.End)}, Text: s}, key.SelectionEvent{Start: to, End: to})
}

func (p *person) key(name key.Name, mods key.Modifiers) {
	p.router.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press}, key.Event{Name: name, Modifiers: mods, State: key.Release})
	p.look()
}

// testCache is the same for all tests, because looking for fonts takes a while.
func testCache() string {
	dir, _ := os.UserCacheDir()
	return filepath.Join(dir, "gigaputty-test")
}

// tab presses Tab. The window moves the keyboard when nothing takes the key.
func (p *person) tab() {
	p.router.Queue(input.SystemEvent{Event: key.Event{Name: key.NameTab, State: key.Press}})
	if _, taken := p.router.WakeupTime(); !taken {
		p.router.MoveFocus(key.FocusForward)
	}
	p.look()
}

// focused is the label-free name of the part that has the keyboard.
func (p *person) focused() string {
	for id, b := range p.buttons {
		if b.focus && b.frame == p.UI.frame && p.router.Source().Focused(b) {
			return id
		}
	}
	return ""
}

// fill replaces what is in the field under a caption.
func (p *person) fill(caption, value string) {
	p.t.Helper()
	p.below(caption)
	p.key("A", key.ModShortcut)
	p.key(key.NameDeleteBackward, 0)
	p.write(value)
}

// setting opens a page of the settings.
func (p *person) setting(name string) {
	p.t.Helper()
	p.UI.settings(name)
	p.look()
}
