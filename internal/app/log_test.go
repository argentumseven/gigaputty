package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Switched on by hand, a log adds to its file or replaces it, as it is set.
func TestLogAddsOrReplaces(t *testing.T) {
	a, w := open(t)
	path := filepath.Join(t.TempDir(), "out.log")
	v := a.settings()
	v.Logging.Path = path
	round := func(id, word string, c LogStart) string {
		t.Helper()
		if p, err := a.StartLog(id, c); err != nil || p != path {
			t.Fatal(p, err)
		}
		a.Input(id, "echo "+word+"$((1+1))\r")
		w.wait(word, func() bool { return strings.Contains(w.text(id), word+"2") })
		a.StopLog(id)
		data, _ := os.ReadFile(path)
		return string(data)
	}
	for _, x := range []struct {
		set   string
		c     LogStart
		stays bool
	}{{"off", LogStart{}, true}, {"on", LogStart{}, false}, {"on", LogStart{Exists: "add"}, true}, {"off", LogStart{Exists: "replace"}, false}} {
		os.Remove(path)
		v.Logging.Overwrite = x.set
		if err := a.SaveSettings(v); err != nil {
			t.Fatal(err)
		}
		id := connect(t, a, w, shell(t))
		round(id, "one", x.c)
		if got := round(id, "two", x.c); strings.Contains(got, "one2") != x.stays || !strings.Contains(got, "two2") {
			t.Errorf("%s %+v: %q", x.set, x.c, got)
		}
		a.CloseTab(id)
	}
}
