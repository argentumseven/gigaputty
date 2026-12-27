package app

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// router is a device behind SSH: a prompt, a pager and a few commands.
func router(t *testing.T, extra *atomic.Value) int {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(key)
	cfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	talk := func(c ssh.Channel) {
		defer c.Close()
		in := bufio.NewReader(c)
		prompt, line, n := "sw-01#", "", 0
		io.WriteString(c, prompt)
		for {
			b, err := in.ReadByte()
			if err != nil {
				return
			}
			if b == 0x15 {
				line = ""
				continue
			}
			if b == 0x7f {
				line = line[:max(0, len(line)-1)]
				continue
			}
			if b != '\r' {
				line += string(b)
				c.Write([]byte{b})
				continue
			}
			io.WriteString(c, "\r\n")
			switch line {
			case "show running-config":
				n++
				list := []string{"Building configuration...", fmt.Sprintf("Current configuration : %d bytes", 1000+n), "hostname sw-01"}
				for i := range 40 {
					list = append(list, fmt.Sprintf("interface Gi1/0/%d", i+1))
				}
				for i, x := range append(list, extra.Load().(string), "end") {
					io.WriteString(c, x+"\r\n")
					if i%5 == 4 {
						io.WriteString(c, " --More-- ")
						k, _ := in.ReadByte()
						io.WriteString(c, "\r          \r")
						if k == 'q' {
							break
						}
					}
				}
			case "show history", " show history":
				io.WriteString(c, "  enable\r\n  username lab secret Hunter2\r\n  show version\r\n --More-- ")
				k, _ := in.ReadByte()
				io.WriteString(c, "\r          \r")
				if k != 'q' {
					io.WriteString(c, "  configure terminal\r\n  show history\r\n")
				}
				time.Sleep(300 * time.Millisecond)
			case "endless":
				stop := make(chan bool)
				go func() {
					for b, _ := in.ReadByte(); b != 3; b, _ = in.ReadByte() {
					}
					close(stop)
				}()
				for on := true; on; {
					io.WriteString(c, "secret Hunter3\r\n")
					select {
					case <-stop:
						on = false
					case <-time.After(20 * time.Millisecond):
					}
				}
			case "reload":
				io.WriteString(c, "Proceed with reload? [confirm]")
				b, _ := in.ReadByte()
				extra.Store(fmt.Sprintf("answered %q", b))
				io.WriteString(c, "\r\n")
			case "slow":
				io.WriteString(c, "one\r\n")
				time.Sleep(1500 * time.Millisecond)
			case "bye":
				return
			case "low":
				prompt = "sw-01>"
			case "login":
				prompt = "Username: "
			case "", "terminal width 0":
			default:
				io.WriteString(c, "          ^\r\n%  Invalid input detected at '^' marker.\r\n")
			}
			line = ""
			io.WriteString(c, prompt)
		}
	}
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
							if q.Type == "shell" {
								go talk(c)
							}
						}
					}()
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func TestSaveConfig(t *testing.T) {
	a, w := open(t)
	var extra atomic.Value
	extra.Store("vlan 10")
	w.reply["secret"] = map[string]any{"value": "pw"}
	s := model.Session{Name: "sw/01", Protocol: "ssh", Host: "127.0.0.1", Port: router(t, &extra), Username: "admin"}
	id := connect(t, a, w, s)
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })

	p, err := a.PlanConfig(id)
	if err != nil || filepath.Dir(p.Path) != a.configFolder() || !strings.HasPrefix(filepath.Base(p.Path), "sw_01 ") || p.Last != "" {
		t.Fatalf("%+v %v", p, err)
	}
	p.Commands, p.Path = "show running-config", filepath.Join(t.TempDir(), "new", "sw-01.cfg")
	one, err := a.SaveConfig(id, p)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p.Path)
	if one.Path != p.Path || one.Text != string(data) || one.Lines != 45 || strings.Contains(one.Text, "More") || strings.Contains(one.Text, "\r") || !strings.Contains(one.Text, "\ninterface Gi1/0/5\ninterface Gi1/0/6\n") || !strings.HasSuffix(one.Text, "vlan 10\nend\n") || one.BeforeAt != nil {
		t.Errorf("%+v", one)
	}
	if st, _ := os.Stat(p.Path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Error(st.Mode())
	}
	// Again: a second file, with the first to compare.
	extra.Store("vlan 20")
	if p.Last != "" {
		t.Error(p.Last)
	}
	two, err := a.SaveConfig(id, p)
	if err != nil || two.Path != strings.TrimSuffix(p.Path, ".cfg")+" (2).cfg" || two.Before != one.Text || two.BeforePath != one.Path || !strings.Contains(two.Text, "vlan 20") {
		t.Fatalf("%+v %v", two, err)
	}
	if n, _ := a.PlanConfig(id); n.Last != two.Path || n.Commands != p.Commands || filepath.Dir(n.Path) != filepath.Dir(p.Path) {
		t.Errorf("%+v", n)
	}
	p.Exists = "replace"
	if x, err := a.SaveConfig(id, p); err != nil || x.Path != p.Path {
		t.Error(x, err)
	}
	p.Exists = "add"
	if _, err := a.SaveConfig(id, p); err != nil {
		t.Error(err)
	}
	if data, _ := os.ReadFile(p.Path); strings.Count(string(data), "vlan 20") != 2 {
		t.Error("it was not added to the file")
	}
	// Some commands only set something.
	p.Exists, p.Commands = "replace", "terminal width 0\nshow running-config"
	if x, err := a.SaveConfig(id, p); err != nil || !strings.HasPrefix(x.Text, "----- show running-config -----\nBuilding") {
		t.Error(x, err)
	}
	before, _ := os.ReadFile(p.Path)
	fails := func(want string) {
		t.Helper()
		if _, err := a.SaveConfig(id, p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q", err, want)
		}
		if now, _ := os.ReadFile(p.Path); string(now) != string(before) {
			t.Error("the file has changed")
		}
	}
	p.Commands = "show rnning"
	fails("Invalid input")
	a.Input(id, "low\r")
	time.Sleep(200 * time.Millisecond)
	fails(`"enable"`)
	a.Input(id, "reload")
	fails("without Enter")
	a.Input(id, "\x1b[24;80R\x15")
	a.Input(id, "x\x7f")
	// Somebody types, or stops it. The device is not left in the middle.
	p.Commands = "slow"
	time.AfterFunc(900*time.Millisecond, func() { a.Input(id, "\x7f") })
	fails("typed into the session")
	time.Sleep(1500 * time.Millisecond)
	time.AfterFunc(900*time.Millisecond, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, j := range a.jobs {
			if j.Kind == "config" {
				j.cancel()
			}
		}
	})
	fails("nothing was saved")
	time.Sleep(1500 * time.Millisecond)
	a.Input(id, "login\r")
	time.Sleep(200 * time.Millisecond)
	fails("asking for a login")
	p.Commands = "bye"
	a.Input(id, "low\r")
	time.Sleep(200 * time.Millisecond)
	fails("the connection ended")
	// The interrupted save can finish before the tab reports the disconnect.
	w.wait("the SSH session to close", func() bool { return w.tabs[id].State == "closed" })
	fails("not connected")
}

func TestBegun(t *testing.T) {
	for _, x := range []struct {
		typed []string
		want  string
	}{
		{[]string{"rel", "oad"}, "reload"}, {[]string{"show ver\r"}, ""}, {[]string{"x", "\x03"}, ""}, {[]string{"ab", "\x7f", "\x7f\x7f"}, ""}, {[]string{"é\x7f"}, ""},
		{[]string{" ", " ", "q"}, ""}, {[]string{"\x1b[24;80R", "\x1b[?62;22c", "\x1b[I", "\x1b]11;rgb:00/00/00\x1b\\"}, ""}, {[]string{"\x1b[A"}, "\x1b[A"}, {[]string{"ab", "\x1b[D", "\x7f"}, "ab\x1b[D\x7f"},
	} {
		line := ""
		for _, s := range x.typed {
			line = begun(line, s)
		}
		if line != x.want {
			t.Errorf("%q leaves %q", x.typed, line)
		}
	}
}
