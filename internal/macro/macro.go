// Package macro implements the text macros used by buttons, snippets, login
// steps, triggers and custom keys.
//
// Text is sent as is, except for
//
//	\r \n \t \b \e \\   control characters
//	\xNN \NNN           any byte, hexadecimal or octal
//	\p                  pause for one second
//	\v                  the clipboard
//	{{username}}        and password, enable, host, port, name, date, time,
//	                    clipboard, selection
//	{{?Label}}          ask before sending; {{?Label|default|choice|choice}}
//	{{?!Label}}         ask without showing the input
//	{{wait:regex}}      wait for output, up to 30 seconds
//	{{sleep:500}}       pause in milliseconds
//	{{break}}           send a break
//	{{snippet:Name}}    insert a snippet
package macro

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/rx"
)

// Question is asked before a macro runs.
type Question struct {
	Label   string   `json:"label"`
	Default string   `json:"default,omitempty"`
	Choices []string `json:"choices,omitempty"`
	Secret  bool     `json:"secret,omitempty"`
}

type kind int

const (
	kText kind = iota
	kVar
	kAsk
	kWait
	kSleep
	kBreak
)

type step struct {
	kind kind
	text string
	re   *rx.Regexp
	d    time.Duration
}

// Macro is a parsed macro.
type Macro struct {
	steps     []step
	Questions []Question
}

// Env runs the effects of a macro.
type Env interface {
	Send(ctx context.Context, data string) error
	Break() error
	Wait(ctx context.Context, re *rx.Regexp, timeout time.Duration) error
	// Var returns username, password, enable, host, port, name, clipboard
	// or selection.
	Var(ctx context.Context, name string) (string, error)
	Ask(ctx context.Context, q []Question) (map[string]string, error)
}

// WaitTimeout limits {{wait:…}}.
const WaitTimeout = 30 * time.Second

var variables = []string{"username", "password", "enable", "host", "port", "name", "date", "time", "clipboard", "selection"}

// Parse compiles a macro. snippet resolves {{snippet:Name}} and may be nil.
func Parse(text string, snippet func(name string) (string, bool)) (*Macro, error) {
	m := &Macro{}
	return m, m.parse(text, snippet, 0)
}

func (m *Macro) add(s step) {
	if n := len(m.steps); s.kind == kText && n > 0 && m.steps[n-1].kind == kText {
		m.steps[n-1].text += s.text
		return
	}
	m.steps = append(m.steps, s)
}

func (m *Macro) parse(text string, snippet func(string) (string, bool), depth int) error {
	if depth > 8 {
		return errors.New("snippets include each other")
	}
	for i := 0; i < len(text); {
		switch {
		case text[i] == '\\' && i+1 < len(text):
			i++
			c := text[i]
			i++
			if j := strings.IndexByte(`rntbe\`, c); j >= 0 {
				m.add(step{text: "\r\n\t\b\x1b\\"[j : j+1]})
				continue
			}
			switch {
			case c == 'p':
				m.add(step{kind: kSleep, d: time.Second})
			case c == 'v':
				m.add(step{kind: kVar, text: "clipboard"})
			case c == 'x' && i+2 <= len(text):
				n, err := strconv.ParseUint(text[i:i+2], 16, 8)
				if err != nil {
					m.add(step{text: `\x`})
					continue
				}
				m.add(step{text: string([]byte{byte(n)})})
				i += 2
			case c >= '0' && c <= '3' && i+2 <= len(text):
				n, err := strconv.ParseUint(text[i-1:i+2], 8, 8)
				if err != nil {
					m.add(step{text: `\` + string(c)})
					continue
				}
				m.add(step{text: string([]byte{byte(n)})})
				i += 2
			default:
				m.add(step{text: `\` + string(c)}) // unknown escapes such as \. stay as typed
			}
		case strings.HasPrefix(text[i:], "{{"):
			end := strings.Index(text[i:], "}}")
			if end < 0 {
				m.add(step{text: text[i:]})
				return nil
			}
			// Let a pattern end in a brace: {{wait:a{2}}}
			for i+end+2 < len(text) && text[i+end+2] == '}' {
				end++
			}
			if err := m.tag(text[i+2:i+end], snippet, depth); err != nil {
				return err
			}
			i += end + 2
		default:
			j := strings.IndexAny(text[i+1:], `\{`)
			if j < 0 {
				j = len(text)
			} else {
				j += i + 1
			}
			m.add(step{text: text[i:j]})
			i = j
		}
	}
	return nil
}

func (m *Macro) tag(tag string, snippet func(string) (string, bool), depth int) error {
	if q, ok := strings.CutPrefix(tag, "?"); ok {
		q, secret := strings.CutPrefix(q, "!")
		p := strings.Split(q, "|")
		question := Question{Label: strings.TrimSpace(p[0]), Secret: secret}
		if question.Label == "" {
			question.Label = "Value"
		}
		if len(p) > 1 {
			question.Default = p[1]
		}
		if len(p) > 2 {
			question.Choices = p[1:]
		}
		if !slices.ContainsFunc(m.Questions, func(x Question) bool { return x.Label == question.Label }) {
			m.Questions = append(m.Questions, question)
		}
		m.add(step{kind: kAsk, text: question.Label})
		return nil
	}
	name, arg, _ := strings.Cut(tag, ":")
	switch name = strings.ToLower(strings.TrimSpace(name)); {
	case name == "wait":
		re, err := rx.Compile(arg, false)
		if err != nil {
			return fmt.Errorf("{{%s}}: %w", tag, err)
		}
		m.add(step{kind: kWait, re: re, text: arg})
	case name == "sleep":
		ms, err := strconv.Atoi(strings.TrimSpace(arg))
		if err != nil || ms < 0 {
			return fmt.Errorf("{{%s}}: expected milliseconds", tag)
		}
		m.add(step{kind: kSleep, d: time.Duration(ms) * time.Millisecond})
	case name == "break":
		m.add(step{kind: kBreak})
	case name == "snippet":
		body, ok := "", false
		if snippet != nil {
			body, ok = snippet(strings.TrimSpace(arg))
		}
		if !ok {
			return fmt.Errorf("there is no snippet named %q", strings.TrimSpace(arg))
		}
		return m.parse(body, snippet, depth+1)
	case slices.Contains(variables, name):
		m.add(step{kind: kVar, text: name})
	default:
		m.add(step{text: "{{" + tag + "}}"}) // templates of other tools, e.g. docker --format
	}
	return nil
}

// Run executes the macro.
func (m *Macro) Run(ctx context.Context, env Env) error {
	var answers map[string]string
	if len(m.Questions) > 0 {
		var err error
		if answers, err = env.Ask(ctx, m.Questions); err != nil {
			return err
		}
	}
	// Join text into as few writes as possible, so a macro without pauses
	// reaches the connection in one piece.
	var buf strings.Builder
	flush := func() error {
		if buf.Len() == 0 {
			return nil
		}
		s := buf.String()
		buf.Reset()
		return env.Send(ctx, s)
	}
	for _, s := range m.steps {
		switch s.kind {
		case kText:
			buf.WriteString(s.text)
		case kAsk:
			buf.WriteString(answers[s.text])
		case kVar:
			switch s.text {
			case "date":
				buf.WriteString(time.Now().Format("2006-01-02"))
			case "time":
				buf.WriteString(time.Now().Format("15:04:05"))
			default:
				v, err := env.Var(ctx, s.text)
				if err != nil {
					return err
				}
				buf.WriteString(v)
			}
		default:
			if err := flush(); err != nil {
				return err
			}
			switch s.kind {
			case kWait:
				if err := env.Wait(ctx, s.re, WaitTimeout); err != nil {
					return fmt.Errorf("waiting for %q: %w", s.text, err)
				}
			case kBreak:
				if err := env.Break(); err != nil {
					return err
				}
			case kSleep:
				select {
				case <-time.After(s.d):
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}
	}
	return flush()
}

// Escape turns literal text into macro source.
func Escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\t':
			b.WriteString(`\t`)
		case c == '\\':
			b.WriteString(`\\`)
		case c == 0x1b:
			b.WriteString(`\e`)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
