package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
)

// Prompts that people make tell neither the user nor the server. What was typed
// behind them does: here with a shell whose su, sudo and ssh only change them.
func TestMenuBehindAnyPrompt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs the shell of a Unix system")
	}
	const list = `docker ps`
	const setup = `docker() { [ "$1" = ps ] && echo '` + running + `'; }; ` +
		`to() { old="$PS1"; PS1="$1"; }; su() { to "${SU-root@web:~# }"; }; sudo() { to "${SU-root@web:~# }"; }; ` +
		`ssh() { [ $# = 1 ] && to "$AWAY"; }; exit() { PS1="$old"; }; bye() { PS1="$old"; echo "$1"; }; `
	file := filepath.Join(t.TempDir(), "setup")
	for _, tc := range []struct {
		name, vars, prompt string
		typed              []string
		want               string
	}{
		{"su -", "", "❯ ", []string{"su -", list}, "[{su root true}]"},
		{"zsh", "", "web% ", []string{"sudo -i", list}, "[{sudo root true}]"},
		{"dash", "", "$ ", []string{"ls /", "su", list}, "[{su root false}]"},
		{"with a clock", "", "[12:34:56] ops@web:~$ ", []string{"su -", list}, "[{su root true}]"},
		{"cleared", "", "❯ ", []string{"su -", "clear", list}, "[{su root true}]"},
		{"nobody else", "", "❯ ", []string{list}, "maybe [{ root false}]"},
		{"the same prompt as root", "SU='❯ '", "❯ ", []string{"su - deploy", list}, "maybe [{su deploy true}]"},
		{"and back", "SU='❯ '", "❯ ", []string{"su -", "exit", list}, "maybe [{ root false}]"},
		{"a script", "", "❯ ", []string{"to 'root@web:~# '", list}, "elsewhere"},
		{"another server", "AWAY='root@db:~# '", "❯ ", []string{"ssh db", list}, "elsewhere"},
		{"another server with the same prompt", "AWAY='❯ '", "❯ ", []string{"ssh db", list}, "elsewhere"},
		{"and root there", "AWAY='❯ '", "❯ ", []string{"ssh db", "su -", list}, "elsewhere"},
		{"one behind a name", "AWAY='❯ '", "ops@web:~$ ", []string{"ssh db", list}, "elsewhere"},
		{"back from there", "AWAY='❯ '", "❯ ", []string{"ssh db", "exit", "su -", list}, "[{su root true}]"},
		{"closed", "AWAY='❯ '", "❯ ", []string{"ssh db", "bye 'Connection to db closed.'", "su -", list}, "[{su root true}]"},
		{"a file with exit", "AWAY='❯ '", "❯ ", []string{"ssh db", "echo exit", list}, "elsewhere"},
		{"one command there", "", "❯ ", []string{"ssh db uptime", "su -", list}, "[{su root true}]"},
	} {
		p := sit(t)
		if err := os.WriteFile(file, []byte(setup+"\n"+tc.vars+"\nPS1='"+tc.prompt+"'\nclear\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		s := p.launch(model.Session{Name: "here", Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "bash", Args: []string{"--noprofile", "--norc"}}}, false)
		p.wait("the shell", func() bool { return s.info.State == "open" && s.rows > 8 && strings.TrimSpace(s.all()) != "" })
		last := func() string {
			line, _, _, _ := s.joined(s.vt.CursorPosition().Y, s.wraps)
			return strings.TrimRight(line, " ")
		}
		p.types(". " + file)
		p.key("⏎", 0)
		p.wait("the prompt", func() bool { return last() == strings.TrimRight(tc.prompt, " ") })
		s.marks, s.home, s.settled, s.as, s.away, s.prompt = nil, shellPlace{}, false, nil, 0, "" // as after the sign-in
		s.info.Session.Protocol, s.info.Session.Username = model.ProtoSSH, "ops"
		for _, command := range tc.typed {
			at, y := last(), s.vt.CursorPosition().Y
			p.types(command)
			p.wait(command, func() bool { return strings.HasSuffix(last(), command) })
			p.key("⏎", 0)
			p.wait("the next prompt", func() bool {
				now := last()
				return now != "" && !strings.HasSuffix(now, command) && (s.vt.CursorPosition().Y != y || now != at)
			})
		}
		x := s.spotAt(p.where(s, "nginx"))
		got := "elsewhere"
		if x.home() {
			c, _ := x.place().Row()
			as, maybe, _ := x.asThere(c)
			got = firstIf(maybe, "maybe ", "") + fmt.Sprint(as)
		}
		if got != tc.want {
			t.Errorf("%s is %s, not %s\n%s", tc.name, got, tc.want, strings.TrimSpace(s.all()))
		}
	}
}
