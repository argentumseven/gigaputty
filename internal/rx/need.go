package rx

import (
	"regexp/syntax"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Most lines of a console contain nothing that most patterns look for. A
// pattern that can only match text with certain letters next to each other is
// skipped on a line without them, which is far cheaper than running it.

// Line is a line of text, prepared for many patterns.
type Line struct {
	Text  string
	any   bool // an unusual letter that folds to an ASCII one
	wide  bool // anything beyond ASCII
	one   [2]uint64
	pairs [256]uint64
}

func pair(a, b byte) uint16 { return uint16(a&127)<<7 | uint16(b&127) }

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		c += 'a' - 'A'
	}
	return c
}

// Read prepares a line. A Line can be reused for the next one.
func (l *Line) Read(s string) *Line {
	*l = Line{Text: s}
	last := byte(utf8.RuneSelf)
	for i := range len(s) {
		c := lower(s[i])
		if c < utf8.RuneSelf {
			l.one[c>>6] |= 1 << (c & 63)
			if last < utf8.RuneSelf {
				p := pair(last, c)
				l.pairs[p>>6] |= 1 << (p & 63)
			}
		}
		last = c
		l.wide = l.wide || c >= utf8.RuneSelf
	}
	// The long s and the Kelvin sign match s and k when case is ignored.
	l.any = l.wide && strings.ContainsAny(s, "ſK")
	return l
}

// May reports whether the pattern can match the line at all.
func (r *Regexp) May(l *Line) bool {
	// The backtracking engine has digits and letters of all scripts.
	if len(r.need) == 0 || l.any || l.wide && r.bt != nil {
		return true
	}
next:
	for _, n := range r.need {
		if n.one != 0 {
			if l.one[n.one>>6]&(1<<(n.one&63)) != 0 {
				return true
			}
			continue
		}
		for _, p := range n.pairs {
			if l.pairs[p>>6]&(1<<(p&63)) == 0 {
				continue next
			}
		}
		return true
	}
	return false
}

type need struct {
	one   byte // a single letter, or
	pairs []uint16
}

// needs returns texts of which every match contains at least one, or nil when
// there is nothing to say about the pattern.
func needs(pattern string, matchCase bool) []need {
	flags := syntax.Perl &^ syntax.OneLine
	if !matchCase {
		flags |= syntax.FoldCase
	}
	re, err := syntax.Parse(pattern, flags)
	if err != nil {
		// Without some of its conditions a pattern matches more, never less, so
		// what it needs then still holds.
		plain, ok := plainer(pattern)
		if !ok {
			return nil
		}
		if re, err = syntax.Parse(plain, flags); err != nil {
			return nil
		}
	}
	found := study(re).best()
	var out []need
	for _, s := range found {
		n := need{}
		if len(s) == 1 {
			n.one = s[0]
		}
		for i := 1; i < len(s); i++ {
			n.pairs = append(n.pairs, pair(s[i-1], s[i]))
		}
		out = append(out, n)
	}
	return out
}

const maxTexts = 64

// facts are what is known about the texts that a part of a pattern matches.
type facts struct {
	exact []string // all of them, when there are few
	some  []string // each contains one of these
}

// worth compares two lists. A list is as good as its shortest text.
func worth(list []string) int {
	if len(list) == 0 {
		return 0
	}
	n := 8
	for _, s := range list {
		n = min(n, len(s))
	}
	return n*maxTexts*2 - len(list)
}

func (f facts) best() []string {
	if worth(f.exact) > worth(f.some) && worth(f.exact) > 0 {
		for _, s := range f.exact {
			if s == "" {
				return f.some
			}
		}
		return f.exact
	}
	return f.some
}

func study(re *syntax.Regexp) facts {
	switch re.Op {
	case syntax.OpEmptyMatch, syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return facts{exact: []string{""}}
	case syntax.OpLiteral:
		// Only the ASCII parts are looked up.
		s := string(re.Rune)
		if i := strings.IndexFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }); i >= 0 {
			longest := ""
			for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) {
				if len(part) > len(longest) {
					longest = part
				}
			}
			if longest == "" {
				return facts{}
			}
			return facts{some: []string{strings.ToLower(longest)}}
		}
		return facts{exact: []string{strings.ToLower(s)}}
	case syntax.OpCharClass:
		var set []string
		for i := 0; i < len(re.Rune); i += 2 {
			if re.Rune[i+1] >= utf8.RuneSelf {
				// The only ones that a letter folds to are handled in Line.
				if re.Rune[i] == re.Rune[i+1] && (re.Rune[i] == 'ſ' || re.Rune[i] == 'K') {
					continue
				}
				return facts{}
			}
			if int(re.Rune[i+1]-re.Rune[i])+len(set) >= 16 {
				return facts{}
			}
			for r := re.Rune[i]; r <= re.Rune[i+1]; r++ {
				set = add(set, string(unicode.ToLower(r)))
			}
		}
		return facts{exact: set}
	case syntax.OpCapture:
		f := study(re.Sub[0])
		if strings.HasPrefix(re.Name, ahead) {
			// It is in the line, but not part of the text matched here.
			return facts{exact: []string{""}, some: f.best()}
		}
		return f
	case syntax.OpPlus:
		return facts{some: study(re.Sub[0]).best()}
	case syntax.OpRepeat:
		if re.Min == 0 {
			return facts{}
		}
		f := study(re.Sub[0])
		if re.Min == 1 && re.Max == 1 {
			return f
		}
		return facts{some: f.best()}
	case syntax.OpQuest:
		if f := study(re.Sub[0]); f.exact != nil {
			return facts{exact: add(f.exact, "")}
		}
	case syntax.OpAlternate:
		all, some, exact := []string{}, []string{}, true
		for _, sub := range re.Sub {
			f := study(sub)
			if f.exact == nil {
				exact = false
			}
			best := f.best()
			if best == nil && f.exact == nil {
				return facts{}
			}
			if best == nil {
				some = nil
			} else if some != nil {
				some = add(some, best...)
			}
			all = add(all, f.exact...)
		}
		f := facts{some: some}
		if exact && len(all) <= maxTexts {
			f.exact = all
		}
		if len(f.some) > 4*maxTexts {
			f.some = nil
		}
		return f
	case syntax.OpConcat:
		// Texts that follow each other are joined for as long as they are few.
		run, best, whole := []string{""}, []string(nil), true
		settle := func(list []string) {
			if b := (facts{exact: list}).best(); worth(b) > worth(best) {
				best = b
			}
		}
		for _, sub := range re.Sub {
			f := study(sub)
			if worth(f.some) > worth(best) {
				best = f.some
			}
			if f.exact == nil {
				settle(run)
				run, whole = []string{""}, false
				continue
			}
			if len(run)*len(f.exact) > maxTexts {
				settle(run)
				run, whole = f.exact, false
				continue
			}
			var joined []string
			for _, a := range run {
				for _, b := range f.exact {
					joined = add(joined, a+b)
				}
			}
			run = joined
		}
		settle(run)
		if whole {
			return facts{exact: run, some: best}
		}
		return facts{some: best}
	}
	return facts{}
}

func add(list []string, more ...string) []string {
	out := list[:len(list):len(list)]
next:
	for _, s := range more {
		for _, have := range out {
			if have == s {
				continue next
			}
		}
		out = append(out, s)
	}
	return out
}

// ahead starts the names of the groups that stand for look-around.
const ahead = "ahead"

// plainer rewrites a pattern of the backtracking engine for the other parser.
// What has to be next to a match becomes a group with a name, what must not be
// there is left out. It gives up on anything where the result could match
// less.
func plainer(p string) (string, bool) {
	var b strings.Builder
	depth, class, groups := 0, false, 0 // depth inside a group left out
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c == '\\' && i+1 < len(p) {
			// References to a group are for the other engine only.
			if !class && (p[i+1] >= '1' && p[i+1] <= '9' || p[i+1] == 'k') {
				return "", false
			}
			if depth == 0 {
				b.WriteString(p[i : i+2])
			}
			i++
			continue
		}
		if class {
			if c == '[' && p[i-1] == '-' {
				return "", false // one class minus another
			}
			class = c != ']'
		} else if c == '[' {
			class = true
			// A bracket right after the start is a letter of the class.
			j := i + 1
			if j < len(p) && p[j] == '^' {
				j++
			}
			if j < len(p) && p[j] == ']' {
				if depth == 0 {
					b.WriteString(p[i : j+1])
				}
				i = j
				continue
			}
		} else if c == '(' {
			switch rest := p[i:]; {
			case depth > 0:
				depth++
			case strings.HasPrefix(rest, "(?!"), strings.HasPrefix(rest, "(?<!"):
				depth = 1
				continue
			case strings.HasPrefix(rest, "(?="), strings.HasPrefix(rest, "(?<="):
				b.WriteString("(?P<" + ahead + strconv.Itoa(groups) + ">")
				groups++
				i = i + strings.IndexByte(rest, '=')
				continue
			case strings.HasPrefix(rest, "(?>"):
				// An atomic group matches what the plain one does, or less.
				b.WriteString("(?:")
				i += 2
				continue
			case strings.HasPrefix(rest, "(?("), strings.HasPrefix(rest, "(?#"):
				return "", false
			}
		} else if c == ')' && depth > 0 {
			depth--
			if depth == 0 {
				// A repeated condition would leave its count behind.
				if i+1 < len(p) && strings.IndexByte("*+?{", p[i+1]) >= 0 {
					return "", false
				}
				b.WriteString("(?:)")
			}
			continue
		}
		if depth == 0 {
			b.WriteByte(c)
		}
	}
	return b.String(), depth == 0 && !class
}
