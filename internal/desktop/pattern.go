package desktop

import (
	"image"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/rx"
)

// The pattern editor shows a regular expression as bubbles that can be
// clicked, changed and moved, and as text for those who prefer that.

var bubbleTones = []string{"info", "good", "warn", "keyword", "address", "user", "route"}

// tone is a color of the highlighting rules as this window shows it.
func (u *UI) tone(name string) ink {
	for _, p := range u.rules.Palette {
		if p.Name == name {
			return hex(firstIf(u.state.Settings.Appearance == "light", p.Light, p.Dark), u.sub)
		}
	}
	return hex(name, u.sub)
}

func (u *UI) bubbleTone(i int) ink { return u.tone(bubbleTones[i%len(bubbleTones)]) }

type patternEditor struct {
	text  bool
	path  [][2]int // the groups that were opened: piece and choice
	sel   int
	count string
	at    string // what count belongs to
	last  [2]int // line and end of the last word that was added
	begun bool
}

// parsePattern takes a pattern apart. a|b at the top is one bubble with two
// choices.
func parsePattern(s string) (rx.Pattern, error) {
	p, err := rx.Parse(s)
	if err != nil {
		return nil, err
	}
	if _, err := rx.Compile(s, false); err != nil {
		return nil, err
	}
	if len(p) > 1 {
		p = rx.Row([]rx.Piece{{Kind: "group", Open: "(?:", Alts: p}})
	}
	return p, nil
}

// patternWords is a pattern in a few words, for a bubble of a macro.
func patternWords(s string) string {
	p, err := parsePattern(s)
	if err != nil {
		return s
	}
	list := p[0]
	var kept []rx.Piece
	for _, x := range list {
		if x.Name() != "" {
			kept = append(kept, x)
		}
	}
	if len(list) > 3 && len(kept) > 0 {
		list = kept
	}
	var l []string
	for _, x := range list {
		name, inner, _ := x.Unwrap()
		label, _ := inner.Words()
		if name != "" && inner.Name() == "" {
			label += " as " + name
		}
		l = append(l, label)
	}
	out := []rune(first(strings.Join(l, " "), "nothing"))
	if len(out) > 60 {
		return string(out[:58]) + "…"
	}
	return string(out)
}

// inline is a field without a name above it, for a value of the program.
func (f *form) inline(id string, x, y, w, h int, value string, o opt, change func(string)) {
	p := f.k.ptr("in:" + id)
	b := f.k.eds[p]
	if b == nil || *p != value && !f.gtx.Focused(b.ed) {
		*p = value
	}
	auto := f.k.auto
	b = f.bind(p, false, o)
	f.k.auto = auto
	f.field(b.ed, x, y, w, h, o)
	before := *p
	f.sync(b, p)
	if v := *p; v != before {
		f.later(func() { change(v) })
	}
}

// flow puts things of a height next to each other and into more lines where
// needed. It returns where each one goes.
func (f *form) flow(h, gap int, widths []int) []image.Point {
	y := f.next(h)
	x := f.x
	out := make([]image.Point, len(widths))
	for i, w := range widths {
		if x > f.x && x+w > f.x+f.w {
			x = f.x
			y += h + gap
			f.y = y + h
		}
		out[i] = image.Pt(x, y)
		x += w + gap
	}
	return out
}

var choosable = []string{"(", "(?:", "(?=", "(?!", "(?<=", "(?<!"}
var notWord = regexp.MustCompile(`\W`)
var countRe = regexp.MustCompile(`^(\d{1,4})(-(\d{0,4}))?$`)

// pattern edits an expression. names offers to keep a part under a name.
func (f *form) pattern(e *patternEditor, label string, value *string, names bool) {
	source := *value
	whole, err := parsePattern(source)
	set := func(s string) { *value = s }

	// Walk into the groups that were opened.
	chain := [][]rx.Piece{nil}
	if err == nil {
		chain[0] = whole[0]
	}
	var trail []string
	for _, step := range e.path {
		l := chain[len(chain)-1]
		if step[0] >= len(l) || l[step[0]].Kind != "group" || step[1] >= len(l[step[0]].Alts) {
			break
		}
		p := l[step[0]]
		chain = append(chain, p.Alts[step[1]])
		w, _ := p.Words()
		trail = append(trail, w)
	}
	depth := len(chain) - 1
	e.path = e.path[:depth]
	list := chain[depth]
	at := min(e.sel, len(list)-1)
	put := func(l []rx.Piece, sel int) {
		done := slices.Clone(l)
		for d := depth - 1; d >= 0; d-- {
			step := e.path[d]
			outer := slices.Clone(chain[d])
			outer[step[0]].Alts = slices.Clone(outer[step[0]].Alts)
			outer[step[0]].Alts[step[1]] = done
			done = outer
		}
		out := rx.Row(done)
		// Choices alone at the top go back to a|b without brackets.
		if was, _ := rx.Parse(source); len(was) > 1 && len(done) == 1 && done[0].Kind == "group" && done[0].Open == "(?:" && done[0].Q == "" {
			out = done[0].Alts
		}
		set(out.String())
		e.sel = max(0, sel)
	}
	replace := func(i int, with ...rx.Piece) []rx.Piece {
		return slices.Concat(list[:i], with, list[i+1:])
	}
	move := func(a, b int) {
		if a < 0 || b < 0 || a >= len(list) || b >= len(list) || a == b {
			return
		}
		l := slices.Clone(list)
		p := l[a]
		l = slices.Insert(slices.Delete(l, a, a+1), b, p)
		put(l, b)
	}

	// The first line: name, what can be done with the chosen bubble, and the
	// way it is shown.
	y := f.next(31)
	show := firstIf(e.text || err != nil, "text", "bubbles")
	modes := options("bubbles", "Bubbles", "text", "Regex text")
	segW := f.textW("Bubbles") + f.textW("Regex text") + 50
	was := show
	f.segAt("Show the pattern as", f.x+f.w-segW, y, 0, &show, modes)
	f.later(func() {
		if show != was {
			e.text, e.path, e.sel = show == "text", nil, 0
		}
	})
	f.small(f.x, y, 140, 31, f.sub, label)
	if err == nil && !e.text && at >= 0 {
		x := f.x + f.w - segW - 10
		for _, b := range []btn{{name: "Remove", fn: func() { put(replace(at), at-1) }}, {name: "→", tip: "Move it right", off: at == len(list)-1, fn: func() { move(at, at+1) }}, {name: "←", tip: "Move it left", off: at == 0, fn: func() { move(at, at-1) }}} {
			w := f.widthOf(b)
			x -= w
			f.press(b, x, y+1, w, 29)
			x -= 6
		}
	}
	if err != nil || e.text {
		y := f.next(38)
		f.inline("regex:"+label, f.x, y, f.w, 38, source, opt{mono: true}, func(s string) { set(s); e.text, e.sel, e.path = true, 0, nil })
		if err != nil {
			f.fails(sentence(strings.TrimPrefix(err.Error(), "error parsing regexp: ")))
		} else {
			f.note("Becomes bubbles as you type.")
		}
	} else {
		if depth > 0 {
			f.row(fix(90, func(f *form) {
				f.button(btn{name: "← Back", fn: func() { e.sel = e.path[depth-1][0]; e.path = e.path[:depth-1] }})
			}), flex(1, 60, func(f *form) {
				f.small(f.x, f.next(29), f.w, 29, f.sub, "Inside "+strings.Join(trail, ", "))
			}))
		}
		f.bubbles(e, list, at, put, move)
		if at >= 0 {
			f.piece(e, list, at, depth, names, put)
		}
	}
	insert := func(src string) {
		e.text = false
		more, _ := rx.Parse(src)
		put(slices.Concat(list[:at+1], more[0], list[at+1:]), at+1)
	}
	for _, group := range []string{"Common", "Network", "More", "Position"} {
		f.row(fix(56, func(f *form) { f.small(f.x, f.next(26), f.w, 26, f.sub, group) }), flex(1, 100, func(f *form) {
			var own []rx.Choice
			var widths []int
			for _, c := range rx.Choices() {
				if c.Group == group {
					own = append(own, c)
					w, _ := f.measure(c.Label, 13, false, 0)
					widths = append(widths, w+20)
				}
			}
			for i, p := range f.flow(26, 6, widths) {
				b := btn{name: own[i].Label, off: err != nil, fn: func() { insert(own[i].Src) }}
				f.press(b, p.X, p.Y, widths[i], 26)
			}
		}))
		f.gap = 7
	}
	f.gap = 14
}

// bubbles draws the pieces in a row.
func (f *form) bubbles(e *patternEditor, list []rx.Piece, at int, put func([]rx.Piece, int), move func(a, b int)) {
	type face struct{ name, label, note string }
	faces := make([]face, len(list))
	widths := make([]int, len(list))
	cut := func(s string, most int) string {
		if r := []rune(s); len(r) > most {
			return string(r[:most-1]) + "…"
		}
		return s
	}
	for i, p := range list {
		name, inner, _ := p.Unwrap()
		label, note := inner.Words()
		if name != "" && inner.Name() != "" {
			label = inner.Alts.Words()
		}
		faces[i] = face{name, cut(label, 38), cut(note, 40)}
		w, _ := f.measure(faces[i].label, 13, false, 0)
		w += 24
		if faces[i].note != "" {
			n, _ := f.measure(faces[i].note, 11, false, 0)
			w += n + 9
		}
		if name != "" {
			n, _ := f.measure(name, 12, false, 0)
			w += n + 16
		}
		widths[i] = min(w, f.w-20)
	}
	// Measure first, the frame goes below.
	x, rows := 0, 1
	for _, w := range widths {
		if x > 0 && x+w > f.w-20 {
			x = 0
			rows++
		}
		x += w + 6
	}
	h := rows*34 + 14
	y := f.next(h)
	f.outline(f.x, y, f.w, h, min(f.radius, 7), f.base, f.border)
	if len(list) == 0 {
		f.canvas.text(f.x+12, y, f.w-20, h, f.sub, "Click a piece below, or a word in the sample.")
		return
	}
	sub := *f
	sub.x, sub.y, sub.w, sub.fresh = f.x+10, y+10, f.w-20, true
	places := sub.flow(28, 6, widths)
	for i, p := range places {
		col := f.bubbleTone(i)
		on := legible(col)
		w := widths[i]
		over := func() int {
			m := f.UI.mouse
			for k, q := range places {
				if m.X-f.ox >= q.X && m.X-f.ox < q.X+widths[k] && m.Y-f.oy >= q.Y-3 && m.Y-f.oy < q.Y+31 {
					return k
				}
			}
			return -1
		}
		id := f.id("bubble")
		f.touch(id, p.X, p.Y, w, 28, list[i].String(), touch{click: func() { e.sel = i }, drop: func(ok bool) {
			if k := over(); ok && k >= 0 {
				move(i, k)
			}
		}, drag: func() { e.sel = i }})
		if i == at {
			f.canvas.box(p.X-3, p.Y-3, w+6, 34, 17, f.fg)
			f.canvas.box(p.X-1, p.Y-1, w+2, 30, 15, f.base)
		}
		if f.pressed(id) {
			if k := over(); k >= 0 && k != i {
				f.canvas.box(places[k].X-4, places[k].Y, 2, 28, 1, f.accent)
			}
			col = blend(f.base, col, .6)
		}
		f.canvas.box(p.X, p.Y, w, 28, 14, col)
		left := p.X + 12
		if n := faces[i].name; n != "" {
			nw, _ := f.measure(n, 12, false, 0)
			f.canvas.box(p.X+4, p.Y+4, nw+14, 20, 10, f.base)
			f.small(p.X+11, p.Y+4, nw+4, 20, col, n)
			left = p.X + nw + 26
		}
		lw, _ := f.measure(faces[i].label, 13, false, 0)
		f.canvas.label(left, p.Y, min(lw+4, p.X+w-left-6), 28, 13, on, faces[i].label, font.Medium)
		if faces[i].note != "" {
			f.canvas.label(left+lw+9, p.Y, max(0, p.X+w-left-lw-12), 28, 11, blend(col, on, .8), faces[i].note, font.Normal)
		}
	}
}

// legible is the text color for a filled shape.
func legible(bg ink) ink {
	if 299*int(bg.R)+587*int(bg.G)+114*int(bg.B) > 140000 {
		return rgb(0x10151a)
	}
	return rgb(0xffffff)
}

// piece shows the settings of the chosen bubble.
func (f *form) piece(e *patternEditor, list []rx.Piece, at, depth int, names bool, put func([]rx.Piece, int)) {
	cur := list[at]
	name, inner, wrapped := cur.Unwrap()
	swap := func(with ...rx.Piece) { put(slices.Concat(list[:at], with, list[at+1:]), at) }
	setInner := func(p rx.Piece) { swap(cur.Rewrap(p)) }
	label, _ := inner.Words()
	r := inner.Repeat()
	plain := inner.Kind == "group" && (slices.Contains(choosable, inner.Open) || name != "")
	for _, a := range inner.Alts {
		for _, p := range a {
			plain = plain && p.Kind == "text" && p.Q == ""
		}
	}
	long := inner.Kind == "class" || inner.Kind == "any" || inner.Kind == "set"
	f.box(func(f *form) {
		kind := func(f *form) {
			var opts []option
			now := ""
			for _, c := range rx.Choices() {
				if c.Src == inner.String() || inner.Src != "" && c.Src == inner.Src {
					now = c.Src
				}
			}
			if now == "" {
				opts = append(opts, option{name: firstIf(inner.Kind == "text", "Text…", firstIf(plain, "One of…", label))})
			}
			group := ""
			for _, c := range rx.Choices() {
				if c.Group != group {
					group = c.Group
					opts = append(opts, option{name: group, more: entry{kind: 'h'}})
				}
				opts = append(opts, option{value: c.Src, name: c.Label})
			}
			f.choose("This bubble matches", now, opts, func(src string) {
				if p, err := rx.Parse(src); err == nil && src != "" {
					setInner(p[0][0])
				}
			})
		}
		cells := []cell{flex(1, 150, kind)}
		switch {
		case inner.Kind == "text":
			cells = append(cells, flex(1, 120, func(f *form) {
				f.inlineNamed("Text", rx.Plain(inner.Src), opt{mono: true}, func(s string) {
					if s != "" {
						setInner(rx.Piece{Kind: "text", Src: rx.Escape(s)}.WithRepeat(r))
					}
				})
			}))
		case inner.Kind == "set":
			body, not := strings.CutPrefix(strings.TrimSuffix(inner.Src, "]"), "[^")
			body = strings.TrimPrefix(body, "[")
			cells = append(cells, flex(1, 120, func(f *form) {
				f.inlineNamed(firstIf(not, "Every character except", "Characters"), body, opt{mono: true}, func(s string) {
					if p, err := parsePattern(firstIf(not, "[^", "[") + s + "]"); err == nil && s != "" && len(p[0]) == 1 {
						next := inner
						next.Src = p[0][0].Src
						setInner(next)
					}
				})
			}))
		}
		if names && inner.Kind != "edge" {
			cells = append(cells, fix(116, func(f *form) {
				f.inlineNamed("Keep it as", name, opt{mono: true, hint: "name"}, func(s string) {
					s = strings.TrimLeft(notWord.ReplaceAllString(s, ""), "0123456789")
					swap(cur.WithName(s)...)
				})
			}))
		}
		f.row(cells...)
		if plain {
			f.caption(firstIf(len(inner.Alts) > 1, "Any one of", "Text"))
			alts := func(fn func(rx.Pattern) rx.Pattern) {
				next := inner
				next.Alts = fn(slices.Clone(inner.Alts))
				setInner(next)
			}
			widths := make([]int, len(inner.Alts)+1)
			for i := range inner.Alts {
				widths[i] = 126
			}
			widths[len(inner.Alts)] = 86
			for i, p := range f.flow(31, 6, widths) {
				if i == len(inner.Alts) {
					f.press(btn{name: "Choice", icon: "plus", fn: func() {
						alts(func(a rx.Pattern) rx.Pattern { return append(a, []rx.Piece{{Kind: "text", Src: "text"}}) })
					}}, p.X, p.Y, 86, 31)
					break
				}
				f.inline("choice"+digits(i), p.X, p.Y, 126-firstInt(len(inner.Alts) > 1, 28, 0), 31, rx.Plain(rx.Row(inner.Alts[i]).String()), opt{mono: true}, func(s string) {
					alts(func(a rx.Pattern) rx.Pattern {
						a[i] = nil
						if s != "" {
							a[i] = []rx.Piece{{Kind: "text", Src: rx.Escape(s)}}
						}
						return a
					})
				})
				if len(inner.Alts) > 1 {
					f.canvas.tool(f.id("dropchoice"), p.X+100, p.Y+3, 25, "x", "Remove this choice", false, func() {
						alts(func(a rx.Pattern) rx.Pattern { return slices.Delete(a, i, i+1) })
					})
				}
			}
		} else if inner.Kind == "group" {
			f.caption("Made of")
			var list []btn
			for i, a := range inner.Alts {
				words := []rune(first(rx.Row(a).Words(), "nothing"))
				if len(words) > 26 {
					words = append(words[:25], '…')
				}
				list = append(list, btn{name: firstIf(len(inner.Alts) > 1, "Open choice "+digits(i+1), "Open") + ": " + string(words), fn: func() {
					// A named bubble around a group is opened in one go.
					e.path = slices.Clone(e.path[:depth])
					if wrapped {
						e.path = append(e.path, [2]int{at, 0}, [2]int{0, i})
					} else {
						e.path = append(e.path, [2]int{at, i})
					}
					e.sel = 0
				}})
			}
			f.buttons(list...)
		}
		if inner.Kind == "edge" {
			return
		}
		rep := "n"
		switch {
		case r.Min == 1 && r.Max == 1:
			rep = "one"
		case r.Min == 0 && r.Max == 1:
			rep = firstIf(long, "any", "opt")
		case r.Max == -1 && r.Min == 1:
			rep = "some"
		case r.Max == -1 && r.Min == 0:
			rep = "any"
		}
		opts := options("one", "One", "opt", "Optional", "some", "1 or more", "any", "Any number", "n", "Exactly")
		title := "How many"
		if long {
			opts, title = options("one", "One character", "some", "Any length", "any", "May be empty", "n", "Exactly"), "How long"
		}
		y := f.named(title, 31)
		now := rep
		w := f.segAt(title, f.x, y, 0, &now, opts)
		f.later(func() {
			if now != rep {
				n := map[string]rx.Repeat{"one": {Min: 1, Max: 1}, "opt": {Min: 0, Max: 1}, "some": {Min: 1, Max: -1}, "any": {Min: 0, Max: -1}, "n": {Min: 2, Max: 2}}[now]
				n.Lazy = n.Max == -1 && r.Lazy
				setInner(inner.WithRepeat(n))
			}
		})
		if rep == "n" {
			v := strconv.Itoa(r.Min)
			if r.Max != r.Min {
				v += "-"
				if r.Max >= 0 {
					v += strconv.Itoa(r.Max)
				}
			}
			f.inline("count", f.x+w+8, y, 64, 31, v, opt{mono: true, hint: "2-5"}, func(s string) {
				m := countRe.FindStringSubmatch(strings.TrimSpace(s))
				if m == nil {
					return
				}
				least, _ := strconv.Atoi(m[1])
				most := least
				if m[2] != "" {
					if most = -1; m[3] != "" {
						most, _ = strconv.Atoi(m[3])
					}
				}
				if most == -1 || most >= least {
					setInner(inner.WithRepeat(rx.Repeat{Min: least, Max: most}))
				}
			})
		}
	})
}

func (f *form) inlineNamed(label, value string, o opt, change func(string)) {
	y := f.named(label, 31)
	f.inline("n:"+label, f.x, y, f.w, 31, value, o, change)
}

// sampleLines shows output. What the pattern matches has the color of its
// bubble, and a click on a word adds a bubble for text like it.
func (f *form) sampleLines(e *patternEditor, lines []string, value *string) {
	p, err := parsePattern(*value)
	one, _ := f.measure("0", 12, true, 0)
	ten, _ := f.measure(strings.Repeat("0", 100), 12, true, 0)
	adv := float64(ten) / 100
	_ = one
	for y0, line := range lines {
		y := f.next(21)
		f.gap = 0
		var hits []rx.Hit
		if err == nil && *value != "" {
			hits, _, _ = p.Locate(line, false)
		}
		runes := []rune(line)
		cell := func(b int) int { return len([]rune(line[:b])) }
		px := func(n int) int { return f.x + int(float64(n)*adv+.5) }
		colors := make([]ink, len(runes))
		for _, h := range hits {
			a, b := cell(h.Start), cell(h.End)
			col := f.bubbleTone(h.Piece)
			f.canvas.box(px(a), y+2, px(b)-px(a), 18, 3, col)
			for i := a; i < b; i++ {
				colors[i] = legible(col)
			}
		}
		for i := 0; i < len(runes); {
			j := i + 1
			blank := runes[i] == ' ' || runes[i] == '\t'
			for j < len(runes) && (runes[j] == ' ' || runes[j] == '\t') == blank {
				j++
			}
			if !blank && px(i) < f.x+f.w {
				word, start, end := string(runes[i:j]), i, j
				if f.touch(f.id("w"), px(i), y, px(j)-px(i), 21, "", touch{click: func() {
					gap := ""
					if e.begun && e.last[0] == y0 && e.last[1] < start && *value != "" {
						gap = firstIf(strings.TrimSpace(string(runes[e.last[1]:start])) == "", `\s+`, `.*?`)
					}
					more, _ := rx.Parse(gap + rx.Row(rx.FromExample(word)).String())
					e.add(value, more[0])
					e.last, e.begun = [2]int{y0, end}, true
				}}) {
					f.canvas.box(px(i), y+19, px(j)-px(i), 1, 0, f.accent)
				}
				for a := i; a < j; {
					b := a + 1
					for b < j && colors[b] == colors[a] {
						b++
					}
					col := colors[a]
					if col.A == 0 {
						col = f.fg
					}
					f.textFont(px(a), y, px(b)-px(a)+8, 21, 12, col, string(runes[a:b]), monospace)
					a = b
				}
			}
			i = j
		}
	}
	f.gap = 14
}

// add puts pieces after the chosen bubble of the row that is open.
func (e *patternEditor) add(value *string, more []rx.Piece) {
	p, err := parsePattern(*value)
	if err != nil {
		return
	}
	list := p[0]
	if len(e.path) > 0 {
		e.path, e.sel = nil, len(list)-1
	}
	at := min(e.sel, len(list)-1) + 1
	*value = rx.Row(slices.Concat(list[:at], more, list[at:])).String()
	e.sel = at + len(more) - 1
}
