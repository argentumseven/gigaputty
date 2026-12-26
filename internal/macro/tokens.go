package macro

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Token is a piece of a macro as an editor shows it: plain text, or a tag that
// becomes a bubble. The pieces put together are the macro, character by
// character.
type Token struct {
	Kind string // text, key, pause, value, captured, ask, wait, if, else, end, for, snippet, break
	Src  string
}

var (
	reKey   = regexp.MustCompile(`^\\(?:[rntbe\\]|x[0-9A-Fa-f]{2}|[0-3][0-7]{2})`)
	reWaitT = regexp.MustCompile(`^wait(?:\s+(\d+))?(?:\s+or\s+(continue|stop))?$`)
	reIfT   = regexp.MustCompile(`(?i)^if(?:\s+\$(\w+)|\s+\?(.+))?$`)
	reForT  = regexp.MustCompile(`(?i)^for\s+([A-Za-z_]\w*)$`)
	reName  = regexp.MustCompile(`^\$\w+$`)

	keyNames   = map[string]string{`\r`: "Enter", `\n`: "New line", `\t`: "Tab", `\b`: "Backspace", `\e`: "Escape", `\\`: `\`}
	valueNames = map[string]string{"username": "Username", "password": "Password", "enable": "Enable password", "host": "Host", "port": "Port", "name": "Session name", "session": "Session name", "date": "Date", "time": "Time", "clipboard": "Clipboard", "selection": "Selection"}
)

func tagKind(tag string) string {
	if strings.HasPrefix(tag, "?") {
		return "ask"
	}
	if reName.MatchString(strings.TrimSpace(tag)) {
		return "captured"
	}
	head, _, colon := strings.Cut(tag, ":")
	head = strings.TrimSpace(head)
	name := strings.ToLower(head)
	if colon {
		switch {
		case reWaitT.MatchString(name):
			return "wait"
		case reIfT.MatchString(head):
			return "if"
		case reForT.MatchString(head):
			return "for"
		case name == "sleep":
			return "pause"
		case name == "snippet":
			return "snippet"
		}
		return "text"
	}
	if name == "else" || name == "end" || name == "break" {
		return name
	}
	if valueNames[name] != "" {
		return "value"
	}
	return "text"
}

// Tokens takes a macro apart.
func Tokens(text string) []Token {
	var out []Token
	add := func(kind, src string) {
		if n := len(out); kind == "text" && n > 0 && out[n-1].Kind == "text" {
			out[n-1].Src += src
		} else {
			out = append(out, Token{kind, src})
		}
	}
	for text != "" {
		n := 0
		switch {
		case text[0] == '\\' && len(text) > 1:
			kind := "text"
			if m := reKey.FindString(text); m != "" {
				kind, n = "key", len(m)
			} else {
				_, size := utf8.DecodeRuneInString(text[1:])
				n = 1 + size
				switch text[1] {
				case 'p':
					kind = "pause"
				case 'v':
					kind = "value"
				}
			}
			add(kind, text[:n])
		case strings.HasPrefix(text, "{{"):
			end := strings.Index(text, "}}")
			if end < 0 {
				n = len(text)
				add("text", text)
				break
			}
			for end+2 < len(text) && text[end+2] == '}' {
				end++
			}
			n = end + 2
			add(tagKind(text[2:end]), text[:n])
		default:
			if n = strings.IndexAny(text[1:], `\{`) + 1; n == 0 {
				n = len(text)
			}
			add("text", text[:n])
		}
		text = text[n:]
	}
	return out
}

func body(src string) string { return src[2 : len(src)-2] }

func cutTag(src string) (head, rest string) {
	head, rest, _ = strings.Cut(body(src), ":")
	return strings.TrimSpace(head), rest
}

// WaitTag is what {{wait:…}} says.
type WaitTag struct {
	Seconds int
	Soft    bool // carry on when nothing matches
	Pattern string
}

func ReadWait(src string) WaitTag {
	head, p := cutTag(src)
	m := reWaitT.FindStringSubmatch(strings.ToLower(head))
	w := WaitTag{Seconds: 30, Pattern: p}
	if m != nil {
		if m[1] != "" {
			w.Seconds, _ = strconv.Atoi(m[1])
		}
		w.Soft = m[2] == "continue"
	}
	return w
}

func (w WaitTag) String() string {
	s := "{{wait"
	if w.Seconds != 30 {
		s += " " + strconv.Itoa(w.Seconds)
	}
	if w.Soft {
		s += " or continue"
	}
	return s + ":" + w.Pattern + "}}"
}

// AskTag is what {{?…}} says.
type AskTag struct {
	Label, Pattern string
	Secret         bool
	Default        string
	Choices        []string
}

func ReadAsk(src string) AskTag {
	q := body(src)[1:]
	var a AskTag
	q, a.Secret = strings.CutPrefix(q, "!")
	bar, start := strings.IndexByte(q, '|'), strings.Index(q, " /")
	if start >= 0 && (bar < 0 || start < bar) {
		for i := start + 2; i < len(q); i++ {
			if q[i] == '\\' {
				i++
			} else if q[i] == '/' && (i+1 == len(q) || q[i+1] == '|') {
				a.Pattern = strings.ReplaceAll(q[start+2:i], `\/`, `/`)
				q = q[:start] + q[i+1:]
				break
			}
		}
	}
	parts := strings.Split(q, "|")
	a.Label = strings.TrimSpace(parts[0])
	if len(parts) == 2 {
		a.Default = parts[1]
	} else if len(parts) > 2 {
		a.Choices = parts[1:]
	}
	return a
}

var reSlash = regexp.MustCompile(`\\?/`)

func (a AskTag) String() string {
	s := "{{?"
	if a.Secret {
		s += "!"
	}
	s += a.Label
	if a.Pattern != "" {
		s += " /" + reSlash.ReplaceAllLiteralString(a.Pattern, `\/`) + "/"
	}
	if len(a.Choices) > 1 {
		return s + "|" + strings.Join(a.Choices, "|") + "}}"
	}
	if len(a.Choices) == 1 {
		a.Default = a.Choices[0]
	}
	if a.Default != "" {
		s += "|" + a.Default
	}
	return s + "}}"
}

// IfTag is what {{if…}} tests: the output, a captured value or an answer.
type IfTag struct{ Of, Name, Pattern string }

func ReadIf(src string) IfTag {
	head, p := cutTag(src)
	m := reIfT.FindStringSubmatch(head)
	switch {
	case m != nil && m[1] != "":
		return IfTag{"captured", m[1], p}
	case m != nil && m[2] != "":
		return IfTag{"answer", strings.TrimSpace(m[2]), p}
	}
	return IfTag{"output", "", p}
}

func (i IfTag) String() string {
	return "{{if" + map[string]string{"captured": " $", "answer": " ?"}[i.Of] + i.Name + ":" + i.Pattern + "}}"
}

// ForTag is what {{for…}} repeats.
type ForTag struct{ Name, List string }

func ReadFor(src string) ForTag {
	head, list := cutTag(src)
	f := ForTag{List: list}
	if m := reForT.FindStringSubmatch(head); m != nil {
		f.Name = m[1]
	}
	return f
}

func (f ForTag) String() string { return "{{for " + f.Name + ":" + f.List + "}}" }

// ReadPause is the length of a pause in milliseconds.
func ReadPause(src string) int {
	if src == `\p` {
		return 1000
	}
	_, s := cutTag(src)
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func Pause(ms int) string {
	if ms == 1000 {
		return `\p`
	}
	return "{{sleep:" + strconv.Itoa(ms) + "}}"
}

// Label is what a bubble says. words turns a pattern into words.
func (t Token) Label(words func(string) string) string {
	seconds := func(ms int) string {
		if ms < 1000 {
			return strconv.Itoa(ms) + " ms"
		}
		return strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64) + " s"
	}
	switch t.Kind {
	case "key":
		if n := keyNames[t.Src]; n != "" {
			return n
		}
		base, s := 8, t.Src[1:]
		if s[0] == 'x' {
			base, s = 16, s[1:]
		}
		code, _ := strconv.ParseInt(s, base, 32)
		switch {
		case code == 27:
			return "Escape"
		case code > 0 && code < 27:
			return "Ctrl+" + string(rune(64+code))
		}
		return "Byte " + t.Src[1:]
	case "pause":
		return "Pause " + seconds(ReadPause(t.Src))
	case "break":
		return "Break"
	case "value":
		if t.Src == `\v` {
			return "Clipboard"
		}
		return valueNames[strings.ToLower(strings.TrimSpace(body(t.Src)))]
	case "captured":
		return strings.TrimSpace(body(t.Src))[1:]
	case "ask":
		return "Ask: " + ReadAsk(t.Src).Label
	case "wait":
		w := ReadWait(t.Src)
		return "Wait " + strconv.Itoa(w.Seconds) + " s for " + words(w.Pattern)
	case "if":
		i := ReadIf(t.Src)
		switch {
		case i.Of == "output":
			return "If output has " + words(i.Pattern)
		case i.Pattern == ".":
			return "If " + i.Name + " was found"
		}
		return "If " + i.Name + " is " + words(i.Pattern)
	case "else":
		return "Else"
	case "end":
		return "End"
	case "for":
		f := ReadFor(t.Src)
		list := f.List
		if strings.HasPrefix(list, "{{?") && strings.HasSuffix(list, "}}") {
			list = ReadAsk(list).Label
		}
		return "For each " + f.Name + " in " + list
	case "snippet":
		_, s := cutTag(t.Src)
		return "Snippet: " + strings.TrimSpace(s)
	}
	return t.Src
}

// Join puts tokens together again.
func Join(list []Token) string {
	var b strings.Builder
	for _, t := range list {
		b.WriteString(t.Src)
	}
	return b.String()
}

// Fillable tells whether a tag has something to fill in.
func (t Token) Fillable() bool {
	return slices.Contains([]string{"ask", "wait", "if", "for", "pause", "captured"}, t.Kind)
}
