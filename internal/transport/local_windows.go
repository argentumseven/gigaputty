package transport

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/UserExistsError/conpty"
)

type localConn struct {
	*conpty.ConPty
	name string
}

func openLocal(o *Options) (Conn, error) {
	if !conpty.IsConPtyAvailable() {
		return nil, errors.New("local shells need Windows 10 1809 or newer")
	}
	l := o.Session.Local
	name, args := l.Command, l.Args
	if name == "" {
		sh := LocalShells()[0]
		name, args = sh.Command, sh.Args
	}
	line := syscall.EscapeArg(name)
	for _, a := range args {
		line += " " + syscall.EscapeArg(a)
	}
	dir := expandHome(l.Dir)
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	c, err := conpty.Start(line, conpty.ConPtyDimensions(o.Cols, o.Rows), conpty.ConPtyWorkDir(dir),
		conpty.ConPtyEnv(append(os.Environ(), "TERM_PROGRAM=GigaPuTTY")))
	if err != nil {
		return nil, err
	}
	return &localConn{ConPty: c, name: strings.TrimSuffix(filepath.Base(name), ".exe")}, nil
}

func (c *localConn) Info() Info                  { return Info{Protocol: "local", Remote: c.name} }
func (c *localConn) Resize(cols, rows int) error { return c.ConPty.Resize(cols, rows) }

// LocalShells lists shells worth offering, best first.
func LocalShells() []LocalShell {
	out := []LocalShell{}
	for _, s := range []LocalShell{
		{"PowerShell 7", "pwsh.exe", []string{"-NoLogo"}},
		{"Windows PowerShell", "powershell.exe", []string{"-NoLogo"}},
		{"Command Prompt", "cmd.exe", nil},
		{"WSL", "wsl.exe", []string{"~"}},
	} {
		if p, err := exec.LookPath(s.Command); err == nil {
			s.Command = p
			out = append(out, s)
		}
	}
	for _, p := range []string{`C:\Program Files\Git\bin\bash.exe`} {
		if _, err := os.Stat(p); err == nil {
			out = append(out, LocalShell{"Git Bash", p, []string{"-l", "-i"}})
		}
	}
	if len(out) == 0 {
		out = append(out, LocalShell{Name: "Command Prompt", Command: "cmd.exe"})
	}
	return out
}
