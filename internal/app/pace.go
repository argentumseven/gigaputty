package app

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/textstream"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// A console has room for few characters, no way to say that it is full, and does
// not read while it works on a command. What is too much is lost: letters are
// missing, or two lines become one. So a longer text goes there with care: never
// more than a few characters that have not come back yet, the end of a line only
// when all of it has come back as it was sent, and the next line when the device
// is through with this one.

// How a text of more than one line is sent.
const (
	paceStrict = "strict"
	paceEcho   = "echo"  // with care, as above
	paceFixed  = "fixed" // with the pauses that are set
	paceFast   = "fast"  // all at once
)

const (
	mostOut = 32 // characters that may be on their way
	piece   = 16 // as much as the usual chip for a serial line can hold

	longest = 30 * time.Second // that a command may take without a word
)

// pasting is what a paste adds to the context of a send.
type pasting struct {
	j    *job
	pace string
}

// onConsole is what a system writes only where a console is.
var onConsole = regexp.MustCompile(`(?m)\bcon\d+(?:/\S+)? is now available|^ *Press RETURN to get started|^\S.* (?:ttyS|ttyAMA|ttyu|ttyUL|hvc)\d+ *$|^\S+ \(ttyu\d+\) *$`)

// console tells whether the other end is a console for all that is known.
func (t *Tab) console() bool {
	t.mu.Lock()
	s := t.session
	t.mu.Unlock()
	switch s.Protocol {
	case model.ProtoSerial:
		return true
	case model.ProtoTelnet, model.ProtoRaw:
		if s.Port != 0 && s.Port != 23 {
			return true // a terminal server has a port for each line
		}
	}
	return onConsole.MatchString(t.stream.Tail(2000))
}

// pace is how a text is sent when nobody says anything else.
func (t *Tab) pace(text string) string {
	t.mu.Lock()
	o := t.term
	t.mu.Unlock()
	short := len(text) <= 2*mostOut && !strings.Contains(strings.TrimSuffix(text, "\r"), "\r")
	switch {
	case o.Pace == paceStrict || o.Pace == paceEcho:
		return o.Pace
	case o.Pace == paceFixed, o.Pace == "" && (o.CharDelayMs > 0 || o.LineDelayMs > 0 || o.PromptPattern != ""):
		return paceFixed
	case o.Pace == paceFast, short, o.Pace == "" && !t.console():
		return paceFast
	}
	return paceEcho
}

// PaceOf tells how a text of several lines is sent to a tab, and whether that is
// because of a console. perSecond is how many characters its line can take, 0
// when that is not known.
func (a *App) PaceOf(tab string) (PaceInfo, error) {
	t, err := a.tab(tab)
	if err != nil {
		return PaceInfo{}, err
	}
	p := PaceInfo{Pace: t.pace("\r\r"), Console: t.console()}
	if w := t.wire(); w > 0 {
		p.PerSecond = int(time.Second / w)
	}
	return p, nil
}

// PaceInfo is how a text is sent.
type PaceInfo struct {
	Pace      string `json:"pace"`
	Console   bool   `json:"console"`
	PerSecond int    `json:"perSecond,omitempty"`
}

// wire is how long one character takes on a serial line.
func (t *Tab) wire() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.session.Protocol != model.ProtoSerial {
		return 0
	}
	s := t.session.Serial
	bits := 2 + orN(s.DataBits, 8) // with the start and the stop
	if s.Parity != "" && s.Parity != "none" {
		bits++
	}
	if s.StopBits == "2" || s.StopBits == "1.5" {
		bits++
	}
	return time.Second * time.Duration(bits) / time.Duration(orN(s.Baud, 9600))
}

func wait(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// meanwhile decides about keys while a text or a file goes out: they would end
// up in the middle of it. Ctrl+C stops it. What the terminal answers by itself
// goes through a text. The caller holds t.mu.
func (t *Tab) meanwhile(data, what string, stop func()) string {
	keys := reports.ReplaceAllString(data, "")
	if strings.Contains(keys, "\x03") {
		stop()
	} else if keys != "" && time.Since(t.told) > 5*time.Second {
		t.told = time.Now()
		go t.tell(what + " is on its way, so keys do not get through. Ctrl+C stops it")
	}
	return strings.Join(reports.FindAllString(data, -1), "")
}

func (t *Tab) tell(text string) {
	t.app.shell.Emit("notice", map[string]any{"tab": t.ID, "text": text})
}

// Wrong is a line that has not come back as it was sent. It is still at the
// prompt, because the end of it was not sent.
type Wrong struct {
	Strict bool   `json:"strict,omitempty"`
	Unsent bool   `json:"unsent,omitempty"`
	Line   int    `json:"line"`
	Lines  int    `json:"lines"`
	Sent   string `json:"sent"`
	Came   string `json:"came"`
	rest   string // what was not sent any more
}

func (w Wrong) Error() string {
	if w.Unsent {
		return fmt.Sprintf("line %d of %d requires confirmation before sending", w.Line, w.Lines)
	}
	if w.Came == "" {
		return fmt.Sprintf("the device does not answer since line %d of %d, so the end of that line was not sent", w.Line, w.Lines)
	}
	return fmt.Sprintf("line %d of %d could not be verified. Enter was withheld", w.Line, w.Lines)
}

// sender sends a text with care.
type sender struct {
	strict     bool
	unverified bool
	t          *Tab
	most       int             // characters that may be on their way
	waits      map[string]bool // lines at which it has waited: prompts of any form
	blind      bool            // the device does not show what it gets
	seen       bool            // it has shown something of this text
	text       bool            // it takes lines without a prompt, as for a certificate
	busy       bool            // it may still work on the last line
	now        string          // the line that is sent
	next       string          // the one after it
	idle       func()          // is called when it takes a while until the next prompt

	accepted int // explicit positive replies only
	done     int // lines that were sent off

	wrong   int      // lines that somebody sent off as they were
	refused []string // what the device did not like
}

// careful sends a text so that nothing of it gets lost.
func (t *Tab) careful(ctx context.Context, text string, strict bool) error {
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer t.hold(cancel)()
	p, _ := ctx.Value(pasting{}).(*pasting)
	line, _, _ := t.stream.Next()
	s := &sender{t: t, strict: strict, most: mostOut, waits: map[string]bool{strings.TrimSpace(line): true}}
	// A program that takes the text as one paste shows nothing until its end, and
	// one that has the whole screen cannot be read line by line.
	s.blind = strings.HasPrefix(text, "\x1b[200~") || t.stream.FullScreen()
	if p != nil {
		defer func() {
			t.app.mu.Lock()
			defer t.app.mu.Unlock()
			j := p.j
			j.Submitted = s.done
			switch {
			case len(s.refused) > 0:
				j.Delivery = "rejected"
			case s.blind || s.unverified || !s.seen:
				j.Delivery = "unverified"
			case s.accepted > 0 && s.accepted == s.done && strings.HasSuffix(text, "\r"):
				j.Delivery = "accepted"
			case s.done > 0:
				j.Delivery = "echoed and submitted"
			default:
				j.Delivery = "echoed"
			}
		}()
	}
	if strict && s.blind {
		return fmt.Errorf("strict verification requires a line-oriented console. Choose fixed delays for a full-screen program")
	}
	lines := strings.SplitAfter(text, "\r")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		if p != nil {
			t.app.progress(p.j, "", int64(i), int64(len(lines)))
		}
		l, enter := strings.CutSuffix(l, "\r")
		s.now, s.next, s.idle = l, "", func() {}
		if i < len(lines)-1 {
			s.next = strings.TrimSuffix(lines[i+1], "\r")
		}
		if p != nil {
			s.idle = func() { t.app.progress(p.j, waiting, int64(i), int64(len(lines))) }
		}
		err := s.line(ctx, l, enter, i == len(lines)-1)
		for err != nil {
			w, ok := err.(Wrong)
			if !ok || ctx.Err() != nil {
				break
			}
			w.Strict = strict
			w.Line, w.Lines = i+1, len(lines)
			err = w
			if p == nil {
				break
			}
			how := ""
			t.app.progress(p.j, fmt.Sprint("line ", i+1), int64(i), int64(len(lines))) // this one is not left out
			if t.app.ask(ctx, t.ID, "wrong-line", w, &how) != nil {
				err = transport.ErrCanceled
				break
			}
			switch how {
			case "again":
				err = s.again(ctx, l, enter, w.Came, i == len(lines)-1)
			case "on": // as it is, or without a look at what comes back
				s.unverified = true
				if s.blind = s.blind || (!strict && w.Came == ""); !s.blind {
					s.wrong++
				}
				if err = s.unseen(ctx, w.rest); err == nil {
					err = s.enter(ctx, enter, i == len(lines)-1)
				}
			default:
				err = transport.ErrCanceled
			}
		}
		if ctx.Err() != nil && parent.Err() == nil {
			err = transport.ErrCanceled
		}
		if err != nil {
			s.unverified = true
			if p != nil && err == transport.ErrCanceled {
				text := fmt.Sprintf("Stopped after %d of %d lines", s.done, len(lines))
				if s.done == i {
					text += ". What is at the prompt has not been sent off"
				}
				t.tell(text)
			}
			return err
		}
	}
	if p != nil && (len(lines) > 1 || strict || s.unverified || s.blind) {
		t.tell(s.report(len(lines)))
	}
	return nil
}

// report says how it went, and no more than what is known.
func (s *sender) report(n int) string {
	out := fmt.Sprintf("All %d lines came back as they were sent", n)
	switch {
	case s.blind:
		out = fmt.Sprintf("%d lines were sent. The other side does not show them, so nobody knows whether they arrived whole", n)
	case s.unverified:
		out = fmt.Sprintf("%d lines submitted. Delivery unverified", s.done)
	}
	if s.wrong == 1 {
		out = fmt.Sprintf("%d lines were sent. One of them had not come back whole", n)
	} else if s.wrong > 1 {
		out = fmt.Sprintf("%d lines were sent. %d of them had not come back whole", n, s.wrong)
	}
	if len(s.refused) > 0 {
		out += fmt.Sprintf(". The device has refused %q", s.refused[0])
		if more := len(s.refused) - 1; more > 0 {
			out += fmt.Sprintf(" and %d more", more)
		}
	}
	return out
}

// line sends one line and waits until the device is through with it.
func (s *sender) line(ctx context.Context, l string, enter, last bool) error {
	// Enter on its own can submit text left by an earlier interrupted send.
	if s.strict && enter && l == "" {
		return Wrong{Unsent: true}
	}
	cur, _, _ := s.t.stream.Next()
	if s.blind || asksSecret.MatchString(cur) && !history.IsPrompt(cur) {
		if s.strict {
			return Wrong{Unsent: true, rest: l}
		} // never include a password in a diagnostic
		s.unverified = true // the answer to such a question is not shown
		if err := s.unseen(ctx, l); err != nil {
			return err
		}
		return s.enter(ctx, enter, last)
	}
	from := s.t.stream.Cursor()
	for rest := l; rest != ""; {
		n := min(piece, s.most, len(rest))
		for n < len(rest) && !utf8.RuneStart(rest[n]) {
			n++
		}
		if err := s.t.writeContext(ctx, rest[:n]); err != nil {
			return err
		}
		rest = rest[n:]
		sent := l[:len(l)-len(rest)]
		if err := s.back(ctx, from, sent, rest == ""); err != nil {
			if w, ok := err.(Wrong); ok {
				w.rest = rest
				err = w
			}
			return err
		}
	}
	if s.blind { // that has turned out just now
		return s.enter(ctx, enter, last)
	}
	pos := s.t.stream.Mark()
	if err := s.enter(ctx, enter, last); err != nil {
		return err
	}
	if enter && s.t.stream.Mark().Line > pos.Line {
		_, answer, _ := strings.Cut(s.t.stream.Since(pos), "\n")
		if no := capture.Complaint(answer); no != "" && strings.Count(answer, "\n") <= 6 {
			s.refused = append(s.refused, fmt.Sprintf("line %d", s.done))
			if s.strict || ctx.Value(pasteOperation{}) != nil && ctx.Value(pasteOperation{}) != "" {
				return fmt.Errorf("device rejected line %d", s.done)
			}
		} else if first, _, _ := strings.Cut(strings.TrimSpace(answer), "\n"); strings.EqualFold(strings.TrimSpace(first), "OK") || strings.TrimSpace(first) == "[OK]" {
			s.accepted++
		}
	}
	return nil
}

func came(text string) string { return strings.TrimSpace(strings.ReplaceAll(text, "\n", " ")) }

// back waits until all but the last characters have come back, and at the end of
// the line until it is there as it was sent.
func (s *sender) back(ctx context.Context, from textstream.Pos, sent string, end bool) error {
	begun := time.Now()
	for {
		_, quiet, more := s.t.stream.Next()
		// A console message can push an echoed space to the end of a
		// finished row. Preserve it for intermediate chunks as well.
		text := history.WithoutMessages(s.t.stream.Exact(from))
		there := false
		if end {
			there = s.whole(from, sent)
		} else { // so many may still be on their way when the next ones follow
			there = len(sent)-follows(text, sent) <= max(s.most-piece, 0) || strings.Contains(sent, "\t") && s.whole(from, sent)
		}
		if there {
			if text != "" {
				s.seen, s.busy = true, false
			}
			return nil
		}
		patience := time.Second
		switch {
		case text == "" && s.busy:
			patience = 30 * time.Second // as when it saves its configuration
		case text == "" && s.seen:
			patience = 5 * time.Second
		case text == "":
			patience = 2 * time.Second
		}
		patience += time.Duration(len(sent)) * s.t.wire()
		quiet = min(quiet, time.Since(begun))
		if time.Since(begun) > patience+10*time.Second {
			quiet = patience // it writes messages all the time, but not this
		}
		if quietFor(patience, quiet, more) {
			return Wrong{Sent: sent, Came: came(text)}
		}
		select {
		case <-more:
		case <-time.After(patience - quiet):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// follows is how much of sent is in text in this order.
func follows(text, sent string) (n int) {
	for i := 0; i < len(text) && n < len(sent); i++ {
		if text[i] == sent[n] {
			n++
		}
	}
	return n
}

// whole only accepts a complete echo received after the cursor mark. A
// sideways scrolling display with a matching tail is not evidence of delivery.
func (s *sender) whole(from textstream.Pos, l string) bool {
	text := history.WithoutMessages(s.t.stream.Exact(from))
	if text == l {
		return true
	}
	if strings.Contains(l, "\t") {
		var expanded strings.Builder
		col := from.Col
		for _, r := range l {
			if r == '\t' {
				n := 8 - col%8
				expanded.WriteString(strings.Repeat(" ", n))
				col += n
			} else {
				expanded.WriteRune(r)
				col++
			}
		}
		if text == expanded.String() {
			return true
		}
	}
	if s.strict {
		return false
	}
	// Some shells strip indentation or redraw a full line with a prompt.
	return strings.HasSuffix(text, l) || strings.TrimLeft(l, " ") != "" && strings.TrimLeft(text, " ") == strings.TrimLeft(l, " ") ||
		strings.Contains(l, "\t") && strings.TrimSpace(l) != "" && strings.Join(strings.Fields(text), " ") == strings.Join(strings.Fields(l), " ")
}

// unseen sends what does not come back, as fast as a slow console can take it.
func (s *sender) unseen(ctx context.Context, l string) error {
	wire := s.t.wire()
	if wire == 0 {
		wire = time.Second / 960
	}
	for l != "" {
		n := min(piece, len(l))
		for n < len(l) && !utf8.RuneStart(l[n]) {
			n++
		}
		if err := s.t.writeContext(ctx, l[:n]); err != nil {
			return err
		}
		if err := wait(ctx, time.Duration(n)*wire+2*time.Millisecond); err != nil {
			return err
		}
		l = l[n:]
	}
	return nil
}

// enter ends a line and waits until the device takes the next one.
func (s *sender) enter(ctx context.Context, enter, last bool) error {
	if !enter {
		return nil
	}
	pos, begun := s.t.stream.Mark(), time.Now()
	if err := s.t.writeContext(ctx, "\r"); err != nil {
		return err
	}
	s.done++
	if last && !s.strict {
		return nil
	}
	if closes.MatchString(s.now) {
		s.text = false
	}
	told := false
	pages := 0
	for {
		if time.Since(begun) >= longest {
			return fmt.Errorf("timed out after submitting line %d; check the device before retrying", s.done)
		}
		line, quiet, more := s.t.stream.Next()
		quiet = min(quiet, time.Since(begun))
		if strings.TrimSpace(line) == "" && !s.blind && !s.text {
			// Messages push the prompt up, and nobody writes it again.
			if p := lastLine(s.t.stream.Since(pos)); history.IsPrompt(p) {
				line = p
			}
		}
		bare := strings.TrimSpace(line)
		var patience time.Duration
		page := false
		switch {
		case s.blind:
			patience = 100 * time.Millisecond
		case s.t.stream.Mark().Line <= pos.Line:
			patience = 5 * time.Second // it has not even gone to the next line
		case capture.Pages(line):
			patience, page = 50*time.Millisecond, true
		case bare != "" && (s.waits[bare] || history.IsPrompt(line)):
			patience = 15 * time.Millisecond
		case waitsFor(bare):
			patience = 400 * time.Millisecond // a question, or a prompt of an unknown form
		case bare == "" && s.text:
			patience = 30 * time.Millisecond
		case bare == "" && s.takesText(pos):
			patience = 200 * time.Millisecond
		default:
			patience = longest // it works
		}
		if quietFor(patience, quiet, more) {
			if s.strict && s.t.stream.Mark().Line <= pos.Line {
				return fmt.Errorf("timed out waiting for a response after line %d. Check the console before retrying", s.done)
			}
			if page && pages >= 10000 {
				return fmt.Errorf("paging limit reached after line %d", s.done)
			}
			if page {
				pages++
				begun = time.Now()
				if err := s.t.writeContext(ctx, " "); err != nil {
					return err
				}
				if err := s.moved(ctx, line); err != nil {
					return err
				}
				continue
			}
			if !s.blind {
				if s.busy = patience == longest; !s.busy && bare != "" {
					s.waits[bare] = true
				}
				s.text = bare == "" && !s.busy
			}
			return nil
		}
		if !told && patience == longest {
			if quiet >= time.Second {
				told = true
				s.idle()
			} else {
				patience = time.Second
			}
		}
		select {
		case <-more:
		case <-time.After(patience - quiet):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// waiting is what a job says of itself while a command takes its time.
const waiting = "waiting for the prompt"

var (
	// asks is how a line ends when an answer is wanted.
	asks    = regexp.MustCompile(`[:?>#$%\])}~=]$`)
	percent = regexp.MustCompile(`\d ?%$`)
	// wantsText is what a device says when it takes lines up to a certain one.
	wantsText = regexp.MustCompile(`(?i)\bend (?:with|the input)\b|\bto end\b|\bon (?:a|its own) (?:new )?line\b|\bline by itself\b|\benter (?:the|text|your)\b|\bpaste\b|\bctrl[-+ ]?[dz]\b|\^[DZ]\b`)
	// reads is a command that does the same without a word.
	reads = regexp.MustCompile(`^\s*(?:sudo\s+)?(?:cat\s*(?:>|$)|tee\b)`)
	// data is a part of a certificate or a key.
	data = regexp.MustCompile(`^\s*(?:-----BEGIN [A-Z0-9 ]+-----|[A-Za-z0-9+/]{40,}={0,2}|(?:[0-9A-Fa-f]{8} ){3,}[0-9A-Fa-f]*)\s*$`)
	// closes is the line that ends such a text.
	closes = regexp.MustCompile(`^(?:quit|EOF|END OF INPUT|\.)$`)
)

// waitsFor tells whether a line is one that wants an answer, and not how far
// something has got.
func waitsFor(line string) bool { return asks.MatchString(line) && !percent.MatchString(line) }

// takesText tells whether the device takes lines now, though it shows no prompt.
func (s *sender) takesText(from textstream.Pos) bool {
	return data.MatchString(s.next) || reads.MatchString(s.now) || wantsText.MatchString(s.t.stream.Since(from))
}

// lastLine is the last one that is not a message of the system.
func lastLine(text string) string {
	lines := strings.Split(text, "\n")
	for _, l := range slices.Backward(lines[1:]) {
		if l = history.WithoutMessages(l); strings.TrimSpace(l) != "" {
			return l
		}
	}
	return ""
}

// moved waits a moment until a line is another one.
func (s *sender) moved(ctx context.Context, old string) error {
	end := time.Now().Add(2 * time.Second)
	for {
		line, _, more := s.t.stream.Next()
		if line != old || time.Now().After(end) {
			return nil
		}
		select {
		case <-more:
		case <-time.After(time.Until(end)):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// again erases the line that has not come back whole, and sends it once more
// with fewer characters at a time.
func (s *sender) again(ctx context.Context, l string, enter bool, was string, last bool) error {
	s.most = piece / 2
	if err := s.t.writeContext(ctx, "\x15"); err != nil { // Ctrl+U
		return err
	}
	begun := time.Now()
	for {
		line, quiet, more := s.t.stream.Next()
		if time.Since(begun) > 5*time.Second {
			return fmt.Errorf("could not confirm that the line was erased")
		}
		if quiet = min(quiet, time.Since(begun)); quiet >= 300*time.Millisecond {
			if bare := strings.TrimSpace(line); was != "" && bare != "" && !s.waits[bare] && strings.HasSuffix(bare, was) {
				return Wrong{Sent: l, Came: was} // it does not know the key
			}
			if s.strict && !s.waits[strings.TrimSpace(line)] && !history.IsPrompt(line) {
				return Wrong{Sent: l, Came: came(line)}
			}
			return s.line(ctx, l, enter, last)
		}
		select {
		case <-more:
		case <-time.After(300*time.Millisecond - quiet):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
