package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScriptDuringBanner(t *testing.T) {
	a, w := open(t)
	s := shell(t)
	rc := s.Local.Args[2]
	f, err := os.OpenFile(rc, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	// The first packet contains only part of a line, then the real prompt arrives.
	_, err = f.WriteString("printf 'Starting'; sleep 0.15; printf ' up\\n'\n")
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	id := connect(t, a, w, s)
	tab, _ := a.tab(id)
	w.wait("banner", func() bool { return tab.stream.Current() != "" })
	path, err := a.SaveScript("startup.js", "print(term.run('echo first-result', null, 2));")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RunScript(id, path, nil); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("startup.js"); j.State != "done" || len(w.prints) != 1 || w.prints[0] != "first-result" {
		t.Fatal(j.State, j.Error, w.prints)
	}
}

func TestDeleteScript(t *testing.T) {
	a, _ := open(t)
	p, err := a.SaveScript("lab/router.PY", "print('ok')")
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "external.py")
	if err := os.WriteFile(other, []byte("pass"), 0600); err != nil {
		t.Fatal(err)
	}
	txt := filepath.Join(a.scriptDir(), "notes.txt")
	if err := os.WriteFile(txt, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{other, txt, "../external.py", "lab", ""} {
		if a.DeleteScript(bad) == nil {
			t.Fatalf("allowed %q", bad)
		}
	}
	link := filepath.Join(a.scriptDir(), "link.py")
	if os.Symlink(other, link) == nil && a.DeleteScript(link) == nil {
		t.Fatal("allowed a link")
	}
	if err := a.DeleteScript(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, keep := range []string{other, txt} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatal(err)
		}
	}
}
