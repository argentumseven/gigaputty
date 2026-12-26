package desktop

import (
	"math"
	"slices"
)

// The tiling tree of a workspace. A split has kids, a tile has a stack of
// tabs of which one is in front.
type node struct {
	id     string
	dir    string // row or col of a split
	kids   []*node
	sizes  []float64
	tabs   []*tab
	active *tab
}

const (
	sideLeft   = "left"
	sideRight  = "right"
	sideUp     = "up"
	sideDown   = "down"
	sideCenter = "center"
	sideSwap   = "swap"
)

type space struct {
	name  string
	root  *node
	focus *tab
	full  bool // the focused tile fills the workspace
}

var tiles int

func tile(tabs ...*tab) *node {
	tiles++
	n := &node{id: "t" + digits(tiles), tabs: tabs}
	if len(tabs) > 0 {
		n.active = tabs[0]
	}
	return n
}

func (n *node) leaves() []*node {
	if n == nil {
		return nil
	}
	if n.dir == "" {
		return []*node{n}
	}
	var out []*node
	for _, k := range n.kids {
		out = append(out, k.leaves()...)
	}
	return out
}

func (n *node) all() []*tab {
	var out []*tab
	for _, l := range n.leaves() {
		out = append(out, l.tabs...)
	}
	return out
}

// of finds the tile of a tab.
func (n *node) of(t *tab) *node {
	for _, l := range n.leaves() {
		if t != nil && slices.Contains(l.tabs, t) {
			return l
		}
	}
	return nil
}

func even(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = 1 / float64(n)
	}
	return out
}

func line(dir string, kids []*node) *node {
	if len(kids) == 1 {
		return kids[0]
	}
	return &node{dir: dir, kids: kids, sizes: even(len(kids))}
}

// tidy removes empty tiles and needless splits.
func tidy(n *node) *node {
	if n == nil || n.dir == "" {
		if n != nil && len(n.tabs) == 0 {
			return nil
		}
		return n
	}
	var kids []*node
	var sizes []float64
	var sum float64
	for i, k := range n.kids {
		size := n.sizes[i]
		if k = tidy(k); k == nil {
			continue
		}
		if k.dir == n.dir {
			for j, x := range k.kids {
				kids, sizes = append(kids, x), append(sizes, size*k.sizes[j])
			}
		} else {
			kids, sizes = append(kids, k), append(sizes, size)
		}
		sum += size
	}
	switch len(kids) {
	case 0:
		return nil
	case 1:
		return kids[0]
	}
	for i := range sizes {
		sizes[i] /= sum
	}
	n.kids, n.sizes = kids, sizes
	return n
}

func (n *node) swapIn(old, by *node) *node {
	if n == old {
		return by
	}
	for i, k := range n.kids {
		n.kids[i] = k.swapIn(old, by)
	}
	return n
}

// insert puts a tab into a tile, or into a new one next to it.
func insert(root *node, t *tab, at *node, side string) *node {
	if root == nil {
		return tile(t)
	}
	all := root.leaves()
	if !slices.Contains(all, at) {
		at = all[len(all)-1]
	}
	if side == sideCenter || side == "" {
		at.tabs = slices.Insert(at.tabs, slices.Index(at.tabs, at.active)+1, t)
		at.active = t
		return root
	}
	fresh := tile(t)
	pair := []*node{at, fresh}
	if side == sideLeft || side == sideUp {
		pair = []*node{fresh, at}
	}
	dir := "row"
	if side == sideUp || side == sideDown {
		dir = "col"
	}
	return tidy(root.swapIn(at, &node{dir: dir, kids: pair, sizes: even(2)}))
}

func without(root *node, t *tab) *node {
	l := root.of(t)
	if l == nil {
		return root
	}
	i := slices.Index(l.tabs, t)
	l.tabs = slices.Delete(l.tabs, i, i+1)
	if l.active == t {
		l.active = nil
		if len(l.tabs) > 0 {
			l.active = l.tabs[min(i, len(l.tabs)-1)]
		}
	}
	return tidy(root)
}

func moveTab(root *node, t *tab, to *node, side string) *node {
	from := root.of(t)
	if from == nil || from == to && (side == sideCenter || len(from.tabs) == 1) {
		return root
	}
	return insert(without(root, t), t, to, side)
}

func swapTiles(a, b *node) {
	if a != nil && b != nil {
		a.id, b.id = b.id, a.id
		a.tabs, b.tabs = b.tabs, a.tabs
		a.active, b.active = b.active, a.active
	}
}

type place struct {
	n          *node
	x, y, w, h float64
}

func (n *node) places(x, y, w, h float64) []place {
	if n == nil {
		return nil
	}
	if n.dir == "" {
		return []place{{n, x, y, w, h}}
	}
	var out []place
	at := 0.0
	for i, k := range n.kids {
		s := n.sizes[i]
		if n.dir == "row" {
			out = append(out, k.places(x+at*w, y, w*s, h)...)
		} else {
			out = append(out, k.places(x, y+at*h, w, h*s)...)
		}
		at += s
	}
	return out
}

// beside is the tile next to another one, the one with the longest common edge.
func (n *node) beside(l *node, side string) *node {
	all := n.places(0, 0, 1, 1)
	i := slices.IndexFunc(all, func(p place) bool { return p.n == l })
	if i < 0 {
		return nil
	}
	a := all[i]
	const e = 1e-6
	near := func(x, y float64) bool { return math.Abs(x-y) < e }
	var best *node
	most := 0.0
	for _, b := range all {
		var touches bool
		common := min(a.y+a.h, b.y+b.h) - max(a.y, b.y)
		switch side {
		case sideLeft:
			touches = near(b.x+b.w, a.x)
		case sideRight:
			touches = near(a.x+a.w, b.x)
		case sideUp, sideDown:
			touches = near(b.y+b.h, a.y)
			if side == sideDown {
				touches = near(a.y+a.h, b.y)
			}
			common = min(a.x+a.w, b.x+b.w) - max(a.x, b.x)
		}
		if touches && b.n != l && common > most+e {
			best, most = b.n, common
		}
	}
	return best
}

// Tiles that the picture of an arrangement shows at least.
var arrangements = []struct {
	id    string
	least int
}{{"cols", 2}, {"main", 3}, {"left", 3}, {"grid", 4}}

func lay(list []*node, how string) *node {
	switch how {
	case "cols":
		return line("row", list)
	case "grid":
		cols := int(math.Ceil(math.Sqrt(float64(len(list)))))
		var rows []*node
		for part := range slices.Chunk(list, cols) {
			rows = append(rows, line("row", slices.Clone(part)))
		}
		return line("col", rows)
	case "main":
		return tidy(&node{dir: "col", kids: []*node{list[0], line("row", slices.Clone(list[1:]))}, sizes: []float64{.64, .36}})
	}
	return tidy(&node{dir: "row", kids: []*node{list[0], line("col", slices.Clone(list[1:]))}, sizes: []float64{.6, .4}})
}

// spread gives tabs that were opened together the same room. Many share four
// tiles, in their order.
func spread(tabs []*tab) *node {
	n := len(tabs)
	if n > 6 {
		n = 4
	}
	each := (len(tabs) + n - 1) / n
	var list []*node
	for part := range slices.Chunk(tabs, each) {
		list = append(list, tile(slices.Clone(part)...))
	}
	how := "grid"
	if len(list) < 4 {
		how = "cols"
	}
	return lay(list, how)
}

func withoutBlank(root *node) *node {
	for _, t := range root.all() {
		if t.blank {
			root = without(root, t)
		}
	}
	return root
}

// arrange lays out all tiles anew. The focused one gets the large place where
// there is one, otherwise they keep their order. A lone stack of tabs is spread
// out. Empty tiles fill up what the picture shows.
func arrange(root *node, how string, focus *tab, empty func() *tab) *node {
	root = withoutBlank(root)
	var list []*node
	if root != nil && root.dir == "" {
		for _, t := range root.tabs {
			list = append(list, tile(t))
		}
	} else {
		list = root.leaves()
	}
	if i := slices.IndexFunc(list, func(l *node) bool { return slices.Contains(l.tabs, focus) }); i > 0 && (how == "main" || how == "left") {
		lead := list[i]
		list = slices.Insert(slices.Delete(slices.Clone(list), i, i+1), 0, lead)
	}
	for _, a := range arrangements {
		for a.id == how && len(list) < a.least {
			list = append(list, tile(empty()))
		}
	}
	return lay(list, how)
}

func (n *node) shape() string {
	if n.dir == "" {
		return "."
	}
	s := n.dir + "("
	for _, k := range n.kids {
		s += k.shape()
	}
	return s + ")"
}

// arrangement is what the tiles look like now, if it is one of ours.
func (n *node) arrangement() string {
	all := len(n.leaves())
	for _, a := range arrangements {
		if all < a.least {
			continue
		}
		copies := make([]*node, all)
		for i := range copies {
			copies[i] = &node{tabs: []*tab{{}}}
		}
		if lay(copies, a.id).shape() == n.shape() {
			return a.id
		}
	}
	return ""
}

// resize moves the border after kid i.
func (n *node) resize(i int, delta float64) {
	// Two that are small already share what they have. Neither ever vanishes.
	least := min(.08, (n.sizes[i]+n.sizes[i+1])/2)
	d := max(least-n.sizes[i], min(n.sizes[i+1]-least, delta))
	n.sizes[i] += d
	n.sizes[i+1] -= d
}
