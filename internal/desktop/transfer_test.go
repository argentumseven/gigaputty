package desktop

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Simulate the Cisco banner, a one-channel limit and a disabled subsystem
// independently. No shell or host files are exposed.
type switchConfig struct {
	singleChannel bool
	noSFTP        bool
}

func simulatedSwitch(t *testing.T, config switchConfig) (model.Session, *atomic.Int32) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{ServerVersion: "SSH-2.0-Cisco-1.25", NoClientAuth: true}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var attempts atomic.Int32
	serve := func(nc net.Conn) {
		defer nc.Close()
		conn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
		if err != nil {
			return
		}
		defer conn.Close()
		go ssh.DiscardRequests(reqs)
		active := false
		for ch := range chans {
			attempts.Add(1)
			if active && config.singleChannel {
				ch.Reject(ssh.ResourceShortage, "")
				continue
			}
			channel, requests, err := ch.Accept()
			if err != nil {
				return
			}
			active = true
			go func() {
				defer channel.Close()
				for r := range requests {
					switch r.Type {
					case "shell":
						r.Reply(true, nil)
						io.WriteString(channel, "lab-switch# ")
						go io.Copy(channel, channel)
					case "subsystem":
						var sub struct{ Name string }
						if config.noSFTP || ssh.Unmarshal(r.Payload, &sub) != nil || sub.Name != "sftp" {
							r.Reply(false, nil)
							return
						}
						r.Reply(true, nil)
						server := sftp.NewRequestServer(channel, sftp.InMemHandler())
						defer server.Close()
						server.Serve()
						return
					default:
						r.Reply(r.Type == "pty-req", nil)
					}
				}
			}()
		}
	}
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go serve(nc)
		}
	}()
	return model.Session{Protocol: model.ProtoSSH, Name: "Switch", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Username: "test"}, &attempts
}

func waitConnected(t *testing.T, u *UI, v *tab) {
	t.Helper()
	v.fit(120, 25)
	waitFor(t, u, func() bool {
		if d := u.top(); d != nil && d.askID != "" {
			if d.title != "Verify host identity" {
				t.Fatalf("unexpected question %q", d.title)
			}
			u.submit(d)
		}
		if v.info.State == "closed" {
			t.Fatal(v.info.Error)
		}
		return v.info.State == "open"
	})
}

func TestRestrictedFiles(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{singleChannel: true})
	u := window(t)
	u.launch(session, true)
	terminal := u.current()
	waitConnected(t, u, terminal)
	waitFor(t, u, func() bool { return strings.Contains(terminal.all(), "lab-switch#") })
	u.command("files")
	if u.top() == nil {
		t.Fatal("Files must show the transfer methods before contacting the device")
	}
	if attempts.Load() != 1 {
		t.Fatal("opening the chooser contacted the device")
	}
	chooseTransfer(t, u, "Browse over SFTP")
	waitFor(t, u, func() bool { return u.top() != nil && u.top().problem != "" })
	d := u.top()
	if attempts.Load() != 2 || !strings.Contains(d.problem, "channel") || strings.Contains(d.problem, "ssh: rejected") {
		t.Fatal(d.problem)
	}
	for _, f := range d.fields {
		if strings.HasPrefix(f.label, "SCP ") {
			t.Fatal("offered another session on the same restricted connection")
		}
	}
	chooseTransfer(t, u, "Open separate SFTP tab")
	files := u.current()
	if files == terminal || files.info.Session.Protocol != model.ProtoSFTP || !files.info.Private || !files.info.Temporary {
		t.Fatal("expected private file-only tab")
	}
	waitConnected(t, u, files)
	waitFor(t, u, func() bool { return u.top() != nil })
	if !strings.Contains(u.top().title, "/") || attempts.Load() != 3 {
		t.Fatalf("expected listing, got %q, attempts=%d", u.top().title, attempts.Load())
	}
	// Round-trip a file through the separate tab. A successful listing
	// alone would miss attempts to open a third session for data.
	src := filepath.Join(t.TempDir(), "probe.txt")
	content := "transfer test\n"
	if err := os.WriteFile(src, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	copied := func(name string) {
		t.Helper()
		waitFor(t, u, func() bool {
			for _, job := range u.jobs {
				if job.Tab != files.info.ID || job.Name != name {
					continue
				}
				if job.State == "failed" {
					t.Fatalf("%s failed: %s", name, job.Error)
				}
				return job.State == "done"
			}
			return false
		})
	}
	if err := u.a.Upload(files.info.ID, []string{src}, "/", "rename"); err != nil {
		t.Fatal(err)
	}
	copied("Upload probe.txt")
	dest := t.TempDir()
	if err := u.a.Download(files.info.ID, []string{"/probe.txt"}, dest, "rename"); err != nil {
		t.Fatal(err)
	}
	copied("Download probe.txt")
	got, err := os.ReadFile(filepath.Join(dest, "probe.txt"))
	if err != nil || string(got) != content || attempts.Load() != 3 {
		t.Fatalf("transfer on restricted switch: %q, %v, %d channel requests", got, err, attempts.Load())
	}
	u.cancel()
	u.selectTab(0)
	terminal.vt.SendText("still-here")
	waitFor(t, u, func() bool { return strings.Contains(terminal.all(), "still-here") })
}

func TestSFTPUnavailable(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{noSFTP: true})
	u := window(t)
	u.launch(session, false)
	terminal := u.current()
	waitConnected(t, u, terminal)
	u.command("files")
	chooseTransfer(t, u, "Browse over SFTP")
	waitFor(t, u, func() bool { return u.top() != nil && u.top().problem != "" })
	if attempts.Load() != 2 || !strings.Contains(u.top().problem, "declined SFTP") {
		t.Fatal(u.top().problem)
	}
	for _, f := range u.top().fields {
		if strings.Contains(f.label, "SFTP") {
			t.Fatal("another SFTP login suggested after a subsystem rejection")
		}
	}
	chooseTransfer(t, u, "SCP download")
	if u.top().title != "Secure copy" || !terminal.online() {
		t.Fatal("missing manual SCP alternative")
	}
}

func TestSFTPSharedChannel(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{})
	u := window(t)
	u.launch(session, false)
	terminal := u.current()
	waitConnected(t, u, terminal)
	for range 2 {
		u.command("files")
		chooseTransfer(t, u, "Browse over SFTP")
		waitFor(t, u, func() bool { return u.top() != nil })
		if !strings.Contains(u.top().title, "/") || attempts.Load() != 2 || u.current() != terminal {
			t.Fatalf("shared SFTP failed or reopened a channel: %q, attempts %d", u.top().title, attempts.Load())
		}
		u.cancel()
	}
}

func TestFileChooserReconnect(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{})
	u := window(t)
	u.launch(session, false)
	terminal := u.current()
	waitConnected(t, u, terminal)
	u.command("files")
	terminal.info.Generation++
	chooseTransfer(t, u, "Open separate SFTP tab")
	if u.current() != terminal || len(u.tabs) != 1 || attempts.Load() != 1 {
		t.Fatal("a stale dialog started a transfer")
	}
}

func chooseTransfer(t *testing.T, u *UI, label string) {
	t.Helper()
	for _, f := range u.top().fields {
		if f.label == label && f.click != nil {
			f.click()
			return
		}
	}
	t.Fatalf("missing %q in %q", label, u.top().title)
}
