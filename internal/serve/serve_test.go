package serve

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type rec struct {
	mu   sync.Mutex
	list []Event
}

func (r *rec) add(e Event) { r.mu.Lock(); defer r.mu.Unlock(); r.list = append(r.list, e) }
func (r *rec) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, e := range r.list {
		fmt.Fprintf(&b, "%s %s %d %s\n", e.Action, e.Name, e.Size, e.Error+e.Severity())
	}
	return b.String()
}

func start(t *testing.T, o Options) (s *Server, dir, port string, log *rec) {
	t.Helper()
	base := t.TempDir()
	dir = filepath.Join(base, "served")
	os.Mkdir(dir, 0o755)
	os.WriteFile(filepath.Join(base, "secret"), []byte("secret"), 0o644)
	os.WriteFile(filepath.Join(dir, "image.bin"), data, 0o644)
	os.Symlink(filepath.Join(base, "secret"), filepath.Join(dir, "link"))
	log = &rec{}
	// Probe the transport the server actually uses. Windows reserves
	// separate port ranges for TCP and UDP.
	if o.Kind == TFTP || o.Kind == Syslog {
		pc, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		o.Port = pc.LocalAddr().(*net.UDPAddr).Port
		pc.Close()
	} else {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		o.Port = l.Addr().(*net.TCPAddr).Port
		l.Close()
	}
	o.Dir, o.Host, o.KeyDir = dir, "127.0.0.1", base
	s, err := Start(o, log.add)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, dir, fmt.Sprint(o.Port), log
}

var data = bytes.Repeat([]byte("config line\n\x00\xff"), 40_000)

func run(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath(args[0]); err != nil {
		t.Skip(args[0] + " is not installed")
	}
	c := exec.Command(args[0], args[1:]...)
	c.Env = append(os.Environ(), "HOME="+t.TempDir(), "SSH_ASKPASS_REQUIRE=force", "DISPLAY=x", "NO_PROXY=*", "no_proxy=*")
	c.Dir = t.TempDir()
	c.Stdin = strings.NewReader(stdin)
	out, err := c.CombinedOutput()
	return string(out), err
}

// clients uses a server the way ordinary programs do.
func clients(t *testing.T, o Options, get, put func(port, remote, local string) []string) {
	src := filepath.Join(t.TempDir(), "running-config")
	os.WriteFile(src, data[:70_000], 0o644)
	fetch := func(t *testing.T, port, name string) ([]byte, string, error) {
		dst := filepath.Join(t.TempDir(), "out")
		out, err := run(t, "", get(port, name, dst)...)
		b, _ := os.ReadFile(dst)
		return b, out, err
	}
	t.Run("read only", func(t *testing.T) {
		_, dir, port, log := start(t, o)
		if b, out, err := fetch(t, port, "image.bin"); !bytes.Equal(b, data) {
			t.Fatalf("got %d bytes: %v %s\n%s", len(b), err, out, log)
		}
		for _, name := range []string{"link", "../secret", "..%2fsecret"} {
			if b, _, _ := fetch(t, port, name); bytes.Contains(b, []byte("secret")) {
				t.Errorf("%s left the folder", name)
			}
		}
		run(t, "", put(port, "up.cfg", src)...)
		if _, err := os.Stat(filepath.Join(dir, "up.cfg")); err == nil {
			t.Error("a read only server took a file")
		}
		time.Sleep(50 * time.Millisecond)
		if l := log.String(); !strings.Contains(l, "sent") || !strings.Contains(l, fmt.Sprint(len(data))) {
			t.Errorf("log:\n%s", l)
		}
	})
	t.Run("write", func(t *testing.T) {
		o := o
		o.Write = true
		_, dir, port, log := start(t, o)
		for i, want := range []string{"image.bin", "image (2).bin"} {
			out, err := run(t, "", put(port, "image.bin", src)...)
			if i == 0 {
				want = "image (2).bin" // image.bin exists already
			} else {
				want = "image (3).bin"
			}
			b, _ := os.ReadFile(filepath.Join(dir, want))
			if !bytes.Equal(b, data[:70_000]) {
				t.Fatalf("%s: got %d bytes: %v %s\n%s", want, len(b), err, out, log)
			}
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "image.bin")); !bytes.Equal(b, data) {
			t.Error("an existing file was replaced")
		}
		run(t, "", put(port, "../escaped", src)...)
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escaped")); err == nil {
			t.Error("an upload left the folder")
		}
		time.Sleep(50 * time.Millisecond)
		if left, _ := filepath.Glob(filepath.Join(dir, "*.gppart*")); len(left) > 0 {
			t.Errorf("left over: %v", left)
		}
	})
	t.Run("overwrite", func(t *testing.T) {
		o := o
		o.Write, o.Overwrite = true, true
		_, dir, port, log := start(t, o)
		out, err := run(t, "", put(port, "image.bin", src)...)
		if b, _ := os.ReadFile(filepath.Join(dir, "image.bin")); !bytes.Equal(b, data[:70_000]) {
			t.Fatalf("got %d bytes: %v %s\n%s", len(b), err, out, log)
		}
	})
}

func TestTFTP(t *testing.T) {
	clients(t, Options{Kind: TFTP},
		func(port, r, l string) []string {
			return []string{"tftp", "-m", "binary", "127.0.0.1", port, "-c", "get", r, l}
		},
		func(port, r, l string) []string {
			return []string{"tftp", "-m", "binary", "127.0.0.1", port, "-c", "put", l, r}
		})
}

func curl(scheme, auth string) (get, put func(port, r, l string) []string) {
	base := []string{"curl", "-sS", "--path-as-is", "--max-time", "20"}
	if auth != "" {
		base = append(base, "-u", auth)
	}
	return func(port, r, l string) []string {
			return append(base[:len(base):len(base)], "-o", l, scheme+"://127.0.0.1:"+port+"/"+r)
		}, func(port, r, l string) []string {
			return append(base[:len(base):len(base)], "-T", l, scheme+"://127.0.0.1:"+port+"/"+r)
		}
}

func TestFTP(t *testing.T) {
	g, p := curl("ftp", "admin:pw")
	clients(t, Options{Kind: FTP, User: "admin", Password: "pw"}, g, p)
	g, p = curl("ftp", "")
	clients(t, Options{Kind: FTP}, g, p)
	_, _, port, log := start(t, Options{Kind: FTP, User: "admin", Password: "pw"})
	g, _ = curl("ftp", "admin:wrong")
	if out, err := run(t, "", g(port, "image.bin", "x")...); err == nil {
		t.Errorf("wrong password accepted: %s", out)
	}
	if !strings.Contains(log.String(), "denied admin") {
		t.Errorf("log:\n%s", log)
	}
}

func TestHTTP(t *testing.T) {
	g, p := curl("http", "admin:pw")
	clients(t, Options{Kind: HTTP, User: "admin", Password: "pw"}, g, p)
	_, _, port, _ := start(t, Options{Kind: HTTP, User: "admin", Password: "pw", Write: true})
	out, _ := run(t, "", "curl", "-sS", "-o", os.DevNull, "-w", "%{http_code}", "http://127.0.0.1:"+port+"/image.bin")
	if out != "401" {
		t.Errorf("no password: %s", out)
	}
	out, _ = run(t, "x", "curl", "-sS", "-o", os.DevNull, "-w", "%{http_code}", "-u", "admin:pw", "-H", "Origin: https://evil.example", "-T", "-", "http://127.0.0.1:"+port+"/x")
	if out != "403" {
		t.Errorf("from a web page: %s", out)
	}
}

func TestSCP(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the password comes from a shell script")
	}
	ask := filepath.Join(t.TempDir(), "ask")
	os.WriteFile(ask, []byte("#!/bin/sh\necho pw\n"), 0o755)
	t.Setenv("SSH_ASKPASS", ask)
	for _, mode := range []string{"-O", "-s"} { // the old protocol, SFTP
		t.Run(mode, func(t *testing.T) {
			base := []string{"scp", mode, "-q", "-o", "StrictHostKeyChecking=no", "-o", "PubkeyAuthentication=no", "-o", "UserKnownHostsFile=/dev/null"}
			clients(t, Options{Kind: SCP, User: "admin", Password: "pw"},
				func(port, r, l string) []string {
					return append(base[:len(base):len(base)], "-P", port, "admin@127.0.0.1:"+r, l)
				},
				func(port, r, l string) []string {
					return append(base[:len(base):len(base)], "-P", port, l, "admin@127.0.0.1:"+r)
				})
		})
	}
}

func TestSyslog(t *testing.T) {
	_, dir, port, log := start(t, Options{Kind: Syslog})
	c, err := net.Dial("udp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(c, "<187>45: %LINK-3-UPDOWN: Interface Gi1/0/14\x1b[31m, changed state to down")
	time.Sleep(200 * time.Millisecond)
	if l := log.String(); !strings.Contains(l, "message 45: %LINK-3-UPDOWN: Interface Gi1/0/14[31m, changed state to down 0 error") {
		t.Errorf("log:\n%s", l)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "127.0.0.1.log")); !strings.Contains(string(b), "UPDOWN") {
		t.Errorf("file: %q", b)
	}
}

func TestAddresses(t *testing.T) {
	list := Addresses()
	for _, a := range list {
		if ip := net.ParseIP(a.IP); ip == nil || ip.IsLoopback() || a.Name == "" {
			t.Error(a)
		}
	}
	if usual, err := net.InterfaceByIndex(wayOut()); err == nil && (len(list) == 0 || list[0].Name != usual.Name) {
		t.Error(usual.Name, "is not the first of", list)
	}
}

func TestReasons(t *testing.T) {
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	port := other.Addr().(*net.TCPAddr).Port
	for host, want := range map[string]string{"127.0.0.1": "is in use by another program", "192.0.2.77": "does not have the address 192.0.2.77"} {
		s, err := Start(Options{Kind: HTTP, Dir: t.TempDir(), Host: host, Port: port}, func(Event) {})
		if err == nil {
			s.Close()
			t.Fatal(host, "was given")
		}
		if !strings.Contains(err.Error(), want) {
			t.Error(err)
		}
	}
}
