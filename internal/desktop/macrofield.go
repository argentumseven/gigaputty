package desktop

import (
	"image"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/macro"
)

// macroField is a field for a macro. Its tags are solid bubbles that can be
// clicked, everything else is text.
type macroField struct {
	caret, from int // offsets in the text; between them it is selected
	sel         int // the bubble that was chosen, -1 for none
	last        string
	list        []macro.Token
	undo        []string
	at          int // place in undo
	spots       []macroSpot
	hold        bool
	typing      bool // what is before the caret is not complete yet
	split       int  // where the text is taken apart meanwhile
	since       time.Time
}

// macroSpot is a place where the caret can stand.
type macroSpot struct {
	at, x, y int
	token    int // the bubble that starts here, else -1
	w        int
}

var macroTone = map[string]string{
	"key": "muted", "pause": "muted", "break": "muted", "value": "address", "captured": "good", "ask": "info", "wait": "warn",
	"if": "keyword", "else": "keyword", "end": "keyword", "for": "route", "snippet": "user",
}

func (m *macroField) reset() { *m = macroField{sel: -1, split: -1} }

// follow takes over a text that was changed elsewhere.
func (m *macroField) follow(s string) {
	split := -1
	if m.typing && m.caret <= len(s) {
		split = m.caret
	}
	if s == m.last && m.list != nil && split == m.split {
		return
	}
	m.split = split
	if m.undo == nil {
		m.undo = []string{s}
		m.caret, m.from = len(s), len(s)
	} else if m.undo[m.at] != s {
		m.undo = append(m.undo[:m.at+1:m.at+1], s)
		if len(m.undo) > 200 {
			m.undo = m.undo[1:]
		}
		m.at = len(m.undo) - 1
	}
	m.last, m.list = s, macro.Tokens(s)
	if split >= 0 {
		// A \ or {{ that is being typed does not take in the bubble behind it.
		m.list = append(macro.Tokens(s[:split]), macro.Tokens(s[split:])...)
	}
	if m.list == nil {
		m.list = []macro.Token{}
	}
	m.caret, m.from = m.snap(m.caret), m.snap(m.from)
	if m.sel >= len(m.list) || m.sel >= 0 && m.list[m.sel].Kind == "text" {
		m.sel = -1
	}
}

// snap keeps an offset out of the middle of a tag.
func (m *macroField) snap(at int) int {
	at = min(max(at, 0), len(m.last))
	n := 0
	for _, t := range m.list {
		end := n + len(t.Src)
		if at > n && at < end {
			if t.Kind != "text" {
				return end
			}
			for !utf8.RuneStart(m.last[at]) {
				at--
			}
			return at
		}
		n = end
	}
	return at
}

// start is where a piece begins.
func (m *macroField) start(i int) int {
	n := 0
	for _, t := range m.list[:min(i, len(m.list))] {
		n += len(t.Src)
	}
	return n
}

// replace puts s in place of what is selected, or of the given part.
func (m *macroField) replace(a, b int, s string) string {
	if a > b {
		a, b = b, a
	}
	m.caret, m.from, m.sel = a+len(s), a+len(s), -1
	return m.last[:a] + s + m.last[b:]
}

// insert puts a tag after the chosen bubble, or where the caret is, and
// chooses it when it has something to fill in.
func (m *macroField) insert(s string) string {
	at := m.caret
	if m.sel >= 0 && m.sel < len(m.list) {
		at = m.start(m.sel + 1)
		m.from = at
	}
	next := m.replace(m.from, at, s)
	begin := m.caret - len(s)
	n := 0
	for i, t := range macro.Tokens(next) {
		if n == begin && t.Fillable() {
			m.sel = i
		}
		n += len(t.Src)
	}
	return next
}

// step is the next place for the caret: a bubble is passed in one go.
func (m *macroField) step(by int, word bool) int {
	at := m.caret
	stops := []int{}
	n := 0
	for _, t := range m.list {
		if t.Kind == "text" {
			for k := range t.Src {
				stops = append(stops, n+k)
			}
		} else {
			stops = append(stops, n)
		}
		n += len(t.Src)
	}
	stops = append(stops, n)
	i, _ := slices.BinarySearch(stops, at)
	for {
		i += by
		if i < 0 {
			return 0
		}
		if i >= len(stops) {
			return n
		}
		at = stops[i]
		if !word || at == 0 || at == n || m.last[at-1] == ' ' && m.last[at] != ' ' {
			return at
		}
	}
}

// near is the place closest to a point.
func (m *macroField) near(x, y int) (at int, token int) {
	best, line := -1, 0
	for i, s := range m.spots {
		if s.y <= y || i == 0 {
			line = s.y
		}
	}
	token = -1
	for i, s := range m.spots {
		if s.y != line {
			continue
		}
		if s.token >= 0 && x >= s.x && x < s.x+s.w {
			token = s.token
		}
		if best < 0 || abs(s.x-x) < abs(m.spots[best].x-x) {
			best = i
		}
	}
	if best < 0 {
		return 0, -1
	}
	return m.spots[best].at, token
}

func abs(n int) int { return max(n, -n) }

const (
	macroLine = 29
	macroPad  = 9
)

// macro draws the field. change gets the new text.
func (f *form) macro(m *macroField, value string, least int, change func(string)) {
	m.follow(value)
	c := f.canvas
	m.keys(c, change) // before the layout, because they change the text
	m.pointers(c)
	m.typing = m.typing && c.gtx.Focused(m)
	m.follow(m.last)
	one, _ := c.measure(strings.Repeat("0", 100), 13, true, 0)
	adv := float64(one) / 100
	room := f.w - 2*macroPad

	// Where everything goes
	type piece struct {
		x, y, w int
		label   string
	}
	places := make([]piece, len(m.list))
	m.spots = m.spots[:0]
	x, y, at := 0.0, 0, 0
	for i, t := range m.list {
		if t.Kind == "text" {
			for k, r := range t.Src {
				if int(x+adv) > room {
					x, y = 0, y+macroLine
				}
				m.spots = append(m.spots, macroSpot{at: at + k, x: int(x + .5), y: y, token: -1})
				if x += adv; r > 0x2e7f {
					x += adv
				}
			}
			at += len(t.Src)
			continue
		}
		label := t.Label(patternWords)
		if r := []rune(label); len(r) > 60 {
			label = string(r[:59]) + "…"
		}
		tw, _ := c.measure(label, 12, false, 0)
		w := min(tw+20, room)
		if int(x)+w > room && x > 0 {
			x, y = 0, y+macroLine
		}
		places[i] = piece{int(x + .5), y, w, label}
		m.spots = append(m.spots, macroSpot{at: at, x: int(x + .5), y: y, token: i, w: w})
		x += float64(w + 4)
		at += len(t.Src)
		// A line of its own after Enter and after long waits, only to read it better.
		if i+1 < len(m.list) && (t.Kind == "key" && t.Src == `\r` || t.Kind == "wait" && m.list[i+1].Kind != "wait") {
			x, y = 0, y+macroLine
		}
	}
	m.spots = append(m.spots, macroSpot{at: at, x: int(x + .5), y: y, token: -1})
	high := max(least, y+macroLine+2*macroPad)
	top := f.next(high)

	focus := f.gtx.Focused(m)
	edge := f.border
	r := min(f.radius, 7)
	if focus {
		c.box(f.x-2, top-2, f.w+4, high+4, r+2, f.accent)
		edge = f.accent
	}
	c.outline(f.x, top, f.w, high, r, f.base, edge)
	c.area(f.x, top, f.w, high, func(c canvas) {
		event.Op(c.gtx.Ops, m)
		key.InputHintOp{Tag: m, Hint: key.HintAny}.Add(c.gtx.Ops)
		pointer.CursorText.Add(c.gtx.Ops)
		a, b := min(m.caret, m.from), max(m.caret, m.from)
		if a < b {
			for i, s := range m.spots[:len(m.spots)-1] {
				if s.at >= a && s.at < b {
					end := s.x + int(adv+1)
					if n := m.spots[i+1]; n.y == s.y {
						end = n.x
					} else if s.w > 0 {
						end = s.x + s.w
					}
					c.box(macroPad+s.x, macroPad+s.y, end-s.x, macroLine-3, 0, c.active)
				}
			}
		}
		at := 0
		k := 0
		for i, t := range m.list {
			if t.Kind == "text" {
				// Runs of text on one line
				start := k
				for k < len(m.spots) && m.spots[k].at < at+len(t.Src) {
					k++
				}
				for s := start; s < k; {
					e := s + 1
					for e < k && m.spots[e].y == m.spots[s].y {
						e++
					}
					end := at + len(t.Src)
					if e < k {
						end = m.spots[e].at
					}
					c.monoText(macroPad+m.spots[s].x, macroPad+m.spots[s].y, room+20, macroLine-3, 13, c.fg, strings.ReplaceAll(m.last[m.spots[s].at:end], "\n", " "), font.Normal)
					s = e
				}
				at += len(t.Src)
				continue
			}
			k++
			at += len(t.Src)
			p := places[i]
			col := c.tone(macroTone[t.Kind])
			px, py := macroPad+p.x, macroPad+p.y+1
			if i == m.sel {
				c.box(px-2, py-2, p.w+4, 27, 13, c.fg)
				c.box(px-1, py-1, p.w+2, 25, 12, c.base)
			}
			c.box(px, py, p.w, 23, 11, col)
			c.label(px+10, py, p.w-12, 23, 12, legible(col), p.label, font.Medium)
			c.touch("mt"+digits(i), px, py, p.w, 23, t.Src, touch{plain: true, quiet: true})
		}
		if m.last == "" && !focus {
			c.text(macroPad+2, macroPad, room, macroLine-3, blend(c.base, c.sub, .75), "Type a command, or insert something from below")
		}
		if focus {
			const blink = blinkInterval
			phase := c.gtx.Now.Sub(m.since)
			if c.state.Settings.Terminal.CursorBlink != "off" && phase < blinkFor {
				c.wakeAt(c.gtx.Now.Add(blink - phase%blink))
			} else {
				phase = 0
			}
			if phase/blink%2 == 0 {
				for _, s := range m.spots {
					if s.at == m.caret {
						c.box(macroPad+s.x-1, macroPad+s.y+3, 2, macroLine-9, 0, c.fg)
						break
					}
				}
			}
		}
	})
}

func (m *macroField) keys(c canvas, change func(string)) {
	mod := key.ModShortcut
	filters := []event.Filter{key.FocusFilter{Target: m}}
	for _, n := range []key.Name{key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow, key.NameHome, key.NameEnd, key.NameDeleteBackward, key.NameDeleteForward} {
		filters = append(filters, key.Filter{Focus: m, Name: n, Optional: key.ModShift | key.ModShortcut | key.ModShortcutAlt})
	}
	for _, n := range []key.Name{key.NameReturn, key.NameEnter} {
		filters = append(filters, key.Filter{Focus: m, Name: n, Optional: key.ModShift})
	}
	for _, n := range []key.Name{"A", "C", "X", "V", "Z", "Y"} {
		filters = append(filters, key.Filter{Focus: m, Name: n, Required: mod, Optional: key.ModShift})
	}
	put := func(s string) {
		if s != m.last {
			sel := m.sel
			m.follow(s)
			m.sel = sel
			c.later(func() { change(s) })
		}
	}
	for {
		e, ok := c.gtx.Event(filters...)
		if !ok {
			return
		}
		c.typing()
		m.since = c.gtx.Now
		switch e := e.(type) {
		case key.EditEvent:
			next := m.replace(m.from, m.caret, clean(e.Text))
			m.typing = true
			put(next)
		case key.Event:
			if e.State != key.Press {
				continue
			}
			if m.typing = m.typing && e.Name == key.NameDeleteBackward; !m.typing {
				m.follow(m.last)
			}
			word := e.Modifiers.Contain(key.ModShortcutAlt) || e.Modifiers.Contain(mod)
			go1 := func(at int) {
				m.caret, m.sel = at, -1
				if !e.Modifiers.Contain(key.ModShift) {
					m.from = at
				}
			}
			line := func(by int) int {
				for _, s := range m.spots {
					if s.at == m.caret {
						y := s.y + by*macroLine
						if y < 0 {
							return 0
						}
						if y > m.spots[len(m.spots)-1].y {
							return len(m.last)
						}
						at, _ := m.near(s.x, y)
						return at
					}
				}
				return m.caret
			}
			edge := func(end bool) int {
				at, y := m.caret, 0
				for _, s := range m.spots {
					if s.at == m.caret {
						y = s.y
					}
				}
				for _, s := range m.spots {
					if s.y == y {
						if at = s.at; !end {
							break
						}
					}
				}
				return at
			}
			switch e.Name {
			case key.NameLeftArrow:
				if m.caret != m.from && !e.Modifiers.Contain(key.ModShift) {
					go1(min(m.caret, m.from))
				} else {
					go1(m.step(-1, word))
				}
			case key.NameRightArrow:
				if m.caret != m.from && !e.Modifiers.Contain(key.ModShift) {
					go1(max(m.caret, m.from))
				} else {
					go1(m.step(1, word))
				}
			case key.NameUpArrow:
				go1(line(-1))
			case key.NameDownArrow:
				go1(line(1))
			case key.NameHome:
				go1(edge(false))
			case key.NameEnd:
				go1(edge(true))
			case key.NameReturn, key.NameEnter:
				put(m.replace(m.from, m.caret, `\r`))
			case key.NameDeleteBackward, key.NameDeleteForward:
				back := e.Name == key.NameDeleteBackward
				switch {
				case m.sel >= 0:
					a := m.start(m.sel)
					put(m.replace(a, a+len(m.list[m.sel].Src), ""))
				case m.caret != m.from:
					put(m.replace(m.from, m.caret, ""))
				case back:
					put(m.replace(m.step(-1, word), m.caret, ""))
				default:
					put(m.replace(m.caret, m.step(1, word), ""))
				}
			case "A":
				m.from, m.caret, m.sel = 0, len(m.last), -1
			case "C", "X":
				if a, b := min(m.caret, m.from), max(m.caret, m.from); a < b {
					c.UI.clipWrite = m.last[a:b]
					if e.Name == "X" {
						put(m.replace(a, b, ""))
					}
				}
			case "V":
				c.UI.clipPending, c.UI.clipRead = true, func(s string) { change(m.replace(m.from, m.caret, clean(s))) }
				c.UI.wake()
			case "Z", "Y":
				to := m.at - 1
				if e.Name == "Y" || e.Modifiers.Contain(key.ModShift) {
					to = m.at + 1
				}
				if to >= 0 && to < len(m.undo) {
					m.at = to
					m.sel = -1
					put(m.undo[to])
					m.caret, m.from = len(m.last), len(m.last)
				}
			}
		}
	}
}

// clean turns the lines of a text that is pasted into presses of Enter.
func clean(s string) string {
	s = strings.NewReplacer("\r\n", `\r`, "\n", `\r`, "\r", `\r`, "\t", `\t`).Replace(s)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func (m *macroField) pointers(c canvas) {
	for {
		e, ok := c.gtx.Event(pointer.Filter{Target: m, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		p := e.(pointer.Event)
		at := image.Pt(c.dp(p.Position.X)-macroPad, c.dp(p.Position.Y)-macroPad)
		switch p.Kind {
		case pointer.Press:
			if !p.Buttons.Contain(pointer.ButtonPrimary) && p.Source != pointer.Touch {
				continue
			}
			c.gtx.Execute(key.FocusCmd{Tag: m})
			if m.typing {
				m.typing = false
				m.follow(m.last)
			}
			spot, token := m.near(at.X, at.Y)
			m.since = c.gtx.Now
			m.hold, m.sel = true, token
			if token >= 0 {
				spot = m.start(token + 1)
			}
			m.caret = spot
			if !p.Modifiers.Contain(key.ModShift) {
				m.from = spot
			}
		case pointer.Drag:
			if m.hold {
				spot, _ := m.near(at.X, at.Y)
				if len(m.list) > 0 && spot != m.caret && (m.sel < 0 || abs(spot-m.from) > len(m.list[min(m.sel, len(m.list)-1)].Src)) {
					m.caret, m.sel = spot, -1
				}
			}
		default:
			m.hold = false
		}
	}
}
