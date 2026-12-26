// Package rx compiles user supplied patterns.
//
// The linear time engine is used whenever it understands the pattern. Patterns
// that need look-around or back-references run on a backtracking engine with a
// time limit, so a bad pattern cannot hang a session.
package rx

import (
	"regexp"
	"time"

	"github.com/dlclark/regexp2/v2"
)

// Regexp is a compiled pattern.
type Regexp struct {
	std  *regexp.Regexp
	bt   *regexp2.Regexp
	need []need
}

// Compile parses a pattern. Matching ignores case unless matchCase is set.
func Compile(pattern string, matchCase bool) (*Regexp, error) {
	flags := "(?m)"
	if !matchCase {
		flags = "(?mi)"
	}
	std, err := regexp.Compile(flags + pattern)
	if err == nil {
		return &Regexp{std: std, need: needs(pattern, matchCase)}, nil
	}
	opt := regexp2.RegexOptions(regexp2.Multiline)
	if !matchCase {
		opt |= regexp2.IgnoreCase
	}
	bt, err2 := regexp2.Compile(pattern, opt)
	if err2 != nil {
		return nil, err
	}
	bt.MatchTimeout = 200 * time.Millisecond
	return &Regexp{bt: bt, need: needs(pattern, matchCase)}, nil
}

// Find returns the groups of the first match and the byte offset after it, or
// nil when there is none.
func (r *Regexp) Find(s string) (groups []string, end int) {
	if r.std != nil {
		loc := r.std.FindStringSubmatchIndex(s)
		if loc == nil {
			return nil, 0
		}
		for i := 0; i < len(loc); i += 2 {
			if loc[i] < 0 {
				groups = append(groups, "")
			} else {
				groups = append(groups, s[loc[i]:loc[i+1]])
			}
		}
		return groups, loc[1]
	}
	m, err := r.bt.FindStringMatch(s)
	if err != nil || m == nil {
		return nil, 0
	}
	for _, g := range m.Groups() {
		groups = append(groups, g.String())
	}
	index, length := m.ByteRange()
	return groups, index + length
}

// Match reports whether s contains a match.
func (r *Regexp) Match(s string) bool { g, _ := r.Find(s); return g != nil }

// Names returns the name of each group, "" for those without one. Index 0 is
// the whole match.
func (r *Regexp) Names() []string {
	if r.std != nil {
		return r.std.SubexpNames()
	}
	names := r.bt.GetGroupNames()
	for i, n := range names {
		if n != "" && n[0] >= '0' && n[0] <= '9' {
			names[i] = ""
		}
	}
	return names
}

// Quote escapes text so that it matches itself.
func Quote(s string) string { return regexp.QuoteMeta(s) }

// Ranges visits the byte range of one capture in every match. Iterating on
// the original text preserves anchors and lookbehind between matches.
func (r *Regexp) Ranges(s string, group int, visit func(int, int)) error {
	if group < 0 || group > len(s)+1024 {
		return nil
	}
	if r.std != nil {
		for _, indexes := range r.std.FindAllStringSubmatchIndex(s, -1) {
			if group < len(indexes)/2 && indexes[group*2] >= 0 {
				visit(indexes[group*2], indexes[group*2+1])
			}
		}
		return nil
	}
	m, err := r.bt.FindStringMatch(s)
	for m != nil && err == nil {
		if g := m.GroupByNumber(group); g != nil && len(g.Captures) > 0 {
			i, n := g.ByteRange()
			visit(i, i+n)
		}
		m, err = r.bt.FindNextMatch(m)
	}
	return err
}
