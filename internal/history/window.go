package history

import (
	"slices"
	"strings"
	"unicode"

	"github.com/argentumseven/gigaputty/internal/capture"
)

// Typed is one command that was given.
type Typed struct {
	Command string `json:"command"`
	User    string `json:"user,omitempty"`
	Host    string `json:"host,omitempty"`
	// Level is what the user was allowed to: user, enable, config or root.
	Level string `json:"level,omitempty"`
	// Path is where in the configuration it was given, as the commands that lead there.
	Path []string `json:"path,omitempty"`
	// Known is set when all of the path are commands, not only names of levels.
	Known bool   `json:"known,omitempty"`
	Dir   string `json:"dir,omitempty"`
	// At is when it was given, in milliseconds since 1970. When is the time that a device tells.
	At   int64  `json:"at,omitempty"`
	When string `json:"when,omitempty"`
	// Refused is what the device said when it did not take the command.
	Refused string `json:"refused,omitempty"`
	// Cut is set when the device showed only a part of a long command.
	Cut bool `json:"cut,omitempty"`
	// Line is the whole line in the window, and After how many of the same follow.
	Line  string `json:"line,omitempty"`
	After int    `json:"after,omitempty"`
}

// Line is one line of the output.
type Line struct {
	Text string
	At   int64
}

// Spot is a place in the output where something was typed or sent.
type Spot struct {
	Line, Col int
	Enters    int // so often was Enter sent while this line was the last one, or 0 for the beginning of a command
}

type level struct{ mode, command string }

// place is where one is on a device.
type place struct {
	path []level
	last *Typed // the command before
	mode string
}

// Window finds the commands in what a session has shown, the oldest first.
// spots are where commands began, counted from the first line. now is the line
// without an end.
func Window(lines []Line, spots []Spot, now string, cols int) []Typed {
	real, own := believe(lines, spots, now)
	enters := map[int]int{}
	begins := map[int]int{}
	for _, s := range spots {
		if s.Enters > 0 {
			enters[s.Line] += s.Enters
		} else {
			begins[s.Line] = s.Col
		}
	}
	// Most lines have no such name in them, and need no closer look.
	may := func(text string) bool {
		for name := range real {
			if name == "<" && text != "" && (text[0] == '<' || text[0] == '[') || strings.Contains(text, name) {
				return true
			}
		}
		return false
	}
	at := func(i int) (prompt, bool) {
		text := lines[i].Text
		if may(text) {
			if p, ok := read(text); ok && real[key(p)] {
				return p, true
			}
		}
		if col, ok := begins[i]; ok || len(own) > 0 {
			for _, pre := range own {
				if n := len(pre); len(text) >= n && plain(text[:n]) == pre && (!ok || len([]rune(text[:n])) <= col) {
					p := prompt{kind: shell, command: strings.TrimSpace(text[n:]), start: len([]rune(text[:n]))}
					p.sign, p.dir = "", ""
					if strings.HasSuffix(strings.TrimSpace(pre), "#") {
						p.sign = "#"
					}
					return p, true
				}
			}
		}
		return prompt{}, false
	}
	places := map[string]*place{}
	names := views(lines, real)
	var out []Typed
	var spotsAt []int // the line of each entry
	sent := 0         // lines that were sent and are not seen yet. Several can go out at once.
	type found struct {
		line int
		prompt
	}
	var prompts []found
	for i := range lines {
		if p, ok := at(i); ok {
			prompts = append(prompts, found{i, p})
		}
	}
	done := 0 // the lines before are read
	for x, f := range prompts {
		i, p := f.line, f.prompt
		for ; done <= i; done++ {
			if n := enters[done]; n > 0 {
				if sent == 1 {
					sent = 0 // that one was for something else, such as a password
				}
				sent += n
			}
		}
		orig := p.host
		if p.kind == vrp {
			p.host, p.mode = names.split(p.host)
		}
		pl := places[p.host]
		if pl == nil {
			pl = &place{}
			places[p.host] = pl
		}
		before := ""
		if i > 0 {
			before = strings.TrimSpace(lines[i-1].Text)
		}
		e := Typed{Command: p.command, User: p.user, Host: p.host, Dir: p.dir, At: lines[i].At, Line: lines[i].Text}
		pl.enter(p, before, &e)
		pl.last = nil
		entered := sent > 0
		sent = max(sent-1, 0)
		if p.command == "" || p.kind != shell && p.kind != windows && strings.HasSuffix(p.command, "?") || strings.HasSuffix(p.command, "^C") {
			continue
		}
		e.Cut = cols > 0 && len([]rune(lines[i].Text)) == cols || strings.HasPrefix(p.command, "$") && p.kind != shell && p.kind != windows
		// What comes until the next prompt is the answer.
		end, next := len(lines), prompt{}
		if x+1 < len(prompts) {
			end, next = prompts[x+1].line, prompts[x+1].prompt
		} else if n, ok := read(now); ok && real[key(n)] {
			next = n
		}
		if !entered && next.host == orig && strings.HasPrefix(next.command, p.command) {
			continue // a word was completed, and the line written again
		}
		j := i + 1
		if p.kind == shell { // a command over several lines
			for ; j < end && strings.HasPrefix(lines[j].Text, "> "); j++ {
				e.Command += "\n" + lines[j].Text[2:]
			}
		}
		var answer []string
		for _, l := range lines[j:min(end, j+4)] {
			answer = append(answer, l.Text)
		}
		e.Refused = capture.Complaint(strings.Join(answer, "\n"))
		out, spotsAt = append(out, e), append(spotsAt, i)
		last := e
		pl.last = &last
	}
	// The window finds the line again by its text, counted from the end.
	seen := map[string]int{}
	k := len(out) - 1
	for i := len(lines) - 1; i >= 0 && k >= 0; i-- {
		if i == spotsAt[k] {
			out[k].After = seen[lines[i].Text]
			k--
		}
		seen[lines[i].Text]++
	}
	return out
}

func key(p prompt) string {
	if p.kind == vrp {
		return "<"
	}
	if p.kind == windows {
		return "\\" + p.host
	}
	return p.host
}

// believe finds the prompts that are there for sure: something was typed right
// behind them. own are those of a form that is not known.
func believe(lines []Line, spots []Spot, now string) (real map[string]bool, own []string) {
	real = map[string]bool{}
	if p, ok := read(now); ok {
		real[key(p)] = true
	}
	count := map[string]int{}
	for _, s := range spots {
		if s.Enters > 0 || s.Line < 0 || s.Line >= len(lines) {
			continue
		}
		text := lines[s.Line].Text
		if p, ok := read(text); ok && (p.start == s.Col || p.start == s.Col+1 || p.start == s.Col-1) {
			real[key(p)] = true
			continue
		}
		if r := []rune(text); s.Col > 0 && s.Col <= len(r) {
			pre := string(r[:s.Col])
			if t := strings.TrimSpace(pre); t != "" && len(pre) < 200 && !question.MatchString(pre) && !strings.HasSuffix(t, ":") {
				count[plain(pre)]++
			}
		}
	}
	for pre, n := range count {
		if n > 1 || strings.HasPrefix(plain(now), strings.TrimRight(pre, " ")) {
			own = append(own, pre)
		}
	}
	slices.SortFunc(own, func(a, b string) int { return len(b) - len(a) })
	return real, own
}

// plain leaves out what counts or tells the time.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return '0'
		}
		return r
	}, s)
}

// enter follows the user through the configuration, and writes down where the
// command of this prompt was given.
func (pl *place) enter(p prompt, before string, e *Typed) {
	came := "" // the command that led here
	if pl.last != nil && pl.last.Refused == "" && !pl.last.Cut {
		came = pl.last.Command
	}
	word := strings.ToLower(first(came))
	literal := func(path ...string) {
		pl.path = nil
		for _, x := range path {
			if x != "" {
				e.Path = append(e.Path, x)
			}
		}
	}
	switch p.kind {
	case shell:
		if p.sign == "#" || p.user == "root" {
			e.Level = "root"
		}
	case junos:
		if p.sign == "#" {
			e.Level = "config"
			if s, ok := strings.CutPrefix(before, "[edit"); ok && strings.HasSuffix(s, "]") {
				literal(strings.TrimSpace(strings.TrimSuffix(s, "]")))
			}
		}
	case vrp:
		if p.sign == "]" {
			e.Level = "config"
			literal(p.mode)
		}
	case sros:
		path := strings.Split(p.mode, ">")
		if i := strings.Index(before, "["); i >= 0 && strings.HasSuffix(before, "]") && p.user != "" {
			path = strings.Fields(strings.Trim(before[i:], "[]/"))
			if len(path) > 1 {
				path = []string{path[0], strings.Join(path[1:], " ")}
			}
		}
		if len(path) > 0 && (path[0] == "config" || path[0] == "configure") {
			e.Level, path = "config", path[1:]
		}
		literal(path...)
	case routeros:
		literal(p.mode)
	case tmsh:
		if m := strings.TrimPrefix(strings.TrimPrefix(p.mode, "tmos"), "."); m != "" {
			literal(strings.ReplaceAll(m, ".", " "))
		}
	case fortios:
		if p.mode == "" {
			pl.path = nil
			if p.sign == "$" {
				e.Level = "user"
			}
			break
		}
		e.Level = "config"
		top := func(w string) bool {
			return len(pl.path) > 0 && first(pl.path[len(pl.path)-1].command) == w
		}
		switch {
		case p.mode == pl.mode && word != "edit" && word != "config":
		case word == "config":
			pl.path = append(pl.path, level{p.mode, came})
		case word == "edit":
			if top("edit") {
				pl.path = pl.path[:len(pl.path)-1]
			}
			pl.path = append(pl.path, level{p.mode, came})
		case word == "next" && top("edit"):
			pl.path = pl.path[:len(pl.path)-1]
		case word == "end" || word == "abort":
			for len(pl.path) > 0 {
				config := top("config")
				if pl.path = pl.path[:len(pl.path)-1]; config {
					break
				}
			}
		}
		if len(pl.path) == 0 || pl.path[len(pl.path)-1].mode != p.mode {
			pl.path = []level{{p.mode, ""}}
		}
		pl.tell(e)
	case cisco:
		switch {
		case p.mode == "":
			pl.path = nil
			e.Level = map[string]string{">": "user", "#": "enable"}[p.sign]
		case top(p.mode):
			pl.path = nil
			e.Level = "config"
		default:
			e.Level = "config"
			pl.step(p.mode, came, word)
			pl.tell(e)
		}
	}
	pl.mode = p.mode
}

func top(mode string) bool {
	return mode == "config" || mode == "conf" || mode == "configure" || mode == "Config"
}

// step finds the level of a mode: the same one, one that is left to, or a new
// one below. The names of the modes tell what belongs to what, as config-router
// and config-router-af do.
func (pl *place) step(mode, came, word string) {
	leaves := word == "" || word == "exit" || word == "end" || word == "quit" || word == "root" || word == "do"
	for i, l := range slices.Backward(pl.path) {
		if l.mode == mode {
			pl.path = pl.path[:i+1]
			if !leaves && alike(word, strings.ToLower(first(l.command))) {
				pl.path[i].command = came
			}
			return
		}
	}
	for len(pl.path) > 0 && !strings.HasPrefix(mode, pl.path[len(pl.path)-1].mode+"-") {
		pl.path = pl.path[:len(pl.path)-1]
	}
	if leaves {
		came = ""
	}
	pl.path = append(pl.path, level{mode, came})
}

func (pl *place) tell(e *Typed) {
	e.Known = true
	for _, l := range pl.path {
		if l.command == "" {
			e.Known = false
			e.Path = append(e.Path, "("+l.mode+")")
		} else {
			e.Path = append(e.Path, l.command)
		}
	}
}

// alike tells whether two words are the same command, one of them shortened.
func alike(a, b string) bool {
	return len(a) > 1 && len(b) > 1 && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}

func first(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), " ")
	return s
}

// views knows the names of devices whose prompt has the view behind the name,
// with the same character that names may have in them.
type viewNames []string

func views(lines []Line, real map[string]bool) viewNames {
	if !real["<"] {
		return nil
	}
	var out viewNames
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, l := range lines {
		if strings.HasPrefix(l.Text, "<") || strings.HasPrefix(l.Text, "[") {
			if p, ok := read(l.Text); ok && p.kind == vrp && p.sign == ">" {
				add(p.host)
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

func (v viewNames) split(s string) (host, view string) {
	for _, n := range v {
		if s == n {
			return n, ""
		}
		if view, ok := strings.CutPrefix(s, n+"-"); ok {
			return n, view
		}
	}
	return s, ""
}
