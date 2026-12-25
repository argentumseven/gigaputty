// Package sshdtest starts the OpenSSH server of the system for tests.
package sshdtest

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Start runs a server with a configuration on a port of this computer until the
// test ends. It takes another port when somebody else was faster, and returns
// once this very server says that it listens.
func Start(t testing.TB, sshd, conf string) (port int) {
	t.Helper()
	if os.Geteuid() == 0 {
		os.MkdirAll("/run/sshd", 0o755)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "sshd_config")
	if err := os.WriteFile(file, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	last := ""
	for i := range 5 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port = l.Addr().(*net.TCPAddr).Port
		l.Close()
		// Not a pipe, which the processes of open connections would keep open.
		log := filepath.Join(dir, fmt.Sprint("log", i))
		out, err := os.Create(log)
		if err != nil {
			t.Fatal(err)
		}
		said := func() string { b, _ := os.ReadFile(log); return string(b) }
		cmd := exec.Command(sshd, "-D", "-e", "-f", file, "-p", fmt.Sprint(port))
		cmd.Stderr = out
		err = cmd.Start()
		out.Close()
		if err != nil {
			t.Fatal(err)
		}
		ended := make(chan struct{})
		go func() { cmd.Wait(); close(ended) }()
		up := false
		for wait := time.Now().Add(20 * time.Second); !up && time.Now().Before(wait); {
			if up = strings.Contains(said(), "Server listening on 127.0.0.1 port "+fmt.Sprint(port)); up {
				break
			}
			select {
			case <-ended:
				wait = time.Time{}
			case <-time.After(10 * time.Millisecond):
			}
		}
		if up {
			t.Cleanup(func() {
				cmd.Process.Kill()
				<-ended
				if t.Failed() {
					t.Logf("sshd: %s", said())
				}
			})
			return port
		}
		cmd.Process.Kill()
		<-ended
		last = said()
	}
	t.Fatalf("sshd did not start: %s", last)
	return 0
}
