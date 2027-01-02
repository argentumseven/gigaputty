package pointed

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Way tells what a command does to the shell behind it. A prompt often says
// neither on which computer it is nor whose.
type Way int

const (
	Nowhere Way = iota // most commands
	Stays              // in another shell of the same user
	Becomes            // another user of the same computer
	Leaves             // for another computer or a container
	Returns            // from any of them
)

var (
	// outside have a shell somewhere else as all they do, and inside as one of their commands.
	outside = []string{"ssh", "slogin", "autossh", "mosh", "telnet", "rlogin", "chroot", "arch-chroot", "nsenter", "systemd-nspawn", "wsl"}
	inside  = []string{"docker", "docker-compose", "podman", "nerdctl", "crictl", "kubectl", "oc", "k3s", "microk8s", "lxc", "incus", "virsh", "pct", "qm", "machinectl", "vagrant", "multipass", "minikube", "distrobox", "toolbox", "limactl", "gcloud", "az", "aws", "tsh"}
	enters  = []string{"attach", "shell", "console", "enter", "rsh", "login", "ssh", "terminal", "start-session", "execute-command", "debug"}
	gap     = regexp.MustCompile(`\s{4,}\S`)
	account = regexp.MustCompile(`^[A-Za-z_][\w.\-]*$`)
)

// Leads reads where a command leads, and as whom if it makes another user of
// who gave it. Nothing tells here whether that worked.
func Leads(command string) (Way, Turn) {
	if i := gap.FindStringIndex(command); i != nil { // zsh can have a clock at the right edge
		command = command[:i[0]]
	}
	all := statements.Split(strings.TrimRight(command, "; "), -1)
	words := strings.Fields(all[len(all)-1])
	how := Turn{User: "root"}
	start := 0
	for start < len(words) {
		switch w := path.Base(words[start]); {
		case setting.MatchString(words[start]) || slices.Contains([]string{"exec", "command", "env", "time", "nohup"}, w):
			start++
			continue
		case w == "sshpass":
			return Leaves, Turn{}
		case (w == "sudo" || w == "doas") && how.By == "":
			how = Became(strings.Join(words[start:], " "), ranAs(words[start:], "root"))
			for start++; start < len(words) && strings.HasPrefix(words[start], "-"); start++ {
				if takesValue(words[start]) {
					start++
				}
			}
			if start >= len(words) { // sudo -i and sudo -s
				if slices.ContainsFunc(words, func(s string) bool {
					return s == "--login" || s == "--shell" || len(s) > 1 && s[0] == '-' && s[1] != '-' && strings.ContainsAny(s, "is")
				}) && account.MatchString(how.User) {
					return Becomes, how
				}
				return Nowhere, Turn{}
			}
			continue
		}
		break
	}
	if start >= len(words) {
		return Nowhere, Turn{}
	}
	w, rest := path.Base(words[start]), words[start+1:]
	once := slices.ContainsFunc(rest, func(s string) bool {
		return s == "--command" || len(s) > 1 && s[0] == '-' && s[1] != '-' && strings.Contains(s, "c")
	})
	switch {
	case w == "exit" || w == "logout":
		return Returns, Turn{}
	case w == "su":
		by := Became(strings.Join(words, " "), "root")
		for i := 0; i < len(rest); i++ {
			switch s := rest[i]; {
			case s == "-s" || s == "-g" || s == "-G" || s == "-w":
				i++
			case s != "" && s[0] != '-':
				by.User = s
				i = len(rest)
			}
		}
		if once || !account.MatchString(by.User) {
			return Nowhere, Turn{}
		}
		return Becomes, by
	case slices.Contains(shells, w):
		if once || slices.ContainsFunc(rest, func(s string) bool { return s[0] != '-' }) { // a script
			return Nowhere, Turn{}
		}
		if how.By != "" {
			if !account.MatchString(how.User) {
				return Nowhere, Turn{}
			}
			return Becomes, how
		}
		return Stays, Turn{}
	case w == "source" || w == ".":
		return Stays, Turn{}
	case w == "ssh" || w == "slogin":
		if t, more := behindHost(rest); more && !t {
			return Nowhere, Turn{} // one command there
		}
		return Leaves, Turn{}
	case slices.Contains(outside, w):
		return Leaves, Turn{}
	case slices.Contains(inside, w):
		for i, s := range rest {
			if slices.Contains(enters, s) {
				return Leaves, Turn{}
			}
			if s != "exec" && s != "run" {
				continue
			}
			last := path.Base(rest[len(rest)-1])
			if slices.ContainsFunc(rest[i+1:], func(s string) bool {
				return s == "--tty" || s == "--interactive" || len(s) > 1 && len(s) < 5 && s[0] == '-' && s[1] != '-' && strings.ContainsAny(s, "it")
			}) || slices.Contains(shells, last) {
				return Leaves, Turn{}
			}
			return Nowhere, Turn{}
		}
	}
	return Nowhere, Turn{}
}

// behindHost tells whether ssh gets a command for the other computer, and
// whether that one has a terminal.
func behindHost(rest []string) (tty, more bool) {
	hosts := 0
	for i := 0; i < len(rest); i++ {
		s := rest[i]
		if hosts == 0 && len(s) > 1 && s[0] == '-' {
			tty = tty || strings.Trim(s, "-t") == ""
			if strings.IndexAny(s, "BbcDEeFIiJLlmOopQRSWw") == len(s)-1 {
				i++
			}
			continue
		}
		hosts++
	}
	return tty, hosts > 1
}
