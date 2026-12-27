package transport

import (
	"os"
	"os/signal"
	"syscall"
)

// HearSignals is for the start of the program. A script that starts it in the
// background makes it ignore interrupts, and all that it starts itself would do
// the same: no Ctrl+C in a local terminal, no way to stop a playbook gently.
// A signal that is taken and dropped is not passed on like an ignored one.
func HearSignals() {
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGQUIT, syscall.SIGHUP} {
		if signal.Ignored(s) {
			signal.Notify(make(chan os.Signal, 1), s)
		}
	}
}
