package app

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// hideWindow keeps a console window from flashing up.
func hideWindow(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

// hasWSL tells whether there is a Linux inside of this Windows.
func hasWSL() bool { _, err := exec.LookPath("wsl.exe"); return err == nil }

// interruptible is for systems where a program can be asked to stop.
func interruptible(*exec.Cmd) (finish func()) { return func() {} }

// wholeTree makes canceling a program also end those that it has started. They
// can only be found while the program is still there.
func wholeTree(c *exec.Cmd) {
	c.Cancel = func() error {
		if dir, err := windows.GetSystemDirectory(); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			k := exec.CommandContext(ctx, filepath.Join(dir, "taskkill.exe"), "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid))
			hideWindow(k)
			k.Run()
		}
		return c.Process.Kill()
	}
}
