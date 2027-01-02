package transport

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// leavingPrompter answers about the key when the server has hung up.
type leavingPrompter struct {
	*fakePrompter
	once        sync.Once
	asked, left chan struct{}
}

func (p *leavingPrompter) HostKey(ctx context.Context, q HostKeyQuestion) (Decision, error) {
	p.once.Do(func() { close(p.asked) })
	<-p.left
	return p.fakePrompter.HostKey(ctx, q)
}

// A server does not wait for somebody who looks at the device first. The answer
// counts for the connection after that, and the question comes once.
func TestServerLeavesDuringKeyQuestion(t *testing.T) {
	for _, d := range []Decision{Once, Always} {
		t.Run(string(d), func(t *testing.T) {
			cfg := &ssh.ServerConfig{NoClientAuth: true}
			cfg.AddHostKey(newSigner(t))
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			o, f := options(t, model.Session{Protocol: model.ProtoSSH, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Username: "admin", SSH: model.SSHOptions{NoAgent: true}})
			p := &leavingPrompter{fakePrompter: f, asked: make(chan struct{}), left: make(chan struct{})}
			o.Prompter, f.host = p, d
			var reached atomic.Int32
			go func() {
				for {
					nc, err := l.Accept()
					if err != nil {
						return
					}
					if reached.Add(1) == 1 {
						go func() { <-p.asked; nc.Close(); close(p.left) }()
					}
					go ssh.NewServerConn(nc, cfg)
				}
			}()
			c, err := DialSSH(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			c.Close()
			if len(f.hostKeys) != 1 || reached.Load() != 2 {
				t.Fatalf("asked %d times in %d connections", len(f.hostKeys), reached.Load())
			}
			if want := "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"; f.hostKeys[0].Show != want {
				t.Errorf("shows %q", f.hostKeys[0].Show)
			}
		})
	}
}

// A key that changes again meanwhile is another question, and the server may
// hang up during that one too.
func TestServerLeavesTwice(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	o, f := options(t, model.Session{Protocol: model.ProtoSSH, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Username: "admin", SSH: model.SSHOptions{NoAgent: true}})
	f.host = Always
	keys := []ssh.Signer{newSigner(t), newSigner(t), newSigner(t)}
	leave := make(chan chan bool, 1)
	o.Prompter = answering{f, func() Decision {
		left := make(chan bool)
		leave <- left
		<-left
		return Always
	}}
	var reached atomic.Int32
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			n := int(reached.Add(1)) - 1
			cfg := &ssh.ServerConfig{NoClientAuth: true}
			cfg.AddHostKey(keys[min(n, len(keys)-1)])
			if n < len(keys) {
				go func() { left := <-leave; nc.Close(); close(left) }()
			}
			go ssh.NewServerConn(nc, cfg)
		}
	}()
	c, err := DialSSH(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if n := reached.Load(); n != 4 {
		t.Errorf("%d connections", n)
	}
}

// The saved keys are readable only with the key of the profile. A file that was
// changed from outside is refused instead of taken for an empty list.
func TestReplacedKeyIsSealed(t *testing.T) {
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, vault.Suggest(), true)
	if err != nil {
		t.Fatal(err)
	}
	h := &HostStore{Profile: p, Path: filepath.Join(dir, "known_hosts")}
	o, f := options(t, model.Session{Protocol: model.ProtoSSH, Host: "sw1.example", Port: 22})
	f.host = Always
	old, next := newSigner(t).PublicKey(), newSigner(t).PublicKey()
	for _, k := range []ssh.PublicKey{old, next} {
		if err := h.check(t.Context(), o, "sw1.example:22", k); err != nil {
			t.Fatal(err)
		}
	}
	if q := f.hostKeys[1]; !q.Changed || !slices.Equal(q.Known, reviewedKeys([]ssh.PublicKey{old})) {
		t.Fatalf("asked %+v", q)
	}
	rows, err := h.List()
	if err != nil || len(rows) != 1 || rows[0].SHA256 != fingerprintSHA256(next.Marshal()) {
		t.Fatal(rows, err)
	}
	raw, err := os.ReadFile(h.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []ssh.PublicKey{old, next} {
		if text := strings.Fields(string(ssh.MarshalAuthorizedKey(k)))[1]; bytes.Contains(raw, []byte(text)) || bytes.Contains(raw, k.Marshal()) {
			t.Error("a key is readable in the file")
		}
	}
	if bytes.Contains(raw, []byte("sw1.example")) {
		t.Error("the address is readable in the file")
	}
	raw[len(raw)/2] ^= 1
	if err := os.WriteFile(h.Path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.check(t.Context(), o, "sw1.example:22", next); err == nil || len(f.hostKeys) != 2 {
		t.Errorf("accepts a changed file: %v, asked %d times", err, len(f.hostKeys))
	}
}

// Several tabs can ask about the same server at once. What was decided in one of
// them must not make the same answer in the next one fail.
func TestSameKeyTrustedMeanwhile(t *testing.T) {
	for _, d := range []Decision{Always, Once} {
		for _, changed := range []bool{false, true} {
			h := &HostStore{Path: filepath.Join(t.TempDir(), "known_hosts")}
			o, f := options(t, model.Session{Protocol: model.ProtoSSH, Host: "sw1.example", Port: 22})
			f.host = Always
			if changed {
				if err := h.check(t.Context(), o, "sw1.example:22", newSigner(t).PublicKey()); err != nil {
					t.Fatal(err)
				}
			}
			key, other := newSigner(t).PublicKey(), newSigner(t).PublicKey()
			second := func(d Decision, meanwhile ssh.PublicKey) error {
				p := *o
				p.Prompter = answering{f, func() Decision {
					if err := h.check(t.Context(), o, "sw1.example:22", meanwhile); err != nil {
						t.Fatal(err)
					}
					return d
				}}
				return h.check(t.Context(), &p, "sw1.example:22", key)
			}
			if err := second(d, key); err != nil {
				t.Errorf("%s, changed %v: %v", d, changed, err)
			}
			if rows, err := h.List(); err != nil || len(rows) != 1 || rows[0].SHA256 != fingerprintSHA256(key.Marshal()) {
				t.Errorf("%s, changed %v: %+v, %v", d, changed, rows, err)
			}
			// Another key that was trusted meanwhile still needs a new look.
			key = newSigner(t).PublicKey()
			if err := second(d, other); !errors.Is(err, errTrustChanged) {
				t.Errorf("%s, changed %v: another key: %v", d, changed, err)
			}
		}
	}
}

// One answer does for all tabs that ask about the same key at the same time.
// The others go on, or stop if the key was blocked.
func TestOneAnswerForAllTabs(t *testing.T) {
	const addr = "sw1.example:22"
	for _, d := range []Decision{Always, Once, Revoke, Reject} {
		for _, changed := range []bool{false, true} {
			name := fmt.Sprint(d, ", changed ", changed)
			h := &HostStore{Path: filepath.Join(t.TempDir(), "known_hosts")}
			o, f := options(t, model.Session{Protocol: model.ProtoSSH, Host: "sw1.example", Port: 22})
			f.host = Always
			if changed {
				if err := h.check(t.Context(), o, addr, newSigner(t).PublicKey()); err != nil {
					t.Fatal(err)
				}
			}
			key, other := newSigner(t).PublicKey(), newSigner(t).PublicKey()
			ctx, cancel := context.WithCancel(t.Context())
			asked, ended := make(chan bool, 2), map[bool]chan error{true: make(chan error, 1), false: make(chan error, 1)}
			for same, k := range map[bool]ssh.PublicKey{true: key, false: other} {
				p := *o
				p.Prompter = waitingPrompter{f, asked}
				go func() { ended[same] <- h.check(ctx, &p, addr, k) }()
			}
			<-asked
			<-asked
			p := *o
			p.Prompter = answering{f, func() Decision { return d }}
			first := h.check(t.Context(), &p, addr, key)
			if (first == nil) != (d == Always || d == Once) {
				t.Errorf("%s: %v", name, first)
			}
			if d == Always || d == Revoke {
				if err := <-ended[true]; (err == nil) != (d == Always) || d == Revoke && !errors.Is(err, errKeyRevoked) {
					t.Errorf("%s: the next tab says %v", name, err)
				}
			}
			// What was not decided for good, and another key, still wait.
			time.Sleep(10 * time.Millisecond)
			for same, c := range ended {
				select {
				case err := <-c:
					t.Errorf("%s, same key %v: does not wait any more: %v", name, same, err)
				default:
				}
			}
			cancel()
			if err := <-ended[false]; !errors.Is(err, context.Canceled) {
				t.Errorf("%s: %v", name, err)
			}
			if d == Once || d == Reject {
				<-ended[true]
			}
			if len(h.open) != 0 {
				t.Errorf("%s: %d questions stay", name, len(h.open))
			}
		}
	}
}

// waitingPrompter has nobody in front of it.
type waitingPrompter struct {
	Prompter
	asked chan<- bool
}

func (w waitingPrompter) HostKey(ctx context.Context, _ HostKeyQuestion) (Decision, error) {
	w.asked <- true
	<-ctx.Done()
	return "", ctx.Err()
}

// The old key can stand in the user's own file of OpenSSH, which is never
// written. The new one counts all the same, and the question says what stays.
func TestChangedKeyOfOpenSSH(t *testing.T) {
	const addr = "[192.0.2.7]:2222"
	old, older, next := newSigner(t).PublicKey(), newSigner(t).PublicKey(), newSigner(t).PublicKey()
	for _, c := range []struct {
		name          string
		own, outside  []ssh.PublicKey
		known, stands []ssh.PublicKey
	}{
		{"only there", nil, []ssh.PublicKey{old}, []ssh.PublicKey{old}, []ssh.PublicKey{old}},
		{"in both", []ssh.PublicKey{old}, []ssh.PublicKey{old}, []ssh.PublicKey{old}, []ssh.PublicKey{old}},
		{"another one there", []ssh.PublicKey{old}, []ssh.PublicKey{older}, []ssh.PublicKey{old, older}, []ssh.PublicKey{older}},
		{"two there", nil, []ssh.PublicKey{old, older}, []ssh.PublicKey{old, older}, []ssh.PublicKey{old, older}},
		{"only here", []ssh.PublicKey{old}, nil, []ssh.PublicKey{old}, nil},
	} {
		lines := func(keys []ssh.PublicKey) []byte {
			var b bytes.Buffer
			for _, k := range keys {
				b.WriteString(addr + " " + string(ssh.MarshalAuthorizedKey(k)))
			}
			return b.Bytes()
		}
		dir := t.TempDir()
		h := &HostStore{Path: filepath.Join(dir, "known_hosts"), System: filepath.Join(dir, "openssh")}
		for file, b := range map[string][]byte{h.Path: lines(c.own), h.System: lines(c.outside)} {
			if err := os.WriteFile(file, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		o, f := options(t, model.Session{Protocol: model.ProtoSSH, Host: "192.0.2.7", Port: 2222})
		for _, f.host = range []Decision{Once, Always} {
			if err := h.check(t.Context(), o, addr, next); err != nil {
				t.Errorf("%s, %s: %v", c.name, f.host, err)
			}
		}
		if q := f.hostKeys[0]; !q.Changed || !slices.Equal(q.Known, reviewedKeys(c.known)) || !slices.Equal(q.Outside, reviewedKeys(c.stands)) {
			t.Errorf("%s: asked %+v", c.name, q)
		}
		if rows, err := h.List(); err != nil || len(rows) != 1 || rows[0].SHA256 != fingerprintSHA256(next.Marshal()) {
			t.Errorf("%s: saved %+v, %v", c.name, rows, err)
		}
		if b, err := os.ReadFile(h.System); err != nil || !bytes.Equal(b, lines(c.outside)) {
			t.Errorf("%s: the file of OpenSSH is changed, %v", c.name, err)
		}
		if err := h.check(t.Context(), o, addr, next); err != nil || len(f.hostKeys) != 2 {
			t.Errorf("%s: asks again, %v", c.name, err)
		}
	}
}

type answering struct {
	Prompter
	answer func() Decision
}

func (a answering) HostKey(context.Context, HostKeyQuestion) (Decision, error) {
	return a.answer(), nil
}
