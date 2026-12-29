package app

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pin/tftp/v3"

	"github.com/argentumseven/gigaputty/internal/fault"
	"github.com/argentumseven/gigaputty/internal/serve"
)

const maxServerLog = 1000

// ServerStatus is a file server running on this computer.
type ServerStatus struct {
	serve.Options
	Remaining   int64  `json:"remaining"`
	Listening   string `json:"listening"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Certificate string `json:"certificate,omitempty"`
	Ends        int64  `json:"ends,omitempty"` // ms, when it stops by itself
}

// ServerView is the content of the servers panel.
type ServerView struct {
	Running   []ServerStatus  `json:"running"`
	Log       []serve.Event   `json:"log"`
	Addresses []serve.Address `json:"addresses"`
	Dir       string          `json:"dir"` // suggested folder
}

// Servers describes the file servers.
func (a *App) Servers() ServerView {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := ServerView{Running: []ServerStatus{}, Log: append([]serve.Event{}, a.serverLog[max(0, len(a.serverLog)-maxServerLog):]...), Addresses: append([]serve.Address{}, serve.Addresses()...), Dir: filepath.Join(a.store.Dir, "shared")}
	for _, k := range []string{serve.TFTP, serve.FTP, serve.SCP, serve.HTTP, serve.HTTPS, serve.Syslog} {
		if s := a.servers[k]; s != nil {
			st := ServerStatus{Options: s.Options, Remaining: s.Remaining(), Listening: s.Listening, Fingerprint: s.Fingerprint, Certificate: s.Certificate}
			if s.Minutes > 0 {
				st.Ends = a.serverStart[k].Add(time.Duration(s.Minutes) * time.Minute).UnixMilli()
			}
			v.Running = append(v.Running, st)
		}
	}
	return v
}

// StartServer runs a file server until StopServer, its time limit or the end
// of the program.
func (a *App) StartServer(o serve.Options) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	if err := a.allowed("servers"); err != nil {
		return err
	}
	if !serve.Encrypted(o.Kind) {
		if err := a.allowed("insecureProtocols"); err != nil {
			return err
		}
	}
	if o.OldAlgorithms {
		if err := a.allowed("oldEncryption"); err != nil {
			return err
		}
	}
	a.serverMu.Lock()
	defer a.serverMu.Unlock()
	if err := a.ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	busy := a.servers[o.Kind] != nil
	a.mu.Unlock()
	if busy {
		return errors.New("this server is already running")
	}
	o.KeyDir = a.store.Dir
	o.Profile = a.store.Profile
	if o.Dir == filepath.Join(a.store.Dir, "shared") {
		if err := os.MkdirAll(o.Dir, 0o700); err != nil {
			return err
		}
	}
	var s *serve.Server
	ready := make(chan struct{})
	log := func(e serve.Event) {
		a.mu.Lock()
		a.serverLog = append(a.serverLog, e)
		if n := len(a.serverLog); n >= 2*maxServerLog { // seldom, as there can be many
			a.serverLog = append([]serve.Event(nil), a.serverLog[n-maxServerLog:]...)
		}
		a.mu.Unlock()
		a.shell.Emit("server", e)
		if e.Action == "stopped" {
			go func() {
				<-ready
				a.mu.Lock()
				if a.servers[o.Kind] == s {
					delete(a.servers, o.Kind)
				}
				a.mu.Unlock()
				a.changed("servers", nil)
			}()
		}
	}
	s, err := serve.Start(o, log)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.servers[o.Kind], a.serverStart[o.Kind] = s, time.Now()
	a.mu.Unlock()
	close(ready)
	return a.changed("servers", nil)
}

func (a *App) StopServer(kind string) {
	a.mu.Lock()
	s := a.servers[kind]
	a.mu.Unlock()
	if s != nil {
		s.Close()
	}
}

// NewPassword suggests a password for a server. It has no characters that
// need quoting on a device.
func (a *App) NewPassword() string {
	b := make([]byte, 10) // 80 bits in 16 characters, as somebody may have to type it
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.EncodeToString(b))
}

// DeviceCommand is a line to type on a device to reach a server here.
type DeviceCommand struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// DeviceCommands writes the commands that make a device use a server. host is
// the address of this computer; empty picks the one the tab is connected from.
func (a *App) DeviceCommands(kind, tab, host, file string) ([]DeviceCommand, error) {
	a.mu.Lock()
	s := a.servers[kind]
	a.mu.Unlock()
	if s == nil {
		return nil, errors.New("the server is not running")
	}
	// A server that listens on one address is only found there.
	if s.Host != "" {
		host = s.Host
	}
	set, name := "", "device"
	if t, err := a.tab(tab); err == nil {
		i := t.info()
		set, name = i.Detected, i.Session.Name
		if h, _, err := net.SplitHostPort(i.Info.Local); err == nil && host == "" {
			host = h
		}
	}
	if host == "" {
		if list := serve.Addresses(); len(list) > 0 {
			host = list[0].IP
		} else {
			host = "127.0.0.1"
		}
	}
	return deviceCommands(s.Options, set, name, host, file), nil
}

func deviceCommands(o serve.Options, set, name, host, file string) []DeviceCommand {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := ""
	if o.Port != 0 && o.Port != serve.DefaultPort(o.Kind) {
		port = ":" + strconv.Itoa(o.Port)
	}
	auth := ""
	if o.User != "" && o.Kind != serve.TFTP {
		// Commands may end up in a shell, device history, logs or macros.
		// Leave the password to the client's credential prompt.
		auth = url.User(o.User).String() + "@"
	}
	url := func(f string) string { return o.Kind + "://" + auth + host + port + "/" + f }
	file = or(file, "image.bin")
	back := strings.Map(func(r rune) rune {
		if r == ' ' || r == '/' || r == '\\' || r == ':' {
			return '-'
		}
		return r
	}, name) + ".cfg"
	bare := strings.Trim(host, "[]")
	fetch, push := DeviceCommand{Title: "Fetch " + file}, DeviceCommand{Title: "Save the configuration here"}
	switch {
	case o.Kind == serve.Syslog:
		text := "logging host " + bare
		if o.Port != 514 {
			text += " transport udp port " + strconv.Itoa(o.Port)
		}
		switch {
		case strings.HasPrefix(set, "juniper"):
			text = "set system syslog host " + bare + " any any"
		case strings.HasPrefix(set, "linux"):
			text = fmt.Sprintf("echo '*.* @%s:%d' | sudo tee /etc/rsyslog.d/90-remote.conf && sudo sh -c 'systemctl restart rsyslog || service rsyslog restart'", bare, o.Port)
		}
		return []DeviceCommand{{Title: "Send log messages here", Text: text}}
	case strings.HasPrefix(set, "juniper"):
		fetch.Text = "file copy " + url(file) + " /var/tmp/" + file
		push.Text = "show configuration | save " + url(back)
	case strings.HasPrefix(set, "linux"), set == "containers":
		fetch.Text = "curl -O " + url(file)
		push = DeviceCommand{Title: "Send a file here", Text: "curl -T FILE " + url("")}
		if o.Kind == serve.SCP {
			p := ""
			if port != "" {
				p = " -P " + port[1:]
			}
			fetch.Text, push.Text = "scp"+p+" "+o.User+"@"+bare+":"+file+" .", "scp"+p+" FILE "+o.User+"@"+bare+":"
		}
	case strings.HasPrefix(set, "windows"):
		fetch.Text = "curl.exe -O " + url(file)
		push = DeviceCommand{Title: "Send a file here", Text: "curl.exe -T FILE " + url("")}
	default: // the form most network systems share
		fetch.Text = "copy " + url(file) + " flash:" + file
		push.Text = "copy running-config " + url(back)
	}
	if !o.Write {
		return []DeviceCommand{fetch}
	}
	return []DeviceCommand{fetch, push}
}

// TFTPGet and TFTPPut copy a file from or to a device that runs a TFTP server.
func (a *App) TFTPGet(host, remote, local string) error {
	if err := a.allowed("insecureProtocols"); err != nil {
		return err
	}
	c, err := tftpClient(host)
	if err != nil {
		return err
	}
	a.start(a.ctx, "", "transfer", "TFTP get "+path.Base(remote), func(ctx context.Context, j *job) error {
		wt, err := tftpWait(ctx, host, func() (io.WriterTo, error) {
			wt, err := c.Receive(remote, "octet")
			if err == nil && ctx.Err() != nil { // tells the server, and lets go of the port
				wt.WriteTo(writerFunc(func([]byte) (int, error) { return 0, ctx.Err() }))
			}
			return wt, err
		})
		if err != nil {
			return err
		}
		size := int64(-1)
		if n, ok := wt.(tftp.IncomingTransfer).Size(); ok {
			size = n
		}
		f, err := createNew(local)
		if err != nil {
			return err
		}
		var done int64
		_, err = tftpWait(ctx, host, func() (int64, error) {
			return wt.WriteTo(writerFunc(func(b []byte) (int, error) {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				n, err := f.Write(b)
				done += int64(n)
				a.progress(j, path.Base(remote), done, size)
				return n, err
			}))
		})
		if err := errors.Join(err, f.Close()); err != nil {
			os.Remove(f.Name()) // ours, and incomplete
			return err
		}
		a.result(j, "Received "+f.Name())
		return nil
	})
	return nil
}

func (a *App) TFTPPut(host, local, remote string) error {
	if err := a.allowed("insecureProtocols"); err != nil {
		return err
	}
	c, err := tftpClient(host)
	if err != nil {
		return err
	}
	a.start(a.ctx, "", "transfer", "TFTP put "+filepath.Base(local), func(ctx context.Context, j *job) error {
		f, err := os.Open(local)
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		name := or(remote, st.Name())
		rf, err := tftpWait(ctx, host, func() (io.ReaderFrom, error) {
			rf, err := c.Send(name, "octet")
			if err == nil && ctx.Err() != nil {
				rf.ReadFrom(readerFunc(func([]byte) (int, error) { return 0, ctx.Err() }))
			}
			return rf, err
		})
		if err != nil {
			return err
		}
		if t, ok := rf.(tftp.OutgoingTransfer); ok {
			t.SetSize(st.Size())
		}
		var done int64
		_, err = tftpWait(ctx, host, func() (int64, error) {
			return rf.ReadFrom(readerFunc(func(b []byte) (int, error) {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				n, err := f.Read(b)
				done += int64(n)
				a.progress(j, st.Name(), done, st.Size())
				return n, err
			}))
		})
		if err != nil {
			return err
		}
		a.result(j, "Sent "+st.Name()+" as "+name)
		return nil
	})
	return nil
}

// tftpWait does a step that cannot be interrupted while it waits for an answer.
// After a stop it is left to itself, and ends without touching a file.
func tftpWait[T any](ctx context.Context, host string, step func() (T, error)) (T, error) {
	type outcome struct {
		value T
		err   error
	}
	c := make(chan outcome, 1)
	go func() {
		var v T
		err := fault.Catch(func() (err error) { v, err = step(); return err })
		c <- outcome{v, err}
	}()
	var o outcome
	select {
	case o = <-c:
	case <-ctx.Done():
		return o.value, ctx.Err()
	}
	var late net.Error
	if errors.As(o.err, &late) && late.Timeout() {
		o.err = errors.New(host + " does not answer")
	} else if o.err != nil {
		if m := tftpSays.FindStringSubmatch(o.err.Error()); m != nil {
			o.err = errors.New(host + " says: " + m[1])
		}
	}
	return o.value, o.err
}

var tftpSays = regexp.MustCompile(`code[:=] ?\d+, (?:message|error): (.+)`)

func tftpClient(host string) (*tftp.Client, error) {
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(strings.Trim(host, "[]"), "69")
	}
	c, err := tftp.NewClient(host)
	if err != nil {
		return nil, err
	}
	c.SetTimeout(5 * time.Second)
	c.SetRetries(5)
	c.RequestTSize(true)
	return c, nil
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }
