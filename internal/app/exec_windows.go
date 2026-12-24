package app

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps a console window from flashing up.
func hideWindow(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

// hasWSL tells whether there is a Linux inside of this Windows.
func hasWSL() bool { _, err := exec.LookPath("wsl.exe"); return err == nil }

// interruptible is for systems where a program can be asked to stop.
func interruptible(*exec.Cmd) (finish func()) { return func() {} }
