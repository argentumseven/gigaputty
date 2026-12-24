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
	std *regexp.Regexp
	bt  *regexp2.Regexp
}

// Compile parses a pattern. Matching ignores case unless matchCase is set.
func Compile(pattern string, matchCase bool) (*Regexp, error) {
	flags := "(?m)"
	if !matchCase {
		flags = "(?mi)"
	}
	std, err := regexp.Compile(flags + pattern)
	if err == nil {
		return &Regexp{std: std}, nil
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
	return &Regexp{bt: bt}, nil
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
