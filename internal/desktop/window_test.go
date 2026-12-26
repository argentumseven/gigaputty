package desktop

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/argentumseven/gigaputty/internal/model"
)

type workspaceTest struct {
	*UI
	router input.Router
	ops    op.Ops
	now    time.Time
	size   image.Point
	scale  float32
}

func newWorkspaceTest(t *testing.T) *workspaceTest {
	return &workspaceTest{UI: window(t), now: time.Unix(1000, 0), size: image.Pt(1360, 860), scale: 1}
}

// kept tells whether a field of the window has this text.
func (v *workspaceTest) kept(d *dialog, s string) bool {
	for _, b := range d.k.eds {
		if b.ed.Text() == s {
			return true
		}
	}
	return false
}

func (v *workspaceTest) drawFrame(elapsed time.Duration) {
	v.now = v.now.Add(elapsed)
	v.ops.Reset()
	px := image.Pt(int(float32(v.size.X)*v.scale), int(float32(v.size.Y)*v.scale))
	v.Layout(layout.Context{Ops: &v.ops, Now: v.now, Constraints: layout.Exact(px), Source: v.router.Source(), Metric: unit.Metric{PxPerDp: v.scale, PxPerSp: v.scale}})
	v.router.Frame(&v.ops)
}

func (v *workspaceTest) drag(from, to image.Point) {
	for i, k := range []pointer.Kind{pointer.Move, pointer.Press, pointer.Move, pointer.Release} {
		p := from
		if i >= 2 {
			p = to
		}
		var b pointer.Buttons
		if i == 1 || i == 2 {
			b = pointer.ButtonPrimary
		}
		v.router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, PointerID: 1, Buttons: b, Position: f32.Pt(float32(p.X)*v.scale, float32(p.Y)*v.scale)})
		v.drawFrame(20 * time.Millisecond)
	}
}

func TestEditorDragResizeAndChildPicker(t *testing.T) {
	v := newWorkspaceTest(t)
	v.scale = 2
	v.session(model.Session{Protocol: "ssh", Host: "lab-router"})
	v.drawFrame(0)
	d := v.top()
	first := d.win.bounds
	v.drawFrame(200 * time.Millisecond)
	start := d.win.bounds
	if first.Min.Y <= start.Min.Y {
		t.Fatal("missing window entrance")
	}
	title := start.Min.Add(image.Pt(150, 20))
	delta := image.Pt(82, 30)
	v.drag(title, title.Add(delta))
	if d.win.bounds != start.Add(delta) {
		t.Fatalf("dragged to %v from %v", d.win.bounds, start)
	}
	grip := d.win.bounds.Max.Sub(image.Pt(8, 8))
	diff := image.Pt(45, -50)
	v.drag(grip, grip.Add(diff))
	want := start.Size().Add(diff)
	if d.win.bounds.Size() != want {
		t.Fatalf("resized to %v, want %v", d.win.bounds.Size(), want)
	}
	title = d.win.bounds.Min.Add(image.Pt(140, 20))
	v.drag(title, title.Add(image.Pt(550, 300)))
	placed := d.win.bounds
	if placed.Size() != want || placed.Max != v.size.Sub(image.Pt(10, 10)) {
		t.Fatalf("window should stop at the edge without shrinking: %v", placed)
	}
	v.askText("Folder", "Name", "", func(string) {})
	v.drawFrame(200 * time.Millisecond)
	child := v.top()
	if child == d {
		t.Fatal("no second window")
	}
	v.drawFrame(200 * time.Millisecond)
	// Pressing the visible part of the editor behind another window must not
	// switch its page or move it.
	pos := placed.Min.Add(image.Pt(60, 104))
	v.drag(pos, pos)
	if d.page != 0 || d.win.bounds != placed || v.top() != child {
		t.Fatal("child allowed click-through")
	}
	v.cancel()
	v.drawFrame(200 * time.Millisecond)
	if v.top() != d || d.win.bounds != placed || !v.kept(d, "lab-router") {
		t.Fatal("the other window discarded the session draft")
	}
	v.size = image.Pt(720, 460)
	v.drawFrame(200 * time.Millisecond)
	if !d.win.bounds.In(image.Rectangle{Max: v.size}) {
		t.Fatalf("off-screen editor after resize: %v", d.win.bounds)
	}
}

func TestMaximizeMotionAndPageNavigation(t *testing.T) {
	v := newWorkspaceTest(t)
	v.scale = 1.25
	v.settings("Terminal")
	v.drawFrame(0)
	v.drawFrame(time.Second)
	d := v.top()
	initial := d.win.displayed
	from, back := d.page, d.win.navTarget
	press := initial.Min.Add(image.Pt(56, 44+back+31+16+1))
	v.drag(press, press)
	v.drawFrame(30 * time.Millisecond)
	next := d.page
	if next != from+1 || d.win.navTarget <= back {
		t.Fatalf("page did not change immediately: %d after %d", next, from)
	}
	v.drawFrame(time.Second)
	zoom := initial.Min.Add(image.Pt(initial.Dx()-60, 20))
	v.drag(zoom, zoom)
	v.drawFrame(50 * time.Millisecond)
	full := image.Rect(10, 10, 1350, 850)
	if !d.win.maximized || d.win.displayed == initial || d.win.displayed == full || !d.win.displayed.In(full) {
		t.Fatalf("unexpected intermediate window %v", d.win.displayed)
	}
	v.drawFrame(time.Second)
	if d.win.displayed != full || d.win.bounds != initial {
		t.Fatal("lost restore bounds on maximize")
	}
	zoom = image.Pt(full.Max.X-60, 30)
	v.drag(zoom, zoom)
	v.drawFrame(time.Second)
	if d.win.displayed != initial || d.page != next {
		t.Fatal("restore lost position or page")
	}
}

func TestReducedMotionAndRestore(t *testing.T) {
	v := newWorkspaceTest(t)
	v.reduceMotion = true
	v.saveLook()
	v.settings("Terminal")
	v.drawFrame(0)
	d := v.top()
	placed := d.win.bounds
	if middle := placed.Min.Add(placed.Max).Div(2); middle != v.size.Div(2) || !placed.In(image.Rectangle{Max: v.size}) {
		t.Fatal("unexpected initial editor position", placed)
	}
	pos := placed.Min.Add(image.Pt(175, 18))
	v.drag(pos, pos)
	v.drag(pos, pos)
	v.drawFrame(100 * time.Millisecond)
	if !d.win.maximized {
		t.Fatal("double-click did not maximize")
	}
	v.drawFrame(time.Second)
	pos = image.Pt(180, 30)
	v.drag(pos, pos)
	v.drag(pos, pos)
	v.drawFrame(100 * time.Millisecond)
	if d.win.maximized || d.win.bounds != placed {
		t.Fatal("double-click did not restore")
	}
	v.cancel()
	v.drawFrame(0)
	if v.dim != 0 {
		t.Fatal("unexpected dismiss animation")
	}
	restored := New(func() {}, testCache())
	restored.Attach(v.a)
	defer restored.Stop()
	if !restored.reduceMotion {
		t.Fatal("reduced motion preference did not persist")
	}
}
