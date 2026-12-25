package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/history"
)

// A history can have passwords and keys in it. So it is only fetched when the
// user asks for it, goes to the window and nowhere else, and is not kept here:
// not in the log of the session, not in what scripts and rules see, not in a file.

// veil says who sees what a device sends.
type veil int

const (
	seen   veil = iota
	hidden      // only the one who asked for it
	screen      // the window as well, but not the log
)

// mark remembers where in the output something was typed. The caller holds t.mu.
func (t *Tab) mark(text string) {
	if text = reports.ReplaceAllString(text, ""); text == "" || t.veil != seen || t.stream.FullScreen() {
		return
	}
	pos := t.stream.Mark()
	last := func() *history.Spot {
		if n := len(t.spots); n > 0 && t.spots[n-1].Line == pos.Line {
			return &t.spots[n-1]
		}
		return nil
	}
	if s := last(); t.begun == "" && s == nil && text[0] != '\r' && text[0] != '\n' {
		t.spots = append(t.spots, history.Spot{Line: pos.Line, Col: pos.Col})
	}
	if n := strings.Count(text, "\r") + strings.Count(strings.ReplaceAll(text, "\r\n", "\r"), "\n"); n > 0 {
		if s := last(); s != nil && s.Enters > 0 {
			s.Enters += n
		} else {
			t.spots = append(t.spots, history.Spot{Line: pos.Line, Enters: n})
		}
	}
	if len(t.spots) > 60000 { // more than there are lines
		t.spots = append([]history.Spot(nil), t.spots[20000:]...)
	}
}

// Commands finds the commands in what a session has shown and still has in
// memory, the oldest first.
func (a *App) Commands(tab string) ([]history.Typed, error) {
	t, err := a.tab(tab)
	if err != nil {
		return nil, err
	}
	base, all := t.stream.All()
	lines := make([]history.Line, len(all))
	for i, l := range all {
		lines[i] = history.Line(l)
	}
	t.mu.Lock()
	cols := t.cols
	keep := t.spots[:0]
	for _, s := range t.spots {
		if s.Line >= base {
			keep = append(keep, s)
		}
	}
	t.spots = keep
	spots := make([]history.Spot, len(keep))
	for i, s := range keep {
		spots[i] = history.Spot{Line: s.Line - base, Col: s.Col, Enters: s.Enters}
	}
	t.mu.Unlock()
	return history.Window(lines, spots, t.stream.Current(), cols), nil
}

// HistoryPlan is how a device can be asked for its history.
type HistoryPlan struct {
	Sources []history.Source `json:"sources"`
	// Line is the last line. The device is only asked when it is a prompt.
	Line string `json:"line"`
	// Why is the reason that nothing can be asked now.
	Why string `json:"why,omitempty"`
	// Unsure is set when the line does not look like a prompt that is known.
	Unsure bool `json:"unsure,omitempty"`
}

// PlanHistory proposes how to ask the device of a tab.
func (a *App) PlanHistory(tab string) (HistoryPlan, error) {
	t, err := a.tab(tab)
	if err != nil {
		return HistoryPlan{}, err
	}
	line := t.stream.Current()
	t.mu.Lock()
	defer t.mu.Unlock()
	p := HistoryPlan{Sources: history.Sources(t.detected, t.bar, line), Line: strings.TrimSpace(line)}
	if err := t.free(line); err != nil {
		p.Why = err.Error()
	} else {
		p.Unsure = !history.IsPrompt(line) && line != t.sure
	}
	return p, nil
}

// free tells whether a command can be typed for the user now. The caller holds t.mu.
func (t *Tab) free(line string) error {
	switch {
	case t.conn == nil || t.state != "open":
		return errNotConnected
	case t.stream.FullScreen():
		return errors.New("a program has the whole screen. Leave it first")
	case asksLogin.MatchString(line):
		return fmt.Errorf("the device is asking for a login: %s", strings.TrimSpace(line))
	case history.Asks(line): // Enter would be the answer
		return fmt.Errorf("the device asks something: %s", strings.TrimSpace(line))
	case t.begun != "" && (t.stream.Mark().Line == t.begunAt || !history.IsPrompt(line)): // one key can be an answer by itself, and then the next prompt is there
		return errors.New("something is typed there without Enter. Run it, or clear the line with Ctrl+U, and try again")
	}
	return nil
}

// DeviceHistory is what a device has kept.
type DeviceHistory struct {
	Entries []history.Typed `json:"entries"`
	Prompt  string          `json:"prompt"` // where it was asked, which tells the user
}

// AskHistory types a command into an open session and returns the list that the
// device answers with. It uses this session, not another connection. sure is set
// when the user has said that the last line is a prompt.
func (a *App) AskHistory(tab, command string, sure bool) (*DeviceHistory, error) {
	t, err := a.tab(tab)
	if err != nil {
		return nil, err
	}
	if command = strings.TrimRight(command, " \r\n"); strings.TrimSpace(command) == "" || strings.ContainsAny(command, "\r\n") {
		return nil, errors.New("say which command shows the history, in one line")
	}
	var out *DeviceHistory
	j := a.start(a.ctx, t.ID, "history", "Ask for the command history", func(ctx context.Context, j *job) error {
		text, prompt, err := t.ask(ctx, command, sure)
		if err != nil {
			return err
		}
		out = &DeviceHistory{Entries: history.Device(text, command), Prompt: strings.TrimSpace(prompt)}
		return nil
	})
	<-j.ended
	if j.State != "done" {
		return nil, errors.New(or(j.Error, "stopped"))
	}
	return out, nil
}

// ask runs one command in the session without showing it.
func (t *Tab) ask(ctx context.Context, command string, sure bool) (text, prompt string, err error) {
	if !t.sendMu.TryLock() {
		return "", "", errors.New("something else is being sent to this session, wait for its end")
	}
	defer t.sendMu.Unlock()
	line := t.stream.Current()
	r := &capture.Terminal{Send: t.write, Patience: 20 * time.Second}
	t.mu.Lock()
	err = t.free(line)
	if err == nil && t.veil != seen {
		err = errors.New("the answer to the last question is still coming")
	}
	if err == nil && !sure && !history.IsPrompt(line) && line != t.sure {
		err = fmt.Errorf("the last line is no prompt: %s", or(strings.TrimSpace(line), "it is empty"))
	}
	if err != nil {
		t.mu.Unlock()
		return "", "", err
	}
	if sure {
		t.sure = line
	}
	t.reader, t.veil, t.held = r, hidden, nil
	t.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if prompt, err = r.Prompt(ctx); err == nil {
		text, err = r.Run(ctx, prompt, command)
	}
	var no capture.Refused
	if err != nil && !errors.As(err, &no) {
		t.giveUp(r, prompt)
		return "", "", err
	}
	t.uncover(seen)
	return text, prompt, err
}

// uncover shows what comes from now on, and sends what was typed meanwhile.
func (t *Tab) uncover(v veil) {
	t.mu.Lock()
	late := t.late
	t.reader, t.veil, t.held, t.late = nil, v, nil, ""
	t.mu.Unlock()
	if late != "" {
		t.write(late)
	}
}

// giveUp ends a question that has no end by itself. What came is shown, so that
// nobody works blindly, but stays out of the log until the device is quiet.
func (t *Tab) giveUp(r *capture.Terminal, prompt string) {
	r.Leave()
	quiet := func(longest time.Duration) bool {
		for end := time.Now().Add(longest); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if r.Quiet() > 500*time.Millisecond {
				return true
			}
		}
		return false
	}
	if quiet(2 * time.Second); prompt != "" && !r.At(prompt) { // only what was started here
		t.write("\x03")
		quiet(2 * time.Second)
	}
	t.mu.Lock()
	held, stopped := t.held, t.conn == nil
	t.mu.Unlock()
	t.show(held)
	if stopped {
		t.uncover(seen)
		return
	}
	t.uncover(screen)
	go func() {
		// The reader is gone, so the time of the last output counts.
		for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			t.mu.Lock()
			still := time.Since(t.came) > time.Second
			t.mu.Unlock()
			if still {
				break
			}
		}
		t.mu.Lock()
		if t.veil == screen {
			t.veil = seen
		}
		t.mu.Unlock()
	}()
}

// covered handles output while a history is fetched. It returns true when that
// was all.
func (t *Tab) covered(text []byte) bool {
	t.mu.Lock()
	v, r := t.veil, t.reader
	if v == seen {
		t.mu.Unlock()
		return false
	}
	t.came = time.Now()
	if v == hidden {
		if t.held = append(t.held, text...); len(t.held) > 1<<20 {
			t.held = append([]byte(nil), t.held[len(t.held)-1<<19:]...)
		}
	}
	t.mu.Unlock()
	if v == screen {
		t.show(text)
	} else if r != nil {
		r.Write(text)
	}
	return true
}
