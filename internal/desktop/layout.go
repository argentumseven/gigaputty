package desktop

import (
	"image"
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
	sideBar    = "bar"   // into the bar above the tiles
	sideOrder  = "order" // to another place in that bar
)

type space struct {
	name  string
	root  *node
	focus *tab
	full  bool    // the focused tile fills the workspace
	wait  []*node // tiles without a place, the bar above the others lists them
}

// tiles are all of a workspace, those with a place first.
func (w *space) tiles() []*node { return append(w.root.leaves(), w.wait...) }

func (w *space) all() []*tab {
	var out []*tab
	for _, l := range w.tiles() {
		out = append(out, l.tabs...)
	}
	return out
}

// of finds the tile of a tab, also one that waits.
func (w *space) of(t *tab) *node {
	for _, l := range w.tiles() {
		if t != nil && slices.Contains(l.tabs, t) {
			return l
		}
	}
	return nil
}

// ordered are the tabs in the order of the bar: as they were opened, or as
// they were put there.
func (w *space) ordered() []*tab {
	out := w.all()
	slices.SortStableFunc(out, func(a, b *tab) int { return a.order - b.order })
	return out
}

// inOrder are tiles with one session each, for a layout. While there is a bar
// they come in its order, else as they are on screen.
func (w *space) inOrder() []*node {
	list := single(w.tiles())
	if w.hides() {
		slices.SortStableFunc(list, func(a, b *node) int { return a.active.order - b.active.order })
	}
	return list
}

// hides tells whether something of the workspace is not to be seen.
func (w *space) hides() bool { return len(w.wait) > 0 || w.full && len(w.root.leaves()) > 1 }

// aside lets a tile wait that has lost its place. Empty ones are not kept.
func (w *space) aside(l *node) {
	l.tabs = slices.DeleteFunc(l.tabs, func(t *tab) bool { return t.blank })
	if len(l.tabs) == 0 {
		return
	}
	if !slices.Contains(l.tabs, l.active) {
		l.active = l.tabs[0]
	}
	w.wait = append(w.wait, l)
}

// show gives a waiting tile the place of the one with the keys, which waits
// instead.
func (w *space) show(l *node) {
	w.wait = slices.DeleteFunc(w.wait, func(o *node) bool { return o == l })
	old := w.root.of(w.focus)
	if old == nil && w.root != nil {
		old = w.root.leaves()[0]
	}
	if old == nil {
		w.root = l
	} else {
		w.root = w.root.swapIn(old, l)
		w.aside(old)
	}
	w.focus = l.active
	w.full = w.full && len(w.root.leaves()) > 1
}

// nearest is the tile that is next to a tab in the bar.
func nearest(list []*node, t *tab) *node {
	var best *node
	far := 0
	for _, l := range list {
		d := 2 * (l.active.order - t.order)
		if d < 0 {
			d = 1 - d // rather the one behind it
		}
		if best == nil || d < far {
			best, far = l, d
		}
	}
	return best
}

// hide takes the place of a tile away.
func (w *space) hide(l *node) {
	if len(w.root.leaves()) < 2 {
		if n := nearest(w.wait, l.active); n != nil {
			w.show(n)
		}
		return
	}
	gone := *l
	l.tabs = nil
	w.root = tidy(w.root)
	w.aside(&gone)
	if slices.Contains(gone.tabs, w.focus) || w.focus == nil {
		w.focus = w.root.leaves()[0].active
	}
	w.full = w.full && len(w.root.leaves()) > 1
}

// settle ends that one tile fills the workspace, and leaves on screen what is
// on screen: the others wait.
func (w *space) settle() {
	if !w.full {
		return
	}
	w.full = false
	if l := w.root.of(w.focus); l != nil {
		for _, o := range w.root.leaves() {
			if o != l {
				w.aside(o)
			}
		}
		w.root = l
	}
}

// take removes a tab. Its place goes to one that waits.
func (w *space) take(t *tab) {
	l := w.of(t)
	if l == nil {
		return
	}
	if i := slices.Index(w.wait, l); i >= 0 {
		if without(l, t) == nil {
			w.wait = slices.Delete(w.wait, i, i+1)
		}
		return
	}
	next := nearest(w.wait, t)
	if len(l.tabs) == 1 && next != nil && (!t.blank || w.root == l) {
		w.wait = slices.DeleteFunc(w.wait, func(o *node) bool { return o == next })
		w.root = w.root.swapIn(l, next)
		l = next
	} else {
		w.root = without(w.root, t)
	}
	if w.focus == t {
		w.focus = nil
		if leaves := w.root.leaves(); slices.Contains(leaves, l) {
			w.focus = l.active
		} else if w.full {
			w.focus = nearest(leaves, t).active
		} else if len(leaves) > 0 {
			w.focus = leaves[0].active
		}
	}
	w.full = w.full && len(w.root.leaves()) > 1
}

// move puts a tab next to a tile or into it.
func (w *space) move(t *tab, to *node, side string) {
	if from := w.of(t); from == nil || from == to && (side == sideCenter || len(from.tabs) == 1) {
		return
	}
	if side != sideCenter {
		w.settle()
	}
	from := w.of(t)
	if i := slices.Index(w.wait, from); i >= 0 {
		if without(from, t) == nil {
			w.wait = slices.Delete(w.wait, i, i+1)
		}
		w.root = insert(w.root, t, to, side)
	} else {
		w.root = moveTab(w.root, t, to, side)
	}
	w.full = w.full && len(w.root.leaves()) > 1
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
	if side == sideCenter {
		at.tabs = slices.Insert(at.tabs, slices.Index(at.tabs, at.active)+1, t)
		at.active = t
		return root
	}
	return beside(root, tile(t), at, side)
}

// beside splits a tile for another one.
func beside(root, fresh, at *node, side string) *node {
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

// A tile that is smaller than this is of no use for work, and smaller than that
// it says nothing at all.
var usable, smallest = image.Pt(380, 190), image.Pt(230, 120)

// room finds the tile to split for one more, and the side: where most of a
// terminal of 80 by 24 fits, then where most is free, then at the one with the
// keys. Without room for two usable tiles there is none.
func (n *node) room(area image.Point, at *node) (best *node, side string) {
	var most, free, shape float64
	for _, p := range n.places(0, 0, float64(area.X), float64(area.Y)) {
		for _, s := range []string{sideRight, sideDown} {
			w, h := p.w/2, p.h
			if s == sideDown {
				w, h = p.w, p.h/2
			}
			if w < float64(usable.X) || h < float64(usable.Y) {
				continue
			}
			fits, size, odd := min(w/640, 1)*min(h/440, 1), w*h, math.Abs(math.Log(w/h/1.6))
			const e = .01
			better := best == nil || fits > most+e
			if !better && fits > most-e {
				better = size > free*(1+e) || size > free*(1-e) && (p.n == at && best != at || (p.n == at || best != at) && odd < shape-e)
			}
			if better {
				best, side, most, free, shape = p.n, s, fits, size, odd
			}
		}
	}
	return best, side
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

// stand makes tiles that only stand for others.
func stand(n int) []*node {
	out := make([]*node, n)
	for i := range out {
		out[i] = &node{tabs: []*tab{{}}}
	}
	return out
}

// howMany of n tiles an arrangement can have, so that none is smaller than
// least.
func howMany(n int, how string, area, least image.Point) int {
	few := 1
	for _, a := range arrangements {
		if a.id == how {
			few = a.least
		}
	}
	for ; n > few; n-- {
		if !slices.ContainsFunc(lay(stand(n), how).places(0, 0, float64(area.X), float64(area.Y)), func(p place) bool {
			return p.w < float64(least.X) || p.h < float64(least.Y)
		}) {
			break
		}
	}
	return n
}

// single gives every tab a tile of its own. Empty ones are left out.
func single(list []*node) []*node {
	var out []*node
	for _, l := range list {
		for _, t := range l.tabs {
			switch {
			case t.blank:
			case len(l.tabs) == 1:
				out = append(out, l)
			default:
				out = append(out, tile(t))
			}
		}
	}
	return out
}

// arrange lays out tiles anew. The focused one gets the large place where there
// is one, otherwise they keep their order. Empty tiles fill up what the picture
// shows.
func arrange(list []*node, how string, focus *tab, empty func() *tab) *node {
	list = slices.Clone(list)
	if i := slices.IndexFunc(list, func(l *node) bool { return slices.Contains(l.tabs, focus) }); i > 0 && (how == "main" || how == "left") {
		lead := list[i]
		list = slices.Insert(slices.Delete(list, i, i+1), 0, lead)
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
		if lay(stand(all), a.id).shape() == n.shape() {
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
