package desktop

import (
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// The button bar chooser is a long menu with group headings and a scrollbar.
// Hover must follow the current row regardless of which row was drawn first.
func TestButtonBarPointer(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 2} {
		t.Run(digits(int(100*scale)), func(t *testing.T) {
			p := sit(t)
			p.scale = scale
			p.look()
			p.click(p.barFor(nil).Name)
			m := p.pop
			if m == nil || m.list.total <= m.list.view {
				t.Fatal("expected a scrolling button menu")
			}
			i := 0
			for i < len(m.items) && !(m.usable(i) && m.usable(i+1) && m.usable(i+2)) {
				i++
			}
			if i == len(m.items) {
				t.Fatal("expected three bars in a group")
			}
			want := func(n int) {
				t.Helper()
				if m.cursor != n {
					t.Fatalf("pointer on row %d, highlight on %d", n, m.cursor)
				}
			}
			move := func(n int) {
				t.Helper()
				x, y := p.place(m.items[n].name)
				p.point(pointer.Move, 0, x, y, 0)
				want(n)
			}
			for _, n := range []int{i, i + 1, i + 2, i + 1, i, i + 2} {
				move(n)
			}
			p.key(key.NameUpArrow, 0)
			p.look()
			want(i + 1) // The stationary mouse must not undo keyboard navigation.
			x, y := p.place(m.items[i+2].name)
			p.point(pointer.Move, 0, x+2, y, 0)
			want(i + 2)
			move(i)
			p.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, PointerID: 1, Position: p.mouse, Scroll: f32.Pt(0, 28*scale)})
			p.look()
			want(i + 1)
			p.key(key.NameEnd, 0)
			p.look()
			if !m.usable(m.cursor) || !m.list.atEnd() {
				t.Fatal("End did not reveal the last bar")
			}
			p.key(key.NameHome, 0)
			p.look()
			move(i + 1)
			p.key(key.NameReturn, 0)
			p.look()
			if p.pop != nil || p.barFor(nil).Name != m.items[i+1].name {
				t.Fatal("Enter did not choose the highlighted bar")
			}
		})
	}
}

// A disabled row, heading or separator cannot activate the previous choice.
func TestHoverMenuGaps(t *testing.T) {
	p := sit(t)
	chosen := ""
	m := p.openMenu(entry{name: "First", on: true}, ruleLine, heading("Group"),
		entry{name: "Unavailable", off: true}, entry{name: "Last", run: func() { chosen = "Last" }})
	p.look()
	x, y := p.place("First")
	for _, offset := range []int{18, 39, 67} {
		p.point(pointer.Move, 0, x, y+offset, 0)
		p.key(key.NameReturn, 0)
		p.look()
		if p.pop != m || m.usable(m.cursor) {
			t.Fatalf("active choice over gap at %d", offset)
		}
	}
	p.click("Last")
	if p.pop != nil || chosen != "Last" {
		t.Fatal("click did not reach the last row")
	}
}
