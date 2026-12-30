package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
	// Stay quiet for longer than the idle interval before the real prompt.
	_, err = f.WriteString("printf 'Starting'; sleep 0.4; printf ' up\\n'\n")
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

func TestScriptPrompt(t *testing.T) {
	for _, line := range []string{"sw-01#", "ops@router>", "PS C:\\Tools>", "bash-5.2$", "$", "#", "%"} {
		if !scriptPrompt(line) {
			t.Errorf("missed %q", line)
		}
	}
	for _, line := range []string{"", "Starting", "100%", "Username:", "Password>", "Password:", "PIN#", "--More--", "Are you sure?", "sw-01# show"} {
		if scriptPrompt(line) {
			t.Errorf("accepted %q", line)
		}
	}
}

func TestScriptWaitsForCommandPrompt(t *testing.T) {
	a, w := open(t)
	id := connect(t, a, w, echoes(t))
	tab, _ := a.tab(id)
	api := scriptAPI{a: a, t: tab, prompt: "sw-01#"}
	tab.stream.Write([]byte("Password: "))
	args := []json.RawMessage{json.RawMessage(`"private-command"`), nil, json.RawMessage("0.15")}
	if _, err := api.call(t.Context(), "term.run", args); err == nil || !strings.Contains(err.Error(), "command prompt") {
		t.Fatalf("sent input at a password prompt or returned the wrong error: %v", err)
	}
	if strings.Contains(tab.stream.Tail(2), "private-command") {
		t.Fatal("unexpected command echo")
	}
	// An explicit marker can be supplied for an unusual shell. A timeout
	// after sending must not include the command in the script's output.
	tab.stream.Write([]byte("\r\ncustom ~ "))
	args[1] = json.RawMessage(`[{"text":"custom ~","literal":true}]`)
	if _, err := api.call(t.Context(), "term.run", args); err == nil || !strings.Contains(err.Error(), "did not finish") || strings.Contains(err.Error(), "private-command") {
		t.Fatalf("unexpected timeout message: %v", err)
	}
	w.wait("explicit prompt command", func() bool { return strings.Contains(w.text(id), "got private-command") })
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
