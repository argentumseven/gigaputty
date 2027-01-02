package pointed

import (
	"iter"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Place is where someone points in what a command has printed.
type Place struct {
	Line    string
	At      int    // in the line
	Command string // that printed it, without its prompt
	Shell   bool   // and it was given in the shell of a Unix system
	// Above are the lines before it, the nearest one first, up to the command.
	Above iter.Seq[string]
}

// program is one of the programs that a command line starts.
type program struct {
	name string
	args []string
}

func (p program) has(args ...string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return slices.Contains(p.args, a) })
}

// flag tells whether one of the letters is given as an option.
func (p program) flag(letters string) bool {
	return slices.ContainsFunc(p.args, func(a string) bool {
		return len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a, letters)
	})
}

var (
	// What the last of several commands prints is at the end.
	statements = regexp.MustCompile(`\|\||&&?|;`)
	parts      = regexp.MustCompile(`\|\|?|&&?|;`)
	setting    = regexp.MustCompile(`^[A-Za-z_]\w*=`)
	wrappers   = []string{"sudo", "doas", "time", "nice", "command", "watch", "env", "nohup", "stdbuf"}
)

// programs reads a command line as far as needed here. Quotes are left alone,
// as what stands in them does not decide anything.
func programs(command string) (out []program) {
	for _, part := range parts.Split(command, -1) {
		words := strings.Fields(part)
		for len(words) > 0 && (setting.MatchString(words[0]) || slices.Contains(wrappers, words[0])) {
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				words = words[1:]
			}
		}
		if len(words) > 0 {
			out = append(out, program{strings.ToLower(path.Base(words[0])), words[1:]})
		}
	}
	return out
}

// printed is the program whose output a line is, seen through the filters that
// leave lines as they are.
func (p *Place) printed() (x program) {
	all := statements.Split(strings.TrimRight(p.Command, "; "), -1)
	list := programs(all[len(all)-1])
	if len(list) == 0 {
		return x
	}
	for _, f := range list[1:] {
		if !slices.Contains([]string{"grep", "egrep", "fgrep", "rg", "sort", "head", "tail", "less", "more", "cat", "uniq", "tac", "findstr", "select-string"}, f.name) {
			return x
		}
	}
	return list[0]
}

var (
	address1 = `(\*|\[[0-9a-fA-F:.]*\]|[0-9a-fA-F:.]*?)(?:%[\w.\-]+)?:(\d{1,5})`
	ssRow    = regexp.MustCompile(`^(?:tcp\s+|mptcp\s+)?LISTEN\s+\d+\s+\d+\s+` + address1 + `\s`)
	netstat  = regexp.MustCompile(`^tcp6?\s+\d+\s+\d+\s+` + address1 + `\s+\S+\s+LISTEN\b`)
	lsof     = regexp.MustCompile(`^\S+\s+\d+\s.*\bTCP ` + address1 + ` \(LISTEN\)`)

	psRow     = regexp.MustCompile(`^[0-9a-f]{12}\s+\S.*\s\s+(Up|Exited|Created|Restarting|Paused|Dead|Removal|Initialized)\b.*\s([A-Za-z0-9][\w.\-]*)(?:,\S+)?$`)
	composed  = regexp.MustCompile(`^([A-Za-z0-9][\w.\-]*)\s+\S+\s+"[^"]*"\s+\S+\s+.*?\s(Up|Exited|Created|Restarting|Paused)\b`)
	runsWith  = regexp.MustCompile(`(?:^|[\s;&|/])(docker|podman|nerdctl)\s+(\S*)`)
	published = regexp.MustCompile(`(?:0\.0\.0\.0|127\.0\.0\.1|\[::1?\]|::1?):(\d{2,5})->\d+/tcp`)
)

// Row tells what a whole line is about: a container, or a port at which a
// program listens.
func (p *Place) Row() (x Thing, ok bool) {
	line := strings.TrimRight(p.Line, " ")
	if !p.Shell {
		return x, false
	}
	if x, ok := p.container(line); ok {
		return x, true
	}
	for _, r := range []*regexp.Regexp{ssRow, netstat, lsof} {
		m := r.FindStringSubmatch(line + " ")
		if m == nil {
			continue
		}
		x = Thing{Kind: Listener, Text: m[2], Host: strings.TrimPrefix(strings.Trim(m[1], "[]"), "::ffff:")}
		if slices.Contains([]string{"", "*", "0.0.0.0", "::", "::1"}, x.Host) || strings.HasPrefix(x.Host, "127.") {
			x.Host = "localhost"
		}
		n, _ := strconv.Atoi(m[2])
		x.Ports = []int{n}
		return x, n > 0 && n < 65536
	}
	return x, false
}

func (p *Place) container(line string) (x Thing, ok bool) {
	x = Thing{Kind: Container, Tool: "docker"}
	if m := psRow.FindStringSubmatch(line); m != nil {
		x.Text, x.On = m[2], m[1] == "Up"
	} else if m := composed.FindStringSubmatch(line); m != nil && strings.Contains(p.Command, "compose") {
		x.Text, x.On = m[1], m[2] == "Up"
	} else {
		return Thing{}, false
	}
	command := p.Command
	if t, inside, ok := once(command); ok {
		x.As, command = &t, inside
	}
	if x.Tool, ok = tool(command); !ok {
		return Thing{}, false
	}
	for _, m := range published.FindAllStringSubmatch(line, -1) {
		if n, _ := strconv.Atoi(m[1]); n > 0 && n < 65536 && !slices.Contains(x.Ports, n) {
			x.Ports = append(x.Ports, n)
		}
	}
	return x, true
}

// tool is how a command runs its containers. Options in front of what it does
// lead to other ones, as on another computer, and there the same name can mean
// something else.
func tool(command string) (string, bool) {
	at := runsWith.FindStringSubmatchIndex(command)
	if at == nil {
		return "docker", !strings.Contains(command, "DOCKER_HOST=")
	}
	name, next := command[at[2]:at[3]], command[at[4]:at[5]]
	before := parts.Split(command[:at[2]], -1)
	words := strings.Fields(before[len(before)-1])
	if strings.HasPrefix(next, "-") || slices.ContainsFunc(words, func(s string) bool {
		return strings.HasPrefix(s, "DOCKER_") || strings.HasPrefix(s, "CONTAINER_")
	}) {
		return "", false
	}
	for i, w := range words {
		if by := path.Base(w); by == "sudo" || by == "doas" {
			if user := ranAs(words[i+1:], "root"); user != "root" {
				by += " -u " + user
			}
			return by + " " + name, true
		}
	}
	return name, true
}

func unquote(s string) string {
	if len(s) > 1 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

var (
	lister    = []string{"ls", "ll", "la", "l", "dir", "vdir", "eza", "exa", "lsd"}
	elsewhere = []string{"ssh", "docker", "podman", "nerdctl", "kubectl", "k3s", "oc", "crictl", "chroot", "nsenter", "lxc", "pct", "su", "tar", "unzip", "rsync", "scp", "sftp", "curl", "wget", "ansible", "ansible-playbook"}
	lsLong    = regexp.MustCompile(`^([\-dlbcpsD])[\-rwxsStT]{9}[.+@]?\s+\d+\s+\S+\s+\S+\s+([\d.,]+[KMGTP]?|\d+,\s+\d+)\s+(?:[A-Z][a-z]{2}\s+\d{1,2}\s+(?:\d{2}:\d{2}|\d{4})|\d{1,2}\.?\s+\S{2,5}\.?\s+(?:\d{2}:\d{2}|\d{4})|\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:\s[+\-]\d{4})?)\s(.*)$`)
	lsName    = regexp.MustCompile(`'[^']*'|"[^"]*"|\S+`)
	heading   = regexp.MustCompile(`^(\S.*):$`)
	withLine  = regexp.MustCompile(`^([^\s:]+):(\d{1,7})(?::|$)`)
	relative  = regexp.MustCompile(`^(?:\.{1,2}/|~/)?[\w.+@%~\-]+(?:/[\w.+@%~\-]+)*/?$`)
	endsIn    = regexp.MustCompile(`\.[A-Za-z]\w{0,9}$`)
)

// File is the file or folder at the place, with a path that counts from the
// folder in which the command was given.
func (p *Place) File() (Thing, bool) {
	if !p.Shell {
		return Thing{}, false
	}
	list := programs(p.Command)
	for _, x := range list {
		if slices.Contains(elsewhere, x.name) {
			return Thing{}, false
		}
	}
	line, by := strings.TrimRight(p.Line, " "), p.printed()
	if slices.Contains(lister, by.name) {
		return p.listed(by, line)
	}
	x := Thing{Kind: File}
	word, _ := p.wordAt()
	if m := withLine.FindStringSubmatch(word); m != nil && (strings.Contains(m[1], "/") || endsIn.MatchString(m[1])) {
		// A port of a server looks the same, but nothing comes behind it.
		if slices.Contains([]string{"grep", "egrep", "rg", "ag"}, by.name) || strings.HasPrefix(line[strings.Index(line, word):], m[1]+":"+m[2]+":") {
			x.Text = m[1]
		}
	}
	if x.Text == "" {
		s := strings.TrimRight(strings.Trim(word, `"'`), ".,:;")
		first, _, folders := strings.Cut(s, "/")
		marked := first == "." || first == ".." || first == "~"
		switch {
		case !folders || !relative.MatchString(s) || first == "":
			return x, false
		case by.name == "find" && strings.HasPrefix(line, s):
		case marked && len(s) > len(first)+1:
		case !endsIn.MatchString(s) || strings.Contains(first, ".") || strings.Trim(first, "0123456789") == "":
			return x, false
		}
		x.Text = s
	}
	x.Text = path.Clean(x.Text)
	return x, true
}

// wordAt is what stands between blanks at the place.
func (p *Place) wordAt() (string, int) {
	for _, m := range lsName.FindAllStringIndex(p.Line, -1) {
		if p.At >= m[0] && p.At < m[1] {
			return p.Line[m[0]:m[1]], m[0]
		}
	}
	return "", -1
}

// listed reads the output of ls.
func (p *Place) listed(by program, line string) (Thing, bool) {
	x := Thing{Kind: File}
	name := ""
	if m := lsLong.FindStringSubmatch(line); m != nil {
		name = m[3]
		if m[1] == "l" {
			name, _, _ = strings.Cut(name, " -> ")
		} else if m[1] != "-" && m[1] != "d" { // a device
			return x, false
		}
	} else {
		if by.flag("l") || by.name == "ll" || strings.HasPrefix(line, "total ") || heading.MatchString(line) {
			return x, false
		}
		name, _ = p.wordAt()
	}
	name = unquote(strings.TrimSpace(name))
	if by.flag("F") || by.name == "ll" || by.name == "la" || by.name == "l" || by.has("--classify") {
		name = strings.TrimRight(name, "*=@|")
	}
	name = strings.TrimRight(name, "/")
	if name == "" || name == "." || name == ".." || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return x, false
	}
	folder, ok := p.folder(by, name)
	if !ok {
		return x, false
	}
	if x.Text = name; !strings.HasPrefix(name, "/") {
		x.Text = path.Join(folder, name)
	}
	return x, true
}

// folder is the one that ls has listed.
func (p *Place) folder(by program, name string) (string, bool) {
	var args []string
	for _, a := range by.args {
		if strings.ContainsAny(a, "$`\\") {
			return "", false
		}
		if a = unquote(a); !strings.HasPrefix(a, "-") {
			args = append(args, a)
		}
	}
	if len(args) > 1 || by.flag("R") || by.has("--recursive") || len(args) == 1 && strings.ContainsAny(args[0], "*?[{") {
		if p.Above != nil {
			for l := range p.Above {
				if m := heading.FindStringSubmatch(strings.TrimRight(l, " ")); m != nil {
					return unquote(m[1]), true
				}
			}
		}
		return ".", true
	}
	if len(args) == 0 || args[0] == name || by.flag("d") {
		return ".", true
	}
	return args[0], !strings.ContainsAny(args[0], `"'`)
}
