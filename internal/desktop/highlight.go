package desktop

import (
	"image"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/rx"
)

type rule struct {
	keywords.Rule
	pattern *rx.Regexp
	fg, bg  ink
}
type span struct {
	start, end int
	rule       *rule
}

func (s span) apply(f *face) {
	r := s.rule
	if r.fg.A != 0 {
		f.fg = r.fg
	}
	if r.bg.A != 0 {
		f.bg = r.bg
	}
	if strings.Contains(r.Style, "bold") {
		f.bold = true
	}
	if strings.Contains(r.Style, "underline") {
		f.line = true
	}
	if strings.Contains(r.Style, "reverse") {
		f.fg, f.bg = f.bg, f.fg
	}
}

func (t *tab) refs() []keywords.Ref {
	g, o := t.ui.state.Settings.Highlight, t.info.Session.Highlight
	mode := first(o.Mode, g.Mode, "auto")
	if mode == "off" {
		return nil
	}
	sets := o.Sets
	if sets == nil {
		sets = g.Sets
	}
	var refs []keywords.Ref
	if mode == "auto" && t.info.Detected != "" && !slices.ContainsFunc(sets, func(v model.RuleSet) bool { return v.ID == t.info.Detected }) {
		level := o.Level
		if level == 0 {
			level = g.Level
		}
		refs = append(refs, keywords.Ref{ID: t.info.Detected, Level: level})
	}
	for _, s := range sets {
		if !s.Off {
			refs = append(refs, keywords.Ref{ID: s.ID, Level: s.Level})
		}
	}
	return refs
}

// Retain only the previously painted cells that survived an edit. Offsets
// are byte offsets, including when a wide character was inserted or deleted.
// This preview is local to a screen row and never becomes a cache result.
type paintedLine struct {
	text  string
	spans []span
}

func (p paintedLine) retain(text string) []span {
	if len(p.spans) == 0 || text == "" {
		return nil
	}
	if strings.HasPrefix(text, p.text) {
		return p.spans
	}
	n := min(len(text), len(p.text))
	prefix := 0
	for prefix < n && text[prefix] == p.text[prefix] {
		prefix++
	}
	for prefix > 0 && prefix < len(text) && !utf8.RuneStart(text[prefix]) {
		prefix--
	}
	suffix := 0
	for suffix < n-prefix && text[len(text)-1-suffix] == p.text[len(p.text)-1-suffix] {
		suffix++
	}
	for suffix > 0 && !utf8.RuneStart(text[len(text)-suffix]) {
		suffix--
	}
	tail := len(p.text) - suffix
	shift := len(text) - len(p.text)
	var kept []span
	for _, old := range p.spans {
		if old.start < prefix {
			kept = append(kept, span{old.start, min(prefix, old.end), old.rule})
		}
		if old.end > tail {
			kept = append(kept, span{max(tail, old.start) + shift, old.end + shift, old.rule})
		}
	}
	return kept
}

// The UI owns the visible rows and the cache. Only the worker evaluates
// patterns. An empty result is a completed match, distinct from a cache miss.
type scheme struct {
	tab          *tab
	rules        []*rule
	cache        map[string][]span
	order        []string
	evict        int
	rows         []paintedLine
	cols, offset int
	alternate    bool
	waiting      []string
	ready        <-chan map[string][]span
	deadline     time.Time
	busy         bool
}

func (t *tab) loadScheme() {
	u := t.ui
	s := &scheme{tab: t, cache: map[string][]span{}}
	t.scheme = s
	refs := t.refs()
	if len(refs) == 0 {
		return
	}
	palette := u.rules.Palette
	light := strings.Contains(t.themeName(), "light")
	s.busy = true
	go func() {
		colors := map[string]ink{}
		for _, p := range palette {
			v := p.Dark
			if light {
				v = p.Light
			}
			colors[p.Name] = hex(v, ink{})
		}
		var rules []*rule
		for _, r := range u.a.Rules(refs) {
			p := r.Pattern
			if r.Literal {
				p = rx.Quote(p)
			}
			if r.WordMode {
				p = `(?<!\S)(?:` + p + `)(?!\S)`
			}
			re, err := rx.Compile(p, r.MatchCase)
			if err != nil {
				continue
			}
			rules = append(rules, &rule{r, re, hex(r.Color, colors[r.Color]), hex(r.Background, colors[r.Background])})
		}
		u.post(func() {
			if t.scheme == s {
				s.rules = rules
				s.busy = false
			}
		})
	}()
}

// Start matching the active echo while Gio lays out the window. A fast
// result can paint the first frame. Slow rules stay on the worker.
func (t *tab) prepareHighlight() {
	s := t.scheme
	if s == nil || s.busy || len(s.rules) == 0 || t.vt.ScrollOffset() != 0 || t.vt.IsAltScreen() || t.cols < 1 {
		return
	}
	y := t.vt.CursorPosition().Y
	if y < 0 || y >= len(s.rows) {
		return
	}
	line := strings.TrimRight(t.vt.Text(image.Pt(0, y), image.Pt(t.cols-1, y)), " ")
	if len(line) > 512 {
		return
	}
	s.lookup(y, line, true)
	s.run(true)
}

func (s *scheme) begin(rows, cols, offset int, alternate bool) {
	if s.ready != nil {
		s.collectEcho()
	}
	// A screen row has no continuity across scrolling, reflow or a switch
	// between a shell and a full-screen program. Exact matches remain usable.
	if len(s.rows) != rows || s.cols != cols || s.offset != offset || s.alternate != alternate {
		s.rows = make([]paintedLine, rows)
		s.cols, s.offset, s.alternate = cols, offset, alternate
	}
}

func (s *scheme) lookup(row int, line string, cursor bool) []span {
	prev := &s.rows[row]
	if len(s.rules) == 0 || line == "" || len(line) > 4096 {
		*prev = paintedLine{}
		return nil
	}
	if value, ok := s.cache[line]; ok {
		*prev = paintedLine{line, value}
		return value
	}
	// Several echoes may be coalesced between frames. Pick up the result
	// for the previously requested text even if it was never drawn exactly.
	if value, ok := s.cache[prev.text]; ok {
		prev.spans = value
	}
	var preview []span
	if cursor || prev.text == line {
		preview = prev.retain(line)
	}
	// Worker completion wakes the window. If it's still busy, the next
	// frame will request the latest text instead of every intermediate edit.
	if !s.busy && (len(s.waiting) < 256 || cursor) {
		*prev = paintedLine{line, preview}
		s.waiting = append(s.waiting, line)
		if cursor {
			last := len(s.waiting) - 1
			s.waiting[0], s.waiting[last] = line, s.waiting[0]
		}
	}
	return preview
}

const highlightCacheSize = 2000

func (s *scheme) remember(line string, value []span) {
	// Evict one old entry at a time. Clearing the whole cache while a
	// console scrolls used to remove the colors from every visible row.
	if len(s.order) < highlightCacheSize {
		s.order = append(s.order, line)
	} else {
		delete(s.cache, s.order[s.evict])
		s.order[s.evict] = line
		s.evict = (s.evict + 1) % len(s.order)
	}
	s.cache[line] = value
}

func (s *scheme) run(echo bool) {
	if s.busy || len(s.waiting) == 0 {
		return
	}
	batch := s.waiting
	s.waiting = nil
	s.busy = true
	var ready chan map[string][]span
	if echo {
		ready = make(chan map[string][]span, 1)
		s.ready = ready
		s.deadline = time.Now().Add(3 * time.Millisecond)
	}
	// Launch in the same frame as the echo. Only the newest visible lines
	// are reconsidered after the time budget, with the cursor line first.
	go func() {
		values := make(map[string][]span, len(batch))
		start := time.Now()
		for _, line := range batch {
			if _, ok := values[line]; ok {
				continue
			}
			values[line] = highlight(s.rules, line)
			if time.Since(start) > 8*time.Millisecond {
				break
			}
		}
		if ready != nil {
			ready <- values
			return
		}
		s.tab.ui.post(func() { s.complete(values) })
	}()
}

// Give an interactive echo up to three milliseconds in total, including
// window layout. A slow pattern finishes asynchronously like any other row.
func (s *scheme) collectEcho() {
	ready := s.ready
	s.ready = nil
	if len(ready) != 0 {
		s.complete(<-ready)
		return
	}
	select {
	case values := <-ready:
		s.complete(values)
	case <-time.After(time.Until(s.deadline)):
		go func() {
			values := <-ready
			s.tab.ui.post(func() { s.complete(values) })
		}()
	}
}

func (s *scheme) complete(values map[string][]span) {
	s.busy = false
	if s.tab.scheme != s || s.tab.ui.tabs[s.tab.info.ID] != s.tab {
		return
	}
	for line, spans := range values {
		s.remember(line, spans)
	}
}

func highlight(rules []*rule, s string) []span {
	owner := make([]*rule, len(s))
	var veto []*rule
	layer := -1
	for _, r := range rules {
		if r.pattern == nil {
			continue
		}
		if r.Layer != layer {
			layer = r.Layer
			veto = nil
		}
		err := r.pattern.Ranges(s, r.Group, func(lo, hi int) {
			for i := max(0, lo); i < min(hi, len(s)); i++ {
				if owner[i] != nil || veto != nil && veto[i] != nil && veto[i].Color != r.Color {
					continue
				}
				if r.Silent {
					if veto == nil {
						veto = make([]*rule, len(s))
					}
					veto[i] = r
				} else {
					owner[i] = r
				}
			}
		})
		if err != nil {
			r.pattern = nil
		}
	}
	var out []span
	for i := 0; i < len(s); {
		j := i + 1
		for j < len(s) && owner[j] == owner[i] {
			j++
		}
		if owner[i] != nil {
			out = append(out, span{i, j, owner[i]})
		}
		i = j
	}
	return out
}
