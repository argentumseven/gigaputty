// Package textstream turns terminal output into plain text lines.
//
// It applies the control characters that matter for a single line (carriage
// return, backspace, erase, insert and delete), so a log contains what the
// user saw rather than what was typed and corrected.
package textstream

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/rx"
)

const (
	maxLines = 20000
	maxLine  = 16 << 10
)

type state int

const (
	sText state = iota
	sEsc
	sCSI
	sString    // OSC, DCS, APC, PM
	sStringEsc // ESC inside a string
	sSkip      // one more byte, e.g. charset designation
)

// Stream collects lines. The zero value is ready to use.
type Stream struct {
	mu      sync.Mutex
	st      state
	params  []byte
	line    []rune
	col     int
	alt     bool // full screen application
	saved   int  // column before it started
	partial []byte

	lines   []string
	blanks  [64]int // at the end of the last lines, which are kept without them
	times   []int64 // when each of them was finished, in milliseconds
	base    int     // index of lines[0]
	cols    int     // width of the terminal, 0 when it is not known
	changed chan struct{}
	last    time.Time

	// OnLine is called for every finished line, without locks held by the
	// caller but from within Write.
	OnLine func(string)
}

// Resize tells how wide the terminal is. A line that is longer goes on in the
// next row, and the cursor moves within these rows.
func (s *Stream) Resize(cols int) {
	s.mu.Lock()
	s.cols = max(cols, 0)
	s.mu.Unlock()
}

// row is where the row of the cursor starts in the line. After the last column
// the cursor is still in this row.
func (s *Stream) row() int {
	if s.cols < 2 || s.col == 0 {
		return 0
	}
	return (s.col - 1) / s.cols * s.cols
}

// Pos is a place in the stream.
type Pos struct{ Line, Col int }

// Write processes UTF-8 output.
func (s *Stream) Write(p []byte) {
	done, fn := s.write(p)
	if fn != nil {
		for _, l := range done {
			fn(l)
		}
	}
}

// write returns the lines that were finished, and who wants to know them.
func (s *Stream) write(p []byte) (done []string, fn func(string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.partial) > 0 {
		p = append(s.partial, p...)
		s.partial = nil
	}
	for len(p) > 0 {
		r, n := utf8.DecodeRune(p)
		if r == utf8.RuneError && n == 1 && !utf8.FullRune(p) {
			s.partial = append([]byte(nil), p...)
			break
		}
		p = p[n:]
		if l, ok := s.put(r); ok {
			done = append(done, l)
		}
	}
	s.last = time.Now()
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
	return done, s.OnLine
}

func (s *Stream) put(r rune) (string, bool) {
	switch s.st {
	case sEsc:
		s.st = sText
		switch r {
		case '[':
			s.st, s.params = sCSI, s.params[:0]
		case ']', 'P', '_', '^', 'X':
			s.st = sString
		case '(', ')', '*', '+', '#', '%', ' ':
			s.st = sSkip
		case 0x1b:
			s.st = sEsc
		}
		return "", false
	case sSkip:
		s.st = sText
		return "", false
	case sString:
		if r == 0x07 || r == 0x9c || r == 0x18 {
			s.st = sText
		} else if r == 0x1b {
			s.st = sStringEsc
		}
		return "", false
	case sStringEsc:
		s.st = sText
		if r != '\\' {
			s.st = sEsc
			return s.put(r)
		}
		return "", false
	case sCSI:
		if r >= 0x40 && r <= 0x7e {
			s.st = sText
			s.csi(byte(r))
		} else if r == 0x1b {
			s.st = sEsc
		} else if r < 0x80 && len(s.params) < 64 {
			s.params = append(s.params, byte(r))
		}
		return "", false
	}
	switch {
	case r == 0x1b:
		s.st = sEsc
	case r == '\n':
		if s.alt {
			return "", false
		}
		return s.finish(), true
	case r == '\r':
		s.col = s.row()
	case r == '\b':
		if s.col > s.row() {
			s.col--
		}
	case r == '\t':
		for n := 8 - s.col%8; n > 0; n-- {
			s.char(' ')
		}
	case r < 0x20 || r == 0x7f:
	default:
		s.char(r)
		if len(s.line) >= maxLine {
			return s.finish(), true
		}
	}
	return "", false
}

func (s *Stream) char(r rune) {
	if s.alt {
		return
	}
	for len(s.line) < s.col {
		s.line = append(s.line, ' ')
	}
	if s.col < len(s.line) {
		s.line[s.col] = r
	} else {
		s.line = append(s.line, r)
	}
	s.col++
}

func (s *Stream) finish() string {
	l := strings.TrimRight(string(s.line), " ")
	s.blanks[(s.base+len(s.lines))%len(s.blanks)] = len(s.line) - len([]rune(l))
	s.line, s.col = s.line[:0], 0
	s.lines, s.times = append(s.lines, l), append(s.times, time.Now().UnixMilli())
	if len(s.lines) > maxLines+1000 {
		s.lines = append([]string(nil), s.lines[1000:]...)
		s.times = append([]int64(nil), s.times[1000:]...)
		s.base += 1000
	}
	return l
}

func (s *Stream) csi(final byte) {
	p := string(s.params)
	if strings.HasPrefix(p, "?") {
		if final == 'h' || final == 'l' {
			for _, m := range strings.Split(p[1:], ";") {
				if m == "1049" || m == "47" || m == "1047" {
					if on := final == 'h'; on != s.alt {
						s.alt = on
						s.saved, s.col = s.col, s.saved
					}
				}
			}
		}
		return
	}
	if s.alt {
		return
	}
	first, _, _ := strings.Cut(p, ";")
	n, _ := strconv.Atoi(first)
	one := min(max(n, 1), maxLine)
	row, end := s.row(), len(s.line) // the row of the cursor
	if s.cols > 1 {
		end = min(row+s.cols, end)
	}
	switch final {
	case 'A':
		if s.cols > 1 && s.col >= s.cols {
			s.col = max(s.col-one*s.cols, s.col%s.cols)
		}
	case 'B':
		if s.cols > 1 && s.col+one*s.cols <= len(s.line)+s.cols {
			s.col += one * s.cols
		}
	case 'C':
		s.col = min(s.col+one, maxLine)
	case 'D':
		s.col = max(s.col-one, row)
	case 'G':
		s.col = min(row+one-1, maxLine)
	case 'K':
		from, to := s.col, end
		if n == 1 {
			from, to = row, min(s.col+1, end)
		} else if n == 2 {
			from = row
		}
		for i := from; i < to; i++ {
			s.line[i] = ' '
		}
		if n != 1 && to == len(s.line) && from < to {
			s.line = s.line[:from]
		}
	case 'P':
		if s.col < len(s.line) {
			s.line = append(s.line[:s.col], s.line[min(s.col+one, len(s.line)):]...)
		}
	case '@':
		if s.col < len(s.line) {
			// What is pushed out of the longest line is gone.
			old := len(s.line)
			blanks := min(one, 1000, maxLine-s.col)
			s.line = append(s.line, make([]rune, max(0, min(blanks, maxLine-old)))...)
			copy(s.line[s.col+blanks:], s.line[s.col:old])
			for i := range blanks {
				s.line[s.col+i] = ' '
			}
		}
	case 'X':
		for i := s.col; i < s.col+one && i < len(s.line); i++ {
			s.line[i] = ' '
		}
	case 'H', 'f', 'J':
		if final == 'J' && n == 0 { // what is after the cursor
			s.line = s.line[:min(s.col, len(s.line))]
		} else if (final == 'J' && n >= 2) || (final != 'J' && n <= 1) {
			s.line, s.col = s.line[:0], 0
		}
	}
}

// Flush finishes the current line if it holds text.
func (s *Stream) Flush() {
	s.mu.Lock()
	text := ""
	ok := len(strings.TrimSpace(string(s.line))) > 0
	if ok {
		text = s.finish()
	}
	s.st, s.alt = sText, false
	fn := s.OnLine
	s.mu.Unlock()
	if ok && fn != nil {
		fn(text)
	}
}

// Current returns the unfinished line, normally the prompt with any input.
func (s *Stream) Current() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.line)
}

// FullScreen reports whether an application uses the alternate screen.
func (s *Stream) FullScreen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.alt
}

// Mark returns the current end of the stream.
func (s *Stream) Mark() Pos {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Pos{s.base + len(s.lines), len(s.line)}
}

// Cursor returns where the next character goes. That is before the end when a part
// of the line was erased, because blanks stay there.
func (s *Stream) Cursor() Pos {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor()
}

// InputLine snapshots the cursor and its row together. A pager can be erased
// and replaced by the first line of the next page between separate reads.
func (s *Stream) InputLine() (pos Pos, line string, alternate bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor(), string(s.line), s.alt
}

func (s *Stream) cursor() Pos {
	return Pos{s.base + len(s.lines), min(s.col, len(s.line))}
}

func (s *Stream) from(p Pos) []string {
	i := max(p.Line-s.base, 0)
	if i > len(s.lines) {
		return nil
	}
	out := append(append([]string(nil), s.lines[i:]...), string(s.line))
	if p.Line >= s.base {
		r := []rune(out[0])
		out[0] = string(r[min(max(p.Col, 0), len(r)):])
	}
	return out
}

// Since returns the text after p.
func (s *Stream) Since(p Pos) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.from(p), "\n")
}

// Exact is like Since, with the blanks at the end of the last lines, which are
// not kept otherwise.
func (s *Stream) Exact(p Pos) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.from(p)
	first := s.base + len(s.lines) - (len(out) - 1)
	for i := max(len(out)-1-len(s.blanks), 0); i < len(out)-1; i++ {
		n := s.blanks[(first+i)%len(s.blanks)]
		if i == 0 && first == p.Line { // some of them may be before p
			n = min(n, max(len([]rune(s.lines[first-s.base]))+n-p.Col, 0))
		}
		out[i] += strings.Repeat(" ", n)
	}
	return strings.Join(out, "\n")
}

// Line is a finished line and when it was finished.
type Line struct {
	Text string
	At   int64 // milliseconds since 1970
}

// Lines returns the finished lines from one on, as far as they are still there,
// and where the first of them is. oldest is where the first one in memory is.
func (s *Stream) Lines(from int) (first int, lines []Line, oldest int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := min(max(from-s.base, 0), len(s.lines))
	lines = make([]Line, len(s.lines)-i)
	for k := range lines {
		lines[k] = Line{s.lines[i+k], s.times[i+k]}
	}
	return s.base + i, lines, s.base
}

// Drop forgets the finished lines. Places in the stream stay what they are.
func (s *Stream) Drop() { s.Purge(nil) }

// Purge also clears an unfinished line unless it is a bare prompt.
func (s *Stream) Purge(keep func(string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.base += len(s.lines)
	s.lines, s.times = nil, nil
	if keep != nil && !keep(string(s.line)) {
		s.line, s.col, s.partial, s.params, s.st = nil, 0, nil, nil, sText
	}
}

// Tail returns the last n lines including the current one.
func (s *Stream) Tail(n int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.from(Pos{Line: s.base + len(s.lines) - max(n-1, 0)}), "\n")
}

// Match is the result of a wait.
type Match struct {
	Index  int      `json:"index"` // which pattern matched
	Text   string   `json:"text"`
	Groups []string `json:"groups"`
	Before string   `json:"before"` // output between the start and the match
	Next   Pos      `json:"-"`
}

// find looks from p on, but not at lines before seen, where nothing was found
// before. It returns the first line that it has to see again: a finished line
// does not change any more, the last one can.
func (s *Stream) find(p Pos, seen int, res []*rx.Regexp) (*Match, int) {
	end := s.base + len(s.lines)
	first := max(p.Line, s.base)
	for i := max(first, seen); i <= end; i++ {
		var line string
		if i < end {
			line = s.lines[i-s.base]
		} else {
			line = string(s.line)
		}
		if i == p.Line {
			r := []rune(line)
			line = string(r[min(max(p.Col, 0), len(r)):])
		}
		for k, re := range res {
			l := line
			g, to := re.Find(l)
			if g == nil && i == end {
				// Many prompts have a blank at the end, which nobody sees. A line that
				// is finished does not have it any more.
				l = strings.TrimRight(l, " ")
				g, to = re.Find(l)
			}
			if g == nil {
				continue
			}
			before := append(s.from(p)[:i-first:i-first], strings.TrimSuffix(l[:to], g[0]))
			next := Pos{Line: i, Col: utf8.RuneCountInString(l[:to])}
			if i == p.Line {
				next.Col += p.Col
			}
			return &Match{Index: k, Text: g[0], Groups: g, Before: strings.Join(before, "\n"), Next: next}, 0
		}
	}
	return nil, end
}

func (s *Stream) wait() <-chan struct{} {
	if s.changed == nil {
		s.changed = make(chan struct{})
	}
	return s.changed
}

// Next returns the unfinished line, how long nothing has come, and what is closed
// when something comes.
func (s *Stream) Next() (line string, quiet time.Duration, more <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.line), time.Since(s.last), s.wait()
}

// Wait blocks until a line after p matches one of the patterns. Patterns see
// one line at a time.
func (s *Stream) Wait(ctx context.Context, p Pos, res ...*rx.Regexp) (*Match, error) {
	seen := 0
	for {
		s.mu.Lock()
		var m *Match
		m, seen = s.find(p, seen, res)
		ch := s.wait()
		s.mu.Unlock()
		if m != nil {
			return m, nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// WaitIdle blocks until the unfinished line satisfies ok and no output arrived
// for the quiet period.
func (s *Stream) WaitIdle(ctx context.Context, quiet time.Duration, ok func(line string) bool) error {
	for {
		s.mu.Lock()
		line, idle, ch := string(s.line), time.Since(s.last), s.wait()
		s.mu.Unlock()
		var timer <-chan time.Time
		if ok == nil || ok(line) {
			if idle >= quiet {
				return nil
			}
			timer = time.After(quiet - idle)
		}
		select {
		case <-ch:
		case <-timer:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
