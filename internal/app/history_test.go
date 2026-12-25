package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
)

// nowhere fails when a secret of a history got to any place that stays.
func nowhere(t *testing.T, a *App, w *window, id, log, secret string) {
	t.Helper()
	tab, _ := a.tab(id)
	if strings.Contains(tab.stream.Tail(20000), secret) {
		t.Error("it is in the lines that scripts and rules see")
	}
	filepath.WalkDir(filepath.Dir(a.hosts.Path), func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) {
				t.Errorf("it is in %s", p)
			}
		}
		return nil
	})
	if b, err := os.ReadFile(log); err != nil || strings.Contains(string(b), secret) {
		t.Errorf("it is in the log: %v", err)
	}
	if tab.held != nil || tab.reader != nil {
		t.Error("it is kept in memory")
	}
}

func TestAskHistory(t *testing.T) {
	a, w := open(t)
	var extra atomic.Value
	extra.Store("x")
	w.reply["secret"] = map[string]any{"value": "pw"}
	id := connect(t, a, w, model.Session{Name: "sw-01", Protocol: "ssh", Host: "127.0.0.1", Port: router(t, &extra), Username: "admin"})
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
	tab, _ := a.tab(id)
	log := filepath.Join(t.TempDir(), "session.log")
	if _, err := a.StartLog(id, LogStart{Path: log, Format: "raw", Exists: "replace"}); err != nil {
		t.Fatal(err)
	}
	a.Input(id, "low\r")
	w.wait("the other prompt", func() bool { return strings.HasSuffix(w.text(id), "sw-01>") })
	before := w.text(id)

	p, err := a.PlanHistory(id)
	if err != nil || p.Why != "" || p.Unsure || p.Line != "sw-01>" {
		t.Fatalf("%+v %v", p, err)
	}
	done := make(chan *DeviceHistory)
	go func() {
		h, err := a.AskHistory(id, "show history", false)
		if err != nil {
			t.Error(err)
		}
		done <- h
	}()
	time.Sleep(700 * time.Millisecond) // it is on its way
	a.Input(id, "typed meanwhile")
	h := <-done
	if h == nil {
		t.Fatal("nothing")
	}
	var got []string
	for _, e := range h.Entries {
		got = append(got, e.Command)
	}
	if g := strings.Join(got, "|"); g != "enable|username lab secret Hunter2|show version|configure terminal" || h.Prompt != "sw-01>" {
		t.Errorf("%s %s", g, h.Prompt)
	}
	w.wait("what was typed meanwhile", func() bool { return strings.HasSuffix(w.text(id), "typed meanwhile") })
	if s := w.text(id); s != before+"typed meanwhile" {
		t.Errorf("the window shows more: %q", strings.TrimPrefix(s, before))
	}
	nowhere(t, a, w, id, log, "Hunter2")

	// Something is on the line now, so nothing is asked.
	if _, err := a.AskHistory(id, "show history", false); err == nil || !strings.Contains(err.Error(), "without Enter") {
		t.Error(err)
	}
	a.Input(id, "\x15")
	w.wait("the line is free", func() bool { tab.mu.Lock(); defer tab.mu.Unlock(); return tab.begun == "" })

	// A question that Enter would answer is left alone.
	a.Input(id, "reload\r")
	w.wait("the question", func() bool { return strings.HasSuffix(w.text(id), "[confirm]") })
	for _, sure := range []bool{false, true} {
		if _, err := a.AskHistory(id, "show history", sure); err == nil || !strings.Contains(err.Error(), "asks something") {
			t.Error(err)
		}
	}
	if p, _ := a.PlanHistory(id); !strings.Contains(p.Why, "asks something") {
		t.Errorf("%+v", p)
	}
	if _, err := a.SaveConfig(id, ConfigPlan{Commands: "show running-config", Path: filepath.Join(t.TempDir(), "x")}); err == nil || !strings.Contains(err.Error(), "asks something") {
		t.Error(err)
	}
	time.Sleep(200 * time.Millisecond)
	if extra.Load() != "x" {
		t.Fatalf("the device was %s", extra.Load())
	}
	a.Input(id, "n")
	w.wait("the prompt again", func() bool { return strings.HasSuffix(w.text(id), "sw-01>") })

	// Refused: the reason is told, the window stays clean.
	before = w.text(id)
	if _, err := a.AskHistory(id, "history 0", false); err == nil || !strings.Contains(err.Error(), "Invalid input") {
		t.Error(err)
	}
	if w.text(id) != before {
		t.Error("the refused command is shown")
	}

	// One without an end is stopped. The log has nothing of it, also not of what still came.
	go func() {
		time.Sleep(1500 * time.Millisecond)
		a.mu.Lock()
		var ids []string
		for id := range a.jobs {
			ids = append(ids, id)
		}
		a.mu.Unlock()
		for _, id := range ids {
			a.StopJob(id)
		}
	}()
	if _, err := a.AskHistory(id, "endless", false); err == nil {
		t.Error("it has no end")
	}
	w.wait("the prompt after the stop", func() bool { return strings.HasSuffix(w.text(id), "sw-01>") && strings.Contains(w.text(id), "Hunter3") })
	w.wait("the log goes on", func() bool { tab.mu.Lock(); defer tab.mu.Unlock(); return tab.veil == seen })
	nowhere(t, a, w, id, log, "Hunter3")
	a.Input(id, "low\r")
	w.wait("a line in the log", func() bool {
		b, _ := os.ReadFile(log)
		return strings.HasSuffix(strings.TrimSpace(string(b)), "low\r\nsw-01>")
	})
}

// A real shell: what was typed in the window, and what the shell has kept.
func TestShellHistory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs bash")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PS1", "ops@web-01:$PWD\\$ ")
	t.Setenv("HISTCONTROL", "ignoreboth")
	os.WriteFile(filepath.Join(home, ".bash_history"), []byte("#1766657472\nmysql -p'Hunter4'\n#1766657500\nls /srv\n"), 0o600)
	os.WriteFile(filepath.Join(home, ".bashrc"), []byte("PS1='ops@web-01:\\w\\$ '\n"), 0o600)
	a, w := open(t)
	id := connect(t, a, w, model.Session{Name: "bash", Protocol: "local", Local: model.LocalOptions{Command: "bash"}})
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "ops@web-01:") })
	log := filepath.Join(t.TempDir(), "session.log")
	if _, err := a.StartLog(id, LogStart{Path: log, Format: "raw", Exists: "replace"}); err != nil {
		t.Fatal(err)
	}
	long := "echo " + strings.Repeat("abcdefghi ", 14) + "end"
	for _, c := range []string{"cd /", long, "echo two"} {
		a.Input(id, c+"\r")
		w.wait(c, func() bool { l, _ := a.Commands(id); return len(l.List) > 0 && l.List[len(l.List)-1].Command == c })
	}
	list, err := a.Commands(id)
	l := list.List
	if err != nil || len(l) != 3 || l[0].User != "ops" || l[2].Dir != "/" || time.Since(time.UnixMilli(l[2].At)) > time.Minute {
		t.Fatalf("%+v %v", l, err)
	}
	h, err := a.AskHistory(id, history.Shell, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range h.Entries {
		got = append(got, e.Command)
	}
	if g := strings.Join(got, "|"); g != "mysql -p'Hunter4'|ls /srv|cd /|"+long+"|echo two" || !strings.HasPrefix(h.Entries[0].When, "20") {
		t.Errorf("%s %+v", g, h.Entries[0])
	}
	if strings.Contains(w.text(id), "Hunter4") || strings.Contains(w.text(id), "ZSH_VERSION") {
		t.Error("the window shows it")
	}
	nowhere(t, a, w, id, log, "Hunter4")
	if l, _ := a.Commands(id); len(l.List) != 3 {
		t.Errorf("the question is among the commands: %+v", l)
	}
	a.Input(id, "vi -u NONE\r")
	w.wait("the whole screen", func() bool {
		p, _ := a.PlanHistory(id)
		return p.Why != "" || strings.Contains(w.text(id), "not found")
	})
}
