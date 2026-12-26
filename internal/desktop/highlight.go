package desktop

import (
	"slices"
	"strings"
	"time"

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

// Compilation and user regular expressions never run in the render loop.
// Keep only the newest visible lines when a command produces a flood.
type scheme struct {
	tab     *tab
	rules   []*rule
	cache   map[string][]span
	waiting []string
	busy    bool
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
		u.post(func() { s.rules = rules; s.busy = false })
	}()
}

func (s *scheme) lookup(line string) []span {
	if len(s.rules) == 0 || line == "" || len(line) > 4096 {
		return nil
	}
	if value, ok := s.cache[line]; ok {
		return value
	}
	s.cache[line] = nil
	if len(s.waiting) >= 256 {
		delete(s.cache, s.waiting[0])
		s.waiting = s.waiting[1:]
	}
	s.waiting = append(s.waiting, line)
	if !s.busy {
		s.busy = true
		s.tab.ui.post(s.run)
	}
	return nil
}

func (s *scheme) run() {
	if s.tab.scheme != s || s.tab.ui.tabs[s.tab.info.ID] != s.tab {
		return
	}
	batch := s.waiting
	s.waiting = nil
	go func() {
		values := map[string][]span{}
		start := time.Now()
		for _, line := range batch {
			values[line] = highlight(s.rules, line)
			if time.Since(start) > 100*time.Millisecond {
				break
			}
		}
		s.tab.ui.post(func() {
			if len(s.cache) > 2000 {
				clear(s.cache)
			}
			for _, line := range batch {
				if spans, ok := values[line]; ok {
					s.cache[line] = spans
				} else {
					delete(s.cache, line)
				}
			}
			if len(s.waiting) > 0 {
				s.run()
			} else {
				s.busy = false
			}
		})
	}()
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
