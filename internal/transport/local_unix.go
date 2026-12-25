//go:build !windows

package transport

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type localConn struct {
	*os.File
	cmd  *exec.Cmd
	name string
	once sync.Once
	wait sync.Once
	exit atomic.Int32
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
	started, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(o.Rows), Cols: uint16(o.Cols)})
	if err != nil {
		return nil, err
	}
	f, err := closable(started)
	if err != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
		go cmd.Wait()
		return nil, err
	}
	c := &localConn{File: f, cmd: cmd, name: filepath.Base(name)}
	c.exit.Store(-1)
	return c, nil
}

func (c *localConn) Read(b []byte) (int, error) {
	n, err := c.File.Read(b)
	if err == nil {
		return n, nil
	}
	// Linux reports the end of the last program as an input/output error.
	if errors.Is(err, syscall.EIO) || errors.Is(err, os.ErrClosed) {
		err = io.EOF
	}
	c.reap()
	return n, err
}

// reap waits a moment for the exit code. A program that closed the terminal
// but still runs is not waited for.
func (c *localConn) reap() {
	c.wait.Do(func() {
		done := make(chan struct{})
		go func() {
			c.cmd.Wait()
			c.exit.Store(int32(c.cmd.ProcessState.ExitCode()))
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	})
}

// ExitStatus is the exit code of the program, or -1 while it is not known.
func (c *localConn) ExitStatus() int { return int(c.exit.Load()) }

func (c *localConn) Info() Info { return Info{Protocol: "local", Remote: c.name} }

func (c *localConn) Resize(cols, rows int) error {
	raw, err := c.File.SyscallConn()
	if err != nil {
		return err
	}
	var failed error
	err = raw.Control(func(fd uintptr) {
		failed = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)})
	})
	return errors.Join(err, failed)
}

// closable returns the terminal as a file whose Close also ends a waiting
// Read. The library leaves it in a mode where only the shell can end that.
func closable(f *os.File) (*os.File, error) {
	defer f.Close()
	fd, err := unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, os.NewSyscallError("dup", err)
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		unix.Close(fd)
		return nil, os.NewSyscallError("fcntl", err)
	}
	return os.NewFile(uintptr(fd), f.Name()), nil
}

func (c *localConn) Close() (err error) {
	c.once.Do(func() {
		// Hang up the whole process group, like closing a terminal window does.
		// Not after its end: then the number can belong to someone else.
		if c.exit.Load() < 0 {
			syscall.Kill(-c.cmd.Process.Pid, syscall.SIGHUP)
		}
		err = c.File.Close()
		go c.reap()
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
