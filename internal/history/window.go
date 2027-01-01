package history

import (
	"hash/maphash"
	"maps"
	"regexp"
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
	// RowsBack counts completed logical lines. Zero means no scrollback link.
	// Never pass the original echo (including the prompt) to history clients.
	Origin   int    `json:"origin,omitempty"` // one-based in this live session
	RowsBack int    `json:"rowsBack,omitempty"`
	Hidden   bool   `json:"hidden,omitempty"`
	After    int    `json:"-"` // number of identical completed lines that follow
	stamp    uint64 // process-local, only for locating an echo in a live terminal
	// Shell is set for a command of a shell, which keeps a history itself.
	Shell bool `json:"shell,omitempty"`

	at int // the line, counted from the first one of the session
}

// SessionRow identifies this occurrence even after scrollback drops its text
// or another copy of the same command is entered. It is local to this tab.
func (e Typed) SessionRow() int { return e.at }

var echoSeed = maphash.MakeSeed()

func fingerprint(line string) uint64 {
	return maphash.String(echoSeed, strings.TrimRight(line, " "))
}

// MatchesLine compares a visible terminal row without storing or exporting its text.
func (e Typed) MatchesLine(line string) bool {
	return e.RowsBack > 0 && e.stamp == fingerprint(line)
}

// HiddenLocation is an in-memory terminal position with no associated command.
func HiddenLocation(row int) Typed {
	return Typed{at: row, Command: HiddenCommand, Hidden: true}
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

type level struct{ Mode, Command string }

// place is where one is on a device.
type place struct {
	Path []level
	Last *Typed // the command before
	Mode string
}

// state is what is known after a part of the output has been read.
type state struct {
	Real   map[string]bool // names that prompts have for sure
	Typed  map[string]int  // what stood before typed text, and how often
	Names  viewNames
	Places map[string]*place
	Sent   int    // lines that were sent and are not seen yet. Several can go out at once.
	Open   *Typed // the last prompt, when no Enter was sent behind it
	Begun  bool   // and something was typed there
}

// Window finds the commands in what a session has shown, the oldest first.
// spots are where commands began, counted from the first line. now is the line
// without an end.
func Window(lines []Line, spots []Spot, now string, cols int) []Typed {
	return protect(parseWindow(lines, spots, now, cols))
}

func parseWindow(lines []Line, spots []Spot, now string, cols int) []Typed {
	var s state
	out := s.read(lines, spots, now, cols, 0, len(lines))
	locate(out, lines, 0)
	return out
}

// read finds the commands from one line up to another. The lines around them
// only tell what belongs to these commands.
func (s *state) read(lines []Line, spots []Spot, now string, cols, from, until int) []Typed {
	real, own := s.believe(lines, spots, now)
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
			// A customized device prompt can be used on its first occurrence,
			// before it returns after a long answer. Require input and Enter
			// on this very line. Don't teach this prefix to unrelated output.
			if ok && enters[i] > 0 && col > 0 && col < 200 {
				if r := []rune(text); col < len(r) {
					pre := strings.TrimSpace(string(r[:col]))
					if inputPrompt(pre) {
						return prompt{kind: shell, own: true, start: col, command: strings.TrimSpace(string(r[col:]))}, true
					}
				}
			}
			for _, pre := range own {
				if n := len(pre); len(text) >= n && plain(text[:n]) == pre && (!ok || len([]rune(text[:n])) <= col) {
					p := prompt{kind: shell, own: true, command: strings.TrimSpace(text[n:]), start: len([]rune(text[:n]))}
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
	if s.Places == nil {
		s.Places = map[string]*place{}
	}
	s.Names = views(s.Names, lines, real)
	var out []Typed
	type found struct {
		line int
		prompt
	}
	var prompts []found // and the other lines where Enter was sent, which have no kind
	for i := from; i < len(lines); i++ {
		if p, ok := at(i); ok {
			prompts = append(prompts, found{i, p})
			if i >= until {
				break // the end of the last command that counts
			}
		} else if enters[i] > 0 {
			prompts = append(prompts, found{line: i})
		}
	}
	done := from // the lines before are read
	upTo := func(i int) {
		for ; done <= i; done++ {
			if n := enters[done]; n > 0 {
				if s.Sent == 1 {
					s.Sent = 0 // that one was for something else, such as a password
				}
				s.Sent += n
			}
		}
	}
	for x, f := range prompts {
		i, p := f.line, f.prompt
		if i >= until {
			break
		}
		if p.kind == 0 {
			// A console writes messages between a prompt and what is typed, and
			// not the prompt again. So one goes on typing in an empty line.
			col, begins := begins[i]
			open := s.Open
			s.Open = nil
			rest := lines[i].Text
			if open == nil || strings.TrimSpace(rest) == "" || begins && col > 0 || !begins && !s.Begun {
				upTo(i)
				continue
			}
			upTo(i - 1)
			done, s.Sent = i+1, enters[i]-1
			e := *open
			e.Cut = e.Command != "" // a blank at the end of the first part is not known
			e.Command, e.At, e.at = strings.TrimSpace(e.Command+rest), lines[i].At, i
			if strings.HasSuffix(e.Command, "?") && !e.Shell || strings.HasSuffix(e.Command, "^C") {
				continue
			}
			e.Refused = complaint(lines[i+1:])
			out = append(out, e)
			if pl := s.Places[e.Host]; pl != nil {
				last := e
				pl.Last = &last
			}
			continue
		}
		upTo(i)
		if p.kind == vrp {
			p.host, p.mode = s.Names.split(p.host)
		}
		pl := s.Places[p.host]
		if pl == nil {
			pl = &place{}
			s.Places[p.host] = pl
		}
		before := ""
		if i > 0 {
			before = strings.TrimSpace(lines[i-1].Text)
		}
		e := Typed{Command: p.command, User: p.user, Host: p.host, Dir: p.dir, At: lines[i].At, Shell: !p.own && (p.kind == shell || p.kind == windows), at: i}
		pl.enter(p, before, &e)
		pl.Last = nil
		entered := s.Sent > 0
		s.Sent = max(s.Sent-1, 0)
		was := s.Open
		s.Open = nil
		if enters[i] == 0 && (!entered || p.command == "") {
			c := e
			c.Command = strings.TrimSpace(consoleMessage.ReplaceAllString(c.Command, ""))
			_, s.Begun = begins[i]
			if !s.Begun && (was == nil || was.Command == "" || !strings.HasPrefix(c.Command, was.Command)) {
				c.Command = "" // nobody has typed this
			}
			s.Begun = s.Begun || c.Command != ""
			s.Open = &c
		}
		if p.command == "" || p.kind != shell && p.kind != windows && strings.HasSuffix(p.command, "?") || strings.HasSuffix(p.command, "^C") {
			continue
		}
		e.Cut = cols > 0 && len([]rune(lines[i].Text)) == cols || strings.HasPrefix(p.command, "$") && p.kind != shell && p.kind != windows
		if !entered {
			continue // a word was completed and the line written again, or something wrote into it
		}
		// What comes until the next prompt is the answer.
		end := len(lines)
		if n := slices.IndexFunc(prompts[x+1:], func(f found) bool { return f.kind != 0 }); n >= 0 {
			end = prompts[x+1+n].line
		}
		j := i + 1
		if p.kind == shell { // a command over several lines
			for ; j < end && strings.HasPrefix(lines[j].Text, "> "); j++ {
				e.Command += "\n" + lines[j].Text[2:]
			}
		}
		e.Refused = complaint(lines[j:end])
		out = append(out, e)
		last := e
		pl.Last = &last
	}
	upTo(until - 1)
	return out
}

// A terminal can customize its prompt before the first command, including
// prompts with spaces, a clock, a virtual environment or a Unicode arrow.
func inputPrompt(pre string) bool {
	if pre == "" || Asks(pre) || AskingForCredentials(pre) || capture.AtPager(pre) {
		return false
	}
	return strings.ContainsAny(pre[len(pre)-1:], ">#$%]") ||
		strings.HasSuffix(pre, "❯") || strings.HasSuffix(pre, "➜") || strings.HasSuffix(pre, "λ")
}

// consoleMessage is what a system writes on its console at any time, also right
// behind a prompt.
var consoleMessage = regexp.MustCompile(`(?:[*.]?[A-Z][a-z]{2} +\d+ [\d :.]+(?: ?\w{2,5})?: )?%[\w-]+-\d-\w+:.*$|\[ *\d+\.\d{6}\] .*$`)

// WithoutMessages takes out what a system has written on its console by itself,
// and joins what is left. A line that such a message has cut in two is whole again.
func WithoutMessages(text string) string {
	var b strings.Builder
	for l := range strings.Lines(text) {
		b.WriteString(consoleMessage.ReplaceAllString(strings.TrimRight(l, "\r\n"), ""))
	}
	return b.String()
}

// complaint is what the device says in the first lines when it did not take a command.
func complaint(answer []Line) string {
	var s []string
	for _, l := range answer[:min(len(answer), 4)] {
		s = append(s, l.Text)
	}
	return capture.Complaint(strings.Join(s, "\n"))
}

// locate tells for every command how the window finds its line again: by its
// text, counted from the end. base is the number of the first line.
func locate(list []Typed, lines []Line, base int) {
	for i := range list {
		list[i].Origin = list[i].at + 1
	}
	seen := map[uint64]int{}
	k := len(list) - 1
	for i := len(lines) - 1; i >= 0 && k >= 0; i-- {
		stamp := fingerprint(lines[i].Text)
		for ; k >= 0 && list[k].at == base+i; k-- {
			list[k].RowsBack, list[k].stamp, list[k].After = len(lines)-i, stamp, seen[stamp]
		}
		seen[stamp]++
	}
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
func (s *state) believe(lines []Line, spots []Spot, now string) (real map[string]bool, own []string) {
	real, count := maps.Clone(s.Real), maps.Clone(s.Typed)
	if real == nil {
		real, count = map[string]bool{}, map[string]int{}
	}
	defer func() { s.Real, s.Typed = real, count }()
	if p, ok := read(now); ok {
		real[key(p)] = true
	}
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
			if t := strings.TrimSpace(pre); t != "" && len(pre) < 200 && !question.MatchString(pre) && !capture.AtPager(t) && !strings.HasSuffix(t, ":") {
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
	if pl.Last != nil && pl.Last.Refused == "" && !pl.Last.Cut {
		came = pl.Last.Command
	}
	word := strings.ToLower(first(came))
	literal := func(path ...string) {
		pl.Path = nil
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
			pl.Path = nil
			if p.sign == "$" {
				e.Level = "user"
			}
			break
		}
		e.Level = "config"
		top := func(w string) bool {
			return len(pl.Path) > 0 && first(pl.Path[len(pl.Path)-1].Command) == w
		}
		switch {
		case p.mode == pl.Mode && word != "edit" && word != "config":
		case word == "config":
			pl.Path = append(pl.Path, level{p.mode, came})
		case word == "edit":
			if top("edit") {
				pl.Path = pl.Path[:len(pl.Path)-1]
			}
			pl.Path = append(pl.Path, level{p.mode, came})
		case word == "next" && top("edit"):
			pl.Path = pl.Path[:len(pl.Path)-1]
		case word == "end" || word == "abort":
			for len(pl.Path) > 0 {
				config := top("config")
				if pl.Path = pl.Path[:len(pl.Path)-1]; config {
					break
				}
			}
		}
		if len(pl.Path) == 0 || pl.Path[len(pl.Path)-1].Mode != p.mode {
			pl.Path = []level{{p.mode, ""}}
		}
		pl.tell(e)
	case cisco:
		switch {
		case p.mode == "":
			pl.Path = nil
			e.Level = map[string]string{">": "user", "#": "enable"}[p.sign]
		case top(p.mode):
			pl.Path = nil
			e.Level = "config"
		default:
			e.Level = "config"
			pl.step(p.mode, came, word)
			pl.tell(e)
		}
	}
	pl.Mode = p.mode
}

func top(mode string) bool {
	return mode == "config" || mode == "conf" || mode == "configure" || mode == "Config"
}

// step finds the level of a mode: the same one, one that is left to, or a new
// one below. The names of the modes tell what belongs to what, as config-router
// and config-router-af do.
func (pl *place) step(mode, came, word string) {
	leaves := word == "" || word == "exit" || word == "end" || word == "quit" || word == "root" || word == "do"
	for i, l := range slices.Backward(pl.Path) {
		if l.Mode == mode {
			pl.Path = pl.Path[:i+1]
			if !leaves && alike(word, strings.ToLower(first(l.Command))) {
				pl.Path[i].Command = came
			}
			return
		}
	}
	for len(pl.Path) > 0 && !strings.HasPrefix(mode, pl.Path[len(pl.Path)-1].Mode+"-") {
		pl.Path = pl.Path[:len(pl.Path)-1]
	}
	if leaves {
		came = ""
	}
	pl.Path = append(pl.Path, level{mode, came})
}

func (pl *place) tell(e *Typed) {
	e.Known = true
	for _, l := range pl.Path {
		if l.Command == "" {
			e.Known = false
			e.Path = append(e.Path, "("+l.Mode+")")
		} else {
			e.Path = append(e.Path, l.Command)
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

func views(out viewNames, lines []Line, real map[string]bool) viewNames {
	if !real["<"] {
		return out
	}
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

// Prompted tells who gives a command where, as the prompt of a line has it.
func Prompted(line string) (user, host string) {
	p, ok := read(line)
	if !ok {
		return "", ""
	}
	return p.user, p.host
}

// HasPrompt tells whether a line has the form of a prompt, with or without a
// command behind it.
func HasPrompt(line string) bool {
	_, ok := read(line)
	return ok
}

// Waiting is a prompt behind which nothing was typed yet.
type Waiting struct {
	// System has the form of its prompt: shell, windows, cisco, junos, fortios,
	// vrp, sros, routeros or tmsh.
	System     string
	User, Host string
	Dir        string // as the prompt has it, often shortened
	Sign       string
}

var systems = map[kind]string{shell: "shell", windows: "windows", cisco: "cisco", junos: "junos", fortios: "fortios", vrp: "vrp", sros: "sros", routeros: "routeros", tmsh: "tmsh"}

// At tells where a line waits for a command.
func At(line string) (w Waiting, ok bool) {
	line = strings.TrimRight(line, " ")
	if !IsPrompt(line) {
		return w, false
	}
	p, ok := read(line)
	if !ok {
		p, _ = read(line + " ")
	}
	return p.waiting(), true
}

func (p *prompt) waiting() Waiting {
	return Waiting{systems[p.kind], p.user, p.host, p.dir, p.sign}
}

// The prompt of the small shell that most containers have.
var reSmall = regexp.MustCompile(`^(~|/[\w./+@~-]*) ([#$]) (.*)$`)

// Given tells which command a line has behind its prompt, and where it was given.
func Given(line string) (w Waiting, command string, ok bool) {
	if m := reSmall.FindStringSubmatch(line); m != nil {
		return Waiting{System: "shell", Dir: m[1], Sign: m[2]}, strings.TrimSpace(m[3]), true
	}
	p, ok := read(line)
	if !ok {
		return w, "", false
	}
	return p.waiting(), p.command, true
}

// OutputLabel uses the same disclosure rules as history. The opaque echo
// identifier distinguishes commands with the same public label (cat …).
// A match also requires the same prompt, including its working directory.
func OutputLabel(line string) (label string, echo uint64) {
	p, ok := read(line)
	if !ok || p.command == "" || AskingForCredentials(line) {
		return HiddenCommand, 0
	}
	label, _ = displayCommand(p.command)
	return label, fingerprint(line)
}
