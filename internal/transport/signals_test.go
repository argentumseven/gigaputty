//go:build !windows

package transport

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

// Started by a script in the background, Ctrl+C still works in a local terminal.
func TestInterruptAfterABackgroundStart(t *testing.T) {
	if os.Getenv("GP_BACKGROUND") == "" {
		c := exec.Command("sh", "-c", `trap '' INT QUIT HUP; exec "$0" -test.run='^TestInterruptAfterABackgroundStart$'`, os.Args[0])
		c.Env = append(os.Environ(), "GP_BACKGROUND=1")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	HearSignals()
	c := openShellForTest(t)
	defer c.Close()
	fmt.Fprint(c, "PS1='rea''dy '; sh -c 'echo beg''un; exec sleep 20'\r")
	readUntil(t, c, "begun")
	fmt.Fprint(c, "\x03")
	fmt.Fprint(c, "echo aga''in\r")
	readUntil(t, c, "again\r\n") // gives up before the 20 seconds are over
}
