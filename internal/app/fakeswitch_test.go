package app

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// fakeSwitch behaves like the command line of a switch: it repeats what is typed,
// but not the answer to a question for a password.
type fakeSwitch struct {
	enable string // "" = none is needed
	asks   string // the question for it
	log    string // a message of the system right after that

	answers map[string]string // what other commands show

	mu      sync.Mutex
	echoed  []string // lines that everybody can read
	secrets []string // answers that it did not show
}

func (s *fakeSwitch) read() (echoed, secrets []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.echoed), slices.Clone(s.secrets)
}

func (s *fakeSwitch) serve(c io.ReadWriter) {
	in := bufio.NewReader(c)
	say := func(text string) { io.WriteString(c, text) }
	line := func(show bool) (string, bool) {
		var b strings.Builder
		for {
			r, err := in.ReadByte()
			if err != nil {
				return "", false
			}
			switch {
			case r == '\r':
				say("\r\n")
				s.mu.Lock()
				if show {
					s.echoed = append(s.echoed, b.String())
				} else {
					s.secrets = append(s.secrets, b.String())
				}
				s.mu.Unlock()
				return b.String(), true
			case r >= ' ':
				b.WriteByte(r)
				if show {
					c.Write([]byte{r})
				}
			}
		}
	}
	prompt := "sw1>"
	for {
		say(prompt)
		l, ok := line(true)
		if !ok {
			return
		}
		switch {
		case l == "enable" && prompt == "sw1>":
			for try := 0; ; try++ {
				if s.enable == "" {
					prompt = "sw1#"
					break
				}
				if try == 3 {
					say("% Bad secrets\r\n\r\n")
					break
				}
				say(s.asks + s.log)
				x, ok := line(false)
				if !ok {
					return
				}
				s.mu.Lock()
				good := x == s.enable
				s.mu.Unlock()
				if good {
					prompt = "sw1#"
					break
				}
			}
		case l == "disable":
			prompt = "sw1>"
		case s.answers[l] != "":
			say(strings.ReplaceAll(s.answers[l], "\n", "\r\n"))
			if strings.HasSuffix(s.answers[l], "? ") {
				line(true)
			}
		case l == "sudo -i":
			say("[sudo] password for netops: ")
			line(false)
		case l == "locked":
			say("Geheimnis: ")
			line(false)
		case l == "who":
			say("Username: ")
			line(true)
		}
	}
}

// ssh is the same behind a server for SSH that takes one password.
func (s *fakeSwitch) ssh(t *testing.T, a *App, password string) model.Session {
	t.Helper()
	if s.asks == "" {
		s.asks = "Password: "
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if string(pw) != password {
			return nil, errors.New("wrong")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					c, r, err := ch.Accept()
					if err != nil {
						return
					}
					go func() {
						for q := range r {
							q.Reply(true, nil)
						}
					}()
					go func() { defer c.Close(); s.serve(c) }()
				}
			}()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	if err := a.hosts.Add(fmt.Sprintf("[127.0.0.1]:%d %s", port, ssh.MarshalAuthorizedKey(signer.PublicKey()))); err != nil {
		t.Fatal(err)
	}
	return model.Session{Name: "sw1", Protocol: model.ProtoSSH, Host: "127.0.0.1", Port: port, SSH: model.SSHOptions{NoAgent: true, NoPublicKey: true}}
}

func (s *fakeSwitch) listen(t *testing.T) model.Session {
	t.Helper()
	if s.asks == "" {
		s.asks = "Password: "
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); s.serve(c) }()
		}
	}()
	return model.Session{Name: "sw1", Protocol: model.ProtoRaw, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port}
}
