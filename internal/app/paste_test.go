package app

import (
	"strings"
	"testing"
	"time"
)

func TestPlainText(t *testing.T) {
	for in, want := range map[string]string{
		"show version\n":                 "show version\n",
		"a\tb\r\nc":                      "a\tb\r\nc",
		"ls\x1b[201~\nrm -rf x":          "ls\nrm -rf x",
		"ls\u009b201~x\x03\x04\x00":      "ls201~x",
		"\x1b]52;c;cm0=\x07ok\x1b":       "ok",
		"\x1b[1;31mred\x1b[0m\x1b(B end": "red end",
		"größe 漢字 👍🏽":                    "größe 漢字 👍🏽",
	} {
		if got := plainText(in); got != want {
			t.Errorf("%q gives %q, want %q", in, got, want)
		}
	}
}

// What was selected in the output of a server must not run as commands
// without being seen.
func TestMacroShowsLinesFromOutside(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	id := connect(t, a, w, shell(t))
	w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw-01# ") })

	a.RunMacro([]string{id}, "one", `echo "<{{selection}}>"\r`, "Gi1/0/1\x1b[201~\r\n")
	w.finished("one")
	w.wait("a single line", func() bool { return strings.Contains(w.text(id), "\r\n<Gi1/0/1>") })
	if q := w.questions(); len(q) != 0 {
		t.Errorf("a single line asks: %v", q)
	}

	w.says("confirm", false)
	a.RunMacro([]string{id}, "no", `{{selection}}\r`, "echo first-$((1+1))\necho second-$((1+1))")
	if j := w.finished("no"); j.State == "done" {
		t.Error("the macro went on after a no")
	}
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(w.text(id), "first-") {
		t.Error("lines ran after a no")
	}

	w.says("confirm", true)
	a.RunMacro([]string{id}, "yes", `{{selection}}\r{{wait 5:second-2}}{{selection}}\r`, "echo first-$((1+1))\necho second-$((1+1))")
	w.finished("yes")
	w.wait("both lines twice", func() bool { return strings.Count(w.text(id), "\r\nsecond-2") == 2 })
	if q := w.questions(); len(q) != 2 {
		t.Errorf("the same text is asked about again: %v", q)
	}
}
