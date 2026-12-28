package desktop

import (
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func (n *node) show() string {
	if n == nil {
		return "-"
	}
	var parts []string
	if n.dir == "" {
		for _, t := range n.tabs {
			switch {
			case t.blank:
				parts = append(parts, "_")
			case t == n.active:
				parts = append(parts, strings.ToUpper(t.info.ID))
			default:
				parts = append(parts, t.info.ID)
			}
		}
		return strings.Join(parts, "+")
	}
	for _, k := range n.kids {
		parts = append(parts, k.show())
	}
	return n.dir + "(" + strings.Join(parts, " ") + ")"
}

func named(id string) *tab { t := &tab{}; t.info.ID = id; return t }
func blankTab() *tab       { return &tab{blank: true} }

func looks(t *testing.T, n *node, want string) {
	t.Helper()
	if got := n.show(); got != want {
		t.Errorf("the tiles are %s, not %s", got, want)
	}
}

func TestTiles(t *testing.T) {
	a, b, c, d, e := named("a"), named("b"), named("c"), named("d"), named("e")
	r := insert(nil, a, nil, sideRight)
	r = insert(r, b, r.of(a), sideRight)
	r = insert(r, c, r.of(b), sideRight)
	looks(t, r, "row(A B C)")
	r = insert(r, d, r.of(b), sideDown)
	looks(t, r, "row(A col(B D) C)")
	r = insert(r, e, r.of(b), sideCenter)
	looks(t, r, "row(A col(b+E D) C)")
	r = moveTab(r, a, r.of(d), sideUp)
	looks(t, r, "row(col(b+E A D) C)")
	if n := r.beside(r.of(a), sideRight); n != r.of(c) {
		t.Error("C is not to the right of A")
	}
	if r.beside(r.of(c), sideRight) != nil || r.beside(r.of(a), sideUp) != r.of(e) {
		t.Error("the tiles beside are not found")
	}
	swapTiles(r.of(c), r.of(d))
	looks(t, r, "row(col(b+E A C) D)")
	r = without(without(r, b), e)
	looks(t, r, "row(col(A C) D)")
	r.resize(0, 9)
	if math.Abs(r.sizes[1]-.08) > 1e-9 {
		t.Errorf("a tile can become too small to see: %v", r.sizes)
	}
	if without(insert(nil, a, nil, sideRight), a) != nil {
		t.Error("something is left of the last tile")
	}
}

func TestArrangements(t *testing.T) {
	four := map[string]string{"cols": "row(A B C D)", "main": "col(A row(B C D))", "left": "row(A col(B C D))", "grid": "col(row(A B) row(C D))"}
	none := map[string]string{"cols": "row(_ _)", "main": "col(_ row(_ _))", "left": "row(_ col(_ _))", "grid": "col(row(_ _) row(_ _))"}
	for _, how := range arrangements {
		looks(t, arrange(nil, how.id, nil, blankTab), none[how.id])
		var tabs []*tab
		for n := 1; n <= 9; n++ {
			tabs = append(tabs, named(string(rune('a'+n-1))))
			var r *node
			for _, x := range tabs {
				r = insert(r, x, nil, sideRight)
			}
			r = arrange(single(r.leaves()), how.id, tabs[0], blankTab)
			if got := r.arrangement(); got != how.id {
				t.Errorf("%d tiles as %s are recognized as %q", n, how.id, got)
			}
			if n == 4 {
				looks(t, r, four[how.id])
			}
			// A second time changes nothing, also when there are empty tiles.
			was := r.show()
			r = arrange(single(r.leaves()), how.id, tabs[0], blankTab)
			looks(t, r, was)
			if got := single(r.leaves()); len(got) != n {
				t.Errorf("%s keeps %d of %d", how.id, len(got), n)
			}
		}
	}
	// The focused one gets the large place. Where all are equal it stays put.
	a, b, c, d := named("a"), named("b"), named("c"), named("d")
	four1 := func() *node {
		var r *node
		for _, x := range []*tab{a, b, c, d} {
			r = insert(r, x, nil, sideRight)
		}
		return r
	}
	looks(t, arrange(four1().leaves(), "main", c, blankTab), "col(C row(A B D))")
	looks(t, arrange(four1().leaves(), "cols", c, blankTab), "row(A B C D)")
	looks(t, arrange(four1().leaves(), "grid", c, blankTab), "col(row(A B) row(C D))")
	stack := insert(insert(insert(nil, a, nil, sideRight), b, nil, sideCenter), c, nil, sideCenter)
	looks(t, arrange(single(stack.leaves()), "cols", c, blankTab), "row(A B C)")
}

// Whatever is done with the tiles, none is lost and all can be seen.
func TestTilesAreNeverLost(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	sides := []string{sideLeft, sideRight, sideUp, sideDown, sideCenter}
	for range 300 {
		var root *node
		var tabs []*tab
		for step := range 40 {
			pick := func() *tab { return tabs[r.Intn(len(tabs))] }
			switch {
			case len(tabs) == 0 || r.Intn(3) == 0:
				x := named(digits(step))
				var at *node
				if len(tabs) > 0 {
					at = root.of(pick())
				}
				root, tabs = insert(root, x, at, sides[r.Intn(5)]), append(tabs, x)
			case r.Intn(4) == 0:
				x := pick()
				root = without(root, x)
				tabs = slices.DeleteFunc(tabs, func(o *tab) bool { return o == x })
			case r.Intn(4) == 0:
				swapTiles(root.of(pick()), root.of(pick()))
			case r.Intn(6) == 0:
				root = arrange(single(root.leaves()), arrangements[r.Intn(4)].id, pick(), blankTab)
				for _, x := range root.all() {
					if x.blank {
						root = without(root, x)
					}
				}
			case root.dir != "" && r.Intn(3) == 0:
				root.resize(r.Intn(len(root.kids)-1), r.Float64()*2-1)
			default:
				root = moveTab(root, pick(), root.of(pick()), sides[r.Intn(5)])
			}
			all := root.all()
			for _, x := range tabs {
				if !slices.Contains(all, x) {
					t.Fatalf("%s is lost in %s", x.info.ID, root.show())
				}
			}
			sum := 0.0
			for _, p := range root.places(0, 0, 1, 1) {
				if p.w <= 0 || p.h <= 0 || p.n.active == nil || !slices.Contains(p.n.tabs, p.n.active) {
					t.Fatalf("a tile of %s cannot be seen", root.show())
				}
				sum += p.w * p.h
			}
			if len(all) != len(tabs) || root != nil && math.Abs(sum-1) > 1e-6 {
				t.Fatalf("%d of %d tabs on %.3f of the window: %s", len(all), len(tabs), sum, root.show())
			}
		}
	}
}
