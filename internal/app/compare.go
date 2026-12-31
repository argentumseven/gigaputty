package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
)

// CompareTarget describes a specific open connection that the user reviewed.
// Never resolve a target by name, endpoint, workspace position or current tab.
type CompareTarget struct {
	Tab        string
	Generation int
	Guarded    bool
	Commands   string
}

// CompareCommands accepts literal terminal lines, never macro expansions or
// terminal control sequences. The editor and the sender share the same checks.
func CompareCommands(text string) ([]string, error) {
	if len(text) > 64<<10 || !utf8.ValidString(text) {
		return nil, errors.New("use up to 64 KiB of UTF-8 commands")
	}
	var lines []string
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		for _, r := range line {
			if !unicode.IsPrint(r) {
				return nil, errors.New("remove control characters, tabs and invisible formatting from the commands")
			}
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 4096 || len(lines) == 32 {
			return nil, errors.New("use up to 32 commands of at most 4096 bytes each")
		}
		if macro.WrittenIn(line) != "" {
			return nil, errors.New("remove credentials from the commands")
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return nil, errors.New("choose a preset or enter a command")
	}
	return lines, nil
}

type compareEnd struct {
	target CompareTarget
	tab    *Tab
	life   context.Context
	lines  []string
	output []string
	bytes  int
}

func (e *compareEnd) check() (string, error) {
	t := e.tab
	t.mu.Lock()
	defer t.mu.Unlock()
	if e.target.Generation <= 0 || t.gen != e.target.Generation || e.target.Guarded != t.guarded() ||
		t.closed || t.life == nil || t.life.Err() != nil || (e.life != nil && e.life != t.life) {
		return "", errors.New("connection changed. Select the session again")
	}
	if model.FilesOnly(t.session.Protocol) || t.port != nil || t.sending != nil || t.veil != seen || t.recorder != nil {
		return "", errors.New("choose an idle terminal without a transfer or recording")
	}
	line := t.stream.Current()
	if err := t.free(line); err != nil {
		return "", err
	}
	if !scriptPrompt(strings.TrimSpace(line)) {
		return "", errors.New("no idle command prompt recognized. Check the terminal or compare selected text")
	}
	e.life = t.life
	return line, nil
}

func sideError(i int, err error) error {
	return fmt.Errorf("%s session — %w", [2]string{"left", "right"}[i], err)
}

// CompareSessions is native-only. A zero target leaves that side completely
// alone during a one-sided refresh. Reserve all participating terminals before
// writing. Keep each reply separate and publish nothing on a failed step.
func CompareSessions(ctx context.Context, a *App, targets [2]CompareTarget, progress func(int, int)) ([2][]string, error) {
	var empty [2][]string
	if err := a.requireOpen(); err != nil {
		return empty, err
	}
	if a.security.Strict() {
		return empty, errors.New("STIG hardening blocks automated comparison commands")
	}
	if err := a.allowed("automation"); err != nil {
		return empty, err
	}
	if targets[0].Tab == targets[1].Tab {
		return empty, errors.New("choose two different open sessions")
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var ends [2]compareEnd
	var active []int
	for i, dest := range targets {
		if dest == (CompareTarget{}) {
			continue
		}
		active = append(active, i)
		lines, err := CompareCommands(dest.Commands)
		if err != nil {
			return empty, sideError(i, err)
		}
		t, err := a.tab(dest.Tab)
		if err != nil {
			return empty, sideError(i, err)
		}
		if !t.sendMu.TryLock() {
			return empty, sideError(i, errors.New("another operation is using this terminal"))
		}
		defer t.sendMu.Unlock()
		e := &ends[i]
		e.target, e.tab, e.lines = dest, t, lines
		if _, err = e.check(); err != nil {
			return empty, sideError(i, err)
		}
		stop := context.AfterFunc(e.life, func() { cancel(sideError(i, errNotConnected)) })
		defer stop()
		t.mu.Lock()
		t.onTyped = func() { cancel(sideError(i, errors.New("typing interrupted the comparison"))) }
		t.mu.Unlock()
		defer func() { t.mu.Lock(); t.onTyped = nil; t.mu.Unlock() }()
	}
	total := max(len(ends[0].lines), len(ends[1].lines))
	for step := range total {
		var prompts [2]string
		for _, i := range active {
			p, err := ends[i].check()
			if err != nil {
				return empty, sideError(i, err)
			}
			prompts[i] = p
		}
		if err := context.Cause(ctx); err != nil {
			return empty, err
		}
		if progress != nil {
			// Queue the previous answer before the UI bookmarks this prompt.
			for _, i := range active {
				ends[i].tab.flush()
			}
			progress(step+1, total)
		}
		finished := make(chan struct{}, 2)
		for _, i := range active {
			go func() {
				e := &ends[i]
				if step < len(e.lines) {
					if err := e.run(ctx, prompts[i], step); err != nil {
						// A single reply may be a refresh of any displayed step.
						if total > 1 {
							err = fmt.Errorf("command %d — %w", step+1, err)
						}
						cancel(sideError(i, err))
					}
				}
				finished <- struct{}{}
			}()
		}
		for range active {
			<-finished
		}
		if err := context.Cause(ctx); err != nil {
			return empty, err
		}
	}
	if err := a.requireOpen(); err != nil {
		return empty, err
	}
	return [2][]string{ends[0].output, ends[1].output}, nil
}

func (e *compareEnd) run(ctx context.Context, prompt string, step int) error {
	t := e.tab
	ctx = bindAttempt(ctx, t, e.life)
	remaining := 8<<20 - e.bytes
	if remaining <= 0 {
		return errors.New("output exceeds 8 MiB")
	}
	r := &capture.Terminal{
		StopAt: func(line string) bool {
			// History also treats pager indicators as questions. Let the
			// capture reader handle only explicit pagination, never a
			// confirmation, login prompt or generic "press any key".
			if history.AskingForCredentials(line) || asksLogin.MatchString(line) {
				return true
			}
			if capture.Pages(line) {
				return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "press ")
			}
			if strings.HasSuffix(strings.TrimSpace(line), "(END)") {
				return !capture.AtPager(line)
			}
			return history.Asks(line)
		},
		MaxBytes: remaining,
	}
	r.Send = func(s string) error {
		if s == "y" {
			return errors.New("confirmation required")
		}
		if s == e.lines[step]+"\r" {
			if line, err := e.check(); err != nil || line != prompt {
				return errors.New("prompt changed")
			}
		}
		return t.writeContext(ctx, s)
	}
	t.mu.Lock()
	t.reader = r
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		if t.reader == r {
			t.reader = nil
		}
		t.mu.Unlock()
	}()
	// Use the actual idle prompt. Sending Enter to discover it could accept
	// an outstanding question or execute a partially typed command.
	text, err := r.Run(ctx, prompt, e.lines[step])
	if err != nil {
		// Keep commands, prompt text and output out of errors and notifications.
		var refused capture.Refused
		if errors.As(err, &refused) {
			if refused.Silent() {
				return errors.New("no output returned")
			}
			return errors.New("command refused. Check the terminal")
		}
		if errors.Is(err, capture.ErrQuestion) {
			return errors.New("input requested. Check the terminal before continuing")
		}
		if errors.Is(err, capture.ErrTooLarge) {
			return errors.New("output exceeds 8 MiB")
		}
		return errors.New("capture stopped. Check the terminal before continuing")
	}
	if len(text) > remaining {
		return errors.New("output exceeds 8 MiB")
	}
	e.output = append(e.output, text)
	e.bytes += len(text)
	return nil
}

// ExportOutput is native-only. Never truncate an original comparison source.
func ExportOutput(a *App, path, text string) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	if a.security.Strict() {
		return errors.New("STIG hardening blocks plain-text exports")
	}
	if !filepath.IsAbs(path) || text == "" {
		return errors.New("choose a new file for the output")
	}
	return a.store.Profile.ExportText(path, text)
}
