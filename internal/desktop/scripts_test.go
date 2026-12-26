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
			session, _ := simulatedSwitch(t, switchConfig{prompts: true})
			p := sit(t)
			terminal := p.launch(session, false)
			p.signIn(terminal)
			p.scripts("")
			p.expect("No scripts yet")
			p.click(lang)
			p.key("A", key.ModShortcut)
			p.write(firstIf(lang == "Python", "#", "//") + " test program\nprint(\"first result\")\n")
			p.click("Run on " + firstTitle(terminal))
			p.wait("first output", func() bool { return p.sees("first result") && p.lastScript.State == "done" })
			p.click("Delete script…")
			p.click("Cancel")
			files, err := p.a.Scripts()
			if err != nil || len(files.Files) != 1 {
				t.Fatal(files, err)
			}
			p.menu("test program")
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
