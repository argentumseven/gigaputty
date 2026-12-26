package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/diff"
)

// Two outputs side by side. It says what differs, and leaves to people what
// that means.

type sample struct{ name, text string }

const mostKept = 20

func many(n int, one, several string) string {
	if n == 1 {
		return "one " + one
	}
	return thousands(n) + " " + several
}

func thousands(n int) string {
	s := digits(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// sampleOf is what a terminal has to compare: what is selected, else what came
// since the last command, else everything.
func (t *tab) sampleOf(what string) *sample {
	if t == nil || t.vt == nil {
		return nil
	}
	at := time.Now().Format("15:04:05")
	named := func(kind string) string { return t.title() + ", " + kind + ", " + at }
	if s := t.selection(); strings.TrimSpace(s) != "" && (what == "" || what == "selection") {
		return &sample{named("the selection"), s}
	}
	if title, text, ok := t.lastOutput(); ok && (what == "" || what == "last") {
		return &sample{named(title), text}
	}
	if what != "" && what != "all" {
		return nil
	}
	if s := t.all(); strings.TrimSpace(s) != "" {
		return &sample{named("everything"), s}
	}
	return nil
}

// keepOutput remembers an output until the program ends. Nothing is written to
// the disk.
func (u *UI) keepOutput(t *tab) {
	s := t.sampleOf("")
	if s == nil {
		u.toast("There is no output yet")
		return
	}
	u.outputs = append([]*sample{s}, u.outputs[:min(len(u.outputs), mostKept-1)]...)
	u.toast("Kept " + many(len(diff.Lines(s.text)), "line", "lines") + " of " + s.name + ". Compare outputs shows later what is different.")
}

type diffRow struct{ pair, fold int } // fold: so many lines from pair on are the same

type comparing struct {
	sides       [2]*sample
	own         []*sample
	few, spaces bool
	pattern     string
	done        string // what the result belongs to
	a, b        []string
	list        []diff.Pair
	rows        []diffRow
	starts      []int // rows in which a difference begins
	open        map[int]bool
	differ      int
	bad         bool
	cols        int
	at          int
}

func (u *UI) compare(a, b *sample, ignore string) {
	x := &comparing{sides: [2]*sample{a, b}, few: true, spaces: a == nil, pattern: ignore, open: map[int]bool{}, at: -1}
	if a == nil && b == nil {
		// The kept one beside what is there now, or two tiles beside each other.
		now := u.current()
		if now != nil && now.vt != nil {
			x.sides[1] = now.sampleOf("")
		}
		if len(u.outputs) > 0 {
			x.sides[0] = u.outputs[0]
		} else {
			for _, l := range u.ws().root.leaves() {
				if t := l.active; t != nil && t != now && t.vt != nil {
					if x.sides[0] = t.sampleOf(""); x.sides[0] != nil {
						break
					}
				}
			}
		}
	}
	d := u.show("Compare outputs")
	d.width, d.big = 1560, true
	d.accept = "Done"
	d.body = func(f *form) { x.draw(f, d) }
}

// expand puts blanks for tabs, as a terminal does.
func expand(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		if r == '\t' {
			w := 8 - n%8
			b.WriteString(strings.Repeat(" ", w))
			n += w
			continue
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func (x *comparing) work() {
	at := fmt.Sprintf("%p %p %t %s", x.sides[0], x.sides[1], x.spaces, x.pattern)
	if at == x.done {
		return
	}
	x.done, x.open, x.at = at, map[int]bool{}, -1
	x.a, x.b, x.list, x.differ = nil, nil, nil, 0
	key, err := diff.Key(x.spaces, x.pattern)
	x.bad = err != nil
	for i, s := range x.sides {
		if s == nil {
			continue
		}
		l := diff.Lines(s.text)
		for k := range l {
			l[k] = expand(l[k])
		}
		if i == 0 {
			x.a = l
		} else {
			x.b = l
		}
	}
	if x.bad || x.sides[0] == nil || x.sides[1] == nil {
		return
	}
	x.list = diff.Compare(x.a, x.b, key)
	for _, p := range x.list {
		if !p.Same {
			x.differ++
		}
	}
}

// fold hides runs of lines that are the same, but for two around each
// difference.
func (x *comparing) fold() {
	x.rows, x.starts = x.rows[:0], x.starts[:0]
	near := make([]bool, len(x.list))
	for i, p := range x.list {
		if !p.Same || !x.few {
			for k := max(0, i-2); k <= min(len(near)-1, i+2); k++ {
				near[k] = true
			}
		}
	}
	for i := 0; i < len(x.list); i++ {
		if !near[i] && !x.open[i] {
			k := i
			for k < len(near) && !near[k] {
				k++
			}
			if k-i > 1 {
				x.rows = append(x.rows, diffRow{i, k - i})
				i = k - 1
				continue
			}
		} else if !near[i] { // opened: all of the run
			for ; i < len(near) && !near[i]; i++ {
				x.rows = append(x.rows, diffRow{pair: i})
			}
			i--
			continue
		}
		if !x.list[i].Same && (i == 0 || x.list[i-1].Same) {
			x.starts = append(x.starts, len(x.rows))
		}
		x.rows = append(x.rows, diffRow{pair: i})
	}
}

const diffLine = 18

func (x *comparing) high(r diffRow) int {
	if r.fold > 0 {
		return 26
	}
	n := 1
	p := x.list[r.pair]
	if p.A > 0 {
		n = max(n, (utf8.RuneCountInString(x.a[p.A-1])+x.cols-1)/x.cols)
	}
	if p.B > 0 {
		n = max(n, (utf8.RuneCountInString(x.b[p.B-1])+x.cols-1)/x.cols)
	}
	return n * diffLine
}

func (x *comparing) sources(u *UI, now *sample) (opts []option, put map[string]func(done func(*sample))) {
	put = map[string]func(func(*sample)){}
	add := func(id, name string, fn func(func(*sample))) {
		opts = append(opts, option{value: id, name: name})
		put[id] = fn
	}
	var seen []*sample
	for _, s := range slices.Concat(u.outputs, x.own, x.sides[:]) {
		if s != nil && !slices.Contains(seen, s) {
			seen = append(seen, s)
			add(fmt.Sprintf("%p", s), s.name, func(done func(*sample)) { done(s) })
		}
	}
	for _, sp := range u.spaces {
		for _, l := range sp.root.leaves() {
			for _, t := range l.tabs {
				if t.vt == nil || t.blank {
					continue
				}
				from := func(what string) func(func(*sample)) {
					return func(done func(*sample)) { done(t.sampleOf(what)) }
				}
				if t.selected {
					add(t.info.ID+"selection", t.title()+": the selection", from("selection"))
				}
				if title, _, ok := t.lastOutput(); ok {
					add(t.info.ID+"last", t.title()+": "+title, from("last"))
				}
				add(t.info.ID+"all", t.title()+": everything", from("all"))
			}
		}
	}
	add("clipboard", "The clipboard", func(done func(*sample)) {
		u.read(func(s string) {
			s, _, _ = cleanText(s)
			if strings.TrimSpace(s) == "" {
				u.toast("The clipboard holds no text")
				return
			}
			done(&sample{"The clipboard, " + time.Now().Format("15:04:05"), s})
		})
	})
	add("file", "A file…", func(done func(*sample)) {
		fetch(u, func() (app.TextFile, error) { return u.a.OpenText("A text to compare") }, func(f app.TextFile) {
			if f.Name != "" {
				s, _, _ := cleanText(f.Text)
				done(&sample{f.Name, s})
			}
		})
	})
	return opts, put
}

func (x *comparing) draw(f *form, d *dialog) {
	u := f.UI
	y := f.next(53)
	half := (f.w - 72) / 2
	for i, name := range []string{"Left", "Right"} {
		at := f.x + i*(half+72)
		f.small(at, y, half, 18, f.sub, name)
		now := ""
		if x.sides[i] != nil {
			now = fmt.Sprintf("%p", x.sides[i])
		}
		opts, put := x.sources(u, x.sides[i])
		if now == "" {
			opts = append([]option{{name: "Choose…"}}, opts...)
		}
		f.dropdown(name, at, y+22, half, now, opts, func(v string) {
			if put[v] == nil {
				return
			}
			put[v](func(s *sample) {
				if s == nil {
					u.toast("There is nothing to compare there")
					return
				}
				x.own = append(x.own, s)
				x.sides[i] = s
				u.wake()
			})
		})
	}
	f.press(btn{name: "Swap", tip: "Change the two sides", fn: func() { x.sides[0], x.sides[1] = x.sides[1], x.sides[0] }}, f.x+half+8, y+22, 56, 31)
	x.work()

	y = f.next(31)
	at := f.x
	for _, s := range []struct {
		name string
		on   *bool
	}{{"Only differences", &x.few}, {"Ignore spacing", &x.spaces}} {
		w := f.textW(s.name)
		f.hit(f.id(s.name), at, y, w+42, 31, "", func() { *s.on = !*s.on })
		f.drawSwitch(at, y+6, *s.on)
		f.text1(at+41, y, w+6, 31, f.fg, s.name)
		at += w + 63
	}
	say, col := "", f.fg
	switch {
	case x.bad:
		say, col = "This is no pattern", f.warn
	case x.sides[0] == nil || x.sides[1] == nil:
	case x.differ == 0:
		say = "No differences"
	default:
		say = capital(many(x.differ, "line differs", "lines differ"))
	}
	right := f.x + f.w
	step := func(by int) {
		if n := len(x.starts); n > 0 {
			x.at = firstInt(x.at < 0 && by < 0, n-1, ((x.at+by)%n+n)%n)
			f.k.scroll("diff").center(x.starts[x.at])
		}
	}
	f.press(btn{icon: "chev", tip: "The next difference", off: x.differ == 0, fn: func() { step(1) }}, right-29, y+1, 29, 29)
	f.press(btn{icon: "chevu", tip: "The difference before", off: x.differ == 0, fn: func() { step(-1) }}, right-62, y+1, 29, 29)
	sw := f.textW(say) + 4
	f.strong(right-74-sw, y, sw, 31, col, say)
	b := f.bind(&x.pattern, false, opt{})
	f.field(b.ed, at, y, max(120, right-74-sw-14-at), 31, opt{mono: true, hint: "Ignore a pattern, such as uptime is .*"})
	f.sync(b, &x.pattern)

	h := f.rest(200)
	y = f.next(h)
	f.outline(f.x, y, f.w, h, min(f.radius, 7), f.base, f.border)
	empty := ""
	switch {
	case x.sides[0] == nil || x.sides[1] == nil:
		empty = "Choose two outputs. Right click in a terminal and Keep the last output to compare remembers one, for a look before and after a change."
	case len(x.a) == 0 && len(x.b) == 0:
		empty = "Both are empty."
	case x.differ == 0 && !x.bad && x.few:
		if n := max(len(x.a), len(x.b)); n > 0 {
			empty = plural(n, "The line is the same", "lines are the same") + firstIf(x.spaces || x.pattern != "", ", apart from what is ignored.", ".")
		}
	}
	if empty != "" {
		f.para(f.x+14, y+14, f.w-28, 13, f.sub, empty, false)
	} else if !x.bad {
		f.area1(f.x+1, y+1, f.w-2, h-2, x.table(f.k))
	}
	d.left = nil
	if len(u.outputs) > 0 {
		d.left = []btn{{name: "Forget the kept outputs", tip: "The last " + digits(mostKept) + " are in memory until the program ends", fn: func() {
			u.outputs = nil
			u.toast("The kept outputs are forgotten")
		}}}
	}
	d.foot = []btn{{name: "Copy the differences", off: x.differ == 0, fn: func() {
		u.copy(diff.Report(x.a, x.b, x.list, x.sides[0].name, x.sides[1].name))
	}}}
}

func (x *comparing) table(k *keep) func(canvas) {
	return func(c canvas) {
		const num, pad = 46, 8
		w := c.width() - 10
		tw, _ := c.measure(strings.Repeat("0", 100), 12, true, 0)
		cw := float64(tw) / 100
		half := w / 2
		cols := max(10, int(float64(half-num-2*pad)/cw))
		was := len(x.rows)
		if x.cols != cols {
			x.cols, was = cols, -1
		}
		x.fold()
		s := k.scroll("diff")
		if was != len(x.rows) || len(s.heights) != len(x.rows) {
			// All heights are known, so that a jump goes to the right place.
			s.heights = make([]int, len(x.rows))
			for i, r := range x.rows {
				s.heights[i] = x.high(r)
			}
		}
		c.list(s, 0, 0, w+10, c.height(), len(x.rows), func(c canvas, i int) int {
			r := x.rows[i]
			h := x.high(r)
			if r.fold > 0 {
				id := k.id + "fold" + digits(r.pair)
				bg := blend(c.base, c.fg, .05)
				if c.hit(id, 0, 1, w+10, h-2, "", func() { x.open[r.pair] = true }) {
					bg = blend(c.base, c.fg, .1)
				}
				c.box(0, 1, w+10, h-2, 0, bg)
				c.small(num+pad, 0, w-num, h, c.sub, thousands(r.fold)+" lines are the same")
				c.icon("chev", num-18, 8, 10, c.sub)
				return h
			}
			p := x.list[r.pair]
			var left, right []diff.Piece
			if p.A > 0 && p.B > 0 && !p.Same {
				left, right = diff.Pieces(x.a[p.A-1], x.b[p.B-1])
			}
			c.halfLine(0, half, h, num, pad, cw, cols, p.A, x.a, p.Same, left)
			c.halfLine(half, w-half+10, h, num, pad, cw, cols, p.B, x.b, p.Same, right)
			c.box(half-1, 0, 1, h, 0, c.border)
			return h
		})
	}
}

// side draws one half of a line, broken where it is longer than its place.
func (c canvas) halfLine(at, w, h, num, pad int, cw float64, cols, n int, lines []string, same bool, parts []diff.Piece) {
	if !same {
		c.box(at, 0, w, h, 0, firstInk(n > 0, blend(c.base, c.warn, .1), blend(c.base, c.fg, .035)))
	}
	if n == 0 {
		return
	}
	c.numeral(at, 0, num-6, diffLine, c.muted, digits(n))
	col := 0
	for _, p := range parts {
		l := utf8.RuneCountInString(p.Text)
		if p.Changed && strings.TrimSpace(p.Text) != "" {
			for from := col; from < col+l; {
				row := from / cols
				to := min(col+l, (row+1)*cols)
				x0, x1 := float64(from-row*cols)*cw, float64(to-row*cols)*cw
				c.box(at+num+pad+int(math.Round(x0))-1, row*diffLine+1, int(math.Round(x1-x0))+2, diffLine-2, 3, blend(c.base, c.warn, .36))
				from = to
			}
		}
		col += l
	}
	r := []rune(lines[n-1])
	for row := 0; len(r) > 0; row++ {
		k := min(cols, len(r))
		c.mono(at+num+pad, row*diffLine, w-num-pad, diffLine, c.fg, string(r[:k]))
		r = r[k:]
	}
}

// numeral is a small number that ends at the right.
func (c canvas) numeral(x, y, w, h int, col ink, s string) {
	tw, _ := c.measure(s, 11, true, 0)
	c.textFont(x+w-tw, y, tw+3, h, 11, col, s, monospace)
}
