package transport

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/otp"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// device is an SSH server that notes who signs in with what.
type device struct {
	key  ssh.PublicKey
	mu   sync.Mutex
	seen [][2]string
	port int
	end  func(net.Conn, ssh.Channel) // instead of an echo
}

func startDevice(t *testing.T, cfg ssh.ServerConfig, good string) *device {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	d := &device{key: signer.PublicKey()}
	cfg.AddHostKey(signer)
	cfg.PasswordCallback = func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.seen = append(d.seen, [2]string{c.User(), string(pw)})
		if string(pw) != good {
			return nil, errors.New("wrong")
		}
		return nil, nil
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	d.port = l.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, &cfg)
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
					if d.end != nil {
						go d.end(nc, c)
						continue
					}
					go io.Copy(c, c)
				}
			}()
		}
	}()
	return d
}

func (d *device) tried() [][2]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([][2]string(nil), d.seen...)
}

// What was typed for one server must never reach another one.
func TestPasswordsStayWithTheirServer(t *testing.T) {
	a, b := startDevice(t, ssh.ServerConfig{}, "for-a"), startDevice(t, ssh.ServerConfig{}, "for-b")
	o, p := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: a.port, Username: "admin", SSH: model.SSHOptions{NoPublicKey: true}})
	p.secret = "for-a"
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	second := *o
	s := *o.Session
	s.Port = b.port
	second.Session = &s
	p.secret = "for-b"
	if c, err = Open(context.Background(), &second); err != nil {
		t.Fatal(err)
	}
	c.Close()
	for _, x := range b.tried() {
		if x[1] != "for-b" {
			t.Errorf("the second server was given the password of the first: %q", x)
		}
	}
	if len(p.secrets) != 2 {
		t.Errorf("asked %d times", len(p.secrets))
	}
	// The first one is still remembered.
	if c, err = Open(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(p.secrets) != 2 {
		t.Error("asked again for the first server")
	}
}

func quick(t *testing.T, d *device, user string) (*Options, *fakePrompter) {
	o, p := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: d.port, Username: "-", SSH: model.SSHOptions{NoPublicKey: true}})
	o.Session.Username = user
	return o, p
}

// Nobody signs in without a name. Some devices answer that with "Non-assigned
// port!".
func TestNameIsAsked(t *testing.T) {
	d := startDevice(t, ssh.ServerConfig{}, "pw")
	o, p := quick(t, d, "")
	var named []string
	o.Named = func(s *model.Session, name string, save bool) { named = append(named, s.Host, name) }
	p.login = LoginAnswer{Username: " admin ", Password: "pw"}
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if got := d.tried(); len(got) != 1 || got[0] != [2]string{"admin", "pw"} {
		t.Errorf("the server saw %q", got)
	}
	if len(p.logins) != 1 || len(p.hostKeys) != 1 || len(p.secrets) != 0 || !slices.Equal(named, []string{"127.0.0.1", "admin"}) {
		t.Errorf("asked: %d names, %d passwords, named %v", len(p.logins), len(p.secrets), named)
	}
	if v, _ := o.Secrets.Get(PasswordKey(o.Session)); v != "pw" {
		t.Error("the password is not remembered for a reconnect")
	}
	// A wrong password that came with the name is asked for again, once.
	d = startDevice(t, ssh.ServerConfig{}, "right")
	o, p = quick(t, d, "")
	p.login, p.secret = LoginAnswer{Username: "admin", Password: "wrong"}, "right"
	if c, err = Open(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(p.logins) != 1 || len(p.secrets) != 1 || !p.secrets[0].Retry {
		t.Errorf("%d names, passwords %+v", len(p.logins), p.secrets)
	}
	// Whoever cancels is not asked anything else.
	o, p = quick(t, d, "")
	p.cancel = true
	if _, err = Open(context.Background(), o); !errors.Is(err, ErrCanceled) || len(p.logins) != 1 || len(p.secrets) != 0 {
		t.Error("canceled name:", err, len(p.logins), len(p.secrets))
	}
	o, p = quick(t, d, "admin")
	p.cancel = true
	if _, err = Open(context.Background(), o); !errors.Is(err, ErrCanceled) || len(p.secrets) != 1 {
		t.Error("canceled password:", err, len(p.secrets))
	}
}

func TestReasons(t *testing.T) {
	d := startDevice(t, ssh.ServerConfig{MaxAuthTries: 1, ServerVersion: "SSH-2.0-Test-1.25"}, "right")
	o, p := quick(t, d, "admin")
	p.secret = "wrong"
	_, err := Open(context.Background(), o)
	for _, want := range []string{"during the sign-in as admin", "too many authentication failures", "SSH-2.0-Test-1.25"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in: %v", want, err)
		}
	}
	d = startDevice(t, ssh.ServerConfig{}, "right")
	o, p = quick(t, d, "admin")
	p.secret = "wrong"
	if _, err = Open(context.Background(), o); err == nil || !strings.HasPrefix(err.Error(), "127.0.0.1 did not let admin in.") {
		t.Error(err)
	}
	// The words of a device, as they were reported.
	e := explain(ssh.DisconnectError(2, "Non-assigned port!\x1b[2J\u202e"), "10.0.0.1:22", duringSignIn, "admin", "SSH-2.0-Cisco-1.25", nil)
	if s := e.Error(); !strings.Contains(s, "“Non-assigned port!") || strings.ContainsAny(s, "\x1b\u202e") || !strings.Contains(s, "user name is empty") {
		t.Error(s)
	}

	// So does a server that offers to ask something and then asks nothing.
	if s := explain(errors.New("ssh: handshake failed: ssh: unexpected message type 51 (expected 60)"), "10.0.0.1:22", duringSignIn, "admin", "", nil).Error(); s != "10.0.0.1 did not let admin in." {
		t.Error(s)
	}

	port := freePort(t)
	s := *o.Session
	s.Port = port
	o.Session = &s
	if _, err = Open(context.Background(), o); err == nil || !strings.Contains(err.Error(), "refuses connections on port") {
		t.Error(err)
	}
	for text, want := range map[string]string{"HTTP/1.1 400 Bad Request\r\n\r\n": "no SSH server", "": "closed the connection before the sign-in"} {
		l, _ := net.Listen("tcp", "127.0.0.1:0")
		go func() {
			c, err := l.Accept()
			if err == nil {
				bufio.NewReader(c).ReadString('\n') // closing with something unread would drop the text
				io.WriteString(c, text)
				c.Close()
			}
			l.Close()
		}()
		s.Port = l.Addr().(*net.TCPAddr).Port
		if _, err = Open(context.Background(), o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// The exit code comes after the end of the output, sometimes a good deal later.
func TestExitStatus(t *testing.T) {
	code := ssh.Marshal(struct{ N uint32 }{3})
	for name, x := range map[string]struct {
		end  func(net.Conn, ssh.Channel)
		want int
		most time.Duration
	}{
		"later": {func(_ net.Conn, c ssh.Channel) {
			c.CloseWrite()
			time.Sleep(300 * time.Millisecond)
			c.SendRequest("exit-status", false, code)
			c.Close()
		}, 3, time.Second},
		"before": {func(_ net.Conn, c ssh.Channel) {
			c.SendRequest("exit-status", false, code)
			c.CloseWrite()
			c.Close()
		}, 3, time.Second},
		"never":  {func(_ net.Conn, c ssh.Channel) { c.CloseWrite(); c.Close() }, -1, time.Second},
		"silent": {func(_ net.Conn, c ssh.Channel) { c.CloseWrite() }, -1, 4 * time.Second},
		"lost":   {func(n net.Conn, _ ssh.Channel) { n.Close() }, -1, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := startDevice(t, ssh.ServerConfig{}, "right")
			d.end = func(n net.Conn, c ssh.Channel) {
				time.Sleep(100 * time.Millisecond) // the shell is on its way
				x.end(n, c)
			}
			o, p := quick(t, d, "admin")
			p.secret = "right"
			c, err := Open(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			start := time.Now()
			io.Copy(io.Discard, c)
			if got := c.(Exiter).ExitStatus(); got != x.want || time.Since(start) > x.most {
				t.Errorf("%d after %v", got, time.Since(start))
			}
		})
	}
}

// Without a time limit a server may come up later, and Stop still works.
func TestWaitForServer(t *testing.T) {
	port := freePort(t)
	o, p := options(t, model.Session{Protocol: "raw", Host: "127.0.0.1", Port: port})
	o.Settings.ConnectSec = -1
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { _, err := Open(ctx, o); stopped <- err }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case err := <-stopped:
		if !errors.Is(err, ErrCanceled) {
			t.Error(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("it cannot be stopped")
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			defer l.Close()
			if c, err := l.Accept(); err == nil {
				defer c.Close()
				io.WriteString(c, "up again")
				time.Sleep(time.Second)
			}
		}
	}()
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	readUntil(t, c, "up again")
	if !slices.ContainsFunc(p.status, func(s string) bool { return strings.HasPrefix(s, "Waiting for") }) {
		t.Error(p.status)
	}
}

func TestWhichPromptGetsThePassword(t *testing.T) {
	for text, want := range map[string]bool{
		"Password:": true, "password: ": true, "admin@host's password:": true, "Password for admin@fw:": true, "Enter your pass:": true, "(admin@10.0.0.1) Password: ": true,
		"Passcode:": false, "Enter PASSCODE:": false, "One-time password:": false, "One-time password (OATH) for `admin': ": false, "Verification code: ": false, "Token:": false,
		"Enter your password and token:": false, "OTP password:": false, "PIN:": false, "Duo two-factor login for admin\n\nPasscode or option (1-3): ": false, "New PIN password:": false, "Second factor password:": false, "Username:": false,
	} {
		if asksPassword(text) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
}

const secret32 = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

// Password and code, as most servers ask for them.
func TestSecondFactor(t *testing.T) {
	key, _ := otp.Parse(secret32)
	var got []string
	server := func(questions ...string) *device {
		return startDevice(t, ssh.ServerConfig{KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			for _, q := range questions {
				a, err := ask("", "", []string{q}, []bool{strings.Contains(q, "code")})
				if err != nil {
					return nil, err
				}
				got = append(got, a[0])
				now := time.Now()
				if q == "Password:" && a[0] != "pw" || q != "Password:" && a[0] != key.At(now).Text && a[0] != key.At(now.Add(-30*time.Second)).Text {
					return nil, errors.New("wrong")
				}
			}
			return nil, nil
		}}, "never")
	}
	open := func(d *device, change func(*Options, *fakePrompter)) (*fakePrompter, error) {
		o, p := quick(t, d, "admin")
		p.secret = "pw"
		o.Secrets.Set(PasswordKey(o.Session), "pw")
		got = nil
		change(o, p)
		c, err := Open(context.Background(), o)
		if err == nil {
			c.Close()
		}
		return p, err
	}
	// Nothing is stored for the code: the user is asked, and the password does
	// not go into the wrong question.
	p, err := open(server("Passcode:"), func(_ *Options, p *fakePrompter) {
		p.challenge = func(ChallengeQuestion) ([]string, error) { return []string{key.At(time.Now()).Text}, nil }
	})
	if err != nil || len(p.challenges) != 1 || slices.Contains(got, "pw") {
		t.Errorf("%v, asked %d times, the server got %q", err, len(p.challenges), got)
	}
	// A stored secret fills in the code, and the user sends it.
	d := server("Password:", "Verification code:")
	p, err = open(d, func(o *Options, p *fakePrompter) {
		o.Secrets.Set(CodeKey(o.Session), secret32)
		p.challenge = func(q ChallengeQuestion) ([]string, error) { return []string{q.Prompts[0].Value}, nil }
	})
	if err != nil || len(p.challenges) != 1 || len(got) != 2 || p.challenges[0].Prompts[0].Until < time.Now().Unix() {
		t.Errorf("%v %+v", err, p.challenges)
	}
	first := got[len(got)-1]
	// Or it goes out by itself. A code is not used twice.
	if testing.Short() {
		return
	}
	p, err = open(d, func(o *Options, p *fakePrompter) {
		o.Session.SSH.SendCodes = true
		o.Secrets.Set(CodeKey(o.Session), secret32)
	})
	if err != nil || len(p.challenges) != 0 || len(got) != 2 || got[1] == first {
		t.Errorf("%v, asked %d times, the server got %q after %q", err, len(p.challenges), got, first)
	}
}

// A saved session and a tab of its own on the same server have one secret.
func TestCodeOfTwoSessions(t *testing.T) {
	d := startDevice(t, ssh.ServerConfig{NoClientAuth: true}, "never")
	code := func(id string, limit time.Duration) (otp.Code, bool) {
		o, _ := quick(t, d, "admin")
		o.Session.ID = id
		o.Secrets.Set(CodeKey(o.Session), "MFRGGZDFMZTWQ2LKNNWG23TPOBYXE43U")
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		return (&authenticator{o: o, ctx: ctx}).code()
	}
	first, ok := code("saved", time.Minute)
	if !ok {
		t.Fatal("there is no code")
	}
	if next, ok := code("", 50*time.Millisecond); ok && next.Slot == first.Slot {
		t.Error("the code is used twice")
	}
}

// signCertificate makes a certificate file for a public key file.
func signCertificate(t *testing.T, ca ssh.Signer, pubFile, to string, kind uint32, names []string, from, until time.Time) *ssh.Certificate {
	t.Helper()
	pub := readPublic(pubFile)
	c := &ssh.Certificate{Key: pub, CertType: kind, KeyId: "test", ValidPrincipals: names, ValidAfter: uint64(from.Unix()), ValidBefore: uint64(until.Unix()),
		Permissions: ssh.Permissions{Extensions: map[string]string{"permit-pty": ""}}}
	if err := c.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, ssh.MarshalAuthorizedKey(c), 0o600); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCertificates(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	ca, _ := ssh.NewSignerFromKey(k)
	os.WriteFile(filepath.Join(dir, "ca.pub"), ssh.MarshalAuthorizedKey(ca.PublicKey()), 0o600)
	id := filepath.Join(dir, "mine")
	host := filepath.Join(dir, "server")
	for _, f := range []string{id, host} {
		if _, err := GenerateKey(f, "ed25519", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	signCertificate(t, ca, host+".pub", host+"-cert.pub", ssh.HostCert, []string{"127.0.0.1"}, now.Add(-time.Hour), now.Add(time.Hour))
	port, _ := startSSHD(t, fmt.Sprintf("HostKey %s\nHostCertificate %s-cert.pub\nTrustedUserCAKeys %s\nPasswordAuthentication no\nKbdInteractiveAuthentication no", host, host, filepath.Join(dir, "ca.pub")))
	good := filepath.Join(dir, "good.pub")
	signCertificate(t, ca, id+".pub", good, ssh.UserCert, []string{me.Username}, now.Add(-time.Hour), now.Add(time.Hour))

	session := model.Session{ID: "x", Protocol: "ssh", Host: "127.0.0.1", Port: port, SSH: model.SSHOptions{IdentityFiles: []string{id}, Certificates: []string{good}}}
	o, p := options(t, session)
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(p.hostKeys) != 1 || strings.Contains(p.hostKeys[0].KeyType, "cert") {
		t.Errorf("host key question: %+v", p.hostKeys)
	}
	// With the authority trusted for these servers nobody is asked.
	o, p = options(t, session)
	if err := o.Hosts.AddAuthority("127.0.0.*", string(ssh.MarshalAuthorizedKey(ca.PublicKey()))); err != nil {
		t.Fatal(err)
	}
	if c, err = Open(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(p.hostKeys) != 0 || !strings.Contains(c.Info().HostKeyAlgo, "cert") {
		t.Errorf("asked %+v, used %s", p.hostKeys, c.Info().HostKeyAlgo)
	}
	identity := c.Info().SSHHost
	if identity.Source != HostAuthority || identity.SHA256 == c.Info().HostKeySHA256 || identity.SHA256 == ssh.FingerprintSHA256(ca.PublicKey()) {
		t.Fatalf("expected a separate host key for the certificate, got %v", identity)
	}
	if err := o.Hosts.RevokePublic(identity.PublicKey, identity.SHA256, "retired device"); err != nil {
		t.Fatal(err)
	}
	if conn, err := Open(context.Background(), o); err == nil {
		conn.Close()
		t.Fatal("revoked leaf key accepted via trusted CA")
	} else if !errors.Is(err, errKeyRevoked) {
		t.Fatal(err)
	}
	// An authority for other servers does not count here.
	o, p = options(t, session)
	p.host = Once
	o.Hosts.AddAuthority("*.example.com", string(ssh.MarshalAuthorizedKey(ca.PublicKey())))
	if c, err = Open(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(p.hostKeys) != 1 || p.hostKeys[0].Changed {
		t.Errorf("asked %+v", p.hostKeys)
	}
	// Certificates that would fail are left out, and the user hears why.
	for want, x := range map[string]struct {
		kind        uint32
		names       []string
		from, until time.Time
	}{
		"expired on":                 {ssh.UserCert, []string{me.Username}, now.Add(-2 * time.Hour), now.Add(-time.Hour)},
		"not valid before":           {ssh.UserCert, []string{me.Username}, now.Add(time.Hour), now.Add(2 * time.Hour)},
		"it is for somebody":         {ssh.UserCert, []string{"somebody"}, now.Add(-time.Hour), now.Add(time.Hour)},
		"identifies a server, not a": {ssh.HostCert, []string{"127.0.0.1"}, now.Add(-time.Hour), now.Add(time.Hour)},
	} {
		bad := filepath.Join(dir, "bad.pub")
		signCertificate(t, ca, id+".pub", bad, x.kind, x.names, x.from, x.until)
		s := session
		s.SSH.Certificates = []string{bad}
		o, p = options(t, s)
		if _, err := Open(context.Background(), o); err == nil {
			t.Errorf("%s: signed in", want)
		}
		if !slices.ContainsFunc(p.status, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("no %q in %q", want, p.status)
		}
	}
}

// Agreeing to one old algorithm does not open the door to all of them.
func TestWeakIsAllowedOneByOne(t *testing.T) {
	d := startDevice(t, ssh.ServerConfig{Config: ssh.Config{Ciphers: []string{"3des-cbc", "aes128-cbc"}, KeyExchanges: []string{"diffie-hellman-group14-sha1"}}}, "pw")
	o, p := quick(t, d, "admin")
	o.Session.ID, p.secret, p.allow = "s1", "pw", Always
	var kept []string
	o.Allowed = func(_ *model.Session, l []string) { kept = append(kept, l...) }
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	slices.Sort(kept)
	if want := []string{"aes128-cbc", "diffie-hellman-group14-sha1"}; !slices.Equal(kept, want) || len(p.weak) != 1 {
		t.Errorf("kept %q after %d questions", kept, len(p.weak))
	}
	// They are used without a question from now on.
	o, p = quick(t, d, "admin")
	o.Session.SSH.Allow, p.secret, p.allow = kept, "pw", Reject
	if c, err = Open(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	c.Close()
	// "Strong only" means that nobody is asked and nothing else is used.
	for _, preset := range []string{"modern", "custom"} {
		o, p = quick(t, d, "admin")
		o.Session.SSH.Algorithms, o.Session.SSH.Allow, p.secret, p.allow = preset, kept, "pw", Always
		if _, err = Open(context.Background(), o); err == nil || !strings.Contains(err.Error(), "strong encryption only") || len(p.weak) != 0 || len(d.tried()) != 2 {
			t.Errorf("%s: %v, asked %d times", preset, err, len(p.weak))
		}
	}
}

func TestMaintenanceSSH(t *testing.T) {
	cfg := ssh.ServerConfig{}
	cfg.Ciphers = []string{"aes128-cbc"}
	d := startDevice(t, cfg, "pw")
	for _, tc := range []struct {
		name                    string
		maintenance, pin, admin bool
		answer                  Decision
		questions               int
		ok                      bool
	}{
		{"normal", false, true, false, Once, 0, false},
		{"no trust", true, false, false, Once, 0, false},
		{"administrator", true, true, true, Once, 0, false},
		{"decline", true, true, false, Reject, 1, false},
		{"cannot save", true, true, false, Always, 1, false},
		{"allow once", true, true, false, Once, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, p := quick(t, d, "operator")
			o.Maintenance, o.StrongOnly = tc.maintenance, tc.admin
			o.Session.SSH.Algorithms, o.Session.SSH.Allow = "modern", []string{"aes128-cbc"}
			o.Session.ID = "saved"
			p.host, p.secret, p.allow = Reject, "pw", tc.answer
			o.Allowed = func(*model.Session, []string) { t.Error("saved an exception") }
			if tc.pin {
				if err := o.Hosts.remember(sessionAddr(o.Session), d.key, nil); err != nil {
					t.Fatal(err)
				}
			}
			before := len(d.tried())
			c, err := Open(context.Background(), o)
			if err == nil {
				defer c.Close()
				if !slices.Contains(c.Info().Weak, "aes128-cbc") {
					t.Error("missing connection warning")
				}
			}
			if (err == nil) != tc.ok || len(p.weak) != tc.questions || len(p.hostKeys) != 0 {
				t.Fatalf("connection %v, questions %+v, keys %d", err, p.weak, len(p.hostKeys))
			}
			for _, q := range p.weak {
				if q.CanSave || q.Host != sessionAddr(o.Session) || !slices.Equal(q.Offered, []string{"aes128-cbc"}) {
					t.Fatalf("unexpected maintenance offer %+v", q)
				}
			}
			if !tc.ok && len(d.tried()) != before {
				t.Error("attempted credentials before approval")
			}
		})
	}
	modern := startDevice(t, ssh.ServerConfig{}, "pw")
	o, p := quick(t, modern, "operator")
	o.Maintenance, o.Session.SSH.Algorithms, p.secret = true, "modern", "pw"
	if err := o.Hosts.remember(sessionAddr(o.Session), modern.key, nil); err != nil {
		t.Fatal(err)
	}
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if len(p.weak) != 0 || len(c.Info().Weak) != 0 {
		t.Fatal("asked for an unnecessary exception")
	}
}

// The question for a password says why the key did not do. One that was
// accepted as the first of two steps is not called refused.
func TestRefusedKeyIsNamed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")
	if _, err := GenerateKey(path, "ed25519", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, accept := range []bool{false, true} {
		cfg := ssh.ServerConfig{}
		cfg.PublicKeyCallback = func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
			if !accept {
				return nil, errors.New("unknown")
			}
			return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }}}
		}
		d := startDevice(t, cfg, "pw")
		o, p := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: d.port, Username: "admin", SSH: model.SSHOptions{IdentityFiles: []string{path}, NoAgent: true}})
		p.secret = "pw"
		c, err := Open(context.Background(), o)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		if len(p.secrets) != 1 {
			t.Fatalf("asked %d times", len(p.secrets))
		}
		said := strings.Contains(strings.Join(p.secrets[0].Notes, "\n"), "does not accept it for admin")
		if said == accept {
			t.Errorf("accepted %v, but the question says %q", accept, p.secrets[0].Notes)
		}
	}
}

// StrongOnly wins over what a session allows.
func TestStrongOnly(t *testing.T) {
	cfg := ssh.ServerConfig{}
	cfg.KeyExchanges = []string{"diffie-hellman-group14-sha1"}
	d := startDevice(t, cfg, "pw")
	o, p := quick(t, d, "admin")
	o.Session.SSH.Algorithms, p.secret, p.allow = "legacy", "pw", Once
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	o.StrongOnly = true
	if c, err := Open(context.Background(), o); err == nil {
		c.Close()
		t.Error("obsolete encryption is used")
	}
	if len(p.weak) != 0 {
		t.Error("the user is asked about something that is turned off")
	}
}

func TestStrongOnlyTLS(t *testing.T) {
	o, _ := options(t, model.Session{Protocol: "telnets", Host: "h"})
	if c := TLSConfig(t.Context(), o); c.MinVersion < tls.VersionTLS12 || c.CipherSuites != nil {
		t.Error("legacy TLS by default")
	}
	o.Session.Telnet.LegacyTLS = true
	if c := TLSConfig(t.Context(), o); c.MinVersion != tls.VersionTLS10 {
		t.Error("old equipment cannot be reached")
	}
	o.StrongOnly = true
	if c := TLSConfig(t.Context(), o); c.MinVersion < tls.VersionTLS12 || c.CipherSuites != nil {
		t.Error("old TLS is used")
	}
}

func TestSSH1PolicyBeforeCredentials(t *testing.T) {
	o, _ := options(t, model.Session{Protocol: "ssh1", Host: "h"})
	o.SSH1Policy = func() error { return context.Canceled }
	if _, err := Open(t.Context(), o); err != context.Canceled {
		t.Fatal(err)
	}
}
