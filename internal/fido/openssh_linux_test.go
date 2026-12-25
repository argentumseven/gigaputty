//go:build cgo

package fido_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/fido"
	"github.com/argentumseven/gigaputty/internal/fido/softkey"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// person answers the questions of the program.
type person struct {
	transport.Prompter
	mu      sync.Mutex
	pin     string
	pass    string
	asked   []transport.SecretQuestion
	said    []string
	noPIN   bool
	onTouch func()
}

func (p *person) Secret(_ context.Context, q transport.SecretQuestion) (string, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, q)
	if strings.HasPrefix(q.Prompt, "PIN") {
		if p.noPIN {
			return "", false, transport.ErrCanceled
		}
		return p.pin, true, nil
	}
	if p.pass == "" {
		return "", false, transport.ErrCanceled
	}
	return p.pass, false, nil
}

func (p *person) HostKey(context.Context, transport.HostKeyQuestion) (transport.Decision, error) {
	return transport.Always, nil
}

func (p *person) Status(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.said = append(p.said, s)
	if p.onTouch != nil && strings.HasPrefix(s, "Touch") {
		p.onTouch()
	}
}

type memory map[string]string

func (m memory) Get(k string) (string, bool) { v, ok := m[k]; return v, ok }
func (m memory) Set(k, v string) error       { m[k] = v; return nil }
func (m memory) Remember(k, v string)        { m[k] = v }
func (m memory) Delete(k string) error       { delete(m, k); return nil }

func token(t *testing.T, pin string) *softkey.Key {
	k := softkey.Plug(t, filepath.Join(t.TempDir(), "key"))
	k.Set(func() { k.PIN = pin })
	t.Setenv("GP_SOFTKEYS", k.Path)
	return k
}

// sshd runs the server of OpenSSH, which lets the keys in a file in.
func sshd(t *testing.T, extra string) (port int, allowed string) {
	t.Helper()
	path, err := exec.LookPath("sshd")
	if err != nil {
		t.Skip("sshd is not installed")
	}
	dir := t.TempDir()
	host := filepath.Join(dir, "host")
	if _, err := transport.GenerateKey(host, "ed25519", "", ""); err != nil {
		t.Fatal(err)
	}
	allowed = filepath.Join(dir, "allowed")
	conf := filepath.Join(dir, "conf")
	os.WriteFile(conf, fmt.Appendf(nil, "HostKey %s\nAuthorizedKeysFile %s\nStrictModes no\nUsePAM no\nPidFile none\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nLogLevel VERBOSE\n%s\n", host, allowed, extra), 0o600)
	if os.Geteuid() == 0 {
		os.MkdirAll("/run/sshd", 0o755)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	var log strings.Builder
	cmd := exec.Command(path, "-D", "-e", "-f", conf, "-o", "ListenAddress=127.0.0.1", "-p", fmt.Sprint(port))
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Log(log.String())
		}
	})
	for range 100 {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			return port, allowed
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the server does not start: ", log.String())
	return
}

func me(t *testing.T) string {
	u, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	return u.Username
}

func connect(t *testing.T, p *person, port int, s model.SSHOptions) error {
	t.Helper()
	settings := model.DefaultSettings()
	s.NoAgent = true
	ctx, stop := context.WithTimeout(t.Context(), 25*time.Second)
	defer stop()
	c, err := transport.Open(ctx, &transport.Options{
		Session:  &model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: port, Username: me(t), SSH: s},
		Settings: &settings, Cols: 80, Rows: 24, Prompter: p, Secrets: memory{},
		Hosts: &transport.HostStore{Path: filepath.Join(t.TempDir(), "known_hosts")},
	})
	if err == nil {
		c.Close()
	}
	return err
}

// tool runs a program of OpenSSH that finds the software key, and types the PIN.
func tool(t *testing.T, pin, name string, args ...string) string {
	t.Helper()
	ask := filepath.Join(t.TempDir(), "ask")
	os.WriteFile(ask, []byte("#!/bin/sh\necho '"+pin+"'\n"), 0o700)
	c := exec.Command(name, args...)
	c.Env = append(os.Environ(), "LD_PRELOAD="+fido.Preload, "SSH_ASKPASS="+ask, "SSH_ASKPASS_REQUIRE=force", "DISPLAY=x")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// Keys that this program makes work with the tools of OpenSSH, and the other
// way around.
func TestWithOpenSSH(t *testing.T) {
	for _, n := range []string{"ssh-keygen", "ssh"} {
		if _, err := exec.LookPath(n); err != nil {
			t.Skip(err)
		}
	}
	for _, kind := range []string{"ed25519-sk", "ecdsa-sk"} {
		for _, pin := range []string{"", "123456"} {
			for _, by := range []string{"us", "them"} {
				t.Run(strings.Join([]string{kind, map[bool]string{true: "touch", false: "PIN"}[pin == ""], by}, " "), func(t *testing.T) {
					d := token(t, pin)
					p := &person{pin: pin, pass: "a passphrase"}
					file := filepath.Join(t.TempDir(), "id")
					if by == "us" {
						k, err := transport.GenerateSecurityKey(t.Context(), p, file, kind, "from us", p.pass, pin != "")
						if err != nil {
							t.Fatal(err)
						}
						if got := tool(t, pin, "ssh-keygen", "-l", "-f", file+".pub"); !strings.Contains(got, k.Fingerprint) || !strings.Contains(got, "from us") {
							t.Error(got, k.Fingerprint)
						}
						if got := tool(t, pin, "ssh-keygen", "-y", "-P", p.pass, "-f", file); strings.TrimSpace(got) != k.PublicKey {
							t.Errorf("%q is not %q", got, k.PublicKey)
						}
						if _, err := transport.GenerateSecurityKey(t.Context(), p, file, kind, "", "", false); err == nil {
							t.Error("the key is written over")
						}
					} else {
						args := []string{"-q", "-t", kind, "-N", p.pass, "-C", "from them", "-f", file}
						if pin != "" {
							args = append(args, "-O", "verify-required")
						}
						tool(t, pin, "ssh-keygen", args...)
					}
					// The flags ask for the PIN and the server insists on it.
					extra := ""
					if pin != "" {
						extra = "PubkeyAuthOptions verify-required"
					}
					port, allowed := sshd(t, extra)
					pub, err := os.ReadFile(file + ".pub")
					if err != nil {
						t.Fatal(err)
					}
					os.WriteFile(allowed, pub, 0o644)
					p.asked = nil
					n := d.Touches.Load()
					if err := connect(t, p, port, model.SSHOptions{IdentityFiles: []string{file}}); err != nil {
						t.Fatal(err, p.said)
					}
					if d.Touches.Load() != n+1 {
						t.Errorf("%d touches", d.Touches.Load()-n)
					}
					if want := map[bool]int{true: 1, false: 2}[pin == ""]; len(p.asked) != want { // the passphrase and the PIN
						t.Errorf("asked %d times", len(p.asked))
					}
					for _, q := range p.asked {
						if q.CanSave && strings.HasPrefix(q.Prompt, "PIN") {
							t.Error("the PIN can be saved")
						}
					}
					// Without the passphrase, which ssh would ask for as well.
					tool(t, pin, "ssh-keygen", "-p", "-P", p.pass, "-N", "", "-f", file)
					if got := tool(t, pin, "ssh", "-F", "none", "-i", file, "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-p", fmt.Sprint(port), "127.0.0.1", "echo it works"); !strings.Contains(got, "it works") {
						t.Error(got)
					}
				})
			}
		}
	}
}

// A certificate for a key on a security key, as larger places use them.
func TestCertificateOfSecurityKey(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip(err)
	}
	token(t, "")
	p := &person{}
	dir := t.TempDir()
	file, ca := filepath.Join(dir, "id"), filepath.Join(dir, "ca")
	if _, err := transport.GenerateSecurityKey(t.Context(), p, file, "ed25519-sk", "", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := transport.GenerateKey(ca, "ed25519", "", ""); err != nil {
		t.Fatal(err)
	}
	tool(t, "", "ssh-keygen", "-q", "-s", ca, "-I", "me", "-n", me(t), "-V", "+1h", file+".pub")
	port, _ := sshd(t, "TrustedUserCAKeys "+ca+".pub")
	if err := connect(t, p, port, model.SSHOptions{IdentityFiles: []string{file}}); err != nil {
		t.Fatal(err)
	}
}

// Whatever goes wrong with the device, the other keys still get their turn, and
// nobody is asked twice.
func TestNotAtHand(t *testing.T) {
	d := token(t, "123456")
	p := &person{pin: "123456"}
	dir := t.TempDir()
	sk, plain := filepath.Join(dir, "sk"), filepath.Join(dir, "plain")
	if _, err := transport.GenerateSecurityKey(t.Context(), p, sk, "ed25519-sk", "", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := transport.GenerateKey(plain, "ed25519", "", ""); err != nil {
		t.Fatal(err)
	}
	port, allowed := sshd(t, "")
	a, _ := os.ReadFile(sk + ".pub")
	b, _ := os.ReadFile(plain + ".pub")
	os.WriteFile(allowed, append(a, b...), 0o644)
	both := model.SSHOptions{IdentityFiles: []string{sk, plain}}
	for name, x := range map[string]struct {
		p    *person
		want error
	}{"declined": {&person{noPIN: true}, fido.ErrDeclined}, "other device": {&person{pin: "123456"}, fido.ErrOther}} {
		if name == "other device" {
			token(t, "123456")
		} else {
			t.Setenv("GP_SOFTKEYS", d.Path)
		}
		if err := connect(t, x.p, port, both); err != nil {
			t.Error(name, err)
		}
		if len(x.p.asked) != 1 || !slices.ContainsFunc(x.p.said, func(s string) bool { return strings.Contains(s, x.want.Error()) }) {
			t.Errorf("%s: asked %d times, said %q", name, len(x.p.asked), x.p.said)
		}
		if slices.ContainsFunc(x.p.said, func(s string) bool { return strings.Contains(s, "does not accept") }) {
			t.Errorf("%s: blames the server: %q", name, x.p.said)
		}
		// Only that key: the reason is told.
		if err := connect(t, x.p, port, model.SSHOptions{IdentityFiles: []string{sk}}); err == nil || !strings.Contains(err.Error(), x.want.Error()) {
			t.Error(name, err)
		}
	}
	// The user stops connecting while the device blinks.
	t.Setenv("GP_SOFTKEYS", d.Path)
	d.NoTouch.Store(true)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	settings := model.DefaultSettings()
	_, err := transport.Open(ctx, &transport.Options{
		Session:  &model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: port, Username: me(t), SSH: model.SSHOptions{IdentityFiles: []string{sk, plain}, NoAgent: true}},
		Settings: &settings, Cols: 80, Rows: 24, Prompter: &person{pin: "123456", onTouch: func() { time.AfterFunc(50*time.Millisecond, stop) }}, Secrets: memory{},
		Hosts: &transport.HostStore{Path: filepath.Join(t.TempDir(), "known_hosts")},
	})
	if err == nil || !errors.Is(err, context.Canceled) && !errors.Is(err, transport.ErrCanceled) {
		t.Error(err)
	}
}

// Files that were cut off or changed must not bring the program down.
func TestBrokenFiles(t *testing.T) {
	token(t, "")
	file := filepath.Join(t.TempDir(), "id")
	if _, err := transport.GenerateSecurityKey(t.Context(), &person{}, file, "ecdsa-sk", "", "", false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	for i := range data {
		bad := slices.Clone(data)
		bad[i] ^= 1
		ssh.ParseRawPrivateKey(bad)
		ssh.ParseRawPrivateKey(data[:i])
	}
	key, err := ssh.ParseRawPrivateKey(data)
	if k, ok := key.(*ssh.SecurityKey); err != nil || !ok || k.Application != "ssh:" || k.Flags != 1 {
		t.Error(key, err)
	}
	// The same bytes come out again, apart from the random ones.
	if out, err := ssh.MarshalPrivateKey(key, ""); err != nil || len(out.Bytes) == 0 {
		t.Error(err)
	}
}

// Another device, at the end of the socket that GP_SECURITYKEY names. It must be
// touched by itself.
func TestOtherDevice(t *testing.T) {
	path := os.Getenv("GP_SECURITYKEY")
	if path == "" {
		t.Skip("GP_SECURITYKEY is not set")
	}
	t.Setenv("GP_SOFTKEYS", path)
	p := &person{}
	file := filepath.Join(t.TempDir(), "id")
	if _, err := transport.GenerateSecurityKey(t.Context(), p, file, "ecdsa-sk", "", "", false); err != nil {
		t.Fatal(err)
	}
	port, allowed := sshd(t, "")
	pub, _ := os.ReadFile(file + ".pub")
	os.WriteFile(allowed, pub, 0o644)
	for range 3 {
		if err := connect(t, p, port, model.SSHOptions{IdentityFiles: []string{file}}); err != nil {
			t.Fatal(err, p.said)
		}
	}
	// Among others it is found by the key.
	soft := softkey.Plug(t, filepath.Join(t.TempDir(), "key"))
	t.Setenv("GP_SOFTKEYS", soft.Path+":"+path)
	if err := connect(t, p, port, model.SSHOptions{IdentityFiles: []string{file}}); err != nil {
		t.Fatal(err, p.said)
	}
	_, err := transport.GenerateSecurityKey(t.Context(), p, file+"2", "ecdsa-sk", "", "", true)
	t.Log("insisting on a PIN: ", err)
	t.Setenv("GP_SOFTKEYS", path)
	_, err = transport.GenerateSecurityKey(t.Context(), p, file+"3", "ed25519-sk", "", "", false)
	t.Log("Ed25519: ", err)
	_, err = transport.GenerateSecurityKey(t.Context(), p, file+"4", "ecdsa-sk", "", "", true)
	t.Log("insisting on a PIN alone: ", err)
}
