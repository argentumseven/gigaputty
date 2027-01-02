package pointed

import (
	"path"
	"slices"
	"strings"
)

// program is one of the programs that a command line starts.
type program struct {
	name string
	args []argument
	pipe bool // another one reads what it prints
}

// argument is a word as the program gets it. loose has the characters in it
// that the shell puts something else in place of.
type argument struct{ text, loose string }

func (p program) has(args ...string) bool {
	return slices.ContainsFunc(p.args, func(a argument) bool { return slices.Contains(args, a.text) })
}

// flag tells whether one of the letters is given as an option.
func (p program) flag(letters string) bool {
	return slices.ContainsFunc(p.args, func(a argument) bool {
		return len(a.text) > 1 && a.text[0] == '-' && a.text[1] != '-' && strings.ContainsAny(a.text, letters)
	})
}

// named are the arguments that are neither options nor the value of one. Those
// of the options in values stand behind them.
func (p program) named(values string) (out []argument) {
	for i := 0; i < len(p.args); i++ {
		a := p.args[i]
		switch o := a.text; {
		case o == "--":
			return append(out, p.args[i+1:]...)
		case !strings.HasPrefix(o, "-") || o == "-":
			out = append(out, a)
		case takesOne(o, values):
			i++
		}
	}
	return out
}

func takesOne(option, values string) bool {
	return values != "" && len(option) > 1 && option[1] != '-' && strings.IndexAny(option[1:], values) == len(option)-2
}

// wrappers start another program, and these of their options have a value.
var wrappers = map[string]string{"sudo": "ugpCDRThUrt", "doas": "uC", "time": "fo", "nice": "n", "ionice": "cn", "command": "", "watch": "nq", "env": "uSC", "nohup": "", "stdbuf": "", "unbuffer": ""}

// programs reads a command line: the programs of each of its commands. Those of
// one command are connected with pipes.
func programs(command string) (commands [][]program) {
	var words []argument
	var one []program
	end := func(pipe bool) { // of a program
		words = bare(words)
		if len(words) > 0 {
			one = append(one, program{strings.ToLower(path.Base(words[0].text)), words[1:], pipe})
		}
		words = nil
		if !pipe && len(one) > 0 {
			commands, one = append(commands, one), nil
		}
	}
	for command != "" {
		c := command[0]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '(' || c == ')':
			command = command[1:]
		case c == '#':
			command = ""
		case c == '>' || c == '<' || strings.HasPrefix(command, "&>"): // and where to
			_, _, command = shellWord(strings.TrimLeft(command, "<>&| "))
		case c == '|' && !strings.HasPrefix(command, "||"):
			end(true)
			command = strings.TrimPrefix(command[1:], "&")
		case c == '|' || c == ';' || c == '&':
			end(false)
			command = strings.TrimLeft(command, string(c))
		default:
			w, _, rest := shellWord(command)
			if len(rest) == len(command) { // never stand still
				rest = command[1:]
			}
			command = rest
			if strings.Trim(w.text, "0123456789") == "" && (strings.HasPrefix(rest, ">") || strings.HasPrefix(rest, "<")) {
				continue // the 2 of 2>/dev/null
			}
			words = append(words, w)
		}
	}
	end(false)
	return commands
}

// bare leaves out what stands in front of a program.
func bare(words []argument) []argument {
	for len(words) > 0 {
		values, ok := wrappers[path.Base(words[0].text)]
		if !ok && !setting.MatchString(words[0].text) {
			break
		}
		words = words[1:]
		for ok && len(words) > 0 && strings.HasPrefix(words[0].text, "-") {
			o := words[0].text
			words = words[1:]
			if len(words) > 0 && takesOne(o, values) {
				words = words[1:]
			}
		}
	}
	return words
}

// shellWord takes the first word off a text, without its quotes. quoted tells
// that it had some.
func shellWord(s string) (w argument, quoted bool, rest string) {
	var b, loose strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'' || c == '$' && strings.HasPrefix(s[i+1:], "'"):
			ansi := c == '$'
			if ansi {
				i++
			}
			for i++; i < len(s) && s[i] != '\''; i++ {
				if ansi && s[i] == '\\' && i+1 < len(s) {
					i++
					if at := strings.IndexByte(`ntrabefv`, s[i]); at >= 0 {
						b.WriteByte("\n\t\r\a\b\x1b\f\v"[at])
						continue
					} else if s[i] >= '0' && s[i] <= '7' {
						n, k := 0, i
						for ; k < len(s) && k < i+3 && s[k] >= '0' && s[k] <= '7'; k++ {
							n = n*8 + int(s[k]-'0')
						}
						i = k - 1
						b.WriteByte(byte(n))
						continue
					}
				}
				b.WriteByte(s[i])
			}
			quoted = true
		case c == '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0 {
					i++
				} else if s[i] == '$' || s[i] == '`' {
					loose.WriteByte(s[i])
				}
				b.WriteByte(s[i])
			}
			quoted = true
		case c == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		case strings.IndexByte(" \t\n|&;<>()", c) >= 0:
			return argument{b.String(), loose.String()}, quoted, s[i:]
		default:
			if strings.IndexByte("*?[{$`", c) >= 0 || c == '~' && b.Len() == 0 {
				loose.WriteByte(c)
			}
			b.WriteByte(c)
		}
	}
	return argument{b.String(), loose.String()}, quoted, ""
}

func unquote(s string) string {
	if len(s) > 1 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
