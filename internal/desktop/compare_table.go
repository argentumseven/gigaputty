package desktop

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/argentumseven/gigaputty/internal/diff"
)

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

// numeral is a small number that ends at the right.
func (c canvas) numeral(x, y, w, h int, col ink, s string) {
	tw, _ := c.measure(s, 11, true, 0)
	c.textFont(x+w-tw, y, tw+3, h, 11, col, s, monospace)
}

const diffLine = 21

func violet(c canvas) ink { return firstInk(c.light(), rgb(0x7036ad), rgb(0xc4a2ff)) }

// A targeted refresh may move the result as earlier lines realign. Resolve
// its new position before folding, then scroll using the displayed rows.
func (x *comparing) revealCommand(side, step int) {
	s := x.sides[side]
	if step <= 0 || step > s.commandCount() {
		return
	}
	start := s.blocks[step-1].first
	for i, pair := range x.list {
		n := numberOn(pair, side)
		if n >= start {
			if s.commandAt(n) == step {
				x.revealPair = i + 1
			}
			return
		}
	}
}

func (x *comparing) fold() {
	x.rows, x.starts = x.rows[:0], x.starts[:0]
	near := make([]bool, len(x.list))
	for i, p := range x.list {
		if !p.Same || x.ignored(p) {
			for j := max(i-2, 0); j < min(i+3, len(near)); j++ {
				near[j] = true
			}
		}
	}
	for i := 0; i < len(x.list); {
		if !near[i] && !x.all {
			end := i + 1
			for end < len(near) && !near[end] {
				end++
			}
			if end-i > 1 && !x.folds[i] {
				x.rows = append(x.rows, diffRow{pair: i, fold: end - i})
				i = end
				continue
			}
			// Expanded blocks must show both originals in unified view
			// even when only their normalized text is identical.
			for j := i; j < end; j++ {
				near[j] = true
			}
		}
		p := x.list[i]
		if !p.Same {
			x.starts = append(x.starts, len(x.rows))
		}
		if x.unified && p.A > 0 && p.B > 0 && (!p.Same || x.ignored(p) || x.lines[0][p.A-1] != x.lines[1][p.B-1]) {
			x.rows = append(x.rows, diffRow{pair: i, single: 1}, diffRow{pair: i, single: 2})
		} else {
			x.rows = append(x.rows, diffRow{pair: i})
		}
		i++
	}
}

func (x *comparing) rowPair(r diffRow) diff.Pair {
	p := x.list[r.pair]
	if r.single == 1 {
		p.B = 0
	}
	if r.single == 2 {
		p.A = 0
	}
	return p
}

func (x *comparing) high(r diffRow) int {
	if r.fold > 0 {
		return 27
	}
	p := x.rowPair(r)
	rows := 1
	for i, n := range [2]int{p.A, p.B} {
		if n == 0 {
			continue
		}
		size := utf8.RuneCountInString(expand(x.lines[i][n-1]))
		rows = max(rows, (size+x.cols-1)/x.cols)
	}
	return rows * diffLine
}

func (x *comparing) table(c canvas) {
	w := c.width() - 10
	c.box(0, 0, w+10, c.height(), 0, c.base)
	tw, _ := c.measure(strings.Repeat("0", 100), 12, true, 0)
	cw := max(1, float64(tw)/100)
	single := x.layout == 2 || x.layout == 0 && w < 660
	num := 48
	if max(len(x.lines[0]), len(x.lines[1])) >= 10000 {
		num = 63
	}
	gutter := num + 19
	width := w / 2
	if single {
		width = w
		gutter += num
	}
	cols := max(8, int(float64(width-gutter-10)/cw))
	if cols != x.cols || single != x.unified {
		x.unified, x.cols = single, cols
		x.fold()
		x.scroll.heights = make([]int, len(x.rows))
		for i, r := range x.rows {
			x.scroll.heights[i] = x.high(r)
		}
	}
	if x.revealPair > 0 {
		for i, r := range x.rows {
			if r.pair+max(1, r.fold) >= x.revealPair {
				x.scroll.center(i)
				break
			}
		}
		x.revealPair = 0
	}
	c.list(&x.scroll, 0, 0, w+10, c.height(), len(x.rows), func(c canvas, i int) int {
		r := x.rows[i]
		h := x.scroll.heights[i]
		if r.fold > 0 {
			over := c.hit("compare-fold"+digits(r.pair), 0, 1, w, h-2, "Show unchanged lines", func() { x.folds[r.pair] = true; x.cols = 0 })
			c.box(0, 1, w, h-2, 0, blend(c.base, c.fg, firstFloat(over, .13, .06)))
			c.icon("chev", w/2-76, 8, 12, c.sub)
			c.small(w/2-54, 0, 150, h, c.sub, thousands(r.fold)+" unchanged")
			return h
		}
		p := x.rowPair(r)
		raw := x.list[r.pair]
		var pieces [2][]diff.Piece
		if !raw.Same && raw.A > 0 && raw.B > 0 {
			a, b := expand(x.lines[0][raw.A-1]), expand(x.lines[1][raw.B-1])
			if len(a)+len(b) < 4096 {
				pieces[0], pieces[1] = diff.Pieces(a, b)
			}
		}
		for side, n := range [2]int{p.A, p.B} {
			at := side * width
			if single {
				at = 0
			}
			if n == 0 {
				if !single {
					c.box(at, 0, width, h, 0, blend(c.base, c.fg, .023))
				}
				continue
			}
			skip := x.sides[side].ignored[n]
			fg, tone, sign := c.fg, c.muted, ""
			selected := x.selection[0] == side && x.selection[1] > 0 && n >= x.selection[1] && n <= x.selection[2]
			switch {
			case skip:
				fg, tone = c.sub, violet(c)
			case !p.Same:
				tone, sign = c.warn, "~"
				if p.B == 0 {
					tone, sign = c.canvasBad(), "−"
				}
				if p.A == 0 {
					tone, sign = c.up, "+"
				}
			}
			shared := single && p.A > 0 && p.B > 0
			if skip || !p.Same {
				c.box(at, 0, width, h, 0, blend(c.base, tone, firstFloat(skip, .08, .15)))
			}
			if selected {
				c.box(at+gutter-3, 0, width-gutter+3, h, 0, blend(c.base, c.accent, .23))
			}
			margin := at
			if single {
				margin = side * num
			}
			id := "compare-line-" + digits(side) + "-" + digits(n)
			hover := c.touch(id, margin, 0, num, h, firstIf(skip, "Restore", "Ignore")+" this line · Right-click for both", touch{
				click: func() { x.cursor = [2]int{side, n}; x.toggle(c.UI, side, n, raw) },
				menu:  func() { x.lineMenu(c.UI, side, n, raw) },
			})
			if hover {
				c.box(margin, 0, num, h, 0, blend(c.base, violet(c), .16))
			}
			if hover || skip {
				c.dot(margin+9, 10, 4, firstInk(skip, violet(c), blend(c.base, violet(c), .55)))
			}
			c.numeral(margin, 0, num-2, diffLine, tone, digits(n))
			if x.cursor == [2]int{side, n} && c.gtx.Focused(x) {
				c.box(margin, 1, 2, h-2, 0, c.accent)
			}
			if shared && side == 1 {
				continue
			}
			c.strong(at+gutter-15, 0, 14, diffLine, tone, sign)
			if x.at >= 0 && x.at < len(x.starts) && x.rows[x.starts[x.at]].pair == r.pair {
				c.box(at+gutter-4, 0, 2, h, 0, c.accent)
			}
			textID := "compare-text-" + digits(side) + "-" + digits(n)
			c.touch(textID, at+gutter-2, 0, width-gutter, h, "", touch{
				cursor: pointer.CursorText,
				click: func() {
					anchor := n
					if c.mods.Contain(key.ModShift) && x.cursor[0] == side && x.cursor[1] > 0 {
						anchor = x.cursor[1]
					}
					x.selection = [3]int{side, min(anchor, n), max(anchor, n)}
					x.cursor = [2]int{side, anchor}
				},
				drag: func() {
					end := n
					if at := c.buttons[textID]; at != nil {
						pos := float32(c.mouse.Y - at.place.Min.Y)
						idx := i
						for pos < 0 && idx > 0 {
							idx--
							pos += float32(x.scroll.heights[idx])
						}
						for idx < len(x.rows)-1 && pos >= float32(x.scroll.heights[idx]) {
							pos -= float32(x.scroll.heights[idx])
							idx++
						}
						for j := min(i, idx); j <= max(i, idx); j++ {
							if x.rows[j].fold != 0 {
								continue
							}
							k := numberOn(x.rowPair(x.rows[j]), side)
							if k > 0 {
								if idx > i {
									end = max(end, k)
								} else {
									end = min(end, k)
								}
							}
						}
					}
					x.selection = [3]int{side, min(n, end), max(n, end)}
					x.cursor = [2]int{side, n}
				},
				menu: func() { x.lineMenu(c.UI, side, n, raw) },
			})
			x.textLine(c, at+gutter, width-gutter-2, cw, fg, tone, expand(x.lines[side][n-1]), pieces[side])
		}
		if !single {
			c.box(width-1, 0, 1, h, 0, c.border)
		}
		return h
	})
}

func (x *comparing) textLine(c canvas, at, w int, cw float64, fg, tone ink, text string, parts []diff.Piece) {
	col := 0
	for _, p := range parts {
		size := utf8.RuneCountInString(p.Text)
		if p.Changed && strings.TrimSpace(p.Text) != "" {
			for from := col; from < col+size; {
				row := from / x.cols
				to := min(col+size, (row+1)*x.cols)
				x0, x1 := float64(from-row*x.cols)*cw, float64(to-row*x.cols)*cw
				c.box(at+int(math.Round(x0))-1, row*diffLine+2, int(math.Round(x1-x0))+2, diffLine-4, 3, blend(c.base, tone, .36))
				from = to
			}
		}
		col += size
	}
	r := []rune(text)
	for row := 0; len(r) > 0; row++ {
		n := min(x.cols, len(r))
		y := row * diffLine
		if c.oy+y+diffLine >= c.seen.Min.Y && c.oy+y < c.seen.Max.Y {
			c.mono(at, y, w, diffLine, fg, string(r[:n]))
		}
		r = r[n:]
	}
}

func (x *comparing) toggle(u *UI, i, n int, p diff.Pair) {
	on := !x.sides[i].ignored[n]
	x.ignore(onlyLine(i, n), on)
	if on && p.A != 0 && p.B != 0 {
		u.toast("Ignored one side. Its counterpart still counts. Right-click a paired line to ignore both.")
	}
}

func (x *comparing) lineMenu(u *UI, side, n int, p diff.Pair) {
	skip := x.sides[side].ignored[n]
	list := []entry{heading(fmt.Sprintf("%s · Line %d", sideNames[side], n)), {name: firstIf(skip, "Restore line", "Ignore line"), color: violet(canvas{UI: u}), run: func() { x.toggle(u, side, n, p) }}}
	if p.A > 0 && p.B > 0 {
		list = append(list, entry{name: firstIf(skip, "Restore both lines", "Ignore both lines"), run: func() { x.ignore(p, !skip) }})
	}
	if step := x.sides[side].commandAt(n); step != 0 && x.canRefresh(u) {
		list = append(list, ruleLine, entry{name: "Refresh command " + digits(step) + "…", icon: "again", run: func() { x.refreshDialog(u, step) }})
	}
	if x.selection[0] == side && x.selection[1] > 0 && n >= x.selection[1] && n <= x.selection[2] {
		list = append(list, ruleLine, entry{name: "Focus selection", icon: "snippet", run: func() { x.setScope("", x.selection) }}, entry{name: "Copy selected lines…", icon: "copy", run: func() { x.copySelection(u) }})
		if !u.security.Strict() {
			list = append(list, entry{name: "Save selected lines as…", icon: "download", run: func() { u.saveOutput("selected lines", x.selectedText()) }})
		}
	}
	if !u.security.Strict() {
		list = append(list, entry{name: "Save this source as…", icon: "download", run: func() { u.saveOutput("source", x.sourceText(side)) }})
	}
	if x.skipped() > 0 {
		list = append(list, ruleLine, entry{name: "Review ignored lines…", run: func() { x.review(u) }})
	}
	u.openMenu(list...)
}

func (x *comparing) selectedText() string {
	i, from, to := x.selection[0], x.selection[1], x.selection[2]
	if from == 0 {
		return ""
	}
	var lines []string
	for _, r := range x.rows {
		if r.fold != 0 {
			continue
		}
		p := x.rowPair(r)
		if n := numberOn(p, i); n >= from && n <= to && !x.ignored(p) {
			lines = append(lines, x.lines[i][n-1])
		}
	}
	return strings.Join(lines, "\n")
}

func (x *comparing) copySelection(u *UI) {
	text := x.selectedText()
	if text == "" {
		u.toast("No visible, non-ignored lines selected")
		return
	}
	x.previewCopy(u, "Copy selected lines", "Folded and ignored lines are excluded.", text)
}

func (x *comparing) review(u *UI) {
	d := u.show("Ignored lines")
	d.width = 760
	type ignoredLine struct{ side, n int }
	var rows []ignoredLine
	for side, s := range x.sides {
		for _, n := range slices.Sorted(maps.Keys(s.ignored)) {
			rows = append(rows, ignoredLine{side, n})
		}
	}
	d.body = func(f *form) {
		f.note("These lines are excluded from matching and copied differences. They stay in the original snapshots.")
		h := min(340, max(36, len(rows)*36))
		f.list(d.k.scroll("review"), f.x, f.next(h), f.w, h, len(rows), func(c canvas, i int) int {
			r := rows[i]
			s := x.sides[r.side]
			c.dot(7, 17, 4, violet(c))
			c.small(20, 0, 124, 35, c.sub, sideNames[r.side]+" · "+digits(r.n))
			text := s.lines[r.n-1]
			if !x.full && s.start > 0 {
				if r.n >= s.start && r.n < s.start+len(s.excerpt) {
					text = s.excerpt[r.n-s.start]
				} else {
					text = "Outside excerpt"
				}
			}
			c.mono(149, 0, f.w-257, 35, c.fg, text)
			c.push("compare-restore"+digits(i), btn{name: "Restore"}, f.w-97, 3, 79, 29, func() {
				x.ignore(onlyLine(r.side, r.n), false)
				rows = slices.Delete(rows, i, i+1)
				if len(rows) == 0 {
					u.finish(d)
				}
			}, false)
			return 36
		})
	}
	d.left = []btn{{name: "Restore all", fn: func() { x.restoreAll(); u.finish(d) }}}
	d.accept = "Done"
}

func (x *comparing) moveCursor(u *UI, name key.Name) {
	if len(x.rows) == 0 {
		return
	}
	side, n := x.cursor[0], x.cursor[1]
	row := -1
	for i, r := range x.rows {
		if n != 0 && r.fold == 0 && numberOn(x.rowPair(r), side) == n {
			row = i
			break
		}
	}
	if name == key.NameSpace && row >= 0 {
		x.toggle(u, side, n, x.list[x.rows[row].pair])
		return
	}
	delta := 1
	if name == key.NameLeftArrow || name == key.NameRightArrow {
		side = firstInt(name == key.NameLeftArrow, 0, 1)
		if row >= 0 {
			row--
		}
	} else if name == key.NameUpArrow {
		delta = -1
		if row < 0 {
			row = len(x.rows)
		}
	}
	for i := row + delta; i >= 0 && i < len(x.rows); i += delta {
		r := x.rows[i]
		if r.fold != 0 {
			continue
		}
		p := x.rowPair(r)
		if numberOn(p, side) == 0 {
			side = 1 - side
		}
		x.cursor = [2]int{side, numberOn(p, side)}
		x.scroll.scrollTo(i)
		return
	}
}
