package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/textstream"
)

// The history of a device can have passwords and keys in it. So it is only
// fetched when the user asks for it, goes to the window and nowhere else, and is not kept here:
// not in the log of the session, not in what scripts and rules see, not in a file.

// veil says who sees what a device sends.
type veil int

const (
	seen    veil = iota
	hidden       // only the one who asked for it
	blocked      // no prompt returned after an interrupted history request
)

// Keep only whether the question is already being answered. The secret
// sender must not append a stored password to a partially typed answer.
func answerInProgress(text string) bool {
	return strings.LastIndexAny(text, "\r\n\x03\x15") != len(text)-1
}

// trackInput remembers command boundaries, leaving pager navigation out of
// both history and the unfinished command. The caller holds t.mu.
func (t *Tab) trackInput(text string, secret bool) {
	// Ignore the entire answer, even if a username is echoed a character at
	// a time or a password happens to spell a recognized command.
	if t.veil != seen {
		return
	}
	if text = reports.ReplaceAllString(text, ""); text == "" {
		return
	}
	if secret || t.answering {
		t.answering = answerInProgress(text)
		t.begun = ""
		return
	}
	if t.begun == "" || strings.ContainsAny(text, "\r\n") {
		pos, line, alt := t.stream.InputLine()
		if t.begun == "" && (history.AskingForCredentials(line) || asksLogin.MatchString(line)) {
			t.answering = answerInProgress(text)
			return
		}
		if alt || capture.AtPager(line) {
			return
		}
		if t.begun == "" {
			t.begunAt = pos.Line
		}
		if t.keeps() != keepOff {
			t.mark(pos, text)
		}
	}
	t.begun = begun(t.begun, text)
}

func (t *Tab) mark(pos textstream.Pos, text string) {
	// Space can arrive while the next page is still being drawn. It can't
	// establish a prompt by itself, even if the pager is no longer visible.
	if strings.Trim(text, " ") == "" {
		return
	}
	last := func() *history.Spot {
		if n := len(t.spots); n > 0 && t.spots[n-1].Line == pos.Line {
			return &t.spots[n-1]
		}
		return nil
	}
	// A bare Enter without command input can advance a page while it is
	// redrawing, answer a question, or just repeat the prompt. Don't carry
	// that Enter forward to a prompt-looking line in the device output.
	if t.begun == "" && last() == nil && strings.Trim(text, " \r\n") == "" {
		return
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

// HistoryPlan is how a device can be asked for its history.
type HistoryPlan struct {
	Sources []history.Source `json:"sources"`
	// Why is the reason that nothing can be asked now.
	Why string `json:"why,omitempty"`
	// Unsure is set when the line does not look like a prompt that is known.
	Unsure bool `json:"unsure,omitempty"`
}

// PlanHistory proposes how to ask the device of a tab.
func (a *App) PlanHistory(tab string) (HistoryPlan, error) {
	if a.security.Strict() {
		return HistoryPlan{}, errors.New("STIG hardening blocks fetching device command history")
	}
	t, err := a.tab(tab)
	if err != nil {
		return HistoryPlan{}, err
	}
	line := t.stream.Current()
	t.mu.Lock()
	defer t.mu.Unlock()
	p := HistoryPlan{Sources: history.Sources(t.detected, t.bar, line)}
	if err := t.free(line); err != nil {
		p.Why = err.Error()
	} else {
		p.Unsure = !history.IsPrompt(line)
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
	case t.veil == blocked:
		return errHistoryBlocked
	case t.answering || asksLogin.MatchString(line) || history.AskingForCredentials(line):
		return errors.New("the device is asking for a login")
	case history.Asks(line) || capture.AtPager(line): // Enter would be the answer
		return errors.New("the device asks something")
	case t.begun != "" && (t.stream.Mark().Line == t.begunAt || !history.IsPrompt(line)): // one key can be an answer by itself, and then the next prompt is there
		return errors.New("something is typed there without Enter. Run it, or clear the line with Ctrl+U, and try again")
	}
	return nil
}

// DeviceHistory is what a device has kept.
type DeviceHistory struct {
	Entries []history.Typed `json:"entries"`
}

// AskHistory types a command into an open session and returns the list that the
// device answers with. It uses this session, not another connection. sure is set
// when the user has said that the last line is a prompt.
func (a *App) AskHistory(tab, command string, sure bool) (*DeviceHistory, error) {
	if a.security.Strict() {
		return nil, errors.New("STIG hardening blocks fetching device command history")
	}
	t, err := a.tab(tab)
	if err != nil {
		return nil, err
	}
	if command = strings.TrimRight(command, " \r\n"); strings.TrimSpace(command) == "" || strings.ContainsAny(command, "\r\n") {
		return nil, errors.New("say which command shows the history, in one line")
	}
	var out *DeviceHistory
	j := a.start(a.ctx, t.ID, "history", "Ask for the command history", func(ctx context.Context, j *job) error {
		text, err := t.ask(ctx, command, sure)
		if err != nil {
			return err
		}
		out = &DeviceHistory{Entries: history.Device(text, command)}
		return nil
	})
	<-j.ended
	if j.State != "done" {
		return nil, errors.New(or(j.Error, "stopped"))
	}
	return out, nil
}

// ask runs one command in the session without showing it.
func (t *Tab) ask(ctx context.Context, command string, sure bool) (text string, err error) {
	if !t.sendMu.TryLock() {
		return "", errors.New("something else is being sent to this session, wait for its end")
	}
	defer t.sendMu.Unlock()
	line := t.stream.Current()
	t.mu.Lock()
	err = t.free(line)
	if err == nil && t.veil != seen {
		err = errors.New("the answer to the last question is still coming")
	}
	if err == nil && !sure && !history.IsPrompt(line) {
		err = errors.New("check that the terminal is at a prompt first")
	}
	if err != nil {
		t.mu.Unlock()
		return "", err
	}
	// Bind prompt probes, cancellation and any delayed input to this connection.
	life := bindAttempt(context.Background(), t, t.life)
	r := &capture.Terminal{Send: func(s string) error { return t.writeContext(life, s) }, Patience: 20 * time.Second}
	t.reader, t.veil = r, hidden
	t.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	prompt, err := r.Prompt(ctx)
	if err == nil {
		text, err = r.Run(ctx, prompt, command)
	}
	var no capture.Refused
	ready := err == nil || errors.As(err, &no)
	if !ready {
		ready = t.giveUp(r, prompt)
	}
	t.mu.Lock()
	if t.reader != r || t.veil != hidden {
		t.mu.Unlock()
		return "", errNotConnected
	}
	late := t.late
	t.reader, t.veil, t.late = nil, seen, ""
	if !ready && prompt != "" && t.conn != nil {
		// A silent interval does not prove the device has stopped sending
		// secrets. Don't resume logging or type queued input into that reply.
		t.veil = blocked
		t.mu.Unlock()
		return "", errHistoryBlocked
	}
	t.mu.Unlock()
	if ready && late != "" {
		r.Send(late)
	}
	// Capture errors include the raw command, prompt or lines from the reply.
	// Never include those in job errors, notifications or the history pane.
	switch {
	case err == nil:
		return text, nil
	case errors.As(err, &no):
		return "", errors.New("Invalid input. The device refused the history command")
	case ctx.Err() != nil:
		return "", ctx.Err()
	default:
		return "", errors.New("could not complete the device history request")
	}
}

var errHistoryBlocked = errors.New("the prompt did not return after the history request. Reconnect to resume this session")

// giveUp discards the interrupted reply, including late output. A failed
// probe has not run the history command yet.
func (t *Tab) giveUp(r *capture.Terminal, prompt string) bool {
	r.Leave()
	quiet := func(longest time.Duration) bool {
		for end := time.Now().Add(longest); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if r.Quiet() > 500*time.Millisecond {
				return true
			}
		}
		return false
	}
	quiet(2 * time.Second)
	if prompt == "" {
		return false
	}
	if !r.At(prompt) {
		r.Send("\x03")
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if r.At(prompt) && r.Quiet() > 500*time.Millisecond {
				return true
			}
		}
	}
	return r.At(prompt)
}

// covered bypasses scrollback, rules and logging for a private response.
func (t *Tab) covered(text []byte) bool {
	t.mu.Lock()
	v, r := t.veil, t.reader
	t.mu.Unlock()
	if v == hidden && r != nil {
		r.Write(text)
	}
	return v != seen
}
