// Package capture reads the whole answer of a device to a command, page by page.
package capture

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Terminal reads what a device answers to a command, as exactly as it was sent:
// only what a terminal would not show is left out, such as the question for the
// next page and the way it is wiped away again.
type Terminal struct {
	// Send writes to the device.
	Send func(string) error
	// Settle is how long an unfinished line must stay as it is to be a prompt.
	Settle time.Duration
	// Patience is how long a device may say nothing at all.
	Patience time.Duration
	// Optional limits for unattended reads. StopAt rejects an interactive
	// question without trying to answer it or copying it into an error.
	StopAt   func(string) bool
	MaxBytes int

	mu      sync.Mutex
	changed chan struct{}
	last    time.Time
	err     error

	out   []byte // finished lines
	lines int
	line  []rune
	col   int
	cr    bool   // a carriage return whose meaning is not known yet
	paged bool   // a question for the next page was just answered
	esc   []byte // unfinished escape sequence
	part  []byte // unfinished character
	big   bool
}

// raw marks a byte that is no text. It is kept as it is.
const raw = 1 << 24

// MaxSize is the most that one copy may have.
const MaxSize = 64 << 20

const maxLine = 1 << 20

// Write receives what the device sends.
func (t *Terminal) Write(p []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.part) > 0 {
		p, t.part = append(t.part, p...), nil
	}
	for len(p) > 0 {
		r, n := utf8.DecodeRune(p)
		if r == utf8.RuneError && n == 1 {
			if !utf8.FullRune(p) {
				t.part = append([]byte(nil), p...)
				break
			}
			r = raw + rune(p[0])
		}
		p = p[n:]
		t.put(r)
	}
	t.last = time.Now()
	t.wake()
}

// Close tells that nothing more will come.
func (t *Terminal) Close(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err == nil {
		if t.err = err; err == nil {
			t.err = errors.New("the connection ended")
		}
	}
	t.wake()
}

func (t *Terminal) wake() {
	if t.changed != nil {
		close(t.changed)
		t.changed = nil
	}
}

func (t *Terminal) put(r rune) {
	if len(t.esc) > 0 {
		t.escape(r)
		return
	}
	if t.cr {
		t.cr = false
		if r != '\n' {
			t.back(0)
		}
	}
	switch r {
	case 0x1b:
		t.esc = append(t.esc, 0x1b)
	case '\r':
		t.cr = true
	case '\n':
		if t.paged && len(t.line) == 0 {
			t.paged = false // the end of the line with the question
			return
		}
		t.paged = false
		t.out = append(t.out, text(t.line)...)
		t.out = append(t.out, '\n')
		t.lines++
		t.line, t.col = t.line[:0], 0
		if len(t.out) > MaxSize || t.MaxBytes > 0 && len(t.out) > t.MaxBytes {
			t.big, t.out = true, t.out[:0]
		}
	case '\b':
		t.back(max(t.col-1, 0))
	case '\t':
		t.char('\t')
	default:
		if r >= 0x20 && r != 0x7f {
			t.char(r)
		}
	}
}

// back moves the cursor to the left. When all there is on the line are blanks,
// they were there to wipe something away.
func (t *Terminal) back(col int) {
	t.paged = false
	t.col = col
	for _, r := range t.line {
		if r != ' ' {
			return
		}
	}
	t.line = t.line[:min(col, len(t.line))]
}

func (t *Terminal) char(r rune) {
	if r != ' ' {
		t.paged = false
	}
	for len(t.line) < t.col {
		t.line = append(t.line, ' ')
	}
	if t.col < len(t.line) {
		t.line[t.col] = r
	} else {
		t.line = append(t.line, r)
	}
	t.col++
	if len(t.line) > maxLine {
		t.big, t.line, t.col = true, t.line[:0], 0
	}
}

// escape collects a sequence and does what matters for one line.
func (t *Terminal) escape(r rune) {
	if r >= raw || len(t.esc) > 4096 {
		t.esc = t.esc[:0]
		return
	}
	if r == 0x1b && len(t.esc) > 1 && strings.IndexByte("]P_^X", t.esc[1]) < 0 {
		t.esc = append(t.esc[:0], 0x1b)
		return
	}
	t.esc = utf8.AppendRune(t.esc, r)
	if len(t.esc) == 2 {
		if strings.ContainsRune("[]P_^X()*+#% ", r) {
			return
		}
		t.esc = t.esc[:0]
		return
	}
	switch t.esc[1] {
	case ']', 'P', '_', '^', 'X':
		if r == 7 || strings.HasSuffix(string(t.esc), "\x1b\\") {
			t.esc = t.esc[:0]
		}
		return
	case '[':
		if r < 0x40 || r > 0x7e {
			return
		}
	default: // one character more
		t.esc = t.esc[:0]
		return
	}
	n, none := 0, true
	for _, c := range t.esc[2 : len(t.esc)-1] {
		if c < '0' || c > '9' {
			break
		}
		n, none = min(n*10+int(c-'0'), 1000), false
	}
	one := max(n, 1)
	t.esc = t.esc[:0]
	if t.cr {
		t.cr = false
		t.back(0)
	}
	switch r {
	case 'C':
		t.col = min(t.col+one, maxLine)
	case 'D':
		t.back(max(t.col-one, 0))
	case 'G':
		t.back(one - 1)
	case 'H', 'f':
		// A device that places its text line by line starts a new one. What was
		// there stays, unless it was wiped.
		if len(t.line) > 0 {
			t.put('\n')
		}
		t.col = 0
	case 'K':
		if none || n == 0 {
			t.line = t.line[:min(t.col, len(t.line))]
		} else if n == 2 {
			t.line = t.line[:0]
		}
	case 'P':
		if t.col < len(t.line) {
			t.line = append(t.line[:t.col], t.line[min(t.col+one, len(t.line)):]...)
		}
	}
}

func text(line []rune) string {
	var b strings.Builder
	for _, r := range line {
		if r >= raw {
			b.WriteByte(byte(r - raw))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// pager recognizes the question for the next page. It has a line for itself.
var pager = regexp.MustCompile(`(?i)^\s*(?:` +
	`-{1,5} ?\(?(?:more|less)(?: ?\d+%)?\)? ?-{1,5}(?:\s*\(\d+%\)|,? ?(?:\(|next page|or \(q\)|\[?q).{0,80})?` + // --More--, ---(more 12%)---, ---- More ----
	`|<-+ ?more ?-+>` +
	`|press (?:any key|<?space(?: ?bar)?>?|<?enter>?|<?return>?)\b.{0,70}` +
	`|more: ?<space>.{0,70}` +
	`|lines \d+-\d+(?:/\d+)?(?: \(?\d+%\)?)?(?: .{0,40})?` +
	`)\s*$`)

// Pages tells whether a line asks for the next page.
func Pages(line string) bool { return pager.MatchString(line) }

// Additional manual navigation prompts for input tracking. Unlike Pages,
// this never causes the capture engine to send a key to the device.
var manualPager = regexp.MustCompile(`(?i)^\s*(?:(?:lines? \d+(?:-\d+)? )?\(END\)|-{1,8}\s*(?:more|next page)\b.{0,100}|more\s*(?:\.\.\.|\[|\().{0,90}|--\s*\[?q (?:quit|to quit).{0,100}|---\(more(?: \d+%)?\)---.{0,60})\s*$`)

func AtPager(line string) bool { return Pages(line) || manualPager.MatchString(line) }

var (
	pagerEnd = regexp.MustCompile(`^\s*(?:\(END\)|.*\(END\))\s*$`)
	askAll   = regexp.MustCompile(`(?i)^\s*display all \d+ (?:items|possibilities)\?? ?\(y/n\)\s*$`)
	digits   = regexp.MustCompile(`\d+`)
)

// Prompt waits until the device waits for a command, and returns how it shows
// that. It presses Enter until the prompt is there twice, which tells it from a
// message that ends without a new line.
func (t *Terminal) Prompt(ctx context.Context) (string, error) {
	seen := ""
	for range 6 {
		t.reset()
		if err := t.Send("\r"); err != nil {
			return "", err
		}
		line, err := t.idle(ctx, func(line string) bool { return strings.TrimSpace(line) != "" && !pager.MatchString(line) }, 5*time.Second)
		if err != nil {
			return "", err
		}
		if same(line, seen) {
			return line, nil
		}
		seen = line
	}
	return "", fmt.Errorf("the device shows no prompt that stays the same, its last line is %q", clip(seen))
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100]) + "…"
	}
	return s
}

// same compares prompts. Some have a clock or count the commands.
func same(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && (a == b || digits.ReplaceAllString(a, "0") == digits.ReplaceAllString(b, "0"))
}

func (t *Terminal) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.out, t.lines, t.line, t.col, t.cr, t.paged, t.big = nil, 0, nil, 0, false, false, false
}

// idle waits until the unfinished line fits and nothing has come for a moment.
// Without such a line it returns after a longer silence.
func (t *Terminal) idle(ctx context.Context, ok func(line string) bool, longest time.Duration) (string, error) {
	start := time.Now()
	for {
		t.mu.Lock()
		if t.err != nil {
			defer t.mu.Unlock()
			return "", t.err
		}
		line := text(t.line)
		from := t.last
		if from.Before(start) {
			from = start
		}
		quiet := time.Since(from)
		if t.changed == nil {
			t.changed = make(chan struct{})
		}
		ch := t.changed
		t.mu.Unlock()
		wait := longest
		if ok(line) {
			wait = t.quiet()
		}
		if quiet >= wait {
			return line, nil
		}
		select {
		case <-ch:
		case <-time.After(wait - quiet):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

func (t *Terminal) quiet() time.Duration {
	if t.Settle > 0 {
		return t.Settle
	}
	return 250 * time.Millisecond
}

// Refused is a command that the device did not take.
type Refused struct{ Command, Answer string }

func (r Refused) Error() string {
	return fmt.Sprintf("the device did not take %q: %s", r.Command, r.Answer)
}

const silent = "it answered nothing"

// Silent is a command without an answer, which can be all right.
func (r Refused) Silent() bool { return r.Answer == silent }

// no is how devices say that they did not understand, or do not allow it.
var no = regexp.MustCompile(`(?im)^\s*(?:` +
	`%+[ \t]*(?:.{0,40}: )?(?:invalid|incomplete|ambiguous|unrecognized|unknown|bad|error|authorization|permission|access|not (?:allowed|authorized)|command|this command|unable|cannot).*` +
	`|error: .*|syntax error.*|unknown command.*|invalid (?:input|command|syntax).*|unrecognized command.*|command (?:fail|not found|authorization failed).*` +
	`|.*: (?:command )?not found|permission denied.*|command fail\. return code.*|parsing error.*|(?:minor|major|critical): (?:cli|mgmt).*` +
	`)$`)

// Complaint returns how a device said no in a short answer, or nothing.
func Complaint(answer string) string {
	if m := no.FindString(answer); m != "" {
		return clip(m)
	}
	return ""
}

var (
	ErrQuestion = errors.New("the terminal needs input")
	ErrTooLarge = errors.New("output limit exceeded")
)

// Run sends a command and returns what the device answers until its prompt comes
// back.
func (t *Terminal) Run(ctx context.Context, prompt, command string) (string, error) {
	t.reset()
	if err := t.Send(command + "\r"); err != nil {
		return "", err
	}
	patience := t.Patience
	if patience == 0 {
		patience = time.Minute
	}
	start, ends := time.Now(), 0
	for {
		t.mu.Lock()
		if t.err != nil {
			err := t.err
			t.mu.Unlock()
			return "", fmt.Errorf("the connection ended before %q was through: %w", command, err)
		}
		if t.big {
			t.mu.Unlock()
			if t.MaxBytes > 0 {
				return "", ErrTooLarge
			}
			return "", fmt.Errorf("%q answers with more than %d MB", command, MaxSize>>20)
		}
		line, lines := text(t.line), t.lines
		from := t.last
		if from.Before(start) {
			from = start
		}
		quiet := time.Since(from)
		if t.changed == nil {
			t.changed = make(chan struct{})
		}
		ch := t.changed
		answer := ""
		wait := patience
		switch {
		case lines > 0 && same(line, prompt):
			wait = t.quiet()
		case t.StopAt != nil && t.StopAt(line):
			if quiet >= t.quiet() {
				t.mu.Unlock()
				return "", ErrQuestion
			}
			wait = t.quiet()
		case pager.MatchString(line):
			wait, answer = t.quiet()/5, " "
		case askAll.MatchString(line):
			wait, answer = t.quiet()/5, "y"
		case pagerEnd.MatchString(line):
			wait, answer = t.quiet()/5, "q"
		}
		if quiet < wait {
			t.mu.Unlock()
			select {
			case <-ch:
			case <-time.After(wait - quiet):
			case <-ctx.Done():
				return "", ctx.Err()
			}
			continue
		}
		if answer != "" {
			t.line, t.col, t.cr, t.paged = t.line[:0], 0, false, true
			t.last = time.Now()
			t.mu.Unlock()
			if ends++; ends > 200000 {
				return "", fmt.Errorf("%q does not come to an end", command)
			}
			if err := t.Send(answer); err != nil {
				return "", err
			}
			continue
		}
		out := string(t.out)
		t.mu.Unlock()
		if !same(line, prompt) {
			return "", fmt.Errorf("the device stopped in the middle of %q, its last line is %q", command, clip(line))
		}
		return answered(out, prompt, command)
	}
}

// answered takes the repeated command off the front.
func answered(out, prompt, command string) (string, error) {
	first, rest, _ := strings.Cut(out, "\n")
	// Devices that scroll long lines sideways repeat only the end of it.
	end := command
	if len(end) > 20 {
		end = end[len(end)-20:]
	}
	if f := strings.TrimSpace(first); f == "" && strings.Contains(rest, "\n") {
		if second, more, _ := strings.Cut(rest, "\n"); strings.HasSuffix(strings.TrimSpace(second), end) {
			rest = more
		}
	} else if !strings.HasSuffix(f, end) {
		rest = out
	}
	rest = strings.TrimRight(rest, " \r\n") + "\n"
	if strings.TrimSpace(rest) == "" {
		return "", Refused{command, silent}
	}
	// A configuration is longer than a complaint, and may well contain one.
	if strings.Count(rest, "\n") <= 6 {
		if m := no.FindString(rest); m != "" {
			return "", Refused{command, clip(m)}
		}
	}
	return rest, nil
}

// Lines is how many have come so far.
func (t *Terminal) Lines() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lines
}

// Quiet is how long nothing has come.
func (t *Terminal) Quiet() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Since(t.last)
}

// At tells whether the device waits at this prompt.
func (t *Terminal) At(prompt string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return same(text(t.line), prompt)
}

// Leave ends a question for the next page that is still there, so that nobody
// finds the device in the middle of an output.
func (t *Terminal) Leave() {
	t.mu.Lock()
	line := text(t.line)
	t.mu.Unlock()
	if pager.MatchString(line) || pagerEnd.MatchString(line) {
		t.Send("q")
	}
}
