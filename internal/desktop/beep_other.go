//go:build !windows

package desktop

import (
	"os"
	"os/exec"
	"runtime"
)

// beep plays the sound that the system has for it, with a program that belongs
// to the system. Without one the terminal flashes.
func beep() bool {
	if runtime.GOOS == "darwin" {
		return exec.Command("/usr/bin/osascript", "-e", "beep").Run() == nil
	}
	const sound = "/usr/share/sounds/freedesktop/stereo/bell.oga"
	for _, c := range [][]string{{"/usr/bin/canberra-gtk-play", "-i", "bell"}, {"/usr/bin/pw-play", sound}, {"/usr/bin/paplay", sound}} {
		if _, err := os.Stat(c[0]); err == nil && exec.Command(c[0], c[1:]...).Run() == nil {
			return true
		}
	}
	return false
}
