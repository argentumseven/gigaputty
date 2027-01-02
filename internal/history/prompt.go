// Package history finds the commands in what a session has shown, with the user
// and the level of the configuration they were given at, and reads the lists of
// commands that devices keep themselves. What it keeps is only in memory.
package history

import (
	"regexp"
	"strings"
)

type kind int

const (
	shell kind = iota + 1
	windows
	cisco // and all that have the same form: name(mode)#
	junos // the level is in the line before: [edit interfaces]
	fortios
	vrp // <name> and [name-GigabitEthernet0/0/1]
	sros
	routeros
	tmsh
)

// prompt is what a device shows when it waits for a command.
type prompt struct {
	kind       kind
	host, user string
	mode       string // as it stands in the prompt
	dir        string
	sign       string // the character at the end
	start      int    // where the command begins, in characters
	command    string
	own        bool // of a form that is not known, but commands were typed behind it
}

var (
	reShell    = regexp.MustCompile(`^(?:\([\w.\- ]+\) ?)?(\[?)([\w.\-\\]+)@([\w.\-]+)(?::(~|~?/[^#$%>]*|\d+|)|[ ]([^\]#$%>]*?))? ?\]?([#$%]) ?(.*)$`)
	reAlpine   = regexp.MustCompile(`^([\w.\-]+):(~(?:/[^\s#$]*)?|/[^\s#$]*)([#$])(?: (.*))?$`) // names only root, by its sign
	reCisco    = regexp.MustCompile(`^(?:RP/\d+/\w+/CPU\d+:)?([\w.\-/@:+]*\w)(?:\(([\w.\-:/ +]+)\))?([#>])\s?(.*)$`)
	reAruba    = regexp.MustCompile(`^\(([\w.\-]+)\) [*^]{0,2}\[[\w/\-]+\] ?(?:\(([^()]+)\) ?)?([#>])\s?(.*)$`)
	reFortinet = regexp.MustCompile(`^([\w.\-]+) (?:\(([^()]+)\) )?([#$]) ?(.*)$`)
	reExtreme  = regexp.MustCompile(`^(?:[*!] ?)*(?:\([^()]*\) ?)?([\w.\-]+)\.\d+ ([#>]) ?(.*)$`)
	reUserView = regexp.MustCompile(`^<([\w.\-]+)>\s?(.*)$`)
	reSysView  = regexp.MustCompile(`^\[[~*]?([^\[\]@ ]+)\]\s?(.*)$`)
	reNokia    = regexp.MustCompile(`^\*?[A-D]:([\w.\-]+)((?:>[\w.\-]+)*)([#$]) ?(.*)$`)
	reNokiaMD  = regexp.MustCompile(`^\*?[A-D]:([\w.\-]+)@([\w.\-]+)([#$]) ?(.*)$`)
	reMikrotik = regexp.MustCompile(`^\[([\w.\-+]+)@([^\]]+)\] (?:<SAFE> ?)?(/?[\w/\- ]*?)(>) ?(.*)$`)
	reF5       = regexp.MustCompile(`^([\w.\-]+)@\(([^()]*)\)(?:\([^()]*\))*\((tmos[^()]*|cfg[^()]*)\)(#) ?(.*)$`)
	reExpert   = regexp.MustCompile(`^\[(Expert)@([\w.\-]+):\d+\](#) ?(.*)$`)
	rePower    = regexp.MustCompile(`^(?:\[([\w.\-]+)\]: )?PS ([^<>|]+)(>) ?(.*)$`)
	reCmd      = regexp.MustCompile(`^(?:([\w.\-\\]+)@([\w.\-]+) )?([A-Za-z]:\\[^<>|]*)(>) ?(.*)$`)

	haState = regexp.MustCompile(`^(?:active|passive|non-functional|suspended|initial|tentative|active-primary|active-secondary)`)
	// Many put the time or the result of the last command before the prompt.
	ahead    = regexp.MustCompile(`^(?:\[?\d{1,2}:\d\d(?::\d\d)?(?: ?[AaPp][Mm])?\]?|\[\d{1,3}\]) ?`)
	question = regexp.MustCompile(`(?i)(?:login|user ?name|password|passcode|passphrase)[^:]{0,40}:\s*$|\?\s*$|[\[(](?:y(?:es)?/n(?:o)?|confirm)[^\])]*[\])]:?\s*$|--\s*more\s*--|\((?:END|more)`)
)

// read tells whether a line has the form of a prompt, with or without a command.
// Text can have it by chance, so more than the form is needed to believe it.
func read(line string) (p prompt, ok bool) {
	if !strings.ContainsAny(line, "#>$%]") || sudo.MatchString(line) { // which a Huawei with that name would show
		return p, false
	}
	if first := ahead.FindString(line); first != "" && reShell.MatchString(line[len(first):]) {
		p, ok = read(line[len(first):])
		p.start += len([]rune(first))
		return p, ok
	}
	rest := func(k kind, sign, command string) (prompt, bool) {
		p.kind, p.sign = k, sign
		p.start = len([]rune(line)) - len([]rune(command))
		p.command = strings.TrimSpace(command)
		return p, true
	}
	switch line[0] {
	case '<':
		if m := reUserView.FindStringSubmatch(line); m != nil {
			p.host = m[1]
			return rest(vrp, ">", m[2])
		}
		return p, false
	case '[':
		if m := reExpert.FindStringSubmatch(line); m != nil {
			p.user, p.host = "root", m[2]
			return rest(shell, m[3], m[4])
		}
		if m := reMikrotik.FindStringSubmatch(line); m != nil {
			p.user, p.host, p.mode = m[1], m[2], strings.TrimSpace(m[3])
			return rest(routeros, m[4], m[5])
		}
		if m := reShell.FindStringSubmatch(line); m != nil && m[1] != "" {
			break
		}
		if m := rePower.FindStringSubmatch(line); m != nil {
			break
		}
		if m := reSysView.FindStringSubmatch(line); m != nil {
			p.host = m[1] // with the view behind it, which only the name tells apart
			return rest(vrp, "]", m[2])
		}
	case '(':
		if m := reAruba.FindStringSubmatch(line); m != nil {
			p.host, p.mode = m[1], strings.Trim(m[2], " ")
			return rest(cisco, m[3], m[4])
		}
	}
	if m := rePower.FindStringSubmatch(line); m != nil {
		p.host, p.dir = m[1], m[2]
		return rest(windows, m[3], m[4])
	}
	if m := reCmd.FindStringSubmatch(line); m != nil {
		p.user, p.host, p.dir = m[1], m[2], m[3]
		return rest(windows, m[4], m[5])
	}
	if m := reF5.FindStringSubmatch(line); m != nil {
		p.user, p.host, p.mode = m[1], m[2], m[3]
		return rest(tmsh, m[4], m[5])
	}
	if m := reNokiaMD.FindStringSubmatch(line); m != nil {
		p.user, p.host = m[1], m[2]
		return rest(sros, m[3], m[4])
	}
	if m := reNokia.FindStringSubmatch(line); m != nil {
		p.host, p.mode = m[1], strings.TrimPrefix(m[2], ">")
		return rest(sros, m[3], m[4])
	}
	if m := reShell.FindStringSubmatch(line); m != nil {
		// A router with "user@host#" has no folder, and its commands stand behind a blank as well.
		bare := m[4] == "" && m[5] == "" && m[1] == "" && !strings.Contains(line[:len(line)-len(m[7])], ":")
		if !bare || m[6] != "#" {
			p.user, p.host, p.dir = m[2], m[3], strings.TrimSpace(m[4]+m[5])
			return rest(shell, m[6], m[7])
		}
	}
	if m := reAlpine.FindStringSubmatch(line); m != nil {
		if p.host, p.dir = m[1], m[2]; m[3] == "#" {
			p.user = "root"
		}
		return rest(shell, m[3], m[4])
	}
	if m := reExtreme.FindStringSubmatch(line); m != nil {
		p.host = m[1]
		return rest(cisco, m[2], m[3])
	}
	if m := reCisco.FindStringSubmatch(line); m != nil {
		p.host, p.mode = m[1], m[2]
		if user, host, ok := strings.Cut(p.host, "@"); ok {
			p.user, p.host = user, host
			if haState.MatchString(p.mode) {
				p.mode = ""
			}
			return rest(junos, m[3], m[4])
		}
		return rest(cisco, m[3], m[4])
	}
	if m := reFortinet.FindStringSubmatch(line); m != nil {
		p.host, p.mode = m[1], m[2]
		return rest(fortios, m[3], m[4])
	}
	return p, false
}

// IsPrompt tells whether a device waits for a command: the line is a prompt with
// nothing behind it.
func IsPrompt(line string) bool {
	line = strings.TrimRight(line, " ")
	if line == "" || question.MatchString(line) {
		return false
	}
	p, ok := read(line)
	if !ok {
		p, ok = read(line + " ")
	}
	return ok && p.command == ""
}

// HostOf is the name that a device has in its prompt, or empty when the line is
// none, or has more in it than the name.
func HostOf(line string) string {
	if !IsPrompt(line) {
		return ""
	}
	p, ok := read(line)
	if !ok {
		p, _ = read(strings.TrimRight(line, " ") + " ")
	}
	if p.kind == vrp && p.sign == "]" { // with the view behind it
		return ""
	}
	return p.host
}

// Asks tells whether the line is a question that Enter would answer.
func Asks(line string) bool { return question.MatchString(strings.TrimRight(line, " ")) }

var (
	secretWord = regexp.MustCompile(`(?i)passwor[dt]|pass ?phrase|pass ?code|\bpasswd\b|kennwort|contraseñ?a|mot de passe|\bsenha\b|palavra-passe|wachtwoord|lösenord|adgangskode|\bpassord\b|salasana|has[łl]o\b|\bheslo\b|jelsz[óo]|\bparol[aăe]?\b|пароль|密码|密碼|口令|パスワード|비밀번호|암호|\bpin\b|\bsecret\b|(?:verification|security|access|authentication|one[- ]time|token|login) code|\btoken\b`)
	// secretEnd is how such a question ends: with a colon, or a question mark right after the word.
	secretEnd = regexp.MustCompile(`[:：]$|(?i:passwor[dt]|pass ?code|\bpin) ?\?$`)
	// readable are questions of a setup dialog, which shows the answers.
	readable = regexp.MustCompile(`(?i)^\s*enter (?:enable (?:secret|password)|virtual terminal password)\b`)
	sudo     = regexp.MustCompile(`^\[sudo[^\]]*\] `)
)

// AsksSecret tells whether a device asks for a password on this line. It does not
// show the answer then, but it shows what is typed anywhere else. So a command
// with one of the words in it is no such question.
func AsksSecret(line string) bool {
	line = strings.TrimRight(line, " ")
	if !secretEnd.MatchString(line) || !secretWord.MatchString(line) || readable.MatchString(line) {
		return false
	}
	if sudo.MatchString(line) {
		return true
	}
	_, command := read(line)
	return !command
}

var userWord = regexp.MustCompile(`(?i)(?:^|\s|\()(?:log ?in|user ?name|user|benutzer(?:name)?|usuario|utilisateur|identifiant)(?: as)? ?:$`)

// AsksUser tells whether a device asks for the name of the user, which it shows.
func AsksUser(line string) bool { return userWord.MatchString(strings.TrimRight(line, " ")) }

// AskingForCredentials is deliberately broader than AsksSecret. It may
// suppress history for an unusual prompt, but never authorizes autofill.
func AskingForCredentials(line string) bool {
	line = strings.TrimSpace(line)
	if AsksUser(line) || AsksSecret(line) {
		return true
	}
	return authQuestion.MatchString(line)
}

var authQuestion = regexp.MustCompile(`(?i)(?:^|[ (])(?:log[ -]?in(?: as)?|user[ -]?name|user id|name \([^)]*\)|pass(?:word|phrase|code)|enable secret|pin|otp|(?:mfa|2fa|verification|access|token|security) code)(?: (?:for|to) [^:\r\n]{1,120})?\s*[:：>#?]$`)
