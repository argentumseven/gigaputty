//go:build !windows

package transport

import (
	"errors"
	"os"
)

const AdminAction = "Open administrator shell…"

// Use the operating system's interactive authentication inside the PTY.
// There is no password argument, stored command, or privilege change in the GUI.
func AdminShell() (LocalShell, string, error) {
	for _, s := range []LocalShell{
		{"Administrator · sudo", "/usr/bin/sudo", []string{"-i"}},
		{"Administrator · sudo", "/bin/sudo", []string{"-i"}},
		{"Administrator · su", "/usr/bin/su", []string{"-"}},
		{"Administrator · su", "/bin/su", []string{"-"}},
	} {
		if fi, err := os.Stat(s.Command); err == nil && fi.Mode().IsRegular() && fi.Mode()&0111 != 0 {
			return s, "The system will start a root login shell with " + s.Command + " in this tab. Authenticate in the terminal if prompted. Your system policy still applies.", nil
		}
	}
	return LocalShell{}, "", errors.New("no system sudo or su command available")
}
