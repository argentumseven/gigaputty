package rx

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// A regular expression as a row of pieces that can be changed one at a time.
// Print(Parse(x)) is always exactly x, so nothing that somebody wrote by hand
// is ever rearranged.

// Known is a ready-made piece.
type Known struct{ ID, Label, Group, Src string }

//go:embed known.json
var knownFile []byte

// KnownPieces are the ready-made pieces, such as an IPv4 address.
var KnownPieces = sync.OnceValue(func() []Known {
	var l []Known
	if err := json.Unmarshal(knownFile, &l); err != nil {
		panic(err)
	}
	return l
})

// Piece is one part of an expression. Kind is text, class, set, any, edge,
// group, known or raw.
type Piece struct {
	Kind string
	Src  string // without the repetition; empty for groups, whose parts are in Alts
	Q    string // the repetition as written: "", "+", "*?", "{2,3}"
	Open string
	Alts Pattern
}

// Pattern is a whole expression. More than one entry means a|b at the top.
type Pattern [][]Piece

// PatternError tells what is wrong in words, and where.
type PatternError struct {
	Text string
	At   int
}

func (e *PatternError) Error() string { return e.Text }

var (
	quantifier = regexp.MustCompile(`^(?:[*+?]|\{\d+(?:,\d*)?\})\??`)
	opening    = regexp.MustCompile(`^\((?:\?(?:#[^)]*\)|[a-zA-Z-]+\)|[a-zA-Z-]+:|[:>=!]|<[=!]|P?<[A-Za-z_]\w*>|'[A-Za-z_]\w*'))?`)
	classRe    = regexp.MustCompile(`^\\[dDwWsS]`)
	edgeRe     = regexp.MustCompile(`^\\[bB]`)
	rawRe      = regexp.MustCompile(`^\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|c[A-Za-z]|[pP]\{\w+\}|k<\w+>|\d+|[A-Za-z])`)
	textRe     = regexp.MustCompile(`^(?:\\[^A-Za-z0-9]|[^\\^$.*+?()\[|])`)
	nameRe     = regexp.MustCompile(`^\(\?P?[<']([A-Za-z_]\w*)[>']$`)
	backRe     = regexp.MustCompile(`^\\(?:k<(\w+)>|(\d+))$`)
)

type reader struct {
	s string
	i int
}

// Parse takes an expression apart.
func Parse(source string) (p Pattern, err error) {
	defer func() {
		if e, ok := recover().(*PatternError); ok {
			p, err = nil, e
		}
	}()
	r := &reader{s: source}
	return r.alts(0), nil
}

func (r *reader) fail(at int, format string, args ...any) {
	panic(&PatternError{fmt.Sprintf(format, args...), at})
}

func (r *reader) alts(depth int) Pattern {
	out := Pattern{{}}
	for {
		if r.i >= len(r.s) {
			if depth > 0 {
				r.fail(len(r.s), "A ( is never closed")
			}
			return out
		}
		switch r.s[r.i] {
		case ')':
			if depth == 0 {
				r.fail(r.i, "This ) has no (")
			}
			return out
		case '|':
			r.i++
			out = append(out, []Piece{})
			continue
		}
		out[len(out)-1] = append(out[len(out)-1], r.atom(depth)...)
	}
}

func (r *reader) repeat() string {
	m := quantifier.FindString(r.s[r.i:])
	r.i += len(m)
	return m
}

func (r *reader) one(kind string, length int) []Piece {
	src := r.s[r.i : r.i+length]
	r.i += length
	return []Piece{{Kind: kind, Src: src, Q: r.repeat()}}
}

func (r *reader) atom(depth int) []Piece {
	from, rest := r.i, r.s[r.i:]
	if depth > 200 {
		r.fail(from, "Too many brackets in each other")
	}
	switch c := rest[0]; c {
	case '(':
		m := opening.FindString(rest)
		if strings.HasSuffix(m, ")") {
			return r.one("raw", len(m))
		}
		if m == "(" && strings.HasPrefix(rest, "(?") {
			r.fail(from, "Unknown kind of group")
		}
		r.i += len(m)
		inner := r.alts(depth + 1)
		r.i++
		src := r.s[from:r.i]
		q := r.repeat()
		if slices.ContainsFunc(KnownPieces(), func(k Known) bool { return k.Src == src }) {
			return []Piece{{Kind: "known", Src: src, Q: q}}
		}
		return []Piece{{Kind: "group", Q: q, Open: m, Alts: inner}}
	case '[':
		j := r.i + 1
		for j < len(r.s) && r.s[j] != ']' {
			if r.s[j] == '\\' {
				j++
			}
			j++
		}
		if j >= len(r.s) {
			r.fail(from, "A [ is never closed")
		}
		return r.one("set", j+1-r.i)
	case '.':
		return r.one("any", 1)
	case '^', '$':
		return r.one("edge", 1)
	case '*', '+', '?':
		r.fail(from, "There is nothing before this %c", c)
	case '\\':
		if len(rest) == 1 {
			r.fail(from, `A \ at the end means nothing`)
		}
		if classRe.MatchString(rest) {
			return r.one("class", 2)
		}
		if edgeRe.MatchString(rest) {
			return r.one("edge", 2)
		}
		if m := rawRe.FindString(rest); m != "" {
			return r.one("raw", len(m))
		}
	}
	// Text: as long as possible, but a repetition belongs to its last character only.
	var parts []string
	q := ""
	for r.i < len(r.s) {
		rest := r.s[r.i:]
		m := textRe.FindString(rest)
		if m == "" || len(parts) > 0 && quantifier.MatchString(rest) {
			break
		}
		parts = append(parts, m)
		r.i += len(m)
		if q = r.repeat(); q != "" {
			break
		}
	}
	if len(parts) == 0 { // cannot happen, and must not run forever
		r.fail(from, "This cannot be read")
	}
	if n := len(parts); q != "" && n > 1 {
		return []Piece{{Kind: "text", Src: strings.Join(parts[:n-1], "")}, {Kind: "text", Src: parts[n-1], Q: q}}
	}
	return []Piece{{Kind: "text", Src: strings.Join(parts, ""), Q: q}}
}

func (p Piece) String() string {
	if p.Kind == "group" {
		return p.Open + p.Alts.String() + ")" + p.Q
	}
	return p.Src + p.Q
}

func (p Pattern) String() string {
	var b strings.Builder
	for i, a := range p {
		if i > 0 {
			b.WriteByte('|')
		}
		for _, x := range a {
			b.WriteString(x.String())
		}
	}
	return b.String()
}

// Row is a pattern with only one choice.
func Row(list []Piece) Pattern { return Pattern{list} }

// Escape makes text match itself. Unlike Quote it leaves alone what needs no
// backslash.
func Escape(s string) string {
	var b strings.Builder
	for _, c := range s {
		if strings.ContainsRune(`\^$.*+?()[]{}|`, c) {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// Plain is the text that an escaped text matches.
func Plain(src string) string {
	var b strings.Builder
	esc := false
	for _, c := range src {
		if c == '\\' && !esc {
			esc = true
			continue
		}
		esc = false
		b.WriteRune(c)
	}
	return b.String()
}

// Repeat is how often a piece may come. Max -1 has no limit.
type Repeat struct {
	Min, Max int
	Lazy     bool
}

func (p Piece) Repeat() Repeat {
	s, lazy := p.Q, len(p.Q) > 1 && strings.HasSuffix(p.Q, "?")
	if lazy {
		s = s[:len(s)-1]
	}
	switch s {
	case "":
		return Repeat{1, 1, lazy}
	case "?":
		return Repeat{0, 1, lazy}
	case "*":
		return Repeat{0, -1, lazy}
	case "+":
		return Repeat{1, -1, lazy}
	}
	a, b, both := strings.Cut(strings.Trim(s, "{}"), ",")
	least, _ := strconv.Atoi(a)
	switch {
	case !both:
		return Repeat{least, least, lazy}
	case b == "":
		return Repeat{least, -1, lazy}
	}
	most, _ := strconv.Atoi(b)
	return Repeat{least, most, lazy}
}

func (r Repeat) source() string {
	s := ""
	switch {
	case r.Min == 1 && r.Max == 1:
	case r.Min == 0 && r.Max == 1:
		s = "?"
	case r.Min == 0 && r.Max == -1:
		s = "*"
	case r.Min == 1 && r.Max == -1:
		s = "+"
	case r.Max == -1:
		s = fmt.Sprintf("{%d,}", r.Min)
	case r.Min == r.Max:
		s = fmt.Sprintf("{%d}", r.Min)
	default:
		s = fmt.Sprintf("{%d,%d}", r.Min, r.Max)
	}
	if s != "" && r.Lazy && r.Min != r.Max {
		s += "?"
	}
	return s
}

// WithRepeat is the piece with another repetition. Longer text is grouped first.
func (p Piece) WithRepeat(r Repeat) Piece {
	q := r.source()
	if q != "" && p.Kind == "text" && utf8.RuneCountInString(Plain(p.Src)) > 1 {
		p.Q = ""
		return Piece{Kind: "group", Q: q, Open: "(?:", Alts: Pattern{{p}}}
	}
	p.Q = q
	return p
}

// Name is the name that a piece is kept under.
func (p Piece) Name() string {
	if p.Kind == "group" {
		if m := nameRe.FindStringSubmatch(p.Open); m != nil {
			return m[1]
		}
	}
	return ""
}

// WithName keeps a piece under a name. An empty name stops that.
func (p Piece) WithName(name string) []Piece {
	if p.Kind == "group" && (p.Name() != "" || p.Open == "(" || p.Open == "(?:") {
		if name != "" {
			p.Open = "(?<" + name + ">"
			return []Piece{p}
		}
		if len(p.Alts) == 1 && p.Q == "" {
			return p.Alts[0]
		}
		p.Open = "(?:"
		return []Piece{p}
	}
	if name == "" {
		return []Piece{p}
	}
	return []Piece{{Kind: "group", Open: "(?<" + name + ">", Alts: Pattern{{p}}}}
}

// Unwrap returns the name of a piece and the piece without it, which is what
// an editor works on.
func (p Piece) Unwrap() (name string, inner Piece, wrapped bool) {
	name = p.Name()
	if name != "" && p.Q == "" && len(p.Alts) == 1 && len(p.Alts[0]) == 1 {
		return name, p.Alts[0][0], true
	}
	return name, p, false
}

// Rewrap puts a changed inner piece in the place of the old one.
func (p Piece) Rewrap(inner Piece) Piece {
	if _, _, wrapped := p.Unwrap(); !wrapped {
		return inner
	}
	p.Alts = Pattern{{inner}}
	return p
}

var classWords = map[string][2]string{
	`\d`: {"Digit", "Number"}, `\D`: {"Not a digit", "No digits"}, `\w`: {"Letter or digit", "Word"}, `\W`: {"Not a letter", "No letters"},
	`\s`: {"Blank", "Blanks"}, `\S`: {"Not blank", "Non-blank text"}, `.`: {"Any character", "Anything"},
}
var edgeWords = map[string]string{"^": "Line start", "$": "Line end", `\b`: "Word edge", `\B`: "Inside a word"}
var groupWords = map[string]string{"(?=": "Followed by", "(?!": "Not followed by", "(?<=": "Comes after", "(?<!": "Not after", "(?>": "All of"}
var rawWords = map[string]string{"(?i)": "Ignore case", `\t`: "Tab", `\n`: "New line", `\r`: "Carriage return"}

func (r Repeat) words() string {
	s := ""
	switch {
	case r.Min == 1 && r.Max == 1:
		return ""
	case r.Min == 0 && r.Max == 1:
		s = "optional"
	case r.Max == -1 && r.Min == 0:
		s = "any number"
	case r.Max == -1 && r.Min == 1:
		s = "one or more"
	case r.Max == -1:
		s = fmt.Sprintf("%d or more", r.Min)
	case r.Min == r.Max:
		s = fmt.Sprintf("%d times", r.Min)
	default:
		s = fmt.Sprintf("%d to %d times", r.Min, r.Max)
	}
	if r.Lazy {
		s += ", as few as possible"
	}
	return s
}

func blanks(s string) string { return strings.ReplaceAll(s, " ", "␣") }

// Words says what a piece matches.
func (p Piece) Words() (label, note string) {
	r := p.Repeat()
	note = r.words()
	switch p.Kind {
	case "text":
		return blanks(Plain(p.Src)), note
	case "class", "any":
		w := classWords[p.Src]
		if p.Q == "" {
			return w[0], ""
		}
		if r.Max == -1 && r.Min <= 1 {
			var l []string
			if r.Min == 0 && p.Kind != "any" {
				l = append(l, "or nothing")
			}
			if r.Lazy {
				l = append(l, "as little as possible")
			}
			return w[1], strings.Join(l, ", ")
		}
		return w[0], note
	case "set":
		if rest, not := strings.CutPrefix(p.Src, "[^"); not {
			return "Anything except " + blanks(strings.TrimSuffix(rest, "]")), note
		}
		return "Any of " + blanks(p.Src[1:len(p.Src)-1]), note
	case "edge":
		return edgeWords[p.Src], note
	case "known":
		for _, k := range KnownPieces() {
			if k.Src == p.Src {
				return k.Label, note
			}
		}
	case "raw":
		if m := backRe.FindStringSubmatch(p.Src); m != nil {
			if m[1] != "" {
				return "Same as " + m[1], note
			}
			return "Same as capture " + m[2], note
		}
		if s, ok := strings.CutPrefix(p.Src, "(?#"); ok {
			return "Comment", strings.TrimSuffix(s, ")")
		}
		if w := rawWords[p.Src]; w != "" {
			return w, note
		}
	case "group":
		inner := p.Alts.Words()
		if name := p.Name(); name != "" {
			return name, strings.Trim(inner+", "+note, ", ")
		}
		if lead := groupWords[p.Open]; lead != "" {
			return lead + " " + inner, note
		}
		return inner, note
	}
	return p.Src, note
}

// Words is a whole pattern in a line.
func (p Pattern) Words() string {
	var alts []string
	for _, a := range p {
		var l []string
		for _, x := range a {
			label, _ := x.Words()
			l = append(l, label)
		}
		alts = append(alts, strings.Join(l, " "))
	}
	return strings.Join(alts, " or ")
}

// Hit is a part of a line that a piece of the top level matched. Pieces are
// counted across the choices.
type Hit struct{ Piece, Start, End int }

// Locate finds what each piece matched in a line, for every match. ok is
// false when the pattern cannot be used.
func (p Pattern) Locate(line string, matchCase bool) (hits []Hit, matches [][2]int, ok bool) {
	src := p.String()
	// Numbered references would point at the groups that are added here.
	if !regexp.MustCompile(`\\\d`).MatchString(src) {
		var b strings.Builder
		n := 0
		for i, a := range p {
			if i > 0 {
				b.WriteByte('|')
			}
			for _, x := range a {
				if x.Kind == "raw" && strings.HasPrefix(x.Src, "(?") {
					b.WriteString(x.String()) // a switch such as (?i) counts for all that follows
				} else {
					fmt.Fprintf(&b, "(?<gp__%d>%s)", n, x)
				}
				n++
			}
		}
		src = b.String()
	}
	re, err := Compile(src, matchCase)
	if err != nil {
		return nil, nil, false
	}
	for _, m := range re.All(line, 100) {
		matches = append(matches, [2]int{m.Start, m.End})
		for _, g := range m.Groups {
			if s, ok := strings.CutPrefix(g.Name, "gp__"); ok && g.End > g.Start {
				n, _ := strconv.Atoi(s)
				hits = append(hits, Hit{n, g.Start, g.End})
			}
		}
	}
	return hits, matches, true
}

// Match is one place where a pattern matched.
type Match struct {
	Start, End int
	Groups     []Group
}

// Group is a part that was kept.
type Group struct {
	Name       string
	Start, End int
}

// All returns the matches in s that are not empty, at most limit.
func (r *Regexp) All(s string, limit int) []Match {
	var out []Match
	if r.std != nil {
		names := r.std.SubexpNames()
		for _, at := range r.std.FindAllStringSubmatchIndex(s, -1) {
			if at[0] == at[1] {
				continue
			}
			m := Match{Start: at[0], End: at[1]}
			for i := 1; i < len(at)/2; i++ {
				if at[i*2] >= 0 {
					m.Groups = append(m.Groups, Group{names[i], at[i*2], at[i*2+1]})
				}
			}
			if out = append(out, m); len(out) >= limit {
				break
			}
		}
		return out
	}
	m, err := r.bt.FindStringMatch(s)
	for m != nil && err == nil && len(out) < limit {
		if at, n := m.ByteRange(); n > 0 {
			v := Match{Start: at, End: at + n}
			for i, g := range m.Groups() {
				if i > 0 && len(g.Captures) > 0 {
					at, n := g.ByteRange()
					v.Groups = append(v.Groups, Group{g.Name, at, at + n})
				}
			}
			out = append(out, v)
		}
		m, err = r.bt.FindNextMatch(m)
	}
	return out
}

// Choice is something that can be put into a pattern.
type Choice struct{ Label, Group, Src string }

// Choices are all of them, in the order they are offered.
var Choices = sync.OnceValue(func() []Choice {
	l := []Choice{
		{"Number", "Common", `\d+`}, {"Word", "Common", `\w+`}, {"Non-blank text", "Common", `\S+`}, {"Blanks", "Common", `\s+`},
		{"Anything", "Common", `.*?`}, {"Text…", "Common", `text`}, {"One of…", "Common", `(?:up|down)`}, {"Any of…", "Common", `[a-z0-9]+`},
	}
	for _, group := range [][2]string{{"Network", "Network"}, {"Common", "More"}} {
		for _, k := range KnownPieces() {
			if k.Group == group[0] {
				l = append(l, Choice{k.Label, group[1], k.Src})
			}
		}
	}
	return append(l, Choice{"Line start", "Position", `^`}, Choice{"Line end", "Position", `$`}, Choice{"Word edge", "Position", `\b`},
		Choice{"Followed by…", "Position", `(?=text)`}, Choice{"Not followed by…", "Position", `(?!text)`})
})

type example struct {
	src string
	re  *Regexp
}

var examples = sync.OnceValue(func() []example {
	var l []example
	for _, k := range KnownPieces() {
		if k.ID == "host" || k.ID == "vlan" || k.ID == "prompt" {
			continue
		}
		if re, err := Compile(`\A(?:`+k.Src+`)`, true); err == nil {
			l = append(l, example{k.Src, re})
		}
	}
	return l
})

var wordOrSign = regexp.MustCompile(`^(?:[A-Za-z_]\w*|\d\w*|(?s:.))`)

// FromExample returns pieces that match text like the example: 10.0.0.1
// becomes an IPv4 address.
func FromExample(text string) []Piece {
	word := func(c byte) bool {
		return c == '_' || c < 128 && (unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c)))
	}
	src := ""
	for i := 0; i < len(text); {
		rest := text[i:]
		fresh := i == 0 || !word(text[i-1])
		best, use := 0, ""
		if fresh {
			for _, k := range examples() {
				if g, end := k.re.Find(rest); g != nil && end > best && (end == len(rest) || !word(rest[end])) {
					best, use = end, k.src
				}
			}
		}
		if n := len(rest) - len(strings.TrimLeftFunc(rest, unicode.IsSpace)); n > 0 {
			best, use = n, `\s+`
		} else if n := len(rest) - len(strings.TrimLeft(rest, "0123456789")); best == 0 && fresh && n > 0 && (n == len(rest) || !word(rest[n])) {
			best, use = n, `\d+`
		} else if best == 0 {
			m := wordOrSign.FindString(rest)
			best, use = len(m), Escape(m)
		}
		src += use
		i += best
	}
	p, err := Parse(src)
	if err != nil {
		return nil
	}
	return p[0]
}
