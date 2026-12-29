package macro

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// A password is not text like any other: it may only go where the device hides
// what is typed. So a line with one in it is kept apart from the rest and given
// to Env.Secret, which finds out whether the device asks for it.

// Part is a piece of a line that has a secret in it.
type Part struct {
	Text string // empty for a password of the session, which is only read when it is needed
	Name string // password, enable, or the label of a hidden question. Empty for other text
	Ask  bool   // the user has just typed it
}

// Line is a line with a secret in it, with its Enter if it has one.
type Line []Part

// Alone tells whether nothing readable is typed before the secret, as in the
// answer to a question. Otherwise it is part of a command, which everybody can read.
func (l Line) Alone() bool { return len(l) > 0 && l[0].Name != "" }

// String is the line without the secrets.
func (l Line) String() string {
	var b strings.Builder
	for _, p := range l {
		if p.Name != "" {
			b.WriteString("‹" + p.Name + "›")
		} else {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// piece is text that has not been sent yet.
type piece struct {
	Part
	own bool // it stands in the macro itself
}

// chunk is what goes out in one go: text, or one line with a secret in it.
type chunk struct {
	text   string
	own    bool
	secret Line
}

// chunks puts text together and keeps each line with a secret apart.
func chunks(list []piece) (out []chunk) {
	var line []piece
	var text strings.Builder // of the last chunk, unless that has a secret
	shut := func() {
		if n := len(out); n > 0 && out[n-1].secret == nil {
			out[n-1].text = text.String()
		}
		text.Reset()
	}
	end := func() {
		if len(line) == 0 {
			return
		}
		if slices.ContainsFunc(line, func(p piece) bool { return p.Name != "" }) {
			shut()
			c := chunk{}
			for _, p := range line {
				if n := len(c.secret); p.Name == "" && n > 0 && c.secret[n-1].Name == "" {
					c.secret[n-1].Text += p.Text
					continue
				}
				c.secret = append(c.secret, p.Part)
			}
			out = append(out, c)
		} else {
			if n := len(out); n == 0 || out[n-1].secret != nil {
				out = append(out, chunk{})
			}
			c := &out[len(out)-1]
			for _, p := range line {
				text.WriteString(p.Text)
				c.own = c.own || p.own && strings.ContainsFunc(p.Text, unicode.IsGraphic)
			}
		}
		line = nil
	}
	for _, p := range list {
		if p.Name != "" {
			line = append(line, p)
			continue
		}
		for _, s := range strings.SplitAfter(p.Text, "\r") {
			for _, s := range strings.SplitAfter(s, "\n") {
				if s == "" {
					continue
				}
				line = append(line, piece{Part{Text: s}, p.own})
				if strings.HasSuffix(s, "\r") || strings.HasSuffix(s, "\n") {
					end()
				}
			}
		}
	}
	end()
	shut()
	return out
}

// hidden is the question of a step that is answered without showing the answer.
func (m *Macro) hidden(s *step) bool {
	return s.kind == kAsk && slices.ContainsFunc(m.Questions, func(q Question) bool { return q.Label == s.text && q.Secret })
}

// secret tells whether a step stands for a password.
func (m *Macro) secret(s *step) bool {
	return s.kind == kVar && (s.text == "password" || s.text == "enable") || m.hidden(s)
}

// What a line has at its start.
const (
	lineEmpty = iota
	lineText
	lineSecret
)

// readable finds a password behind other text in a line. The device repeats such
// a line as a command, so it must not be sent, nor anything before it.
func (m *Macro) readable(steps []*step, at int) (int, error) {
	for _, s := range steps {
		switch s.kind {
		case kText:
			i := strings.LastIndexAny(s.text, "\r\n")
			if i >= 0 {
				at = lineEmpty
			}
			if at == lineEmpty && s.text[i+1:] != "" {
				at = lineText
			}
		case kVar, kAsk, kCaptured:
			if !m.secret(s) {
				if at == lineEmpty {
					at = lineText
				}
				continue
			}
			if at == lineText {
				tag := "{{?!" + s.text + "}}"
				if s.kind == kVar {
					tag = "{{" + s.text + "}}"
				}
				return at, Refused(tag + " stands in a command, and the device would show it on the screen. It can only be the answer when the device asks for a password")
			}
			at = lineSecret
		case kWait, kSleep, kBreak:
			at = lineEmpty
		case kIf:
			yes, err := m.readable(s.body, at)
			if err != nil {
				return at, err
			}
			no, err := m.readable(s.other, at)
			if err != nil {
				return at, err
			}
			if at = max(yes, no); yes == lineText || no == lineText {
				at = lineText
			}
		case kFor:
			for range 2 { // the second round starts where the first one ends
				next, err := m.readable(s.body, at)
				if err != nil {
					return at, err
				}
				at = next
			}
		}
	}
	return at, nil
}

// ---- passwords that somebody has written into a macro

const (
	unknown = "\x00" // stands for a value in the text of a line
	// word is what follows a keyword, after the number or the name of its form.
	word = `(?:\s+(?:\d{1,2}|clear|clear-text|cleartext|plain|plaintext|simple|cipher|irreversible-cipher|encrypted|ascii|ascii-text|hex|hexadecimal|local|unencrypted|sha256|sha512))?\s+"?([^\s\x00"|;]+)`
)

var (
	// waitsSecret is a pattern whose end is a question for a password.
	waitsSecret = regexp.MustCompile(`(?i)(?:assword|asswd|pass\(\w+(?:\|\w+)*\)|passphrase|passcode|secret|kennwort|contraseña|\bpin)\W*$`)
	blankTag    = regexp.MustCompile(`\\[sSbB]`)
	// reads is a command that only shows something, or takes something away.
	reads = regexp.MustCompile(`(?i)^\W*(?:do\s+)?(?:sh|sho|show|display|get|diag\w*|debug|undebug|clear|more|less|cat|z?e?grep|rg|awk|findstr|select-string|no|undo|unset|delete|help|man|which|dir|ls|echo|rem|print|/\w+.*\bprint)\b|^\s*[!#]`)

	written = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(?:^|\s)(?:password|passwd|secret|passphrase|community|key-string|authentication-key|auth-key|pre-shared-key|shared-secret|shared-key|encrypted-password|psk)` + word),
		regexp.MustCompile(`(?i)\b(?:tacacs|radius)\S*\s(?:.*\s)?key` + word),
		regexp.MustCompile(`(?i)\bisakmp\s+key` + word),
		regexp.MustCompile(`(?i)^\s*key\s+\d\s+([^\s\x00]+)`),
		regexp.MustCompile(`(?i)\bmessage-digest-key\s+\d+\s+md5` + word),
		regexp.MustCompile(`(?i)\bauthentication-key\s+\d+\s+md5` + word),
		regexp.MustCompile(`(?i)\bauth\s+(?:md5|sha\S*)\s+([^\s\x00]+)`),
		regexp.MustCompile(`(?i)\bpriv\s+(?:des|3des|aes)(?:\s+(?:128|192|256))?\s+([^\s\x00]+)`),
		regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.\-]*://[^\s/:@]*:([^\s/@\x00]+)@`),
		regexp.MustCompile(`(?i)(?:^|\s)(?:--?)?\w*(?:password|passwd|secret|passphrase|token)=["']?([^\s\x00"']+)`),
		regexp.MustCompile(`(?i)\bsshpass\s+-p\s*([^\s\x00]+)`),
	}
	// notSecret follows the same words and is none.
	notSecret = regexp.MustCompile(`(?i)^(?:\d{1,2}|encryption|encrypt|encrypted|polic\w+|min\S*|max\S*|length|history|expir\w*|aging|age|recovery|reset|change|changed|prompt|requir\w*|option\w*|rotation|strength\S*|complexity|strict\S*|check\S*|manager|service|store|status|generate|zeroize|list|and|or|is|was|the|for|in|of|on|to|none|enable\w*|disable\w*|type|sent|default|config\S*|group|level|address|chain|server|plain\S*|ro|rw|\$\S*|%\S*|[<>|].*)$`)
)

// Written finds a password that stands in the macro as text, and returns the
// line of it without the password. That is empty when there is none.
func (m *Macro) Written() string {
	for _, q := range m.Questions {
		if q.Secret && q.Default != "" {
			return "the answer that is filled in for " + q.Label
		}
	}
	w := finder{m: m}
	w.walk(m.steps)
	w.end()
	return w.found
}

// WrittenIn is like Written for text that is no macro.
func WrittenIn(text string) string {
	for _, l := range strings.FieldsFunc(text, func(r rune) bool { return r == '\r' || r == '\n' }) {
		if s := inLine(l); s != "" {
			return s
		}
	}
	return ""
}

type finder struct {
	m     *Macro
	line  strings.Builder
	asked bool // the device asks for a password at the start of this line
	found string
}

func (w *finder) end() {
	l := w.line.String()
	w.line.Reset()
	if w.found == "" {
		if w.asked && strings.ContainsFunc(l, func(r rune) bool { return unicode.IsGraphic(r) && r != ' ' }) {
			w.found = "the answer to a question for a password"
		} else {
			w.found = inLine(l)
		}
	}
	w.asked = false
}

func (w *finder) walk(steps []*step) {
	for _, s := range steps {
		switch s.kind {
		case kText:
			for i, l := range strings.Split(strings.ReplaceAll(s.text, "\r", "\n"), "\n") {
				if i > 0 {
					w.end()
				}
				w.line.WriteString(l)
			}
		case kVar, kAsk, kCaptured:
			w.line.WriteString(unknown)
		case kWait:
			if waitsSecret.MatchString(blankTag.ReplaceAllString(s.text, "")) {
				w.end()
				w.asked = true
			}
		}
		for _, list := range [][]*step{s.body, s.other} {
			w.walk(list)
		}
	}
}

func inLine(l string) string {
	if reads.MatchString(l) {
		return ""
	}
	for _, re := range written {
		for _, at := range re.FindAllStringSubmatchIndex(l, -1) {
			if x := l[at[2]:at[3]]; !notSecret.MatchString(x) {
				return strings.TrimSpace(strings.ReplaceAll(l[:at[2]], unknown, "…")) + " …"
			}
		}
	}
	return ""
}
