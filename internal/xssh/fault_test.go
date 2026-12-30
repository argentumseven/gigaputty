package ssh

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/fault"
)

// The key exchange runs in a goroutine of its own, where a mistake would end
// the whole program.
func TestFaultEndsOneConnection(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	signer, _ := testKey(t, t.TempDir())
	go func() {
		b, err := l.Accept()
		if err != nil {
			return
		}
		cfg := &ServerConfig{NoClientAuth: true}
		cfg.AddHostKey(signer)
		NewServerConn(b, cfg)
		b.Close()
	}()
	a, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	_, _, _, err = NewClientConn(a, "x", &ClientConfig{HostKeyCallback: func(string, net.Addr, PublicKey) error {
		var none []int
		_ = none[len(a.LocalAddr().String())]
		return nil
	}})
	var e *fault.Error
	if err == nil || !errors.As(err, &e) && !strings.Contains(err.Error(), "something in this program failed at fault_test.go") {
		t.Fatal(err)
	}
}
