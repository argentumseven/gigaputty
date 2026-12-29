package transport

import (
	"context"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// gate is a jump host that counts who is connected.
type gate struct {
	port int
	now  atomic.Int32
	all  atomic.Int32
}

func startGate(t *testing.T) *gate {
	t.Helper()
	g := &gate{}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(testSigner(t))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	g.port = l.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer nc.Close()
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				g.now.Add(1)
				g.all.Add(1)
				defer g.now.Add(-1)
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					go func() {
						var to struct {
							Host  string
							Port  uint32
							From  string
							FPort uint32
						}
						ssh.Unmarshal(ch.ExtraData(), &to)
						out, err := net.Dial("tcp", net.JoinHostPort(to.Host, strconv.Itoa(int(to.Port))))
						if err != nil {
							ch.Reject(ssh.ConnectionFailed, "no")
							return
						}
						c, r, err := ch.Accept()
						if err != nil {
							out.Close()
							return
						}
						go ssh.DiscardRequests(r)
						var once sync.Once
						end := func() { c.Close(); out.Close() }
						go func() { io.Copy(c, out); once.Do(end) }()
						io.Copy(out, c)
						once.Do(end)
					}()
				}
			}()
		}
	}()
	return g
}

func testSigner(t *testing.T) ssh.Signer {
	t.Helper()
	k, _ := rsaKey(t, 2048)
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// empty waits until nobody is connected to a jump host any more.
func (g *gate) empty(t *testing.T, what string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); g.now.Load() != 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: %d connections to the jump host are left", what, g.now.Load())
		}
	}
}

func through(t *testing.T, port int, gates ...*gate) (*Options, *fakePrompter) {
	o, p := options(t, model.Session{ID: "s", Protocol: "ssh", Host: "127.0.0.1", Port: port, Username: "u"})
	o.Session.SSH.NoPublicKey, o.Session.SSH.NoAgent = true, true
	p.secret = "pw"
	for i := range gates {
		o.Session.SSH.Jump = append(o.Session.SSH.Jump, strconv.Itoa(i))
	}
	o.Lookup = func(ref string) *model.Session {
		i, err := strconv.Atoi(ref)
		if err != nil {
			return nil
		}
		return &model.Session{ID: "gate" + ref, Protocol: "ssh", Host: "127.0.0.1", Port: gates[i].port, Username: "u", SSH: model.SSHOptions{NoAgent: true, NoPublicKey: true}}
	}
	return o, p
}

func oldDevice(t *testing.T) *device {
	return startDevice(t, ssh.ServerConfig{Config: ssh.Config{Ciphers: []string{"aes128-cbc"}, KeyExchanges: []string{"diffie-hellman-group14-sha1"}}}, "pw")
}

// Allowing what an old device needs works through jump hosts as well, over the
// connections that are open already.
func TestWeakThroughJumpHosts(t *testing.T) {
	for n := 1; n <= 2; n++ {
		gates := []*gate{startGate(t), startGate(t)}[:n]
		o, p := through(t, oldDevice(t).port, gates...)
		p.allow = Once
		c, err := Open(context.Background(), o)
		if err != nil {
			t.Fatalf("%d jump hosts: %v", n, err)
		}
		if len(p.weak) != 1 {
			t.Errorf("asked %d times", len(p.weak))
		}
		c.Close()
		for _, g := range gates {
			g.empty(t, "closed")
			if g.all.Load() != 1 {
				t.Errorf("connected %d times to a jump host", g.all.Load())
			}
		}
	}
}

// Whatever goes wrong behind a jump host, its connection does not stay.
func TestJumpHostIsLeft(t *testing.T) {
	g := startGate(t)
	good := func() int { return startDevice(t, ssh.ServerConfig{}, "pw").port }
	first, _ := through(t, good(), g)
	c, err := Open(context.Background(), first)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	known := first.Hosts
	for name, prepare := range map[string]func(o *Options, p *fakePrompter){
		"unreachable": func(o *Options, p *fakePrompter) { o.Session.Port = freePort(t) },
		"refused key": func(o *Options, p *fakePrompter) {
			o.Hosts = known // the jump host is trusted, and nobody else
			p.host = Reject
		},
		"no to weak": func(o *Options, p *fakePrompter) { o.Session.Port = oldDevice(t).port; p.allow = Reject },
		"telnet":     func(o *Options, p *fakePrompter) { o.Session.Protocol, o.Session.Port = model.ProtoTelnet, freePort(t) },
	} {
		before := g.all.Load()
		o, p := through(t, good(), g)
		prepare(o, p)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if c, err := Open(ctx, o); err == nil {
			c.Close()
			t.Errorf("%s: connected", name)
		}
		cancel()
		if g.all.Load() == before {
			t.Errorf("%s: the jump host was not used", name)
		}
		g.empty(t, name)
	}

	// Several connections of one dialer, as FTP has them.
	o, _ := through(t, good(), g)
	d, err := NewDialer(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		c, err := d.Dial(context.Background(), o.Address())
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	if g.now.Load() != 1 {
		t.Error("closing one connection ended the way there")
	}
	d.Close()
	g.empty(t, "dialer")
}
