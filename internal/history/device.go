package history

import (
	"regexp"
	"slices"
	"strings"
)

// Source is a command with which a device shows what was typed on it.
type Source struct {
	Name    string `json:"name"`
	Note    string `json:"note"`
	Command string `json:"command"`
}

// Shell asks every common shell for all it has, with the time where it is kept.
// The blank in front keeps the question itself out of the list where that is set.
const Shell = ` [ "$ZSH_VERSION" ] && fc -li 1; [ "$KSH_VERSION" ] && fc -l 1; [ "$FISH_VERSION" ] && history --show-time="%F %T " | cat; [ "$ZSH_VERSION$KSH_VERSION$FISH_VERSION" ] || HISTTIMEFORMAT="%F %T " history`

var (
	thisLogin = "What was typed since the login"
	shells    = []Source{
		{"Shell history", "What the shell has kept for this user", Shell},
		{"Run with sudo", "Commands from the system journal. You must be allowed to read the journal", ` journalctl -q --no-pager -o short-iso _COMM=sudo | grep COMMAND=`},
	}
	sources = map[string][]Source{
		"cisco-ios":         {{"This login", thisLogin, "show history"}, {"Configuration", "Changes by configuration level, if the device keeps an archive log", "show archive log config all"}},
		"cisco-nxos":        {{"Configuration", "Changes by time and configuration level", "show accounting log"}, {"This user", "What this user has typed", "show cli history unformatted"}},
		"cisco-iosxr":       {{"This login", thisLogin, "show history"}},
		"cisco-asa":         {{"This login", thisLogin, "show history"}},
		"cisco-ftd":         {{"This login", thisLogin, "history 0"}},
		"arista-eos":        {{"This login", thisLogin, "show history"}},
		"juniper-junos":     {{"This login", thisLogin, "show cli history"}, {"All users", "Command timestamps, if the device keeps this file", "show log interactive-commands"}},
		"f5-bigip":          {{"This user", "What this user has typed", "show cli history"}},
		"checkpoint-gaia":   {{"This user", "What this user has typed", "history"}},
		"huawei-comware":    {{"This login", thisLogin, "display history-command"}},
		"comware":           {{"This login", thisLogin, "display history-command"}, {"All users", "Everybody who is logged in", "display history-command all"}},
		"nokia-sros":        {{"This login", thisLogin, "history"}},
		"extreme-exos":      {{"This login", thisLogin, "history"}},
		"mikrotik-routeros": {{"Changes", "Configuration changes and undo commands", "/system history print detail without-paging"}},
		"frr":               {{"This login", thisLogin, "show history"}},
		"dell-os10":         {{"All users", "Command timestamps", "show command-history"}},
		"aruba-hpe":         {{"This login", thisLogin, "show history"}},
		"network-generic":   {{"This login", thisLogin, "show history"}},
	}
)

// The bar can be more specific than the detected family, or set before a
// version banner is available. Keep aliases tied to the same command list.
var historyFamily = map[string]string{
	"juniper": "juniper-junos", "juniper-srx": "juniper-junos",
	"cisco-ios-router": "cisco-ios", "cisco-ios-wireless": "cisco-ios",
	"arista": "arista-eos", "f5": "f5-bigip", "checkpoint": "checkpoint-gaia",
	"huawei": "huawei-comware", "nokia": "nokia-sros", "mikrotik": "mikrotik-routeros",
	"aruba-cx": "aruba-hpe", "aruba-sw": "aruba-hpe", "aruba-wireless": "aruba-hpe",
}

// Sources are the commands for a system. What waits for a command now matters
// more than what was recognized: many devices have a shell inside.
func Sources(system, bar, line string) []Source {
	if p, ok := read(line); ok {
		switch p.kind {
		case shell:
			if !strings.HasPrefix(system, "juniper") || p.sign != ">" {
				return shells
			}
		case windows:
			if strings.HasPrefix(line, "PS ") || strings.Contains(line, "]: PS ") {
				return []Source{{"PowerShell", "What this user has typed, over all sessions", "Get-Content (Get-PSReadLineOption).HistorySavePath"}, {"This window", "With the time", `Get-History | ForEach-Object { "$($_.StartExecutionTime.ToString('s').Replace('T',' ')) $($_.CommandLine)" }`}}
			}
			return []Source{{"This login", thisLogin, "doskey /history"}}
		}
	}
	for _, id := range []string{bar, system} {
		if family := historyFamily[id]; family != "" {
			id = family
		}
		if s, ok := sources[id]; ok {
			return inside(s, id, line)
		}
	}
	if strings.HasPrefix(system, "linux") || system == "vyos-frr" || system == "dell-sonic" {
		return shells
	}
	if strings.HasPrefix(system, "windows") {
		return []Source{{"This login", thisLogin, "doskey /history"}}
	}
	return nil
}

// inside changes the commands for the configuration mode of systems that need a
// word in front there.
func inside(list []Source, system, line string) []Source {
	p, _ := read(line)
	word := ""
	switch system {
	case "cisco-ios", "cisco-iosxr", "frr", "dell-os10":
		if p.kind == cisco && p.mode != "" {
			word = "do "
		}
	case "juniper-junos":
		if p.sign == "#" && (p.kind == junos || p.kind == cisco) {
			word = "run "
		}
	}
	if word == "" {
		return list
	}
	out := slices.Clone(list)
	for i := range out {
		out[i].Command = word + out[i].Command
	}
	return out
}

const clock = `\d{4}-\d\d-\d\d[ T]\d\d:\d\d(?::\d\d)?`

var (
	numbered  = regexp.MustCompile(`^\s*(\d+)[*:]? +(.*)$`)
	timed     = regexp.MustCompile(`^\s*(?:(` + clock + `)|(\w{3} \w{3} +\d+ \d\d:\d\d:\d\d(?: \w{2,5})? \d{4})|((?:\w{3} +\d+ +)?\d\d:\d\d:\d\d))(?: +--)? +(.*)$`)
	dashed    = regexp.MustCompile(`^\s*(?:(\w{3} +\d+) +)?(\d\d:\d\d:\d\d) -- (.*)$`)
	nxos      = regexp.MustCompile(`^(\w{3} \w{3} +\d+ \d\d:\d\d:\d\d \d{4}):type=\w+:id=([^:]*(?::[^:=]*)*?):user=([^:]*): ?cmd=(.*?)(?: \((SUCCESS|FAILURE|REDIRECT)\))?$`)
	archive   = regexp.MustCompile(`^\s*\d+\s+\d+\s+(.*?)@(\S+)\s+\|(.*)$`)
	junosLog  = regexp.MustCompile(`^(\w{3} +\d+ \d\d:\d\d:\d\d)(?:\.\d+)? .*UI_CMDLINE_READ_LINE: User '([^']*)', command '(.*?) ?'$`)
	sudoLog   = regexp.MustCompile(`^(\S+) \S+ sudo\S*: +(\S+) : (?:(.*?) ; )?TTY=\S+ ; PWD=(.*?) ; USER=(\S+) ; (?:.*? ; )?COMMAND=(.*)$`)
	ignorable = regexp.MustCompile(`^(?:idx +sess|-{3,}|\s*Command history|Flags: )`)
)

// Device reads the answer to such a command, the oldest first. asked is the
// command itself, which is no entry.
func Device(answer, asked string) []Typed {
	return protect(parseDevice(answer, asked))
}

func parseDevice(answer, asked string) []Typed {
	lines := strings.Split(strings.TrimRight(answer, "\n"), "\n")
	count := func(re *regexp.Regexp) (n int) {
		for _, l := range lines {
			if re.MatchString(l) {
				n++
			}
		}
		return n
	}
	var out []Typed
	add := func(e Typed) {
		if e.Command = strings.TrimSpace(e.Command); e.Command != "" && e.Command != strings.TrimSpace(asked) {
			out = append(out, e)
		}
	}
	switch {
	case count(nxos) > 0:
		for _, l := range lines {
			m := nxos.FindStringSubmatch(l)
			if m == nil || m[5] == "REDIRECT" {
				continue // it follows again with its result
			}
			e := Typed{When: m[1], User: m[3], Level: "enable"}
			parts := strings.Split(m[4], " ; ")
			e.Command = parts[len(parts)-1]
			if parts[0] == "configure terminal" && len(parts) > 1 {
				e.Level, e.Path, e.Known = "config", parts[1:len(parts)-1], true
			}
			if m[5] == "FAILURE" {
				e.Refused = "FAILURE"
			}
			add(e)
		}
		return out
	case count(archive) > 0:
		var path []string // by depth, one blank for each level
		for _, l := range lines {
			m := archive.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			text := strings.TrimSpace(m[3])
			depth := len(m[3]) - len(strings.TrimLeft(m[3], " "))
			if strings.HasPrefix(text, "!") {
				depth = 0 // a remark, such as a line that was not a configuration
			}
			depth = min(depth, len(path))
			add(Typed{User: m[1], Level: "config", Path: slices.Clone(path[:depth]), Known: true, Command: text})
			path = append(path[:depth], text)
		}
		return out
	case count(junosLog) > 0:
		for _, l := range lines {
			if m := junosLog.FindStringSubmatch(l); m != nil {
				add(Typed{When: m[1], User: m[2], Command: m[3]})
			}
		}
		return out
	case count(sudoLog) > 0:
		for _, l := range lines {
			if m := sudoLog.FindStringSubmatch(l); m != nil {
				e := Typed{When: strings.Replace(m[1], "T", " ", 1), User: m[2], Dir: m[4], Command: m[6], Refused: m[3]}
				if e.Level = "root"; m[5] != "root" {
					e.Level = "as " + m[5]
				}
				add(e)
			}
		}
		return out
	case count(dashed) > 0:
		for _, l := range lines {
			if m := dashed.FindStringSubmatch(l); m != nil {
				add(Typed{When: strings.TrimSpace(m[1] + " " + m[2]), Command: m[3]})
			}
		}
		return out
	}
	// A list with numbers or times, in which a command can go over several lines.
	start := timed
	if n := count(numbered); n > 0 && n >= count(timed) {
		start = numbered
	}
	if n := count(start); n == 0 || n*2 < len(lines) && !counts(lines) {
		for _, l := range lines {
			if !ignorable.MatchString(l) {
				add(Typed{Command: l})
			}
		}
		return out
	}
	last := 0
	for _, l := range lines {
		m := start.FindStringSubmatch(l)
		if m != nil && start == numbered {
			n := number(m[1])
			if len(out) > 0 && n != last+1 && n <= last {
				m = nil // a line of the command before that begins with a number
			} else {
				last = n
			}
		}
		if m == nil {
			if len(out) > 0 {
				out[len(out)-1].Command += "\n" + l
			}
			continue
		}
		e := Typed{Command: m[len(m)-1]}
		if start == numbered {
			if t := timed.FindStringSubmatch(m[2]); t != nil {
				e.When, e.Command = t[1]+t[2]+t[3], t[4]
			}
		} else {
			e.When = m[1] + m[2] + m[3]
		}
		out = append(out, e)
	}
	backwards := len(out) > 1 && start == timed && out[0].When > out[len(out)-1].When
	if backwards {
		slices.Reverse(out) // the latest came first
	}
	forget(out)
	return slices.DeleteFunc(out, func(e Typed) bool {
		return strings.TrimSpace(e.Command) == "" || strings.TrimSpace(e.Command) == strings.TrimSpace(asked)
	})
}

// counts tells whether the numbers go up by one, although most lines have none.
func counts(lines []string) bool {
	last, up, n := 0, 0, 0
	for _, l := range lines {
		if m := numbered.FindStringSubmatch(l); m != nil {
			x := number(m[1])
			if x == last+1 {
				up++
			}
			last = x
			n++
		}
	}
	return n > 2 && up >= n/2
}

func number(s string) (n int) {
	for _, c := range s {
		n = min(n*10+int(c-'0'), 1<<40)
	}
	return n
}

// forget takes away times that cannot be right. A shell gives commands from a
// file without times the moment in which it has read that file.
func forget(list []Typed) {
	next := ""
	for i := range slices.Backward(list) {
		switch w := list[i].When; {
		case w == "":
		case next != "" && len(w) == len(next) && w[0] == '2' && w > next:
			list[i].When = ""
		default:
			next = w
		}
	}
	for i := 0; i < len(list); {
		j := i
		for j < len(list) && list[j].When == list[i].When {
			j++
		}
		if list[i].When != "" && j-i > 5 {
			for k := i; k < j; k++ {
				list[k].When = ""
			}
		}
		i = j
	}
}
