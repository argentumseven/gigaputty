// Package macro implements the text macros used by buttons, snippets, login
// steps, triggers and custom keys.
//
// Text is sent as is, except for
//
//	\r \n \t \b \e \\   control characters
//	\xNN \NNN           any byte, hexadecimal or octal
//	\p                  pause for one second
//	{{username}}        and host, port, name or session, date, time, selection
//	{{password}}        and enable, the passwords of the session. Only in its
//	                    sign-in steps, see ParseLogin
//	{{?Label}}          ask before sending; {{?Label|default|choice|choice}}
//	{{?Label /regex/}}  accept only answers that match
//	{{?!Label}}         ask without showing the input. Like a password it waits until
//	                    the device asks for one, because it shows everything else
//	{{sleep:500}}       pause in milliseconds
//	{{break}}           send a break
//	{{snippet:Name}}    insert a snippet
//
// Output of the session can steer a macro:
//
//	{{wait:regex}}      wait for output, up to 30 seconds, then stop
//	{{wait 90:regex}}   another time limit in seconds
//	{{wait 5 or continue:regex}}   carry on when nothing matches
//	{{$name}} {{$1}}    text matched by (?<name>…) or the first group of the
//	                    latest wait or if; {{$0}} is the whole match
//	{{if:regex}}…{{else}}…{{end}}  test the output that the last wait looked at,
//	                    from the text sent before it
//	{{if $name:regex}}  test a captured value
//	{{if ?Label:regex}} test an answer
//	{{for port:1-24}}…{{end}}      repeat for a list such as 1-8,12 or
//	                    Gi1/0/1-4 Te1/1/1; the value is {{$port}}. The list may
//	                    contain tags, for example {{for port:{{?Ports|1-4}}}}
package macro

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/argentumseven/gigaputty/internal/rx"
)

// Question is asked before a macro runs.
type Question struct {
	Label   string   `json:"label"`
	Default string   `json:"default,omitempty"`
	Choices []string `json:"choices,omitempty"`
	Secret  bool     `json:"secret,omitempty"`
	Pattern string   `json:"pattern,omitempty"` // the whole answer has to match

	re *rx.Regexp
}

// Check reports why an answer is not acceptable.
func (q *Question) Check(answer string) error {
	if q.re != nil && !q.re.Match(answer) {
		if q.Secret {
			answer = "the answer"
		} else {
			answer = strconv.Quote(answer)
		}
		return fmt.Errorf("%s: %s does not match %s", q.Label, answer, q.Pattern)
	}
	return nil
}

type kind int

const (
	kText     kind = iota
	kVar           // username, date …
	kAsk           // answer to a question
	kCaptured      // {{$name}}
	kWait
	kSleep
	kBreak
	kIf
	kFor
)

type step struct {
	kind kind
	text string // text, name, label or pattern
	re   *rx.Regexp
	d    time.Duration
	soft bool // wait: carry on when the time runs out

	of    []*step // if: the tested value, nil for output; for: the list
	body  []*step
	other []*step // after {{else}}
}

// Macro is a parsed macro.
type Macro struct {
	steps     []*step
	Questions []Question
}

// ErrTimeout is returned by Env.Wait when nothing matched in time.
var ErrTimeout = errors.New("no matching output in time")

// Env runs the effects of a macro.
type Env interface {
	// Send types text. own is set when some of it stands in the macro itself.
	Send(ctx context.Context, data string, own bool) error
	// Secret types a line that has a password in it.
	Secret(ctx context.Context, line Line) error
	Break(ctx context.Context) error
	// Wait returns the groups of the first match after the previous one. It
	// starts looking at the output that followed the last Send.
	Wait(ctx context.Context, re *rx.Regexp, timeout time.Duration) ([]string, error)
	// Output returns what arrived since the last Send.
	Output() string
	// Var returns username, host, port, name or selection.
	Var(ctx context.Context, name string) (string, error)
	Ask(ctx context.Context, q []Question) (map[string]string, error)
}

const (
	// WaitTimeout limits {{wait:…}} without a time of its own.
	WaitTimeout = 30 * time.Second
	// maxRounds limits all loops of one run together.
	maxRounds = 10000
)

var (
	variables = []string{"username", "password", "enable", "host", "port", "name", "session", "date", "time", "selection"}

	asksSecret = regexp.MustCompile(`(?i)\b(?:password|passwd|passphrase|passcode|kennwort|passwort)\b`)

	reWait     = regexp.MustCompile(`^wait(?:\s+(\d+)\s*s?)?(?:\s+or\s+(continue|stop))?$`)
	reIf       = regexp.MustCompile(`^if(?:\s+\$(\w+)|\s+\?(.+))?$`)
	reFor      = regexp.MustCompile(`^for\s+(\w+)$`)
	reCaptured = regexp.MustCompile(`^\$(\w+)$`)
	reTemplate = regexp.MustCompile(`^-?\s*(?:if|range|with|define|block)\s`)
	reRange    = regexp.MustCompile(`^(.*?)(\d+)-(\d+)$`)
)

// block is an open {{if}} or {{for}}.
type block struct {
	list *[]*step
	step *step
	tag  string
	// templates counts unfinished {{range …}} and similar tags of other tools,
	// whose {{end}} is not ours.
	templates int
}

type parser struct {
	plain   bool // no escapes with a backslash
	login   bool // the passwords of the session are possible
	m       *Macro
	snippet func(string) (string, bool)
	depth   int
	open    []*block
	set     map[string]bool // names that something captures
	waited  bool
	used    []string
}

// Parse compiles a macro. snippet resolves {{snippet:Name}} and may be nil.
//
// Nothing in it stands for a saved password or for the clipboard. Whoever starts
// it sees neither, and a press would type them where everybody can read them.
func Parse(text string, snippet func(name string) (string, bool)) (*Macro, error) {
	return parse(text, snippet, false)
}

// ParseLogin compiles a sign-in step of a session, which is there to send its
// passwords.
func ParseLogin(text string, snippet func(name string) (string, bool)) (*Macro, error) {
	return parse(text, snippet, true)
}

func parse(text string, snippet func(name string) (string, bool), login bool) (*Macro, error) {
	m := &Macro{}
	p := &parser{m: m, snippet: snippet, set: map[string]bool{}, login: login}
	if err := p.parse(text, &m.steps); err != nil {
		return m, err
	}
	for _, name := range p.used {
		if !p.set[name] {
			return m, fmt.Errorf("nothing captures {{$%s}}", name)
		}
	}
	_, err := m.readable(m.steps, lineEmpty)
	return m, err
}

// Refused is the error for a macro that could show a password.
type Refused string

func (r Refused) Error() string { return string(r) }

// refused explains why a value is not there.
func (p *parser) refused(tag string) error {
	switch {
	case tag == "clipboard" || tag == `\v`:
		if tag == "clipboard" {
			tag = "{{clipboard}}"
		}
		return Refused(tag + " is not possible. It would send what you copied last without showing it, and that can be a password. Use {{?Value}} and paste it there")
	case p.plain:
		return Refused("{{" + tag + "}} is not possible. A password of a session does not go into a web request. Use the secret of the request")
	}
	return Refused("{{" + tag + "}} is not possible. A saved password is only for the sign-in steps of a session. Take it out, and type the password when the device asks for it")
}

func (p *parser) top() *block { return p.open[len(p.open)-1] }

func (p *parser) add(s step) {
	list := p.top().list
	if n := len(*list); s.kind == kText && n > 0 && (*list)[n-1].kind == kText {
		(*list)[n-1].text += s.text
		return
	}
	*list = append(*list, &s)
}

// parse appends the steps of text to list. Blocks have to end inside text.
func (p *parser) parse(text string, list *[]*step) error {
	base := len(p.open)
	p.open = append(p.open, &block{list: list})
	if err := p.scan(text, base); err != nil {
		return err
	}
	if b := p.top(); len(p.open) > base+1 {
		return fmt.Errorf("{{%s}} has no {{end}}", b.tag)
	}
	p.open = p.open[:base]
	return nil
}

func (p *parser) scan(text string, base int) error {
	for i := 0; i < len(text); {
		switch {
		case text[i] == '\\' && i+1 < len(text) && !p.plain:
			i++
			c := text[i]
			i++
			if j := strings.IndexByte(`rntbe\`, c); j >= 0 {
				p.add(step{text: "\r\n\t\b\x1b\\"[j : j+1]})
				continue
			}
			switch {
			case c == 'p':
				p.add(step{kind: kSleep, d: time.Second})
			case c == 'v':
				return p.refused(`\v`)
			case c == 'x' && i+2 <= len(text):
				n, err := strconv.ParseUint(text[i:i+2], 16, 8)
				if err != nil {
					p.add(step{text: `\x`})
					continue
				}
				p.add(step{text: string([]byte{byte(n)})})
				i += 2
			case c >= '0' && c <= '3' && i+2 <= len(text):
				n, err := strconv.ParseUint(text[i-1:i+2], 8, 8)
				if err != nil {
					p.add(step{text: `\` + string(c)})
					continue
				}
				p.add(step{text: string([]byte{byte(n)})})
				i += 2
			default:
				p.add(step{text: `\` + string(c)}) // unknown escapes such as \. stay as typed
			}
		case strings.HasPrefix(text[i:], "{{"):
			end := strings.Index(text[i:], "}}")
			if end < 0 {
				p.add(step{text: text[i:]})
				return nil
			}
			// Let a pattern end in a brace: {{wait:a{2}}}
			for i+end+2 < len(text) && text[i+end+2] == '}' && (!p.plain || strings.HasPrefix(text[i:], "{{for ")) {
				end++
			}
			if err := p.tag(text[i+2:i+end], base); err != nil {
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
			p.add(step{text: text[i:j]})
			i = j
		}
	}
	return nil
}

func (p *parser) question(q string) error {
	q, secret := strings.CutPrefix(q, "!")
	question := Question{Secret: secret}
	// The pattern may contain "|", so it is taken out before splitting.
	bar := strings.IndexByte(q, '|')
	if start := strings.Index(q, " /"); start >= 0 && (bar < 0 || start < bar) {
		for i := start + 2; i < len(q); i++ {
			if q[i] == '\\' {
				i++
			} else if q[i] == '/' && (i+1 == len(q) || q[i+1] == '|') {
				question.Pattern = strings.ReplaceAll(q[start+2:i], `\/`, "/")
				q = q[:start] + q[i+1:]
				break
			}
		}
	}
	parts := strings.Split(q, "|")
	if question.Label = strings.TrimSpace(parts[0]); question.Label == "" {
		question.Label = "Value"
	}
	if len(parts) > 1 {
		question.Default = parts[1]
	}
	if len(parts) > 2 {
		question.Choices = parts[1:]
	} else if asksSecret.MatchString(question.Label) {
		secret, question.Secret = true, true // also when somebody forgets the "!"
	}
	if question.Pattern != "" {
		re, err := rx.Compile(`\A(?:`+question.Pattern+`)\z`, false)
		if err != nil {
			return fmt.Errorf("{{?%s}}: %w", question.Label, err)
		}
		question.re = re
	}
	if i := slices.IndexFunc(p.m.Questions, func(x Question) bool { return x.Label == question.Label }); i < 0 {
		p.m.Questions = append(p.m.Questions, question)
	} else if q := &p.m.Questions[i]; secret && !q.Secret {
		q.Secret, q.Choices = true, nil // it is asked once, and must not be shown then
	}
	p.add(step{kind: kAsk, text: question.Label})
	return nil
}

// captures notes the names that a pattern sets.
func (p *parser) captures(re *rx.Regexp) {
	for i, name := range re.Names() {
		p.set[strconv.Itoa(i)] = true
		if name != "" {
			p.set[name] = true
		}
	}
}

func (p *parser) push(s step, tag string) {
	s2 := &s
	list := p.top().list
	*list = append(*list, s2)
	p.open = append(p.open, &block{list: &s2.body, step: s2, tag: tag})
}

func (p *parser) tag(tag string, base int) error {
	if q, ok := strings.CutPrefix(tag, "?"); ok {
		return p.question(q)
	}
	if m := reCaptured.FindStringSubmatch(tag); m != nil && p.top().templates == 0 {
		p.used = append(p.used, m[1])
		p.add(step{kind: kCaptured, text: m[1]})
		return nil
	}
	head, arg, colon := strings.Cut(tag, ":")
	name := strings.ToLower(strings.TrimSpace(head))
	compile := func() (*rx.Regexp, error) {
		re, err := rx.Compile(arg, false)
		if err != nil {
			return nil, fmt.Errorf("{{%s}}: %w", tag, err)
		}
		p.captures(re)
		return re, nil
	}
	if colon {
		if m := reWait.FindStringSubmatch(name); m != nil {
			re, err := compile()
			if err != nil {
				return err
			}
			s := step{kind: kWait, re: re, text: arg, d: WaitTimeout, soft: m[2] == "continue"}
			if m[1] != "" {
				n, err := strconv.Atoi(m[1])
				if err != nil || n < 1 || n > 24*3600 {
					return fmt.Errorf("{{%s}}: expected 1 to 86400 seconds", tag)
				}
				s.d = time.Duration(n) * time.Second
			}
			p.waited = true
			p.add(s)
			return nil
		}
		// Names and labels keep their case.
		if m := reIf.FindStringSubmatch(strings.TrimSpace(head)); m != nil {
			s := step{kind: kIf, text: arg}
			switch {
			case m[1] != "":
				p.used = append(p.used, m[1])
				s.of = []*step{{kind: kCaptured, text: m[1]}}
			case m[2] != "":
				label := strings.TrimSpace(m[2])
				if !slices.ContainsFunc(p.m.Questions, func(q Question) bool { return q.Label == label }) {
					p.m.Questions = append(p.m.Questions, Question{Label: label})
				}
				s.of = []*step{{kind: kAsk, text: label}}
			case !p.waited:
				return fmt.Errorf("{{%s}} needs a {{wait:…}} before it", tag)
			}
			re, err := compile()
			if err != nil {
				return err
			}
			s.re = re
			p.push(s, tag)
			return nil
		}
		if m := reFor.FindStringSubmatch(strings.TrimSpace(head)); m != nil {
			s := step{kind: kFor, text: m[1]}
			if err := p.parse(arg, &s.of); err != nil {
				return err
			}
			for _, x := range s.of {
				if x.kind > kCaptured {
					return fmt.Errorf("{{%s}}: the list can only contain text, questions and values", tag)
				}
				if p.m.secret(x) {
					return fmt.Errorf("{{%s}}: a password cannot be a list", tag)
				}
			}
			p.set[m[1]] = true
			p.push(s, tag)
			return nil
		}
	}
	b := p.top()
	switch {
	case b.templates == 0 && len(p.open) > base+1 && name == "end" && !colon:
		p.open = p.open[:len(p.open)-1]
	case b.templates == 0 && len(p.open) > base+1 && name == "else" && !colon && b.step.kind == kIf && b.list == &b.step.body:
		b.list = &b.step.other
	case name == "sleep" && colon:
		ms, err := strconv.Atoi(strings.TrimSpace(arg))
		if err != nil || ms < 0 {
			return fmt.Errorf("{{%s}}: expected milliseconds", tag)
		}
		p.add(step{kind: kSleep, d: time.Duration(ms) * time.Millisecond})
	case name == "break" && !colon:
		p.add(step{kind: kBreak})
	case name == "snippet" && colon:
		body, ok := "", false
		if p.snippet != nil {
			body, ok = p.snippet(strings.TrimSpace(arg))
		}
		if !ok {
			return fmt.Errorf("there is no snippet named %q", strings.TrimSpace(arg))
		}
		if p.depth++; p.depth > 8 {
			return errors.New("snippets include each other")
		}
		err := p.parse(body, b.list)
		p.depth--
		return err
	case !colon && (name == "clipboard" || (name == "password" || name == "enable") && (!p.login || p.depth > 0)):
		return p.refused(name)
	case slices.Contains(variables, name) && !colon:
		p.add(step{kind: kVar, text: name})
	default:
		// Templates of other tools, e.g. docker --format, are sent as typed.
		if reTemplate.MatchString(tag) {
			b.templates++
		} else if b.templates > 0 && strings.Trim(name, "- ") == "end" {
			b.templates--
		}
		p.add(step{text: "{{" + tag + "}}"})
	}
	return nil
}

type runner struct {
	m       *Macro
	env     Env
	answers map[string]string
	vars    map[string]string
	buf     []piece
	screen  string // output seen by the last wait
	escape  func(string) string
	rounds  int
}

// Run executes the macro.
func (m *Macro) Run(ctx context.Context, env Env) error {
	r := &runner{m: m, env: env, answers: map[string]string{}, vars: map[string]string{}}
	if len(m.Questions) > 0 {
		answers, err := env.Ask(ctx, m.Questions)
		if err != nil {
			return err
		}
		for i := range m.Questions {
			q := &m.Questions[i]
			// Enter stands in the macro. An answer must not bring its own.
			r.answers[q.Label] = visible(answers[q.Label])
			if err := q.Check(r.answers[q.Label]); err != nil {
				return err
			}
		}
	}
	if err := r.run(ctx, m.steps); err != nil {
		return err
	}
	return r.flush(ctx)
}

// visible is text without the control characters in it.
func visible(s string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return -1
		}
		return c
	}, s)
}

// flush sends the collected text, so that a macro without pauses reaches the
// connection in one piece. Lines with a password go out by themselves.
func (r *runner) flush(ctx context.Context) error {
	list := chunks(r.buf)
	r.buf = nil
	for _, c := range list {
		err := ctx.Err()
		if err == nil && c.secret != nil {
			err = r.env.Secret(ctx, c.secret)
		} else if err == nil {
			err = r.env.Send(ctx, c.text, c.own)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) value(ctx context.Context, s *step) (string, error) {
	switch s.kind {
	case kAsk:
		return r.answers[s.text], nil
	case kCaptured:
		return r.vars[s.text], nil
	case kVar:
		switch s.text {
		case "date":
			return time.Now().Format("2006-01-02"), nil
		case "time":
			return time.Now().Format("15:04:05"), nil
		}
		return r.env.Var(ctx, s.text)
	}
	return s.text, nil
}

func (r *runner) values(ctx context.Context, list []*step) (string, error) {
	var b strings.Builder
	for _, s := range list {
		v, err := r.value(ctx, s)
		if err != nil {
			return "", err
		}
		b.WriteString(v)
	}
	return b.String(), nil
}

// capture stores the groups of a match; nil clears them.
func (r *runner) capture(re *rx.Regexp, groups []string) {
	for i, name := range re.Names() {
		v := ""
		if i < len(groups) {
			v = visible(groups[i]) // what a device prints must not be able to press Enter
		}
		r.vars[strconv.Itoa(i)] = v
		if name != "" {
			r.vars[name] = v
		}
	}
}

func (r *runner) run(ctx context.Context, steps []*step) error {
	for _, s := range steps {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch s.kind {
		case kText, kVar, kAsk, kCaptured:
			if r.escape == nil && r.m.secret(s) {
				p := Part{Name: s.text}
				if s.kind == kAsk {
					p.Text, p.Ask = r.answers[s.text], true
				}
				r.buf = append(r.buf, piece{Part: p})
				continue
			}
			v, err := r.value(ctx, s)
			if err != nil {
				return err
			}
			if r.escape != nil && s.kind != kText {
				v = r.escape(v)
			}
			r.buf = append(r.buf, piece{Part{Text: v}, s.kind == kText})
		case kWait:
			if err := r.flush(ctx); err != nil {
				return err
			}
			groups, err := r.env.Wait(ctx, s.re, s.d)
			if err != nil && (!s.soft || !errors.Is(err, ErrTimeout)) {
				return fmt.Errorf("waiting for %q: %w", s.text, err)
			}
			r.screen = r.env.Output()
			r.capture(s.re, groups)
		case kBreak:
			if err := r.flush(ctx); err != nil {
				return err
			}
			if err := r.env.Break(ctx); err != nil {
				return err
			}
		case kSleep:
			if err := r.flush(ctx); err != nil {
				return err
			}
			select {
			case <-time.After(s.d):
			case <-ctx.Done():
				return ctx.Err()
			}
		case kIf:
			subject := r.screen
			if s.of != nil {
				var err error
				if subject, err = r.values(ctx, s.of); err != nil {
					return err
				}
			}
			branch := s.other
			if groups, _ := s.re.Find(subject); groups != nil {
				r.capture(s.re, groups)
				branch = s.body
			}
			if err := r.run(ctx, branch); err != nil {
				return err
			}
		case kFor:
			list, err := r.values(ctx, s.of)
			if err != nil {
				return err
			}
			items, err := Expand(list)
			if err != nil {
				return err
			}
			for _, v := range items {
				if r.rounds++; r.rounds > maxRounds {
					return fmt.Errorf("stopped after %d repetitions", maxRounds)
				}
				r.vars[s.text] = v
				if err := r.run(ctx, s.body); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Expand splits a list at commas and blanks and fills in ranges: "1-3,7" is
// 1 2 3 7 and "Gi1/0/08-10" is Gi1/0/08 Gi1/0/09 Gi1/0/10.
func Expand(list string) ([]string, error) {
	var out []string
	for _, item := range strings.FieldsFunc(list, func(c rune) bool { return c == ',' || unicode.IsSpace(c) }) {
		m := reRange.FindStringSubmatch(item)
		if len(out) >= maxRounds {
			return nil, fmt.Errorf("more than %d entries", maxRounds)
		}
		if m == nil {
			out = append(out, item)
			continue
		}
		if len(m[2]) > 18 || len(m[3]) > 18 {
			return nil, fmt.Errorf("range endpoints cannot exceed 18 digits")
		}
		from, err1 := strconv.Atoi(m[2])
		to, err2 := strconv.Atoi(m[3])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("range endpoint is too large")
		}
		if to < from {
			out = append(out, item)
			continue
		}
		if to-from >= maxRounds-len(out) {
			return nil, fmt.Errorf("%q is more than %d entries", item, maxRounds)
		}
		width := 0
		if m[2][0] == '0' {
			width = len(m[2])
		}
		for offset := 0; offset <= to-from; offset++ {
			n := from + offset
			out = append(out, fmt.Sprintf("%s%0*d", m[1], width, n))
		}
	}
	return out, nil
}

// Item is one line of a preview.
type Item struct {
	Kind  string `json:"kind"` // send, secret, wait, sleep, break, if, else, for, end
	Text  string `json:"text,omitempty"`
	Ms    int64  `json:"ms,omitempty"`
	Soft  bool   `json:"soft,omitempty"`
	Depth int    `json:"depth"`
}

// Preview describes what the macro does with the given answers. Loops are
// unrolled when their list is known in advance. Values that only exist while
// the macro runs appear as ‹name›.
func (m *Macro) Preview(answers map[string]string) []Item {
	p := &preview{m: m, answers: map[string]string{}, vars: map[string]string{}}
	for _, q := range m.Questions {
		v, ok := answers[q.Label]
		if !ok {
			v = q.Default
		}
		if q.Secret {
			v = "‹" + q.Label + "›"
		}
		p.answers[q.Label] = v
	}
	p.walk(m.steps, 0)
	p.flush(0)
	return p.out
}

const maxPreview = 400

type preview struct {
	m             *Macro
	answers, vars map[string]string
	buf           []piece
	out           []Item
	rounds        int
}

func (p *preview) add(i Item) {
	if len(p.out) < maxPreview {
		p.out = append(p.out, i)
	}
}

func (p *preview) flush(depth int) {
	for _, c := range chunks(p.buf) {
		if c.secret == nil {
			p.add(Item{Kind: "send", Text: c.text, Depth: depth})
		} else {
			p.add(Item{Kind: "secret", Text: c.secret.String(), Depth: depth})
		}
	}
	p.buf = nil
}

func (p *preview) text(list []*step) (s string, known bool) {
	known = true
	for _, x := range list {
		switch x.kind {
		case kText:
			s += x.text
		case kAsk:
			s += p.answers[x.text]
		case kCaptured:
			if v, ok := p.vars[x.text]; ok {
				s += v
				continue
			}
			fallthrough
		default:
			s, known = s+"‹"+x.text+"›", false
		}
	}
	return s, known
}

func (p *preview) walk(steps []*step, depth int) {
	for _, s := range steps {
		switch s.kind {
		case kWait:
			p.flush(depth)
			p.add(Item{Kind: "wait", Text: s.text, Ms: s.d.Milliseconds(), Soft: s.soft, Depth: depth})
		case kSleep:
			p.flush(depth)
			p.add(Item{Kind: "sleep", Ms: s.d.Milliseconds(), Depth: depth})
		case kBreak:
			p.flush(depth)
			p.add(Item{Kind: "break", Depth: depth})
		case kIf:
			p.flush(depth)
			subject, known := "", false
			if s.of != nil {
				subject, known = p.text(s.of)
			}
			if known { // an answer decides, so only one branch can run
				if s.re.Match(subject) {
					p.walk(s.body, depth)
				} else {
					p.walk(s.other, depth)
				}
				continue
			}
			p.add(Item{Kind: "if", Text: strings.TrimSpace(subject + " " + s.text), Depth: depth})
			p.walk(s.body, depth+1)
			p.flush(depth + 1)
			if len(s.other) > 0 {
				p.add(Item{Kind: "else", Depth: depth})
				p.walk(s.other, depth+1)
				p.flush(depth + 1)
			}
			p.add(Item{Kind: "end", Depth: depth})
		case kFor:
			list, known := p.text(s.of)
			if items, err := Expand(list); known && err == nil {
				for _, v := range items {
					// Without Enter or a wait nothing gets to out for long.
					if p.rounds++; p.rounds > maxRounds || len(p.out) >= maxPreview {
						return
					}
					p.vars[s.text] = v
					p.walk(s.body, depth)
				}
				delete(p.vars, s.text)
				continue
			}
			p.flush(depth)
			p.add(Item{Kind: "for", Text: s.text + ": " + list, Depth: depth})
			p.walk(s.body, depth+1)
			p.flush(depth + 1)
			p.add(Item{Kind: "end", Depth: depth})
		default:
			if p.m.secret(s) {
				p.buf = append(p.buf, piece{Part: Part{Name: s.text}})
				continue
			}
			v, _ := p.text([]*step{s})
			p.buf = append(p.buf, piece{Part: Part{Text: v}})
		}
	}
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
