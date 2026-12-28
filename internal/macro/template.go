package macro

import (
	"context"
	"errors"
	"strings"
)

// ParseTemplate reads text with tags that is not typed anywhere, such as the
// body of a web request. Backslashes mean nothing in it, and tags that wait
// for output or a time are not possible.
func ParseTemplate(text string) (*Macro, error) {
	m := &Macro{}
	p := &parser{m: m, plain: true, set: map[string]bool{}}
	if err := p.parse(text, &m.steps); err != nil {
		return m, err
	}
	for _, name := range p.used {
		if !p.set[name] {
			return m, errors.New("nothing captures {{$" + name + "}}")
		}
	}
	return m, still(m.steps)
}

func still(steps []*step) error {
	for _, s := range steps {
		switch {
		case s.kind == kWait, s.kind == kSleep, s.kind == kBreak, s.kind == kIf && s.of == nil:
			return errors.New("waiting, pauses and tests of the output are only for buttons that type into a terminal")
		}
		if err := errors.Join(still(s.body), still(s.other)); err != nil {
			return err
		}
	}
	return nil
}

// Render fills in the values. Each goes through escape first.
func (m *Macro) Render(ctx context.Context, env Env, answers map[string]string, escape func(string) string) (string, error) {
	for i := range m.Questions {
		q := &m.Questions[i]
		if err := q.Check(answers[q.Label]); err != nil {
			return "", err
		}
	}
	r := &runner{m: m, env: env, answers: answers, vars: map[string]string{}, escape: escape}
	err := r.run(ctx, m.steps)
	var b strings.Builder
	for _, p := range r.buf {
		b.WriteString(p.Text)
	}
	return b.String(), err
}
