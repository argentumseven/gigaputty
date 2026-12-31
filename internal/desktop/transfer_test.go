package desktop

import (
	"crypto/ed25519"
	"crypto/rand"
	"image"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gioui.org/io/key"
	"github.com/pkg/sftp"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/serve"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Simulate the Cisco banner, a one-channel limit and a disabled subsystem
// independently. No shell or host files are exposed.
type switchConfig struct {
	prompt        string        // optional shell prompt instead of Cisco
	commands      chan<- string // observe commands received by the server
	signer        ssh.Signer    // Optional server identity
	rotateTo      ssh.Signer    // Optional replacement on subsequent connections
	notice        <-chan string // unsolicited output while the client is locked
	prompts       bool          // after every line, as a device does
	singleChannel bool
	noSFTP        bool
	reply         string                   // response between command echo and the next prompt
	answer        func(string) string      // full reply including the next prompt, if any
	enable        func(answer string) bool // checks the hidden answer to the command enable
}

func simulatedSwitch(t *testing.T, config switchConfig) (model.Session, *atomic.Int32) {
	t.Helper()
	signer := config.signer
	if signer == nil {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer, err = ssh.NewSignerFromKey(key)
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg := &ssh.ServerConfig{ServerVersion: "SSH-2.0-Cisco-1.25", NoClientAuth: true}
	if config.prompt == "" {
		config.prompt = "lab-switch# "
	} else {
		cfg.ServerVersion = "SSH-2.0-OpenSSH_9.6p1"
	}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var attempts, connections atomic.Int32
	serve := func(nc net.Conn) {
		defer nc.Close()
		server := cfg
		if config.rotateTo != nil && connections.Add(1) > 1 {
			server = &ssh.ServerConfig{ServerVersion: cfg.ServerVersion, NoClientAuth: true}
			server.AddHostKey(config.rotateTo)
		}
		conn, chans, reqs, err := ssh.NewServerConn(nc, server)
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
						io.WriteString(channel, config.prompt)
						if config.notice != nil {
							go func() {
								if text, ok := <-config.notice; ok {
									io.WriteString(channel, text)
								}
							}()
						}
						if !config.prompts {
							go io.Copy(channel, channel)
							continue
						}
						go func() {
							b := make([]byte, 1)
							line, hidden := "", false
							for {
								if _, err := channel.Read(b); err != nil {
									return
								}
								switch {
								case b[0] == '\r' && (hidden && !config.enable(line) || !hidden && line == "enable" && config.enable != nil):
									line, hidden = "", true
									io.WriteString(channel, "\r\nPassword: ")
								case b[0] == '\r':
									if config.commands != nil {
										config.commands <- line
									}
									reply := config.reply + config.prompt
									if config.answer != nil {
										reply = config.answer(line)
									}
									line, hidden = "", false
									io.WriteString(channel, "\r\n"+reply)
								default:
									line += string(b)
									if !hidden {
										channel.Write(b)
									}
								}
							}
						}()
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

// signIn waits for the terminal, and trusts the key of a new host.
func (p *person) signIn(v *tab) {
	p.t.Helper()
	v.fit(120, 25)
	p.wait("signed in", func() bool {
		if d := p.top(); d != nil && d.askID != "" {
			if d.accept != "Trust and connect" {
				p.t.Fatalf("unexpected question %q", d.title)
			}
			p.click(d.accept)
		}
		if v.info.State == "closed" {
			p.t.Fatal(v.info.Error)
		}
		return v.info.State == "open"
	})
}

func TestRestrictedFiles(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{singleChannel: true})
	p := sit(t)
	terminal := p.launch(session, true)
	p.signIn(terminal)
	p.wait("prompt", func() bool { return strings.Contains(terminal.all(), "lab-switch#") })
	p.command("files")
	p.expect("Browse folders over your current SSH session")
	if attempts.Load() != 1 {
		t.Fatal("opening the files pane contacted the device")
	}
	p.click("Browse files")
	p.expect("allows only one SSH channel")
	if attempts.Load() != 2 {
		t.Fatal(attempts.Load())
	}
	// SCP would need another channel on the same restricted connection.
	p.command("transfer")
	p.look()
	p.below("Way")
	if p.sees("SCP") || !p.sees("TFTP") {
		t.Fatalf("offered another channel on the same restricted connection: %s", p.all())
	}
	p.key(key.NameEscape, 0)
	p.click("Cancel")
	p.click("Separate connection")
	p.wait("a tab for files", func() bool { return p.current() != terminal })
	files := p.current()
	if files.info.Session.Protocol != model.ProtoSFTP || !files.info.Private || !files.info.Temporary {
		t.Fatal("expected private file-only tab")
	}
	p.signIn(files)
	p.wait("the files", func() bool { return files.files != nil && files.files.there.read })
	if attempts.Load() != 3 {
		t.Fatalf("attempts=%d", attempts.Load())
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
		p.wait(name, func() bool {
			done := false
			see := func(j job) {
				if j.Tab == files.info.ID && j.Name == name {
					if j.State == "failed" {
						t.Fatalf("%s failed: %s", name, j.Error)
					}
					done = done || j.State == "done"
				}
			}
			for _, j := range p.jobs {
				see(j)
			}
			for _, j := range p.past {
				see(j)
			}
			return done
		})
	}
	if err := p.a.Upload(files.info.ID, []string{src}, "/", "rename"); err != nil {
		t.Fatal(err)
	}
	copied("Upload probe.txt")
	dest := t.TempDir()
	if err := p.a.Download(files.info.ID, []string{"/probe.txt"}, dest, "rename"); err != nil {
		t.Fatal(err)
	}
	copied("Download probe.txt")
	got, err := os.ReadFile(filepath.Join(dest, "probe.txt"))
	if err != nil || string(got) != content || attempts.Load() != 3 {
		t.Fatalf("transfer on restricted switch: %q, %v, %d channel requests", got, err, attempts.Load())
	}
	p.selectTab(terminal)
	terminal.vt.SendText("still-here")
	p.wait("the terminal still answers", func() bool { return strings.Contains(terminal.all(), "still-here") })
}

// What a device said last often tells why it went away. A new connection goes
// on below it.
func TestOutputAfterReconnect(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	v.vt.SendText("\r\nreload reason: power\r\n")
	p.wait("an answer", func() bool { return strings.Contains(v.all(), "power") })
	v.mark()
	marks := len(v.marks)
	p.a.Disconnect(v.info.ID)
	p.wait("disconnected", func() bool { return v.info.State == "closed" })
	p.expect("Offline since ")
	if v.start(); true {
		p.wait("connected again", func() bool { return v.info.State == "open" && strings.Count(v.all(), "lab-switch#") == 2 })
	}
	text := v.all()
	cause, gap, prompt := strings.Index(text, "power"), strings.Index(text, "── Disconnected "), strings.LastIndex(text, "lab-switch#")
	if cause < 0 || gap < cause || prompt < gap || len(v.marks) != marks {
		t.Fatalf("lost what was there: %q, %d marks", text, len(v.marks))
	}
	if p.look(); p.reads("Offline since") {
		t.Fatal("still offline: ", p.all())
	}
	// Attempts that bring nothing add nothing.
	v.renew(v.info)
	v.renew(v.info)
	if n := strings.Count(v.all(), "── Disconnected "); n != 2 {
		t.Fatal(n, "lines between the connections")
	}
	v.wipe()
	v.renew(v.info)
	if text := strings.TrimSpace(v.all()); text != "" {
		t.Fatalf("cleared output came back: %q", text)
	}
}

func TestSFTPUnavailable(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{noSFTP: true})
	p := sit(t)
	terminal := p.launch(session, false)
	p.signIn(terminal)
	p.command("files")
	p.look()
	p.click("Browse files")
	p.expect("The device has no SFTP")
	if attempts.Load() != 2 {
		t.Fatal(attempts.Load())
	}
	if p.sees("Separate connection") {
		t.Fatal("another SFTP sign-in suggested after a subsystem rejection")
	}
	p.command("transfer")
	p.look()
	if !p.sees("Transfer files over the terminal") || !p.sees("SCP") || !terminal.online() {
		t.Fatalf("missing SCP alternative: %s", p.all())
	}
}

func TestSFTPSharedChannel(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	terminal := p.launch(session, false)
	p.signIn(terminal)
	p.command("files")
	p.look()
	p.click("Browse files")
	p.wait("the files", func() bool { return terminal.files.there.read })
	// Closing the pane and opening it again reads over the same channel.
	p.command("files")
	p.look()
	p.command("files")
	p.look()
	terminal.files.visit("/")
	p.wait("the files again", func() bool { return terminal.files.there.read && !terminal.files.there.busy })
	if attempts.Load() != 2 || p.current() != terminal || len(p.tabs) != 1 {
		t.Fatalf("shared SFTP failed or opened a channel again, attempts %d", attempts.Load())
	}
}

// Another connection of the same tab is not the one that was agreed to.
func TestFilesAfterReconnect(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	terminal := p.launch(session, false)
	p.signIn(terminal)
	p.command("files")
	p.look()
	p.click("Browse files")
	p.wait("the files", func() bool { return terminal.files.there.read })
	terminal.info.Generation++
	p.look()
	p.expect("Browse folders over your current SSH session")
	if attempts.Load() != 2 || terminal.files.there.read || len(p.tabs) != 1 {
		t.Fatal("a new connection was asked for files by itself")
	}
}

// The protocol and connection actions govern only the remote endpoint.
func checkFileLayout(p *person, v *tab, wide bool, action string) {
	p.t.Helper()
	p.look()
	s := v.files
	if s == nil {
		p.t.Fatal("missing files pane")
	}
	local, device := s.here.place, s.there.place
	if wide && local.Max.X > device.Min.X || !wide && local.Max.Y > device.Min.Y {
		p.t.Fatalf("misplaced local %v and remote %v sections", local, device)
	}
	for label, area := range map[string]image.Rectangle{
		"This computer": local, "Remote device": device, "Protocol": device, action: device,
	} {
		w := p.find(label)
		if w == nil || !w.at.In(area) || w.need > w.room {
			p.t.Fatalf("%q must fit inside %v, got %+v", label, area, w)
		}
	}
	if p.sees("Start…") || p.sees("Start TFTP") || p.sees("Servers on this computer") {
		p.t.Fatal("local server controls in the file browser")
	}
}

func TestQuickConnectSCP(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{singleChannel: true, noSFTP: true})
	p := sit(t)
	p.quickConnect()
	p.look()
	p.click("SSH")
	p.click("SCP, files only")
	p.write("test@127.0.0.1:" + digits(session.Port))
	p.look() // Adding the address row changes the height of Quick connect.
	p.click("Connect")
	p.wait("a file-only tab", func() bool { return p.current() != nil })
	v := p.current()
	p.signIn(v)
	p.expect("SCP copies one file")
	checkFileLayout(p, v, true, "Download…")
	if v.info.Session.Protocol != model.ProtoSCP || v.files.asked || attempts.Load() != 0 {
		t.Fatal("SCP requested a shell, listing or subsystem")
	}
	p.click("Download…")
	p.expect("File on the device")
	p.click("Cancel")
	p.click("Upload…")
	p.expect("Name on the device")
}

func TestFileProtocols(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{singleChannel: true})
	p := sit(t)
	v := p.launch(session, true)
	p.signIn(v)
	p.command("files")
	p.expect("Browse files")
	for _, size := range []image.Point{image.Pt(720, 540), image.Pt(1024, 650), image.Pt(1360, 860)} {
		p.size = size
		checkFileLayout(p, v, false, "Browse files")
	}
	here := v.files.here.place
	p.click("SFTP")
	for _, name := range []string{"SFTP", "SCP", "FTP", "FTP over TLS", "TFTP", "XMODEM", "YMODEM", "ZMODEM"} {
		if !p.sees(name) {
			t.Errorf("missing %s in %s", name, p.all())
		}
	}
	p.click("FTP over TLS")
	checkFileLayout(p, v, false, "Connect over FTPS")
	if v.files.here.place != here {
		t.Fatal("choosing a remote method moved the local browser")
	}
	p.click("Connect over FTPS")
	p.expect("Username")
	p.click("Cancel")
	p.click("FTP over TLS")
	p.click("SCP")
	p.click("Download…")
	p.expect("File on the device")
	p.click("Cancel")
	if attempts.Load() != 1 || v.files.asked {
		t.Fatal("choosing methods probed the device")
	}
	p.click("SCP")
	p.click("SFTP")
	p.click("Browse files")
	p.expect("allows only one SSH channel")
	p.click("SFTP")
	p.click("SCP")
	p.click("Connect over SCP")
	p.wait("separate SCP", func() bool { return p.current() != v })
	f := p.current()
	p.signIn(f)
	p.expect("SCP copies one file")
	if f.info.Session.Protocol != model.ProtoSCP || !f.info.Private || !f.info.Temporary || f.files.asked || attempts.Load() != 2 || !v.online() {
		t.Fatal("SCP did not preserve the restricted terminal")
	}
}

func TestFilePaneTFTP(t *testing.T) {
	session, attempts := simulatedSwitch(t, switchConfig{singleChannel: true})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr, port := pc.LocalAddr().String(), pc.LocalAddr().(*net.UDPAddr).Port
	pc.Close()
	dir, here := t.TempDir(), t.TempDir()
	if err := p.a.StartServer(serve.Options{Kind: serve.TFTP, Host: "127.0.0.1", Port: port, Dir: dir, Write: true}); err != nil {
		t.Fatal(err)
	}
	defer p.a.StopServer(serve.TFTP)
	src, dst := filepath.Join(here, "probe.bin"), filepath.Join(here, "copy.bin")
	if err := os.WriteFile(src, []byte("round trip"), 0600); err != nil {
		t.Fatal(err)
	}
	p.command("files")
	p.expect("Browse files")
	p.click("SFTP")
	p.click("TFTP")
	checkFileLayout(p, v, false, "Upload…")
	p.click("Upload…")
	p.fill("Address of the TFTP server", addr)
	p.fill("File on this computer", src)
	p.click("Copy")
	p.wait("TFTP upload", func() bool { return len(p.past) > 0 && p.past[0].State == "done" })
	p.click("Download…")
	p.fill("Address of the TFTP server", addr)
	p.fill("File on the device", "probe.bin")
	p.fill("Save as", dst)
	p.click("Copy")
	p.wait("TFTP download", func() bool { return len(p.past) > 1 && p.past[0].State == "done" })
	if b, err := os.ReadFile(dst); err != nil || string(b) != "round trip" || attempts.Load() != 1 {
		t.Fatalf("got %q %v, %d channel attempts", b, err, attempts.Load())
	}
}

// Text input and Enter can be delivered in the same frame.
func TestQuickConnectFinalInput(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{noSFTP: true})
	p := sit(t)
	p.quickConnect()
	p.look()
	p.click("SSH")
	p.click("SCP, files only")
	p.write("test@127.0.0.1:")
	p.types(digits(session.Port))
	p.key(key.NameReturn, 0)
	if v := p.current(); v == nil || v.info.Session.Protocol != model.ProtoSCP || v.info.Session.Port != session.Port {
		t.Fatalf("submitted an old address: %s", p.all())
	}
	p.signIn(p.current())
}
