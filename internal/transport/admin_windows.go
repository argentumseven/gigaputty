package transport

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const AdminAction = "PowerShell as administrator…"

// AdminShell is a one-shot local action. Keep the profile process at its
// original privilege level. Never elevate a path or arguments from a profile,
// PATH, shell startup file or imported command.
func AdminShell() (LocalShell, string, error) {
	root, err := windows.GetSystemDirectory()
	if err != nil {
		return LocalShell{}, "", err
	}
	ps := filepath.Join(root, "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(ps); err != nil {
		return LocalShell{}, "", err
	}
	s := LocalShell{Name: "Administrator · PowerShell", Command: ps, Args: []string{"-NoLogo", "-NoProfile"}}
	if windows.GetCurrentProcessToken().IsElevated() {
		return s, "GigaPuTTY is already running as administrator. This PowerShell will inherit those rights.", nil
	}
	sudo := filepath.Join(root, "sudo.exe")
	unsupported := errors.New("in-tab elevation needs Sudo for Windows with inline input. On Windows 11 24H2 or later, check Settings → System → Advanced (or For developers) → Enable sudo → Inline. On older systems use a separate administrator terminal")
	if _, err := os.Stat(sudo); err != nil {
		return LocalShell{}, "", unsupported
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, "SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Sudo", registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if mode, _, err := k.GetIntegerValue("Enabled"); err == nil && mode != 3 {
			return LocalShell{}, "", unsupported
		}
	}
	s.Command, s.Args = sudo, append([]string{"--inline", ps}, s.Args...)
	return s, "Windows will request elevation for Windows PowerShell in this tab. Approve the Windows prompt only if you started it. GigaPuTTY stays at its current privilege level.", nil
}
