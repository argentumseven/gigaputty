package desktop

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/rx"
)

type rule struct {
	keywords.Rule
	pattern *rx.Regexp
	fg, bg  [2]ink // for dark and light terminals
	slow    atomic.Bool
}
type span struct {
	start, end int
	rule       *rule
}

func (s span) apply(f *face, mode int) {
	r := s.rule
	if r.fg[mode].A != 0 {
		f.fg = r.fg[mode]
	}
	if r.bg[mode].A != 0 {
		f.bg = r.bg[mode]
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

// sheet is a list of compiled rules. All terminals that use the same rules
// share one, and it serves dark and light terminals alike.
type sheet struct {
	rules []*rule
	ready chan struct{} // closed once rules is complete
}

func (s *sheet) done() bool {
	select {
	case <-s.ready:
		return true
	default:
		return false
	}
}

// sheet returns the rules for the sets, and compiles them in the background if
// no terminal has used them yet.
func (u *UI) sheet(refs []keywords.Ref) *sheet {
	key := fmt.Sprint(refs)
	if s := u.sheets[key]; s != nil {
		return s
	}
	s := &sheet{ready: make(chan struct{})}
	if len(refs) == 0 {
		close(s.ready)
	} else {
		go func() {
			s.rules = u.compile(refs)
			close(s.ready)
			u.wake()
		}()
	}
	if u.sheets == nil {
		u.sheets = map[string]*sheet{}
	}
	u.sheets[key] = s
	return s
}

func (u *UI) compile(refs []keywords.Ref) []*rule {
	colors := map[string][2]ink{}
	for _, p := range u.a.RuleSets().Palette {
		colors[p.Name] = [2]ink{hex(p.Dark, ink{}), hex(p.Light, ink{})}
	}
	color := func(name string) [2]ink {
		c := hex(name, ink{})
		if c.A == 0 {
			return colors[name]
		}
		return [2]ink{c, c}
	}
	list := u.a.Rules(refs)
	out := make([]*rule, len(list))
	parallel(len(list), 4, func(i int) {
		r := list[i]
		p := r.Pattern
		if r.Literal {
			p = rx.Quote(p)
		}
		if r.WordMode {
			p = `(?<!\S)(?:` + p + `)(?!\S)`
		}
		type key struct {
			pattern string
			exact   bool
		}
		k := key{p, r.MatchCase}
		re, ok := u.patterns.Load(k)
		if !ok {
			compiled, err := rx.Compile(p, r.MatchCase)
			if err != nil {
				return
			}
			re, _ = u.patterns.LoadOrStore(k, compiled)
		}
		out[i] = &rule{Rule: r, pattern: re.(*rx.Regexp), fg: color(r.Color), bg: color(r.Background)}
	})
	return slices.DeleteFunc(out, func(r *rule) bool { return r == nil })
}

// parallel runs fn for every number below n and returns when all are done.
func parallel(n, workers int, fn func(int)) {
	var next atomic.Int32
	done := make(chan struct{})
	workers = min(n, workers, max(1, runtime.GOMAXPROCS(0)-1))
	for range workers {
		go func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				fn(i)
			}
			done <- struct{}{}
		}()
	}
	for range workers {
		<-done
	}
}

// scheme colors the lines of one terminal. A line is matched before it is
// painted for the first time, so that text never changes its color later.
// Only when the patterns take longer than a frame may last, the rest follows
// in the background.
type scheme struct {
	tab          *tab
	sheet        *sheet
	cache        map[string][]span
	order        []string
	evict        int
	rows         []paintedLine
	cols, offset int
	alternate    bool
	late         *batch
}

func newScheme(t *tab, s *sheet) *scheme {
	return &scheme{tab: t, sheet: s, cache: map[string][]span{}}
}

// restyle looks up the rules of the terminal again. What is on the screen
// keeps its colors until the other rules are ready.
func (t *tab) restyle() { t.stale = true }

// firstRules is how long the first text of a terminal waits for the rules.
const firstRules = 60 * time.Millisecond

func (t *tab) pickScheme() {
	if t.stale || t.scheme == nil && t.coming == nil {
		t.stale = false
		t.coming = t.ui.sheet(t.refs())
		if t.scheme != nil && t.scheme.sheet == t.coming {
			t.coming = nil
		}
	}
	if t.coming == nil {
		return
	}
	if (t.scheme == nil || len(t.scheme.cache) == 0) && !t.firstText.IsZero() {
		select {
		case <-t.coming.ready:
		case <-time.After(firstRules):
		}
	}
	if t.coming.done() {
		t.scheme = newScheme(t, t.coming)
		t.coming = nil
	}
}

func (s *scheme) begin(rows, cols, offset int, alternate bool) {
	if s.late != nil && s.late.done() {
		s.collect()
	}
	// A screen row has no continuity across scrolling, reflow or a switch
	// between a shell and a full-screen program. Exact matches remain usable.
	if len(s.rows) != rows || s.cols != cols || s.offset != offset || s.alternate != alternate {
		s.rows = make([]paintedLine, rows)
		s.cols, s.offset, s.alternate = cols, offset, alternate
	}
}

// longestLine is the length up to which a line is colored, in bytes.
const longestLine = 4096

// frameShare is the part of a frame that matching may take.
const frameShare = 8 * time.Millisecond

// batch is a number of lines that are matched at the same time.
type batch struct {
	lines  []string
	spans  [][]span
	next   atomic.Int32
	left   atomic.Int32
	finish chan struct{}
}

func (b *batch) done() bool {
	select {
	case <-b.finish:
		return true
	default:
		return false
	}
}

// match colors the lines that are not known yet. The first one goes first.
func (s *scheme) match(lines []string) {
	if len(s.sheet.rules) == 0 || s.late != nil {
		return
	}
	b := &batch{finish: make(chan struct{})}
	for _, line := range lines {
		if _, ok := s.cache[line]; !ok && line != "" && len(line) <= longestLine && !slices.Contains(b.lines, line) {
			b.lines = append(b.lines, line)
		}
	}
	n := len(b.lines)
	if n == 0 {
		return
	}
	b.spans = make([][]span, n)
	b.left.Store(int32(n))
	rules := s.sheet.rules
	for range min(n, 4, max(1, runtime.GOMAXPROCS(0)-1)) {
		go func() {
			for i := int(b.next.Add(1)) - 1; i < n; i = int(b.next.Add(1)) - 1 {
				b.spans[i] = highlight(rules, b.lines[i])
				if b.left.Add(-1) == 0 {
					close(b.finish)
				}
			}
		}()
	}
	s.late = b
	timer := time.NewTimer(frameShare)
	defer timer.Stop()
	select {
	case <-b.finish:
		s.collect()
	case <-timer.C:
		go func() {
			<-b.finish
			s.tab.ui.wake()
		}()
	}
}

func (s *scheme) collect() {
	for i, line := range s.late.lines {
		s.remember(line, s.late.spans[i])
	}
	s.late = nil
}

// spans returns the colors of a line. A line whose match is late keeps those
// of the characters that were there before.
func (s *scheme) spans(row int, line string, cursor bool) []span {
	prev := &s.rows[row]
	if line == "" || len(line) > longestLine {
		*prev = paintedLine{}
		return nil
	}
	if value, ok := s.cache[line]; ok {
		*prev = paintedLine{line, value}
		return value
	}
	var kept []span
	if cursor || prev.text == line {
		kept = prev.retain(line)
	}
	*prev = paintedLine{line, kept}
	return kept
}

const highlightCacheSize = 2000

func (s *scheme) remember(line string, value []span) {
	if _, ok := s.cache[line]; ok {
		return
	}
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

func highlight(rules []*rule, s string) []span {
	owner := make([]*rule, len(s))
	var veto []*rule
	layer := -1
	var line rx.Line
	line.Read(s)
	for _, r := range rules {
		if r.slow.Load() || !r.pattern.May(&line) {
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
			r.slow.Store(true) // it ran into the time limit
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
