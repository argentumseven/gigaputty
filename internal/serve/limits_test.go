package serve

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jlaffaye/ftp"
	"github.com/pkg/sftp"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

func set[T any](t *testing.T, p *T, v T) {
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

func put(t *testing.T, port, name string, body io.Reader) int {
	t.Helper()
	r, _ := http.NewRequest(http.MethodPut, "http://127.0.0.1:"+port+"/"+name, body)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func leftovers(t *testing.T, dir string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(dir, "*.gppart*")); len(left) > 0 {
		t.Error("left over:", left)
	}
}

func TestReceiveLimit(t *testing.T) {
	s, dir, port, _ := start(t, Options{Kind: HTTP, Write: true})
	s.quota.max = 100_000
	if c := put(t, port, "a", bytes.NewReader(make([]byte, 60_000))); c != 201 {
		t.Fatal(c)
	}
	if c := put(t, port, "b", bytes.NewReader(make([]byte, 60_000))); c != 507 {
		t.Error("over the limit:", c)
	}
	if _, err := os.Stat(filepath.Join(dir, "b")); err == nil {
		t.Error("a part of a file was kept")
	}
	// What was dropped does not count.
	if c := put(t, port, "c", bytes.NewReader(make([]byte, 40_000))); c != 201 {
		t.Error(c)
	}
	leftovers(t, dir)
	if _, err := Start(Options{Kind: HTTP, Dir: dir, Host: "127.0.0.1", Port: 1, LimitGB: -1}, func(Event) {}); err == nil {
		t.Error("a negative limit was taken")
	}
}

// Every protocol comes to the same end.
func TestReceiveLimitOfClients(t *testing.T) {
	for _, kind := range []string{FTP, SCP} {
		s, dir, port, _ := start(t, Options{Kind: kind, User: "u", Password: "p", Write: true})
		s.quota.max = 100_000
		var send func(name string, b []byte) error
		if kind == FTP {
			f, err := ftp.Dial("127.0.0.1:" + port)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Quit()
			if err := f.Login("u", "p"); err != nil {
				t.Fatal(err)
			}
			send = func(name string, b []byte) error { return f.Stor(name, bytes.NewReader(b)) }
		} else {
			f := overSFTP(t, port)
			send = func(name string, b []byte) error {
				w, err := f.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
				if err != nil {
					return err
				}
				_, err = w.Write(b)
				return errors.Join(err, w.Close())
			}
		}
		if err := send("a", make([]byte, 60_000)); err != nil {
			t.Error(kind, err)
		}
		if err := send("b", make([]byte, 60_000)); err == nil {
			t.Error(kind, "received more than it may")
		}
		time.Sleep(50 * time.Millisecond)
		if _, err := os.Stat(filepath.Join(dir, "b")); err == nil {
			t.Error(kind, "a part of a file was kept")
		}
		leftovers(t, dir)
	}
}

func overSFTP(t *testing.T, port string) *sftp.Client {
	t.Helper()
	cl, err := ssh.Dial("tcp", "127.0.0.1:"+port, &ssh.ClientConfig{User: "u", Auth: []ssh.AuthMethod{ssh.Password("p")}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	ch, err := cl.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	w, _ := ch.StdinPipe()
	r, _ := ch.StdoutPipe()
	if err := ch.RequestSubsystem("sftp"); err != nil {
		t.Fatal(err)
	}
	f, err := sftp.NewClientPipe(r, w)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestDiskFull(t *testing.T) {
	free := uint64(0)
	set(t, &diskSpace, func(string) (uint64, uint64, bool) { return free, 100 << 30, true })
	_, dir, port, _ := start(t, Options{Kind: HTTP, Write: true})
	if c := put(t, port, "a", strings.NewReader("x")); c != 507 {
		t.Error("full disk:", c)
	}
	free = keepFree + 1000
	if c := put(t, port, "b", bytes.NewReader(make([]byte, 900))); c != 201 {
		t.Error("room enough:", c)
	}
	leftovers(t, dir)
}

// A hole in a file counts as if it were full.
func TestHole(t *testing.T) {
	s, _, _, _ := start(t, Options{Kind: SCP, User: "u", Password: "p", Write: true})
	s.quota.max = 1 << 20
	u, err := s.create("hole", "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.WriteAt([]byte("x"), 1<<30); err != errTooMuch {
		t.Error(err)
	}
	if _, err := u.WriteAt([]byte("x"), 1<<63-1); err != errTooMuch {
		t.Error(err)
	}
	if _, err := u.WriteAt([]byte("x"), -1); err == nil {
		t.Error("before the beginning")
	}
	u.finish(io.ErrUnexpectedEOF)
	if s.quota.used != 0 {
		t.Error(s.quota.used)
	}
}

func TestTooManyConnections(t *testing.T) {
	for _, kind := range []string{HTTP, FTP, SCP} {
		_, _, port, log := start(t, Options{Kind: kind, User: "u", Password: "p"})
		var open []net.Conn
		for range maxPerClient {
			c, err := net.Dial("tcp", "127.0.0.1:"+port)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			open = append(open, c)
		}
		refused := func(wait time.Duration) bool {
			c, err := net.Dial("tcp", "127.0.0.1:"+port)
			if err != nil {
				return true
			}
			defer c.Close()
			c.SetReadDeadline(time.Now().Add(wait))
			_, err = c.Read(make([]byte, 1))
			ne, slow := err.(net.Error)
			return err != nil && !(slow && ne.Timeout())
		}
		one := refused(5 * time.Second)
		for end := time.Now().Add(5 * time.Second); !strings.Contains(log.String(), "too many connections") && time.Now().Before(end); {
			time.Sleep(5 * time.Millisecond) // the connection is closed first
		}
		if !one || !strings.Contains(log.String(), "too many connections") {
			t.Errorf("%s: one too many was taken\n%s", kind, log)
		}
		for _, c := range open {
			c.Close()
		}
		for end := time.Now().Add(5 * time.Second); refused(300 * time.Millisecond); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: the places are not free again", kind)
			}
		}
	}
}

func TestGuessing(t *testing.T) {
	set(t, &wrongWait, 0)
	s, _, port, log := start(t, Options{Kind: HTTP, User: "u", Password: "right"})
	get := func(pass string) int {
		r, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+port+"/image.bin", nil)
		if pass != "" {
			r.SetBasicAuth("u", pass)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		return res.StatusCode
	}
	for range 3 * maxWrong { // asking what is needed is no guess
		get("")
	}
	if c := get("right"); c != 200 {
		t.Fatal(c)
	}
	done := make(chan int)
	for i := range 40 {
		go func() { done <- get(fmt.Sprint("wrong", i)) }()
		if i%8 == 7 {
			for range 8 {
				<-done
			}
		}
	}
	if s.guests.wrong["127.0.0.1"].n != maxWrong {
		t.Error("checked", s.guests.wrong["127.0.0.1"].n)
	}
	if c := get("right"); c != 401 || !strings.Contains(log.String(), "too many wrong passwords") {
		t.Errorf("%d\n%s", c, log)
	}
	if err := s.login("10.0.0.9:1", "u", "right"); err != nil {
		t.Error("another address:", err)
	}
	s.guests.wrong["127.0.0.1"].last = time.Now().Add(-blockTime - time.Second)
	if c := get("right"); c != 200 {
		t.Error("still blocked:", c)
	}
}

// A client that stands still loses its place, one that is slow does not.
func TestStalled(t *testing.T) {
	set(t, &stalled, 400*time.Millisecond)
	_, dir, port, _ := start(t, Options{Kind: HTTP, Write: true})
	send := func(steps int, pause time.Duration) string {
		c, err := net.Dial("tcp", "127.0.0.1:"+port)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintf(c, "PUT /slow%d HTTP/1.1\r\nHost: x\r\nContent-Length: 8\r\nConnection: close\r\n\r\n", steps)
		for range steps {
			time.Sleep(pause)
			c.Write([]byte("x"))
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		b, _ := io.ReadAll(c)
		return string(b)
	}
	if a := send(8, 100*time.Millisecond); !strings.Contains(a, "201 ") {
		t.Errorf("slow: %q", a)
	}
	if a := send(2, 0); strings.Contains(a, "201 ") {
		t.Errorf("stalled: %q", a)
	}
	time.Sleep(100 * time.Millisecond)
	leftovers(t, dir)
}

// Without Overwrite a client may give its own files another name, and no others.
func TestRename(t *testing.T) {
	type client interface {
		put(name string) error
		rename(from, to string) error
	}
	for _, kind := range []string{FTP, SCP} {
		for _, over := range []bool{false, true} {
			_, dir, port, _ := start(t, Options{Kind: kind, User: "u", Password: "p", Write: true, Overwrite: over})
			var c client
			if kind == FTP {
				f, err := ftp.Dial("127.0.0.1:" + port)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Quit()
				if err := f.Login("u", "p"); err != nil {
					t.Fatal(err)
				}
				c = ftpUser{f}
			} else {
				c = sftpUser{overSFTP(t, port)}
			}
			there := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
			if err := c.rename("image.bin", "gone"); (err == nil) != over || there("image.bin") == over {
				t.Errorf("%s over=%v: a file that was there: %v", kind, over, err)
			}
			if err := c.put("new.part"); err != nil {
				t.Fatal(kind, err)
			}
			for _, step := range [][2]string{{"new.part", "new"}, {"new", "newer"}} {
				if err := c.rename(step[0], step[1]); err != nil || !there(step[1]) {
					t.Errorf("%s over=%v: its own file %v: %v", kind, over, step, err)
				}
			}
			// The name that a file got, not the one that was asked for.
			if !over {
				if err := c.put("image.bin"); err != nil {
					t.Fatal(err)
				}
				if err := c.rename("image.bin", "x"); err == nil || !there("image.bin") {
					t.Errorf("%s: took the old file for its own: %v", kind, err)
				}
				if err := c.rename("image (2).bin", "y"); err != nil {
					t.Errorf("%s: %v", kind, err)
				}
			}
		}
	}
}

type ftpUser struct{ *ftp.ServerConn }

func (u ftpUser) put(name string) error        { return u.Stor(name, strings.NewReader("x")) }
func (u ftpUser) rename(from, to string) error { return u.Rename(from, to) }

type sftpUser struct{ *sftp.Client }

func (u sftpUser) put(name string) error {
	f, err := u.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	f.Write([]byte("x"))
	return f.Close()
}
func (u sftpUser) rename(from, to string) error { return u.Rename(from, to) }

func TestSyslogFiles(t *testing.T) {
	set(t, &syslogSize, int64(2000))
	s, dir, port, events := start(t, Options{Kind: Syslog})
	c, err := net.Dial("udp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	const lines = 400
	for i := range lines {
		if _, err := fmt.Fprintf(c, "<14>message %04d %s", i, strings.Repeat("x", 40)); err != nil {
			t.Fatal(err)
		}
		if i%20 == 19 {
			// Wait for each batch to reach the receiver before sending more.
			// Sleeping a fixed time used to close the socket with unread data.
			want := fmt.Sprintf("message %04d", i)
			for end := time.Now().Add(5 * time.Second); ; {
				events.mu.Lock()
				seen := strings.Contains(events.list[len(events.list)-1].Name, want)
				events.mu.Unlock()
				if seen {
					break
				}
				if time.Now().After(end) {
					t.Fatalf("receiver did not report %s", want)
				}
				time.Sleep(time.Millisecond)
			}
		}
	}
	s.Close() // what is not on disk yet must get there
	files, _ := filepath.Glob(filepath.Join(dir, "127.0.0.1*.log"))
	if len(files) != syslogFiles {
		t.Error(files)
	}
	for _, f := range files {
		if st, _ := os.Stat(f); st.Size() > 2000 {
			t.Error(f, st.Size())
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "127.0.0.1.log")); !strings.Contains(string(b), fmt.Sprintf("message %04d", lines-1)) {
		t.Errorf("the last message is missing: %s", b)
	}
}

func TestSyslogSharedAllowance(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	log := &rec{}
	s := &Server{root: root, Options: Options{Dir: dir, Kind: Syslog}, log: log.add, quota: quota{max: 12}}
	b := &logbook{s: s, files: map[string]*logfile{}}
	b.add("one", "123456")
	b.add("two", "abcdef")
	b.add("three", "overflow")
	b.close()
	if !b.failed || s.Remaining() != 0 || !strings.Contains(log.String(), "recording stopped") {
		t.Fatal(log.String())
	}
	if _, err := root.Stat("three.log"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestSyslogRotatesOnRestart(t *testing.T) {
	set(t, &syslogSize, int64(6))
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("one.log", []byte("123456"), 0600); err != nil {
		t.Fatal(err)
	}
	log := &rec{}
	s := &Server{root: root, Options: Options{Dir: dir, Kind: Syslog}, log: log.add, quota: quota{max: 20}}
	b := &logbook{s: s, files: map[string]*logfile{}}
	b.add("one", "next")
	b.close()
	for file, want := range map[string]string{"one.log": "next", "one.1.log": "123456"} {
		if data, err := root.ReadFile(file); err != nil || string(data) != want {
			t.Fatalf("%s: %q, %v, %s", file, data, err, log.String())
		}
	}
}

// A file that cannot be written says nothing about those of other devices.
func TestSyslogOneBadFile(t *testing.T) {
	s, dir, _, log := start(t, Options{Kind: Syslog})
	if err := os.Mkdir(filepath.Join(dir, "10.0.0.1.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	b := &logbook{s: s, files: map[string]*logfile{}}
	b.add("10.0.0.2", "before\n")
	b.add("10.0.0.1", "lost\n")
	b.add("10.0.0.1", "lost\n")
	b.add("10.0.0.2", "after\n")
	b.close()
	if got, _ := os.ReadFile(filepath.Join(dir, "10.0.0.2.log")); string(got) != "before\nafter\n" {
		t.Errorf("%q", got)
	}
	if n := strings.Count(log.String(), "recording of this device stopped"); n != 1 {
		t.Errorf("%d messages\n%s", n, log)
	}
}

func TestSyslogFlushFailure(t *testing.T) {
	s, dir, _, log := start(t, Options{Kind: Syslog})
	p := filepath.Join(dir, "10.0.0.1.log")
	if err := os.WriteFile(p, nil, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p) // a write fails only when the buffer is flushed
	if err != nil {
		t.Fatal(err)
	}
	bad := &logfile{name: "10.0.0.1", f: f, w: bufio.NewWriter(f)}
	b := &logbook{s: s, files: map[string]*logfile{bad.name: bad}}
	defer b.close()
	b.add(bad.name, "lost\n")
	b.flush()
	if _, err := f.Stat(); err == nil || bad.f != nil || bad.w != nil || !bad.failed {
		t.Fatal("failed log retained its file or buffer")
	}
	b.add(bad.name, "still stopped\n")
	b.add("10.0.0.2", "after\n")
	b.flush()
	if got, err := os.ReadFile(filepath.Join(dir, "10.0.0.2.log")); err != nil || string(got) != "after\n" {
		t.Fatal("healthy sender stopped", err)
	}
	if strings.Count(log.String(), "recording of this device stopped") != 1 {
		t.Fatal(log)
	}
}
