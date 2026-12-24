package ssh1

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Needs PuTTY's test server, see internal/xssh/ext_test.go.
func TestInteropPuTTY(t *testing.T) {
	uppity := os.Getenv("GP_UPPITY")
	if uppity == "" {
		t.Skip("GP_UPPITY not set")
	}
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	os.WriteFile(empty, nil, 0o600)
	host := filepath.Join(dir, "host1")
	out, err := exec.Command(filepath.Join(filepath.Dir(uppity), "puttygen"), "-q", "-t", "rsa1", "-b", "1024", "-O", "private",
		"-o", host, "--new-passphrase", empty, "--random-device", "/dev/urandom").CombinedOutput()
	if err != nil {
		t.Fatalf("puttygen: %s", out)
	}
	userKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	pub := filepath.Join(dir, "user.pub")
	os.WriteFile(pub, fmt.Appendf(nil, "%d %d %s user\n", userKey.N.BitLen(), userKey.E, userKey.N), 0o600)

	for _, ciph := range []string{"3des", "blowfish", "des"} {
		for _, auth := range []string{"password", "publickey"} {
			t.Run(ciph+"/"+auth, func(t *testing.T) {
				l, _ := net.Listen("tcp", "127.0.0.1:0")
				addr := l.Addr().String()
				_, port, _ := net.SplitHostPort(addr)
				l.Close()
				var log bytes.Buffer
				cmd := exec.Command(uppity, "--hostkey", host, "--userkey", pub, "--ssh1-ciphers", ciph, "--verbose", "--listen-once", "--listen", port)
				cmd.Stderr = &log
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() {
					cmd.Process.Kill()
					cmd.Wait()
					if t.Failed() {
						t.Log(log.String())
					}
				}()
				time.Sleep(300 * time.Millisecond)
				conn, err := net.Dial("tcp", addr)
				if err != nil {
					t.Fatal(err)
				}
				conn.SetDeadline(time.Now().Add(15 * time.Second))
				cfg := &Config{User: "root", HostKey: func(*rsa.PublicKey) error { return nil }}
				if auth == "password" {
					cfg.Password = func(int) (string, error) { return "weasel", nil } // uppity's fixed password
				} else {
					cfg.Keys = []*rsa.PrivateKey{userKey}
				}
				c, err := NewClient(conn, cfg)
				if err != nil {
					t.Fatal(err)
				}
				if err := c.Start("cat"); err != nil {
					t.Fatal(err)
				}
				data := bytes.Repeat([]byte("0123456789abcdef"), 4000)
				go func() { c.Write(data); c.CloseWrite() }()
				got, err := io.ReadAll(c)
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("echo mismatch: %d bytes, %v", len(got), err)
				}
				if c.ExitStatus() != 0 {
					t.Errorf("exit status %d", c.ExitStatus())
				}
			})
		}
	}
}
