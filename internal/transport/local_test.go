package transport

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
)

func openShellForTest(t *testing.T) Conn {
	t.Helper()
	l := model.LocalOptions{Command: "/bin/sh"}
	if runtime.GOOS == "windows" {
		l = model.LocalOptions{Command: "cmd.exe", Args: []string{"/q"}}
	}
	o, _ := options(t, model.Session{ID: "l", Protocol: "local", Local: l})
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLocalShell(t *testing.T) {
	c := openShellForTest(t)
	defer c.Close()
	if runtime.GOOS == "windows" {
		fmt.Fprint(c, "mode con & echo rea^dy\r")
		if out := readUntil(t, c, "ready"); !strings.Contains(out, " 100") || !strings.Contains(out, " 30") {
			t.Errorf("size: %q", out)
		}
	} else {
		// The old shell of macOS writes back the size that it has just read when it
		// is about to show its prompt, so the change has to come after that.
		fmt.Fprint(c, "PS1='rea''dy '; stty size; echo $TERM-ok\r")
		if out := readUntil(t, c, "xterm-256color-ok\r\nready "); !strings.Contains(out, "30 100") {
			t.Errorf("size: %q", out)
		}
	}
	if err := c.Resize(77, 21); err != nil {
		t.Error(err)
	}
	if runtime.GOOS == "windows" {
		fmt.Fprint(c, "mode con & echo aga^in\r")
	} else {
		fmt.Fprint(c, "stty size; echo aga''in\r")
	}
	if out := readUntil(t, c, "again"); !strings.Contains(out, "77") {
		t.Errorf("size after a change: %q", out)
	}
}

// ends reads until the connection says that it is over.
func ends(t *testing.T, c Conn) string {
	t.Helper()
	done := make(chan string, 1)
	go func() {
		b, err := io.ReadAll(c)
		if err != nil {
			t.Errorf("the end came as an error: %v", err)
		}
		done <- string(b)
	}()
	select {
	case out := <-done:
		return out
	case <-time.After(20 * time.Second):
		t.Fatal("the end never came")
		return ""
	}
}

// A shell that is left with "exit" ends the connection, with all its output.
func TestLocalShellEndsByItself(t *testing.T) {
	c := openShellForTest(t)
	fmt.Fprint(c, "echo last-words\rexit 3\r")
	if out := ends(t, c); strings.Count(out, "last-words") < 2 {
		t.Errorf("output before the end: %q", out)
	}
	if e, ok := c.(Exiter); !ok || e.ExitStatus() != 3 {
		t.Error("the exit code is lost")
	}
	c.Close()
}

// Closing can come from several sides at once, and twice, while the window is
// still resized and typed into. This must never harm the program.
func TestLocalShellClosedFromAllSides(t *testing.T) {
	n := 40
	if testing.Short() {
		n = 8
	}
	for i := range n {
		c := openShellForTest(t)
		if i%3 == 0 {
			fmt.Fprint(c, "echo r-eady\r")
			readUntil(t, c, "r-eady")
		}
		var wg sync.WaitGroup
		for k := range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				switch {
				case k < 3:
					c.Close()
				case k == 3:
					for j := range 20 {
						c.Resize(80+j, 24)
					}
				case k == 4:
					c.Write([]byte("exit\r"))
				default:
					io.Copy(io.Discard, c)
				}
			}()
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("closing hangs")
		}
		c.Close()
		c.Resize(80, 24)
		c.Write([]byte("x"))
	}
	// Whatever was damaged shows when memory is used again.
	for range 5 {
		c := openShellForTest(t)
		fmt.Fprint(c, "echo st-ill\r")
		readUntil(t, c, "st-ill")
		c.Close()
	}
}

// A flood of output does not keep a shell from being closed.
func TestLocalShellClosedInAFlood(t *testing.T) {
	c := openShellForTest(t)
	if runtime.GOOS == "windows" {
		fmt.Fprint(c, "for /l %i in (0,0,1) do @echo flood flood flood flood\r")
	} else {
		fmt.Fprint(c, "while :; do echo flood flood flood flood; done\r")
	}
	readUntil(t, c, "flood flood flood flood\r\nflood")
	done := make(chan struct{})
	go func() { c.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("closing hangs")
	}
}

// A program that does not care about the hang-up keeps its terminal. The tile
// closes all the same.
func TestLocalShellThatIgnoresTheEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ends such programs itself")
	}
	c := openShellForTest(t)
	fmt.Fprint(c, "trap '' HUP; (trap '' HUP; sleep 4) & echo wait-ing; wait\r")
	readUntil(t, c, "wait-ing\r\n")
	start := time.Now()
	go func() { time.Sleep(100 * time.Millisecond); c.Close() }()
	ends(t, c)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("reading went on for %v", d)
	}
}
