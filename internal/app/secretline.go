package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/textstream"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// A device shows everything that is typed, except the answer to a question for a
// password. So a macro types a password only there. It waits for the question,
// reads the password when it is there, and looks whether it was accepted.

const (
	settled  = 300 * time.Millisecond // that a prompt stands there before it counts
	unclear  = time.Second            // the same for a question that is not known
	verdict  = 5 * time.Second        // that a device may take to check a password
	complete = 50 * time.Millisecond  // that a question may still go on
)

// place is where a line with a password goes: a question that hides the answer.
type place struct {
	needless bool // the device does not need one
	question string
	pos      textstream.Pos
}

// refusal is what devices say about a wrong password, at the start of a line.
var refusal = regexp.MustCompile(`(?im)^\s*(?:%\s*|su: |sudo: )?(?:bad (?:secrets|passwords?)|access denied|(?:error in )?authentication(?: fail(?:ed|ure))?\b[^:\n]{0,20}$|login (?:incorrect|invalid|failed)|permission denied|sorry, try again|(?:incorrect|invalid|wrong) password|password (?:incorrect|verification failed)|authorization failed)`)

func (t *Tab) called() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return or(t.session.Name, or(t.session.Host, "The device"))
}

// Secret types a line that has a password in it.
func (e *macroEnv) Secret(ctx context.Context, line macro.Line) error {
	at, err := e.place(ctx, line)
	if err != nil || at.needless {
		return err
	}
	var text strings.Builder
	var used []password
	for _, p := range line {
		if p.Name == "" || p.Ask {
			text.WriteString(p.Text)
			continue
		}
		x, err := e.password(ctx, p.Name)
		if err != nil {
			return err
		}
		used = append(used, x)
		text.WriteString(x.value)
	}
	enter := strings.HasSuffix(text.String(), "\r")
	if at.pos, err = e.t.sendSecret(ctx, func() bool { return e.question() == at.question }, text.String()); err != nil {
		return err
	}
	e.from, e.next, e.cmd, e.trusted = at.pos, at.pos, "", false
	e.sentNow()
	if !enter || e.t.stream.FullScreen() { // there the answer cannot be read
		e.keep(used)
		return nil
	}
	e.entered, e.enterAt = true, at.pos.Line
	if e.refused(ctx, at) {
		return e.forget(used)
	}
	e.keep(used)
	return ctx.Err()
}

var errMoved = errors.New("the question changed in the meantime, so no password was sent")

// sentNow remembers when this macro has sent something, to notice what others send.
func (e *macroEnv) sentNow() {
	e.t.mu.Lock()
	e.last = e.t.lastSent
	e.t.mu.Unlock()
}

// question is the line where the device waits. On a console a message of the
// system can push it up, and nobody writes it again. Then it is the line above,
// as long as nobody has typed anything.
func (e *macroEnv) question() string {
	cur := e.t.stream.Current()
	if strings.TrimSpace(cur) != "" || !e.entered {
		return cur
	}
	e.t.mu.Lock()
	alone := e.t.lastSent.Equal(e.last)
	e.t.mu.Unlock()
	if text := e.t.stream.Since(textstream.Pos{Line: e.enterAt}); alone && strings.Contains(text, "\n") {
		if l := lastLine(text); history.AsksSecret(l) {
			return l
		}
	}
	return cur
}

// quietFor tells whether nothing has come for d, and nothing since quiet and more
// were read. Without the second, text from before could count with a line number
// from after an answer.
func quietFor(d, quiet time.Duration, more <-chan struct{}) bool {
	select {
	case <-more:
		return false
	default:
		return quiet >= d
	}
}

// place waits until the device asks for a password and hides the answer. Nothing
// is sent anywhere else, and there is no way around that.
func (e *macroEnv) place(ctx context.Context, line macro.Line) (place, error) {
	t := e.t
	name, begun := t.called(), time.Now()
	if !line.Alone() { // the device repeats a command
		return place{}, errors.New(name + " would show this password on the screen, so it was not sent")
	}
	for {
		_, quiet, more := t.stream.Next()
		at, cur := t.stream.Mark(), e.question()
		quiet = min(quiet, time.Since(begun))
		here := place{question: cur, pos: at}
		patience := time.Second
		switch prompt := history.IsPrompt(cur); {
		case e.entered && at.Line <= e.enterAt:
			// it has not even taken the last Enter
		case e.trusted && !prompt && !history.AsksUser(cur):
			return here, nil
		case t.stream.FullScreen():
			return here, errors.New("a program on " + name + " has the whole screen, so it is not clear whether it hides a password. None was sent")
		case history.AsksSecret(cur):
			if patience = complete; quietFor(patience, quiet, more) {
				return here, t.untouched()
			}
		case prompt:
			// Before the command is there, this is the prompt of an earlier one.
			if e.cmd != "" && !e.skipEcho(e.enterAt, true) && time.Now().Before(e.echo) {
				patience = min(patience, time.Until(e.echo))
				quiet = 0
			} else if patience = settled; quietFor(patience, quiet, more) {
				if !e.entered {
					return here, errors.New(name + " is not asking for a password, so none was sent")
				}
				if line[0].Name == "enable" && !line[0].Ask && strings.HasSuffix(strings.TrimSpace(cur), "#") {
					here.needless = true // it is in privileged mode already
					return here, nil
				}
				return here, errors.New(name + " did not ask for a password, so none was sent")
			}
		case strings.HasSuffix(strings.TrimRight(cur, " "), ":"):
			if patience = unclear; quietFor(patience, quiet, more) {
				if history.AsksUser(cur) {
					return here, errors.New(name + " asks for a user name, so no password was sent")
				}
				return here, fmt.Errorf("it is not clear whether %s hides the answer to %q, so no password was sent. Type it in the terminal", name, strings.TrimSpace(cur))
			}
		}
		if time.Since(begun) >= macro.WaitTimeout {
			return here, fmt.Errorf("%s did not ask for a password within %d seconds, so none was sent", name, int(macro.WaitTimeout.Seconds()))
		}
		select {
		case <-more:
		case <-time.After(max(patience-quiet, time.Millisecond)):
		case <-ctx.Done():
			return here, ctx.Err()
		}
	}
}

// untouched tells whether nothing is typed at the question yet. The device does
// not show that, and the password would be wrong with it.
func (t *Tab) untouched() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.answering || t.begun != "" && t.stream.Mark().Line == t.begunAt {
		return errors.New("something is typed at the question already. Clear it with Ctrl+U, and try again")
	}
	return nil
}

// password is one of the session, and what to do with it once it was accepted.
type password struct {
	name, key, value string
	asked, save      bool
}

func (p password) label() string {
	if p.name == "enable" {
		return "enable password"
	}
	return "password"
}

// password reads a password of the session, or asks for it.
func (e *macroEnv) password(ctx context.Context, name string) (p password, err error) {
	if err := e.t.app.requireOpen(); err != nil {
		return p, err
	}
	t := e.t
	t.mu.Lock()
	s := t.session
	t.mu.Unlock()
	p.name, p.key = name, transport.PasswordKey(&s)
	title := "Password"
	if name == "enable" {
		p.key, title = transport.EnableKey(&s), "Enable password"
	}
	ok := false
	if p.value, ok = t.tabSecrets().Get(p.key); !ok {
		p.asked = true
		q := transport.SecretQuestion{Title: s.Name, Prompt: title, CanSave: s.ID != "" || s.CredentialID != ""}
		if b, bound := t.tabSecrets().(boundSecrets); bound && errors.Is(b.from.check(), errOtherServer) {
			q.CanSave, q.Notes = false, []string{"This session was edited after it connected. The saved password is for its new settings, so it is not sent to this server."}
		}
		if p.value, p.save, err = t.prompter().Secret(ctx, q); err != nil {
			return p, err
		}
	}
	// A vault server can have a line break behind it. That would be one more Enter.
	p.value = strings.TrimRight(p.value, "\r\n")
	if p.value == "" {
		return p, errors.New("there is no " + p.label() + " to send")
	}
	if strings.ContainsFunc(p.value, unicode.IsControl) {
		return p, errors.New("the " + p.label() + " has a control character in it, which cannot be typed")
	}
	return p, nil
}

// keep remembers the passwords that the user has typed, as they were accepted.
func (e *macroEnv) keep(used []password) {
	for _, p := range used {
		if !p.asked {
			continue
		}
		e.t.typedIn.Store(p.key, true)
		if !p.save {
			e.t.tabSecrets().Remember(p.key, p.value)
		} else if err := e.t.tabSecrets().Set(p.key, p.value); err != nil && !errors.Is(err, transport.ErrCanceled) {
			e.t.prompter().note(fmt.Errorf("the password is not saved: %w", err))
		}
	}
}

// refused tells whether the device wants another password. When it says nothing
// for a while, that is not known.
func (e *macroEnv) refused(ctx context.Context, at place) bool {
	ctx, cancel := context.WithTimeout(ctx, verdict)
	defer cancel()
	for {
		cur, quiet, more := e.t.stream.Next()
		if e.t.stream.Mark().Line > at.pos.Line {
			if refusal.MatchString(e.t.stream.Since(at.pos)) {
				return true
			}
			if strings.TrimSpace(cur) != "" && quietFor(2*complete, quiet, more) {
				return history.AsksSecret(cur) && strings.TrimSpace(cur) == strings.TrimSpace(at.question)
			}
		}
		select {
		case <-more:
		case <-time.After(2 * complete):
		case <-ctx.Done():
			return false
		}
	}
}

// forget drops a password that was wrong, so that the next time asks for it.
func (e *macroEnv) forget(used []password) error {
	name := e.t.called()
	if len(used) == 0 {
		return errors.New(name + " did not accept what you entered")
	}
	p := used[0]
	again := p.asked
	for _, p := range used {
		// The password that opened the session is also there to open it again.
		if _, typed := e.t.typedIn.Load(p.key); !p.asked && (typed || p.name == "enable") {
			_, was := e.t.supplied.LoadAndDelete(p.key)
			again = e.t.app.vault.Forget(p.key) || was || again
		}
	}
	text := name + " did not accept the " + p.label()
	if _, ok := e.t.got.Load(p.key); ok {
		return errors.New(text + " of the vault server")
	}
	if _, there := e.t.tabSecrets().Get(p.key); !there && again {
		return errors.New(text + ". You are asked for it the next time")
	}
	return errors.New(text + " of this session. Change it in the settings of the session if it is wrong")
}

type unseen struct{}

// sendSecret types the answer to a question that hides it. It is not repeated
// here either, and what the tab knows about typed text is only that there was some.
func (t *Tab) sendSecret(ctx context.Context, asked func() bool, text string) (pos textstream.Pos, err error) {
	t.mu.Lock()
	life := t.life
	t.mu.Unlock()
	ctx, cancel := context.WithCancel(context.WithValue(bindAttempt(ctx, t, life), unseen{}, true))
	defer cancel()
	t.sendMu.Lock()
	defer t.sendMu.Unlock()
	defer t.hold(cancel)()
	pos = t.stream.Mark()
	if !asked() {
		return pos, errMoved
	}
	if err := t.untouched(); err != nil {
		return pos, err
	}
	body := strings.TrimRight(text, "\r\n")
	if err := (&sender{t: t}).unseen(ctx, body); err != nil {
		return pos, err
	}
	if end := text[len(body):]; end != "" {
		return pos, t.writeContext(ctx, end)
	}
	return pos, nil
}

// ValueSource says where a macro takes a value of a session from, for the editor.
func ValueSource(a *App, tab, name string) string {
	t, err := a.tab(tab)
	if err != nil || a.requireOpen() != nil {
		return ""
	}
	t.mu.Lock()
	s := t.session
	t.mu.Unlock()
	called := t.called()
	switch name {
	case "username":
		if v, ok := t.got.Load("username"); ok {
			return called + ": " + v.(string) + ", from the vault server"
		}
		if v := t.options(a.ctx).Session.Username; v != "" {
			return called + ": " + v
		}
		return called + ": not known, so you are asked"
	case "host":
		return called + ": " + or(s.Host, "has no address")
	case "port":
		if s.Port == 0 {
			s.Port = model.DefaultPort(s.Protocol)
		}
		if s.Port == 0 {
			return called + ": has no port"
		}
		return called + ": " + fmt.Sprint(s.Port)
	}
	return ""
}
