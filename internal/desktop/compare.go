package desktop

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/diff"
)

func many(n int, one, several string) string {
	if n == 1 {
		return "one " + one
	}
	return thousands(n) + " " + several
}

func thousands(n int) string {
	s := digits(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// A document is an immutable snapshot, never a live tab or a file handle.
// A selection inside a command can retain the original for Full config.
type document struct {
	name   string
	lines  []string
	bytes  int
	origin outputID
	echo   uint64
	blocks []commandBlock // only for reviewed session runs
}
type source struct {
	*document
	excerpt []string
	start   int          // one-based first line of an excerpt
	ignored map[int]bool // copy on write, keyed by original line
}

const (
	maxCompareBytes = 8 << 20
	maxCompareLines = 100000
	maxLineBytes    = 16384
)

func newSource(name, text string) (source, error) {
	if len(text) > maxCompareBytes {
		return source{}, errors.New("choose up to 8 MiB of text")
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return source{}, errors.New("choose a UTF-8 text file")
	}
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if strings.IndexFunc(text, func(r rune) bool {
		return r != '\n' && r != '\t' && needsPasteCheck(r)
	}) >= 0 {
		return source{}, errors.New("text contains invisible formatting or control characters. Choose plain text so every difference can be shown")
	}
	if strings.TrimSpace(text) == "" {
		return source{}, errors.New("there is no text to compare")
	}
	text = strings.TrimSuffix(text, "\n")
	if strings.Count(text, "\n") >= maxCompareLines {
		return source{}, errors.New("choose up to 100,000 lines or select a smaller excerpt")
	}
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		if len(line) > maxLineBytes {
			return source{}, errors.New("a line exceeds 16 KiB. Select a shorter excerpt")
		}
	}
	name, _, _ = cleanText(name)
	return source{document: &document{name: strings.ReplaceAll(name, "\n", " "), lines: lines, bytes: len(text)}}, nil
}

func (s source) same(v source) bool {
	if s.document == nil || v.document == nil {
		return false
	}
	return (s.document == v.document || s.origin.tab != "" && s.origin == v.origin) &&
		s.start == v.start && slices.Equal(s.excerpt, v.excerpt)
}
func (s source) extent(full bool) string {
	if !full && s.start > 0 {
		return fmt.Sprintf("Lines %d–%d", s.start, s.start+len(s.excerpt)-1)
	}
	return many(len(s.lines), "line", "lines")
}
func (s source) visible(full bool) []string {
	if s.start == 0 || full {
		return s.lines
	}
	// Keep the original indices, including partially selected first/last lines.
	a := make([]string, s.start-1+len(s.excerpt))
	copy(a[s.start-1:], s.excerpt)
	return a
}
func (s source) view(full bool) diff.View {
	v := diff.View{Lines: s.visible(full), Ignored: s.ignored}
	from := 1
	if !full && s.start > 0 {
		from = s.start
	}
	v.Numbers = make([]int, len(v.Lines)-from+1)
	for i := range v.Numbers {
		v.Numbers[i] = from + i
	}
	return v
}

type compareState struct {
	sides                          [2]source
	plan                           *comparePlan
	section                        string
	span                           [3]int // side, first and last original line
	full, spaces, metadata, follow bool
	pattern                        string
}

func (v compareState) ready() bool { return v.sides[0].document != nil && v.sides[1].document != nil }
func (v compareState) populated() bool {
	return v.sides[0].document != nil || v.sides[1].document != nil
}
func (v compareState) nextSide() int { return firstInt(v.sides[0].document != nil, 1, 0) }
func (v compareState) clips() bool   { return v.sides[0].start > 0 || v.sides[1].start > 0 }
func (v compareState) skipped() int  { return len(v.sides[0].ignored) + len(v.sides[1].ignored) }
func (v compareState) scoped() bool  { return v.section != "" || v.span[1] > 0 }
func (v compareState) filters() string {
	var f []string
	if v.metadata {
		f = append(f, "Device timestamps and sizes")
	}
	if v.spaces {
		f = append(f, "Spacing")
	}
	if v.pattern != "" {
		f = append(f, "Pattern")
	}
	if len(f) == 0 {
		return "No filters"
	}
	return "Ignoring " + strings.ToLower(strings.Join(f, " · "))
}
func (v compareState) scopeName() string {
	if v.section != "" {
		return v.section
	}
	if v.span[1] > 0 {
		return fmt.Sprintf("%s lines %d–%d", sideNames[v.span[0]], v.span[1], v.span[2])
	}
	if v.clips() && !v.full {
		return "Excerpts"
	}
	return "Full config"
}

var sideNames = [2]string{"Baseline", "Comparison"}

type diffRow struct {
	pair, fold int
	single     int
} // single: side+1 in unified view

type comparing struct {
	compareState
	undo                                 []compareState
	open, expanded, docked, canDock, all bool
	controls                             *keep
	cancel                               func()
	width, layout                        int
	pending                              source // selection taken before docking reflows the terminal
	pendingID                            outputID
	watchAfter, watchSeq                 int
	version                              int
	loading                              [2]*fileRead
	list                                 []diff.Pair
	lines                                [2][]string
	sections                             []string
	changed, removed, added, outside     int
	invalid                              string
	folds                                map[int]bool
	rows                                 []diffRow
	starts                               []int
	at, cols                             int
	unified                              bool
	scroll, preview                      scroll
	revealPair                           int // one-based aligned pair to show after layout
	fullOffset                           float32
	cursor                               [2]int // side, original line
	selection                            [3]int
}

func (x *comparing) remember() {
	x.undo = append(x.undo, x.compareState)
	// Snapshots share immutable documents. Bound both the stack and retained
	// bytes, even if users repeatedly compare large, unrelated files.
	seen := map[*document]bool{}
	used := 0
	for i := len(x.undo) - 1; i >= 0; i-- {
		for _, s := range x.undo[i].sides {
			if s.document != nil && !seen[s.document] {
				seen[s.document] = true
				used += s.bytes
			}
		}
		if used > 32<<20 || len(x.undo)-i > 18 {
			x.undo = slices.Delete(x.undo, 0, i+1)
			break
		}
	}
}
func (x *comparing) resetScope() { x.section = ""; x.span = [3]int{} }
func (x *comparing) replace(v compareState) {
	x.remember()
	x.compareState = v
	x.preview.top()
	x.rebuild(true)
}
func (x *comparing) restore() {
	if n := len(x.undo); n > 0 {
		x.compareState = x.undo[n-1]
		x.follow = false
		x.undo = slices.Delete(x.undo, n-1, n)
		x.rebuild(true)
	}
}
func (x *comparing) swap() {
	x.remember()
	x.sides[0], x.sides[1] = x.sides[1], x.sides[0]
	if x.plan != nil {
		p := *x.plan
		p.targets[0], p.targets[1] = p.targets[1], p.targets[0]
		p.spaces[0], p.spaces[1] = p.spaces[1], p.spaces[0]
		p.platform[0], p.platform[1] = p.platform[1], p.platform[0]
		if p.mode == "same" {
			p.targets[0].Commands = p.targets[1].Commands
		}
		x.plan = &p
	}
	x.span[0] = 1 - x.span[0]
	x.follow = false
	x.rebuild(true)
}
func (x *comparing) setScope(name string, span [3]int) {
	x.remember()
	if !x.scoped() {
		x.fullOffset = x.scroll.off
	}
	x.section, x.span = name, span
	x.rebuild(true)
	if !x.scoped() {
		x.scroll.off = x.fullOffset
	}
}
func (x *comparing) ignore(pair diff.Pair, on bool) {
	x.remember()
	for i, n := range [2]int{pair.A, pair.B} {
		if n == 0 {
			continue
		}
		s := &x.sides[i]
		s.ignored = maps.Clone(s.ignored)
		if on {
			if s.ignored == nil {
				s.ignored = map[int]bool{}
			}
			s.ignored[n] = true
		} else {
			delete(s.ignored, n)
		}
	}
	x.rebuild(false)
}
func (x *comparing) restoreAll() {
	x.remember()
	for i := range x.sides {
		x.sides[i].ignored = nil
	}
	x.rebuild(false)
}
func (x *comparing) ignored(p diff.Pair) bool {
	return x.sides[0].ignored[p.A] || x.sides[1].ignored[p.B]
}
func (x *comparing) changes() int { return x.changed + x.removed + x.added }

// Recompute on an actual input change, never on mouse movement or a cursor blink.
func (x *comparing) rebuild(reset bool) {
	x.pending = source{}
	x.revealPair = 0
	x.version++
	x.loading = [2]*fileRead{}
	x.changed, x.removed, x.added, x.outside = 0, 0, 0, 0
	x.invalid, x.at = "", -1
	x.folds = map[int]bool{}
	x.list, x.rows, x.starts, x.sections = nil, nil, nil, nil
	x.lines = [2][]string{}
	x.selection = [3]int{}
	x.cols = 0
	if reset {
		x.scroll.top()
		x.cursor = [2]int{}
	}
	if !x.ready() {
		return
	}
	key, err := diff.Key(x.spaces, x.pattern)
	if err != nil {
		x.invalid = "Invalid pattern. Check Filters."
		return
	}
	normalize := func(s string) string {
		if x.metadata {
			s = diff.MetadataKey(s)
		}
		return key(s)
	}
	var v [2]diff.View
	var sections [2]map[string][]int
	names := map[string]bool{}
	for i, s := range x.sides {
		v[i] = s.view(x.full)
		x.lines[i] = v[i].Lines
		if !x.clips() || x.full {
			sections[i] = diff.Sections(s.lines)
			for name := range sections[i] {
				names[name] = true
			}
		}
	}
	x.sections = slices.Sorted(maps.Keys(names))
	x.list = diff.Align(v[0], v[1], normalize)
	if x.scoped() {
		if x.section != "" {
			var in [2]map[int]bool
			for i := range v {
				v[i].Numbers = sections[i][x.section]
				in[i] = map[int]bool{}
				for _, n := range v[i].Numbers {
					in[i][n] = true
				}
			}
			for _, p := range x.list {
				if !p.Same && !in[0][p.A] && !in[1][p.B] {
					x.outside++
				}
			}
			x.list = diff.Align(v[0], v[1], normalize)
		} else {
			lo, hi := -1, -1
			for i, p := range x.list {
				n := numberOn(p, x.span[0])
				if n == x.span[1] {
					lo = i
				}
				if n == x.span[2] {
					hi = i
				}
			}
			if lo < 0 || hi < lo {
				x.list = nil
			} else {
				for hi+1 < len(x.list) && numberOn(x.list[hi+1], x.span[0]) == 0 {
					hi++
				}
				for i, p := range x.list {
					if !p.Same && (i < lo || i > hi) {
						x.outside++
					}
				}
				x.list = x.list[lo : hi+1]
			}
		}
	}
	if len(x.list) == 0 {
		x.invalid = "This section is absent from both sources. Show the full config."
		return
	}
	active := 0
	for _, p := range x.list {
		if x.ignored(p) {
			continue
		}
		active++
		switch {
		case p.Same:
		case p.A == 0:
			x.added++
		case p.B == 0:
			x.removed++
		default:
			x.changed++
		}
	}
	if active == 0 {
		x.invalid = "All lines in this view are ignored. Nothing left to compare."
	}
}

func numberOn(p diff.Pair, i int) int {
	if i == 1 {
		return p.B
	}
	return p.A
}
func onlyLine(i, n int) diff.Pair {
	if i == 1 {
		return diff.Pair{B: n}
	}
	return diff.Pair{A: n}
}

func (x *comparing) report() string {
	if x.invalid != "" || x.changes() == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "View: %s\n%s\n", x.scopeName(), x.filters())
	if x.pattern != "" {
		fmt.Fprintf(&b, "Pattern: %q\n", x.pattern)
	}
	for i, s := range x.sides {
		if len(s.ignored) > 0 {
			var nums []string
			for _, n := range slices.Sorted(maps.Keys(s.ignored)) {
				nums = append(nums, digits(n))
			}
			fmt.Fprintf(&b, "Ignored %s lines: %s\n", strings.ToLower(sideNames[i]), strings.Join(nums, ", "))
		}
	}
	name := func(s source) string { return s.name + " · " + s.extent(x.full) }
	b.WriteString(diff.Report(x.lines[0], x.lines[1], x.list, name(x.sides[0]), name(x.sides[1])))
	return b.String()
}
