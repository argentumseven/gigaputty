package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/rx"
	"github.com/argentumseven/gigaputty/internal/textstream"
	"github.com/argentumseven/gigaputty/internal/transport"
)

func (a *App) snippet(name string) (string, bool) {
	list, err := a.store.Snippets()
	if err != nil {
		return "", false
	}
	for _, s := range list {
		if strings.EqualFold(s.Name, name) {
			return s.Body, true
		}
	}
	return "", false
}

// macroEnv connects a macro to a tab.
type macroEnv struct {
	t         *Tab
	selection string
	answers   map[string]string

	from textstream.Pos // output since the last text sent
	next textstream.Pos // where the next wait looks
	cmd  string         // last command sent, whose echo is not output
}

func (e *macroEnv) Send(ctx context.Context, data string) error {
	e.from = e.t.stream.Mark()
	e.next, e.cmd = e.from, ""
	lines := strings.FieldsFunc(data, func(r rune) bool { return r == '\r' || r == '\n' })
	if len(lines) > 0 && strings.ContainsAny(data[len(data)-1:], "\r\n") {
		e.cmd = strings.TrimSpace(lines[len(lines)-1])
	}
	return e.t.send(ctx, data)
}

func (e *macroEnv) Break() error { return e.t.sendBreak() }

// skipEcho moves past the line that repeats the command. It reports whether
// line is that echo.
func (e *macroEnv) skipEcho(line int) bool {
	if e.cmd == "" {
		return false
	}
	text, _, _ := strings.Cut(e.t.stream.Since(textstream.Pos{Line: line}), "\n")
	if !strings.HasSuffix(strings.TrimSpace(text), e.cmd) {
		return false
	}
	e.from = textstream.Pos{Line: line + 1}
	e.next, e.cmd = e.from, ""
	return true
}

func (e *macroEnv) Wait(ctx context.Context, re *rx.Regexp, timeout time.Duration) ([]string, error) {
	wctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		m, err := e.t.stream.Wait(wctx, e.next, re)
		if err != nil {
			if ctx.Err() == nil {
				err = macro.ErrTimeout
			}
			return nil, err
		}
		if m.Next == e.t.stream.Mark() {
			// The match ends where the output ends so far. Give the rest of
			// the word a moment to arrive.
			sctx, cancel := context.WithTimeout(wctx, time.Second)
			e.t.stream.WaitIdle(sctx, 60*time.Millisecond, nil)
			cancel()
			if m2, err := e.t.stream.Wait(wctx, e.next, re); err == nil {
				m = m2
			}
		}
		if e.skipEcho(m.Next.Line) {
			continue
		}
		e.next = m.Next
		return m.Groups, nil
	}
}

func (e *macroEnv) Output() string {
	if e.cmd != "" {
		for i, l := range strings.Split(e.t.stream.Since(e.from), "\n") {
			if strings.HasSuffix(strings.TrimSpace(l), e.cmd) {
				next := e.next
				e.skipEcho(e.from.Line + i)
				if next.Line > e.next.Line || next.Line == e.next.Line && next.Col > e.next.Col {
					e.next = next
				}
				break
			}
		}
	}
	return e.t.stream.Since(e.from)
}

func (e *macroEnv) Var(ctx context.Context, name string) (string, error) {
	t := e.t
	t.mu.Lock()
	s := t.session
	t.mu.Unlock()
	switch name {
	case "username":
		if s.CredentialID != "" {
			return t.options(ctx).Session.Username, nil
		}
		return s.Username, nil
	case "password", "enable":
		key, title := transport.PasswordKey(&s), "Password"
		if name == "enable" {
			key, title = transport.EnableKey(&s), "Enable password"
		}
		if v, ok := t.app.vault.Get(key); ok {
			return v, nil
		}
		v, save, err := (&prompter{t}).Secret(ctx, transport.SecretQuestion{Title: s.Name, Prompt: title, CanSave: s.ID != "" || s.CredentialID != ""})
		if err != nil {
			return "", err
		}
		if save {
			err = t.app.vault.Set(key, v)
		} else {
			t.app.vault.Remember(key, v)
		}
		return v, err
	case "host":
		return s.Host, nil
	case "port":
		if s.Port == 0 {
			s.Port = model.DefaultPort(s.Protocol)
		}
		return fmt.Sprint(s.Port), nil
	case "name":
		return s.Name, nil
	case "selection":
		return e.selection, nil
	case "clipboard":
		return t.app.shell.Clipboard()
	}
	return "", errors.New("unknown value " + name)
}

func (e *macroEnv) Ask(ctx context.Context, q []macro.Question) (map[string]string, error) {
	if e.answers != nil {
		return e.answers, nil
	}
	var out map[string]string
	err := e.t.app.ask(ctx, e.t.ID, "macro", q, &out)
	return out, err
}

func (t *Tab) runMacro(ctx context.Context, text string, env *macroEnv) error {
	m, err := macro.Parse(text, t.app.snippet)
	if err != nil {
		return err
	}
	if env == nil {
		env = &macroEnv{}
	}
	env.t = t
	env.from = t.stream.Mark()
	env.next = env.from
	return m.Run(ctx, env)
}

// login runs the sign-in steps of a session.
func (t *Tab) login(ctx context.Context, pos textstream.Pos, steps []model.LoginStep) error {
	for i, s := range steps {
		if s.Expect != "" {
			re, err := rx.Compile(s.Expect, false)
			if err != nil {
				return fmt.Errorf("step %d: %w", i+1, err)
			}
			wait := time.Duration(orN(s.TimeoutSec, 30)) * time.Second
			wctx, cancel := context.WithTimeout(ctx, wait)
			m, err := t.stream.Wait(wctx, pos, re)
			cancel()
			if err != nil {
				if ctx.Err() == nil && s.Optional {
					continue
				}
				if ctx.Err() == nil {
					err = fmt.Errorf("step %d: %q did not appear within %d seconds", i+1, s.Expect, int(wait.Seconds()))
				}
				return err
			}
			pos = m.Next
		}
		if err := t.runMacro(ctx, s.Send, nil); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	return nil
}

func (t *Tab) waitPrompt(ctx context.Context, pos textstream.Pos, pattern string) error {
	re, err := rx.Compile(pattern, false)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	// The prompt that was there before the line was sent does not count.
	for {
		m, err := t.stream.Wait(ctx, pos, re)
		if err != nil {
			return errors.New("the prompt did not come back within a minute")
		}
		if m.Next.Line > pos.Line {
			return nil
		}
		pos = m.Next
	}
}

// RunMacro sends a macro to one or more tabs. Questions are asked once.
func (a *App) RunMacro(tabs []string, name, text, selection string) error {
	m, err := macro.Parse(text, a.snippet)
	if err != nil {
		return err
	}
	if len(tabs) == 0 {
		return errors.New("no terminal is selected")
	}
	list := make([]*Tab, 0, len(tabs))
	for _, id := range tabs {
		t, err := a.tab(id)
		if err != nil {
			return err
		}
		list = append(list, t)
	}
	go func() {
		var answers map[string]string
		if len(m.Questions) > 0 {
			if a.ask(a.ctx, tabs[0], "macro", m.Questions, &answers) != nil {
				return
			}
		}
		for _, t := range list {
			a.start(a.ctx, t.ID, "macro", or(name, "Macro"), func(ctx context.Context, _ *job) error {
				return t.runMacro(ctx, text, &macroEnv{selection: selection, answers: answers})
			})
		}
	}()
	return nil
}

// MacroPreview is what the button editor shows while typing.
type MacroPreview struct {
	Error     string           `json:"error,omitempty"`
	Questions []macro.Question `json:"questions"`
	Steps     []macro.Item     `json:"steps"`
}

// PreviewMacro describes a macro step by step.
func (a *App) PreviewMacro(text string, answers map[string]string) MacroPreview {
	m, err := macro.Parse(text, a.snippet)
	if err != nil {
		return MacroPreview{Error: err.Error()}
	}
	return MacroPreview{Questions: m.Questions, Steps: m.Preview(answers)}
}

// CheckAnswer reports why an answer to a macro question is not acceptable.
func (a *App) CheckAnswer(pattern, answer string) string {
	re, err := rx.Compile(`\A(?:`+pattern+`)\z`, false)
	if err != nil {
		return err.Error()
	}
	if !re.Match(answer) {
		return "Does not match " + pattern
	}
	return ""
}

// MacroHelp is the reference behind the Help button.
func (a *App) MacroHelp() []macro.HelpSection { return macro.Help() }

// PatternMatch is a match in sample text, in UTF-16 units like the window
// counts them.
type PatternMatch struct {
	Line   int      `json:"line"`
	Start  int      `json:"start"`
	End    int      `json:"end"`
	Groups []string `json:"groups"`
	Names  []string `json:"names"`
}

// TryPattern looks for a pattern in sample text, line by line.
func (a *App) TryPattern(pattern, text string) ([]PatternMatch, error) {
	re, err := rx.Compile(pattern, false)
	if err != nil {
		return nil, err
	}
	var out []PatternMatch
	for i, l := range strings.Split(text, "\n") {
		if g, end := re.Find(l); g != nil {
			stop := len(utf16Of(l[:end]))
			out = append(out, PatternMatch{Line: i, Start: stop - len(utf16Of(g[0])), End: stop, Groups: g, Names: re.Names()})
		}
	}
	return out, nil
}

// trigger is a compiled model.Trigger.
type trigger struct {
	model.Trigger
	re *rx.Regexp

	mu   sync.Mutex
	last map[string]time.Time // per tab
}

func (a *App) loadTriggers() {
	list, err := a.store.Triggers()
	if err != nil {
		return
	}
	var out []*trigger
	for _, t := range list {
		if t.Disabled {
			continue
		}
		if re, err := rx.Compile(t.Pattern, t.MatchCase); err == nil {
			out = append(out, &trigger{Trigger: t, re: re, last: map[string]time.Time{}})
		}
	}
	a.mu.Lock()
	a.triggers = out
	a.mu.Unlock()
}

// onLine runs for each finished line of output.
func (t *Tab) onLine(line string) {
	a := t.app
	a.mu.Lock()
	list := a.triggers
	a.mu.Unlock()
	if len(list) == 0 {
		return
	}
	t.mu.Lock()
	only := t.session.Triggers
	t.mu.Unlock()
	for _, tr := range list {
		if len(only) > 0 && !slices.Contains(only, tr.ID) || !tr.re.Match(line) {
			continue
		}
		tr.mu.Lock()
		// A trigger that sends something could otherwise set itself off.
		cool := time.Duration(tr.CooldownSec) * time.Second
		if cool == 0 && (tr.Action == "send" || tr.Action == "script") {
			cool = 2 * time.Second
		}
		quiet := time.Since(tr.last[t.ID]) < cool
		if !quiet {
			tr.last[t.ID] = time.Now()
		}
		tr.mu.Unlock()
		if quiet {
			continue
		}
		switch tr.Action {
		case "send":
			a.start(a.ctx, t.ID, "macro", tr.Name, func(ctx context.Context, _ *job) error { return t.runMacro(ctx, tr.Value, nil) })
		case "script":
			a.RunScript(t.ID, tr.Value, nil)
		default:
			t.flush()
			a.shell.Emit("trigger", map[string]any{"tab": t.ID, "name": tr.Name, "action": tr.Action, "text": or(tr.Value, line), "line": line})
		}
	}
}

// recorder turns typed commands into a macro.
type recorder struct {
	mu    sync.Mutex
	buf   strings.Builder
	line  strings.Builder
	count int
}

func (r *recorder) typed(t *Tab, data string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.line.Len() == 0 && data != "\r" {
		// Wait for the prompt that is on screen now before sending this line.
		if p := strings.TrimSpace(t.stream.Current()); p != "" && r.count > 0 {
			if len(p) > 40 {
				p = p[len(p)-40:]
			}
			fmt.Fprintf(&r.buf, "{{wait:%s$}}", rx.Quote(p))
		}
	}
	for _, c := range data {
		switch c {
		case '\r':
			// Passwords are not echoed and must not end up in a macro.
			cur := t.stream.Current()
			if l := r.line.String(); l != "" && !strings.Contains(cur, strings.TrimSpace(l)) {
				r.buf.WriteString("{{?!Hidden input}}")
			} else {
				r.buf.WriteString(macro.Escape(l))
			}
			r.buf.WriteString(`\r`)
			r.line.Reset()
			r.count++
		case 0x7f, '\b':
			l := []rune(r.line.String())
			r.line.Reset()
			if len(l) > 0 {
				r.line.WriteString(string(l[:len(l)-1]))
			}
		default:
			r.line.WriteRune(c)
		}
	}
}

// Record starts or stops recording what is typed. Stopping returns the macro.
func (a *App) Record(tab string, on bool) (string, error) {
	t, err := a.tab(tab)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if on {
		t.recorder = &recorder{}
		return "", nil
	}
	r := t.recorder
	t.recorder = nil
	if r == nil {
		return "", nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String() + macro.Escape(r.line.String()), nil
}
