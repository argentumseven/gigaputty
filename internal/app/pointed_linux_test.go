package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// Nothing tells a shell behind su that the connection is gone, so it looks.
func TestWhileConnected(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "log")
	connection := exec.Command("sleep", "60")
	if err := connection.Start(); err != nil {
		t.Fatal(err)
	}
	c := exec.Command("sh", "-c", fmt.Sprintf(whileConnected, `sh -c 'trap "echo hangup >'`+log+`'; exit" HUP; echo ready; while :; do sleep .1; done'`), "sh", strconv.Itoa(connection.Process.Pid))
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	out.Read(make([]byte, 6))
	over := make(chan error, 1)
	go func() { over <- c.Wait() }()
	select {
	case <-over:
		t.Fatal("it ends although the connection is there")
	case <-time.After(6 * time.Second):
	}
	connection.Process.Kill()
	connection.Wait()
	select {
	case <-over:
	case <-time.After(12 * time.Second):
		c.Process.Kill()
		t.Fatal("it stays without a connection")
	}
	if b, _ := os.ReadFile(log); string(b) != "hangup\n" {
		t.Errorf("what it ran was told %q", b)
	}
}
