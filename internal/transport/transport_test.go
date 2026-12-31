package transport

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/sshdtest"
)

type fakePrompter struct {
	mu       sync.Mutex
	hostKeys []HostKeyQuestion
	weak     []WeakQuestion
	secrets  []SecretQuestion
	host     Decision
	allow    Decision
	secret   string

	login      LoginAnswer
	logins     []LoginQuestion
	challenge  func(ChallengeQuestion) ([]string, error)
	challenges []ChallengeQuestion
	cancel     bool
	status     []string
}

func (p *fakePrompter) Login(_ context.Context, q LoginQuestion) (LoginAnswer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.logins = append(p.logins, q)
	if p.cancel {
		return LoginAnswer{}, ErrCanceled
	}
	return p.login, nil
}

func (p *fakePrompter) HostKey(_ context.Context, q HostKeyQuestion) (Decision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hostKeys = append(p.hostKeys, q)
	return p.host, nil
}
func (p *fakePrompter) Secret(_ context.Context, q SecretQuestion) (string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.secrets = append(p.secrets, q)
	if p.cancel {
		return "", false, ErrCanceled
	}
	return p.secret, false, nil
}
func (p *fakePrompter) Challenge(_ context.Context, q ChallengeQuestion) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.challenges = append(p.challenges, q)
	if p.challenge == nil {
		return nil, ErrCanceled
	}
	return p.challenge(q)
}
func (p *fakePrompter) Weak(_ context.Context, q WeakQuestion) (Decision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.weak = append(p.weak, q)
	return p.allow, nil
}
func (p *fakePrompter) Status(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = append(p.status, s)
}

type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSecrets) Get(k string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[k]
	return v, ok
}
func (s *memSecrets) Set(k, v string) error { s.Remember(k, v); return nil }
func (s *memSecrets) Remember(k, v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k] = v
}
func (s *memSecrets) Delete(k string) error { return nil }

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func waitPort(t *testing.T, port int) {
	for i := 0; i < 100; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("server did not start")
}

// startSSHD runs an OpenSSH server that accepts the returned key.
func startSSHD(t *testing.T, extra string) (port int, identity string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs the OpenSSH server of a Unix system")
	}
	sshd, err := exec.LookPath("sshd")
	if err != nil {
		t.Skip("sshd not installed")
	}
	dir := t.TempDir()
	identity = filepath.Join(dir, "id")
	if _, err := GenerateKey(identity, "ed25519", "test", ""); err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(dir, "host")
	if _, err := GenerateKey(host, "ed25519", "", ""); err != nil {
		t.Fatal(err)
	}
	conf := fmt.Sprintf("HostKey %s\nAuthorizedKeysFile %s.pub\nStrictModes no\nUsePAM no\nPidFile none\nListenAddress 127.0.0.1\nSubsystem sftp internal-sftp\n%s\n", host, identity, extra)
	return sshdtest.Start(t, sshd, conf), identity
}

func options(t *testing.T, s model.Session) (*Options, *fakePrompter) {
	if s.Username == "" {
		if u, err := user.Current(); err == nil {
			s.Username = u.Username
		}
	}
	settings := model.DefaultSettings()
	p := &fakePrompter{host: Always, allow: Once}
	return &Options{
		Session: &s, Settings: &settings, Cols: 100, Rows: 30, Prompter: p,
		Secrets: &memSecrets{m: map[string]string{}},
		Hosts:   &HostStore{Path: filepath.Join(t.TempDir(), "known_hosts")},
	}, p
}

func readUntil(t *testing.T, r io.Reader, want string) string {
	t.Helper()
	var got strings.Builder
	done := make(chan error, 1)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			got.Write(buf[:n])
			if strings.Contains(got.String(), want) || err != nil {
				done <- err
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %q", want)
	}
	if !strings.Contains(got.String(), want) {
		t.Fatalf("did not see %q in %q", want, got.String())
	}
	return got.String()
}

func TestSSHShell(t *testing.T) {
	port, id := startSSHD(t, "")
	o, p := options(t, model.Session{ID: "s", Protocol: "ssh", Host: "127.0.0.1", Port: port, SSH: model.SSHOptions{IdentityFiles: []string{id}}})
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(c, "stty size; echo done-$((40+2))\r")
	if out := readUntil(t, c, "done-42"); !strings.Contains(out, "30 100") {
		t.Errorf("terminal size not passed: %q", out)
	}
	c.Resize(120, 40)
	fmt.Fprint(c, "stty size; echo again-$((1+1)); exit 7\r")
	readUntil(t, c, "40 120")
	info := c.Info()
	if !info.PostQuantum || len(info.Weak) != 0 {
		t.Errorf("expected a post-quantum, non-weak connection: %+v", info)
	}
	io.Copy(io.Discard, c)
	if st := c.(*SSHConn).ExitStatus(); st != 7 {
		t.Errorf("exit status %d", st)
	}
	c.Close()

	// The key is remembered, so no second question.
	if c, err = Open(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(p.hostKeys) != 1 || p.hostKeys[0].Changed {
		t.Errorf("host key questions: %+v", p.hostKeys)
	}
}

func TestChangedHostKey(t *testing.T) {
	port, id := startSSHD(t, "")
	o, p := options(t, model.Session{ID: "s", Protocol: "ssh", Host: "127.0.0.1", Port: port, SSH: model.SSHOptions{IdentityFiles: []string{id}}})
	other := filepath.Join(t.TempDir(), "other")
	g, _ := GenerateKey(other, "ed25519", "", "")
	os.WriteFile(o.Hosts.Path, fmt.Appendf(nil, "garbage line\n[127.0.0.1]:%d %s\n", port, g.PublicKey), 0o600)
	p.host = Reject
	if _, err := Open(context.Background(), o); err == nil {
		t.Fatal("connected although the changed key was rejected")
	}
	if len(p.hostKeys) != 1 || !p.hostKeys[0].Changed || len(p.hostKeys[0].Known) != 1 {
		t.Fatalf("question: %+v", p.hostKeys)
	}
	p.host = Always
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	list, _ := o.Hosts.List()
	if len(list) != 1 || list[0].SHA256 != p.hostKeys[1].SHA256 {
		t.Errorf("known hosts after replacing: %+v", list)
	}
	if err := o.Hosts.Remove(list[0].Line, list[0].SHA256); err != nil {
		t.Error(err)
	}
	if list, _ = o.Hosts.List(); len(list) != 0 {
		t.Errorf("entry not removed: %+v", list)
	}
}

func TestLegacyFallbackAsksFirst(t *testing.T) {
	port, id := startSSHD(t, "KexAlgorithms diffie-hellman-group1-sha1\nCiphers 3des-cbc\nMACs hmac-md5")
	s := model.Session{ID: "s", Protocol: "ssh", Host: "127.0.0.1", Port: port, SSH: model.SSHOptions{IdentityFiles: []string{id}}}
	o, p := options(t, s)
	p.allow = Reject
	if _, err := Open(context.Background(), o); err == nil {
		t.Fatal("weak algorithms used without consent")
	}
	p.allow = Once
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if len(p.weak) != 2 || len(c.Info().Weak) != 3 {
		t.Errorf("weak questions %+v, in use %v", p.weak, c.Info().Weak)
	}
}

func TestJumpAndForwards(t *testing.T) {
	port, id := startSSHD(t, "")
	port2, id2 := startSSHD(t, "")
	hop := model.Session{ID: "hop", Name: "bastion", Protocol: "ssh", Host: "127.0.0.1", Port: port, SSH: model.SSHOptions{IdentityFiles: []string{id}}}
	o, _ := options(t, model.Session{ID: "s", Protocol: "ssh", Host: "127.0.0.1", Port: port2, SSH: model.SSHOptions{IdentityFiles: []string{id2}, Jump: []string{"hop"}}})
	hop.Username = o.Session.Username
	o.Lookup = func(ref string) *model.Session {
		if ref == "hop" {
			return &hop
		}
		return nil
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello") }))
	defer web.Close()
	_, webPort, _ := net.SplitHostPort(web.Listener.Addr().String())
	var dst int
	fmt.Sscan(webPort, &dst)
	lp, rp, dp := freePort(t), freePort(t), freePort(t)
	o.Session.SSH.Forwards = []model.PortForward{
		{ID: "l", Kind: "local", BindPort: lp, DestHost: "127.0.0.1", DestPort: dst},
		{ID: "r", Kind: "remote", BindPort: rp, DestHost: "127.0.0.1", DestPort: dst},
		{ID: "d", Kind: "dynamic", BindPort: dp},
	}
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	get := func(conn net.Conn, err error) string {
		if err != nil {
			t.Error(err)
			return ""
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(conn, "GET / HTTP/1.0\r\n\r\n")
		b, _ := io.ReadAll(conn)
		return string(b)
	}
	for _, p := range []int{lp, rp} {
		if s := get(net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", p))); !strings.HasSuffix(s, "hello") {
			t.Errorf("forward on %d: %q", p, s)
		}
	}
	for _, kind := range []string{"socks5", "socks4"} {
		d := proxyDialer(model.ProxyOptions{Kind: kind, Host: "127.0.0.1", Port: dp}, "", directDial, nil)
		for _, host := range []string{"127.0.0.1", "localhost"} {
			// Each dial gets its own deadline, independent of earlier HTTP reads.
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			conn, err := d(ctx, net.JoinHostPort(host, webPort))
			cancel()
			if s := get(conn, err); !strings.HasSuffix(s, "hello") {
				t.Errorf("%s via %s: %q", host, kind, s)
			}
		}
	}
	fw := c.(*SSHConn).Client.Forwards
	if l := fw.List(); len(l) != 3 || l[0].Connections != 4 {
		t.Errorf("status: %+v", l)
	}
	open, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", lp))
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	open.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprint(open, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	if _, err := open.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	counted := func() bool {
		return slices.ContainsFunc(fw.List(), func(s ForwardStatus) bool {
			return s.ID == "l" && s.Open == 1 && s.BytesOut == 45 && s.BytesIn > 100
		})
	}
	for i := 0; !counted(); i++ {
		if i == 200 {
			t.Fatalf("an open connection is not counted: %+v", fw.List())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := fw.Stop("l"); err != nil {
		t.Error(err)
	}
	if _, err := io.Copy(io.Discard, open); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Error("a connection outlives its forward")
	}
	if _, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", lp)); err == nil {
		t.Error("stopped forward still listens")
	}
}

func TestTelnet(t *testing.T) {
	telnetd := "/usr/sbin/telnetd"
	if _, err := os.Stat(telnetd); err != nil || runtime.GOOS != "linux" || os.Geteuid() != 0 {
		t.Skip("needs telnetd and root")
	}
	login := filepath.Join(t.TempDir(), "login")
	os.WriteFile(login, []byte("#!/bin/sh\necho READY; stty size; echo term=$TERM; read x; echo got=$x; sleep 1\n"), 0o755)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		f, _ := c.(*net.TCPConn).File()
		cmd := exec.Command(telnetd, "-h", "-E", login)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = f, f, f
		cmd.Run()
		f.Close()
		c.Close()
	}()
	o, _ := options(t, model.Session{ID: "t", Protocol: "telnet", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port})
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	out := readUntil(t, c, "term=")
	if !strings.Contains(out, "30 100") {
		t.Errorf("window size not negotiated: %q", out)
	}
	if !c.(Echoer).RemoteEcho() {
		t.Error("server echo not detected")
	}
	fmt.Fprint(c, "hi there\r")
	readUntil(t, c, "got=hi there")
}

func TestHTTPProxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello") }))
	defer target.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := parseProxyAuth(r); u != "u" || p != "secret" {
			w.WriteHeader(407)
			return
		}
		up, _ := net.Dial("tcp", r.Host)
		c, _, _ := w.(http.Hijacker).Hijack()
		fmt.Fprint(c, "HTTP/1.1 200 OK\r\n\r\n")
		pipe(c, up)
	}))
	defer proxy.Close()
	host, port, _ := net.SplitHostPort(proxy.Listener.Addr().String())
	var pn int
	fmt.Sscan(port, &pn)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	po := model.ProxyOptions{Kind: "http", Host: host, Port: pn, Username: "u"}
	c, err := proxyDialer(po, "secret", directDial, nil)(ctx, target.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "GET / HTTP/1.0\r\n\r\n")
	if b, _ := io.ReadAll(c); !strings.HasSuffix(string(b), "hello") {
		t.Errorf("got %q", b)
	}
	if _, err := proxyDialer(po, "wrong", directDial, nil)(ctx, target.Listener.Addr().String()); err == nil {
		t.Error("wrong proxy password accepted")
	}
}

// The password of an HTTPS proxy is only sent once its certificate is trusted.
func TestHTTPSProxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello") }))
	defer target.Close()
	var asked atomic.Int32
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if u, p, _ := parseProxyAuth(r); u != "u" || p != "secret" {
			w.WriteHeader(407)
			return
		}
		up, _ := net.Dial("tcp", r.Host)
		c, _, _ := w.(http.Hijacker).Hijack()
		fmt.Fprint(c, "HTTP/1.1 200 OK\r\n\r\n")
		pipe(c, up)
	}))
	defer proxy.Close()
	host, port, _ := net.SplitHostPort(proxy.Listener.Addr().String())
	pn, _ := strconv.Atoi(port)
	th, tp, _ := net.SplitHostPort(target.Listener.Addr().String())
	tn, _ := strconv.Atoi(tp)
	s := model.Session{ID: "p", Protocol: model.ProtoRaw, Host: th, Port: tn, Proxy: model.ProxyOptions{Kind: "https", Host: host, Port: pn, Username: "u"}}
	o, p := options(t, s)
	p.secret = "secret"
	o.ClearPassword = func() error { return errors.New("passwords without encryption are turned off") }
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p.host = Decision("")
	if _, err := dialTCP(ctx, o); err == nil || asked.Load() != 0 {
		t.Fatalf("%v, the proxy got %d requests before it was trusted", err, asked.Load())
	}
	p.host = Always
	c, err := dialTCP(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "GET / HTTP/1.0\r\n\r\n")
	if b, _ := io.ReadAll(c); !strings.HasSuffix(string(b), "hello") {
		t.Errorf("got %q", b)
	}
	// Those without encryption get no password where that is turned off.
	for _, kind := range []string{"http", "socks5"} {
		o.Session.Proxy.Kind = kind
		if _, err := dialTCP(ctx, o); err == nil || !strings.Contains(err.Error(), "HTTPS") {
			t.Errorf("%s: %v", kind, err)
		}
	}
	o.Session.Proxy.Username = ""
	if _, err := buildDialer(ctx, o); err != nil {
		t.Errorf("without a password: %v", err)
	}
}

func parseProxyAuth(r *http.Request) (string, string, bool) {
	r2 := &http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}
	return r2.BasicAuth()
}

func TestPPK(t *testing.T) {
	gen := os.Getenv("GP_PUTTYGEN")
	if gen == "" {
		t.Skip("GP_PUTTYGEN not set")
	}
	dir := t.TempDir()
	pass := filepath.Join(dir, "pass")
	os.WriteFile(pass, []byte("hunter2\n"), 0o600)
	empty := filepath.Join(dir, "empty")
	os.WriteFile(empty, nil, 0o600)
	for _, typ := range [][]string{{"rsa", "2048"}, {"dsa", "1024"}, {"ecdsa", "384"}, {"ed25519", "255"}, {"ed448", "448"}} {
		for _, ver := range []string{"2", "3"} {
			for _, pf := range []string{empty, pass} {
				name := typ[0] + "-v" + ver + "-" + filepath.Base(pf)
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					p := filepath.Join(dir, name)
					if out, err := exec.Command(gen, "-q", "-t", typ[0], "-b", typ[1], "-O", "private", "-o", p, "--new-passphrase", pf,
						"--ppk-param", "version="+ver, "--random-device", "/dev/urandom").CombinedOutput(); err != nil {
						t.Fatalf("puttygen: %s", out)
					}
					asked := 0
					s, err := LoadIdentity(p, func(retry bool) (string, error) {
						asked++
						if !retry {
							return "wrong", nil
						}
						return "hunter2", nil
					}, nil)
					if err != nil {
						t.Fatal(err)
					}
					if asked != 0 && pf == empty {
						t.Error("asked for a passphrase of an unencrypted key")
					}
					sig, err := s.Sign(rand.Reader, []byte("data"))
					if err != nil {
						t.Fatal(err)
					}
					if err := s.PublicKey().Verify([]byte("data"), sig); err != nil {
						t.Error(err)
					}
				})
			}
		}
	}
}

// A session without a proxy reaches its first jump host the way that host is
// reached on its own.
func TestJumpHostBehindProxy(t *testing.T) {
	asked := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := parseProxyAuth(r)
		asked <- r.Host + " " + u + ":" + p
		w.WriteHeader(403)
	}))
	defer proxy.Close()
	host, port, _ := net.SplitHostPort(proxy.Listener.Addr().String())
	pn, _ := strconv.Atoi(port)
	hop := model.Session{ID: "hop", Protocol: "ssh", Host: "gate.invalid", Proxy: model.ProxyOptions{Kind: "http", Host: host, Port: pn, Username: "u"}}
	o, p := options(t, model.Session{ID: "s", Protocol: "ssh", Host: "target.invalid", SSH: model.SSHOptions{Jump: []string{"hop"}}})
	o.Lookup = func(string) *model.Session { return &hop }
	p.secret = "secret" // is asked for, since none is stored
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := buildDialer(ctx, o); err == nil || !strings.Contains(err.Error(), "jump host hop") {
		t.Errorf("%v", err)
	}
	select {
	case got := <-asked:
		if got != "gate.invalid:22 u:secret" {
			t.Errorf("got %q", got)
		}
	default:
		t.Error("the proxy was not used")
	}
}
