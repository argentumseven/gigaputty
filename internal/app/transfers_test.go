package app

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
)

// The real programs of the other side, in a shell.
func TestTerminalTransfers(t *testing.T) {
	for _, tool := range []string{"sz", "rz", "sb", "rb", "sx", "rx"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	there, here := t.TempDir(), t.TempDir()
	content := make([]byte, 128*700) // whole blocks, XMODEM does not know the size
	rand.Read(content)
	write := func(p string) string {
		if err := os.WriteFile(p, content, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	same := func(p string) {
		t.Helper()
		if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, content) {
			t.Errorf("%s: %d bytes, %v", p, len(b), err)
		}
	}
	write(filepath.Join(there, "image.bin"))
	os.WriteFile(filepath.Join(here, "image.bin"), []byte("mine"), 0o600)
	own := write(filepath.Join(here, "own.bin"))
	more := write(filepath.Join(here, "more.bin"))
	slow := filepath.Join(here, "up.bin")
	for _, p := range []string{slow, filepath.Join(there, "slow.bin")} {
		os.WriteFile(p, make([]byte, 40<<20), 0o600)
	}
	a, w := open(t)
	// rx asks every ten seconds whether it can begin. On a busy computer the
	// first time can be before the transfer is there.
	w.patience = 6
	w.reply["receive"], w.reply["send"] = here, []string{own, more}
	id := connect(t, a, w, model.Session{Protocol: "local", Local: model.LocalOptions{Command: "sh", Dir: there}})
	prompts := func() int { return strings.Count(w.text(id), "# ") + strings.Count(w.text(id), "$ ") }
	seen := 1
	w.wait("the prompt", func() bool { return prompts() == seen })
	// begin runs a command, and ended waits for the prompt after it.
	begin := func(cmd string, start func() error) {
		t.Helper()
		w.mu.Lock()
		w.jobs = nil
		w.mu.Unlock()
		a.Input(id, cmd+"\r")
		if start != nil {
			if err := start(); err != nil {
				t.Fatal(cmd, err)
			}
		}
	}
	ended := func(cmd string) {
		t.Helper()
		seen++
		w.wait("the prompt after "+cmd, func() bool { return prompts() == seen })
	}
	run := func(cmd, protocol, result string, start func() error) {
		t.Helper()
		begin(cmd, start)
		if j := w.finished(protocol); j.State != "done" || j.Result != result {
			t.Fatalf("%s: %s %q %q", cmd, j.State, j.Error, j.Result)
		}
		ended(cmd)
	}
	run("sz image.bin", "ZMODEM", "Received image (2).bin in "+here, nil)
	same(filepath.Join(here, "image (2).bin"))
	run("rz", "ZMODEM", "Sent 2 files", nil)
	same(filepath.Join(there, "own.bin"))
	same(filepath.Join(there, "more.bin"))
	run("sb image.bin", "YMODEM", "Received image (3).bin in "+here, func() error { return a.ReceiveFiles(id, "ymodem", here) })
	same(filepath.Join(here, "image (3).bin"))
	os.Remove(filepath.Join(there, "own.bin"))
	run("rb", "YMODEM", "Sent own.bin", func() error { return a.SendFiles(id, "ymodem", []string{own}) })
	same(filepath.Join(there, "own.bin"))
	x := filepath.Join(here, "x.bin")
	run("sx image.bin", "XMODEM", "Received "+x, func() error { return a.ReceiveFiles(id, "xmodem", x) })
	same(x)
	run("rx y.bin", "XMODEM", "Sent own.bin", func() error { return a.SendFiles(id, "xmodem", []string{own}) })
	same(filepath.Join(there, "y.bin"))
	// Whoever stops a transfer has the shell again, and not its program.
	for cmd, start := range map[string]func() error{
		"rx z.bin": func() error { return a.SendFiles(id, "xmodem", []string{slow}) }, "rb": func() error { return a.SendFiles(id, "ymodem", []string{slow}) },
		"sx slow.bin": func() error { return a.ReceiveFiles(id, "xmodem", filepath.Join(here, "part.bin")) }, "sb slow.bin": func() error { return a.ReceiveFiles(id, "ymodem", here) },
	} {
		begin(cmd, start)
		job := ""
		w.wait(cmd, func() bool {
			for _, j := range w.jobs {
				if j.Done > 0 && j.State == "running" {
					job = j.ID
				}
			}
			return job != ""
		})
		// Keys and buttons do not end up in the middle of the file.
		a.Input(id, "rubbish\r")
		if tab, _ := a.tab(id); !errors.Is(tab.write("rubbish\r"), errTransfer) {
			t.Error("a text got into the transfer")
		}
		if strings.HasPrefix(cmd, "r") {
			a.StopJob(job)
		} else {
			a.Input(id, "\x03")
		}
		if j := w.finished(""); j.State != "stopped" {
			t.Errorf("%s: %s %s", cmd, j.State, j.Error)
		}
		ended(cmd)
	}
	// Half a file does not look like a whole one.
	for _, p := range []string{"part.bin", "slow.bin"} {
		if _, err := os.Stat(filepath.Join(here, p)); err == nil {
			t.Errorf("%s was left behind", p)
		}
	}
	// The shell got nothing but the commands, and shows its prompt again.
	begin("echo still here", nil)
	ended("echo")
	w.mu.Lock()
	defer w.mu.Unlock()
	if s := w.text(id); !strings.Contains(s, "\nstill here\r\n") || strings.Contains(s, "not found") || strings.Contains(s, "rubbish") || strings.ContainsAny(s, "\x01\x02\x04") {
		t.Errorf("%q", s)
	}
}
