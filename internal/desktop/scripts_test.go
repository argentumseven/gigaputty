package desktop

import (
	"os/exec"
	"testing"

	"gioui.org/io/key"
)

func TestFirstScriptOutput(t *testing.T) {
	for _, lang := range []string{"Python", "JavaScript"} {
		t.Run(lang, func(t *testing.T) {
			if lang == "Python" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip(err)
				}
			}
			session, _ := simulatedSwitch(t, switchConfig{prompts: true, reply: "Lab switch software 1.0\r\n"})
			p := sit(t)
			terminal := p.launch(session, false)
			p.signIn(terminal)
			p.scripts("")
			p.expect("No scripts yet")
			p.click(lang)
			p.click("Run on " + firstTitle(terminal))
			p.wait("first output", func() bool {
				return p.sees("Lab switch software 1.0") && len(p.prints) > 0 && p.prints[0] == "Lab switch software 1.0" && p.lastScript.State == "done"
			})
			p.expect("Delete script…") // once the list knows the file
			p.click("Delete script…")
			p.click("Cancel")
			files, err := p.a.Scripts()
			if err != nil || len(files.Files) != 1 {
				t.Fatal(files, err)
			}
			p.menu("What this script does")
			p.click("Delete script…")
			p.click("Delete")
			p.expect("No scripts yet")
			files, err = p.a.Scripts()
			if err != nil || len(files.Files) != 0 || p.top().unsaved() {
				t.Fatal(files, err)
			}
		})
	}
}

func TestFirstScriptPrint(t *testing.T) {
	for _, lang := range []string{"Python", "JavaScript"} {
		t.Run(lang, func(t *testing.T) {
			if lang == "Python" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip(err)
				}
			}
			session, _ := simulatedSwitch(t, switchConfig{})
			p := sit(t)
			terminal := p.launch(session, false)
			p.signIn(terminal)
			p.scripts("")
			p.expect("No scripts yet")
			p.click(lang)
			p.key("A", key.ModShortcut)
			if lang == "Python" {
				p.write("import sys\nprint('first result', end='', flush=True)\nprint('diagnostic', file=sys.stderr)\n")
			} else {
				p.write("console.log('first result');")
			}
			p.click("Run on " + firstTitle(terminal))
			p.wait("first print", func() bool { return p.sees("first result") && p.lastScript.State == "done" })
			if lang == "Python" && !p.sees("diagnostic") {
				t.Fatal("lost stderr")
			}
		})
	}
}
