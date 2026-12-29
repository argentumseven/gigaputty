package desktop

import (
	"net"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/serve"
)

// File servers on this computer, for devices that fetch their images and drop
// their configurations over the network. Nothing runs until it is started
// here, and a server only sees the one folder.

var serverKinds = []struct {
	kind, name, about string
	port              int
}{
	{serve.TFTP, "TFTP", "For most switches and routers. Not encrypted.", 69},
	{serve.FTP, "FTP", "Faster for large images. Not encrypted.", 21},
	{serve.SCP, "SCP and SFTP", "Encrypted. No shell, only files.", 22},
	{serve.HTTPS, "HTTPS", "Encrypted file downloads and uploads over TLS.", 8443},
	{serve.HTTP, "HTTP", "For curl, browsers and newer systems. Not encrypted.", 8080},
	{serve.Syslog, "Syslog", "Shows logs that devices send. Not encrypted.", 514},
}

type serversPane struct {
	k          *keep
	view       app.ServerView
	form       *serve.Options
	failed     string
	host       string // the address devices should use
	file       string // for the commands
	lines      map[string][]app.DeviceCommand
	shown      string // what lines were made for
	read       bool
	reading    bool
	again      bool
	customCert bool
}

// serversChanged reads the state of the servers again, when somebody looks at it.
func (u *UI) serversChanged() {
	s := u.serving
	if s == nil {
		return
	}
	if s.reading {
		s.again = true
		return
	}
	s.reading = true
	go func() {
		v := u.a.Servers()
		time.Sleep(80 * time.Millisecond) // many events can come at once
		u.post(func() {
			s.reading, s.read, s.view, s.shown = false, true, v, ""
			if s.again {
				s.again = false
				u.serversChanged()
			}
		})
	}()
}

func (s *serversPane) running(kind string) *app.ServerStatus {
	for i := range s.view.Running {
		if s.view.Running[i].Kind == kind {
			return &s.view.Running[i]
		}
	}
	return nil
}

// begin proposes how to run a server. One address is chosen already, never all
// of them: the one that the session is connected from, else the usual way out.
func (s *serversPane) begin(u *UI, t *tab, kind string, port int) {
	s.failed = ""
	o := &serve.Options{Kind: kind, Dir: s.view.Dir, Host: "127.0.0.1", Port: port, Minutes: 60}
	if len(s.view.Addresses) > 0 {
		o.Host = s.view.Addresses[0].IP
	}
	if t != nil {
		if here, _, err := net.SplitHostPort(t.info.Info.Local); err == nil && slices.ContainsFunc(s.view.Addresses, func(a serve.Address) bool { return a.IP == here }) {
			o.Host = here
		}
	}
	if kind == serve.SCP || kind == serve.FTP {
		o.User, o.Password = "files", u.a.NewPassword()
	}
	s.form, s.customCert = o, false
}

func (s *serversPane) start(u *UI) {
	o := *s.form
	if !s.customCert {
		o.CertFile, o.KeyFile = "", ""
	}
	if o.Kind == serve.HTTPS && s.customCert && (o.CertFile == "" || o.KeyFile == "") {
		s.failed = "Choose a certificate and private key."
		return
	}
	s.failed = ""
	if err := s.k.problem(); err != nil {
		s.failed = err.Error() + "."
		return
	}
	go func() {
		err := u.a.StartServer(o)
		u.post(func() {
			if err != nil {
				s.failed = sentence(err.Error()) + "."
				return
			}
			s.form = nil
			u.serversChanged()
		})
	}()
}

// commands writes the lines that make the device of a session use the servers.
func (s *serversPane) commands(u *UI, t *tab) {
	id, about := "", ""
	if t != nil {
		id, about = t.info.ID, t.info.Detected+t.info.Info.Local
	}
	now := strings.Join([]string{"now", id, about, s.host, s.file}, "\x00")
	if now == s.shown {
		return
	}
	s.shown = now
	s.lines = map[string][]app.DeviceCommand{}
	for _, r := range s.view.Running {
		if l, err := u.a.DeviceCommands(r.Kind, id, s.host, strings.TrimSpace(s.file)); err == nil {
			s.lines[r.Kind] = l
		}
	}
}

func (c canvas) serversPane() {
	u, t := c.UI, c.current()
	s := u.serving
	if s == nil {
		s = &serversPane{k: newKeep()}
		u.serving = s
		u.serversChanged()
	}
	c.paneHead("Servers", "On this computer")
	if !s.read {
		return
	}
	s.commands(u, t)
	c.scrolled(s.k, "servers", 0, paneTop, c.width(), c.height()-paneTop, 13, func(f *form) {
		f.gap = 10
		for _, v := range serverKinds {
			if !serve.Encrypted(v.kind) && u.isOff("insecureProtocols") {
				continue
			}
			f.box(func(f *form) {
				f.gap = 9
				r := s.running(v.kind)
				y := f.next(27)
				if r != nil {
					f.glow(f.x+5, y+13, f.up)
				} else {
					f.ringDot(f.x+5, y+13)
				}
				f.label(f.x+18, y, 160, 27, 13, f.fg, v.name, font.Medium)
				if r != nil {
					b := btn{name: "Stop", tip: "Stop " + v.name, fn: func() { go u.a.StopServer(v.kind) }}
					bw := f.widthOf(b)
					f.press(b, f.x+f.w-bw, y, bw, 27)
					how := r.Listening
					if r.Write {
						how += ", accepts files"
					} else if v.kind != serve.Syslog {
						how += ", read only"
					}
					if r.Ends > 0 {
						how += ", until " + time.UnixMilli(r.Ends).Format("15:04")
					}
					f.gap = 3
					f.note(how)
					if r.OldAlgorithms {
						f.warns("Legacy SSH enabled for " + r.LegacyPeer + " only")
					}
					if r.Write || r.Kind == serve.Syslog && r.Dir != "" {
						f.note(size(r.Remaining) + " remaining for this server run")
					}
				} else if s.form == nil || s.form.Kind != v.kind {
					b := btn{name: "Start…", tip: "Choose the folder and the address first", fn: func() { s.begin(u, t, v.kind, v.port) }}
					bw := f.widthOf(b)
					f.press(b, f.x+f.w-bw, y, bw, 27)
					f.gap = 3
					f.note(v.about)
				}
				if r == nil && s.form != nil && s.form.Kind == v.kind {
					s.options(f, v.kind)
				}
				if r != nil {
					f.gap = 9
					s.details(f, u, t, r)
				}
			})
		}
		s.foot(f)
	})
}

func (s *serversPane) options(f *form, kind string) {
	o := s.form
	u := f.UI
	start := opt{mono: true, submit: func() { s.start(u) }}
	if kind != serve.Syslog {
		f.path("Folder, nothing outside is visible", &o.Dir, "Folder to share", pathDir, start)
	}
	hosts := options()
	for _, a := range s.view.Addresses {
		hosts = append(hosts, option{value: a.IP, name: a.IP + firstIf(a.Name != "", ", "+a.Name, "")})
	}
	hosts = append(hosts, option{value: "127.0.0.1", name: "127.0.0.1, this computer only"}, option{value: "", name: "All addresses of this computer"})
	f.pick("Listen on, the address that devices use", &o.Host, hosts)
	f.row(fix(74, func(f *form) { f.port("Port", &o.Port, start) }), flex(1, 120, func(f *form) {
		if o.OldAlgorithms {
			f.pickInt("Stop after", &o.Minutes, options("5", "5 minutes", "15", "15 minutes"))
		} else {
			f.pickInt("Stop after", &o.Minutes, options("15", "15 minutes", "60", "1 hour", "480", "8 hours", "0", "Never"))
		}
	}))
	if kind == serve.HTTPS {
		f.toggled("Use my own certificate", s.customCert, func(on bool) { s.customCert = on; s.failed = "" })
		if s.customCert {
			f.path("Certificate chain (PEM)", &o.CertFile, "Choose a certificate", pathFile)
			f.path("Private key (PEM)", &o.KeyFile, "Choose a private key outside the shared folder", pathFile)
			f.warns("This external key file needs its own protection. Keep it outside the shared folder.")
		} else {
			f.note("A temporary certificate is generated at each start. Save it after starting to trust it on the device.")
		}
	}
	if kind == serve.SCP {
		f.profileWarning("Local SSH server keys are")
	}
	if kind == serve.SCP && !u.isOff("oldEncryption") {
		f.toggled("Allow legacy SSH for one device", o.OldAlgorithms, func(on bool) {
			o.OldAlgorithms = on
			if on {
				o.Minutes = 15
			} else {
				o.LegacyPeer = ""
				o.Minutes = 60
			}
		})
		if o.OldAlgorithms {
			f.text("Device IP address", &o.LegacyPeer, opt{mono: true, hint: "One client only"})
			f.warns("Choose a specific listening address. Legacy mode permits group14 SHA-1, AES-128-CBC and RSA SHA-1 for up to 15 minutes. Use a trusted network and a temporary password.")
		}
	}
	if kind == serve.FTP || kind == serve.SCP || kind == serve.HTTP || kind == serve.HTTPS {
		f.row(flex(1, 120, func(f *form) {
			f.text(firstIf(kind == serve.SCP, "User", "User, empty for anyone"), &o.User, start)
		}), flex(1, 120, func(f *form) {
			f.text("Password", &o.Password, opt{mono: true, secret: true, submit: start.submit})
		}))
		if !serve.Encrypted(kind) && o.User != "" {
			f.warns("Files and password can be read on their way. Do not use a password that you need elsewhere. SCP and SFTP are encrypted.")
		}
	}
	if kind != serve.Syslog {
		f.toggle("Accept files from devices", &o.Write)
		if o.Write {
			f.note("Received files are outside profile encryption. Protect the shared folder separately.")
			f.toggle("Let them replace files that are there", &o.Overwrite)

		}
	}
	if kind == serve.Syslog && o.Dir != "" {
		f.warns("Syslog files are stored as plain text outside profile encryption. Five 50 MiB files are kept per sender.")
	}
	if o.Write || kind == serve.Syslog && o.Dir != "" {
		f.pickInt("Receive at most per run", &o.LimitGB, options("1", "1 GiB", "0", "10 GiB", "50", "50 GiB", "200", "200 GiB"))
	}
	if s.failed != "" {
		f.fails(s.failed)
	}
	f.buttons(btn{name: "Start " + serverName(kind), pri: true, fn: func() { s.start(u) }}, btn{name: "Cancel", fn: func() { s.form, s.failed = nil, "" }})
}

func serverName(kind string) string {
	for _, v := range serverKinds {
		if v.kind == kind {
			return v.name
		}
	}
	return kind
}

func (s *serversPane) details(f *form, u *UI, t *tab, r *app.ServerStatus) {
	if r.Dir != "" && r.Kind != serve.Syslog {
		f.codeIn(f.sub, filepath.Clean(r.Dir))
	}
	if r.Kind == serve.HTTPS {
		f.note("Certificate fingerprint (SHA-256)")
		f.code(r.Fingerprint)
		f.buttons(btn{name: "Save certificate…", fn: func() {
			u.picker("Save the public certificate", "gigaputty.crt", false, false, true, func(paths []string) {
				if len(paths) > 0 {
					u.task(func() error { return u.a.SaveText(paths[0], r.Certificate) })
				}
			})
		}}, btn{name: "Copy fingerprint", fn: func() { u.copy(r.Fingerprint) }})
	}
	if r.User != "" {
		y := f.next(25)
		text := "User " + r.User
		f.small(f.x, y, f.w-33, 25, f.sub, text)
		f.tool(f.id("secret"), f.x+f.w-27, y-1, 27, "copy", "Copy the password", false, func() { u.copy(r.Password) })
		f.note("Enter the password when prompted. Copy it separately with the icon next to the user name.")
	}
	if runtime.GOOS == "windows" && !slices.ContainsFunc(s.view.Log, func(e serve.Event) bool { return e.Kind == r.Kind && e.Peer != "" }) {
		f.note("Nothing has come in yet. If a device gets no answer, allow this program in the Windows firewall.")
	}
	for _, v := range s.lines[r.Kind] {
		_, h := f.measure(v.Text, 12, true, f.w-20)
		y := f.next(h + 41)
		f.outline(f.x, y, f.w, h+41, min(f.radius, 6), f.base, f.border)
		f.small(f.x+10, y+3, f.w-150, 28, f.sub, v.Title)
		right := f.x + f.w - 5
		for _, b := range []btn{
			{name: "Type it", tip: "Type it into " + firstTitle(t) + ", without Enter", off: t == nil || !t.online(), fn: func() { u.typeInto(t, v.Text) }},
			{name: "Copy", fn: func() { u.copy(v.Text) }},
		} {
			w := f.widthOf(b) - 6
			f.press(b, right-w, y+5, w, 24)
			right -= w + 6
		}
		f.para(f.x+10, y+33, f.w-20, 12, f.fg, v.Text, true)
	}
}

func (s *serversPane) foot(f *form) {
	u := f.UI
	if len(s.view.Running) > 0 {
		var cells []cell
		if slices.ContainsFunc(s.view.Running, func(r app.ServerStatus) bool { return r.Host == "" }) {
			list := options("", "The one of the session")
			for _, a := range s.view.Addresses {
				list = append(list, option{value: a.IP, name: a.IP + firstIf(a.Name != "", ", "+a.Name, "")})
			}
			cells = append(cells, flex(1, 150, func(f *form) { f.pick("Address devices should use", &s.host, list) }))
		}
		if slices.ContainsFunc(s.view.Running, func(r app.ServerStatus) bool { return r.Kind != serve.Syslog }) {
			cells = append(cells, flex(1, 150, func(f *form) {
				f.text("File for the commands above", &s.file, opt{mono: true, hint: "image.bin"})
			}))
		}
		if len(cells) > 0 {
			f.row(cells...)
		}
	}
	if len(s.view.Log) == 0 {
		return
	}
	f.head("Log", "")
	y := f.y - 25
	f.tool(f.id("copylog"), f.x+f.w-27, y, 27, "copy", "Copy the log", false, func() {
		var b strings.Builder
		for _, e := range s.view.Log {
			b.WriteString(time.UnixMilli(e.Time).Format(time.DateTime) + " " + strings.TrimSpace(e.Peer+" "+eventText(e)) + "\n")
		}
		u.copy(b.String())
	})
	f.gap = 5
	n := len(s.view.Log)
	for i := n - 1; i >= max(0, n-200); i-- {
		e := s.view.Log[i]
		at := time.UnixMilli(e.Time).Format(time.TimeOnly)
		const tw = 66
		y := f.next(0)
		f.mono(f.x, y, tw, 17, f.sub, at)
		text := eventText(e)
		if level := e.Severity(); level != "" {
			fg := f.sub
			switch {
			case e.Level <= 3:
				fg = f.bad
			case e.Level == 4:
				fg = f.warn
			}
			f.mono(f.x+tw, y, 76, 17, fg, level)
			f.mono(f.x+tw+76, y, f.w-tw-76, 17, f.sub, e.Peer)
			f.y = y + 17 + f.para(f.x+tw, y+17, f.w-tw, 12, f.fg, e.Name, true)
			continue
		}
		if e.Peer != "" {
			text = e.Peer + "  " + text
		}
		f.y = y + max(17, f.para(f.x+tw, y, f.w-tw, 12, firstInk(e.Error != "", f.warn, f.fg), text, true))
	}
}

// eventText says what a server did.
func eventText(e serve.Event) string {
	var l []string
	if level := e.Severity(); level != "" {
		l = append(l, level)
	} else {
		l = append(l, strings.ToUpper(e.Kind), e.Action)
	}
	if e.Name != "" {
		l = append(l, e.Name)
	}
	if e.Size > 0 {
		l = append(l, size(e.Size))
	}
	text := strings.Join(l, " ")
	if e.Error != "" {
		text = strings.TrimPrefix(text+", "+e.Error, ", ")
	}
	return text
}
