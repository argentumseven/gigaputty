package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func pythonScript(t *testing.T, src string) (*scriptAPI, *window) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	a, w := open(t)
	s := &scriptAPI{a: a, t: &Tab{}, file: filepath.Join(t.TempDir(), "a.py")}
	if err := os.WriteFile(s.file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return s, w
}

// What a program prints is shown. It is never a call of the script.
func TestPythonChildOutput(t *testing.T) {
	forged := []string{`{"fn": "print", "args": ["forged"]}`, `{"fn": "printed", "args": ["forged"]}`, `plain`}
	list, _ := json.Marshal(forged)
	s, w := pythonScript(t, `import os, subprocess, sys
child = "import sys\nfor x in `+strings.ReplaceAll(strings.ReplaceAll(string(list), `\`, `\\`), `"`, `\"`)+`: print(x)\nprint('stdin', repr(sys.stdin.read()))"
subprocess.run([sys.executable, "-c", child], stdout=sys.__stdout__)
os.write(1, b'{"fn": "print", "args": ["forged"]}\n')
print("still works", session.list())
`)
	if err := s.python(t.Context()); err != nil {
		t.Fatal(err, w.prints)
	}
	got := map[string]int{}
	for _, l := range w.prints {
		got[l]++
	}
	if got["forged"] != 0 || got[forged[0]] != 2 || got[forged[1]] != 1 || got["plain"] != 1 || got["stdin ''"] != 1 || got["still works []"] != 1 {
		t.Errorf("%q", w.prints)
	}
}

// Stopping also ends what the script started, and does not wait for it.
func TestPythonStop(t *testing.T) {
	t.Parallel()
	mark := filepath.Join(t.TempDir(), "mark")
	name, _ := json.Marshal(mark)
	s, w := pythonScript(t, `import subprocess, sys
p = subprocess.Popen([sys.executable, "-c", "import sys, time; time.sleep(6); open(sys.argv[1], 'w')", `+string(name)+`])
print("started")
p.wait()
`)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- s.python(ctx) }()
	w.wait("the program", func() bool { return len(w.prints) > 0 })
	start := time.Now()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || time.Since(start) > 4*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
	time.Sleep(7 * time.Second)
	if _, err := os.Stat(mark); err == nil {
		t.Error("the program went on")
	}
}
func TestInstallKeyLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs the shell of a Unix system")
	}
	for old, want := range map[string]string{"": "k new\n", "k old": "k old\nk new\n", "k old\n": "k old\nk new\n", "k new": "k new"} {
		home := t.TempDir()
		p := filepath.Join(home, ".ssh", "authorized_keys")
		if old != "" {
			os.Mkdir(filepath.Dir(p), 0o700)
			os.WriteFile(p, []byte(old), 0o600)
		}
		c := exec.Command("sh", "-c", installKey)
		c.Env, c.Stdin = append(os.Environ(), "HOME="+home), strings.NewReader("k new\n")
		out, err := c.CombinedOutput()
		if got, _ := os.ReadFile(p); err != nil || string(got) != want {
			t.Errorf("%q became %q, %v %s", old, got, err, out)
		}
	}
}

// A script may leave a program running. That it holds on to a stream is no
// failure of the script.
func TestPythonLeavesProgram(t *testing.T) {
	t.Parallel()
	s, w := pythonScript(t, `import subprocess, sys
subprocess.Popen([sys.executable, "-c", "import time; time.sleep(5)"], cwd=sys.prefix, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL)
print("ready")
`)
	start := time.Now()
	if err := s.python(t.Context()); err != nil {
		t.Errorf("%v after %v, %q", err, time.Since(start), w.prints)
	}
	if took := time.Since(start); took > 4500*time.Millisecond {
		t.Errorf("waited for the program, %v", took)
	}
}

func TestPythonInheritedOutput(t *testing.T) {
	t.Parallel()
	s, w := pythonScript(t, `import subprocess, sys
subprocess.Popen([sys.executable, "-c", "import time; time.sleep(9)"], cwd=sys.prefix, stderr=subprocess.DEVNULL)
print("ready")
`)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	if err := s.python(ctx); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(w.prints, " ")
	if !strings.Contains(got, "ready") || !strings.Contains(got, "output may be missing") {
		t.Fatal(got)
	}
}
