package pointed

import (
	"path"
	"slices"
	"strings"
)

// Turn is a step in which someone in a shell became another user of the same
// computer.
type Turn struct {
	By   string `json:"by"` // sudo, doas, su or sudo su, empty = not seen
	User string `json:"user"`
	// Login tells that the shell began like one of its own, as with su - and
	// sudo -i.
	Login bool `json:"login,omitempty"`
}

var shells = []string{"sh", "bash", "zsh", "fish", "dash", "ash", "ksh", "csh", "tcsh"}

// Became reads how a command made its shell one of another user. That it did,
// and whose, only the next prompt tells.
func Became(command, user string) Turn {
	all := statements.Split(strings.TrimRight(command, "; "), -1)
	words := strings.Fields(all[len(all)-1])
	t := Turn{User: user}
	for i := 0; i < len(words); i++ {
		switch w := path.Base(words[i]); {
		case setting.MatchString(words[i]) || w == "exec" || w == "command" || w == "env" || w == "time":
			continue
		case w == "su":
			if t.By == "doas" { // the same as doas itself
				return t
			}
			t.By = strings.TrimSpace(t.By + " su")
			t.Login = slices.ContainsFunc(words[i+1:], func(s string) bool {
				return s == "-" || s == "--login" || len(s) > 1 && s[0] == '-' && s[1] != '-' && strings.Contains(s, "l")
			})
			return t
		case (w == "sudo" || w == "doas") && t.By == "":
			t.By = w
			for i++; i < len(words) && len(words[i]) > 1 && words[i][0] == '-'; i++ {
				o := words[i]
				t.Login = t.Login || w == "sudo" && (o == "--login" || o[1:2] != "-" && strings.Contains(o, "i"))
				if takesValue(o) {
					i++
				}
			}
			i--
		default: // a shell or a script, which sudo has started
			return t
		}
	}
	return t
}

// takesValue tells whether an option of sudo or doas has its value behind it.
func takesValue(o string) bool {
	return len(o) > 1 && o[0] == '-' && o[1] != '-' && strings.IndexAny(o, "ugpCDRThU") == len(o)-1
}

// once is the user that a command was run as, without a shell to stay in: su
// -c, or a shell that sudo has started with a command.
func once(command string) (t Turn, inside string, ok bool) {
	i := strings.Index(command, " -c ")
	if i < 0 {
		return t, "", false
	}
	words := strings.Fields(command[:i])
	if len(words) == 0 {
		return t, "", false
	}
	t = Became(command[:i], "root")
	last := words[len(words)-1]
	switch {
	case t.By == "su" || t.By == "sudo su":
		if !strings.HasPrefix(last, "-") && path.Base(last) != "su" {
			t.User = last
		}
	case t.By != "" && slices.Contains(shells, path.Base(last)):
		t.User = ranAs(words, t.User)
	default:
		return t, "", false
	}
	return t, unquote(strings.TrimSpace(command[i+4:])), true
}

// ranAs is the user that sudo or doas was asked for.
func ranAs(words []string, usual string) string {
	for i, w := range words {
		if !strings.HasPrefix(w, "-") || strings.HasPrefix(w, "--") && !strings.HasPrefix(w, "--user=") {
			continue
		}
		if s, ok := strings.CutPrefix(w, "--user="); ok {
			return s
		}
		if at := strings.IndexByte(w, 'u'); at > 0 {
			if at < len(w)-1 {
				return w[at+1:]
			} else if i+1 < len(words) {
				return words[i+1]
			}
		}
	}
	return usual
}
