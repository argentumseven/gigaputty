package pointed

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	lister = []string{"ls", "ll", "la", "l", "dir", "vdir", "eza", "exa", "lsd"}
	// These run or show something on another computer or in a container, where
	// every path is another one.
	another = []string{"ssh", "slogin", "kubectl", "k3s", "microk8s", "oc", "crictl", "chroot", "nsenter", "lxc", "incus", "pct", "ansible", "ansible-playbook", "vagrant", "sftp"}
	// And with these it depends on what they do.
	runners = []string{"docker", "docker-compose", "podman", "nerdctl"}
	running = []string{"exec", "run", "logs", "attach", "start", "up", "diff", "cp"}
	// These work in a folder that is not known.
	away = []string{"su", "tar", "unzip", "zipinfo", "rsync", "scp", "curl", "wget"}

	filters = []string{"grep", "egrep", "fgrep", "rg", "sort", "head", "tail", "less", "more", "cat", "uniq", "tac", "findstr", "select-string"}
	greps   = []string{"grep", "egrep", "fgrep", "zgrep", "rg", "ag"}

	lsLong = regexp.MustCompile(`^(?:\d+\s+){0,2}([\-dlbcpsD])[\-rwxsStT]{9}[.+@]?\s+\d+\s+\S+\s+\S+\s+(?:\?\s+|[\w.\-]+:[\w.\-]+:[\w.\-]+:\S+\s+)?([\d.,]+[KMGTP]?|\d+,\s+\d+)\s+(?:[A-Z][a-z]{2}\s+\d{1,2}\s+(?:\d{2}:\d{2}|\d{4})|\d{1,2}\.?\s+\S{2,5}\.?\s+(?:\d{2}:\d{2}|\d{4})|\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:\s[+\-]\d{4})?)\s(.*)$`)
	mode   = regexp.MustCompile(`^(?:\d+\s+){0,2}[\-dlbcpsD][\-rwxsStT]{9}`)
	blanks = regexp.MustCompile(`\s{2,}`)
	usage  = regexp.MustCompile(`^\s*[\d.,]+[KMGTP]?i?B?\s+(.+)$`)
	found  = regexp.MustCompile(`^([^:]+):(?:\d+:)?`)
	// The programs themselves and the shell tell what went wrong in such lines.
	complains = regexp.MustCompile(`^(?:-?(?:ba|z|k|da|a)?sh|ls|dir|vdir|find|du|[efz]?grep|rg): `)
	useless   = regexp.MustCompile(`(?i)no such file|cannot |permission denied`)
	lsName    = regexp.MustCompile(`'[^']*'|"[^"]*"|\S+`)
	heading   = regexp.MustCompile(`^(\S.*):$`)
	withLine  = regexp.MustCompile(`^([^\s:]+):(\d{1,7})(?::|$)`)
	relative  = regexp.MustCompile(`^(?:\.{1,2}/|~/)?[\w.+@%~\-]+(?:/[\w.+@%~\-]+)*/?$`)
	endsIn    = regexp.MustCompile(`\.[A-Za-z]\w{0,9}$`)
)

// printed is the program whose output a line is, seen through the filters that
// leave lines as they are. Of several commands it is the last one, because what
// that prints is at the end.
func (p *Place) printed(all [][]program) (x program) {
	if len(all) == 0 {
		return x
	}
	last := all[len(all)-1]
	for _, f := range last[1:] {
		if !slices.Contains(filters, f.name) {
			return x
		}
	}
	return last[0]
}

// File is the file or folder at the place, with a path that counts from the
// folder in which the command was given. What ls and the like print is read as
// they print it, and not word by word, because names have blanks in them.
func (p *Place) File() (Thing, bool) {
	none := Thing{}
	if !p.Shell {
		return none, false
	}
	all := programs(p.Command)
	unknown := false // the folder
	for _, command := range all {
		for _, x := range command {
			if slices.Contains(another, x.name) || slices.Contains(runners, x.name) && slices.ContainsFunc(running, func(s string) bool { return x.has(s) }) {
				return none, false
			}
			unknown = unknown || slices.Contains(away, x.name) || slices.Contains(runners, x.name)
		}
	}
	line, by := strings.TrimRight(p.Line, " "), p.printed(all)
	name, whole := "", false
	if failed := complains.MatchString(line); failed && useless.MatchString(line) {
		return none, false
	} else if !p.Given && !failed {
		switch {
		case unknown:
		case slices.Contains(lister, by.name):
			name, whole = p.listed(by, line), true
		case by.name == "find":
			name, whole = p.sought(by, line)
		case by.name == "du" && !by.has("--time"):
			if m := usage.FindStringSubmatch(line); m != nil && !(m[1] == "total" && (by.flag("c") || by.has("--total"))) {
				name = m[1]
			}
			whole = true
		case slices.Contains(greps, by.name):
			name, whole = p.matched(by, line)
		}
	}
	if !whole {
		name = p.mentioned(unknown)
	}
	if name == "" || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return none, false
	}
	return Thing{Kind: File, Text: path.Clean(name)}, true
}

// mentioned is a path in any other text. In one without a folder in front a
// domain or a version looks the same, so it has to look like a file.
func (p *Place) mentioned(unknown bool) string {
	if x, ok := Read(Word(p.Line, p.At), true); ok && x.Kind == File {
		return x.Text
	}
	word, at := p.wordAt()
	if unknown || at < 0 {
		return ""
	}
	// A port of a server looks the same as a line, but nothing comes behind it.
	if m := withLine.FindStringSubmatch(word); m != nil && (strings.Contains(m[1], "/") || endsIn.MatchString(m[1])) && strings.HasPrefix(p.Line[at:], m[1]+":"+m[2]+":") {
		return m[1]
	}
	s := strings.TrimRight(strings.Trim(word, `"'`), ".,:;")
	first, _, folders := strings.Cut(s, "/")
	marked := first == "." || first == ".." || first == "~"
	switch {
	case !folders || !relative.MatchString(s) || first == "":
		return ""
	case marked && len(s) > len(first)+1:
	case !endsIn.MatchString(s) || strings.Contains(first, ".") || strings.Trim(first, "0123456789") == "":
		return ""
	}
	return s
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

// sought reads the output of find. whole tells that it has nothing but names.
func (p *Place) sought(by program, line string) (name string, whole bool) {
	if by.has("-ls", "-printf", "-fprintf", "-exec", "-execdir", "-ok", "-okdir", "-print0", "-fls") {
		return "", false
	}
	from := false
	for _, a := range by.args {
		if a.text != "" && strings.ContainsAny(a.text[:1], "-(!") {
			break
		}
		from = true
		if a.loose == "" && strings.HasPrefix(line, a.text) || a.loose != "" && (strings.HasPrefix(line, "/") || strings.Trim(a.loose, "*?[") == "") {
			return line, true
		}
	}
	if !from && strings.HasPrefix(line, ".") {
		return line, true
	}
	return "", true
}

// matched reads the output of grep in several files.
func (p *Place) matched(by program, line string) (name string, whole bool) {
	files := by.named("efmABCdD")
	if len(files) > 0 && !by.flag("ef") && !by.has("--regexp", "--file") {
		files = files[1:] // the pattern
	}
	if by.flag("lL") || by.has("--files-with-matches", "--files-without-match") {
		return line, len(files) > 0 || by.flag("rR")
	}
	several := len(files) > 1 || by.flag("rRH") || by.has("--recursive", "--with-filename") || by.name == "rg" || by.name == "ag" ||
		slices.ContainsFunc(files, func(a argument) bool { return strings.ContainsAny(a.loose, "*?[{") })
	if !several || by.flag("ABC") || by.flag("h") || by.has("--no-filename") {
		return "", false
	}
	m := found.FindStringSubmatchIndex(line)
	if m == nil {
		return "", false
	}
	if p.At < m[1] {
		return line[m[2]:m[3]], true
	}
	behind := Place{Line: line[m[1]:], At: p.At - m[1]} // in the line that was found
	return behind.mentioned(false), true
}

// listed reads the output of ls.
func (p *Place) listed(by program, line string) string {
	name, quoted := "", false
	if m := lsLong.FindStringSubmatch(line); m != nil {
		if name = m[3]; m[1] == "l" {
			name, _, _ = strings.Cut(name, " -> ")
		} else if m[1] != "-" && m[1] != "d" { // a device or a pipe
			return ""
		}
		name = strings.TrimSpace(name)
		if w, q, rest := shellWord(name); q && rest == "" {
			name, quoted = w.text, true
		}
	} else {
		if by.flag("lmQ") || by.name == "ll" || mode.MatchString(line) || strings.HasPrefix(line, "total ") || heading.MatchString(line) {
			return ""
		}
		name, quoted = p.cell(by.pipe || by.flag("1"))
	}
	if by.flag("F") || by.name == "ll" || by.name == "la" || by.name == "l" || by.has("--classify") {
		if n := len(name) - 1; n > 0 && strings.IndexByte("*=@|", name[n]) >= 0 {
			name = name[:n]
		}
	}
	if name != "/" {
		name = strings.TrimRight(name, "/")
	}
	if name == "" || name == "." || name == ".." || quoted && strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		return ""
	}
	folder, ok := p.folder(by, name)
	if !ok {
		return ""
	}
	if strings.HasPrefix(name, "/") || folder == "." {
		return name
	}
	return path.Join(folder, name)
}

// cell is the name at the place in a list with columns, or the only one of its
// line. Newer ls put those with blanks in quotes. Where there are none nothing
// tells two names from one with a blank in it.
func (p *Place) cell(alone bool) (name string, quoted bool) {
	line := strings.TrimRight(p.Line, " ")
	if alone {
		s := strings.TrimLeft(line, " ")
		if w, q, rest := shellWord(s); q && rest == "" && !p.filtered() {
			return w.text, true
		}
		return line, false
	}
	for at := 0; at < len(line); {
		if line[at] == ' ' {
			at++
			continue
		}
		end := len(line)
		rest := line[at:]
		if strings.IndexByte(`'"$`, rest[0]) >= 0 {
			if w, q, behind := shellWord(rest); q && (behind == "" || behind[0] == ' ') {
				if end = len(line) - len(behind); p.At >= at && p.At < end {
					return w.text, true
				}
				at = end
				continue
			}
		}
		if m := blanks.FindStringIndex(rest); m != nil {
			end = at + m[0]
		}
		if p.At >= at && p.At < end {
			if s := line[at:end]; !strings.Contains(s, " ") {
				return s, false
			}
			return "", false
		}
		at = end
	}
	return "", false
}

// filtered tells that ls did not print to the terminal, so that it has put no
// quotes around names.
func (p *Place) filtered() bool {
	all := programs(p.Command)
	return len(all) > 0 && len(all[len(all)-1]) > 1
}

// folder is the one that ls has listed.
func (p *Place) folder(by program, name string) (string, bool) {
	args := by.named("IwT")
	several := len(args) > 1 || by.flag("R") || by.has("--recursive")
	for _, a := range args {
		if strings.ContainsAny(a.loose, "$`") || strings.HasPrefix(a.text, "~") && a.loose == "" {
			return "", false
		}
		several = several || strings.ContainsAny(a.loose, "*?[{")
	}
	if by.flag("d") || by.has("--directory") || len(args) == 0 && !several {
		return ".", true
	}
	if !several {
		if args[0].text == name || strings.TrimRight(args[0].text, "/") == name {
			return ".", true
		}
		return args[0].text, true
	}
	if p.Above != nil {
		for l := range p.Above {
			if m := heading.FindStringSubmatch(strings.TrimRight(l, " ")); m != nil {
				if w, q, rest := shellWord(m[1]); q && rest == "" {
					return w.text, true
				}
				return m[1], true
			}
		}
	}
	if len(args) == 0 {
		return ".", true
	}
	// The files among the arguments come first and have no heading. Nor has a
	// folder if it is the only thing that a pattern stands for.
	for _, a := range args {
		if a.text == name {
			return ".", true
		}
		if ok, err := path.Match(a.text, name); ok && err == nil && a.loose != "" {
			return ".", true
		}
	}
	if len(args) == 1 && !strings.ContainsAny(args[0].loose, "*?[{") { // ls -R of older systems
		return args[0].text, true
	}
	return "", false
}
