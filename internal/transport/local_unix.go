//go:build !windows

package transport

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"

	"github.com/creack/pty"
)

type localConn struct {
	*os.File
	cmd  *exec.Cmd
	name string
	once sync.Once
}

func defaultShell() string {
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	if u, err := user.Current(); err == nil {
		if data, err := os.ReadFile("/etc/passwd"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if f := strings.Split(line, ":"); len(f) == 7 && f[2] == u.Uid && f[6] != "" {
					return f[6]
				}
			}
		}
	}
	if runtime.GOOS == "darwin" {
		return "/bin/zsh"
	}
	return "/bin/sh"
}

func openLocal(o *Options) (Conn, error) {
	l := o.Session.Local
	name, args := l.Command, l.Args
	if name == "" {
		name, args = defaultShell(), []string{"-l"}
	}
	cmd := exec.Command(expandHome(name), args...)
	cmd.Dir = expandHome(l.Dir)
	if cmd.Dir == "" {
		cmd.Dir, _ = os.UserHomeDir()
	}
	for _, kv := range os.Environ() {
		// AppImages and similar wrappers leak library paths into the shell.
		if !strings.HasPrefix(kv, "LD_LIBRARY_PATH=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "TERM="+o.termType(), "COLORTERM=truecolor", "TERM_PROGRAM=GigaPuTTY")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(o.Rows), Cols: uint16(o.Cols)})
	if err != nil {
		return nil, err
	}
	return &localConn{File: f, cmd: cmd, name: filepath.Base(name)}, nil
}

func (c *localConn) Info() Info { return Info{Protocol: "local", Remote: c.name} }

func (c *localConn) Resize(cols, rows int) error {
	return pty.Setsize(c.File, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
}

func (c *localConn) Close() (err error) {
	// Once only: afterwards the process ID can belong to someone else.
	c.once.Do(func() {
		// Hang up the whole process group, like closing a terminal window does.
		if c.cmd.Process != nil {
			syscall.Kill(-c.cmd.Process.Pid, syscall.SIGHUP)
		}
		err = c.File.Close()
		go c.cmd.Wait()
	})
	return err
}

// LocalShells lists shells worth offering.
func LocalShells() []LocalShell {
	out := []LocalShell{}
	seen := map[string]bool{}
	add := func(p string) {
		base := filepath.Base(p)
		if _, err := os.Stat(p); err == nil && !seen[base] {
			seen[base] = true
			out = append(out, LocalShell{Name: base, Command: p, Args: []string{"-l"}})
		}
	}
	add(defaultShell())
	if data, err := os.ReadFile("/etc/shells"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "/") {
				add(strings.TrimSpace(line))
			}
		}
	}
	if p, err := exec.LookPath("pwsh"); err == nil {
		out = append(out, LocalShell{Name: "PowerShell", Command: p, Args: []string{"-NoLogo"}})
	}
	return out
}
