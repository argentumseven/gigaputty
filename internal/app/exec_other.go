//go:build !windows

package app

import (
	"os/exec"
	"syscall"
)

func hideWindow(*exec.Cmd) {}
func hasWSL() bool         { return false }

// interruptible makes cancelling a program work like Ctrl+C in a terminal,
// which also reaches the programs that it has started. finish removes what is
// left of them.
func interruptible(c *exec.Cmd) (finish func()) {
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGINT) }
	return func() {
		if c.Process != nil {
			syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		}
	}
}
