package pointed

import (
	"iter"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Place is where someone points in what a command has printed.
type Place struct {
	Line    string
	At      int    // in the line
	Command string // that printed it, without its prompt
	Shell   bool   // and it was given in the shell of a Unix system
	// Given tells that the line is not output, but has the prompt and what was
	// typed behind it.
	Given bool
	// Above are the lines before it, the nearest one first, up to the command.
	Above iter.Seq[string]
}

var (
	// What the last of several commands prints is at the end.
	statements = regexp.MustCompile(`\|\||&&?|;`)
	parts      = regexp.MustCompile(`\|\|?|&&?|;`)
	setting    = regexp.MustCompile(`^[A-Za-z_]\w*=`)
)

var (
	address1 = `(\*|localhost|\[[0-9a-fA-F:.]*\]|[0-9a-fA-F:.]*?)(?:%[\w.\-]+)?:(\d{1,5})`
	ssRow    = regexp.MustCompile(`^(?:tcp\s+|mptcp\s+)?LISTEN\s+\d+\s+\d+\s+` + address1 + `\s`)
	netstat  = regexp.MustCompile(`^tcp6?\s+\d+\s+\d+\s+` + address1 + `\s+\S+\s+LISTEN\b`)
	lsof     = regexp.MustCompile(`^\S+\s+\d+\s.*\bTCP ` + address1 + ` \(LISTEN\)`)

	psRow     = regexp.MustCompile(`^[0-9a-f]{12}(?:[0-9a-f]{52})?\s+\S.*\s\s+(Up|Exited|Created|Restarting|Paused|Dead|Removal|Initialized)\b.*\s([A-Za-z0-9][\w.\-]*)(?:,\S+)?$`)
	composed  = regexp.MustCompile(`^([A-Za-z0-9][\w.\-]*)\s+\S+\s+"[^"]*"\s+\S+\s+.*?\s(Up|Exited|Created|Restarting|Paused)\b`)
	column    = regexp.MustCompile(`\S+(?: \S+)*`)
	state     = regexp.MustCompile(`^(?:Up|Exited|Created|Restarting|Paused|Dead|Removal|Initialized)\b`)
	nameOfOne = regexp.MustCompile(`^[A-Za-z0-9][\w.\-]*$`)
	// With these the last column is another one.
	ownTable  = regexp.MustCompile(`\s(?:--format|--pod|-[a-z]*p[a-z]*)(?:[\s=]|$)`)
	runsWith  = regexp.MustCompile(`(?:^|[\s;&|/])(docker|podman|nerdctl)\s+(\S*)`)
	published = regexp.MustCompile(`(?:0\.0\.0\.0|127\.0\.0\.1|\[::1?\]|::1?):(\d{2,5})->\d+/tcp`)
)

// Row tells what a whole line is about: a container, or a port at which a
// program listens.
func (p *Place) Row() (x Thing, ok bool) {
	line := strings.TrimRight(p.Line, " ")
	if !p.Shell || p.Given {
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
		if slices.Contains([]string{"", "*", "0.0.0.0", "::", "::1", "127.0.0.1"}, x.Host) {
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
	name, status, ok := p.cells(line)
	if !ok {
		if m := psRow.FindStringSubmatchIndex(line); m != nil && !p.chosen() {
			name, status = line[m[4]:m[5]], line[m[2]:]
		} else if m := composed.FindStringSubmatchIndex(line); m != nil && strings.Contains(p.Command, "compose") {
			name, status = line[m[2]:m[3]], line[m[4]:]
		}
	}
	if name == "" || strings.HasPrefix(status, "Created") { // it never ran, so that it has no logs either
		return Thing{}, false
	}
	// Nothing can be started in a container that is paused.
	x.Text, x.On = name, strings.HasPrefix(status, "Up") && !strings.Contains(status, "(Paused)")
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

// chosen tells whether the command asks for other columns than usual.
func (p *Place) chosen() bool {
	at := runsWith.FindStringSubmatchIndex(p.Command)
	return at != nil && ownTable.MatchString(p.Command[at[3]:])
}

// cells finds the name and the status of a container below the headings of their
// columns, because people choose the columns. The name is empty if the row has
// none. ok tells whether there is a heading at all.
func (p *Place) cells(line string) (name, status string, ok bool) {
	if p.Above == nil {
		return "", "", false
	}
	known, far := runsWith.MatchString(p.Command), 0
	for above := range p.Above {
		if far++; far > 1000 { // a long log and no list
			break
		}
		at, last := map[string][2]int{}, "" // where a column begins and ends
		for _, m := range column.FindAllStringIndex(above, -1) {
			n := len([]rune(above[:m[0]]))
			if last != "" {
				at[last] = [2]int{at[last][0], n}
			}
			last = above[m[0]:m[1]]
			at[last] = [2]int{n, 1 << 20}
		}
		names, has := at["NAMES"]
		if _, compose := at["SERVICE"]; !has && (compose || at["CPU %"] != [2]int{}) { // as of docker stats
			names, has = at["NAME"]
		}
		if !has {
			continue
		}
		// In Chinese, Japanese and Korean, docker counts two columns for the dots
		// behind a command that it has cut.
		for _, dots := range []int{1, 2} {
			r := spread(line, dots)
			cell := func(at [2]int) string {
				if at[0] >= len(r) || at[0] > 0 && r[at[0]-1] != ' ' {
					return ""
				}
				return strings.TrimSpace(string(r[at[0]:min(at[1], len(r))]))
			}
			name, _, _ = strings.Cut(cell(names), ",")
			status = "Up" // otherwise it would not be listed
			if c, has := at["STATUS"]; has {
				status = cell(c)
				known = state.MatchString(status)
			}
			if known && nameOfOne.MatchString(name) {
				return name, status, true
			}
		}
		return "", status, true
	}
	return "", "", false
}

// spread gives each column of the screen a place, also those that wide letters
// take besides their first one.
func spread(line string, dots int) (r []rune) {
	for _, c := range line {
		r = append(r, c)
		w := dots
		if c != '…' {
			w = ansi.StringWidth(string(c))
		}
		for ; w > 1; w-- {
			r = append(r, ' ')
		}
	}
	return r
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
