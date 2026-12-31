package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/argentumseven/gigaputty/internal/history"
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
	job       *job
	sent      int
	t         *Tab
	selection string
	answers   map[string]string
	looked    *looked

	from textstream.Pos // output since the last text sent
	next textstream.Pos // where the next wait looks
	cmd  string         // end of the last command sent, whose echo is not output
	echo time.Time      // how long to wait for that echo

	entered bool // it has pressed Enter, in the line enterAt
	enterAt int
	last    time.Time // when it has sent something

	loginStep int      // one-based for a sign-in step, zero otherwise
	trigger   *trigger // set only for an output-triggered reply
	trusted   bool     // which has waited for this very question
	quiet     bool     // nobody is there to answer a question
	web       bool     // for a web request
}

// Prompts whose answer is not echoed.
var hiddenPrompt = regexp.MustCompile(`(?i)(pass(word|phrase|code)?|secret|token|pin|otp|code)\b[^#>$]*:\s*$`)

func (e *macroEnv) Send(ctx context.Context, data string, own bool) error {
	cur := e.t.stream.Current()
	if own && e.loginStep == 0 && history.AsksSecret(cur) {
		return errors.New(e.t.called() + ownText)
	}
	hidden := hiddenPrompt.MatchString(cur)
	e.from = e.t.stream.Mark()
	e.next, e.cmd, e.trusted = e.from, "", false
	if strings.ContainsAny(data, "\r\n") {
		e.entered, e.enterAt = true, e.from.Line
	}
	lines := strings.FieldsFunc(data, func(r rune) bool { return r == '\r' || r == '\n' })
	if len(lines) > 0 && !hidden && strings.ContainsAny(data[len(data)-1:], "\r\n") {
		// The end is enough: some devices scroll long lines sideways, and Tab
		// changes what comes before it.
		c := lines[len(lines)-1]
		c = strings.TrimSpace(c[strings.LastIndexFunc(c, unicode.IsControl)+1:])
		if r := []rune(c); len(r) > 24 {
			c = string(r[len(r)-24:])
		}
		e.cmd = c
	}
	err := e.t.send(ctx, data)
	e.sentNow()
	if err == nil && e.job != nil && e.job.Operation != "" {
		e.sent++
		e.t.app.progress(e.job, fmt.Sprintf("%d sends", e.sent), int64(e.sent), 0)
	}
	e.echo = time.Now().Add(time.Second + time.Duration(len(lines))*100*time.Millisecond)
	return err
}

func (e *macroEnv) Break(ctx context.Context) error { return e.t.sendBreak(ctx, 0) }

// skipEcho moves past the line that repeats the command, if it is the given one
// or, with later set, one after that.
func (e *macroEnv) skipEcho(line int, later bool) bool {
	if e.cmd == "" {
		return false
	}
	lines := strings.Split(e.t.stream.Since(textstream.Pos{Line: line}), "\n")
	if !later {
		lines = lines[:1]
	}
	for i, l := range lines {
		l = strings.TrimSpace(l)
		if !strings.HasSuffix(l, e.cmd) {
			continue
		}
		e.from = textstream.Pos{Line: line + i + 1}
		if e.next.Line < e.from.Line {
			e.next = e.from
		}
		// Without a prompt in front it was typed ahead. The shell repeats it
		// when the prompt comes.
		if l != e.cmd {
			e.cmd = ""
		}
		return true
	}
	return false
}

func (e *macroEnv) Wait(ctx context.Context, re *rx.Regexp, timeout time.Duration) ([]string, error) {
	wctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if e.cmd != "" && e.next == e.from {
		// What comes before the echo belongs to an earlier command, for example
		// its prompt.
		ectx, cancel := context.WithDeadline(wctx, e.echo)
		e.t.stream.WaitIdle(ectx, 0, func(string) bool { return e.skipEcho(e.from.Line, true) })
		cancel()
	}
	for {
		m, err := e.t.stream.Wait(wctx, e.next, re)
		if err != nil {
			if ctx.Err() == nil {
				err = macro.ErrTimeout
			}
			return nil, err
		}
		if m.Next.Line == e.t.stream.Mark().Line {
			// Give the rest of the line a moment to arrive.
			sctx, cancel := context.WithTimeout(wctx, time.Second)
			e.t.stream.WaitIdle(sctx, 60*time.Millisecond, nil)
			cancel()
			if m2, err := e.t.stream.Wait(wctx, e.next, re); err == nil {
				m = m2
			}
		}
		if e.skipEcho(m.Next.Line, false) {
			continue
		}
		e.next = m.Next
		return m.Groups, nil
	}
}

func (e *macroEnv) Output() string {
	e.skipEcho(e.from.Line, true)
	return e.t.stream.Since(e.from)
}

func (e *macroEnv) Var(ctx context.Context, name string) (string, error) {
	if err := e.t.app.requireOpen(); err != nil {
		return "", err
	}
	t := e.t
	t.mu.Lock()
	s := t.session
	t.mu.Unlock()
	switch name {
	case "username":
		return e.username(ctx)
	case "host":
		if s.Host == "" {
			return "", errors.New("this session has no address for {{host}}")
		}
		return s.Host, nil
	case "port":
		if s.Port == 0 {
			s.Port = model.DefaultPort(s.Protocol)
		}
		if s.Port == 0 {
			return "", errors.New("this session has no port for {{port}}")
		}
		return fmt.Sprint(s.Port), nil
	case "name", "session":
		return s.Name, nil
	case "selection":
		if e.web {
			return "", errors.New("{{selection}} is only for text that goes to a terminal")
		}
		// Without it a command would mean something else.
		if strings.TrimSpace(e.selection) == "" {
			return "", errors.New("select the text for {{selection}} in the terminal first")
		}
		return e.selected(ctx)
	}
	return "", errors.New("unknown value " + name)
}

// username is the name that the session is signed in with. A console does not
// tell it, so there the user does.
func (e *macroEnv) username(ctx context.Context) (string, error) {
	t := e.t
	if v, ok := t.got.Load("username"); ok {
		return v.(string), nil
	}
	if v := t.options(ctx).Session.Username; v != "" {
		return v, nil
	}
	label := "User name for " + t.called()
	var out map[string]string
	if err := t.app.ask(ctx, t.ID, "macro", []macro.Question{{Label: label}}, &out); err != nil {
		return "", err
	}
	v := strings.TrimSpace(plainText(out[label]))
	if v == "" || strings.Contains(v, "\n") {
		return "", errors.New("there is no user name to send")
	}
	t.mu.Lock()
	t.user = v
	t.mu.Unlock()
	return v, nil
}

// looked remembers what the user agreed to send, for all sessions of a macro.
type looked struct {
	mu     sync.Mutex
	agreed string
}

// selected prepares the text that is selected in a terminal, which comes from a
// server. It has no control characters, and it is shown first when it has several
// lines, because each of them runs as a command.
func (e *macroEnv) selected(ctx context.Context) (string, error) {
	text := strings.TrimRight(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(plainText(e.selection)), "\n")
	if !strings.Contains(text, "\n") {
		return text, nil
	}
	if e.looked == nil {
		e.looked = &looked{}
	}
	e.looked.mu.Lock()
	defer e.looked.mu.Unlock()
	if e.looked.agreed != text {
		ok := false
		q := map[string]any{"title": "Send the selected text?", "text": fmt.Sprintf("This macro sends the selected text, which has %d lines. Each line runs as a command.", strings.Count(text, "\n")+1), "code": text, "ok": "Send"}
		if err := e.t.app.ask(ctx, e.t.ID, "confirm", q, &ok); err != nil || !ok {
			return "", transport.ErrCanceled
		}
		e.looked.agreed = text
	}
	return strings.ReplaceAll(text, "\n", "\r"), nil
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
	if err := t.app.requireOpen(); err != nil {
		return err
	}
	if t.app.security.Strict() && (env == nil || env.loginStep != 0 || env.trigger != nil || env.quiet) {
		return errors.New("STIG hardening only runs a macro when you start it")
	}
	parse := macro.Parse
	if env != nil && env.loginStep != 0 {
		parse = macro.ParseLogin
	}
	m, err := parse(text, t.app.snippet)
	if err != nil {
		return err
	}
	if err := noPassword(m.Written()); err != nil {
		return err
	}
	if env == nil {
		env = &macroEnv{}
	}
	// Parse before asking so edits to referenced snippets cannot change the
	// approved macro. No variables, credentials or matching output go into it.
	if env.loginStep != 0 || env.trigger != nil {
		if err := t.approveReply(ctx, env, text); err != nil {
			return err
		}
	}
	env.t = t
	env.from = t.stream.Mark()
	env.next = env.from
	return m.Run(ctx, env)
}

// noPassword refuses text with a password in it, given the place where it is.
// Everybody could read it in the button, and on the screen after a press.
func noPassword(where string) error {
	if where == "" {
		return nil
	}
	return fmt.Errorf("there is a password in the text (%s). A button cannot have one. Take it out and type it in the terminal", where)
}

// CheckInsert decides about text that a button types as it is.
func CheckInsert(a *App, tab, text string) error {
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	if history.AsksSecret(t.stream.Current()) {
		return errors.New(t.called() + ownText)
	}
	return noPassword(macro.WrittenIn(text))
}

const ownText = " asks for a password, and a button cannot have one in its text. Type it in the terminal"

// WrittenPassword tells where the text of a button has a password in it, without
// the password. It is empty if there is none.
func WrittenPassword(a *App, b model.Button) string {
	switch b.Action {
	case "insert":
		return macro.WrittenIn(b.Value)
	case "send", "":
		if m, err := macro.Parse(b.Value, a.snippet); err == nil {
			return m.Written()
		}
	}
	return ""
}

// login runs the sign-in steps of a session.
func (t *Tab) login(ctx context.Context, pos textstream.Pos, steps []model.LoginStep) error {
	for i, s := range steps {
		env := &macroEnv{loginStep: i + 1}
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
			env.trusted = pos.Line == t.stream.Mark().Line
		}
		if err := t.runMacro(ctx, s.Send, env); err != nil {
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
	targets := make([]MacroTarget, len(tabs))
	for i, tab := range tabs {
		targets[i].Tab = tab
	}
	return a.RunMacroAt(targets, name, text, selection)
}

type MacroTarget struct {
	Guarded    bool   `json:"guarded,omitempty"`
	Tab        string `json:"tab"`
	Generation int    `json:"generation"`
	Operation  string `json:"operation"`
}

// RunMacroAt verifies every selected destination before starting any work.
func (a *App) RunMacroAt(tabs []MacroTarget, name, text, selection string) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	m, err := macro.Parse(text, a.snippet)
	if err != nil {
		return err
	}
	if err := noPassword(m.Written()); err != nil {
		return err
	}
	if len(tabs) == 0 {
		return errors.New("no terminal is selected")
	}
	list := make([]*Tab, 0, len(tabs))
	lives := map[*Tab]context.Context{}
	for _, dest := range tabs {
		t, err := a.tab(dest.Tab)
		if err != nil {
			return err
		}
		if _, ok := lives[t]; ok {
			continue
		}
		t.mu.Lock()
		gen, life, open := t.gen, t.life, !t.closed && t.state == "open"
		guarded := t.guarded()
		t.mu.Unlock()
		if !open || life == nil || life.Err() != nil || dest.Generation != 0 && (dest.Generation != gen || guarded != dest.Guarded) || len(dest.Operation) > 80 {
			return errNotConnected
		}
		lives[t] = context.WithValue(bindAttempt(life, t, life), pasteOperation{}, dest.Operation)
		list = append(list, t)
	}
	go func() {
		var askErr error
		var answers map[string]string
		if len(m.Questions) > 0 {
			askErr = a.ask(lives[list[0]], tabs[0].Tab, "macro", m.Questions, &answers)
		}
		seen := &looked{}
		for _, t := range list {
			a.start(lives[t], t.ID, "macro", or(name, "Macro"), func(ctx context.Context, j *job) error {
				if askErr != nil {
					return transport.ErrCanceled
				}
				return t.runMacro(ctx, text, &macroEnv{job: j, selection: selection, answers: answers, looked: seen})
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

	mu      sync.Mutex
	last    map[string]time.Time // per tab
	pending sync.Map             // local connection attempts already handling this trigger
}

// A fixed reply can submit a command to a local shell. Ask even when no
// variables are involved, including for saved "After sign-in" steps.
func (t *Tab) approveReply(ctx context.Context, env *macroEnv, text string) error {
	t.mu.Lock()
	local, name, guarded := t.session.Protocol == model.ProtoLocal, t.session.Name, t.guarded()
	t.mu.Unlock()
	tr := env.trigger
	if !local && (tr == nil || !guarded && !strings.Contains(text, "{{")) {
		return nil
	}
	q := map[string]any{"danger": true}
	if tr != nil {
		q["title"] = "Allow output trigger “" + tr.Name + "”?"
	} else {
		q["title"] = fmt.Sprintf("Allow local sign-in step %d?", env.loginStep)
	}
	if local {
		if err := t.app.allowed("automation"); err != nil {
			return err
		}
		warning := "Send this macro to the local shell “" + or(name, "Local shell") + "”? It can run commands on this computer."
		if tr == nil {
			warning += " Declining stops the remaining sign-in steps."
		}
		q["text"], q["ok"], q["safe"], q["template"] = warning, "Send once", true, text
	} else {
		q["ok"] = "Allow once"
		q["text"] = "Terminal output matched a trigger that can run commands or access local data. Only allow it on a trusted connection."
	}
	var ok bool
	if err := t.app.ask(ctx, t.ID, "confirm", q, &ok); err != nil || !ok {
		return transport.ErrCanceled
	}
	if local && tr != nil && !t.app.triggerActive(tr) {
		return transport.ErrCanceled
	}
	return ctx.Err()
}

// A trigger can be edited, disabled or deleted while its question is open.
func (a *App) triggerActive(tr *trigger) bool {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Contains(a.triggers, tr)
}

// Called on startup and under configMu after each edit. Keep the cooldowns
// and pending questions of unchanged rules. A disabled rule loses its old
// identity even if it is re-enabled with exactly the same settings.
func (a *App) loadTriggers() {
	var list []model.Trigger
	if a.allowed("automation") == nil {
		if saved, err := a.store.Triggers(); err == nil {
			list = saved
		}
	}
	a.mu.Lock()
	old := a.triggers
	a.mu.Unlock()
	existing := make(map[model.Trigger]*trigger, len(old))
	for _, tr := range old {
		existing[tr.Trigger] = tr
	}
	var out []*trigger
	for _, t := range list {
		if t.Disabled {
			continue
		}
		if tr := existing[t]; tr != nil {
			out = append(out, tr)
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
	if a.requireOpen() != nil {
		return
	}
	t.mu.Lock()
	rec := t.recorder
	t.mu.Unlock()
	if rec != nil {
		rec.shown(line)
	}
	a.mu.Lock()
	list := a.triggers
	a.mu.Unlock()
	if len(list) == 0 {
		return
	}
	t.mu.Lock()
	only, life, local, private, gen := t.session.Triggers, t.life, t.session.Protocol == model.ProtoLocal, t.private, t.gen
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
		case "send", "script":
			if life == nil || life.Err() != nil || private {
				continue
			}
			ctx := bindAttempt(life, t, life)
			a.start(ctx, t.ID, "macro", tr.Name, func(ctx context.Context, _ *job) error {
				// A continuing stream of matching output must not stack copies
				// of a local approval dialog, even after the cooldown expires.
				if local {
					if _, busy := tr.pending.LoadOrStore(life, true); busy {
						return transport.ErrCanceled
					}
					defer tr.pending.Delete(life)
				}
				if tr.Action == "script" {
					return a.runScript(ctx, t.ID, gen, tr.Value, nil, tr)
				}
				return t.runMacro(ctx, tr.Value, &macroEnv{trigger: tr})
			})
		default:
			t.flush()
			a.shell.Emit("trigger", map[string]any{"tab": t.ID, "name": tr.Name, "action": tr.Action, "text": or(tr.Value, line), "line": line})
		}
	}
}

// recorder turns typed commands into a macro.
type recorder struct {
	mu     sync.Mutex
	steps  []recorded
	line   []rune
	prompt string // what was on the line before typing
	typing bool
}

type recorded struct {
	wait, prompt, text string
	seen, judged       bool // whether the text was shown, and whether that is known
}

func (r *recorder) typed(data, current string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	secret := history.AsksSecret(current)
	for _, c := range data {
		if !r.typing {
			r.typing, r.prompt = true, strings.TrimSpace(current)
			current = "" // more lines in one go have no prompt yet
		}
		switch c {
		case '\r':
			s := recorded{prompt: r.prompt, text: string(r.line)}
			if secret || history.AsksSecret(r.prompt) {
				s.text, s.judged = "*", true // not even in memory
			}
			if p := []rune(r.prompt); len(p) > 0 && len(r.steps) > 0 {
				s.wait = string(p[max(0, len(p)-40):])
			}
			s.judged = s.judged || s.text == ""
			r.steps = append(r.steps, s)
			r.line, r.typing = nil, false
		case 0x7f, '\b':
			r.line = r.line[:max(0, len(r.line)-1)]
		default:
			r.line = append(r.line, c)
		}
	}
}

// shown looks at a finished line of output. Passwords are not echoed and must
// not end up in a macro, so that the first line after Enter has to show that
// something was typed after the prompt.
func (r *recorder) shown(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line = strings.TrimSpace(line)
	for i := range r.steps {
		s := &r.steps[i]
		if s.judged {
			continue
		}
		after, ok := strings.CutPrefix(line, s.prompt)
		if s.prompt == "" || !ok {
			text := strings.TrimSpace(s.text)
			ok = text != "" && strings.HasSuffix(line, text)
			after = text
		}
		s.judged, s.seen = true, ok && strings.Trim(after, " *•") != ""
		return
	}
}

func (r *recorder) macro() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, s := range r.steps {
		// Wait for the prompt that was on screen before this line was typed.
		if s.wait != "" {
			fmt.Fprintf(&b, "{{wait:%s$}}", rx.Quote(s.wait))
		}
		if s.text != "" && !s.seen {
			b.WriteString("{{?!Hidden input}}")
		} else {
			b.WriteString(macro.Escape(s.text))
		}
		b.WriteString(`\r`)
	}
	return b.String()
}

// Record starts or stops recording what is typed. Stopping returns the macro.
func (a *App) Record(tab string, on bool) (string, error) {
	t, err := a.tab(tab)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	if t.private {
		t.mu.Unlock()
		return "", errors.New("recording is disabled in a private tab")
	}
	r := t.recorder
	if t.recorder = nil; on {
		t.recorder = &recorder{}
	}
	t.mu.Unlock()
	t.emit()
	if on || r == nil {
		return "", nil
	}
	return r.macro(), nil
}
