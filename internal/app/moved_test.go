package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// slowServer accepts a connection and answers it when it is told to. It keeps
// every password that it is given.
type slowServer struct {
	model.Session
	reached chan struct{}
	answer  chan struct{}

	mu  sync.Mutex
	got []string
}

func (s *slowServer) passwords() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.got)
}

// tunnel connects to what a client wants to reach through the server.
func tunnel(ch ssh.NewChannel) {
	var to struct {
		Host string
		Port uint32
		From string
		At   uint32
	}
	if err := ssh.Unmarshal(ch.ExtraData(), &to); err != nil {
		ch.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	far, err := net.Dial("tcp", net.JoinHostPort(to.Host, itoa(int(to.Port))))
	if err != nil {
		ch.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	defer far.Close()
	c, r, err := ch.Accept()
	if err != nil {
		return
	}
	defer c.Close()
	go ssh.DiscardRequests(r)
	go func() { io.Copy(far, c); far.Close() }()
	io.Copy(c, far)
}

func newSlowServer(t *testing.T, a *App, accepts string) *slowServer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	s := &slowServer{reached: make(chan struct{}, 9), answer: make(chan struct{})}
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		s.mu.Lock()
		s.got = append(s.got, string(pw))
		s.mu.Unlock()
		if string(pw) != accepts {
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
				defer nc.Close()
				s.reached <- struct{}{}
				<-s.answer
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					if ch.ChannelType() == "direct-tcpip" {
						go tunnel(ch)
						continue
					}
					c, r, err := ch.Accept()
					if err != nil {
						return
					}
					go func() {
						for q := range r {
							q.Reply(true, nil)
						}
					}()
					go func() { defer c.Close(); c.Write([]byte("sw1# ")); c.Read(make([]byte, 1)) }()
				}
			}()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	if err := a.hosts.Add("[127.0.0.1]:" + itoa(port) + " " + string(ssh.MarshalAuthorizedKey(signer.PublicKey()))); err != nil {
		t.Fatal(err)
	}
	s.Session = model.Session{Name: "sw1", Protocol: model.ProtoSSH, Host: "127.0.0.1", Port: port, Username: "admin", SSH: model.SSHOptions{NoAgent: true, NoPublicKey: true}}
	return s
}

func saved(t *testing.T, a *App, s model.Session, p Passwords) model.Session {
	t.Helper()
	s, err := a.SaveSession(s, p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A saved password belongs to a session. When the address of that session and
// its password change while it connects, the former server must get neither.
func TestEditWhileConnecting(t *testing.T) {
	const before, after = "for the former", "for the new one"
	none := ""
	edits := map[string]func(t *testing.T, a *App, s model.Session){
		"in this window": func(t *testing.T, a *App, s model.Session) {
			p := after
			saved(t, a, s, Passwords{Login: &p})
		},
		// Nothing tells the connection. It has to look for itself. Without a
		// password it must not ask for the one of the former server either.
		"in another window, and removes the password": func(t *testing.T, a *App, s model.Session) {
			if err := a.vault.Edit(passwordChanges(&s, Passwords{Login: &none}), nil, false, func() error { _, err := a.store.SaveSessions(s); return err }); err != nil {
				t.Fatal(err)
			}
		},
		"in another window": func(t *testing.T, a *App, s model.Session) {
			p := after
			if err := a.vault.Edit(passwordChanges(&s, Passwords{Login: &p}), nil, false, func() error { _, err := a.store.SaveSessions(s); return err }); err != nil {
				t.Fatal(err)
			}
		},
	}
	for where, edit := range edits {
		t.Run(where, func(t *testing.T) {
			a, w := open(t)
			if err := a.vault.Protect("", protection); err != nil {
				t.Fatal(err)
			}
			old, next := newSlowServer(t, a, before), newSlowServer(t, a, after)
			close(next.answer)
			p := before
			s := saved(t, a, old.Session, Passwords{Login: &p})
			tab, err := a.NewTab(s.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.Start(tab.ID, 80, 24); err != nil {
				t.Fatal(err)
			}
			<-old.reached
			s.Port = next.Port
			edit(t, a, s)
			close(old.answer)
			w.wait("the end of the attempt", func() bool { return w.tabs[tab.ID].State == "closed" || w.tabs[tab.ID].State == "open" })
			if got := old.passwords(); len(got) != 0 {
				t.Errorf("the former server got %q", got)
			}
			w.mu.Lock()
			i, asked := w.tabs[tab.ID], strings.Join(w.asked, "\n")
			w.mu.Unlock()
			if i.State != "closed" || !strings.Contains(i.Error, "changed while it was connecting") {
				t.Errorf("%s: %q, %q", i.State, i.Status, i.Error)
			}
			if strings.Contains(asked, "secret") || strings.Contains(asked, "login") {
				t.Errorf("asked for a password of the former server: %s", asked)
			}
			// The next attempt goes to the new address with its password.
			if where != "in this window" {
				a.refresh()
			}
			if strings.Contains(where, "removes") {
				return
			}
			if err := a.Start(tab.ID, 80, 24); err != nil {
				t.Fatal(err)
			}
			w.wait("the new server", func() bool { return w.tabs[tab.ID].State == "open" })
			if got := next.passwords(); !slices.Equal(got, []string{after}) {
				t.Errorf("the new server got %q", got)
			}
			if got := old.passwords(); len(got) != 0 {
				t.Errorf("the former server got %q afterwards", got)
			}
		})
	}
}

// Jump hosts and proxies have passwords of their own, and so has an open
// terminal that is asked for one later.
func TestSavedSecretsStayWithTheirServer(t *testing.T) {
	a, _ := open(t)
	if err := a.vault.Protect("", protection); err != nil {
		t.Fatal(err)
	}
	pw := "secret"
	all := Passwords{Login: &pw, Enable: &pw, Proxy: &pw}
	hop := saved(t, a, model.Session{Name: "hop", Protocol: model.ProtoSSH, Host: "hop.test", Username: "ops"}, all)
	s := saved(t, a, model.Session{Name: "sw", Protocol: model.ProtoSSH, Host: "sw.test", Username: "ops", SSH: model.SSHOptions{Jump: []string{hop.ID}}}, all)
	i, err := a.NewTab(s.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	tab, _ := a.tab(i.ID)
	tab.mu.Lock()
	tab.state = "open"
	tab.mu.Unlock()
	attempt := func() (*transport.Options, *model.Session) {
		o := tab.options(a.ctx)
		return o, o.Lookup(hop.ID)
	}
	reads := func(x transport.Secrets, key string, want bool) {
		t.Helper()
		if _, ok := x.Get(key); ok != want {
			t.Errorf("%s: %v, not %v", key, ok, want)
		}
	}
	o, h := attempt()
	for _, key := range []string{transport.PasswordKey(h), transport.PasswordKey(o.Session), transport.EnableKey(o.Session), transport.ProxyKey(o.Session)} {
		reads(o.Secrets, key, true)
	}
	// What does not say where to connect changes nothing.
	s.Name, s.Notes, s.Terminal.Scrollback = "renamed", "moved to rack 4", 5000
	s = saved(t, a, s, Passwords{})
	reads(o.Secrets, transport.PasswordKey(o.Session), true)

	moved := hop
	moved.Host = "other.test"
	saved(t, a, moved, Passwords{})
	reads(o.Secrets, transport.PasswordKey(h), false)
	saved(t, a, hop, Passwords{})

	for what, edit := range map[string]func(s *model.Session){
		"host":     func(s *model.Session) { s.Host = "other.test" },
		"port":     func(s *model.Session) { s.Port = 2222 },
		"protocol": func(s *model.Session) { s.Protocol = model.ProtoTelnet },
		"user":     func(s *model.Session) { s.Username = "root" },
		"proxy":    func(s *model.Session) { s.Proxy = model.ProxyOptions{Kind: "socks5", Host: "proxy.test"} },
		"jump":     func(s *model.Session) { s.SSH.Jump = nil },
	} {
		t.Run(what, func(t *testing.T) {
			o, _ := attempt()
			x := s
			edit(&x)
			saved(t, a, x, Passwords{})
			for _, secrets := range []transport.Secrets{o.Secrets, tab.tabSecrets()} {
				for _, key := range []string{transport.PasswordKey(&s), transport.EnableKey(&s), transport.ProxyKey(&s)} {
					if _, ok := secrets.Get(key); ok {
						t.Errorf("read %s for the former server", key)
					}
				}
				// What was typed for the former server is not for the new one either.
				if err := secrets.Set(transport.PasswordKey(&s), "typed"); err == nil {
					t.Error("saved a password of the former server")
				}
				secrets.Remember(transport.PasswordKey(&s), "typed")
			}
			if v, _ := a.vault.Get(transport.PasswordKey(&s)); v != pw {
				t.Errorf("the saved password is %q", v)
			}
			saved(t, a, s, Passwords{})
			if _, ok := tab.tabSecrets().Get(transport.EnableKey(&s)); !ok {
				t.Error("nothing is read after it was changed back")
			}
		})
	}
}

// An enable password that is asked for in an open terminal is the same case. The
// user hears why the saved one does not do.
func TestEditedSessionAsksInTerminal(t *testing.T) {
	a, w := open(t)
	if err := a.vault.Protect("", protection); err != nil {
		t.Fatal(err)
	}
	sw := &fakeSwitch{enable: rightPass}
	pw := "for the new one"
	s := saved(t, a, sw.listen(t), Passwords{Enable: &pw})
	id := connect(t, a, w, s)
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
	s.Host = "other.test"
	s = saved(t, a, s, Passwords{})
	w.says("secret", map[string]any{"value": rightPass, "save": true})
	if j := signIn(t, a, id, `enable\r{{enable}}\r`); j.State != "done" {
		t.Fatal(j.Error)
	}
	asked := strings.Join(w.questions(), "\n")
	if !strings.Contains(asked, "edited after it connected") || strings.Contains(asked, `"canSave":true`) {
		t.Errorf("asked %s", asked)
	}
	if v, _ := a.vault.Get(transport.EnableKey(&s)); v != pw {
		t.Errorf("the saved password is %q", v)
	}
}

// Tokens are saved next to an address as well.
func TestTokensStayWithTheirAddress(t *testing.T) {
	a, w := open(t)
	if err := a.vault.Protect("", protection); err != nil {
		t.Fatal(err)
	}
	hits := make(chan string, 9)
	former := server(t, false, func(_ http.ResponseWriter, r *http.Request) { hits <- r.Header.Get("Authorization") })
	first, second := "first", "second"

	r, err := a.SaveRequest(model.Request{Name: "hook", Method: "GET", URL: former, Auth: "bearer"}, &first)
	if err != nil {
		t.Fatal(err)
	}
	before := r
	r.URL = "https://new.test/hook"
	if _, err := a.SaveRequest(r, &second); err != nil {
		t.Fatal(err)
	}
	if _, err := a.send(&before, ""); err == nil || !strings.Contains(err.Error(), "changed meanwhile") {
		t.Errorf("sent to the former address: %v", err)
	}

	c, err := a.SaveConnection(model.Connection{Name: "boxes", Kind: model.ConnNetBox, URL: former}, &first)
	if err != nil {
		t.Fatal(err)
	}
	a.VaultLock()
	w.says("vault", func() any { // the address changes while the vault asks for its passphrase
		if err := a.vault.Unlock(protection.Passphrase); err != nil {
			t.Error(err)
		}
		c.URL = "https://new.test/"
		if _, err := a.SaveConnection(c, &second); err != nil {
			t.Error(err)
		}
		return protection.Passphrase
	})
	if _, err := a.link(a.ctx, c.ID); err == nil || !strings.Contains(err.Error(), "changed meanwhile") {
		t.Errorf("linked with the former address: %v", err)
	}
	select {
	case got := <-hits:
		t.Errorf("the former address got %q", got)
	default:
	}
}
